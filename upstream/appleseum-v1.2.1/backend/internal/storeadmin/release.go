package storeadmin

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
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

// Sync refreshes index.v2.yaml, icons, and draft/latest state from GitHub Releases.
func (s *Service) Sync(ctx context.Context, owner, repo string) (wire.StoreOverview, error) {
	end := rawlog.Begin("store-admin sync")
	defer end()
	if err := validateRepo(owner, repo); err != nil {
		return wire.StoreOverview{}, err
	}
	lk, err := s.lockMutation(owner + "/" + repo)
	if err != nil {
		rawlog.Log("store-admin sync error=%s", faultOrError(err))
		return wire.StoreOverview{}, err
	}
	defer lk.mut.Unlock()

	lk.rw.RLock()
	storeDb, token, err := s.requireWriteContext(ctx, owner, repo)
	lk.rw.RUnlock()
	if err != nil {
		rawlog.Log("store-admin sync error=%s", faultOrError(err))
		return wire.StoreOverview{}, err
	}
	defer func() { token = "" }()

	if _, err := s.syncWithReleases(ctx, lk, storeDb, token, owner, repo, nil); err != nil {
		rawlog.Log("store-admin sync error=%s", faultOrError(err))
		return wire.StoreOverview{}, err
	}
	clearStagedIpas(storeDb.IpaDir())
	rawlog.Log("store-admin sync error=none")
	lk.rw.RLock()
	defer lk.rw.RUnlock()
	return s.overviewLocked(ctx, storeDb, owner, repo)
}

// DiscardDraft resets unsent local draft edits and staged IPAs back to the latest synced release,
// deleting any remote GitHub draft release when one exists.
func (s *Service) DiscardDraft(ctx context.Context, owner, repo string) (wire.StoreOverview, error) {
	end := rawlog.Begin("store-admin discard draft")
	defer end()
	if err := validateRepo(owner, repo); err != nil {
		return wire.StoreOverview{}, err
	}
	lk, err := s.lockMutation(owner + "/" + repo)
	if err != nil {
		rawlog.Log("store-admin discard draft error=%s", faultOrError(err))
		return wire.StoreOverview{}, err
	}
	defer lk.mut.Unlock()

	lk.rw.RLock()
	storeDb, err := s.openExistingDb(owner, repo)
	if err != nil {
		lk.rw.RUnlock()
		rawlog.Log("store-admin discard draft error=%s", faultOrError(err))
		return wire.StoreOverview{}, err
	}
	st, err := storeDb.LoadState(ctx)
	lk.rw.RUnlock()
	if err != nil {
		rawlog.Log("store-admin discard draft error=%s", faultOrError(err))
		return wire.StoreOverview{}, err
	}
	if st.DraftReleaseId == 0 && !st.LocalDirty {
		rawlog.Log("store-admin discard draft dirty=false remote=false noop=true")
		lk.rw.RLock()
		defer lk.rw.RUnlock()
		return s.overviewLocked(ctx, storeDb, owner, repo)
	}

	hadRemote := st.DraftReleaseId != 0
	var tok string
	if hadRemote {
		var source wire.StoreTokenSource
		tok, source = s.resolveToken(st, owner, repo)
		if source == wire.StoreTokenNone || tok == "" {
			err := fault.StoreTokenRequired
			if len(st.SealedToken) > 0 {
				err = fault.StoreTokenRejected
			}
			rawlog.Log("store-admin discard draft remote=true error=%s", faultOrError(err))
			return wire.StoreOverview{}, err
		}
		defer func() { tok = "" }()
	}

	latestYaml := st.LatestIndexYaml
	latestTag := st.LatestTag
	latestUrl := st.LatestUrl
	if latestTag != "" && len(latestYaml) == 0 {
		if tok == "" {
			var source wire.StoreTokenSource
			tok, source = s.resolveToken(st, owner, repo)
			if source != wire.StoreTokenNone && tok != "" {
				defer func() { tok = "" }()
			}
		}
		releases, err := s.gh.listReleases(ctx, tok, owner, repo)
		if err != nil {
			rawlog.Log("store-admin discard draft stage=latest-index error=%s", faultOrError(err))
			return wire.StoreOverview{}, err
		}
		_, latestRel, _ := classifyReleases(releases)
		if latestRel != nil {
			latestTag = latestRel.TagName
			latestUrl = latestRel.HtmlUrl
			if idxAsset := findReleaseIndexAsset(latestRel.Assets); idxAsset != nil {
				_, downloadedYaml, err := s.downloadReleaseIndex(ctx, tok, *idxAsset)
				if err != nil {
					rawlog.Log("store-admin discard draft stage=latest-index-download error=%s", faultOrError(err))
					return wire.StoreOverview{}, err
				}
				latestYaml = downloadedYaml
			}
		} else {
			latestTag = ""
			latestUrl = ""
			latestYaml = nil
		}
	}

	if hadRemote {
		if err := s.gh.deleteRelease(ctx, tok, owner, repo, st.DraftReleaseId); err != nil {
			rawlog.Log("store-admin discard draft remote=true error=%s", faultOrError(err))
			return wire.StoreOverview{}, err
		}
	}

	lk.rw.Lock()
	clearStagedIpas(storeDb.IpaDir())
	if err := storeDb.SaveSyncState(ctx, 0, "", "", latestTag, latestUrl, latestYaml, latestYaml, st.SyncedAt); err != nil {
		lk.rw.Unlock()
		rawlog.Log("store-admin discard draft error=%s", faultOrError(err))
		return wire.StoreOverview{}, err
	}
	lk.rw.Unlock()
	if owner == s.defOwner && repo == s.defRepo {
		s.mu.Lock()
		s.defSnapRev = ""
		s.defSnapIdx = nil
		s.mu.Unlock()
	}

	rawlog.Log("store-admin discard draft remote=%t dirty=%t error=none", hadRemote, st.LocalDirty)
	lk.rw.RLock()
	defer lk.rw.RUnlock()
	return s.overviewLocked(ctx, storeDb, owner, repo)
}

// PushDraft uploads staged local IPAs and syncs pending removals, icons, index.v2.zip, legacy index.zip, SHA256SUMS, and Release Notes to GitHub Draft Release.
func (s *Service) PushDraft(ctx context.Context, owner, repo string) (wire.StoreOverview, error) {
	return s.PushDraftWithProgress(ctx, owner, repo, nil)
}

// PushDraftWithProgress behaves like PushDraft while streaming stage and multi-file upload byte progress.
func (s *Service) PushDraftWithProgress(ctx context.Context, owner, repo string, progress func(wire.StoreAddEvent)) (wire.StoreOverview, error) {
	if err := validateRepo(owner, repo); err != nil {
		return wire.StoreOverview{}, err
	}
	lk, err := s.lockMutation(owner + "/" + repo)
	if err != nil {
		rawlog.Log("store-admin push draft error=%s", faultOrError(err))
		return wire.StoreOverview{}, err
	}
	defer lk.mut.Unlock()
	return s.runPushDraftLocked(ctx, lk, owner, repo, progress)
}

func (s *Service) runPushDraftLocked(ctx context.Context, lk *repoMutex, owner, repo string, progress func(wire.StoreAddEvent)) (wire.StoreOverview, error) {
	end := rawlog.Begin("store-admin push draft")
	defer end()
	emit := func(ev wire.StoreAddEvent) {
		if progress != nil {
			progress(ev)
		}
	}

	lk.rw.RLock()
	storeDb, token, err := s.requireWriteContext(ctx, owner, repo)
	if err != nil {
		lk.rw.RUnlock()
		rawlog.Log("store-admin push draft error=%s", faultOrError(err))
		return wire.StoreOverview{}, err
	}
	defer func() { token = "" }()

	st, err := storeDb.LoadState(ctx)
	lk.rw.RUnlock()
	if err != nil {
		rawlog.Log("store-admin push draft error=%s", faultOrError(err))
		return wire.StoreOverview{}, err
	}
	if !st.LocalDirty {
		rawlog.Log("store-admin push draft dirty=false noop=true")
		lk.rw.RLock()
		ov, ovErr := s.overviewLocked(ctx, storeDb, owner, repo)
		lk.rw.RUnlock()
		ov.Push = nil
		return ov, ovErr
	}
	idx, err := s.currentIndexOrEmpty(st, owner, repo)
	if err != nil {
		rawlog.Log("store-admin push draft error=%s", faultOrError(err))
		return wire.StoreOverview{}, err
	}
	pending, err := decodePending(st.PendingJson)
	if err != nil {
		return wire.StoreOverview{}, err
	}

	assetsToUpload := slices.Clone(pending.UploadAssets)
	stagedSizes := make([]int64, len(assetsToUpload))
	for i, assetName := range assetsToUpload {
		info, statErr := os.Stat(filepath.Join(storeDb.IpaDir(), assetName))
		if statErr != nil || !info.Mode().IsRegular() {
			rawlog.Log("store-admin push draft missing_staged=%d error=%s", i, fault.MissingPackage)
			return wire.StoreOverview{}, fault.MissingPackage
		}
		stagedSizes[i] = info.Size()
	}

	emit(wire.StoreAddEvent{Stage: wire.StoreAddSyncing})
	releases, err := s.gh.listReleases(ctx, token, owner, repo)
	if err != nil {
		rawlog.Log("store-admin push draft stage=list error=%s", faultOrError(err))
		return wire.StoreOverview{}, err
	}
	draftRel, latestRel, publishedTags := classifyReleases(releases)
	var remoteDraftId int64
	var remoteDraftTag, remoteLatestTag, remoteLatestUrl string
	if draftRel != nil {
		remoteDraftId = draftRel.Id
		remoteDraftTag = draftRel.TagName
	}
	if latestRel != nil {
		remoteLatestTag = latestRel.TagName
		remoteLatestUrl = latestRel.HtmlUrl
	}

	uninitialized := st.SyncedAt == "" && st.DraftReleaseId == 0
	if (!uninitialized && (remoteDraftId != st.DraftReleaseId || remoteDraftTag != st.DraftTag || remoteLatestTag != st.LatestTag)) ||
		(uninitialized && (remoteDraftId != 0 || remoteLatestTag != "")) {
		rawlog.Log("store-admin push draft error=%s", fault.StoreSyncConflict)
		return wire.StoreOverview{}, fault.StoreSyncConflict
	}

	latestIdx, latestYaml, err := s.ensureLatestIndex(ctx, lk, storeDb, token, st, latestRel)
	if err != nil {
		rawlog.Log("store-admin push draft stage=latest-index error=%s", faultOrError(err))
		return wire.StoreOverview{}, err
	}
	diff := storeindex.ComputeDiff(latestIdx, idx)
	if draftRel == nil && len(pending.UploadAssets) == 0 && len(pending.DeleteAssets) == 0 && diff.IsEmpty() && pending.IconsChanged {
		if latestIdx != nil && slices.Equal(storeindex.ReferencedIcons(*latestIdx), storeindex.ReferencedIcons(idx)) {
			pending.IconsChanged = false
		} else if latestIdx == nil && len(storeindex.ReferencedIcons(idx)) == 0 {
			pending.IconsChanged = false
		}
	}

	if draftRel == nil && len(pending.UploadAssets) == 0 && len(pending.DeleteAssets) == 0 &&
		diff.IsEmpty() && !pending.IconsChanged {
		cleanYaml := latestYaml
		if len(cleanYaml) == 0 && remoteLatestTag != "" {
			cleanIdx := idx.Clone()
			cleanIdx.ReleaseId = remoteLatestTag
			encoded, err := storeindex.EncodeYaml(cleanIdx)
			if err != nil {
				return wire.StoreOverview{}, err
			}
			cleanYaml = encoded
		}
		lk.rw.Lock()
		err = storeDb.SaveSyncState(ctx, 0, "", "", remoteLatestTag, remoteLatestUrl, cleanYaml, latestYaml, s.now().UTC().Format(time.RFC3339))
		lk.rw.Unlock()
		if err != nil {
			return wire.StoreOverview{}, err
		}
		clearStagedIpas(storeDb.IpaDir())
		lk.rw.RLock()
		ov, ovErr := s.overviewLocked(ctx, storeDb, owner, repo)
		lk.rw.RUnlock()
		ov.Push = nil
		return ov, ovErr
	}

	nextTag := storeindex.NextReleaseId(s.now(), publishedTags)
	oldLocalTag := ""
	if idx.ReleaseId != "" && idx.ReleaseId != remoteLatestTag {
		oldLocalTag = idx.ReleaseId
	}

	if draftRel == nil {
		storeindex.RetagDraft(&idx, oldLocalTag, nextTag)
		if st.DraftTag != "" && st.DraftTag != oldLocalTag && st.DraftTag != nextTag {
			storeindex.RetagDraft(&idx, st.DraftTag, nextTag)
		}
		created, err := s.gh.createDraftRelease(ctx, token, owner, repo, nextTag, nextTag, storeindex.FormatReleaseNotes(idx, latestIdx, diff))
		if err != nil {
			rawlog.Log("store-admin push draft stage=create-draft error=%s", faultOrError(err))
			return wire.StoreOverview{}, err
		}
		draftRel = &created
		lk.rw.Lock()
		ptrErr := storeDb.SaveDraftPointer(ctx, created.Id, created.TagName, created.HtmlUrl)
		if ptrErr == nil && (oldLocalTag != nextTag || st.DraftTag != "" && st.DraftTag != nextTag) {
			ptrErr = saveLocalWorkingState(ctx, storeDb, idx, pending)
		}
		lk.rw.Unlock()
		if ptrErr != nil {
			return wire.StoreOverview{}, ptrErr
		}
	} else {
		// Keep version File.Path entries aligned with draftRel.TagName until commitDraftLocked retags the GitHub draft release.
		storeindex.RetagDraft(&idx, oldLocalTag, draftRel.TagName)
		if oldLocalTag != "" && oldLocalTag != draftRel.TagName {
			lk.rw.Lock()
			saveErr := saveLocalWorkingState(ctx, storeDb, idx, pending)
			lk.rw.Unlock()
			if saveErr != nil {
				return wire.StoreOverview{}, saveErr
			}
		}
	}

	totalFiles := len(assetsToUpload)
	for i, assetName := range assetsToUpload {
		fileIdx := i + 1
		totalSize := stagedSizes[i]
		assetPath := filepath.Join(storeDb.IpaDir(), assetName)
		emit(wire.StoreAddEvent{
			Stage:     wire.StoreAddUploading,
			Progress:  0,
			Sent:      0,
			Total:     totalSize,
			FileIndex: fileIdx,
			FileCount: totalFiles,
		})
		upEnd := rawlog.Begin("store-admin upload ipa asset")
		upErr := s.replaceDraftAssetWithProgress(ctx, token, owner, repo, draftRel, assetName, "application/octet-stream", assetPath, func(sent, total int64) {
			pct := 0
			if total > 0 {
				pct = min(99, int(sent*100/total))
			}
			emit(wire.StoreAddEvent{
				Stage:     wire.StoreAddUploading,
				Progress:  pct,
				Sent:      sent,
				Total:     total,
				FileIndex: fileIdx,
				FileCount: totalFiles,
			})
		})
		upEnd()
		rawlog.Log("store-admin upload ipa asset file=%d/%d size=%d error=%s", fileIdx, totalFiles, totalSize, faultOrError(upErr))
		if upErr != nil {
			return wire.StoreOverview{}, upErr
		}

		pending.UploadAssets = removeStringItem(pending.UploadAssets, assetName)
		lk.rw.Lock()
		saveErr := saveLocalWorkingState(ctx, storeDb, idx, pending)
		lk.rw.Unlock()
		if saveErr != nil {
			return wire.StoreOverview{}, saveErr
		}
		_ = os.Remove(assetPath)
	}

	emit(wire.StoreAddEvent{Stage: wire.StoreAddUpdating})
	deletedCount := len(pending.DeleteAssets)
	for _, assetName := range slices.Clone(pending.DeleteAssets) {
		if err := s.deleteAssetByName(ctx, token, owner, repo, draftRel, assetName); err != nil {
			rawlog.Log("store-admin push draft stage=delete-asset error=%s", faultOrError(err))
			return wire.StoreOverview{}, err
		}
		pending.DeleteAssets = removeStringItem(pending.DeleteAssets, assetName)
		lk.rw.Lock()
		saveErr := saveLocalWorkingState(ctx, storeDb, idx, pending)
		lk.rw.Unlock()
		if saveErr != nil {
			return wire.StoreOverview{}, saveErr
		}
	}

	storeindex.RetagDraft(&idx, draftRel.TagName, nextTag)
	if err := s.commitDraftLocked(ctx, lk, storeDb, token, owner, repo, draftRel, remoteLatestTag, remoteLatestUrl, nextTag, &idx, latestIdx, latestYaml, pending.IconsChanged); err != nil {
		rawlog.Log("store-admin push draft stage=commit error=%s", faultOrError(err))
		return wire.StoreOverview{}, err
	}
	clearStagedIpas(storeDb.IpaDir())
	rawlog.Log("store-admin push draft release_id=%q uploaded=%d deleted=%d error=none", nextTag, totalFiles, deletedCount)
	lk.rw.RLock()
	ov, ovErr := s.overviewLocked(ctx, storeDb, owner, repo)
	lk.rw.RUnlock()
	ov.Push = nil
	return ov, ovErr
}

// Publish updates the draft release tag/indexes to today's YYYY-MM-DD-NNN and publishes it as latest.
func (s *Service) Publish(ctx context.Context, owner, repo string) (wire.StorePublishResult, error) {
	end := rawlog.Begin("store-admin publish")
	defer end()
	if err := validateRepo(owner, repo); err != nil {
		return wire.StorePublishResult{}, err
	}
	lk, err := s.lockMutation(owner + "/" + repo)
	if err != nil {
		rawlog.Log("store-admin publish error=%s", faultOrError(err))
		return wire.StorePublishResult{}, err
	}
	defer lk.mut.Unlock()

	lk.rw.RLock()
	storeDb, token, err := s.requireWriteContext(ctx, owner, repo)
	if err != nil {
		lk.rw.RUnlock()
		rawlog.Log("store-admin publish error=%s", faultOrError(err))
		return wire.StorePublishResult{}, err
	}
	defer func() { token = "" }()

	st, err := storeDb.LoadState(ctx)
	lk.rw.RUnlock()
	if err != nil {
		rawlog.Log("store-admin publish error=%s", faultOrError(err))
		return wire.StorePublishResult{}, err
	}
	if st.LocalDirty {
		rawlog.Log("store-admin publish error=%s", fault.StoreLocalChanges)
		return wire.StorePublishResult{}, fault.StoreLocalChanges
	}

	releases, err := s.gh.listReleases(ctx, token, owner, repo)
	if err != nil {
		rawlog.Log("store-admin publish error=%s", faultOrError(err))
		return wire.StorePublishResult{}, err
	}
	draftRel, latestRel, publishedTags := classifyReleases(releases)
	if draftRel == nil {
		rawlog.Log("store-admin publish error=%s", fault.StoreNoDraft)
		return wire.StorePublishResult{}, fault.StoreNoDraft
	}
	var remoteLatestTag string
	if latestRel != nil {
		remoteLatestTag = latestRel.TagName
	}
	if st.SyncedAt == "" || draftRel.Id != st.DraftReleaseId || draftRel.TagName != st.DraftTag || remoteLatestTag != st.LatestTag {
		if _, err := s.syncWithReleases(ctx, lk, storeDb, token, owner, repo, releases); err != nil {
			rawlog.Log("store-admin publish error=%s", faultOrError(err))
			return wire.StorePublishResult{}, err
		}
		lk.rw.RLock()
		st, err = storeDb.LoadState(ctx)
		lk.rw.RUnlock()
		if err != nil {
			return wire.StorePublishResult{}, err
		}
	}
	idx, err := s.currentIndexOrEmpty(st, owner, repo)
	if err != nil {
		rawlog.Log("store-admin publish error=%s", faultOrError(err))
		return wire.StorePublishResult{}, err
	}
	latestIdx, _, err := s.ensureLatestIndex(ctx, lk, storeDb, token, st, latestRel)
	if err != nil {
		rawlog.Log("store-admin publish error=%s", faultOrError(err))
		return wire.StorePublishResult{}, err
	}
	diff := storeindex.ComputeDiff(latestIdx, idx)

	nextTag := storeindex.NextReleaseId(s.now(), publishedTags)
	publishTime := s.now().UTC().Format(time.RFC3339)
	stamped := storeindex.StampPublishedAt(&idx, publishTime)
	notes := storeindex.FormatReleaseNotes(idx, latestIdx, diff)
	retagged := false
	needMetaRefresh := stamped > 0 ||
		draftRel.TagName != nextTag ||
		idx.ReleaseId != nextTag ||
		findAsset(draftRel.Assets, storeindex.IndexArchiveFilename) == nil ||
		findAsset(draftRel.Assets, storeindex.LegacyIndexArchiveFilename) == nil ||
		findAsset(draftRel.Assets, storeindex.ChecksumsFilename) == nil
	if needMetaRefresh {
		if idx.ReleaseId != nextTag {
			storeindex.RetagDraft(&idx, idx.ReleaseId, nextTag)
		}
		if draftRel.TagName != nextTag {
			retagged = true
			storeindex.RetagDraft(&idx, draftRel.TagName, nextTag)
			notes = storeindex.FormatReleaseNotes(idx, latestIdx, diff)
			draftTrue := true
			retaggedDraft, err := s.gh.updateRelease(ctx, token, owner, repo, draftRel.Id, nextTag, nextTag, notes, &draftTrue)
			if err != nil {
				rawlog.Log("store-admin publish release_id=%q retagged=%t error=%s", nextTag, retagged, faultOrError(err))
				return wire.StorePublishResult{}, s.classifyPublishError(ctx, token, owner, repo, err)
			}
			retaggedDraft.Assets = draftRel.Assets
			draftRel = &retaggedDraft
		} else {
			notes = storeindex.FormatReleaseNotes(idx, latestIdx, diff)
		}
		if err := s.commitDraftMetaOnly(ctx, token, owner, repo, draftRel, nextTag, &idx); err != nil {
			rawlog.Log("store-admin publish release_id=%q retagged=%t error=%s", nextTag, retagged, faultOrError(err))
			return wire.StorePublishResult{}, err
		}
	}

	publishFlag := false
	published, err := s.gh.updateRelease(ctx, token, owner, repo, draftRel.Id, nextTag, nextTag, notes, &publishFlag)
	if err != nil {
		err = s.classifyPublishError(ctx, token, owner, repo, err)
		rawlog.Log("store-admin publish release_id=%q retagged=%t error=%s", nextTag, retagged, faultOrError(err))
		return wire.StorePublishResult{}, err
	}
	yamlBytes, err := storeindex.EncodeYaml(idx)
	if err != nil {
		rawlog.Log("store-admin publish release_id=%q retagged=%t error=%s", nextTag, retagged, faultOrError(err))
		return wire.StorePublishResult{}, err
	}
	lk.rw.Lock()
	err = storeDb.SaveSyncState(ctx, 0, "", "", nextTag, published.HtmlUrl, yamlBytes, yamlBytes, s.now().UTC().Format(time.RFC3339))
	lk.rw.Unlock()
	if err != nil {
		rawlog.Log("store-admin publish release_id=%q retagged=%t error=%s", nextTag, retagged, faultOrError(err))
		return wire.StorePublishResult{}, err
	}
	rawlog.Log("store-admin publish release_id=%q retagged=%t bundles=%d error=none", nextTag, retagged, len(idx.Bundles))
	return wire.StorePublishResult{
		ReleaseId: nextTag,
		Url:       published.HtmlUrl,
	}, nil
}

func (s *Service) classifyPublishError(ctx context.Context, token, owner, repo string, err error) error {
	var apiErr *githubApiError
	if errors.As(err, &apiErr) && (apiErr.Status == http.StatusUnprocessableEntity || apiErr.Status == http.StatusConflict) {
		if empty, checkErr := s.gh.repoIsEmpty(ctx, token, owner, repo); checkErr == nil && empty {
			return fmt.Errorf("%w: %v", fault.StoreRepoEmpty, err)
		}
	}
	return err
}

func (s *Service) syncWithReleases(ctx context.Context, lk *repoMutex, storeDb *db.StoreAdminDb, token, owner, repo string, releases []githubRelease) ([]githubRelease, error) {
	if releases == nil {
		var err error
		releases, err = s.gh.listReleases(ctx, token, owner, repo)
		if err != nil {
			return nil, err
		}
	}
	draftRel, latestRel, publishedTags := classifyReleases(releases)

	var latestIdx *storeindex.Index
	var latestYaml []byte
	if latestRel != nil {
		if idxAsset := findReleaseIndexAsset(latestRel.Assets); idxAsset != nil {
			parsed, yamlBytes, err := s.downloadReleaseIndex(ctx, token, *idxAsset)
			if err != nil {
				return nil, err
			}
			latestIdx = &parsed
			latestYaml = yamlBytes
		}
	}

	var activeRel *githubRelease
	var activeIdx storeindex.Index
	var activeYaml []byte
	switch {
	case draftRel != nil && findReleaseIndexAsset(draftRel.Assets) != nil:
		activeRel = draftRel
		idxAsset := findReleaseIndexAsset(draftRel.Assets)
		parsed, draftYaml, err := s.downloadReleaseIndex(ctx, token, *idxAsset)
		if err != nil {
			return nil, err
		}
		activeIdx = parsed
		activeYaml = draftYaml
	case latestIdx != nil:
		activeRel = latestRel
		activeIdx = *latestIdx
		activeYaml = latestYaml
	default:
		nextTag := storeindex.NextReleaseId(s.now(), publishedTags)
		activeIdx = newEmptyIndex(owner, repo, nextTag)
	}

	var iconsMap map[string][]byte
	if activeRel != nil {
		if iconsAsset := findAsset(activeRel.Assets, storeindex.IconsArchiveFilename); iconsAsset != nil {
			iconsRaw, err := s.gh.downloadAsset(ctx, token, *iconsAsset)
			if err != nil {
				return nil, err
			}
			iconsMap, err = storeindex.ReadIconsZip(iconsRaw)
			if err != nil {
				return nil, err
			}
		}
	}

	yamlBytes := activeYaml
	if len(yamlBytes) == 0 {
		encoded, err := storeindex.EncodeYaml(activeIdx)
		if err != nil {
			return nil, err
		}
		yamlBytes = encoded
	}
	var draftId int64
	var draftTag, draftUrl, latestTag, latestUrl string
	if draftRel != nil {
		draftId = draftRel.Id
		draftTag = draftRel.TagName
		draftUrl = draftRel.HtmlUrl
	}
	if latestRel != nil {
		latestTag = latestRel.TagName
		latestUrl = latestRel.HtmlUrl
	}

	lk.rw.Lock()
	defer lk.rw.Unlock()
	cachedIcons := 0
	for name, pngBytes := range iconsMap {
		if err := fsutil.WriteFileAtomic(filepath.Join(storeDb.IconsDir(), name), pngBytes); err != nil {
			return nil, err
		}
		cachedIcons++
	}
	metaItems := make([]db.StoreVersionMeta, 0)
	for _, b := range activeIdx.Bundles {
		for _, ver := range b.Versions {
			metaItems = append(metaItems, db.StoreVersionMeta{
				BundleId:   b.Id,
				CdHash:     ver.CdHash,
				AppId:      b.AppStoreId,
				Name:       b.Name,
				ArtistName: b.DeveloperName,
				ArtistId:   b.DeveloperId,
				Icon:       b.Icon,
			})
		}
	}
	if err := storeDb.BackfillVersionMeta(ctx, metaItems); err != nil {
		return nil, err
	}
	rawlog.Log("store-admin sync state bundles=%d products=%d categories=%d tags=%d icons_cached=%d has_draft=%t draft=%q latest=%q",
		len(activeIdx.Bundles), len(activeIdx.Products), len(activeIdx.Categories), len(activeIdx.Tags), cachedIcons, draftRel != nil, draftTag, latestTag)
	if err := storeDb.SaveSyncState(ctx, draftId, draftTag, draftUrl, latestTag, latestUrl, yamlBytes, latestYaml, s.now().UTC().Format(time.RFC3339)); err != nil {
		return nil, err
	}
	return releases, nil
}

func (s *Service) downloadReleaseIndex(ctx context.Context, token string, asset githubAsset) (storeindex.Index, []byte, error) {
	zipRaw, err := s.gh.downloadAsset(ctx, token, asset)
	if err != nil {
		return storeindex.Index{}, nil, err
	}
	parsed, err := storeindex.ReadIndexZip(zipRaw)
	if err != nil {
		return storeindex.Index{}, nil, err
	}
	yamlBytes, err := storeindex.EncodeYaml(parsed)
	if err != nil {
		return storeindex.Index{}, nil, err
	}
	return parsed, yamlBytes, nil
}

func (s *Service) ensureLatestIndex(ctx context.Context, lk *repoMutex, storeDb *db.StoreAdminDb, token string, st db.StoreAdminState, latestRel *githubRelease) (*storeindex.Index, []byte, error) {
	if len(st.LatestIndexYaml) > 0 {
		parsed, err := storeindex.DecodeYaml(st.LatestIndexYaml)
		if err == nil {
			return &parsed, st.LatestIndexYaml, nil
		}
		if !errors.Is(err, storeindex.ErrLegacyFormatVersion) {
			return nil, nil, err
		}
	}
	if latestRel == nil {
		return nil, nil, nil
	}
	idxAsset := findReleaseIndexAsset(latestRel.Assets)
	if idxAsset == nil {
		return nil, nil, nil
	}
	parsed, latestYaml, err := s.downloadReleaseIndex(ctx, token, *idxAsset)
	if err != nil {
		return nil, nil, err
	}
	lk.rw.Lock()
	err = storeDb.SaveLatestIndex(ctx, latestYaml)
	lk.rw.Unlock()
	if err != nil {
		return nil, nil, err
	}
	return &parsed, latestYaml, nil
}

func (s *Service) commitDraftLocked(ctx context.Context, lk *repoMutex, storeDb *db.StoreAdminDb, token, owner, repo string, draftRel *githubRelease, latestTag, latestUrl, releaseId string, idx, latestIdx *storeindex.Index, latestYaml []byte, iconsMayHaveChanged bool) error {
	end := rawlog.Begin("store-admin commit draft")
	defer end()

	referenced := storeindex.ReferencedIcons(*idx)
	iconsAsset := findAsset(draftRel.Assets, storeindex.IconsArchiveFilename)
	needIconsUpload := len(referenced) > 0 && (iconsMayHaveChanged || iconsAsset == nil || idx.IconsSha256 == "")
	iconsUploaded := false
	var iconsSize uint64

	if len(referenced) == 0 {
		idx.IconsSha256 = ""
		if iconsAsset != nil {
			if err := s.gh.deleteAsset(ctx, token, owner, repo, iconsAsset.Id); err != nil {
				rawlog.Log("store-admin commit draft release_id=%q error=%s", releaseId, faultOrError(err))
				return err
			}
			draftRel.Assets = slices.DeleteFunc(draftRel.Assets, func(a githubAsset) bool {
				return a.Name == storeindex.IconsArchiveFilename
			})
		}
	} else if needIconsUpload {
		lk.rw.RLock()
		iconsMap, err := loadIconsMap(storeDb.IconsDir(), referenced)
		lk.rw.RUnlock()
		if err != nil {
			rawlog.Log("store-admin commit draft release_id=%q error=%s", releaseId, faultOrError(err))
			return err
		}
		iconsZip, af, err := storeindex.BuildIconsZip(iconsMap, referenced)
		if err != nil {
			rawlog.Log("store-admin commit draft release_id=%q error=%s", releaseId, faultOrError(err))
			return err
		}
		if idx.IconsSha256 != af.Sha256 || iconsAsset == nil {
			if err := s.replaceDraftAssetBytes(ctx, token, owner, repo, draftRel, storeindex.IconsArchiveFilename, "application/zip", iconsZip); err != nil {
				rawlog.Log("store-admin commit draft release_id=%q error=%s", releaseId, faultOrError(err))
				return err
			}
			iconsUploaded = true
		}
		idx.IconsSha256 = af.Sha256
		iconsSize = af.Size
	} else if iconsAsset != nil && iconsAsset.Size > 0 {
		iconsSize = uint64(iconsAsset.Size)
	}

	yamlBytes, err := s.uploadDraftIndexes(ctx, token, owner, repo, draftRel, releaseId, idx, iconsSize)
	if err != nil {
		rawlog.Log("store-admin commit draft release_id=%q error=%s", releaseId, faultOrError(err))
		return err
	}

	diff := storeindex.ComputeDiff(latestIdx, *idx)
	notes := storeindex.FormatReleaseNotes(*idx, latestIdx, diff)
	updated, err := s.gh.updateRelease(ctx, token, owner, repo, draftRel.Id, releaseId, releaseId, notes, nil)
	if err != nil {
		rawlog.Log("store-admin commit draft release_id=%q error=%s", releaseId, faultOrError(err))
		return err
	}
	lk.rw.Lock()
	err = storeDb.SaveSyncState(ctx, updated.Id, updated.TagName, updated.HtmlUrl, latestTag, latestUrl, yamlBytes, latestYaml, s.now().UTC().Format(time.RFC3339))
	lk.rw.Unlock()
	rawlog.Log("store-admin commit draft release_id=%q icons_uploaded=%t bundles=%d error=%s", releaseId, iconsUploaded, len(idx.Bundles), faultOrError(err))
	return err
}

func (s *Service) commitDraftMetaOnly(ctx context.Context, token, owner, repo string, draftRel *githubRelease, releaseId string, idx *storeindex.Index) error {
	var iconsSize uint64
	if iconsAsset := findAsset(draftRel.Assets, storeindex.IconsArchiveFilename); iconsAsset != nil && iconsAsset.Size > 0 {
		iconsSize = uint64(iconsAsset.Size)
	}
	_, err := s.uploadDraftIndexes(ctx, token, owner, repo, draftRel, releaseId, idx, iconsSize)
	return err
}

func (s *Service) uploadDraftIndexes(ctx context.Context, token, owner, repo string, draftRel *githubRelease, releaseId string, idx *storeindex.Index, iconsSize uint64) ([]byte, error) {
	indexZip, yamlBytes, err := storeindex.BuildIndexZip(*idx)
	if err != nil {
		return nil, err
	}
	if err := s.replaceDraftAssetBytes(ctx, token, owner, repo, draftRel, storeindex.IndexArchiveFilename, "application/zip", indexZip); err != nil {
		return nil, err
	}

	legacyZip, _, err := storeindex.BuildLegacyIndexZip(*idx, iconsSize)
	if err != nil {
		return nil, err
	}
	if err := s.replaceDraftAssetBytes(ctx, token, owner, repo, draftRel, storeindex.LegacyIndexArchiveFilename, "application/zip", legacyZip); err != nil {
		return nil, err
	}

	sumsBytes := storeindex.FormatChecksums(collectDraftChecksums(*idx, releaseId, indexZip, legacyZip))
	if err := s.replaceDraftAssetBytes(ctx, token, owner, repo, draftRel, storeindex.ChecksumsFilename, "text/plain; charset=utf-8", sumsBytes); err != nil {
		return nil, err
	}
	return yamlBytes, nil
}

func (s *Service) replaceDraftAssetWithProgress(ctx context.Context, token, owner, repo string, draftRel *githubRelease, name, contentType, filePath string, onProgress func(sent, total int64)) error {
	if err := s.deleteAssetByName(ctx, token, owner, repo, draftRel, name); err != nil {
		return err
	}
	f, err := os.Open(filePath)
	if err != nil {
		return err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return err
	}
	uploaded, err := s.gh.uploadAssetWithProgress(ctx, token, draftRel.UploadUrl, name, contentType, f, info.Size(), onProgress)
	if err != nil {
		return err
	}
	draftRel.Assets = append(draftRel.Assets, uploaded)
	return nil
}

func (s *Service) replaceDraftAssetBytes(ctx context.Context, token, owner, repo string, draftRel *githubRelease, name, contentType string, data []byte) error {
	if err := s.deleteAssetByName(ctx, token, owner, repo, draftRel, name); err != nil {
		return err
	}
	uploaded, err := s.gh.uploadAsset(ctx, token, draftRel.UploadUrl, name, contentType, bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return err
	}
	draftRel.Assets = append(draftRel.Assets, uploaded)
	return nil
}

func (s *Service) deleteAssetByName(ctx context.Context, token, owner, repo string, rel *githubRelease, name string) error {
	for i := len(rel.Assets) - 1; i >= 0; i-- {
		if rel.Assets[i].Name != name {
			continue
		}
		if err := s.gh.deleteAsset(ctx, token, owner, repo, rel.Assets[i].Id); err != nil {
			return err
		}
		rel.Assets = slices.Delete(rel.Assets, i, i+1)
	}
	return nil
}

func newEmptyIndex(owner, repo, releaseId string) storeindex.Index {
	slug := owner + "/" + repo
	meta := storeindex.StoreMeta{
		Id:       slug,
		Name:     repo,
		Homepage: "https://github.com/" + slug,
		FilesUrl: "https://github.com/" + slug + "/releases/download",
	}
	if slug == storeindex.DefStoreId {
		meta.Name = storeindex.DefStoreName
		meta.Description = storeindex.DefStoreDescription
		meta.Homepage = storeindex.DefStoreHomepage
		meta.FilesUrl = storeindex.DefStoreFilesUrl
	}
	return storeindex.Index{
		Version:   storeindex.FormatVersion,
		Store:     meta,
		ReleaseId: releaseId,
		Bundles:   []storeindex.Bundle{},
	}
}

func classifyReleases(releases []githubRelease) (draft *githubRelease, latest *githubRelease, publishedTags []string) {
	for i := range releases {
		r := &releases[i]
		if r.Draft {
			if draft == nil {
				draft = r
			}
			continue
		}
		publishedTags = append(publishedTags, r.TagName)
		if !r.Prerelease && latest == nil {
			latest = r
		}
	}
	if latest == nil {
		for i := range releases {
			if !releases[i].Draft {
				latest = &releases[i]
				break
			}
		}
	}
	return draft, latest, publishedTags
}

func findReleaseIndexAsset(assets []githubAsset) *githubAsset {
	return findAsset(assets, storeindex.IndexArchiveFilename)
}

func findAsset(assets []githubAsset, name string) *githubAsset {
	for i := range assets {
		if assets[i].Name == name {
			return &assets[i]
		}
	}
	return nil
}

func loadIconsMap(iconsDir string, names []string) (map[string][]byte, error) {
	out := make(map[string][]byte, len(names))
	for _, name := range names {
		raw, err := os.ReadFile(filepath.Join(iconsDir, name))
		if err != nil {
			return nil, fmt.Errorf("missing cached icon %s (run Sync first): %w", name, err)
		}
		out[name] = raw
	}
	return out, nil
}

func collectDraftChecksums(idx storeindex.Index, releaseId string, indexZip, legacyZip []byte) map[string]string {
	sums := map[string]string{
		storeindex.IndexArchiveFilename:       sha256Hex(indexZip),
		storeindex.LegacyIndexArchiveFilename: sha256Hex(legacyZip),
	}
	if idx.IconsSha256 != "" {
		sums[storeindex.IconsArchiveFilename] = idx.IconsSha256
	}
	prefix := releaseId + "/"
	for _, b := range idx.Bundles {
		for _, ver := range b.Versions {
			if name, ok := strings.CutPrefix(ver.File.Path, prefix); ok {
				sums[name] = ver.File.Sha256
			}
		}
	}
	return sums
}
