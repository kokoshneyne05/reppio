package library

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strconv"

	"github.com/hyperion-cs/appleseum/applekit"
	"github.com/hyperion-cs/appleseum/applekit/ipa"

	"appleseum/backend/internal/db"
	"appleseum/backend/internal/fault"
	"appleseum/backend/internal/wire"
)

// Unbind strips bound .sinf licenses from id, cleans iTunesMetadata.plist,
// and writes a verified AppleseumManifest.json at the ZIP tail.
// When an IPA has no .sinf but still contains account data in iTunesMetadata.plist,
// Unbind cleans iTunesMetadata.plist without requiring a DRM key.
// Any active share referencing id preserves its original .sinf blobs in share_package_sinfs.
func (s *Service) Unbind(ctx context.Context, scope db.Scope, mine bool, id string, auth DetailsAuth) (wire.PackageDetails, error) {
	if auth.Clear != nil {
		defer auth.Clear()
	}
	row, err := s.db.PackageDetailRecord(ctx, scope, id)
	if err != nil {
		return wire.PackageDetails{}, err
	}
	if row.Status != wire.Done {
		return wire.PackageDetails{}, fault.ActionUnavailable
	}
	if !row.CanManage {
		return wire.PackageDetails{}, fault.ReadOnly
	}
	if !s.files.TryLock() {
		return wire.PackageDetails{}, fault.FilesInUse
	}
	defer s.files.Unlock()

	path := s.db.PackageFilePath(row.Id, row.BlobSha256)
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() {
		return wire.PackageDetails{}, fault.MissingPackage
	}
	inspected, err := ipa.InspectDetails(path)
	if err != nil {
		return wire.PackageDetails{}, fault.InvalidIpa
	}
	if len(inspected.Sinfs) == 0 && inspected.MetadataPrivacy == ipa.MetadataAccount {
		updated, err := s.repackCow(ctx, row, path, ipa.RepackOptions{
			CleanMetadata: true,
			NormalizeZip:  true,
		}, nil)
		if err != nil {
			return wire.PackageDetails{}, err
		}
		details, err := s.inspectPackageDetails(updated, auth)
		if err != nil {
			return wire.PackageDetails{}, err
		}
		return s.attachPackageVersions(ctx, scope, mine, row.Id, details)
	}
	if inspected.CodeSign.CryptId == 0 {
		return wire.PackageDetails{}, fault.ActionUnavailable
	}
	if len(inspected.Sinfs) == 0 {
		if inspected.PortableManifest == ipa.PortableValid {
			updated := row
			if inspected.NeedsZipNormalization {
				var err error
				updated, err = s.repackCow(ctx, row, path, ipa.RepackOptions{NormalizeZip: true}, nil)
				if err != nil {
					return wire.PackageDetails{}, err
				}
			}
			details, err := s.inspectPackageDetails(updated, auth)
			if err != nil {
				return wire.PackageDetails{}, err
			}
			return s.attachPackageVersions(ctx, scope, mine, row.Id, details)
		}
		return wire.PackageDetails{}, fault.ActionUnavailable
	}
	if auth.LookupKey == nil {
		if !auth.SessionUnlocked {
			return wire.PackageDetails{}, fault.SessionKeyRequired
		}
		if auth.LookupErr != nil {
			if lookupErr := auth.LookupErr(); lookupErr != nil {
				return wire.PackageDetails{}, lookupErr
			}
		}
		return wire.PackageDetails{}, fault.DrmKeyMissing
	}

	manifestBytes, origSinfs, err := extractUnbindRecipes(path, inspected, auth)
	if err != nil {
		return wire.PackageDetails{}, err
	}
	defer clear(manifestBytes)

	updated, err := s.repackCow(ctx, row, path, ipa.RepackOptions{
		RemoveSinfs:      true,
		CleanMetadata:    true,
		PortableManifest: manifestBytes,
		NormalizeZip:     true,
	}, origSinfs)
	if err != nil {
		return wire.PackageDetails{}, err
	}
	details, err := s.inspectPackageDetails(updated, auth)
	if err != nil {
		return wire.PackageDetails{}, err
	}
	return s.attachPackageVersions(ctx, scope, mine, row.Id, details)
}

func extractUnbindRecipes(path string, inspected ipa.Details, auth DetailsAuth) ([]byte, map[string][]byte, error) {
	recipes := make([]ipa.PortableSinfRecipe, 0, len(inspected.Sinfs))
	defer func() {
		for i := range recipes {
			clear(recipes[i].InnerKey)
			clear(recipes[i].InnerIviv)
			clear(recipes[i].Righ)
		}
	}()
	origSinfs := make(map[string][]byte, len(inspected.Sinfs))

	for _, item := range inspected.Sinfs {
		userVal, parseErr := strconv.ParseUint(item.UserHex, 16, 32)
		if parseErr != nil {
			return nil, nil, fault.InvalidIpa
		}
		keyId := uint32(item.KeyId)
		modelKey, ok := auth.LookupKey(uint32(userVal), keyId)
		if !ok {
			if auth.LookupErr != nil {
				if lookupErr := auth.LookupErr(); lookupErr != nil {
					return nil, nil, lookupErr
				}
			}
			return nil, nil, fault.DrmKeyMissing
		}
		recipe, matched, extractErr := applekit.ExtractSinfRecipe(item.Raw, uint32(userVal), keyId, modelKey)
		clear(modelKey[:])
		if extractErr != nil {
			recipe.Clear()
			return nil, nil, fault.InvalidIpa
		}
		if !matched {
			recipe.Clear()
			return nil, nil, fault.DrmKeyMissing
		}
		verifyStatus := inspected.VerifyFairPlayKey(path, item.Path, recipe.InnerKey)
		if verifyStatus == ipa.FairPlayVerifyMismatch || verifyStatus == ipa.FairPlayVerifyUnavailable {
			recipe.Clear()
			return nil, nil, fault.InvalidIpa
		}
		recipes = append(recipes, ipa.PortableSinfRecipe{
			SinfPath:  item.Path,
			InnerKey:  bytes.Clone(recipe.InnerKey[:]),
			InnerIviv: bytes.Clone(recipe.InnerIviv[:]),
			Righ:      bytes.Clone(recipe.Righ),
		})
		recipe.Clear()
		origSinfs[item.Path] = item.Raw
	}

	manifestBytes, err := ipa.EncodePortableManifest(recipes)
	if err != nil {
		return nil, nil, err
	}
	return manifestBytes, origSinfs, nil
}

func (s *Service) repackCow(ctx context.Context, row db.PackageDetailRow, path string, opts ipa.RepackOptions, origSinfs map[string][]byte) (db.PackageDetailRow, error) {
	tmpFile, err := os.CreateTemp(filepath.Dir(path), row.Id+".unbind-*.tmp")
	if err != nil {
		return row, err
	}
	tmpPath := tmpFile.Name()
	_ = tmpFile.Close()
	defer func() {
		if tmpPath != "" {
			_ = os.Remove(tmpPath)
		}
	}()

	changed, err := ipa.RepackIpa(ctx, path, tmpPath, opts)
	if err != nil {
		return row, err
	}
	if !changed && row.BlobSha256 != "" {
		return row, nil
	}
	newSha256, newSize, err := HashFile(tmpPath)
	if err != nil {
		return row, err
	}
	newInspected, trusted, inspErr := s.InspectTrustedPortable(tmpPath)
	if inspErr != nil {
		return row, fault.InvalidIpa
	}
	cacheTrusted := trusted && row.Source != wire.PackageSourceImport
	if err := s.db.ReplacePackageBlob(ctx, row.Id, tmpPath, newSha256, newSize, newInspected.CodeSign.CdHash, &cacheTrusted, origSinfs); err != nil {
		return row, err
	}
	tmpPath = ""
	row.BlobSha256 = newSha256
	row.Size = newSize
	return row, nil
}
