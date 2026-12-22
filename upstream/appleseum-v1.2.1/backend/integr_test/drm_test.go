package integration_test

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/md5"
	"database/sql"
	"encoding/binary"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/hyperion-cs/appleseum/applekit"
	"github.com/hyperion-cs/appleseum/applekit/ipa"
	"howett.net/plist"

	"appleseum/backend/internal/account"
	server "appleseum/backend/internal/app"
	"appleseum/backend/internal/db"
	"appleseum/backend/internal/wire"
)

type drmAppleSession struct {
	fakeApple
	backend *drmAppleBackend
}

func (s *drmAppleSession) PrepareDownload(ctx context.Context, id int64, versionId string) (applekit.Download, applekit.DownloadInfo, error) {
	if s.backend == nil {
		return s.fakeApple.PrepareDownload(ctx, id, versionId)
	}
	sinfRaw := s.backend.getDownloadSinf()
	if len(sinfRaw) == 0 {
		return s.fakeApple.PrepareDownload(ctx, id, versionId)
	}
	info := applekit.DownloadInfo{VersionId: versionId, Version: "1.2.3", Build: "1.0"}
	return func(dlCtx context.Context, path string, progress func(applekit.DownloadProgress), opts applekit.DownloadOptions) (string, error) {
		srcPath := path + ".src.ipa"
		defer os.Remove(srcPath)
		if err := os.WriteFile(srcPath, signedTestSinfIpaBytes(sinfRaw), 0o600); err != nil {
			return "", err
		}
		var manifestBody []byte
		if opts.PrepareSinfs != nil {
			var prepErr error
			manifestBody, prepErr = opts.PrepareSinfs(dlCtx, srcPath, []applekit.SinfEntry{{
				Path: "Payload/Test.app/SC_Info/MainExec.sinf",
				Raw:  sinfRaw,
			}})
			if prepErr != nil {
				return "", prepErr
			}
		}
		if len(manifestBody) > 0 {
			if _, err := ipa.RepackIpa(dlCtx, srcPath, path, ipa.RepackOptions{
				RemoveSinfs:      true,
				PortableManifest: manifestBody,
			}); err != nil {
				return "", err
			}
		} else if err := os.Rename(srcPath, path); err != nil {
			return "", err
		}
		progress(applekit.DownloadProgress{Received: 100, Total: 100, Stage: "downloading"})
		return path, nil
	}, info, nil
}

type drmAppleBackend struct {
	fetches      atomic.Int32
	limitErr     atomic.Bool
	mu           sync.Mutex
	customKeys   []applekit.FairPlayKey
	downloadSinf []byte
	sessions     map[string]*drmAppleSession
}

func newDrmAppleBackend() *drmAppleBackend {
	return &drmAppleBackend{sessions: make(map[string]*drmAppleSession)}
}

func (b *drmAppleBackend) setKeys(keys []applekit.FairPlayKey) {
	b.mu.Lock()
	b.customKeys = slices.Clone(keys)
	b.mu.Unlock()
}

func (b *drmAppleBackend) getKeys() []applekit.FairPlayKey {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.customKeys != nil {
		return slices.Clone(b.customKeys)
	}
	return []applekit.FairPlayKey{
		{KeyId: 5, ModelKey: testModelKey()},
		{KeyId: 12, ModelKey: [16]byte{0x12, 0x34}},
	}
}

func (b *drmAppleBackend) setDownloadSinf(raw []byte) {
	b.mu.Lock()
	b.downloadSinf = bytes.Clone(raw)
	b.mu.Unlock()
}

func (b *drmAppleBackend) getDownloadSinf() []byte {
	b.mu.Lock()
	defer b.mu.Unlock()
	return bytes.Clone(b.downloadSinf)
}

func (b *drmAppleBackend) SignIn(_ context.Context, _ *applekit.Authenticator, login, _ string, code string) (account.Session, error) {
	if code == "" {
		return nil, applekit.ErrTwoFactorRequired
	}
	owner := strings.Split(login, "@")[0]
	if _, err := strconvParseTestOwner(owner); err != nil {
		owner = "100001"
	}
	s := &drmAppleSession{fakeApple: fakeApple{owner: owner}, backend: b}
	b.sessions[owner] = s
	return s, nil
}

func strconvParseTestOwner(owner string) (uint64, error) {
	var n uint64
	for _, r := range owner {
		if r < '0' || r > '9' {
			return 0, errors.New("not digits")
		}
		n = n*10 + uint64(r-'0')
	}
	if n == 0 {
		return 0, errors.New("zero")
	}
	return n, nil
}

func (b *drmAppleBackend) Open(_ *applekit.Authenticator, identity db.Identity, _ applekit.SessionSecrets, _ *http.Client) (account.Session, error) {
	if s := b.sessions[identity.Owner]; s != nil {
		return s, nil
	}
	s := &drmAppleSession{fakeApple: fakeApple{owner: identity.Owner}, backend: b}
	b.sessions[identity.Owner] = s
	return s, nil
}

func (b *drmAppleBackend) FetchFairPlayKeys(_ context.Context, _ *applekit.Authenticator, s account.Session) (applekit.FairPlayAccountKeys, error) {
	b.fetches.Add(1)
	if b.limitErr.Load() {
		return applekit.FairPlayAccountKeys{}, applekit.ErrMachineAuthorizationLimit
	}
	dsid, err := strconvParseTestOwner(s.OwnerId())
	if err != nil {
		dsid = 100_001
	}
	return applekit.FairPlayAccountKeys{
		Dsid: dsid,
		User: 0x12345678,
		Keys: b.getKeys(),
	}, nil
}

func testModelKey() [16]byte {
	return [16]byte{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16}
}

func launchDrmHarness(t *testing.T, dir string, publicMode bool, backend account.Apple) *harness {
	t.Helper()
	if err := os.MkdirAll(dir+"/packages", 0o700); err != nil {
		t.Fatal(err)
	}
	app, err := newTestServer(server.Config{
		DataDir: dir,
		Public:  publicMode,
		Admin:   true,
		Apple:   backend,
		Artwork: func(context.Context, string) ([]byte, error) { return testIcon(), nil },
	})
	if err != nil {
		t.Fatal(err)
	}
	jar, _ := cookiejar.New(nil)
	h := &harness{
		artworkCalls: &atomic.Int32{},
		app:          app,
		http:         httptest.NewServer(app.Handler()),
		dist:         httptest.NewServer(app.Distribution()),
		client:       &http.Client{Jar: jar, Timeout: 5 * time.Second},
	}
	var state wire.State
	h.request(t, "GET", "/api/state", nil, 200, &state)
	h.csrf = state.Csrf
	return h
}

func waitDrmStatus(t *testing.T, h *harness, want wire.DrmKeyStatus) wire.ProfileSummary {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	var profile wire.ProfileSummary
	for time.Now().Before(deadline) {
		h.request(t, "GET", "/api/profile", nil, 200, &profile)
		if profile.Drm.Status == want {
			return profile
		}
		time.Sleep(15 * time.Millisecond)
	}
	t.Fatalf("profile.Drm.Status = %q (%q), want %q", profile.Drm.Status, profile.Drm.Error, want)
	return profile
}

func TestDrmAutoEnrollmentPersistenceAndSkipReFetch(t *testing.T) {
	dir := t.TempDir()
	backend := newDrmAppleBackend()
	h := launchDrmHarness(t, dir, false, backend)
	defer func() {
		if h != nil {
			h.close()
		}
	}()

	h.login(t, "200001")
	profile := waitDrmStatus(t, h, wire.DrmReady)
	if profile.Drm.UserHex != "12345678" || len(profile.Drm.KeyIds) != 2 || profile.Drm.KeyIds[1] != 12 {
		t.Fatalf("unexpected DRM profile status: %+v", profile.Drm)
	}
	if backend.fetches.Load() != 1 {
		t.Fatalf("expected 1 FetchFairPlayKeys call, got %d", backend.fetches.Load())
	}

	var list wire.DrmKeyList
	h.request(t, "GET", "/api/drm-keys", nil, 200, &list)
	if len(list.Items) != 1 || !list.Items[0].Current || list.Items[0].Dsid != "200001" {
		t.Fatalf("unexpected DRM keyring list: %+v", list.Items)
	}

	// Logout + explicit relogin keeps existing generations and merges any rotated generation.
	h.request(t, "POST", "/api/logout", nil, 204, nil)
	h.request(t, "GET", "/api/drm-keys", nil, 200, &list)
	if len(list.Items) != 1 || list.Items[0].Current {
		t.Fatalf("keyring entry did not survive logout in local mode: %+v", list.Items)
	}

	backend.setKeys([]applekit.FairPlayKey{{KeyId: 6, ModelKey: [16]byte{0x66}}})
	h.login(t, "200001")
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		h.request(t, "GET", "/api/profile", nil, 200, &profile)
		if profile.Drm.Status == wire.DrmReady && slices.Contains(profile.Drm.KeyIds, 6) {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	if backend.fetches.Load() != 2 || !slices.Equal(profile.Drm.KeyIds, []int64{5, 6, 12}) {
		t.Fatalf("expected relogin to refresh and merge rotated DRM key, fetches=%d keyIds=%v", backend.fetches.Load(), profile.Drm.KeyIds)
	}
}

func TestDrmSlotLimitAndRetry(t *testing.T) {
	backend := newDrmAppleBackend()
	backend.limitErr.Store(true)
	h := launchDrmHarness(t, t.TempDir(), false, backend)
	defer h.close()

	h.login(t, "300001")
	profile := waitDrmStatus(t, h, wire.DrmLimitReached)
	if profile.Drm.Error != "drm_slot_limit" || backend.fetches.Load() != 1 {
		t.Fatalf("expected limit_reached with 1 fetch, got status=%+v fetches=%d", profile.Drm, backend.fetches.Load())
	}

	// Free one slot -> Retry succeeds.
	backend.limitErr.Store(false)
	h.request(t, "POST", "/api/drm-keys/retry", nil, 202, nil)
	profile = waitDrmStatus(t, h, wire.DrmReady)
	if backend.fetches.Load() != 2 || len(profile.Drm.KeyIds) != 2 {
		t.Fatalf("expected retry to fetch keys cleanly, fetches=%d profile=%+v", backend.fetches.Load(), profile.Drm)
	}
}

func TestDrmImportExportDeleteAndLivePrivVerification(t *testing.T) {
	backend := newDrmAppleBackend()
	h := launchDrmHarness(t, t.TempDir(), false, backend)
	defer h.close()

	h.login(t, "400001")
	waitDrmStatus(t, h, wire.DrmReady)

	// Export and verify raw base64 token (no custom prefix) + JSON re-import.
	var exported wire.DrmKeyExport
	h.request(t, "POST", "/api/drm-keys/400001/export", nil, 200, &exported)
	if exported.Token == "" || strings.Contains(exported.Token, ":") || !strings.Contains(exported.Json, "\"dsid\": \"400001\"") {
		t.Fatalf("unexpected export payload: %+v", exported)
	}

	// Delete, then re-import via raw base64 token, then delete and import via JSON.
	h.request(t, "DELETE", "/api/drm-keys/400001", nil, 204, nil)
	var list wire.DrmKeyList
	h.request(t, "GET", "/api/drm-keys", nil, 200, &list)
	if len(list.Items) != 0 {
		t.Fatalf("expected empty keyring after delete: %+v", list.Items)
	}

	var imported wire.DrmKeySummary
	h.request(t, "POST", "/api/drm-keys/import", wire.DrmKeyImportRequest{Data: exported.Token, Label: "Imported Primary"}, 200, &imported)
	if imported.Dsid != "400001" || !imported.Current || imported.Label != "Imported Primary" || len(imported.KeyIds) != 2 {
		t.Fatalf("unexpected imported key summary: %+v", imported)
	}

	// Build an IPA with a valid SINF encrypted under (0x12345678, keyId=5, testModelKey()).
	matchingIpa := signedTestSinfIpa(t, 0x12345678, 5, testModelKey())
	pkgId := doImport(t, h.client, importRequest(t, h.http.URL, h.csrf, "match.ipa", matchingIpa), 201)

	var details wire.PackageDetails
	h.request(t, "GET", "/api/library/details/"+pkgId, nil, 200, &details)
	if len(details.Sinfs) != 1 || !details.Sinfs[0].KeyMatched || !details.Sinfs[0].UserCurrent || !details.Sinfs[0].UserInKeyring || details.Sinfs[0].UserLabel != "Imported Primary" || details.Sinfs[0].PrivVerified == nil || !*details.Sinfs[0].PrivVerified || details.Sinfs[0].MachoVerify != wire.FairPlayVerifyUnverifiableLegacy || !details.FairPlay.CanUnbind {
		t.Fatalf("expected live priv verification success on legacy Mach-O: %+v %+v", details.FairPlay, details.Sinfs)
	}

	// Build an IPA with preEncryptOffset + .v5.supf where Mach-O page does not match SINF innerKey -> MachoVerify == mismatch and CanUnbind == false.
	mismatchIpa := signedTestSinfPreEncryptMismatchIpa(0x12345678, 5, testModelKey())
	mismatchId := doImport(t, h.client, importRequest(t, h.http.URL, h.csrf, "macho-mismatch.ipa", mismatchIpa), 201)
	var mismatchDetails wire.PackageDetails
	h.request(t, "GET", "/api/library/details/"+mismatchId, nil, 200, &mismatchDetails)
	if len(mismatchDetails.Sinfs) != 1 || mismatchDetails.Sinfs[0].PrivVerified == nil || !*mismatchDetails.Sinfs[0].PrivVerified || mismatchDetails.Sinfs[0].MachoVerify != wire.FairPlayVerifyMismatch || mismatchDetails.FairPlay.CanUnbind {
		t.Fatalf("expected Mach-O mismatch to block CanUnbind: %+v %+v", mismatchDetails.FairPlay, mismatchDetails.Sinfs)
	}

	// Overwrite with a wrong key for the same (dsid, user, keyId=5) and verify PrivVerified == false.
	secretWrong := account.DrmKeySecret{
		Dsid: 400_001,
		User: 0x12345678,
		Keys: []account.DrmKeyEntry{{KeyId: 5, ModelKey: [16]byte{0xff, 0xee, 0xdd}}},
	}
	_, wrongJson, err := account.EncodePortableDrmKey(secretWrong, "Wrong Key")
	if err != nil {
		t.Fatal(err)
	}
	h.request(t, "POST", "/api/drm-keys/import", wire.DrmKeyImportRequest{Data: wrongJson}, 200, nil)
	h.request(t, "GET", "/api/library/details/"+pkgId, nil, 200, &details)
	if len(details.Sinfs) != 1 || !details.Sinfs[0].KeyMatched || details.Sinfs[0].PrivVerified == nil || *details.Sinfs[0].PrivVerified || details.FairPlay.CanUnbind {
		t.Fatalf("expected live priv verification false with wrong key: %+v %+v", details.FairPlay, details.Sinfs)
	}
}

func TestDrmPublicSessionIsolationAndLogoutCleanup(t *testing.T) {
	dir := t.TempDir()
	backend := newDrmAppleBackend()
	h1 := launchDrmHarness(t, dir, true, backend)
	defer h1.close()

	secret := account.DrmKeySecret{
		Dsid: 500_001,
		User: 0x11223344,
		Keys: []account.DrmKeyEntry{{KeyId: 9, ModelKey: testModelKey()}},
	}
	token, _, err := account.EncodePortableDrmKey(secret, "Session A")
	if err != nil {
		t.Fatal(err)
	}

	// Public session A acquires session key on login + imports DRM key.
	sessionKeyA := "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"
	reqA := func(method, path string, body any, want int, out any) {
		var rBody *bytes.Reader
		if body != nil {
			raw, err := json.Marshal(body)
			if err != nil {
				t.Fatal(err)
			}
			rBody = bytes.NewReader(raw)
		} else {
			rBody = bytes.NewReader(nil)
		}
		req, _ := http.NewRequest(method, h1.http.URL+path, rBody)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-CSRF-Token", h1.csrf)
		req.Header.Set("X-Session-Key", sessionKeyA)
		resp, err := h1.client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != want {
			t.Fatalf("%s %s: got %d want %d", method, path, resp.StatusCode, want)
		}
		if out != nil {
			if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
				t.Fatal(err)
			}
		}
	}

	reqA("POST", "/api/login", wire.LoginRequest{Email: "500001@example.test", Password: "password-marker"}, 401, nil)
	reqA("POST", "/api/login", wire.LoginRequest{Email: "500001@example.test", Password: "password-marker", Code: "123456"}, 200, nil)
	reqA("POST", "/api/drm-keys/import", wire.DrmKeyImportRequest{Data: token}, 200, nil)

	// Separate signed-in public browser session B must not see session A's DRM key.
	jarB, _ := cookiejar.New(nil)
	clientB := &http.Client{Jar: jarB, Timeout: 5 * time.Second}
	sessionKeyB := "BBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBB"
	hB := &harness{http: h1.http, client: clientB}
	var stateB wire.State
	hB.request(t, "GET", "/api/state", nil, 200, &stateB)
	hB.csrf = stateB.Csrf
	hB.request(t, "GET", "/api/drm-keys", nil, 401, nil)
	for _, codeVal := range []string{"", "123456"} {
		wantStatus := 401
		if codeVal != "" {
			wantStatus = 200
		}
		raw, _ := json.Marshal(wire.LoginRequest{Email: "600002@example.test", Password: "password-marker", Code: codeVal})
		req, _ := http.NewRequest("POST", h1.http.URL+"/api/login", bytes.NewReader(raw))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-CSRF-Token", hB.csrf)
		req.Header.Set("X-Session-Key", sessionKeyB)
		resp, err := clientB.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != wantStatus {
			t.Fatalf("session B login status=%d want=%d", resp.StatusCode, wantStatus)
		}
	}
	var listB wire.DrmKeyList
	hB.request(t, "GET", "/api/drm-keys", nil, 200, &listB)
	for _, item := range listB.Items {
		if item.Dsid == "500001" {
			t.Fatalf("public session B saw session A DRM key: %+v", listB.Items)
		}
	}

	// Logout in public mode wipes session A's DRM keys cleanly while session B retains its own key.
	reqA("POST", "/api/logout", nil, 204, nil)
	conn, err := sql.Open("sqlite", filepath.Join(dir, "metadata.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	var count int
	if err := conn.QueryRow("SELECT count(*) FROM drm_keys WHERE dsid='500001'").Scan(&count); err != nil || count != 0 {
		t.Fatalf("expected 0 drm_keys for 500001 after public logout, got %d (%v)", count, err)
	}
}

func TestDrmUpgradeAutoFetchOnLocalStartupAndManualDeleteTombstone(t *testing.T) {
	dir := t.TempDir()
	backend := newDrmAppleBackend()
	h1 := launchDrmHarness(t, dir, false, backend)
	h1.login(t, "600001")
	waitDrmStatus(t, h1, wire.DrmReady)
	if backend.fetches.Load() != 1 {
		t.Fatalf("expected 1 fetch after login, got %d", backend.fetches.Load())
	}
	h1.close()

	// Simulate upgrading from a pre-DRM build: session exists, drm_keys row does not.
	conn, err := sql.Open("sqlite", filepath.Join(dir, "metadata.db"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Exec("DELETE FROM drm_keys WHERE dsid='600001'"); err != nil {
		t.Fatal(err)
	}
	conn.Close()

	h2 := launchDrmHarness(t, dir, false, backend)
	waitDrmStatus(t, h2, wire.DrmReady)
	if backend.fetches.Load() != 2 {
		t.Fatalf("expected auto-fetch on local startup unlock, got fetches=%d", backend.fetches.Load())
	}

	// Deleting the current account's key creates an 'absent' tombstone so restarts do not re-fetch it.
	h2.request(t, "DELETE", "/api/drm-keys/600001", nil, 204, nil)
	var list wire.DrmKeyList
	h2.request(t, "GET", "/api/drm-keys", nil, 200, &list)
	if len(list.Items) != 0 {
		t.Fatalf("expected empty keyring after delete, got %+v", list.Items)
	}
	var profile wire.ProfileSummary
	h2.request(t, "GET", "/api/profile", nil, 200, &profile)
	if profile.Drm.Status != wire.DrmAbsent {
		t.Fatalf("expected absent profile status after delete, got %+v", profile.Drm)
	}
	h2.request(t, "DELETE", "/api/drm-keys/600001", nil, 404, nil)
	h2.close()

	h3 := launchDrmHarness(t, dir, false, backend)
	defer h3.close()
	time.Sleep(50 * time.Millisecond)
	h3.request(t, "GET", "/api/profile", nil, 200, &profile)
	if profile.Drm.Status != wire.DrmAbsent || backend.fetches.Load() != 2 {
		t.Fatalf("deleted key was re-fetched after restart: status=%+v fetches=%d", profile.Drm, backend.fetches.Load())
	}
	h3.request(t, "GET", "/api/drm-keys", nil, 200, &list)
	if len(list.Items) != 0 {
		t.Fatalf("expected keyring to remain empty after restart, got %+v", list.Items)
	}

	// Explicit retry from Profile still works.
	h3.request(t, "POST", "/api/drm-keys/retry", nil, 202, nil)
	waitDrmStatus(t, h3, wire.DrmReady)
	if backend.fetches.Load() != 3 {
		t.Fatalf("expected 3rd fetch on manual retry, got %d", backend.fetches.Load())
	}
}

func TestDrmUpgradeAutoFetchOnPublicUnlock(t *testing.T) {
	dir := t.TempDir()
	backend := newDrmAppleBackend()
	sessionKey := "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"
	doWithKey := func(client *http.Client, baseUrl, csrf, method, path string, body any, want int, out any) {
		t.Helper()
		var rBody *bytes.Reader
		if body != nil {
			raw, err := json.Marshal(body)
			if err != nil {
				t.Fatal(err)
			}
			rBody = bytes.NewReader(raw)
		} else {
			rBody = bytes.NewReader(nil)
		}
		req, _ := http.NewRequest(method, baseUrl+path, rBody)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-CSRF-Token", csrf)
		if sessionKey != "" {
			req.Header.Set("X-Session-Key", sessionKey)
		}
		resp, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != want {
			t.Fatalf("%s %s: got %d want %d", method, path, resp.StatusCode, want)
		}
		if out != nil {
			if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
				t.Fatal(err)
			}
		}
	}

	h1 := launchDrmHarness(t, dir, true, backend)
	doWithKey(h1.client, h1.http.URL, h1.csrf, "POST", "/api/login", wire.LoginRequest{Email: "700001@example.test", Password: "password-marker"}, 401, nil)
	doWithKey(h1.client, h1.http.URL, h1.csrf, "POST", "/api/login", wire.LoginRequest{Email: "700001@example.test", Password: "password-marker", Code: "123456"}, 200, nil)
	waitDrmStatus(t, h1, wire.DrmReady)
	if backend.fetches.Load() != 1 {
		t.Fatalf("expected 1 fetch after public login, got %d", backend.fetches.Load())
	}
	clientA := h1.client
	csrfA := h1.csrf
	h1.close()

	conn, err := sql.Open("sqlite", filepath.Join(dir, "metadata.db"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Exec("DELETE FROM drm_keys WHERE dsid='700001'"); err != nil {
		t.Fatal(err)
	}
	conn.Close()

	h2 := launchDrmHarness(t, dir, true, backend)
	if backend.fetches.Load() != 1 {
		t.Fatalf("public mode should not fetch before client unlock, got %d", backend.fetches.Load())
	}
	// Passive noKey request keeps fetches at 1.
	var profile wire.ProfileSummary
	reqProfile, _ := http.NewRequest("GET", h2.http.URL+"/api/profile", nil)
	resp, err := clientA.Do(reqProfile)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 200 || backend.fetches.Load() != 1 {
		t.Fatalf("passive profile status=%d fetches=%d", resp.StatusCode, backend.fetches.Load())
	}

	// First keyOffered request carrying X-Session-Key triggers auto-fetch in background.
	doWithKey(clientA, h2.http.URL, csrfA, "GET", "/api/library/details/01900000-0000-7000-8000-000000000001", nil, 404, nil)
	hA := &harness{http: h2.http, client: clientA, csrf: csrfA}
	waitDrmStatus(t, hA, wire.DrmReady)
	if backend.fetches.Load() != 2 {
		t.Fatalf("expected auto-fetch on public unlock, got fetches=%d", backend.fetches.Load())
	}

	// Deleting key creates tombstone that prevents re-fetch across server restarts.
	hA.request(t, "DELETE", "/api/drm-keys/700001", nil, 204, nil)
	h2.close()

	h3 := launchDrmHarness(t, dir, true, backend)
	defer h3.close()
	doWithKey(clientA, h3.http.URL, csrfA, "GET", "/api/library/details/01900000-0000-7000-8000-000000000001", nil, 404, nil)
	time.Sleep(50 * time.Millisecond)
	hA3 := &harness{http: h3.http, client: clientA, csrf: csrfA}
	hA3.request(t, "GET", "/api/profile", nil, 200, &profile)
	if profile.Drm.Status != wire.DrmAbsent || backend.fetches.Load() != 2 {
		t.Fatalf("deleted public key was re-fetched after restart: status=%+v fetches=%d", profile.Drm, backend.fetches.Load())
	}
}

func TestDrmRetryRefreshesAndMergesRotatedGeneration(t *testing.T) {
	key5 := testModelKey()
	key6 := [16]byte{6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16, 17, 18, 19, 20, 21}

	backend := newDrmAppleBackend()
	backend.setKeys([]applekit.FairPlayKey{{KeyId: 5, ModelKey: key5}})
	h := launchDrmHarness(t, t.TempDir(), false, backend)
	defer h.close()

	h.login(t, "900001")
	waitDrmStatus(t, h, wire.DrmReady)

	pkg5Id := doImport(t, h.client, importRequest(t, h.http.URL, h.csrf, "gen5.ipa", signedTestSinfIpa(t, 0x12345678, 5, key5)), 201)
	pkg6Id := doImport(t, h.client, importRequest(t, h.http.URL, h.csrf, "gen6.ipa", signedTestSinfIpa(t, 0x12345678, 6, key6)), 201)

	var details5, details6 wire.PackageDetails
	h.request(t, "GET", "/api/library/details/"+pkg5Id, nil, 200, &details5)
	h.request(t, "GET", "/api/library/details/"+pkg6Id, nil, 200, &details6)
	if !details5.FairPlay.CanUnbind {
		t.Fatalf("expected gen5 package to be unbindable initially: %+v", details5.FairPlay)
	}
	if details6.FairPlay.CanUnbind || len(details6.Sinfs) != 1 || !details6.Sinfs[0].UserCurrent || details6.Sinfs[0].KeyMatched {
		t.Fatalf("expected gen6 package to need key generation refresh: %+v %+v", details6.FairPlay, details6.Sinfs)
	}

	// Rotate generation on Apple side to 6 only, then trigger explicit retry.
	backend.setKeys([]applekit.FairPlayKey{{KeyId: 6, ModelKey: key6}})
	h.request(t, "POST", "/api/drm-keys/retry", nil, 202, nil)

	var profile wire.ProfileSummary
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		h.request(t, "GET", "/api/profile", nil, 200, &profile)
		if profile.Drm.Status == wire.DrmReady && slices.Contains(profile.Drm.KeyIds, 6) {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	if backend.fetches.Load() != 2 || !slices.Equal(profile.Drm.KeyIds, []int64{5, 6}) {
		t.Fatalf("expected retry to merge rotated generation [5,6], fetches=%d drm=%+v", backend.fetches.Load(), profile.Drm)
	}

	h.request(t, "GET", "/api/library/details/"+pkg5Id, nil, 200, &details5)
	h.request(t, "GET", "/api/library/details/"+pkg6Id, nil, 200, &details6)
	if !details5.FairPlay.CanUnbind || !details6.FairPlay.CanUnbind {
		t.Fatalf("expected both gen5 and gen6 packages to be unbindable after merge: gen5=%v gen6=%v", details5.FairPlay.CanUnbind, details6.FairPlay.CanUnbind)
	}

	var unbound wire.PackageDetails
	h.request(t, "POST", "/api/library/unbind/"+pkg6Id, nil, 200, &unbound)
	if unbound.FairPlay.Sinf != wire.SinfAbsent || unbound.FairPlay.PortableManifest != wire.PortableValid {
		t.Fatalf("expected gen6 unbind to succeed cleanly: %+v", unbound.FairPlay)
	}

	// Failed subsequent retry must preserve existing ready keyring entry [5, 6].
	backend.limitErr.Store(true)
	h.request(t, "POST", "/api/drm-keys/retry", nil, 202, nil)
	deadline = time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if backend.fetches.Load() >= 3 {
			h.request(t, "GET", "/api/profile", nil, 200, &profile)
			if profile.Drm.Status == wire.DrmReady {
				break
			}
		}
		time.Sleep(15 * time.Millisecond)
	}
	if profile.Drm.Status != wire.DrmReady || !slices.Equal(profile.Drm.KeyIds, []int64{5, 6}) {
		t.Fatalf("failed retry corrupted ready keyring entry: %+v", profile.Drm)
	}
}

func TestDrmDownloadAutoRefreshesRotatedGeneration(t *testing.T) {
	key5 := testModelKey()
	key6 := [16]byte{6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16, 17, 18, 19, 20, 21}

	backend := newDrmAppleBackend()
	backend.setKeys([]applekit.FairPlayKey{{KeyId: 5, ModelKey: key5}})
	h := launchDrmHarness(t, t.TempDir(), false, backend)
	defer h.close()

	h.login(t, "910001")
	waitDrmStatus(t, h, wire.DrmReady)
	h.refresh(t)

	// Rotate generation on Apple side to 6 and deliver an IPA signed with keyId=6.
	backend.setKeys([]applekit.FairPlayKey{{KeyId: 6, ModelKey: key6}})
	backend.setDownloadSinf(validEncryptedSinf(0x12345678, 6, key6))

	h.request(t, "POST", "/api/downloads", wire.DownloadRequest{Selection: wire.Selection{Ids: []string{"1"}}}, 202, nil)
	h.waitDone(t, 1)

	if backend.fetches.Load() != 2 {
		t.Fatalf("expected download with rotated keyId to trigger 2nd fetch, got %d", backend.fetches.Load())
	}
	var keys wire.DrmKeyList
	h.request(t, "GET", "/api/drm-keys", nil, 200, &keys)
	if len(keys.Items) != 1 || !slices.Equal(keys.Items[0].KeyIds, []int64{5, 6}) {
		t.Fatalf("expected downloaded rotated generation merged into keyring: %+v", keys.Items)
	}

	var page wire.LibraryPage
	h.request(t, "GET", "/api/library", nil, 200, &page)
	if len(page.Items) != 1 {
		t.Fatalf("expected 1 downloaded item, got %d", len(page.Items))
	}
	var details wire.PackageDetails
	h.request(t, "GET", "/api/library/details/"+page.Items[0].Id, nil, 200, &details)
	if details.FairPlay.Sinf != wire.SinfAbsent || details.FairPlay.PortableManifest != wire.PortableValid || details.FairPlay.Privacy != wire.FilePrivacyClean {
		t.Fatalf("expected downloaded IPA to be auto-unbound into portable clean state: %+v", details.FairPlay)
	}
}

func signedTestSinfIpaBytes(sinfRaw []byte) []byte {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	writeEntry := func(path string, body []byte) {
		w, _ := zw.Create(path)
		_, _ = w.Write(body)
	}
	infoBytes, _ := plist.Marshal(map[string]string{
		"CFBundleIdentifier":         "com.example.drmcheck",
		"CFBundleVersion":            "1",
		"CFBundleShortVersionString": "1.0",
		"MinimumOSVersion":           "16.0",
		"CFBundleExecutable":         "MainExec",
		"CFBundleDisplayName":        "DRM Check",
	}, plist.BinaryFormat)
	writeEntry("Payload/Test.app/Info.plist", infoBytes)
	writeEntry("Payload/Test.app/MainExec", adHocEncryptedMacho("com.example.drmcheck"))
	writeEntry("Payload/Test.app/SC_Info/MainExec.sinf", sinfRaw)
	_ = zw.Close()
	return buf.Bytes()
}

func signedTestSinfIpa(t *testing.T, user, keyId uint32, modelKey [16]byte) []byte {
	t.Helper()
	return signedTestSinfIpaBytes(validEncryptedSinf(user, keyId, modelKey))
}

func signedTestSinfPreEncryptMismatchIpa(user, keyId uint32, modelKey [16]byte) []byte {
	const pageSize = 4_096
	const pageCount = 2
	const sigOffset = pageCount * pageSize
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	writeEntry := func(path string, body []byte) {
		w, _ := zw.Create(path)
		_, _ = w.Write(body)
	}
	infoBytes, _ := plist.Marshal(map[string]string{
		"CFBundleIdentifier":         "com.example.mismatch",
		"CFBundleVersion":            "1",
		"CFBundleShortVersionString": "1.0",
		"MinimumOSVersion":           "16.0",
		"CFBundleExecutable":         "MainExec",
		"CFBundleDisplayName":        "Mismatch Test",
	}, plist.BinaryFormat)

	identBytes := append([]byte("com.example.mismatch"), 0)
	preOff := 96 + len(identBytes)
	hashOff := preOff + pageCount*32
	cd := make([]byte, hashOff+pageCount*32)
	binary.BigEndian.PutUint32(cd[0:4], 0xfade0c02)
	binary.BigEndian.PutUint32(cd[4:8], uint32(len(cd)))
	binary.BigEndian.PutUint32(cd[8:12], 0x20500)
	binary.BigEndian.PutUint32(cd[16:20], uint32(hashOff))
	binary.BigEndian.PutUint32(cd[20:24], 96)
	binary.BigEndian.PutUint32(cd[28:32], pageCount)
	binary.BigEndian.PutUint32(cd[32:36], sigOffset)
	cd[36] = 32
	cd[37] = 2
	cd[39] = 12
	binary.BigEndian.PutUint32(cd[92:96], uint32(preOff))
	copy(cd[96:], identBytes)
	// Put a real pre-encrypt hash that won't match decrypting zeroed ciphertext under innerKey.
	copy(cd[preOff+32:], bytes.Repeat([]byte{0xaa}, 32))

	cmsWrap := []byte{0xfa, 0xde, 0x0b, 0x01, 0, 0, 0, 8}
	off0 := uint32(12 + 16)
	off1 := off0 + uint32(len(cd))
	superBlob := make([]byte, int(off1)+len(cmsWrap))
	binary.BigEndian.PutUint32(superBlob[0:4], 0xfade0cc0)
	binary.BigEndian.PutUint32(superBlob[4:8], uint32(len(superBlob)))
	binary.BigEndian.PutUint32(superBlob[8:12], 2)
	binary.BigEndian.PutUint32(superBlob[12:16], 0)
	binary.BigEndian.PutUint32(superBlob[16:20], off0)
	binary.BigEndian.PutUint32(superBlob[20:24], 0x10000)
	binary.BigEndian.PutUint32(superBlob[24:28], off1)
	copy(superBlob[off0:], cd)
	copy(superBlob[off1:], cmsWrap)

	encCmd := make([]byte, 24)
	binary.LittleEndian.PutUint32(encCmd[0:4], 0x2c)
	binary.LittleEndian.PutUint32(encCmd[4:8], 24)
	binary.LittleEndian.PutUint32(encCmd[8:12], pageSize)
	binary.LittleEndian.PutUint32(encCmd[12:16], pageSize)
	binary.LittleEndian.PutUint32(encCmd[16:20], 1)
	sigCmd := make([]byte, 16)
	binary.LittleEndian.PutUint32(sigCmd[0:4], 0x1d)
	binary.LittleEndian.PutUint32(sigCmd[4:8], 16)
	binary.LittleEndian.PutUint32(sigCmd[8:12], sigOffset)
	binary.LittleEndian.PutUint32(sigCmd[12:16], uint32(len(superBlob)))
	hdr := make([]byte, 32)
	binary.LittleEndian.PutUint32(hdr[0:4], 0xfeedfacf)
	binary.LittleEndian.PutUint32(hdr[4:8], 0x0100000c)
	binary.LittleEndian.PutUint32(hdr[16:20], 2)
	binary.LittleEndian.PutUint32(hdr[20:24], 40)

	machoBody := make([]byte, sigOffset)
	copy(machoBody[0:], hdr)
	copy(machoBody[32:], encCmd)
	copy(machoBody[56:], sigCmd)
	macho := append(machoBody, superBlob...)

	// Minimal .v5.supf for arm64 with 1 record.
	var arch []byte
	arch = binary.BigEndian.AppendUint32(arch, 0x0100000c)
	arch = binary.BigEndian.AppendUint32(arch, 0)
	arch = binary.BigEndian.AppendUint32(arch, 1)
	arch = append(arch, make([]byte, 32)...)
	var supfBody []byte
	supfBody = binary.BigEndian.AppendUint32(supfBody, 1)
	supfBody = binary.BigEndian.AppendUint32(supfBody, uint32(len(arch)))
	supfBody = append(supfBody, arch...)
	supf := []byte{0x05, '5', '0', '7'}
	supf = binary.BigEndian.AppendUint32(supf, uint32(len(supfBody)))
	supf = append(supf, supfBody...)

	writeEntry("Payload/Test.app/Info.plist", infoBytes)
	writeEntry("Payload/Test.app/MainExec", macho)
	writeEntry("Payload/Test.app/SC_Info/MainExec.sinf", validEncryptedSinf(user, keyId, modelKey))
	writeEntry("Payload/Test.app/SC_Info/MainExec.v5.supf", supf)
	_ = zw.Close()
	return buf.Bytes()
}

func validEncryptedSinf(user, keyId uint32, modelKey [16]byte) []byte {
	box := func(tag string, data []byte) []byte {
		out := binary.BigEndian.AppendUint32(nil, uint32(8+len(data)))
		out = append(out, tag...)
		return append(out, data...)
	}
	var nameBuf [256]byte
	copy(nameBuf[:], "Appleseum")
	var outerIviv, righ, innerKey, innerIviv, tmpr [16]byte
	_ = righ
	var righBuf [80]byte
	copy(righBuf[:4], "tool")
	for i := range outerIviv {
		outerIviv[i] = byte(i + 1)
		innerKey[i] = byte(0x10 + i)
		innerIviv[i] = byte(0x20 + i)
		tmpr[i] = byte(0x30 + i)
	}
	h := md5.New()
	h.Write([]byte("Appleseum"))
	h.Write(outerIviv[:])
	md := h.Sum(nil)
	var hdr [16]byte
	copy(hdr[:], "itun\x00\x00\x00\x0cvers\x00\x00\x00\x01")
	for i := range hdr {
		hdr[i] ^= md[i]
	}
	blk, _ := aes.NewCipher(modelKey[:])
	var calcIv [16]byte
	blk.Encrypt(calcIv[:], hdr[:])

	var inner []byte
	inner = append(inner, box("key ", innerKey[:])...)
	inner = append(inner, box("iviv", innerIviv[:])...)
	inner = append(inner, box("tmpr", tmpr[:])...)
	inner = append(inner, box("righ", righBuf[:])...)
	inner = append(inner, box("name", nameBuf[:])...)
	trailer := len(inner) % aes.BlockSize
	bodyLen := len(inner) - trailer
	priv := make([]byte, 16+bodyLen+trailer)
	copy(priv[:16], calcIv[:])
	cipher.NewCBCEncrypter(blk, calcIv[:]).CryptBlocks(priv[16:16+bodyLen], inner[:bodyLen])

	var userBytes, keyBytes [4]byte
	binary.BigEndian.PutUint32(userBytes[:], user)
	binary.BigEndian.PutUint32(keyBytes[:], keyId)

	var schi []byte
	schi = append(schi, box("user", userBytes[:])...)
	schi = append(schi, box("key ", keyBytes[:])...)
	schi = append(schi, box("iviv", outerIviv[:])...)
	schi = append(schi, box("righ", righBuf[:])...)
	schi = append(schi, box("name", nameBuf[:])...)
	schi = append(schi, box("priv", priv)...)
	var outer []byte
	outer = append(outer, box("frma", []byte("apph"))...)
	outer = append(outer, box("schm", []byte{0, 0, 0, 0, 'i', 't', 'u', 'n', 0, 0, 0, 0})...)
	outer = append(outer, box("schi", schi)...)
	outer = append(outer, box("sign", make([]byte, 128))...)
	return box("sinf", outer)
}
