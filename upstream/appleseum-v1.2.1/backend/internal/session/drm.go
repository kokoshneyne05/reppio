package session

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/hyperion-cs/appleseum/applekit"
	"github.com/hyperion-cs/appleseum/applekit/ipa"

	"appleseum/backend/internal/account"
	"appleseum/backend/internal/db"
	"appleseum/backend/internal/fault"
	"appleseum/backend/internal/library"
	"appleseum/backend/internal/rawlog"
	"appleseum/backend/internal/wire"
)

const (
	drmFetchTimeout     = 2 * time.Minute
	oneTimeChallengeTtl = 5 * time.Minute
)

type drmState struct {
	running          bool
	owner            string
	done             chan struct{}
	autoCheckedOwner string
}

func fairPlayKeys(entries []account.DrmKeyEntry) ([]applekit.FairPlayKey, func()) {
	keys := make([]applekit.FairPlayKey, len(entries))
	for i, k := range entries {
		keys[i] = applekit.FairPlayKey{KeyId: k.KeyId, ModelKey: k.ModelKey}
	}
	return keys, func() {
		for i := range keys {
			keys[i].Clear()
		}
	}
}

// WaitDrm waits for any in-flight FairPlay DRM key acquisition for this workspace
// until it finishes or ctx expires.
func (w *Workspace) WaitDrm(ctx context.Context) error {
	w.mu.Lock()
	done := w.drm.done
	running := w.drm.running
	w.mu.Unlock()
	if !running || done == nil {
		return nil
	}
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (w *Workspace) startDrmFetch(owner, label string, force bool) bool {
	fetcher, ok := w.r.cfg.Apple.(account.FairPlayFetcher)
	if !ok {
		return false
	}
	if !force {
		if ready, err := w.r.db.HasReadyDrmKey(w.ctx, w.Id, owner); err == nil && ready {
			return false
		}
	}
	w.mu.Lock()
	if w.identity == nil || w.identity.Owner != owner || w.accountCtx.Err() != nil || w.drm.running {
		w.mu.Unlock()
		return false
	}
	if !w.retainSecrets() {
		w.mu.Unlock()
		return false
	}
	done := make(chan struct{})
	w.drm = drmState{running: true, owner: owner, done: done, autoCheckedOwner: owner}
	epoch := w.accountCtx
	w.mu.Unlock()

	w.wg.Go(func() {
		defer rawlog.Begin("drm fetch")()
		defer w.releaseSecrets()
		defer func() {
			w.mu.Lock()
			if w.drm.owner == owner && w.drm.done == done {
				w.drm.running = false
				w.drm.owner = ""
				w.drm.done = nil
			}
			close(done)
			w.mu.Unlock()
		}()

		if !force {
			ready, err := w.r.db.HasReadyDrmKey(epoch, w.Id, owner)
			if err == nil && ready {
				return
			}
		}
		if err := w.r.db.MarkDrmKeyStatus(epoch, w.Id, owner, label, wire.DrmPending, ""); err != nil && epoch.Err() == nil {
			w.r.cfg.Report("drm_status", err)
		}

		markStatus := func(status wire.DrmKeyStatus, code fault.Code) {
			if epoch.Err() != nil || w.ctx.Err() != nil {
				return
			}
			if err := w.r.db.MarkDrmKeyStatus(epoch, w.Id, owner, label, status, code); err != nil && epoch.Err() == nil {
				w.r.cfg.Report("drm_status", err)
			}
		}

		ctx, cancel := context.WithTimeout(epoch, drmFetchTimeout)
		defer cancel()
		if err := w.apple.Lock(ctx); err != nil {
			rawlog.Log("drm fetch lock error=%s", rawlog.Error(err))
			markStatus(wire.DrmFailed, fault.DrmUnavailable)
			return
		}
		defer w.apple.Unlock()

		var fetched applekit.FairPlayAccountKeys
		err := w.callWithAuth(ctx, func(auth *applekit.Authenticator, s account.Session) error {
			var fetchErr error
			fetched, fetchErr = fetcher.FetchFairPlayKeys(ctx, auth, s)
			return fetchErr
		})
		defer fetched.Clear()
		if err != nil {
			status, code := classifyDrmFetchFailure(err)
			rawlog.Log("drm fetch failed status=%s code=%s error=%s", status, code, rawlog.Error(err))
			markStatus(status, code)
			return
		}

		sessionKey := w.sessionKey()
		defer clear(sessionKey)
		if len(sessionKey) != account.KeySize {
			rawlog.Log("drm fetch failed code=%s", fault.SessionKeyRequired)
			markStatus(wire.DrmFailed, fault.SessionKeyRequired)
			return
		}

		if _, code := w.storeFetchedDrmKeys(epoch, sessionKey, owner, label, wire.DrmSourceAuto, fetched); code != "" {
			rawlog.Log("drm fetch store failed code=%s", code)
			markStatus(wire.DrmFailed, code)
		} else {
			rawlog.Log("drm fetch ready keys=%d", len(fetched.Keys))
		}
	})
	return true
}

func (w *Workspace) maybeStartAutoDrmFetch(ctx context.Context, owner, label string) {
	if _, ok := w.r.cfg.Apple.(account.FairPlayFetcher); !ok {
		return
	}
	_, err := w.r.db.GetDrmKey(ctx, w.Id, owner)
	if err == nil {
		return
	}
	if !fault.Is(err, fault.NotFound) {
		w.mu.Lock()
		if w.drm.autoCheckedOwner == owner {
			w.drm.autoCheckedOwner = ""
		}
		w.mu.Unlock()
		return
	}
	w.startDrmFetch(owner, label, false)
}

func (w *Workspace) saveDrmKeySecret(ctx context.Context, sessionKey []byte, owner, label string, source wire.DrmKeySource, base account.DrmKeySecret) (wire.DrmKeySummary, error) {
	if ctx.Err() != nil {
		return wire.DrmKeySummary{}, ctx.Err()
	}
	w.mu.Lock()
	invalidWorkspace := w.ctx.Err() != nil || (w.r.cfg.Public && (w.identity == nil || w.service))
	w.mu.Unlock()
	if invalidWorkspace {
		return wire.DrmKeySummary{}, context.Canceled
	}

	w.drmWriteMu.Lock()
	defer w.drmWriteMu.Unlock()

	merged := account.DrmKeySecret{
		Dsid: base.Dsid,
		User: base.User,
		Keys: slices.Clone(base.Keys),
	}
	defer func() {
		merged.Clear()
	}()

	existing, err := w.r.db.GetDrmKey(ctx, w.Id, owner)
	if err == nil {
		label = cmp.Or(label, existing.Label)
		if existing.Status == wire.DrmReady && len(existing.Secrets) > 0 {
			oldSecret, openErr := account.OpenDrmKey(sessionKey, w.Id, owner, existing.Secrets)
			if openErr != nil {
				if errors.Is(openErr, account.ErrKey) {
					return wire.DrmKeySummary{}, fault.SessionKeyRequired
				}
				return wire.DrmKeySummary{}, openErr
			}
			prevMerged := merged
			merged = account.MergeDrmKeySecrets(oldSecret, prevMerged)
			prevMerged.Clear()
			oldSecret.Clear()
		}
	} else if !fault.Is(err, fault.NotFound) {
		return wire.DrmKeySummary{}, err
	}

	sealed, err := account.SealDrmKey(sessionKey, w.Id, owner, merged)
	if err != nil {
		return wire.DrmKeySummary{}, err
	}
	keyIds := make([]uint32, len(merged.Keys))
	for i, k := range merged.Keys {
		keyIds[i] = k.KeyId
	}
	now := time.Now().UTC().Format(time.RFC3339)
	rec := db.DrmKeyRecord{
		SessionId: w.Id,
		Dsid:      owner,
		UserId:    merged.User,
		Label:     label,
		Source:    source,
		KeyIds:    keyIds,
		Secrets:   sealed,
		Status:    wire.DrmReady,
		UpdatedAt: now,
	}
	if err := w.r.db.SaveDrmKey(ctx, rec); err != nil {
		return wire.DrmKeySummary{}, err
	}
	actor := w.Actor()
	return wire.DrmKeySummary{
		Dsid:      owner,
		Label:     label,
		UserHex:   account.DrmUserHex(merged.User),
		KeyIds:    account.DrmKeyIdsInt64(keyIds),
		Source:    source,
		Current:   actor.SignedIn && owner == actor.Owner,
		UpdatedAt: now,
	}, nil
}

func (w *Workspace) storeFetchedDrmKeys(ctx context.Context, sessionKey []byte, owner, label string, source wire.DrmKeySource, fetched applekit.FairPlayAccountKeys) (wire.DrmKeySummary, fault.Code) {
	entries := make([]account.DrmKeyEntry, len(fetched.Keys))
	for i, k := range fetched.Keys {
		entries[i] = account.DrmKeyEntry{KeyId: k.KeyId, ModelKey: k.ModelKey}
	}
	base := account.DrmKeySecret{Dsid: fetched.Dsid, User: fetched.User, Keys: entries}
	defer base.Clear()
	summary, err := w.saveDrmKeySecret(ctx, sessionKey, owner, label, source, base)
	if err != nil {
		var code fault.Code
		if errors.As(err, &code) {
			return wire.DrmKeySummary{}, code
		}
		return wire.DrmKeySummary{}, fault.StorageFailed
	}
	return summary, ""
}

func classifyDrmFetchFailure(err error) (wire.DrmKeyStatus, fault.Code) {
	if errors.Is(err, applekit.ErrMachineAuthorizationLimit) {
		return wire.DrmLimitReached, fault.DrmSlotLimit
	}
	var code fault.Code
	if errors.As(err, &code) {
		return wire.DrmFailed, code
	}
	return wire.DrmFailed, fault.DrmUnavailable
}

// DrmStatus reads the current account's FairPlay DRM key readiness.
func (w *Workspace) DrmStatus(ctx context.Context, owner string) (wire.DrmAccountStatus, error) {
	out := wire.DrmAccountStatus{Status: wire.DrmAbsent, KeyIds: []int64{}}
	rec, err := w.r.db.GetDrmKey(ctx, w.Id, owner)
	if err != nil && !fault.Is(err, fault.NotFound) {
		return out, err
	}
	w.mu.Lock()
	pending := w.drm.running && w.drm.owner == owner
	w.mu.Unlock()
	if fault.Is(err, fault.NotFound) {
		if pending {
			out.Status = wire.DrmPending
		}
		return out, nil
	}
	out.Status = rec.Status
	out.Error = rec.Error
	out.UserHex = account.DrmUserHex(rec.UserId)
	out.KeyIds = account.DrmKeyIdsInt64(rec.KeyIds)
	out.UpdatedAt = rec.UpdatedAt
	if pending {
		out.Status = wire.DrmPending
		out.Error = ""
	}
	return out, nil
}

// RetryDrmKey re-triggers FairPlay DRM key acquisition for the currently signed-in account.
func (w *Workspace) RetryDrmKey(ctx context.Context) error {
	identity, _, err := w.signedIn()
	if err != nil {
		return err
	}
	if !w.Unlocked() {
		return fault.SessionKeyRequired
	}
	w.mu.Lock()
	running := w.drm.running
	w.mu.Unlock()
	if running {
		return fault.Busy
	}
	if !w.startDrmFetch(identity.Owner, cmp.Or(identity.Account.Email, identity.Account.Name), true) {
		return fault.DrmUnavailable
	}
	return nil
}

func (w *Workspace) refreshDownloadDrmKeys(ctx context.Context, owner string, missingKeyId uint32) (account.DrmKeySecret, bool) {
	if w.WaitDrm(ctx) != nil {
		return account.DrmKeySecret{}, false
	}
	loadSecret := func() (account.DrmKeySecret, bool) {
		rec, err := w.r.db.GetDrmKey(ctx, w.Id, owner)
		if err != nil || rec.Status != wire.DrmReady || len(rec.Secrets) == 0 {
			return account.DrmKeySecret{}, false
		}
		sessionKey := w.sessionKey()
		defer clear(sessionKey)
		if len(sessionKey) != account.KeySize {
			return account.DrmKeySecret{}, false
		}
		secret, err := account.OpenDrmKey(sessionKey, w.Id, owner, rec.Secrets)
		if err != nil {
			return account.DrmKeySecret{}, false
		}
		for _, k := range secret.Keys {
			if k.KeyId == missingKeyId {
				return secret, true
			}
		}
		secret.Clear()
		return account.DrmKeySecret{}, false
	}
	if secret, ok := loadSecret(); ok {
		return secret, true
	}
	w.mu.Lock()
	var label string
	valid := w.identity != nil && w.identity.Owner == owner && w.accountCtx.Err() == nil
	if valid {
		label = cmp.Or(w.identity.Account.Email, w.identity.Account.Name)
	}
	w.mu.Unlock()
	if !valid {
		return account.DrmKeySecret{}, false
	}
	w.startDrmFetch(owner, label, true)
	if w.WaitDrm(ctx) != nil {
		return account.DrmKeySecret{}, false
	}
	return loadSecret()
}

// ListDrmKeys returns metadata summaries of all ready DRM keys stored in the session's keyring.
func (w *Workspace) ListDrmKeys(ctx context.Context) (wire.DrmKeyList, error) {
	rows, err := w.r.db.ListDrmKeys(ctx, w.Id)
	if err != nil {
		return wire.DrmKeyList{}, err
	}
	actor := w.Actor()
	items := make([]wire.DrmKeySummary, 0, len(rows))
	for _, row := range rows {
		items = append(items, wire.DrmKeySummary{
			Dsid:      row.Dsid,
			Label:     row.Label,
			UserHex:   account.DrmUserHex(row.UserId),
			KeyIds:    account.DrmKeyIdsInt64(row.KeyIds),
			Source:    row.Source,
			Current:   actor.SignedIn && row.Dsid == actor.Owner,
			UpdatedAt: row.UpdatedAt,
		})
	}
	return wire.DrmKeyList{Items: items}, nil
}

// ImportDrmKey validates, seals, and stores a portable FairPlay DRM key into the keyring.
func (w *Workspace) ImportDrmKey(ctx context.Context, input wire.DrmKeyImportRequest) (wire.DrmKeySummary, error) {
	sessionKey := w.sessionKey()
	defer clear(sessionKey)
	if len(sessionKey) != account.KeySize {
		rawlog.Log("drm key import error=%s", rawlog.Error(fault.SessionKeyRequired))
		return wire.DrmKeySummary{}, fault.SessionKeyRequired
	}
	incoming, payloadLabel, err := account.DecodePortableDrmKey(input.Data)
	if err != nil {
		rawlog.Log("drm key import error=%s", rawlog.Error(err))
		return wire.DrmKeySummary{}, err
	}
	defer incoming.Clear()

	dsid := strconv.FormatUint(incoming.Dsid, 10)
	label := cmp.Or(input.Label, payloadLabel)
	summary, err := w.saveDrmKeySecret(ctx, sessionKey, dsid, label, wire.DrmSourceImported, incoming)
	rawlog.Log("drm key import keys=%d error=%s", len(summary.KeyIds), rawlog.Error(err))
	return summary, err
}

// ExportDrmKey decrypts one keyring entry in memory and formats both its
// raw token and JSON download payload.
func (w *Workspace) ExportDrmKey(ctx context.Context, dsid string) (wire.DrmKeyExport, error) {
	sessionKey := w.sessionKey()
	defer clear(sessionKey)
	if len(sessionKey) != account.KeySize {
		rawlog.Log("drm key export error=%s", rawlog.Error(fault.SessionKeyRequired))
		return wire.DrmKeyExport{}, fault.SessionKeyRequired
	}
	rec, err := w.r.db.GetDrmKey(ctx, w.Id, dsid)
	if err != nil {
		rawlog.Log("drm key export error=%s", rawlog.Error(err))
		return wire.DrmKeyExport{}, err
	}
	if rec.Status != wire.DrmReady || len(rec.Secrets) == 0 {
		rawlog.Log("drm key export error=%s", rawlog.Error(fault.NotFound))
		return wire.DrmKeyExport{}, fault.NotFound
	}
	secret, err := account.OpenDrmKey(sessionKey, w.Id, dsid, rec.Secrets)
	if err != nil {
		if errors.Is(err, account.ErrKey) {
			err = fault.SessionKeyRequired
		}
		rawlog.Log("drm key export error=%s", rawlog.Error(err))
		return wire.DrmKeyExport{}, err
	}
	defer secret.Clear()
	token, prettyJson, err := account.EncodePortableDrmKey(secret, rec.Label)
	if err != nil {
		rawlog.Log("drm key export error=%s", rawlog.Error(err))
		return wire.DrmKeyExport{}, err
	}
	return wire.DrmKeyExport{
		Token:    token,
		Json:     prettyJson,
		Filename: fmt.Sprintf("appleseum-drm-key-%s.json", dsid),
	}, nil
}

// DeleteDrmKey removes one account's DRM key from the keyring.
func (w *Workspace) DeleteDrmKey(ctx context.Context, dsid string) error {
	w.drmWriteMu.Lock()
	defer w.drmWriteMu.Unlock()
	actor := w.Actor()
	var err error
	if actor.SignedIn && actor.Owner == dsid {
		err = w.r.db.ClearDrmKey(ctx, w.Id, dsid)
		if err == nil {
			w.mu.Lock()
			w.drm.autoCheckedOwner = dsid
			w.mu.Unlock()
		}
	} else {
		err = w.r.db.DeleteDrmKey(ctx, w.Id, dsid)
	}
	rawlog.Log("drm key delete error=%s", rawlog.Error(err))
	return err
}

// ResolveTargetDrmKey picks and decrypts the newest FairPlay synthesis key for targetDsid
// (or the sole/current keyring account when targetDsid is omitted).
func (w *Workspace) ResolveTargetDrmKey(ctx context.Context, targetDsid string) (ipa.TargetKey, error) {
	sessionKey := w.sessionKey()
	defer clear(sessionKey)
	if len(sessionKey) != account.KeySize {
		return ipa.TargetKey{}, fault.SessionKeyRequired
	}
	rows, err := w.r.db.ListDrmKeys(ctx, w.Id)
	if err != nil {
		return ipa.TargetKey{}, err
	}
	if len(rows) == 0 {
		return ipa.TargetKey{}, fault.DrmKeyMissing
	}
	var chosen db.DrmKeyRecord
	found := false
	if targetDsid != "" {
		for _, row := range rows {
			if row.Dsid == targetDsid {
				chosen = row
				found = true
				break
			}
		}
		if !found {
			return ipa.TargetKey{}, fault.NotFound
		}
	} else if len(rows) == 1 {
		chosen = rows[0]
		found = true
	} else if actor := w.Actor(); actor.SignedIn {
		for _, row := range rows {
			if row.Dsid == actor.Owner {
				chosen = row
				found = true
				break
			}
		}
		if !found {
			return ipa.TargetKey{}, fault.InvalidRequest
		}
	} else {
		return ipa.TargetKey{}, fault.InvalidRequest
	}

	secret, err := account.OpenDrmKey(sessionKey, w.Id, chosen.Dsid, chosen.Secrets)
	if err != nil {
		if errors.Is(err, account.ErrKey) {
			return ipa.TargetKey{}, fault.SessionKeyRequired
		}
		return ipa.TargetKey{}, err
	}
	defer secret.Clear()

	fpKeys, clearKeys := fairPlayKeys(secret.Keys)
	best, ok := applekit.SelectSynthesizeKey(fpKeys)
	clearKeys()
	if !ok {
		return ipa.TargetKey{}, fault.DrmKeyMissing
	}
	return ipa.TargetKey{
		Dsid:     secret.Dsid,
		User:     secret.User,
		KeyId:    best.KeyId,
		Label:    chosen.Label,
		ModelKey: best.ModelKey,
	}, nil
}

// CurrentAccountUserHex returns the 8-hex FairPlay user selector of the currently signed-in account.
func (w *Workspace) CurrentAccountUserHex(ctx context.Context) string {
	actor := w.Actor()
	if !actor.SignedIn || actor.Owner == "" {
		return ""
	}
	if rec, err := w.r.db.GetDrmKey(ctx, w.Id, actor.Owner); err == nil && rec.UserId != 0 {
		return account.DrmUserHex(rec.UserId)
	}
	if dsid, err := strconv.ParseUint(actor.Owner, 10, 64); err == nil && dsid != 0 {
		return account.DrmUserHex(uint32(dsid))
	}
	return ""
}

// DrmDetailsAuth builds a short-lived FairPlay keyring lookup for inspecting package details.
func (w *Workspace) DrmDetailsAuth(ctx context.Context) (library.DetailsAuth, error) {
	sessionKey := w.sessionKey()
	hasSessionKey := len(sessionKey) == account.KeySize
	if !hasSessionKey {
		clear(sessionKey)
	}
	actor := w.Actor()
	hasCurrent := false
	if actor.SignedIn {
		var err error
		hasCurrent, err = w.r.db.HasReadyDrmKey(ctx, w.Id, actor.Owner)
		if err != nil {
			clear(sessionKey)
			return library.DetailsAuth{}, err
		}
	}
	hasAny := hasCurrent
	if !hasAny {
		var err error
		hasAny, err = w.r.db.HasAnyReadyDrmKey(ctx, w.Id)
		if err != nil {
			clear(sessionKey)
			return library.DetailsAuth{}, err
		}
	}
	currentUserHex := w.CurrentAccountUserHex(ctx)
	w.mu.Lock()
	var currentLabel string
	if w.identity != nil && actor.SignedIn && w.identity.Owner == actor.Owner {
		currentLabel = cmp.Or(w.identity.Account.Email, w.identity.Account.Name)
	}
	w.mu.Unlock()

	var mu sync.Mutex
	userRowsCache := make(map[uint32][]db.DrmKeyRecord)
	openedCache := make(map[string]*account.DrmKeySecret)
	var lookupErr error
	recordErr := func(err error) {
		if err == nil {
			return
		}
		mu.Lock()
		if lookupErr == nil {
			lookupErr = err
		}
		mu.Unlock()
	}
	loadRows := func(user uint32) []db.DrmKeyRecord {
		mu.Lock()
		cached, ok := userRowsCache[user]
		mu.Unlock()
		if ok {
			return cached
		}
		rows, err := w.r.db.ListDrmKeysByUser(ctx, w.Id, user)
		if err != nil {
			recordErr(err)
			return nil
		}
		mu.Lock()
		userRowsCache[user] = rows
		mu.Unlock()
		return rows
	}

	auth := library.DetailsAuth{
		SessionUnlocked:      hasSessionKey,
		CurrentAccountHasKey: hasCurrent,
		HasAnyReadyKey:       hasAny,
		LookupErr: func() error {
			mu.Lock()
			defer mu.Unlock()
			return lookupErr
		},
		LookupUser: func(user uint32) (string, bool, bool) {
			if user == 0 {
				return "", false, false
			}
			current := currentUserHex != "" && account.DrmUserHex(user) == currentUserHex
			var label string
			if current {
				label = currentLabel
			}
			rows := loadRows(user)
			if len(rows) == 0 {
				return label, current, false
			}
			for _, row := range rows {
				if actor.SignedIn && row.Dsid == actor.Owner && row.Label != "" {
					label = row.Label
					break
				}
				if label == "" && row.Label != "" {
					label = row.Label
				}
			}
			return label, current, true
		},
	}
	if hasSessionKey {
		auth.LookupKey = func(user, keyId uint32) ([16]byte, bool) {
			var empty [16]byte
			if user == 0 {
				return empty, false
			}
			for _, row := range loadRows(user) {
				mu.Lock()
				cached, ok := openedCache[row.Dsid]
				mu.Unlock()
				if !ok {
					opened, err := account.OpenDrmKey(sessionKey, w.Id, row.Dsid, row.Secrets)
					if err != nil {
						if errors.Is(err, account.ErrKey) {
							recordErr(fault.SessionKeyRequired)
						} else {
							recordErr(err)
						}
						continue
					}
					cached = &opened
					mu.Lock()
					if prev, exists := openedCache[row.Dsid]; exists {
						cached.Clear()
						cached = prev
					} else {
						openedCache[row.Dsid] = cached
					}
					mu.Unlock()
				}
				for _, k := range cached.Keys {
					if k.KeyId == keyId {
						return k.ModelKey, true
					}
				}
			}
			return empty, false
		}
		auth.Clear = func() {
			clear(sessionKey)
			mu.Lock()
			for _, s := range openedCache {
				s.Clear()
			}
			clear(openedCache)
			clear(userRowsCache)
			mu.Unlock()
		}
	}
	return auth, nil
}
