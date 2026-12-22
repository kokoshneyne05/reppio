package session

import (
	"bytes"
	"context"
	"net/http"
	"testing"

	"github.com/hyperion-cs/appleseum/applekit"

	"appleseum/backend/internal/account"
	"appleseum/backend/internal/db"
	"appleseum/backend/internal/fault"
	"appleseum/backend/internal/wire"
)

type oneTimeAppleMock struct {
	signIn func(ctx context.Context, auth *applekit.Authenticator, login, password, code string) (account.Session, error)
}

func (m oneTimeAppleMock) SignIn(ctx context.Context, auth *applekit.Authenticator, login, password, code string) (account.Session, error) {
	return m.signIn(ctx, auth, login, password, code)
}

func (oneTimeAppleMock) Open(_ *applekit.Authenticator, identity db.Identity, _ applekit.SessionSecrets, _ *http.Client) (account.Session, error) {
	return signedSession{identity: identity}, nil
}

func (oneTimeAppleMock) FetchFairPlayKeys(context.Context, *applekit.Authenticator, account.Session) (applekit.FairPlayAccountKeys, error) {
	return applekit.FairPlayAccountKeys{}, nil
}

func TestPersistOneTimeIdmsUpdatesOnlyIdmsFieldsForMatchingUuid(t *testing.T) {
	f := newFixture(t, false, nil)
	w := f.r.Local()
	release, err := w.Acquire(context.Background(), f.r.localKey)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	auth, err := applekit.NewAuthenticator(applekit.AuthenticatorOptions{Store: w.device})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := auth.Device(); err != nil {
		t.Fatal(err)
	}
	deviceId := w.device.Id()
	base, err := w.device.Load()
	if err != nil {
		t.Fatal(err)
	}
	base.Amd = []byte("existing-amd")
	base.Storefront = "143441"
	if err := w.device.Save(base); err != nil {
		t.Fatal(err)
	}

	store := newMemoryDeviceStoreFrom(w.device)
	updated, err := store.Load()
	if err != nil {
		t.Fatal(err)
	}
	updated.Idms = []byte("IDM1-provisioned")
	updated.IdmsGeneration = 2
	updated.Routing = 17_106_176
	updated.Amd = []byte("one-time-amd-must-not-leak")
	updated.Storefront = "143517"
	if err := store.Save(updated); err != nil {
		t.Fatal(err)
	}

	w.persistOneTimeIdms(deviceId, store)

	persisted, err := db.ReadDevice(context.Background(), f.conn, deviceId)
	if err != nil {
		t.Fatal(err)
	}
	if string(persisted.Idms) != "IDM1-provisioned" || persisted.IdmsGeneration != 2 || persisted.Routing != 17_106_176 {
		t.Fatalf("IdMS fields were not persisted: %+v", persisted)
	}
	if string(persisted.Amd) != "existing-amd" || persisted.Storefront != "143441" || persisted.Settings != base.Settings {
		t.Fatalf("non-IdMS device fields were overwritten: %+v", persisted)
	}
}

func TestPersistOneTimeIdmsSkipsChangedUuidOrEqualGeneration(t *testing.T) {
	f := newFixture(t, false, nil)
	w := f.r.Local()
	release, err := w.Acquire(context.Background(), f.r.localKey)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	auth, err := applekit.NewAuthenticator(applekit.AuthenticatorOptions{Store: w.device})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := auth.Device(); err != nil {
		t.Fatal(err)
	}
	deviceId := w.device.Id()
	base, err := w.device.Load()
	if err != nil {
		t.Fatal(err)
	}

	// Uuid mismatch (e.g. device was reset) must never write stale IdMS.
	store := &memoryDeviceStore{}
	mismatched := base
	mismatched.Uuid[0] ^= 255
	mismatched.Idms = []byte("IDM1-other-uuid")
	mismatched.IdmsGeneration = 2
	mismatched.Routing = 99
	if err := store.Save(mismatched); err != nil {
		t.Fatal(err)
	}
	w.persistOneTimeIdms(deviceId, store)
	persisted, err := db.ReadDevice(context.Background(), f.conn, deviceId)
	if err != nil {
		t.Fatal(err)
	}
	if len(persisted.Idms) != 0 {
		t.Fatalf("mismatched Uuid persisted IdMS: %+v", persisted)
	}

	// Existing IdmsGeneration >= incoming generation is preserved.
	base.Idms = []byte("IDM1-existing")
	base.IdmsGeneration = 2
	base.Routing = 42
	if err := w.device.Save(base); err != nil {
		t.Fatal(err)
	}
	incoming := base
	incoming.Idms = []byte("IDM1-replacement")
	incoming.Routing = 123
	if err := store.Save(incoming); err != nil {
		t.Fatal(err)
	}
	w.persistOneTimeIdms(deviceId, store)
	persisted, err = db.ReadDevice(context.Background(), f.conn, deviceId)
	if err != nil {
		t.Fatal(err)
	}
	if string(persisted.Idms) != "IDM1-existing" || persisted.Routing != 42 {
		t.Fatalf("existing IdMS was overwritten: %+v", persisted)
	}

	// Held deviceLock skips without blocking or overwriting.
	base.Idms, base.IdmsGeneration = nil, 0
	if err := w.device.Save(base); err != nil {
		t.Fatal(err)
	}
	incoming.Idms = []byte("IDM1-contended")
	incoming.IdmsGeneration = 2
	if err := store.Save(incoming); err != nil {
		t.Fatal(err)
	}
	locked := w.r.deviceLock(deviceId)
	if !locked.TryLock() {
		t.Fatal("failed to acquire deviceLock")
	}
	w.persistOneTimeIdms(deviceId, store)
	locked.Unlock()
	persisted, err = db.ReadDevice(context.Background(), f.conn, deviceId)
	if err != nil {
		t.Fatal(err)
	}
	if len(persisted.Idms) != 0 {
		t.Fatalf("contended deviceLock wrote IdMS: %+v", persisted)
	}
}

func TestOneTimeDrmLoginCachesProvisionedIdmsOnDevice(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t, false, nil)
	w := f.r.Local()
	release, err := w.Acquire(ctx, f.r.localKey)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	auth, err := applekit.NewAuthenticator(applekit.AuthenticatorOptions{Store: w.device})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := auth.Device(); err != nil {
		t.Fatal(err)
	}
	deviceId := w.device.Id()

	f.r.cfg.Apple = oneTimeAppleMock{
		signIn: func(_ context.Context, _ *applekit.Authenticator, _, _, _ string) (account.Session, error) {
			return nil, applekit.ErrTwoFactorRequired
		},
	}

	_, err = w.OneTimeDrmLogin(ctx, wire.OneTimeDrmLoginRequest{Email: "one@example.test", Password: "pw"})
	if fault.Of(err) != fault.TwoFactorRequired {
		t.Fatalf("expected two_factor_required, got %v", err)
	}
	if w.oneTime.baseDeviceId != deviceId || w.oneTime.store == nil {
		t.Fatalf("one-time state lost baseDeviceId: %+v", w.oneTime)
	}

	w.mu.Lock()
	prevAuth := w.auth
	w.mu.Unlock()

	// Simulate IdMS provisioned into the pending one-time store and verify the 2FA completion path persists it and renews w.auth.
	opaqueIdms := []byte("synthetic-idms")
	rec, err := w.oneTime.store.Load()
	if err != nil {
		t.Fatal(err)
	}
	rec.Idms = bytes.Clone(opaqueIdms)
	rec.IdmsGeneration = 2
	rec.Routing = 555
	if err := w.oneTime.store.Save(rec); err != nil {
		t.Fatal(err)
	}
	_, err = w.OneTimeDrmLogin(ctx, wire.OneTimeDrmLoginRequest{Email: "one@example.test", Password: "pw", Code: "123456"})
	if fault.Of(err) != fault.TwoFactorRequired {
		t.Fatalf("expected two_factor_required, got %v", err)
	}

	persisted, err := db.ReadDevice(ctx, f.conn, deviceId)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(persisted.Idms, opaqueIdms) || persisted.IdmsGeneration != 2 || persisted.Routing != 555 {
		t.Fatalf("OneTimeDrmLogin did not persist IdMS to DB device: %+v", persisted)
	}
	w.mu.Lock()
	renewed := w.auth != prevAuth
	w.mu.Unlock()
	if !renewed {
		t.Fatal("OneTimeDrmLogin did not renew main authenticator after persisting IdMS")
	}

	nextStore := newMemoryDeviceStoreFrom(w.device)
	loaded, err := nextStore.Load()
	if err != nil || !bytes.Equal(loaded.Idms, opaqueIdms) || loaded.IdmsGeneration != 2 || loaded.Routing != 555 {
		t.Fatalf("subsequent OneTimeDrmLogin store missed persisted IdMS: %+v, err=%v", loaded, err)
	}
}
