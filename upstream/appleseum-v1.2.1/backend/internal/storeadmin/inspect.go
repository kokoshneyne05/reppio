package storeadmin

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/hyperion-cs/appleseum/applekit/ipa"

	"appleseum/backend/internal/fault"
	"appleseum/backend/internal/storeindex"
	"appleseum/backend/internal/wire"
)

const (
	// MaxAssetBytes is the GitHub Releases single-asset size limit (2 GiB).
	MaxAssetBytes = int64(2_147_483_648)
)

// InspectResult bundles IPA details, FairPlay verification status, and optional raw artwork.
type InspectResult struct {
	Details ipa.Details
	Verify  ipa.FairPlayVerifyStatus
	IconRaw []byte
	IconErr error
}

// InspectIpaFunc inspects one local IPA file without mutating it.
type InspectIpaFunc func(ipaPath string) (InspectResult, error)

func defInspectIpa(ipaPath string) (InspectResult, error) {
	details, err := ipa.InspectDetails(ipaPath)
	if err != nil {
		return InspectResult{}, err
	}
	verify := ipa.FairPlayVerifyNone
	if details.PortableManifest == ipa.PortableValid {
		verify = details.VerifyPortableRecipes(ipaPath)
	}
	iconRaw, iconErr := ipa.Artwork(ipaPath)
	return InspectResult{
		Details: details,
		Verify:  verify,
		IconRaw: iconRaw,
		IconErr: iconErr,
	}, nil
}

func inspectCandidate(ipaPath string, currentIdx storeindex.Index, allowSameVersion bool, inspectFn InspectIpaFunc) (wire.StoreCheckResult, InspectResult, error) {
	if inspectFn == nil {
		inspectFn = defInspectIpa
	}
	info, err := os.Stat(ipaPath)
	if err != nil {
		return wire.StoreCheckResult{}, InspectResult{}, err
	}
	if info.Size() <= 0 || info.Size() > MaxAssetBytes {
		return wire.StoreCheckResult{
			Size:     uint64(max(0, info.Size())),
			Errors:   []string{"IPA size must be between 1 byte and 2 GiB"},
			Warnings: []string{},
		}, InspectResult{}, nil
	}

	res, err := inspectFn(ipaPath)
	if err != nil {
		return wire.StoreCheckResult{
			Size:     uint64(info.Size()),
			Errors:   []string{fmt.Sprintf("invalid IPA archive: %v", err)},
			Warnings: []string{},
		}, InspectResult{}, nil
	}

	d := res.Details
	appId := uint64(0)
	if d.ItemId > 0 {
		appId = uint64(d.ItemId)
	}
	displayVer := cmp.Or(d.Metadata.DisplayVersion, d.Metadata.Version)
	out := wire.StoreCheckResult{
		BundleId:     d.Metadata.Bundle,
		AppId:        appId,
		Name:         cmp.Or(d.ItemName, d.Metadata.Name, d.Metadata.Bundle),
		ArtistName:   d.ArtistName,
		DeveloperUrl: d.ArtistUrl(),
		Version:      displayVer,
		Build:        d.Metadata.Version,
		MinOs:        d.Metadata.MinimumOs,
		ReleasedAt:   d.Metadata.ReleasedAt,
		CdHash:       d.CodeSign.CdHash,
		Size:         uint64(info.Size()),
		Errors:       []string{},
		Warnings:     []string{},
	}

	if d.Metadata.Bundle == "" || d.Metadata.Version == "" {
		out.Errors = append(out.Errors, "missing bundle identifier or build version")
	}
	if d.CodeSign.Status != ipa.CodeSignAppleAppStore {
		out.Errors = append(out.Errors, fmt.Sprintf("invalid code signature status %q (Apple App Store required)", d.CodeSign.Status))
	}
	if d.CodeSign.HasProvisioningProfile {
		out.Errors = append(out.Errors, "IPA contains an embedded provisioning profile")
	}
	if d.CodeSign.Integrity != "" && d.CodeSign.Integrity != ipa.CodeSignIntegrityValid {
		out.Errors = append(out.Errors, fmt.Sprintf("CodeDirectory integrity mismatch: %s", d.CodeSign.Integrity))
	}
	if d.CodeSign.CdHash == "" {
		out.Errors = append(out.Errors, "CodeDirectory cdHash is missing")
	}

	switch {
	case d.PortableManifest == ipa.PortableInvalid:
		out.Errors = append(out.Errors, "invalid AppleseumManifest.json")
	case d.CodeSign.CryptId != 0 && d.PortableManifest != ipa.PortableValid:
		out.Errors = append(out.Errors, "encrypted IPA is missing AppleseumManifest.json")
	case d.CodeSign.CryptId != 0 && res.Verify != ipa.FairPlayVerifyVerified:
		out.Errors = append(out.Errors, fmt.Sprintf("FairPlay recipe verification failed: %s", res.Verify))
	}

	if out.BundleId != "" && out.Version != "" && out.Build != "" && out.CdHash != "" {
		if dupErr := storeindex.CheckDuplicate(currentIdx, out.BundleId, out.Version, out.Build, out.CdHash, allowSameVersion); dupErr != nil {
			var de *storeindex.DuplicateError
			if errors.As(dupErr, &de) {
				out.DuplicateKind = de.Kind
			}
			out.Errors = append(out.Errors, dupErr.Error())
		}
	}

	if d.Privacy != ipa.FilePrivacyClean {
		out.Warnings = append(out.Warnings, fmt.Sprintf("contains account traces or .sinf files (%s); will be cleaned automatically on add", d.Privacy))
		out.NeedsRepack = true
	}
	if d.PortableManifest == ipa.PortableValid && !d.PortableManifestAtTail {
		out.Warnings = append(out.Warnings, "AppleseumManifest.json is not at ZIP tail; will be repacked automatically on add")
		out.NeedsRepack = true
	}
	if d.NeedsZipNormalization {
		out.Warnings = append(out.Warnings, "ZIP headers need normalization for iOS; will be repacked automatically on add")
		out.NeedsRepack = true
	}
	if res.IconErr != nil {
		out.Warnings = append(out.Warnings, "app icon could not be extracted")
	}

	out.Valid = len(out.Errors) == 0
	return out, res, nil
}

type preparedCandidate struct {
	filePath   string
	assetName  string
	bundleMeta storeindex.Bundle
	version    storeindex.Version
	iconName   string
	iconPng    []byte
	repacked   bool
}

func prepareCandidate(ctx context.Context, srcPath, dstDir, releaseId string, currentIdx storeindex.Index, allowSameVersion bool, inspectFn InspectIpaFunc) (preparedCandidate, error) {
	if inspectFn == nil {
		inspectFn = defInspectIpa
	}
	checkRes, res, err := inspectCandidate(srcPath, currentIdx, allowSameVersion, inspectFn)
	if err != nil {
		return preparedCandidate{}, err
	}
	repacked := checkRes.NeedsRepack
	if !checkRes.Valid {
		switch checkRes.DuplicateKind {
		case storeindex.DuplicateCdHash:
			return preparedCandidate{}, fmt.Errorf("%w: %s", fault.StoreDuplicateCdHash, checkRes.Errors[0])
		case storeindex.DuplicateVersion:
			return preparedCandidate{}, fmt.Errorf("%w: %s", fault.StoreDuplicateVersion, checkRes.Errors[0])
		default:
			return preparedCandidate{}, fmt.Errorf("%w: %s", fault.InvalidIpa, checkRes.Errors[0])
		}
	}

	tmpFile, err := os.CreateTemp(dstDir, ".stage-*.ipa")
	if err != nil {
		return preparedCandidate{}, err
	}
	tmpPath := tmpFile.Name()
	tmpFile.Close()
	keepTmp := false
	defer func() {
		if !keepTmp {
			os.Remove(tmpPath)
		}
	}()

	if checkRes.NeedsRepack {
		origReleasedAt := checkRes.ReleasedAt
		var manifestRaw []byte
		if res.Details.PortableManifest == ipa.PortableValid {
			manifest, readErr := ipa.ReadPortableManifest(srcPath)
			if readErr != nil {
				return preparedCandidate{}, fmt.Errorf("%w: %v", fault.InvalidIpa, readErr)
			}
			encoded, encErr := ipa.EncodePortableManifest(manifest.Sinfs)
			manifest.Clear()
			if encErr != nil {
				return preparedCandidate{}, fmt.Errorf("%w: %v", fault.InvalidIpa, encErr)
			}
			manifestRaw = encoded
			defer clear(manifestRaw)
		}
		if _, err := ipa.RepackIpa(ctx, srcPath, tmpPath, ipa.RepackOptions{
			RemoveSinfs:      true,
			CleanMetadata:    true,
			PortableManifest: manifestRaw,
			NormalizeZip:     true,
		}); err != nil {
			return preparedCandidate{}, err
		}
		recheck, reRes, err := inspectCandidate(tmpPath, currentIdx, allowSameVersion, inspectFn)
		if err != nil {
			return preparedCandidate{}, err
		}
		if !recheck.Valid || recheck.NeedsRepack {
			return preparedCandidate{}, fmt.Errorf("%w: IPA failed strict verification after cleaning", fault.InvalidIpa)
		}
		checkRes = recheck
		if checkRes.ReleasedAt == "" {
			checkRes.ReleasedAt = origReleasedAt
		}
		res = reRes
	} else {
		if err := copyFile(ctx, srcPath, tmpPath); err != nil {
			return preparedCandidate{}, err
		}
	}

	finalSize, sha256Hex, err := hashFileSha256(tmpPath)
	if err != nil {
		return preparedCandidate{}, err
	}
	if finalSize <= 0 || finalSize > MaxAssetBytes {
		return preparedCandidate{}, fault.FileTooLarge
	}

	assetName := storeindex.CanonicalAssetName(checkRes.BundleId, checkRes.Version, checkRes.Build, sha256Hex)
	finalPath := filepath.Join(dstDir, assetName)
	if err := os.Rename(tmpPath, finalPath); err != nil {
		return preparedCandidate{}, err
	}
	keepTmp = true

	var iconName string
	var iconPng []byte
	if res.IconErr == nil && len(res.IconRaw) > 0 {
		if name, pngBytes, iconErr := storeindex.NormalizeIcon(res.IconRaw); iconErr == nil {
			iconName = name
			iconPng = pngBytes
		}
	}

	artistId := uint64(0)
	if res.Details.ArtistId > 0 {
		artistId = uint64(res.Details.ArtistId)
	}
	bundleMeta := storeindex.Bundle{
		Id:            checkRes.BundleId,
		AppStoreId:    checkRes.AppId,
		Name:          checkRes.Name,
		DeveloperName: checkRes.ArtistName,
		DeveloperId:   artistId,
		Icon:          iconName,
	}
	ver := storeindex.Version{
		Version:    checkRes.Version,
		Build:      checkRes.Build,
		MinOs:      checkRes.MinOs,
		ReleasedAt: checkRes.ReleasedAt,
		CdHash:     checkRes.CdHash,
		File: storeindex.AssetFile{
			Path:   releaseId + "/" + assetName,
			Size:   uint64(finalSize),
			Sha256: sha256Hex,
		},
	}
	return preparedCandidate{
		filePath:   finalPath,
		assetName:  assetName,
		bundleMeta: bundleMeta,
		version:    ver,
		iconName:   iconName,
		iconPng:    iconPng,
		repacked:   repacked,
	}, nil
}

func copyFile(ctx context.Context, src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()

	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	defer out.Close()

	buf := make([]byte, 256*1_024)
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		n, rErr := in.Read(buf)
		if n > 0 {
			if _, wErr := out.Write(buf[:n]); wErr != nil {
				return wErr
			}
		}
		if rErr == io.EOF {
			break
		}
		if rErr != nil {
			return rErr
		}
	}
	return out.Sync()
}

func hashFileSha256(path string) (int64, string, error) {
	f, err := os.Open(path)
	if err != nil {
		return 0, "", err
	}
	defer f.Close()

	h := sha256.New()
	n, err := io.Copy(h, f)
	if err != nil {
		return 0, "", err
	}
	return n, hex.EncodeToString(h.Sum(nil)), nil
}
