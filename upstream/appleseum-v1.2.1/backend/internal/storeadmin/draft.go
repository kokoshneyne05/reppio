package storeadmin

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"appleseum/backend/internal/db"
	"appleseum/backend/internal/fault"
	"appleseum/backend/internal/fsutil"
	"appleseum/backend/internal/rawlog"
	"appleseum/backend/internal/storeindex"
	"appleseum/backend/internal/wire"
)

type localPendingState struct {
	UploadAssets []string `json:"uploadAssets,omitempty"`
	DeleteAssets []string `json:"deleteAssets,omitempty"`
	IconsChanged bool     `json:"iconsChanged,omitempty"`
}

// CheckIpa validates ipaPath against store security requirements and current store deduplication.
func (s *Service) CheckIpa(ctx context.Context, owner, repo, ipaPath string, allowSameVersion bool) (wire.StoreCheckResult, error) {
	end := rawlog.Begin("store-admin check ipa")
	defer end()
	if err := validateRepo(owner, repo); err != nil {
		return wire.StoreCheckResult{}, err
	}
	lk := s.repoLock(owner + "/" + repo)
	lk.rw.RLock()
	storeDb, err := s.openExistingDb(owner, repo)
	if err != nil {
		lk.rw.RUnlock()
		rawlog.Log("store-admin check ipa error=%s", faultOrError(err))
		return wire.StoreCheckResult{}, err
	}
	st, err := storeDb.LoadState(ctx)
	lk.rw.RUnlock()
	if err != nil {
		rawlog.Log("store-admin check ipa error=%s", faultOrError(err))
		return wire.StoreCheckResult{}, err
	}
	idx, err := s.currentIndexOrEmpty(st, owner, repo)
	if err != nil {
		rawlog.Log("store-admin check ipa error=%s", faultOrError(err))
		return wire.StoreCheckResult{}, err
	}
	checkRes, _, err := inspectCandidate(ipaPath, idx, allowSameVersion, s.inspectFn)
	if err != nil {
		rawlog.Log("store-admin check ipa error=%s", faultOrError(err))
	} else {
		rawlog.Log("store-admin check ipa valid=%t needs_repack=%t errors=%d warnings=%d dup=%q size=%d",
			checkRes.Valid, checkRes.NeedsRepack, len(checkRes.Errors), len(checkRes.Warnings), checkRes.DuplicateKind, checkRes.Size)
	}
	return checkRes, err
}

// UploadIcon normalizes raw image bytes into a 120x120 PNG in the store repository's local icon cache.
func (s *Service) UploadIcon(owner, repo string, raw []byte) (wire.StoreIconUploadResult, error) {
	end := rawlog.Begin("store-admin upload icon")
	defer end()
	if err := validateRepo(owner, repo); err != nil {
		return wire.StoreIconUploadResult{}, err
	}
	name, pngBytes, err := storeindex.NormalizeIcon(raw)
	if err != nil {
		rawlog.Log("store-admin upload icon error=%s", fault.StoreInvalidIcon)
		return wire.StoreIconUploadResult{}, fmt.Errorf("%w: %v", fault.StoreInvalidIcon, err)
	}
	lk, err := s.lockMutation(owner + "/" + repo)
	if err != nil {
		return wire.StoreIconUploadResult{}, err
	}
	defer lk.mut.Unlock()
	lk.rw.Lock()
	defer lk.rw.Unlock()

	storeDb, err := s.openExistingDb(owner, repo)
	if err != nil {
		return wire.StoreIconUploadResult{}, err
	}
	iconPath := filepath.Join(storeDb.IconsDir(), name)
	if err := fsutil.WriteFileAtomic(iconPath, pngBytes); err != nil {
		return wire.StoreIconUploadResult{}, err
	}
	rawlog.Log("store-admin upload icon name=%s bytes=%d error=none", name, len(pngBytes))
	return wire.StoreIconUploadResult{Icon: name}, nil
}

// AddIpa validates, cleans if needed, and stages an IPA in the local draft without writing to GitHub.
func (s *Service) AddIpa(ctx context.Context, owner, repo, ipaPath string, opts wire.StoreAddOptions) (wire.StoreOverview, error) {
	return s.AddIpaWithProgress(ctx, owner, repo, ipaPath, opts, nil)
}

// AddIpaWithProgress behaves like AddIpa while streaming stage events for local inspection and preparation.
func (s *Service) AddIpaWithProgress(ctx context.Context, owner, repo, ipaPath string, opts wire.StoreAddOptions, progress func(wire.StoreAddEvent)) (wire.StoreOverview, error) {
	end := rawlog.Begin("store-admin add ipa")
	defer end()
	emit := func(ev wire.StoreAddEvent) {
		if progress != nil {
			progress(ev)
		}
	}
	if err := validateRepo(owner, repo); err != nil {
		return wire.StoreOverview{}, err
	}
	lk, err := s.lockMutation(owner + "/" + repo)
	if err != nil {
		rawlog.Log("store-admin add ipa error=%s", faultOrError(err))
		return wire.StoreOverview{}, err
	}
	defer lk.mut.Unlock()

	lk.rw.RLock()
	storeDb, err := s.openExistingDb(owner, repo)
	if err != nil {
		lk.rw.RUnlock()
		rawlog.Log("store-admin add ipa error=%s", faultOrError(err))
		return wire.StoreOverview{}, err
	}
	st, err := storeDb.LoadState(ctx)
	lk.rw.RUnlock()
	if err != nil {
		rawlog.Log("store-admin add ipa error=%s", faultOrError(err))
		return wire.StoreOverview{}, err
	}
	idx, pending, err := s.loadLocalWorkingState(st, owner, repo)
	if err != nil {
		rawlog.Log("store-admin add ipa error=%s", faultOrError(err))
		return wire.StoreOverview{}, err
	}
	if err := validateAddOptions(idx, opts); err != nil {
		rawlog.Log("store-admin add ipa error=%s", faultOrError(err))
		return wire.StoreOverview{}, err
	}

	emit(wire.StoreAddEvent{Stage: wire.StoreAddPreparing})
	prepEnd := rawlog.Begin("store-admin prepare ipa")
	prep, err := prepareCandidate(ctx, ipaPath, storeDb.IpaDir(), localWorkingTag(st, idx, s.now()), idx, opts.AllowSameVersion, s.inspectFn)
	prepEnd()
	rawlog.Log("store-admin prepare ipa repacked=%t size=%d error=%s", prep.repacked, prep.version.File.Size, faultOrError(err))
	if err != nil {
		return wire.StoreOverview{}, err
	}
	keepStaged := false
	defer func() {
		if !keepStaged {
			_ = os.Remove(prep.filePath)
		}
	}()

	prevRefs := storeindex.ReferencedIcons(idx)
	nextIdx := idx.Clone()
	storeindex.UpsertVersion(&nextIdx, prep.bundleMeta, prep.version)
	if opts.ProductId != "" || opts.Country != "" || len(opts.CategoryIds) > 0 || len(opts.TagIds) > 0 {
		existing, _, _ := storeindex.FindBundle(nextIdx, prep.bundleMeta.Id)
		prodId := existing.ProductId
		if opts.ProductId != "" {
			prodId = opts.ProductId
		}
		country := existing.Country
		cats := append(slices.Clone(existing.Categories), opts.CategoryIds...)
		aliases := existing.Aliases
		if prodId != "" {
			country = ""
			cats = nil
			aliases = nil
		} else if opts.Country != "" {
			country = opts.Country
		}
		tags := append(slices.Clone(existing.Tags), opts.TagIds...)
		if err := storeindex.UpdateBundleMeta(&nextIdx, existing.Id, prodId, "", country, cats, tags, aliases, existing.Description); err != nil {
			mapped := classifyIndexErr(err, fault.StoreInvalidTag)
			rawlog.Log("store-admin add ipa error=%s", faultOrError(mapped))
			return wire.StoreOverview{}, mapped
		}
	}

	lk.rw.Lock()
	defer lk.rw.Unlock()
	if prep.iconName != "" && len(prep.iconPng) > 0 {
		iconPath := filepath.Join(storeDb.IconsDir(), prep.iconName)
		if _, statErr := os.Stat(iconPath); errors.Is(statErr, os.ErrNotExist) {
			if err := fsutil.WriteFileAtomic(iconPath, prep.iconPng); err != nil {
				return wire.StoreOverview{}, err
			}
			pending.IconsChanged = true
		}
	}
	if !slices.Equal(prevRefs, storeindex.ReferencedIcons(nextIdx)) {
		pending.IconsChanged = true
	}

	if err := storeDb.UpsertVersionMeta(ctx, db.StoreVersionMeta{
		BundleId:   prep.bundleMeta.Id,
		CdHash:     prep.version.CdHash,
		AppId:      prep.bundleMeta.AppStoreId,
		Name:       prep.bundleMeta.Name,
		ArtistName: prep.bundleMeta.DeveloperName,
		ArtistId:   prep.bundleMeta.DeveloperId,
		Icon:       prep.bundleMeta.Icon,
	}); err != nil {
		return wire.StoreOverview{}, err
	}

	pending.UploadAssets = appendUniqueName(pending.UploadAssets, prep.assetName)
	pending.DeleteAssets = removeStringItem(pending.DeleteAssets, prep.assetName)
	if err := saveLocalWorkingState(ctx, storeDb, nextIdx, pending); err != nil {
		rawlog.Log("store-admin add ipa error=%s", faultOrError(err))
		return wire.StoreOverview{}, err
	}
	keepStaged = true
	rawlog.Log("store-admin add ipa staged=true bundles=%d pending_uploads=%d error=none", len(nextIdx.Bundles), len(pending.UploadAssets))
	return s.overviewLocked(ctx, storeDb, owner, repo)
}

// RemoveVersion removes a version locally (deleting any staged .ipa or marking the remote asset for removal on PushDraft).
func (s *Service) RemoveVersion(ctx context.Context, owner, repo, bundleId, cdHash string) (wire.StoreOverview, error) {
	return s.mutateDraftIndex(ctx, owner, repo, "store-admin remove version", func(storeDb *db.StoreAdminDb, st db.StoreAdminState, idx *storeindex.Index, pending *localPendingState) error {
		var lookupErr error
		removed, ok := storeindex.RemoveVersion(idx, bundleId, cdHash, func(v storeindex.Version) *storeindex.Bundle {
			meta, found, err := storeDb.LookupVersionMeta(ctx, bundleId, v.CdHash)
			if err != nil {
				lookupErr = err
				return nil
			}
			if !found {
				return nil
			}
			return &storeindex.Bundle{
				Id:            meta.BundleId,
				AppStoreId:    meta.AppId,
				Name:          meta.Name,
				DeveloperName: meta.ArtistName,
				DeveloperId:   meta.ArtistId,
				Icon:          meta.Icon,
			}
		})
		if lookupErr != nil {
			return lookupErr
		}
		if !ok {
			return fault.NotFound
		}
		pruneRemovedVersionAssets(storeDb, st, pending, removed)
		return nil
	})
}

// DeleteBundle removes a bundle and all of its versions from the draft index and cleans up staged or draft assets.
func (s *Service) DeleteBundle(ctx context.Context, owner, repo, bundleId string) (wire.StoreOverview, error) {
	return s.mutateDraftIndex(ctx, owner, repo, "store-admin delete bundle", func(storeDb *db.StoreAdminDb, st db.StoreAdminState, idx *storeindex.Index, pending *localPendingState) error {
		removed, ok := storeindex.DeleteBundle(idx, bundleId)
		if !ok {
			return fault.NotFound
		}
		for _, ver := range removed.Versions {
			pruneRemovedVersionAssets(storeDb, st, pending, ver)
		}
		return nil
	})
}

func pruneRemovedVersionAssets(storeDb *db.StoreAdminDb, st db.StoreAdminState, pending *localPendingState, ver storeindex.Version) {
	_, assetName, _ := strings.Cut(ver.File.Path, "/")
	isLocalStaged := assetName != "" && slices.Contains(pending.UploadAssets, assetName)
	isRemoteDraft := !isLocalStaged && st.DraftTag != "" && strings.HasPrefix(ver.File.Path, st.DraftTag+"/")
	switch {
	case isLocalStaged:
		pending.UploadAssets = removeStringItem(pending.UploadAssets, assetName)
		_ = os.Remove(filepath.Join(storeDb.IpaDir(), assetName))
	case isRemoteDraft:
		if assetName != "" {
			pending.DeleteAssets = appendUniqueName(pending.DeleteAssets, assetName)
		}
	}
}

func (s *Service) mutateDraftIndex(
	ctx context.Context,
	owner, repo, opName string,
	fn func(storeDb *db.StoreAdminDb, st db.StoreAdminState, idx *storeindex.Index, pending *localPendingState) error,
) (wire.StoreOverview, error) {
	end := rawlog.Begin(opName)
	defer end()
	if err := validateRepo(owner, repo); err != nil {
		return wire.StoreOverview{}, err
	}
	lk, err := s.lockMutation(owner + "/" + repo)
	if err != nil {
		rawlog.Log("%s error=%s", opName, faultOrError(err))
		return wire.StoreOverview{}, err
	}
	defer lk.mut.Unlock()
	lk.rw.Lock()
	defer lk.rw.Unlock()

	storeDb, err := s.openExistingDb(owner, repo)
	if err != nil {
		rawlog.Log("%s error=%s", opName, faultOrError(err))
		return wire.StoreOverview{}, err
	}
	st, err := storeDb.LoadState(ctx)
	if err != nil {
		rawlog.Log("%s error=%s", opName, faultOrError(err))
		return wire.StoreOverview{}, err
	}
	idx, pending, err := s.loadLocalWorkingState(st, owner, repo)
	if err != nil {
		rawlog.Log("%s error=%s", opName, faultOrError(err))
		return wire.StoreOverview{}, err
	}

	prevRefs := storeindex.ReferencedIcons(idx)
	if err := fn(storeDb, st, &idx, &pending); err != nil {
		rawlog.Log("%s error=%s", opName, faultOrError(err))
		return wire.StoreOverview{}, err
	}
	if !slices.Equal(prevRefs, storeindex.ReferencedIcons(idx)) {
		pending.IconsChanged = true
	}

	if err := saveLocalOrCleanState(ctx, storeDb, st, idx, pending); err != nil {
		rawlog.Log("%s error=%s", opName, faultOrError(err))
		return wire.StoreOverview{}, err
	}
	rawlog.Log("%s staged=true error=none", opName)
	return s.overviewLocked(ctx, storeDb, owner, repo)
}

// SaveCategory creates or updates a catalog category keyed by slug id.
func (s *Service) SaveCategory(ctx context.Context, owner, repo string, req wire.StoreCategorySaveRequest) (wire.StoreOverview, error) {
	return s.mutateDraftIndex(ctx, owner, repo, "store-admin save category", func(_ *db.StoreAdminDb, _ db.StoreAdminState, idx *storeindex.Index, _ *localPendingState) error {
		if _, err := storeindex.SaveCategory(idx, req.PrevId, req.Id, req.Name, req.Aliases, req.Products, req.Bundles); err != nil {
			return classifyIndexErr(err, fault.StoreInvalidCategory)
		}
		return nil
	})
}

// DeleteCategory removes a catalog category and clears references across products and bundles.
func (s *Service) DeleteCategory(ctx context.Context, owner, repo, id string) (wire.StoreOverview, error) {
	return s.mutateDraftIndex(ctx, owner, repo, "store-admin delete category", func(_ *db.StoreAdminDb, _ db.StoreAdminState, idx *storeindex.Index, _ *localPendingState) error {
		if _, err := storeindex.DeleteCategory(idx, id); err != nil {
			return classifyIndexErr(err, fault.NotFound)
		}
		return nil
	})
}

// SaveProduct creates or updates a product and links its selected bundles.
func (s *Service) SaveProduct(ctx context.Context, owner, repo string, req wire.StoreProductSaveRequest) (wire.StoreOverview, error) {
	return s.mutateDraftIndex(ctx, owner, repo, "store-admin save product", func(storeDb *db.StoreAdminDb, _ db.StoreAdminState, idx *storeindex.Index, _ *localPendingState) error {
		if req.Icon != "" {
			if !storeindex.ValidIconName(req.Icon) {
				return fmt.Errorf("%w: invalid icon %q", fault.StoreInvalidIcon, req.Icon)
			}
			info, statErr := os.Stat(filepath.Join(storeDb.IconsDir(), req.Icon))
			if statErr != nil || !info.Mode().IsRegular() {
				return fmt.Errorf("%w: cached icon %q not found", fault.StoreInvalidIcon, req.Icon)
			}
		}
		if _, err := storeindex.SaveProduct(idx, req.Id, req.Name, req.Aliases, req.Icon, req.Country, req.Categories, req.Tags, req.Bundles); err != nil {
			return classifyIndexErr(err, fault.StoreInvalidProduct)
		}
		return nil
	})
}

// DeleteProduct deletes a product and detaches its member bundles.
func (s *Service) DeleteProduct(ctx context.Context, owner, repo, id string) (wire.StoreOverview, error) {
	return s.mutateDraftIndex(ctx, owner, repo, "store-admin delete product", func(_ *db.StoreAdminDb, _ db.StoreAdminState, idx *storeindex.Index, _ *localPendingState) error {
		if _, err := storeindex.DeleteProduct(idx, id); err != nil {
			return fmt.Errorf("%w: %v", fault.NotFound, err)
		}
		return nil
	})
}

// SaveTag creates or updates a public store tag and syncs its membership across products and bundles.
func (s *Service) SaveTag(ctx context.Context, owner, repo string, req wire.StoreTagSaveRequest) (wire.StoreOverview, error) {
	return s.mutateDraftIndex(ctx, owner, repo, "store-admin save tag", func(_ *db.StoreAdminDb, _ db.StoreAdminState, idx *storeindex.Index, _ *localPendingState) error {
		if _, err := storeindex.SaveTag(idx, req.Id, req.Name, req.Aliases, req.Color, req.Weight, req.Products, req.Bundles); err != nil {
			return classifyIndexErr(err, fault.StoreInvalidTag)
		}
		return nil
	})
}

// DeleteTag deletes a public tag and strips it from all products and bundles.
func (s *Service) DeleteTag(ctx context.Context, owner, repo, tagId string) (wire.StoreOverview, error) {
	return s.mutateDraftIndex(ctx, owner, repo, "store-admin delete tag", func(_ *db.StoreAdminDb, _ db.StoreAdminState, idx *storeindex.Index, _ *localPendingState) error {
		if _, err := storeindex.DeleteTag(idx, tagId); err != nil {
			return fmt.Errorf("%w: %v", fault.NotFound, err)
		}
		return nil
	})
}

// UpdateBundle updates manual product link, display name, country, categories, tags, aliases, and description for one bundle.
func (s *Service) UpdateBundle(ctx context.Context, owner, repo, bundleId string, req wire.StoreBundleUpdateRequest) (wire.StoreOverview, error) {
	return s.mutateDraftIndex(ctx, owner, repo, "store-admin update bundle", func(_ *db.StoreAdminDb, _ db.StoreAdminState, idx *storeindex.Index, _ *localPendingState) error {
		if err := storeindex.UpdateBundleMeta(idx, bundleId, req.ProductId, req.Name, req.Country, req.Categories, req.Tags, req.Aliases, req.Description); err != nil {
			return classifyIndexErr(err, fault.StoreInvalidTag)
		}
		return nil
	})
}

func validateAddOptions(idx storeindex.Index, opts wire.StoreAddOptions) error {
	if pid := strings.TrimSpace(opts.ProductId); pid != "" {
		if _, _, ok := storeindex.FindProduct(idx, pid); !ok {
			return fmt.Errorf("%w: unknown productId %q", fault.StoreInvalidProduct, pid)
		}
	}
	if c := storeindex.NormalizeCountryCode(opts.Country); c != "" && !storeindex.ValidCountryCode(c) {
		return fmt.Errorf("%w: invalid country code %q", fault.InvalidRequest, opts.Country)
	}
	for _, raw := range opts.CategoryIds {
		cid := strings.TrimSpace(raw)
		if cid == "" {
			continue
		}
		if _, _, ok := storeindex.FindCategory(idx, cid); !ok {
			return fmt.Errorf("%w: unknown category id %q", fault.StoreInvalidCategory, cid)
		}
	}
	for _, raw := range opts.TagIds {
		tid := strings.TrimSpace(raw)
		if tid == "" {
			continue
		}
		if _, _, ok := storeindex.FindTag(idx, tid); !ok {
			return fmt.Errorf("%w: unknown tag id %q", fault.StoreInvalidTag, tid)
		}
	}
	return nil
}

func classifyIndexErr(err error, fallback fault.Code) error {
	var prodErr *storeindex.ProductValidationError
	if errors.As(err, &prodErr) {
		return &fault.DetailError{Code: fault.StoreInvalidProduct, Fields: prodErr.MissingFields}
	}
	var catReqErr *storeindex.CategoryRequiredError
	if errors.As(err, &catReqErr) {
		return &fault.DetailError{Code: fault.StoreCategoryRequiredByProducts, Items: catReqErr.ProductIds}
	}
	var bundleAssignedErr *storeindex.BundleAssignedError
	if errors.As(err, &bundleAssignedErr) {
		return &fault.DetailError{Code: fault.StoreBundleAssignedToProduct, Items: bundleAssignedErr.BundleIds}
	}
	switch {
	case errors.Is(err, storeindex.ErrNotFound):
		return fmt.Errorf("%w: %v", fault.NotFound, err)
	case errors.Is(err, storeindex.ErrInvalidProduct):
		return fmt.Errorf("%w: %v", fault.StoreInvalidProduct, err)
	case errors.Is(err, storeindex.ErrInvalidCategory):
		return fmt.Errorf("%w: %v", fault.StoreInvalidCategory, err)
	case errors.Is(err, storeindex.ErrInvalidTag):
		return fmt.Errorf("%w: %v", fault.StoreInvalidTag, err)
	case errors.Is(err, storeindex.ErrInvalidCountry):
		return fmt.Errorf("%w: %v", fault.InvalidRequest, err)
	case errors.Is(err, storeindex.ErrCategoryRequiredByProducts):
		return fmt.Errorf("%w: %v", fault.StoreCategoryRequiredByProducts, err)
	case errors.Is(err, storeindex.ErrBundleAssignedToProduct):
		return fmt.Errorf("%w: %v", fault.StoreBundleAssignedToProduct, err)
	default:
		return fmt.Errorf("%w: %v", fallback, err)
	}
}

func decodePending(raw []byte) (localPendingState, error) {
	if len(raw) == 0 {
		return localPendingState{}, nil
	}
	var out localPendingState
	if err := json.Unmarshal(raw, &out); err != nil {
		return localPendingState{}, fmt.Errorf("storeadmin: decode pending state: %w", err)
	}
	return out, nil
}

func (s *Service) loadLocalWorkingState(st db.StoreAdminState, owner, repo string) (storeindex.Index, localPendingState, error) {
	idx, err := s.currentIndexOrEmpty(st, owner, repo)
	if err != nil {
		return storeindex.Index{}, localPendingState{}, err
	}
	pending, err := decodePending(st.PendingJson)
	if err != nil {
		return storeindex.Index{}, localPendingState{}, err
	}

	targetTag := localWorkingTag(st, idx, s.now())
	oldDraft := ""
	switch {
	case st.DraftTag != "":
		oldDraft = st.DraftTag
	case st.LocalDirty && idx.ReleaseId != "" && idx.ReleaseId != st.LatestTag:
		oldDraft = idx.ReleaseId
	}
	storeindex.RetagDraft(&idx, oldDraft, targetTag)
	return idx, pending, nil
}

func saveLocalOrCleanState(ctx context.Context, storeDb *db.StoreAdminDb, st db.StoreAdminState, idx storeindex.Index, pending localPendingState) error {
	if st.DraftReleaseId == 0 && st.DraftTag == "" && len(pending.UploadAssets) == 0 && len(pending.DeleteAssets) == 0 {
		switch {
		case len(st.LatestIndexYaml) > 0:
			if latestIdx, err := decodeOptionalIndex(st.LatestIndexYaml); err == nil && latestIdx != nil &&
				storeindex.ComputeDiff(latestIdx, idx).IsEmpty() {
				if pending.IconsChanged && slices.Equal(storeindex.ReferencedIcons(*latestIdx), storeindex.ReferencedIcons(idx)) {
					pending.IconsChanged = false
				}
				if !pending.IconsChanged {
					return storeDb.SaveLocalState(ctx, st.LatestIndexYaml, nil, false)
				}
			}
		case st.LatestTag == "" && len(st.LatestIndexYaml) == 0:
			if storeindex.ComputeDiff(nil, idx).IsEmpty() {
				if pending.IconsChanged && len(storeindex.ReferencedIcons(idx)) == 0 {
					pending.IconsChanged = false
				}
				if !pending.IconsChanged {
					return storeDb.SaveLocalState(ctx, nil, nil, false)
				}
			}
		}
	}
	return saveLocalWorkingState(ctx, storeDb, idx, pending)
}

func saveLocalWorkingState(ctx context.Context, storeDb *db.StoreAdminDb, idx storeindex.Index, pending localPendingState) error {
	yamlBytes, err := storeindex.EncodeYaml(idx)
	if err != nil {
		return err
	}
	pendingJson, err := json.Marshal(pending)
	if err != nil {
		return err
	}
	return storeDb.SaveLocalState(ctx, yamlBytes, pendingJson, true)
}

func localWorkingTag(st db.StoreAdminState, idx storeindex.Index, now time.Time) string {
	if st.DraftTag != "" {
		return st.DraftTag
	}
	if st.LocalDirty && idx.ReleaseId != "" && idx.ReleaseId != st.LatestTag {
		return idx.ReleaseId
	}
	var published []string
	if st.LatestTag != "" {
		published = append(published, st.LatestTag)
	}
	return storeindex.NextReleaseId(now, published)
}

func clearStagedIpas(ipaDir string) {
	entries, err := os.ReadDir(ipaDir)
	if err != nil {
		return
	}
	for _, entry := range entries {
		if !entry.IsDir() {
			_ = os.Remove(filepath.Join(ipaDir, entry.Name()))
		}
	}
}

func removeStringItem(items []string, target string) []string {
	for i, item := range items {
		if item == target {
			return slices.Delete(items, i, i+1)
		}
	}
	return items
}

func appendUniqueName(dst []string, name string) []string {
	if name == "" || slices.Contains(dst, name) {
		return dst
	}
	return append(dst, name)
}
