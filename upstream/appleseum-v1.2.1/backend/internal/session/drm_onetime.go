package session

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"os"
	"strconv"
	"sync"
	"time"

	"github.com/hyperion-cs/appleseum/applekit"

	"appleseum/backend/internal/account"
	"appleseum/backend/internal/db"
	"appleseum/backend/internal/fault"
	"appleseum/backend/internal/rawlog"
	"appleseum/backend/internal/wire"
)

type oneTimeDrmState struct {
	auth         *applekit.Authenticator
	store        *memoryDeviceStore
	baseDeviceId string
	appleId      string
	expires      time.Time
	timer        *time.Timer
}

func (w *Workspace) oneTimePending() bool {
	return w.oneTime.auth != nil && w.oneTime.auth.VerificationPending() && time.Now().Before(w.oneTime.expires)
}

// Requires w.mu.
func (w *Workspace) cancelOneTimeLocked() {
	w.oneTimeEpoch++
	if w.oneTimeCancel != nil {
		w.oneTimeCancel()
		w.oneTimeCancel = nil
	}
	if w.oneTime.timer != nil {
		w.oneTime.timer.Stop()
		w.oneTime.timer = nil
	}
	if w.oneTime.auth != nil {
		w.oneTime.auth.CancelVerification()
	}
	if w.oneTime.store != nil {
		w.oneTime.store.Clear()
	}
	w.oneTime = oneTimeDrmState{}
}

type memoryDeviceStore struct {
	mu     sync.Mutex
	has    bool
	record applekit.DeviceRecord
}

func newMemoryDeviceStoreFrom(base *db.Device) *memoryDeviceStore {
	if base == nil {
		return &memoryDeviceStore{}
	}
	rec, err := base.Load()
	if err != nil {
		return &memoryDeviceStore{}
	}
	rec.Idms = bytes.Clone(rec.Idms)
	rec.Amd = bytes.Clone(rec.Amd)
	return &memoryDeviceStore{has: true, record: rec}
}

func (m *memoryDeviceStore) Load() (applekit.DeviceRecord, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.has {
		return applekit.DeviceRecord{}, os.ErrNotExist
	}
	rec := m.record
	rec.Idms = bytes.Clone(rec.Idms)
	rec.Amd = bytes.Clone(rec.Amd)
	return rec, nil
}

func (m *memoryDeviceStore) Save(d applekit.DeviceRecord) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	clear(m.record.Idms)
	clear(m.record.Amd)
	d.Idms = bytes.Clone(d.Idms)
	d.Amd = bytes.Clone(d.Amd)
	m.record = d
	m.has = true
	return nil
}

func (m *memoryDeviceStore) Clear() {
	if m == nil {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	clear(m.record.Idms)
	clear(m.record.Amd)
	m.record = applekit.DeviceRecord{}
	m.has = false
}

// OneTimeDrmLogin authenticates an Apple ID on an isolated in-memory device store
// strictly to extract and save its FairPlay DRM keys into the keyring without disturbing the main account.
func (w *Workspace) OneTimeDrmLogin(ctx context.Context, input wire.OneTimeDrmLoginRequest) (wire.DrmKeySummary, error) {
	sessionKey := w.sessionKey()
	defer clear(sessionKey)
	if len(sessionKey) != account.KeySize {
		return wire.DrmKeySummary{}, fault.SessionKeyRequired
	}
	fetcher, ok := w.r.cfg.Apple.(account.FairPlayFetcher)
	if !ok {
		return wire.DrmKeySummary{}, fault.DrmUnavailable
	}
	email := account.NormalizeLogin(input.Email)
	if email == "" || input.Password == "" {
		return wire.DrmKeySummary{}, fault.InvalidCredentials
	}
	if !w.r.cfg.AllowLogin(email) {
		return wire.DrmKeySummary{}, fault.RateLimited
	}
	if err := w.oneTimeLock.Lock(ctx); err != nil {
		return wire.DrmKeySummary{}, err
	}
	defer w.oneTimeLock.Unlock()

	var auth *applekit.Authenticator
	var store *memoryDeviceStore
	var baseDeviceId string
	var attemptEpoch uint64
	w.mu.Lock()
	if input.Code != "" {
		if w.oneTime.auth == nil || w.oneTime.appleId != email || !time.Now().Before(w.oneTime.expires) {
			w.cancelOneTimeLocked()
			w.mu.Unlock()
			return wire.DrmKeySummary{}, fault.VerificationExpired
		}
		auth = w.oneTime.auth
		store = w.oneTime.store
		baseDeviceId = w.oneTime.baseDeviceId
		w.oneTimeEpoch++
		attemptEpoch = w.oneTimeEpoch
		w.mu.Unlock()
	} else {
		w.cancelOneTimeLocked()
		baseDevice := w.device
		if baseDevice != nil {
			baseDeviceId = baseDevice.Id()
		}
		attemptEpoch = w.oneTimeEpoch
		w.mu.Unlock()

		store = newMemoryDeviceStoreFrom(baseDevice)
		var err error
		auth, err = applekit.NewAuthenticator(applekit.AuthenticatorOptions{
			Store: store,
		})
		if err != nil {
			store.Clear()
			return wire.DrmKeySummary{}, err
		}
		if _, err := auth.Device(); err != nil {
			store.Clear()
			return wire.DrmKeySummary{}, err
		}
	}

	defer rawlog.Begin("drm one-time login")()
	authCtx, cancel := context.WithTimeout(w.r.cfg.Trace(ctx), signInTimeout)
	defer cancel()
	defer context.AfterFunc(w.ctx, cancel)()

	w.mu.Lock()
	if w.oneTimeEpoch != attemptEpoch || w.ctx.Err() != nil {
		w.mu.Unlock()
		store.Clear()
		return wire.DrmKeySummary{}, context.Canceled
	}
	w.oneTimeCancel = cancel
	w.mu.Unlock()

	keepForTwoFactor := false
	defer func() {
		w.mu.Lock()
		if w.oneTimeEpoch == attemptEpoch {
			w.oneTimeCancel = nil
		}
		w.mu.Unlock()
		if !keepForTwoFactor && store != nil {
			store.Clear()
		}
	}()

	client, err := w.r.cfg.Apple.SignIn(authCtx, auth, email, input.Password, input.Code)
	w.persistOneTimeIdms(baseDeviceId, store)
	if err != nil {
		code := account.LoginFailure(err)
		rawlog.Log("drm one-time login sign_in code=%s error=%s", code, rawlog.Error(err))
		if code == fault.TwoFactorRequired {
			w.mu.Lock()
			if w.oneTimeEpoch != attemptEpoch || w.ctx.Err() != nil {
				w.mu.Unlock()
				return wire.DrmKeySummary{}, context.Canceled
			}
			if w.oneTime.timer != nil {
				w.oneTime.timer.Stop()
			}
			keepForTwoFactor = true
			challengeEpoch := attemptEpoch
			timer := time.AfterFunc(oneTimeChallengeTtl, func() {
				w.mu.Lock()
				if w.oneTimeEpoch == challengeEpoch {
					w.cancelOneTimeLocked()
				}
				w.mu.Unlock()
			})
			w.oneTime = oneTimeDrmState{
				auth:         auth,
				store:        store,
				baseDeviceId: baseDeviceId,
				appleId:      email,
				expires:      time.Now().Add(oneTimeChallengeTtl),
				timer:        timer,
			}
			w.mu.Unlock()
			return wire.DrmKeySummary{}, code
		}
		if input.Code != "" && errors.Is(err, applekit.ErrVerificationCodeRejected) {
			w.mu.Lock()
			keepForTwoFactor = w.oneTimeEpoch == attemptEpoch && w.oneTime.auth == auth && time.Now().Before(w.oneTime.expires)
			w.mu.Unlock()
		} else {
			w.mu.Lock()
			if w.oneTime.auth == auth {
				w.cancelOneTimeLocked()
			}
			w.mu.Unlock()
		}
		var diagnostic *applekit.LoginError
		if errors.As(err, &diagnostic) {
			return wire.DrmKeySummary{}, &LoginFailed{Code: code, Detail: diagnostic.Error()}
		}
		return wire.DrmKeySummary{}, code
	}
	defer account.Release(client)

	w.mu.Lock()
	if w.oneTime.auth == auth {
		if w.oneTime.timer != nil {
			w.oneTime.timer.Stop()
		}
		w.oneTime = oneTimeDrmState{}
	}
	if w.oneTimeEpoch != attemptEpoch || w.ctx.Err() != nil {
		w.mu.Unlock()
		return wire.DrmKeySummary{}, context.Canceled
	}
	w.mu.Unlock()

	fetched, err := fetcher.FetchFairPlayKeys(authCtx, auth, client)
	defer fetched.Clear()
	if err != nil {
		_, code := classifyDrmFetchFailure(err)
		rawlog.Log("drm one-time login fetch code=%s error=%s", code, rawlog.Error(err))
		return wire.DrmKeySummary{}, code
	}

	ident := client.Account()
	owner := client.OwnerId()
	if owner == "" {
		owner = strconv.FormatUint(fetched.Dsid, 10)
	}
	label := cmp.Or(ident.Email, ident.Name, email)
	summary, code := w.storeFetchedDrmKeys(w.ctx, sessionKey, owner, label, wire.DrmSourceOneTime, fetched)
	if code != "" {
		rawlog.Log("drm one-time login store code=%s", code)
		return wire.DrmKeySummary{}, code
	}
	rawlog.Log("drm one-time login ready keys=%d", len(summary.KeyIds))
	return summary, nil
}

// persistOneTimeIdms caches newly provisioned IdMS state back onto the workspace's
// persisted device when its identity matches and renews the main authenticator so it
// sees the updated state without repeating MidService provisioning.
func (w *Workspace) persistOneTimeIdms(deviceId string, store *memoryDeviceStore) {
	if deviceId == "" || store == nil || w.ctx.Err() != nil {
		return
	}
	rec, err := store.Load()
	if err != nil || len(rec.Idms) == 0 {
		return
	}
	deviceLock := w.r.deviceLock(deviceId)
	if !deviceLock.TryLock() {
		return
	}
	defer deviceLock.Unlock()
	target := w.r.db.Device(deviceId, w.Id)
	current, err := target.Load()
	if err != nil || !applekit.MergeIdmsProvisioning(&current, rec) {
		return
	}
	if err := target.Save(current); err != nil {
		rawlog.Log("drm one-time login persist_idms error=%s", rawlog.Error(err))
		return
	}
	w.mu.Lock()
	if w.device != nil && w.device.Id() == deviceId && !w.login.busy && (w.auth == nil || !w.auth.VerificationPending()) {
		w.r.cfg.Report("device_reload", w.renewAuthenticator())
	}
	w.mu.Unlock()
}
