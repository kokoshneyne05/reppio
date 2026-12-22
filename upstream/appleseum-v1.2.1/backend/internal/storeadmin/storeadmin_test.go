package storeadmin

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/hyperion-cs/appleseum/applekit/ipa"

	"appleseum/backend/internal/fault"
	"appleseum/backend/internal/rawlog"
	"appleseum/backend/internal/storeindex"
	"appleseum/backend/internal/wire"
)

type mockGithubServer struct {
	mu              sync.Mutex
	expectedTok     string
	nextRelId       int64
	nextAssetId     int64
	releases        []githubRelease
	assetBodies     map[int64][]byte
	cdnAuthLeaks    int
	emptyRepo       bool
	patchFailStatus int
	patchFailBody   string
	lastMakeLatest  string
	onUpload        func(name string, ctx context.Context) int
	apiSrv          *httptest.Server
	cdnSrv          *httptest.Server
}

func newMockGithubServer(t *testing.T, expectedTok string) *mockGithubServer {
	t.Helper()
	m := &mockGithubServer{
		expectedTok: expectedTok,
		nextRelId:   100,
		nextAssetId: 1_000,
		assetBodies: make(map[int64][]byte),
	}
	m.cdnSrv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "" || r.Header.Get("Cookie") != "" {
			m.mu.Lock()
			m.cdnAuthLeaks++
			m.mu.Unlock()
		}
		idStr := strings.TrimPrefix(r.URL.Path, "/cdn/")
		id, err := strconv.ParseInt(idStr, 10, 64)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		m.mu.Lock()
		body, ok := m.assetBodies[id]
		m.mu.Unlock()
		if !ok {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write(body)
	}))
	t.Cleanup(m.cdnSrv.Close)

	m.apiSrv = httptest.NewServer(http.HandlerFunc(m.handleApi))
	t.Cleanup(m.apiSrv.Close)
	return m
}

func (m *mockGithubServer) handleApi(w http.ResponseWriter, r *http.Request) {
	auth := r.Header.Get("Authorization")
	if auth != "" && auth != "Bearer "+m.expectedTok {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"Bad credentials"}`))
		return
	}

	path := r.URL.Path
	switch {
	case r.Method == http.MethodGet && path == "/user":
		if auth == "" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		writeMockJson(w, http.StatusOK, githubUserInfo{Login: "store-maintainer"})

	case r.Method == http.MethodGet && path == "/repos/hyperion-cs/appleseum-store":
		if auth == "" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		writeMockJson(w, http.StatusOK, githubRepoInfo{
			FullName:    "hyperion-cs/appleseum-store",
			Permissions: githubRepoPermissions{Push: true, Pull: true},
		})

	case r.Method == http.MethodGet && path == "/repos/hyperion-cs/appleseum-store/branches":
		m.mu.Lock()
		empty := m.emptyRepo
		m.mu.Unlock()
		if empty {
			writeMockJson(w, http.StatusOK, []any{})
			return
		}
		writeMockJson(w, http.StatusOK, []map[string]string{{"name": "main"}})

	case r.Method == http.MethodGet && path == "/repos/hyperion-cs/appleseum-store/releases":
		m.mu.Lock()
		var out []githubRelease
		for _, rel := range m.releases {
			if rel.Draft && auth == "" {
				continue
			}
			cp := rel
			cp.Assets = append([]githubAsset(nil), rel.Assets...)
			out = append(out, cp)
		}
		m.mu.Unlock()
		writeMockJson(w, http.StatusOK, out)

	case r.Method == http.MethodPost && path == "/repos/hyperion-cs/appleseum-store/releases":
		if auth == "" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		var req struct {
			TagName string `json:"tag_name"`
			Name    string `json:"name"`
			Body    string `json:"body"`
			Draft   bool   `json:"draft"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		m.mu.Lock()
		m.nextRelId++
		rel := githubRelease{
			Id:        m.nextRelId,
			TagName:   req.TagName,
			Name:      req.Name,
			Body:      req.Body,
			Draft:     req.Draft,
			HtmlUrl:   m.apiSrv.URL + "/releases/tag/" + req.TagName,
			UploadUrl: fmt.Sprintf("%s/upload/%d{?name,label}", m.apiSrv.URL, m.nextRelId),
		}
		m.releases = append([]githubRelease{rel}, m.releases...)
		m.mu.Unlock()
		writeMockJson(w, http.StatusCreated, rel)

	case r.Method == http.MethodPatch && strings.HasPrefix(path, "/repos/hyperion-cs/appleseum-store/releases/"):
		if auth == "" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		idStr := strings.TrimPrefix(path, "/repos/hyperion-cs/appleseum-store/releases/")
		id, err := strconv.ParseInt(idStr, 10, 64)
		if err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		var req struct {
			TagName    string `json:"tag_name"`
			Name       string `json:"name"`
			Body       string `json:"body"`
			Draft      *bool  `json:"draft"`
			MakeLatest string `json:"make_latest"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		m.mu.Lock()
		if req.Draft != nil && !*req.Draft {
			m.lastMakeLatest = req.MakeLatest
			if m.emptyRepo {
				m.mu.Unlock()
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusUnprocessableEntity)
				_, _ = w.Write([]byte(`{"message":"Validation Failed","errors":[{"resource":"Release","code":"invalid","field":"target_commitish"}]}`))
				return
			}
			if m.patchFailStatus != 0 {
				failStatus := m.patchFailStatus
				failBody := m.patchFailBody
				m.mu.Unlock()
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(failStatus)
				_, _ = w.Write([]byte(failBody))
				return
			}
		}
		var updated githubRelease
		found := false
		for i := range m.releases {
			if m.releases[i].Id != id {
				continue
			}
			m.releases[i].TagName = req.TagName
			m.releases[i].Name = req.Name
			m.releases[i].Body = req.Body
			if req.Draft != nil {
				m.releases[i].Draft = *req.Draft
			}
			m.releases[i].HtmlUrl = m.apiSrv.URL + "/releases/tag/" + req.TagName
			updated = m.releases[i]
			found = true
			break
		}
		m.mu.Unlock()
		if !found {
			http.NotFound(w, r)
			return
		}
		writeMockJson(w, http.StatusOK, updated)

	case r.Method == http.MethodPost && strings.HasPrefix(path, "/upload/"):
		if auth == "" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		idStr := strings.TrimPrefix(path, "/upload/")
		relId, err := strconv.ParseInt(idStr, 10, 64)
		if err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		name := r.URL.Query().Get("name")
		body, err := io.ReadAll(r.Body)
		if err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		m.mu.Lock()
		hook := m.onUpload
		m.mu.Unlock()
		if hook != nil {
			if failStatus := hook(name, r.Context()); failStatus != 0 {
				w.WriteHeader(failStatus)
				return
			}
		}
		m.mu.Lock()
		var asset githubAsset
		found := false
		for i := range m.releases {
			if m.releases[i].Id != relId {
				continue
			}
			for _, existing := range m.releases[i].Assets {
				if existing.Name == name {
					m.mu.Unlock()
					w.WriteHeader(http.StatusUnprocessableEntity)
					return
				}
			}
			m.nextAssetId++
			assetId := m.nextAssetId
			m.assetBodies[assetId] = body
			asset = githubAsset{
				Id:                 assetId,
				Name:               name,
				Size:               int64(len(body)),
				Url:                fmt.Sprintf("%s/repos/hyperion-cs/appleseum-store/releases/assets/%d", m.apiSrv.URL, assetId),
				BrowserDownloadUrl: fmt.Sprintf("%s/cdn/%d", m.cdnSrv.URL, assetId),
			}
			m.releases[i].Assets = append(m.releases[i].Assets, asset)
			found = true
			break
		}
		m.mu.Unlock()
		if !found {
			http.NotFound(w, r)
			return
		}
		writeMockJson(w, http.StatusCreated, asset)

	case r.Method == http.MethodGet && strings.HasPrefix(path, "/repos/hyperion-cs/appleseum-store/releases/assets/"):
		idStr := strings.TrimPrefix(path, "/repos/hyperion-cs/appleseum-store/releases/assets/")
		assetId, err := strconv.ParseInt(idStr, 10, 64)
		if err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		http.Redirect(w, r, fmt.Sprintf("%s/cdn/%d", m.cdnSrv.URL, assetId), http.StatusFound)

	case r.Method == http.MethodDelete && strings.HasPrefix(path, "/repos/hyperion-cs/appleseum-store/releases/assets/"):
		if auth == "" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		idStr := strings.TrimPrefix(path, "/repos/hyperion-cs/appleseum-store/releases/assets/")
		assetId, err := strconv.ParseInt(idStr, 10, 64)
		if err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		m.mu.Lock()
		for i := range m.releases {
			for j, a := range m.releases[i].Assets {
				if a.Id == assetId {
					m.releases[i].Assets = append(m.releases[i].Assets[:j], m.releases[i].Assets[j+1:]...)
					break
				}
			}
		}
		delete(m.assetBodies, assetId)
		m.mu.Unlock()
		w.WriteHeader(http.StatusNoContent)

	case r.Method == http.MethodDelete && strings.HasPrefix(path, "/repos/hyperion-cs/appleseum-store/releases/"):
		if auth == "" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		idStr := strings.TrimPrefix(path, "/repos/hyperion-cs/appleseum-store/releases/")
		relId, err := strconv.ParseInt(idStr, 10, 64)
		if err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		m.mu.Lock()
		deleted := false
		for i := range m.releases {
			if m.releases[i].Id == relId {
				m.releases = append(m.releases[:i], m.releases[i+1:]...)
				deleted = true
				break
			}
		}
		m.mu.Unlock()
		if !deleted {
			http.NotFound(w, r)
			return
		}
		w.WriteHeader(http.StatusNoContent)

	default:
		http.NotFound(w, r)
	}
}

func writeMockJson(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func TestStoreAdminFullLifecycle(t *testing.T) {
	const pat = "github_pat_synthetic_store_admin_token"
	ctx := context.Background()
	mockGh := newMockGithubServer(t, pat)

	curNow := time.Date(2_026, time.December, 4, 12, 0, 0, 0, time.UTC)
	dataDir := t.TempDir()
	localKey := bytes.Repeat([]byte{0x42}, 32)

	// Synthetic inspector inspects real ZIP contents (sinf traces, tail manifest, icon, metadata marker)
	// while bypassing Apple Root CA certificate requirement.
	inspectFn := syntheticZipInspector(t)

	svc, err := New(Config{
		DataDir:    dataDir,
		LocalKey:   localKey,
		ApiBaseUrl: mockGh.apiSrv.URL,
		Now:        func() time.Time { return curNow },
		InspectFn:  inspectFn,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer svc.Close()

	// Real Apple-unsigned IPA rejection check via defInspectIpa.
	unsignedIpa := writeTestZipFile(t, filepath.Join(t.TempDir(), "unsigned.ipa"), []zipEntrySpec{
		{name: "Payload/Bad.app/Info.plist", body: []byte(`<plist><dict><key>CFBundleIdentifier</key><string>com.bad</string><key>CFBundleVersion</key><string>1</string><key>CFBundleExecutable</key><string>Bad</string></dict></plist>`)},
		{name: "Payload/Bad.app/Bad", body: []byte("not-macho")},
	})
	realRes, _, err := inspectCandidate(unsignedIpa, storeindex.Index{}, false, nil)
	if err != nil || realRes.Valid || len(realRes.Errors) == 0 {
		t.Fatalf("expected defInspectIpa to reject invalid IPA, got valid=%v errors=%v err=%v", realRes.Valid, realRes.Errors, err)
	}

	// Rejected token must fail verification without being persisted.
	badChk, err := svc.SetToken(ctx, "hyperion-cs", "appleseum-store", "invalid-pat")
	if err != nil || badChk.Ok || badChk.CanWrite {
		t.Fatalf("expected invalid token rejection, got chk=%+v err=%v", badChk, err)
	}
	beforeSave, err := svc.Overview(ctx, "hyperion-cs", "appleseum-store")
	if err != nil || beforeSave.HasToken || beforeSave.TokenSource != wire.StoreTokenNone {
		t.Fatalf("expected invalid token not to be persisted: %+v err=%v", beforeSave, err)
	}
	if _, err := svc.Sync(ctx, "hyperion-cs", "appleseum-store"); !errors.Is(err, fault.StoreTokenRequired) {
		t.Fatalf("expected StoreTokenRequired on Sync without token, got %v", err)
	}

	// Token management: never leaked in Overview or plaintext store.db.
	chk, err := svc.SetToken(ctx, "hyperion-cs", "appleseum-store", pat)
	if err != nil || !chk.Ok || !chk.CanWrite || chk.Login != "store-maintainer" {
		t.Fatalf("SetToken check failed: %+v err=%v", chk, err)
	}
	storeDbRaw, err := os.ReadFile(filepath.Join(dataDir, "store-admin", "hyperion-cs__appleseum-store", "store.db"))
	if err != nil || bytes.Contains(storeDbRaw, []byte(pat)) {
		t.Fatalf("plaintext PAT found in store.db or read err=%v", err)
	}

	ov, err := svc.Sync(ctx, "hyperion-cs", "appleseum-store")
	if err != nil {
		t.Fatal(err)
	}
	ovJson, _ := json.Marshal(ov)
	if bytes.Contains(ovJson, []byte(pat)) || !ov.HasToken || ov.TokenSource != wire.StoreTokenDb {
		t.Fatalf("unexpected overview token state: %s", string(ovJson))
	}

	// Dirty IPA (has .sinf + non-tail AppleseumManifest.json) triggers warnings on CheckIpa and auto-repack on AddIpa.
	iconAlpha := makeTestPngBytes(t, color.NRGBA{R: 0x11, G: 0x88, B: 0xee, A: 0xff})
	iconBeta := makeTestPngBytes(t, color.NRGBA{R: 0xdd, G: 0x33, B: 0x44, A: 0xff})

	dirtyAlpha := buildSyntheticStoreIpa(t, syntheticIpaSpec{
		bundleId:   "com.example.alpha",
		appId:      100_001,
		name:       "Alpha App",
		artistName: "Alpha LLC",
		version:    "1.0.0",
		build:      "100",
		minimumOs:  "15.0",
		releasedAt: "2024-11-18T14:25:00Z",
		cdHash:     strings.Repeat("a1", 20),
		iconPng:    iconAlpha,
		withSinf:   true,
		tailFirst:  true, // puts manifest before CodeResources -> needs repack!
	})
	checkAlpha, err := svc.CheckIpa(ctx, "hyperion-cs", "appleseum-store", dirtyAlpha, false)
	if err != nil || !checkAlpha.Valid || !checkAlpha.NeedsRepack || len(checkAlpha.Warnings) == 0 || checkAlpha.ReleasedAt != "2024-11-18T14:25:00Z" {
		t.Fatalf("expected valid dirty IPA with repack warning and releasedAt, got %+v err=%v", checkAlpha, err)
	}

	ov, err = svc.AddIpa(ctx, "hyperion-cs", "appleseum-store", dirtyAlpha, wire.StoreAddOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if !ov.HasLocalChanges || ov.PendingUploads != 1 || ov.DraftReleaseId != "2026-12-04-001" || len(ov.Index.Bundles) != 1 {
		t.Fatalf("unexpected overview after local AddIpa 1: %+v", ov)
	}
	if got := ov.Index.Bundles[0].Versions[0].ReleasedAt; got != "2024-11-18T14:25:00Z" {
		t.Fatalf("expected ReleasedAt preserved across repack, got %q", got)
	}
	mockGh.mu.Lock()
	relCountBeforePush := len(mockGh.releases)
	mockGh.mu.Unlock()
	if relCountBeforePush != 0 {
		t.Fatalf("expected zero GitHub releases before PushDraft, got %d", relCountBeforePush)
	}

	// Duplicate cdHash must fail with StoreDuplicateCdHash.
	if _, err := svc.AddIpa(ctx, "hyperion-cs", "appleseum-store", dirtyAlpha, wire.StoreAddOptions{AllowSameVersion: true}); !errors.Is(err, fault.StoreDuplicateCdHash) {
		t.Fatalf("expected StoreDuplicateCdHash, got %v", err)
	}

	// Same (bundleId, version, build) with different cdHash fails unless AllowSameVersion=true.
	altAlpha := buildSyntheticStoreIpa(t, syntheticIpaSpec{
		bundleId:   "com.example.alpha",
		appId:      100_001,
		name:       "Alpha App",
		artistName: "Alpha LLC",
		version:    "1.0.0",
		build:      "100",
		minimumOs:  "15.0",
		cdHash:     strings.Repeat("a2", 20),
		iconPng:    iconAlpha,
	})
	if _, err := svc.AddIpa(ctx, "hyperion-cs", "appleseum-store", altAlpha, wire.StoreAddOptions{}); !errors.Is(err, fault.StoreDuplicateVersion) {
		t.Fatalf("expected StoreDuplicateVersion, got %v", err)
	}
	if ov, err = svc.AddIpa(ctx, "hyperion-cs", "appleseum-store", altAlpha, wire.StoreAddOptions{AllowSameVersion: true}); err != nil {
		t.Fatal(err)
	}
	if len(ov.Index.Bundles[0].Versions) != 2 || ov.PendingUploads != 2 || ov.HasDraft || ov.DraftUrl != "" {
		t.Fatalf("expected 2 versions, 2 pending uploads, and no remote draft URL yet, got %+v", ov)
	}

	// Remove one locally staged version -> must clean its staged file and decrement PendingUploads.
	if ov, err = svc.RemoveVersion(ctx, "hyperion-cs", "appleseum-store", "com.example.alpha", strings.Repeat("a2", 20)); err != nil {
		t.Fatal(err)
	}
	if len(ov.Index.Bundles[0].Versions) != 1 || ov.PendingUploads != 1 {
		t.Fatalf("expected 1 version and 1 pending upload after local removal, got %+v", ov)
	}

	cleanBeta := buildSyntheticStoreIpa(t, syntheticIpaSpec{
		bundleId:   "ru.example.beta",
		appId:      200_002,
		name:       "Beta App",
		artistName: "Beta LLC",
		version:    "2.0",
		build:      "20",
		minimumOs:  "16.0",
		cdHash:     strings.Repeat("b1", 20),
		iconPng:    iconBeta,
	})
	if ov, err = svc.SaveTag(ctx, "hyperion-cs", "appleseum-store", wire.StoreTagSaveRequest{
		Name:    storeindex.LocalizedText{"en": "Alpha Suite"},
		Color:   storeindex.TagColorPurple,
		Weight:  50,
		Aliases: []string{"Alpha", "Beta"},
		Bundles: []string{"com.example.alpha"},
	}); err != nil {
		t.Fatal(err)
	}
	if len(ov.Index.Tags) != 1 || !storeindex.ValidTagId(ov.Index.Tags[0].Id) || ov.Index.Tags[0].Color != storeindex.TagColorPurple || ov.Index.Tags[0].Weight != 50 {
		t.Fatalf("expected valid UUIDv4 purple tag with weight 50 for Alpha Suite, got %+v", ov.Index.Tags)
	}
	alphaTagId := ov.Index.Tags[0].Id
	if ov, err = svc.AddIpa(ctx, "hyperion-cs", "appleseum-store", cleanBeta, wire.StoreAddOptions{TagIds: []string{alphaTagId}}); err != nil {
		t.Fatal(err)
	}
	if ov, err = svc.SaveTag(ctx, "hyperion-cs", "appleseum-store", wire.StoreTagSaveRequest{
		Id:      alphaTagId,
		Name:    storeindex.LocalizedText{"en": "Alpha Suite Renamed", "ru": "Альфа"},
		Color:   storeindex.TagColorGreen,
		Aliases: []string{"Alpha", "Beta"},
		Bundles: []string{"com.example.alpha", "ru.example.beta"},
	}); err != nil {
		t.Fatal(err)
	}
	if ov.Index.Tags[0].Id != alphaTagId || ov.Index.Tags[0].Name.Primary() != "Alpha Suite Renamed" || ov.Index.Tags[0].Name["ru"] != "Альфа" || ov.Index.Tags[0].Color != storeindex.TagColorGreen {
		t.Fatalf("expected tag rename/color update preserving id %q, got %+v", alphaTagId, ov.Index.Tags[0])
	}
	if ov, err = svc.SaveTag(ctx, "hyperion-cs", "appleseum-store", wire.StoreTagSaveRequest{
		Id:      alphaTagId,
		Name:    storeindex.LocalizedText{"en": "Alpha Suite"},
		Color:   storeindex.TagColorPurple,
		Aliases: []string{"Alpha", "Beta"},
		Bundles: []string{"com.example.alpha", "ru.example.beta"},
	}); err != nil {
		t.Fatal(err)
	}
	// UpdateBundle edits display name and private search aliases while preserving public tags.
	if ov, err = svc.UpdateBundle(ctx, "hyperion-cs", "appleseum-store", "ru.example.beta", wire.StoreBundleUpdateRequest{
		Name:    "Beta Manual Name",
		Country: "ru",
		Tags:    []string{alphaTagId},
		Aliases: []string{"Beta Private"},
	}); err != nil {
		t.Fatal(err)
	}
	betaBundle, _, ok := storeindex.FindBundle(*ov.Index, "ru.example.beta")
	if !ok || betaBundle.Name != "Beta Manual Name" || betaBundle.Country != "ru" || len(betaBundle.Aliases) != 1 || betaBundle.Aliases[0] != "Beta Private" || len(betaBundle.Tags) != 1 {
		t.Fatalf("unexpected bundle after UpdateBundle: %+v", betaBundle)
	}

	// Category & Product + custom icon test alongside bundle linkage.
	if _, err := svc.SaveCategory(ctx, "hyperion-cs", "appleseum-store", wire.StoreCategorySaveRequest{
		Id:      "utils",
		Name:    storeindex.LocalizedText{"en": "Utilities", "ru": "Утилиты"},
		Aliases: []string{"Utilities"},
	}); err != nil {
		t.Fatal(err)
	}
	customIconRes, err := svc.UploadIcon("hyperion-cs", "appleseum-store", makeTestPngBytes(t, color.NRGBA{R: 0x05, G: 0xaa, B: 0x22, A: 0xff}))
	if err != nil || !storeindex.ValidIconName(customIconRes.Icon) {
		t.Fatalf("UploadIcon failed: %+v err=%v", customIconRes, err)
	}
	ov, err = svc.SaveProduct(ctx, "hyperion-cs", "appleseum-store", wire.StoreProductSaveRequest{
		Name:       "Alpha Product",
		Aliases:    []string{"AlphaProd"},
		Icon:       customIconRes.Icon,
		Country:    "ru",
		Categories: []string{"utils"},
		Tags:       []string{alphaTagId},
		Bundles:    []string{"com.example.alpha"},
	})
	if err != nil || len(ov.Index.Products) != 1 || ov.Index.Bundles[0].ProductId != ov.Index.Products[0].Id {
		t.Fatalf("SaveProduct failed: ov=%+v err=%v", ov, err)
	}
	prodId := ov.Index.Products[0].Id

	// Publish must reject while unsynced local changes exist.
	if _, err := svc.Publish(ctx, "hyperion-cs", "appleseum-store"); !errors.Is(err, fault.StoreLocalChanges) {
		t.Fatalf("expected StoreLocalChanges before PushDraft, got %v", err)
	}

	// Explicit PushDraft uploads all staged IPAs and clears local dirty state & temporary IPA files.
	if ov, err = svc.PushDraft(ctx, "hyperion-cs", "appleseum-store"); err != nil {
		t.Fatal(err)
	}
	if !ov.HasDraft || ov.HasLocalChanges || ov.PendingUploads != 0 || ov.DraftTag != "2026-12-04-001" || ov.DraftUrl == "" {
		t.Fatalf("unexpected overview after PushDraft: %+v", ov)
	}
	stagedLeft, err := os.ReadDir(filepath.Join(dataDir, "store-admin", "hyperion-cs__appleseum-store", "ipa"))
	if err != nil || len(stagedLeft) != 0 {
		t.Fatalf("expected local ipa/ dir empty after PushDraft, got len=%d err=%v", len(stagedLeft), err)
	}

	// Advance clock to next day before Publish -> draft must retag to 2026-12-05-001.
	curNow = curNow.Add(24 * time.Hour)
	pub1, err := svc.Publish(ctx, "hyperion-cs", "appleseum-store")
	if err != nil {
		t.Fatal(err)
	}
	if pub1.ReleaseId != "2026-12-05-001" || pub1.Url == "" {
		t.Fatalf("expected retagged publish 2026-12-05-001 with URL, got %+v", pub1)
	}
	ovAfterPub, err := svc.Overview(ctx, "hyperion-cs", "appleseum-store")
	if err != nil || ovAfterPub.HasDraft || ovAfterPub.DraftUrl != "" || ovAfterPub.LatestUrl != pub1.Url {
		t.Fatalf("unexpected overview after Publish: %+v err=%v", ovAfterPub, err)
	}

	// Verify published release 1 assets & index.v2.zip + legacy index.zip & SHA256SUMS.
	mockGh.mu.Lock()
	rel1 := mockGh.releases[0]
	var rel1IpaCount int
	var rel1IndexBytes, rel1LegacyBytes, rel1IconsBytes, rel1SumsBytes []byte
	for _, a := range rel1.Assets {
		switch {
		case a.Name == storeindex.IndexArchiveFilename:
			rel1IndexBytes = mockGh.assetBodies[a.Id]
		case a.Name == storeindex.LegacyIndexArchiveFilename:
			rel1LegacyBytes = mockGh.assetBodies[a.Id]
		case a.Name == storeindex.IconsArchiveFilename:
			rel1IconsBytes = mockGh.assetBodies[a.Id]
		case a.Name == storeindex.ChecksumsFilename:
			rel1SumsBytes = mockGh.assetBodies[a.Id]
		case strings.HasSuffix(a.Name, ".ipa"):
			rel1IpaCount++
		}
	}
	mockGh.mu.Unlock()
	if rel1.Draft || rel1.TagName != "2026-12-05-001" || rel1IpaCount != 2 {
		t.Fatalf("unexpected published release 1: draft=%v tag=%q ipas=%d", rel1.Draft, rel1.TagName, rel1IpaCount)
	}
	idx1, err := storeindex.ReadIndexZip(rel1IndexBytes)
	if err != nil || idx1.ReleaseId != "2026-12-05-001" || len(idx1.Bundles) != 2 || len(idx1.Products) != 1 {
		t.Fatalf("unexpected published v2 index 1: err=%v idx=%+v", err, idx1)
	}
	if _, err := storeindex.ReadIndexZip(rel1LegacyBytes); err == nil {
		t.Fatalf("expected v2 ReadIndexZip to reject legacy v1 index.zip")
	}
	legacyZr, err := zip.NewReader(bytes.NewReader(rel1LegacyBytes), int64(len(rel1LegacyBytes)))
	if err != nil || len(legacyZr.File) != 1 || legacyZr.File[0].Name != storeindex.LegacyIndexFilename {
		t.Fatalf("unexpected legacy v1 archive layout: err=%v files=%+v", err, legacyZr)
	}
	legacyRc, err := legacyZr.File[0].Open()
	if err != nil {
		t.Fatal(err)
	}
	legacyYamlBytes, err := io.ReadAll(legacyRc)
	_ = legacyRc.Close()
	if err != nil {
		t.Fatal(err)
	}
	legacyYamlStr := string(legacyYamlBytes)
	if !strings.Contains(legacyYamlStr, "version: 1") || !strings.Contains(legacyYamlStr, prodId) || !strings.Contains(legacyYamlStr, "com.example.alpha") || !strings.Contains(legacyYamlStr, "ru.example.beta") {
		t.Fatalf("unexpected legacy v1 projection YAML:\n%s", legacyYamlStr)
	}
	icons1, err := storeindex.ReadIconsZip(rel1IconsBytes)
	if err != nil || len(icons1) != 3 {
		t.Fatalf("unexpected published icons 1: len=%d err=%v", len(icons1), err)
	}
	if !strings.Contains(string(rel1SumsBytes), "  index.v2.zip\n") || !strings.Contains(string(rel1SumsBytes), "  index.zip\n") || !strings.Contains(string(rel1SumsBytes), "  icons.zip\n") {
		t.Fatalf("missing archive entries in SHA256SUMS:\n%s", string(rel1SumsBytes))
	}

	// Cycle 2: Sync, detach product/category & remove published version ru.example.beta locally, PushDraft, and Publish.
	if _, err := svc.Sync(ctx, "hyperion-cs", "appleseum-store"); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.DeleteProduct(ctx, "hyperion-cs", "appleseum-store", prodId); err != nil {
		t.Fatal(err)
	}
	ov2, err := svc.RemoveVersion(ctx, "hyperion-cs", "appleseum-store", "ru.example.beta", strings.Repeat("b1", 20))
	if err != nil {
		t.Fatal(err)
	}
	if !ov2.HasLocalChanges || ov2.HasDraft || len(ov2.Index.Bundles) != 1 || len(ov2.Index.Bundles[0].Tags) != 1 || ov2.Index.Bundles[0].Tags[0] != alphaTagId {
		t.Fatalf("unexpected overview after local published version removal: %+v", ov2)
	}
	if !strings.HasPrefix(ov2.Index.Bundles[0].Versions[0].File.Path, "2026-12-05-001/") {
		t.Fatalf("expected published alpha path to remain on 2026-12-05-001, got %q", ov2.Index.Bundles[0].Versions[0].File.Path)
	}
	if !strings.Contains(ov2.ReleaseNotes, "### Bundles removed — 1 bundle (1 version)") || !strings.Contains(ov2.ReleaseNotes, "`ru.example.beta`") {
		t.Fatalf("expected removed version in release notes:\n%s", ov2.ReleaseNotes)
	}
	if _, err := svc.Publish(ctx, "hyperion-cs", "appleseum-store"); !errors.Is(err, fault.StoreLocalChanges) {
		t.Fatalf("expected StoreLocalChanges before second PushDraft, got %v", err)
	}
	ov2, err = svc.PushDraft(ctx, "hyperion-cs", "appleseum-store")
	if err != nil || !ov2.HasDraft || ov2.HasLocalChanges {
		t.Fatalf("unexpected overview after second PushDraft: err=%v ov=%+v", err, ov2)
	}
	pub2, err := svc.Publish(ctx, "hyperion-cs", "appleseum-store")
	if err != nil || pub2.ReleaseId != "2026-12-05-002" {
		t.Fatalf("unexpected second publish: %+v err=%v", pub2, err)
	}

	// Out-of-band remote change before PushDraft must fail with StoreSyncConflict.
	if _, err := svc.DeleteTag(ctx, "hyperion-cs", "appleseum-store", alphaTagId); err != nil {
		t.Fatal(err)
	}
	mockGh.mu.Lock()
	mockGh.releases = append([]githubRelease{{Id: 999, TagName: "2026-12-05-099", Draft: true}}, mockGh.releases...)
	mockGh.mu.Unlock()
	if _, err := svc.PushDraft(ctx, "hyperion-cs", "appleseum-store"); !errors.Is(err, fault.StoreSyncConflict) {
		t.Fatalf("expected StoreSyncConflict when GitHub changed remotely, got %v", err)
	}
	mockGh.mu.Lock()
	mockGh.releases = mockGh.releases[1:]
	mockGh.mu.Unlock()

	mockGh.mu.Lock()
	var rel2IconsBytes []byte
	for _, a := range mockGh.releases[0].Assets {
		if a.Name == storeindex.IconsArchiveFilename {
			rel2IconsBytes = mockGh.assetBodies[a.Id]
		}
	}
	// Release 1 still intact with 2 IPAs.
	var rel1CheckIpas int
	for _, a := range mockGh.releases[1].Assets {
		if strings.HasSuffix(a.Name, ".ipa") {
			rel1CheckIpas++
		}
	}
	leaks := mockGh.cdnAuthLeaks
	mockGh.mu.Unlock()

	icons2, err := storeindex.ReadIconsZip(rel2IconsBytes)
	if err != nil || len(icons2) != 1 {
		t.Fatalf("expected orphan icon pruned in release 2 icons.zip, got len=%d err=%v", len(icons2), err)
	}
	if rel1CheckIpas != 2 {
		t.Fatalf("expected release 1 to stay immutable with 2 IPAs, got %d", rel1CheckIpas)
	}
	if leaks != 0 {
		t.Fatalf("Authorization or Cookie leaked to external CDN redirect %d times", leaks)
	}
}

type syntheticIpaSpec struct {
	bundleId   string
	appId      uint64
	name       string
	artistName string
	version    string
	build      string
	minimumOs  string
	releasedAt string
	cdHash     string
	iconPng    []byte
	withSinf   bool
	tailFirst  bool
}

type zipEntrySpec struct {
	name string
	body []byte
}

func buildSyntheticStoreIpa(t *testing.T, spec syntheticIpaSpec) string {
	t.Helper()
	manifestRaw, err := ipa.EncodePortableManifest([]ipa.PortableSinfRecipe{{
		SinfPath:  "Payload/App.app/SC_Info/App.sinf",
		InnerKey:  bytes.Repeat([]byte{0x11}, 16),
		InnerIviv: bytes.Repeat([]byte{0x22}, 16),
		Righ:      make([]byte, 80),
	}})
	if err != nil {
		t.Fatal(err)
	}
	releasedAtTag := ""
	if spec.releasedAt != "" {
		releasedAtTag = fmt.Sprintf(`<key>releasedAt</key><string>%s</string>`, spec.releasedAt)
	}
	meta := fmt.Sprintf(
		`<plist><dict><key>bundleId</key><string>%s</string><key>itemId</key><integer>%d</integer><key>name</key><string>%s</string><key>artistName</key><string>%s</string><key>version</key><string>%s</string><key>build</key><string>%s</string><key>minimumOs</key><string>%s</string>%s<key>cdHash</key><string>%s</string></dict></plist>`,
		spec.bundleId, spec.appId, spec.name, spec.artistName, spec.version, spec.build, spec.minimumOs, releasedAtTag, spec.cdHash,
	)
	entries := []zipEntrySpec{
		{name: "Payload/App.app/Info.plist", body: []byte(meta)},
		{name: "Payload/App.app/AppIcon60x60@2x.png", body: spec.iconPng},
	}
	if spec.withSinf {
		entries = append(entries, zipEntrySpec{name: "Payload/App.app/SC_Info/App.sinf", body: []byte("bound-sinf")})
	}
	if spec.tailFirst {
		entries = append(entries,
			zipEntrySpec{name: ipa.PortableManifestFilename, body: manifestRaw},
			zipEntrySpec{name: "Payload/App.app/_CodeSignature/CodeResources", body: []byte("<plist><dict/></plist>")},
		)
	} else {
		entries = append(entries,
			zipEntrySpec{name: "Payload/App.app/_CodeSignature/CodeResources", body: []byte("<plist><dict/></plist>")},
			zipEntrySpec{name: ipa.PortableManifestFilename, body: manifestRaw},
		)
	}
	return writeTestZipFile(t, filepath.Join(t.TempDir(), spec.bundleId+"-"+spec.build+".ipa"), entries)
}

func syntheticZipInspector(t *testing.T) InspectIpaFunc {
	t.Helper()
	return func(ipaPath string) (InspectResult, error) {
		zr, err := zip.OpenReader(ipaPath)
		if err != nil {
			return InspectResult{}, err
		}
		defer zr.Close()

		var metaXml string
		var iconRaw []byte
		var hasSinf, hasManifest bool
		for _, f := range zr.File {
			rc, err := f.Open()
			if err != nil {
				return InspectResult{}, err
			}
			body, err := io.ReadAll(rc)
			rc.Close()
			if err != nil {
				return InspectResult{}, err
			}
			switch {
			case f.Name == "Payload/App.app/Info.plist":
				metaXml = string(body)
			case strings.HasSuffix(f.Name, ".png"):
				iconRaw = body
			case strings.HasSuffix(f.Name, ".sinf"):
				hasSinf = true
			case f.Name == ipa.PortableManifestFilename:
				hasManifest = true
			}
		}
		if metaXml == "" || !hasManifest {
			return InspectResult{}, errors.New("missing synthetic metadata or manifest")
		}
		extract := func(key string) string {
			tag := "<key>" + key + "</key>"
			_, after, ok := strings.Cut(metaXml, tag)
			if !ok {
				return ""
			}
			if _, val, ok := strings.Cut(after, "<string>"); ok {
				res, _, _ := strings.Cut(val, "</string>")
				return res
			}
			if _, val, ok := strings.Cut(after, "<integer>"); ok {
				res, _, _ := strings.Cut(val, "</integer>")
				return res
			}
			return ""
		}
		itemId, _ := strconv.ParseInt(extract("itemId"), 10, 64)
		privacy := ipa.FilePrivacyClean
		if hasSinf {
			privacy = ipa.FilePrivacySinfTraces
		}
		atTail := len(zr.File) > 0 && zr.File[len(zr.File)-1].Name == ipa.PortableManifestFilename
		return InspectResult{
			Details: ipa.Details{
				Metadata: ipa.Metadata{
					Bundle:         extract("bundleId"),
					DisplayVersion: extract("version"),
					Version:        extract("build"),
					Name:           extract("name"),
					MinimumOs:      extract("minimumOs"),
					ReleasedAt:     extract("releasedAt"),
				},
				ItemId:     itemId,
				ArtistName: extract("artistName"),
				CodeSign: ipa.CodeSignDetails{
					Status:    ipa.CodeSignAppleAppStore,
					Integrity: ipa.CodeSignIntegrityValid,
					CdHash:    extract("cdHash"),
					CryptId:   1,
				},
				MetadataPrivacy:        ipa.MetadataAbsent,
				Privacy:                privacy,
				PortableManifest:       ipa.PortableValid,
				PortableManifestAtTail: atTail,
				PortableRecipeCount:    1,
			},
			Verify:  ipa.FairPlayVerifyVerified,
			IconRaw: iconRaw,
		}, nil
	}
}

func makeTestPngBytes(t *testing.T, fill color.NRGBA) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, 16, 16))
	for y := range 16 {
		for x := range 16 {
			img.SetNRGBA(x, y, fill)
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func writeTestZipFile(t *testing.T, dst string, entries []zipEntrySpec) string {
	t.Helper()
	f, err := os.Create(dst)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	for _, e := range entries {
		w, err := zw.Create(e.name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write(e.body); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	return dst
}

func TestAddIpaProgressAndSanitizedRawlog(t *testing.T) {
	mockGh := newMockGithubServer(t, "github_pat_super_secret_value")

	logPath := filepath.Join(t.TempDir(), "debug.log")
	stopRaw, err := rawlog.Start(logPath)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		_ = stopRaw()
	}()

	dataDir := t.TempDir()
	localKey := bytes.Repeat([]byte{0x42}, 32)
	svc, err := New(Config{
		DataDir:    dataDir,
		LocalKey:   localKey,
		ApiBaseUrl: mockGh.apiSrv.URL,
		HttpClient: mockGh.apiSrv.Client(),
		Now:        func() time.Time { return time.Date(2_026, time.December, 5, 11, 0, 0, 0, time.UTC) },
		InspectFn:  syntheticZipInspector(t),
	})
	if err != nil {
		t.Fatal(err)
	}
	defer svc.Close()

	ctx := context.Background()
	if _, err := svc.SetToken(ctx, "hyperion-cs", "appleseum-store", "github_pat_super_secret_value"); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Sync(ctx, "hyperion-cs", "appleseum-store"); err != nil {
		t.Fatal(err)
	}

	ipaPath := buildSyntheticStoreIpa(t, syntheticIpaSpec{
		bundleId:   "ru.secret.app",
		appId:      123_456,
		name:       "Secret App",
		artistName: "Secret Bank",
		version:    "1.0.0",
		build:      "10",
		minimumOs:  "15.0",
		cdHash:     strings.Repeat("a1", 20),
		iconPng:    makeTestPngBytes(t, color.NRGBA{R: 0x10, G: 0x90, B: 0x30, A: 0xff}),
	})
	if _, err := svc.CheckIpa(ctx, "hyperion-cs", "appleseum-store", ipaPath, false); err != nil {
		t.Fatal(err)
	}

	var addStages []wire.StoreAddStage
	if _, err := svc.AddIpaWithProgress(ctx, "hyperion-cs", "appleseum-store", ipaPath, wire.StoreAddOptions{}, func(ev wire.StoreAddEvent) {
		addStages = append(addStages, ev.Stage)
	}); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(addStages, []wire.StoreAddStage{wire.StoreAddPreparing}) {
		t.Fatalf("unexpected local AddIpaWithProgress stages = %v", addStages)
	}

	var stages []wire.StoreAddStage
	var events []wire.StoreAddEvent
	if _, err := svc.PushDraftWithProgress(ctx, "hyperion-cs", "appleseum-store", func(ev wire.StoreAddEvent) {
		events = append(events, ev)
		if len(stages) == 0 || stages[len(stages)-1] != ev.Stage {
			stages = append(stages, ev.Stage)
		}
	}); err != nil {
		t.Fatal(err)
	}

	wantOrder := []wire.StoreAddStage{wire.StoreAddSyncing, wire.StoreAddUploading, wire.StoreAddUpdating}
	if !slices.Equal(stages, wantOrder) {
		t.Fatalf("unexpected PushDraftWithProgress stages = %v, want %v", stages, wantOrder)
	}
	sawUploadProgress := false
	for _, ev := range events {
		if ev.Stage == wire.StoreAddUploading {
			if ev.Progress < 0 || ev.Progress > 99 || ev.Sent > ev.Total || ev.FileIndex != 1 || ev.FileCount != 1 {
				t.Fatalf("invalid upload progress event: %+v", ev)
			}
			if ev.Sent > 0 {
				sawUploadProgress = true
			}
		}
	}
	if !sawUploadProgress {
		t.Fatalf("expected byte progress events during upload, got %+v", events)
	}

	if err := stopRaw(); err != nil {
		t.Fatal(err)
	}
	rawBytes, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatal(err)
	}
	logText := string(rawBytes)
	for _, want := range []string{"store-admin set token", "store-admin sync", "store-admin check ipa", "store-admin add ipa", "store-admin push draft", "github op=upload-asset"} {
		if !strings.Contains(logText, want) {
			t.Fatalf("missing %q in raw debug log:\n%s", want, logText)
		}
	}
	for _, secret := range []string{"github_pat_super_secret_value", "store-maintainer", "ru.secret.app", ipaPath} {
		if strings.Contains(logText, secret) {
			t.Fatalf("raw debug log leaked sensitive value %q:\n%s", secret, logText)
		}
	}
}

func TestComputeDraftDiffIncludesTagsWithoutLatest(t *testing.T) {
	tagId := storeindex.NewTagId()
	idx := storeindex.Index{
		Version:   storeindex.FormatVersion,
		ReleaseId: "2026-12-05-001",
		Tags: []storeindex.Tag{
			{Id: tagId, Name: storeindex.LocalizedText{"ru": "РСХБ"}, Color: storeindex.TagColorGreen},
		},
		Bundles: []storeindex.Bundle{
			{
				Id:   "ru.rshb.dbo",
				Tags: []string{tagId},
				Versions: []storeindex.Version{
					{
						Version: "22.10.2",
						Build:   "22.10.2",
						File:    storeindex.AssetFile{Path: "2026-12-05-001/ru.rshb.dbo-22.10.2-11223344.ipa"},
					},
				},
			},
		},
	}
	diff := storeindex.ComputeDiff(nil, idx)
	if !slices.Equal(diff.TagsAdded, []string{"РСХБ"}) {
		t.Fatalf("expected TagsAdded=[РСХБ], got %v", diff.TagsAdded)
	}
	if len(diff.TagsUpdated) != 0 || len(diff.TagsRemoved) != 0 {
		t.Fatalf("expected empty TagsUpdated/TagsRemoved on initial release, got updated=%v removed=%v", diff.TagsUpdated, diff.TagsRemoved)
	}
	if len(diff.BundlesUpdated) != 0 {
		t.Fatalf("expected empty BundlesUpdated on initial release, got %v", diff.BundlesUpdated)
	}
	notes := storeindex.FormatReleaseNotes(idx, nil, diff)
	for _, want := range []string{
		"### Bundles added — 1 bundle (1 version)\n- `ru.rshb.dbo` v22.10.2\n",
		"### Tags added — 1 tag\n- РСХБ\n",
	} {
		if !strings.Contains(notes, want) {
			t.Fatalf("missing %q in release notes:\n%s", want, notes)
		}
	}
	if strings.Contains(notes, "### Bundles updated") || strings.Contains(notes, "### Tags updated") {
		t.Fatalf("did not expect updated sections on initial release:\n%s", notes)
	}
}

func TestComputeDraftDiffSkipsNewAppsAndSeparatesTags(t *testing.T) {
	tagKept := storeindex.NewTagId()
	tagRemoved := storeindex.NewTagId()
	tagAdded := storeindex.NewTagId()
	latest := storeindex.Index{
		Version:   storeindex.FormatVersion,
		ReleaseId: "2026-12-04-001",
		Tags: []storeindex.Tag{
			{Id: tagKept, Name: storeindex.LocalizedText{"ru": "Банки"}, Color: storeindex.TagColorBlue},
			{Id: tagRemoved, Name: storeindex.LocalizedText{"ru": "Устаревший"}, Color: storeindex.TagColorGray},
		},
		Bundles: []storeindex.Bundle{
			{
				Id:   "com.example.existing",
				Name: "Existing App",
				Tags: []string{tagKept},
				Versions: []storeindex.Version{
					{
						Version: "1.0.0",
						Build:   "1",
						CdHash:  "cd-existing",
						File:    storeindex.AssetFile{Path: "2026-12-04-001/com.example.existing-1.0.0-11111111.ipa"},
					},
				},
			},
		},
	}
	active := storeindex.Index{
		Version:   storeindex.FormatVersion,
		ReleaseId: "2026-12-05-001",
		Tags: []storeindex.Tag{
			{Id: tagKept, Name: storeindex.LocalizedText{"ru": "Финансы"}, Color: storeindex.TagColorBlue},
			{Id: tagAdded, Name: storeindex.LocalizedText{"ru": "Новое"}, Color: storeindex.TagColorGreen},
		},
		Bundles: []storeindex.Bundle{
			{
				Id:       "com.example.existing",
				Name:     "Existing App Renamed",
				Tags:     []string{tagKept},
				Aliases:  []string{"alias"},
				Versions: latest.Bundles[0].Versions,
			},
			{
				Id:      "com.example.brandnew",
				Name:    "Brand New App",
				Tags:    []string{tagKept},
				Aliases: []string{"newalias"},
				Versions: []storeindex.Version{
					{
						Version: "2.0.0",
						Build:   "2",
						CdHash:  "cd-new",
						File:    storeindex.AssetFile{Path: "2026-12-05-001/com.example.brandnew-2.0.0-22222222.ipa"},
					},
				},
			},
		},
	}

	diff := storeindex.ComputeDiff(&latest, active)
	if !slices.Equal(diff.BundlesUpdated, []string{"com.example.existing"}) {
		t.Fatalf("expected BundlesUpdated=[com.example.existing], got %v", diff.BundlesUpdated)
	}
	if !slices.Equal(diff.TagsAdded, []string{"Новое"}) {
		t.Fatalf("expected TagsAdded=[Новое], got %v", diff.TagsAdded)
	}
	if !slices.Equal(diff.TagsUpdated, []string{"Финансы"}) {
		t.Fatalf("expected TagsUpdated=[Финансы], got %v", diff.TagsUpdated)
	}
	if !slices.Equal(diff.TagsRemoved, []string{"Устаревший"}) {
		t.Fatalf("expected TagsRemoved=[Устаревший], got %v", diff.TagsRemoved)
	}
	notes := storeindex.FormatReleaseNotes(active, &latest, diff)
	if !strings.Contains(notes, "### Bundles updated — 1 bundle\n- `com.example.existing`\n") {
		t.Fatalf("expected Bundles updated line without tag label in notes:\n%s", notes)
	}
}

func TestEmptyTagPreservedAndDraftDeleteClearsReleaseNotes(t *testing.T) {
	const pat = "github_pat_synthetic_store_admin_token"
	ctx := context.Background()
	mockGh := newMockGithubServer(t, pat)
	curNow := time.Date(2_026, time.December, 5, 12, 0, 0, 0, time.UTC)

	svc, err := New(Config{
		DataDir:    t.TempDir(),
		LocalKey:   bytes.Repeat([]byte{0x42}, 32),
		ApiBaseUrl: mockGh.apiSrv.URL,
		Now:        func() time.Time { return curNow },
		InspectFn:  syntheticZipInspector(t),
	})
	if err != nil {
		t.Fatal(err)
	}
	defer svc.Close()

	if _, err := svc.SetToken(ctx, "hyperion-cs", "appleseum-store", pat); err != nil {
		t.Fatal(err)
	}
	ipaPath := buildSyntheticStoreIpa(t, syntheticIpaSpec{
		bundleId:  "com.example.alpha",
		appId:     100_001,
		name:      "Alpha App",
		version:   "1.0.0",
		build:     "100",
		minimumOs: "15.0",
		cdHash:    strings.Repeat("a1", 20),
		iconPng:   makeTestPngBytes(t, color.NRGBA{R: 0x11, G: 0x88, B: 0xee, A: 0xff}),
	})
	if _, err := svc.AddIpa(ctx, "hyperion-cs", "appleseum-store", ipaPath, wire.StoreAddOptions{}); err != nil {
		t.Fatal(err)
	}
	ov, err := svc.SaveTag(ctx, "hyperion-cs", "appleseum-store", wire.StoreTagSaveRequest{
		Name:    storeindex.LocalizedText{"ru": "РСХБ"},
		Color:   storeindex.TagColorAmber,
		Bundles: []string{"com.example.alpha"},
	})
	if err != nil || len(ov.Index.Tags) != 1 {
		t.Fatalf("expected 1 tag after SaveTag, got %+v err=%v", ov.Index.Tags, err)
	}
	tagId := ov.Index.Tags[0].Id

	// Detaching all bundles from the tag must keep the tag in Index and ReleaseNotes.
	ov, err = svc.SaveTag(ctx, "hyperion-cs", "appleseum-store", wire.StoreTagSaveRequest{
		Id:      tagId,
		Name:    storeindex.LocalizedText{"ru": "РСХБ"},
		Color:   storeindex.TagColorAmber,
		Bundles: []string{},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(ov.Index.Tags) != 1 || ov.Index.Tags[0].Id != tagId || len(ov.Index.Bundles[0].Tags) != 0 {
		t.Fatalf("expected empty tag preserved with id %q, got tags=%+v bundleTags=%+v", tagId, ov.Index.Tags, ov.Index.Bundles[0].Tags)
	}
	if !slices.Contains(ov.Diff.TagsAdded, "РСХБ") || !strings.Contains(ov.ReleaseNotes, "### Tags added — 1 tag\n- РСХБ\n") {
		t.Fatalf("expected empty tag kept in diff/releaseNotes, got diff=%+v notes:\n%s", ov.Diff, ov.ReleaseNotes)
	}

	// Explicitly deleting that draft-only tag (no LatestTag yet) must also clear it from TagsAdded / ReleaseNotes.
	ov, err = svc.DeleteTag(ctx, "hyperion-cs", "appleseum-store", tagId)
	if err != nil {
		t.Fatal(err)
	}
	if len(ov.Index.Tags) != 0 {
		t.Fatalf("expected tag deleted, got %+v", ov.Index.Tags)
	}
	if len(ov.Diff.TagsAdded) != 0 || len(ov.Diff.TagsUpdated) != 0 || len(ov.Diff.TagsRemoved) != 0 || strings.Contains(ov.ReleaseNotes, "### Tags") || strings.Contains(ov.ReleaseNotes, "РСХБ") {
		t.Fatalf("expected draft-only deleted tag cleared from releaseNotes, got diff=%+v notes:\n%s", ov.Diff, ov.ReleaseNotes)
	}
}

func TestLocalTagLifecycleDiffAfterPublish(t *testing.T) {
	const pat = "github_pat_tag_lifecycle"
	ctx := context.Background()
	mockGh := newMockGithubServer(t, pat)
	curNow := time.Date(2_026, 12, 8, 12, 0, 0, 0, time.UTC)

	svc, err := New(Config{
		DataDir:    t.TempDir(),
		LocalKey:   bytes.Repeat([]byte{0x47}, 32),
		ApiBaseUrl: mockGh.apiSrv.URL,
		Now:        func() time.Time { return curNow },
		InspectFn:  syntheticZipInspector(t),
	})
	if err != nil {
		t.Fatal(err)
	}
	defer svc.Close()

	if _, err := svc.SetToken(ctx, "hyperion-cs", "appleseum-store", pat); err != nil {
		t.Fatal(err)
	}
	ipaPath := buildSyntheticStoreIpa(t, syntheticIpaSpec{
		bundleId:  "com.example.base",
		appId:     300_001,
		name:      "Base App",
		version:   "1.0.0",
		build:     "10",
		minimumOs: "15.0",
		cdHash:    strings.Repeat("e5", 20),
		iconPng:   makeTestPngBytes(t, color.NRGBA{R: 0x33, G: 0x66, B: 0x99, A: 0xff}),
	})
	if _, err := svc.AddIpa(ctx, "hyperion-cs", "appleseum-store", ipaPath, wire.StoreAddOptions{}); err != nil {
		t.Fatal(err)
	}
	ov, err := svc.SaveTag(ctx, "hyperion-cs", "appleseum-store", wire.StoreTagSaveRequest{
		Name:  storeindex.LocalizedText{"en": "PublishedOne"},
		Color: storeindex.TagColorBlue,
	})
	if err != nil {
		t.Fatal(err)
	}
	tagOneId := ov.Index.Tags[0].Id
	if _, err := svc.SaveTag(ctx, "hyperion-cs", "appleseum-store", wire.StoreTagSaveRequest{
		Name:  storeindex.LocalizedText{"en": "PublishedTwo"},
		Color: storeindex.TagColorRed,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.PushDraft(ctx, "hyperion-cs", "appleseum-store"); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Publish(ctx, "hyperion-cs", "appleseum-store"); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Sync(ctx, "hyperion-cs", "appleseum-store"); err != nil {
		t.Fatal(err)
	}

	// Create a new draft-only tag, rename it (stays in TagsAdded), and verify a second draft-only tag deleted cleanly.
	ov, err = svc.SaveTag(ctx, "hyperion-cs", "appleseum-store", wire.StoreTagSaveRequest{
		Name:  storeindex.LocalizedText{"en": "DraftTemp"},
		Color: storeindex.TagColorAmber,
	})
	if err != nil {
		t.Fatal(err)
	}
	var tempId string
	for _, tg := range ov.Index.Tags {
		if tg.Name.Primary() == "DraftTemp" {
			tempId = tg.Id
		}
	}
	ov, err = svc.SaveTag(ctx, "hyperion-cs", "appleseum-store", wire.StoreTagSaveRequest{
		Id:    tempId,
		Name:  storeindex.LocalizedText{"en": "DraftRenamed"},
		Color: storeindex.TagColorAmber,
	})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(ov.Diff.TagsAdded, []string{"DraftRenamed"}) || len(ov.Diff.TagsUpdated) != 0 {
		t.Fatalf("expected renamed draft-only tag in TagsAdded only, got %+v", ov.Diff)
	}
	ov, err = svc.DeleteTag(ctx, "hyperion-cs", "appleseum-store", tempId)
	if err != nil {
		t.Fatal(err)
	}
	if len(ov.Diff.TagsAdded) != 0 || len(ov.Diff.TagsRemoved) != 0 {
		t.Fatalf("expected deleted draft-only tag absent from TagsAdded/TagsRemoved, got %+v", ov.Diff)
	}

	// Now create one kept draft tag, edit PublishedOne, and delete PublishedTwo (after editing it first).
	ov, err = svc.SaveTag(ctx, "hyperion-cs", "appleseum-store", wire.StoreTagSaveRequest{
		Name:  storeindex.LocalizedText{"en": "FreshTag"},
		Color: storeindex.TagColorGreen,
	})
	if err != nil {
		t.Fatal(err)
	}
	var tagTwoId string
	for _, tg := range ov.Index.Tags {
		if tg.Name.Primary() == "PublishedTwo" {
			tagTwoId = tg.Id
		}
	}
	if _, err := svc.SaveTag(ctx, "hyperion-cs", "appleseum-store", wire.StoreTagSaveRequest{
		Id:    tagOneId,
		Name:  storeindex.LocalizedText{"en": "PublishedOneEdited"},
		Color: storeindex.TagColorPurple,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.SaveTag(ctx, "hyperion-cs", "appleseum-store", wire.StoreTagSaveRequest{
		Id:    tagTwoId,
		Name:  storeindex.LocalizedText{"en": "PublishedTwoEdited"},
		Color: storeindex.TagColorRed,
	}); err != nil {
		t.Fatal(err)
	}
	ov, err = svc.DeleteTag(ctx, "hyperion-cs", "appleseum-store", tagTwoId)
	if err != nil {
		t.Fatal(err)
	}

	if !slices.Equal(ov.Diff.TagsAdded, []string{"FreshTag"}) {
		t.Fatalf("expected TagsAdded=[FreshTag], got %v", ov.Diff.TagsAdded)
	}
	if !slices.Equal(ov.Diff.TagsUpdated, []string{"PublishedOneEdited"}) {
		t.Fatalf("expected TagsUpdated=[PublishedOneEdited], got %v", ov.Diff.TagsUpdated)
	}
	if !slices.Equal(ov.Diff.TagsRemoved, []string{"PublishedTwo"}) {
		t.Fatalf("expected TagsRemoved=[PublishedTwo] (matching origin), got %v", ov.Diff.TagsRemoved)
	}
	for _, want := range []string{
		"### Tags added — 1 tag\n- FreshTag\n",
		"### Tags updated — 1 tag\n- PublishedOneEdited\n",
		"### Tags removed — 1 tag\n- PublishedTwo\n",
	} {
		if !strings.Contains(ov.ReleaseNotes, want) {
			t.Fatalf("missing %q in releaseNotes:\n%s", want, ov.ReleaseNotes)
		}
	}

	// Attaching a published bundle to an existing tag without changing tag fields puts the bundle in BundlesUpdated, not the tag in TagsUpdated.
	if _, err := svc.Sync(ctx, "hyperion-cs", "appleseum-store"); err != nil {
		t.Fatal(err)
	}
	ov, err = svc.SaveTag(ctx, "hyperion-cs", "appleseum-store", wire.StoreTagSaveRequest{
		Id:      tagOneId,
		Name:    storeindex.LocalizedText{"en": "PublishedOne"},
		Color:   storeindex.TagColorBlue,
		Bundles: []string{"com.example.base"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(ov.Diff.BundlesUpdated, []string{"com.example.base"}) || len(ov.Diff.TagsUpdated) != 0 {
		t.Fatalf("expected only BundlesUpdated=[com.example.base], got diff=%+v", ov.Diff)
	}
	if !strings.Contains(ov.ReleaseNotes, "### Bundles updated — 1 bundle\n- `com.example.base`\n") {
		t.Fatalf("expected Bundles updated without tag label in releaseNotes:\n%s", ov.ReleaseNotes)
	}

	// Reverting the bundle attachment clears BundlesUpdated back to empty diff.
	ov, err = svc.UpdateBundle(ctx, "hyperion-cs", "appleseum-store", "com.example.base", wire.StoreBundleUpdateRequest{
		Name: "Base App",
		Tags: []string{},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !ov.Diff.IsEmpty() {
		t.Fatalf("expected reverted edit to yield empty diff, got %+v", ov.Diff)
	}

	// Deleting a published version and re-adding the identical IPA cancels out cleanly.
	ov, err = svc.RemoveVersion(ctx, "hyperion-cs", "appleseum-store", "com.example.base", strings.Repeat("e5", 20))
	if err != nil {
		t.Fatal(err)
	}
	if len(ov.Diff.Removed) != 1 || !strings.Contains(ov.ReleaseNotes, "### Bundles removed — 1 bundle (1 version)\n- `com.example.base` v1.0.0 (`10`)\n") {
		t.Fatalf("expected removed version in releaseNotes, got diff=%+v notes:\n%s", ov.Diff, ov.ReleaseNotes)
	}
	ov, err = svc.AddIpa(ctx, "hyperion-cs", "appleseum-store", ipaPath, wire.StoreAddOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if len(ov.Diff.Added) != 0 || len(ov.Diff.Removed) != 0 || !ov.Diff.IsEmpty() {
		t.Fatalf("expected re-adding deleted published IPA to cancel out in diff, got %+v", ov.Diff)
	}

	// Removing a tagged published bundle preserves its [Tag]: prefix in Bundles removed.
	if _, err := svc.Sync(ctx, "hyperion-cs", "appleseum-store"); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.SaveTag(ctx, "hyperion-cs", "appleseum-store", wire.StoreTagSaveRequest{
		Id:      tagOneId,
		Name:    storeindex.LocalizedText{"en": "PublishedOne"},
		Color:   storeindex.TagColorBlue,
		Bundles: []string{"com.example.base"},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.PushDraft(ctx, "hyperion-cs", "appleseum-store"); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Publish(ctx, "hyperion-cs", "appleseum-store"); err != nil {
		t.Fatal(err)
	}
	ov, err = svc.RemoveVersion(ctx, "hyperion-cs", "appleseum-store", "com.example.base", strings.Repeat("e5", 20))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(ov.ReleaseNotes, "### Bundles removed — 1 bundle (1 version)\n- `com.example.base` v1.0.0 (`10`)\n") {
		t.Fatalf("expected Bundles removed without tag label after full bundle removal:\n%s", ov.ReleaseNotes)
	}
}

func TestMigratedV1DbBackfillsLatestIndexOnPush(t *testing.T) {
	const pat = "github_pat_migrated_v1"
	ctx := context.Background()
	mockGh := newMockGithubServer(t, pat)
	curNow := time.Date(2_026, 12, 8, 12, 0, 0, 0, time.UTC)

	svc, err := New(Config{
		DataDir:    t.TempDir(),
		LocalKey:   bytes.Repeat([]byte{0x49}, 32),
		ApiBaseUrl: mockGh.apiSrv.URL,
		Now:        func() time.Time { return curNow },
		InspectFn:  syntheticZipInspector(t),
	})
	if err != nil {
		t.Fatal(err)
	}
	defer svc.Close()

	if _, err := svc.SetToken(ctx, "hyperion-cs", "appleseum-store", pat); err != nil {
		t.Fatal(err)
	}
	ipaOne := buildSyntheticStoreIpa(t, syntheticIpaSpec{
		bundleId:  "com.example.first",
		appId:     400_001,
		name:      "First App",
		version:   "1.0.0",
		build:     "10",
		minimumOs: "15.0",
		cdHash:    strings.Repeat("f1", 20),
		iconPng:   makeTestPngBytes(t, color.NRGBA{R: 0x10, G: 0x20, B: 0x30, A: 0xff}),
	})
	if _, err := svc.AddIpa(ctx, "hyperion-cs", "appleseum-store", ipaOne, wire.StoreAddOptions{}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.PushDraft(ctx, "hyperion-cs", "appleseum-store"); err != nil {
		t.Fatal(err)
	}
	pub, err := svc.Publish(ctx, "hyperion-cs", "appleseum-store")
	if err != nil {
		t.Fatal(err)
	}

	// Simulate a migrated v1 store.db that has LatestTag != "" and empty LatestIndexYaml.
	storeDb, err := svc.openExistingDb("hyperion-cs", "appleseum-store")
	if err != nil {
		t.Fatal(err)
	}
	st, err := storeDb.LoadState(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := storeDb.SaveLatestIndex(ctx, nil); err != nil {
		t.Fatal(err)
	}

	// Add a second app locally before any Sync; Overview must NOT list the already-published app as added.
	ipaTwo := buildSyntheticStoreIpa(t, syntheticIpaSpec{
		bundleId:  "com.example.second",
		appId:     400_002,
		name:      "Second App",
		version:   "2.0.0",
		build:     "20",
		minimumOs: "15.0",
		cdHash:    strings.Repeat("f2", 20),
		iconPng:   makeTestPngBytes(t, color.NRGBA{R: 0x40, G: 0x50, B: 0x60, A: 0xff}),
	})
	ov, err := svc.AddIpa(ctx, "hyperion-cs", "appleseum-store", ipaTwo, wire.StoreAddOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if len(ov.Diff.Added) != 1 || ov.Diff.Added[0].BundleId != "com.example.second" {
		t.Fatalf("expected fallback diff to include only new draft app, got %+v (latestTag=%q)", ov.Diff, st.LatestTag)
	}

	// PushDraft backfills latest_index_yaml from GitHub and writes accurate Release Notes on the draft.
	ov, err = svc.PushDraft(ctx, "hyperion-cs", "appleseum-store")
	if err != nil {
		t.Fatal(err)
	}
	if len(ov.Diff.Added) != 1 || ov.Diff.Added[0].BundleId != "com.example.second" {
		t.Fatalf("expected PushDraft to backfill latest_index_yaml for %s, got diff=%+v", pub.ReleaseId, ov.Diff)
	}
	stAfter, err := storeDb.LoadState(ctx)
	if err != nil || len(stAfter.LatestIndexYaml) == 0 {
		t.Fatalf("expected LatestIndexYaml populated after PushDraft, got len=%d err=%v", len(stAfter.LatestIndexYaml), err)
	}
}

func TestStorePublishErrorsAndRetagNotes(t *testing.T) {
	const pat = "github_pat_publish_test"
	ctx := context.Background()
	curNow := time.Date(2_026, 12, 5, 10, 0, 0, 0, time.UTC)

	mockGh := newMockGithubServer(t, pat)
	mockGh.emptyRepo = true

	svc, err := New(Config{
		DataDir:    t.TempDir(),
		LocalKey:   bytes.Repeat([]byte{0x44}, 32),
		ApiBaseUrl: mockGh.apiSrv.URL,
		Now:        func() time.Time { return curNow },
		InspectFn:  syntheticZipInspector(t),
	})
	if err != nil {
		t.Fatal(err)
	}
	defer svc.Close()

	if _, err := svc.SetToken(ctx, "hyperion-cs", "appleseum-store", pat); err != nil {
		t.Fatal(err)
	}
	ipaPath := buildSyntheticStoreIpa(t, syntheticIpaSpec{
		bundleId:  "com.example.alpha",
		appId:     100_001,
		name:      "Alpha App",
		version:   "1.0.0",
		build:     "100",
		minimumOs: "15.0",
		cdHash:    strings.Repeat("a1", 20),
		iconPng:   makeTestPngBytes(t, color.NRGBA{R: 0x11, G: 0x88, B: 0xee, A: 0xff}),
	})
	if _, err := svc.AddIpa(ctx, "hyperion-cs", "appleseum-store", ipaPath, wire.StoreAddOptions{}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.PushDraft(ctx, "hyperion-cs", "appleseum-store"); err != nil {
		t.Fatal(err)
	}

	// Empty GitHub repository rejects publish with 422 -> StoreRepoEmpty, keeping draft intact.
	if _, err := svc.Publish(ctx, "hyperion-cs", "appleseum-store"); fault.Of(err) != fault.StoreRepoEmpty {
		t.Fatalf("expected fault.Of(err)==StoreRepoEmpty on empty repo publish, got code=%s err=%v", fault.Of(err), err)
	}
	mockGh.mu.Lock()
	draftStillPresent := len(mockGh.releases) == 1 && mockGh.releases[0].Draft
	mockGh.emptyRepo = false
	mockGh.patchFailStatus = http.StatusUnprocessableEntity
	mockGh.patchFailBody = `{"message":"Validation Failed","errors":[{"resource":"Release","code":"already_exists","field":"tag_name"}]}`
	mockGh.mu.Unlock()
	if !draftStillPresent {
		t.Fatalf("expected draft release to remain intact after empty-repo failure")
	}

	// Non-empty repo returning HTTP 422 must map to StoreGithubRejected, not StoreGithubUnavailable.
	if _, err := svc.Publish(ctx, "hyperion-cs", "appleseum-store"); fault.Of(err) != fault.StoreGithubRejected {
		t.Fatalf("expected fault.Of(err)==StoreGithubRejected on 422 publish error, got code=%s err=%v", fault.Of(err), err)
	}

	// Clear injected 422 and advance the clock to the next day to exercise retag + notes + make_latest.
	mockGh.mu.Lock()
	mockGh.patchFailStatus = 0
	mockGh.patchFailBody = ""
	mockGh.mu.Unlock()
	curNow = time.Date(2_026, 12, 6, 9, 15, 0, 0, time.UTC)

	pub, err := svc.Publish(ctx, "hyperion-cs", "appleseum-store")
	if err != nil {
		t.Fatalf("Publish after clearing failure: %v", err)
	}
	if pub.ReleaseId != "2026-12-06-001" {
		t.Fatalf("expected retagged releaseId 2026-12-06-001, got %q", pub.ReleaseId)
	}
	mockGh.mu.Lock()
	makeLatest := mockGh.lastMakeLatest
	publishedRel := mockGh.releases[0]
	var indexRaw []byte
	for _, a := range publishedRel.Assets {
		if a.Name == storeindex.IndexArchiveFilename {
			indexRaw = mockGh.assetBodies[a.Id]
		}
	}
	mockGh.mu.Unlock()
	if makeLatest != "true" {
		t.Fatalf("expected make_latest=true on publish, got %q", makeLatest)
	}
	if publishedRel.Draft || publishedRel.TagName != "2026-12-06-001" {
		t.Fatalf("expected published release with new tag, got draft=%t tag=%q", publishedRel.Draft, publishedRel.TagName)
	}
	if !strings.Contains(publishedRel.Body, "Release `2026-12-06-001`") || strings.Contains(publishedRel.Body, "2026-12-05-001") {
		t.Fatalf("expected release notes updated to new tag, got:\n%s", publishedRel.Body)
	}
	idx, err := storeindex.ReadIndexZip(indexRaw)
	if err != nil {
		t.Fatal(err)
	}
	if idx.ReleaseId != "2026-12-06-001" {
		t.Fatalf("expected index releaseId updated, got releaseId=%q", idx.ReleaseId)
	}
}

func TestInspectCandidatePrefersItemName(t *testing.T) {
	ipaPath := writeTestZipFile(t, filepath.Join(t.TempDir(), "tcssme.ipa"), []zipEntrySpec{
		{name: "Payload/App.app/Info.plist", body: []byte("stub")},
	})
	res, _, err := inspectCandidate(ipaPath, storeindex.Index{}, false, func(string) (InspectResult, error) {
		return InspectResult{
			Details: ipa.Details{
				ItemId:   1_239_730_629,
				ItemName: "Tinkoff Business",
				Metadata: ipa.Metadata{
					Bundle:         "ru.tcsbank.TCSSME",
					Version:        "76717",
					DisplayVersion: "2.84",
					Name:           "TCSSME",
				},
				CodeSign: ipa.CodeSignDetails{
					Status:    ipa.CodeSignAppleAppStore,
					Integrity: ipa.CodeSignIntegrityValid,
					CdHash:    strings.Repeat("ab", 20),
				},
				Privacy: ipa.FilePrivacyClean,
			},
		}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if !res.Valid || res.Name != "Tinkoff Business" {
		t.Fatalf("expected valid check preferring ItemName, got valid=%v name=%q errors=%v", res.Valid, res.Name, res.Errors)
	}
}

func TestBackgroundPushSurvivesCallerCancelAndShutdown(t *testing.T) {
	const pat = "github_pat_bg_push"
	mockGh := newMockGithubServer(t, pat)
	uploadStarted := make(chan struct{})
	releaseUpload := make(chan int)
	var uploadCalls sync.Mutex
	uploadCount := 0
	var startOnce sync.Once
	mockGh.onUpload = func(name string, reqCtx context.Context) int {
		if !strings.HasSuffix(name, ".ipa") {
			return 0
		}
		uploadCalls.Lock()
		uploadCount++
		uploadCalls.Unlock()
		startOnce.Do(func() { close(uploadStarted) })
		select {
		case status := <-releaseUpload:
			return status
		case <-reqCtx.Done():
			return http.StatusServiceUnavailable
		}
	}

	svc, err := New(Config{
		DataDir:    t.TempDir(),
		LocalKey:   bytes.Repeat([]byte{0x55}, 32),
		ApiBaseUrl: mockGh.apiSrv.URL,
		Now:        func() time.Time { return time.Date(2_026, 12, 8, 12, 0, 0, 0, time.UTC) },
		InspectFn:  syntheticZipInspector(t),
	})
	if err != nil {
		t.Fatal(err)
	}
	defer svc.Close()

	ctx := context.Background()
	if _, err := svc.SetToken(ctx, "hyperion-cs", "appleseum-store", pat); err != nil {
		t.Fatal(err)
	}
	ipaPath := buildSyntheticStoreIpa(t, syntheticIpaSpec{
		bundleId:  "com.example.bg",
		appId:     200_001,
		name:      "Bg App",
		version:   "1.0.0",
		build:     "10",
		minimumOs: "15.0",
		cdHash:    strings.Repeat("b2", 20),
		iconPng:   makeTestPngBytes(t, color.NRGBA{R: 0x20, G: 0x90, B: 0x50, A: 0xff}),
	})
	if _, err := svc.AddIpa(ctx, "hyperion-cs", "appleseum-store", ipaPath, wire.StoreAddOptions{}); err != nil {
		t.Fatal(err)
	}

	callerCtx, cancelCaller := context.WithCancel(ctx)
	startDone := make(chan error, 1)
	go func() {
		_, err := svc.StartPush(callerCtx, "hyperion-cs", "appleseum-store", nil)
		startDone <- err
	}()

	<-uploadStarted
	cancelCaller()
	if err := <-startDone; !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled on caller cancel, got %v", err)
	}

	// Overview reports active uploading status.
	ov, err := svc.Overview(ctx, "hyperion-cs", "appleseum-store")
	if err != nil {
		t.Fatal(err)
	}
	if ov.Push == nil || ov.Push.Stage != wire.StoreAddUploading {
		t.Fatalf("expected active uploading status in overview, got %+v", ov.Push)
	}

	// Concurrent mutations must fail immediately with fault.Busy while pushing.
	if _, err := svc.Sync(ctx, "hyperion-cs", "appleseum-store"); !errors.Is(err, fault.Busy) {
		t.Fatalf("expected fault.Busy from Sync during push, got %v", err)
	}
	if _, err := svc.SaveTag(ctx, "hyperion-cs", "appleseum-store", wire.StoreTagSaveRequest{
		Name:  storeindex.LocalizedText{"en": "Busy"},
		Color: storeindex.TagColorBlue,
	}); !errors.Is(err, fault.Busy) {
		t.Fatalf("expected fault.Busy from SaveTag during push, got %v", err)
	}
	if err := svc.RemoveStore("hyperion-cs", "appleseum-store"); !errors.Is(err, fault.Busy) {
		t.Fatalf("expected fault.Busy from RemoveStore during push, got %v", err)
	}
	if _, err := svc.Publish(ctx, "hyperion-cs", "appleseum-store"); !errors.Is(err, fault.Busy) {
		t.Fatalf("expected fault.Busy from Publish during push, got %v", err)
	}

	// Calling StartPush again attaches to the existing job without launching a duplicate upload.
	joinDone := make(chan wire.StoreOverview, 1)
	joinErr := make(chan error, 1)
	go func() {
		joined, err := svc.StartPush(ctx, "hyperion-cs", "appleseum-store", nil)
		joinDone <- joined
		joinErr <- err
	}()

	// Attaching via WatchPush receives live progress and final overview.
	watchEvents := make(chan wire.StoreAddEvent, 16)
	watchDone := make(chan wire.StoreOverview, 1)
	watchErr := make(chan error, 1)
	go func() {
		watched, err := svc.WatchPush(ctx, "hyperion-cs", "appleseum-store", func(ev wire.StoreAddEvent) {
			watchEvents <- ev
		})
		watchDone <- watched
		watchErr <- err
	}()

	// Ensure WatchPush receives the current uploading snapshot before releasing the upload.
	firstEv := <-watchEvents
	if firstEv.Stage != wire.StoreAddUploading {
		t.Fatalf("expected initial watched stage uploading, got %+v", firstEv)
	}

	close(releaseUpload)
	if err := <-joinErr; err != nil {
		t.Fatalf("second StartPush failed: %v", err)
	}
	if err := <-watchErr; err != nil {
		t.Fatalf("WatchPush failed: %v", err)
	}
	joinedOv := <-joinDone
	watchedOv := <-watchDone
	if joinedOv.Push != nil || watchedOv.Push != nil || watchedOv.HasLocalChanges || !watchedOv.HasDraft {
		t.Fatalf("unexpected finished push overviews: joined=%+v watched=%+v", joinedOv.Push, watchedOv)
	}

	uploadCalls.Lock()
	calls := uploadCount
	uploadCalls.Unlock()
	if calls != 1 {
		t.Fatalf("expected exactly 1 IPA upload across StartPush calls, got %d", calls)
	}

	// Failed background push is replayed by WatchPush, then cleared on next mutation.
	ipaPath2 := buildSyntheticStoreIpa(t, syntheticIpaSpec{
		bundleId:  "com.example.bg2",
		appId:     200_002,
		name:      "Bg App 2",
		version:   "1.0.0",
		build:     "20",
		minimumOs: "15.0",
		cdHash:    strings.Repeat("c3", 20),
		iconPng:   makeTestPngBytes(t, color.NRGBA{R: 0x90, G: 0x30, B: 0x40, A: 0xff}),
	})
	if _, err := svc.AddIpa(ctx, "hyperion-cs", "appleseum-store", ipaPath2, wire.StoreAddOptions{}); err != nil {
		t.Fatal(err)
	}

	mockGh.mu.Lock()
	mockGh.onUpload = func(name string, _ context.Context) int {
		if !strings.HasSuffix(name, ".ipa") {
			return 0
		}
		return http.StatusBadGateway
	}
	mockGh.mu.Unlock()

	if _, err := svc.StartPush(ctx, "hyperion-cs", "appleseum-store", nil); !errors.Is(err, fault.StoreGithubUnavailable) {
		t.Fatalf("expected StoreGithubUnavailable on failed push, got %v", err)
	}
	if _, err := svc.WatchPush(ctx, "hyperion-cs", "appleseum-store", nil); !errors.Is(err, fault.StoreGithubUnavailable) {
		t.Fatalf("expected WatchPush to replay StoreGithubUnavailable, got %v", err)
	}

	// A subsequent mutation clears the finished failed push result.
	if _, err := svc.SaveTag(ctx, "hyperion-cs", "appleseum-store", wire.StoreTagSaveRequest{
		Name:  storeindex.LocalizedText{"en": "Cleared"},
		Color: storeindex.TagColorGreen,
	}); err != nil {
		t.Fatal(err)
	}
	clearedOv, err := svc.WatchPush(ctx, "hyperion-cs", "appleseum-store", nil)
	if err != nil {
		t.Fatalf("expected WatchPush to fall back to Overview after mutation, got %v", err)
	}
	if clearedOv.Push != nil {
		t.Fatalf("expected nil push in cleared overview, got %+v", clearedOv.Push)
	}

	// BeginShutdown cancels an in-flight background push and observers receive fault.ServerUnavailable.
	shutdownStarted := make(chan struct{})
	var shutOnce sync.Once
	mockGh.mu.Lock()
	mockGh.onUpload = func(name string, reqCtx context.Context) int {
		if !strings.HasSuffix(name, ".ipa") {
			return 0
		}
		shutOnce.Do(func() { close(shutdownStarted) })
		<-reqCtx.Done()
		return http.StatusServiceUnavailable
	}
	mockGh.mu.Unlock()

	shutErr := make(chan error, 1)
	go func() {
		_, err := svc.StartPush(context.Background(), "hyperion-cs", "appleseum-store", nil)
		shutErr <- err
	}()
	<-shutdownStarted
	svc.BeginShutdown()
	if err := <-shutErr; !errors.Is(err, fault.ServerUnavailable) {
		t.Fatalf("expected fault.ServerUnavailable after BeginShutdown, got %v", err)
	}
}

func TestCheckAndPrepareNormalizesLegacyZipHeaders(t *testing.T) {
	ctx := context.Background()
	baseInspect := syntheticZipInspector(t)
	normInspect := func(ipaPath string) (InspectResult, error) {
		res, err := baseInspect(ipaPath)
		if err != nil {
			return InspectResult{}, err
		}
		needNorm, normErr := ipa.NeedsZipNormalization(ipaPath)
		if normErr != nil {
			return InspectResult{}, normErr
		}
		res.Details.NeedsZipNormalization = needNorm
		return res, nil
	}

	rawPath := buildSyntheticStoreIpa(t, syntheticIpaSpec{
		bundleId:   "com.example.norm",
		appId:      200_001,
		name:       "Norm App",
		artistName: "Norm LLC",
		version:    "1.0.0",
		build:      "1",
		minimumOs:  "15.0",
		cdHash:     strings.Repeat("d4", 20),
		iconPng:    makeTestPngBytes(t, color.NRGBA{R: 0x20, G: 0x60, B: 0x90, A: 0xff}),
	})
	// Rewrite rawPath with a Store + 0x8 entry so NeedsZipNormalization returns true.
	var legacyBuf bytes.Buffer
	zr, err := zip.OpenReader(rawPath)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(&legacyBuf)
	for _, f := range zr.File {
		rc, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		body, err := io.ReadAll(rc)
		rc.Close()
		if err != nil {
			t.Fatal(err)
		}
		w, err := zw.CreateHeader(&zip.FileHeader{Name: f.Name, Method: zip.Store})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write(body); err != nil {
			t.Fatal(err)
		}
	}
	zr.Close()
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	legacyPath := filepath.Join(t.TempDir(), "legacy.ipa")
	if err := os.WriteFile(legacyPath, legacyBuf.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}

	checkRes, _, err := inspectCandidate(legacyPath, storeindex.Index{}, false, normInspect)
	if err != nil || !checkRes.Valid || !checkRes.NeedsRepack || len(checkRes.Warnings) == 0 {
		t.Fatalf("expected valid IPA with ZIP normalization repack warning, got %+v err=%v", checkRes, err)
	}

	prepared, err := prepareCandidate(ctx, legacyPath, t.TempDir(), "2026-12-09-001", storeindex.Index{}, false, normInspect)
	if err != nil {
		t.Fatalf("prepareCandidate: %v", err)
	}
	if !prepared.repacked {
		t.Fatal("expected prepared.repacked=true")
	}
	needNormAfter, err := ipa.NeedsZipNormalization(prepared.filePath)
	if err != nil || needNormAfter {
		t.Fatalf("NeedsZipNormalization(prepared) = (%v, %v), want (false, nil)", needNormAfter, err)
	}
}

func TestPushDraftOnEmptyRepoWithAndWithoutIconsChanged(t *testing.T) {
	const pat = "github_pat_empty_push_test"
	ctx := context.Background()
	curNow := time.Date(2_026, 12, 5, 10, 0, 0, 0, time.UTC)

	mockGh := newMockGithubServer(t, pat)
	mockGh.emptyRepo = true

	svc, err := New(Config{
		DataDir:    t.TempDir(),
		LocalKey:   bytes.Repeat([]byte{0x45}, 32),
		ApiBaseUrl: mockGh.apiSrv.URL,
		Now:        func() time.Time { return curNow },
		InspectFn:  syntheticZipInspector(t),
	})
	if err != nil {
		t.Fatal(err)
	}
	defer svc.Close()

	if _, err := svc.SetToken(ctx, "hyperion-cs", "appleseum-store", pat); err != nil {
		t.Fatal(err)
	}
	// First push on empty repo after local edits were reverted (diff is empty, IconsChanged == false, latestIdx == nil).
	if _, err := svc.SaveCategory(ctx, "hyperion-cs", "appleseum-store", wire.StoreCategorySaveRequest{
		Id:   "utilities",
		Name: storeindex.LocalizedText{"en": "Utilities"},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.DeleteCategory(ctx, "hyperion-cs", "appleseum-store", "utilities"); err != nil {
		t.Fatal(err)
	}
	ov, err := svc.PushDraft(ctx, "hyperion-cs", "appleseum-store")
	if err != nil {
		t.Fatalf("PushDraft empty repo no-op without latestIdx failed: %v", err)
	}
	if ov.HasDraft || ov.LatestTag != "" || ov.HasLocalChanges {
		t.Fatalf("expected HasDraft=false LatestTag='' HasLocalChanges=false after empty no-op push, got %+v", ov)
	}

	// Upload + delete an icon-bearing IPA so diff is empty again while IconsChanged == true and latestIdx == nil.
	ipaPath := buildSyntheticStoreIpa(t, syntheticIpaSpec{
		bundleId:  "com.example.emptyrepo",
		appId:     300_001,
		name:      "Empty Repo App",
		version:   "1.0.0",
		build:     "1",
		minimumOs: "15.0",
		cdHash:    strings.Repeat("e1", 20),
		iconPng:   makeTestPngBytes(t, color.NRGBA{R: 0x33, G: 0xaa, B: 0x55, A: 0xff}),
	})
	if _, err := svc.AddIpa(ctx, "hyperion-cs", "appleseum-store", ipaPath, wire.StoreAddOptions{}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.DeleteBundle(ctx, "hyperion-cs", "appleseum-store", "com.example.emptyrepo"); err != nil {
		t.Fatal(err)
	}
	ov, err = svc.PushDraft(ctx, "hyperion-cs", "appleseum-store")
	if err != nil {
		t.Fatalf("PushDraft empty repo with IconsChanged=true & empty index failed: %v", err)
	}
	if ov.HasDraft || ov.HasLocalChanges {
		t.Fatalf("expected cleared empty-repo state when all staged changes were deleted, got %+v", ov)
	}

	// Second push on empty repo with an IPA + new icon (latestIdx == nil).
	if _, err := svc.AddIpa(ctx, "hyperion-cs", "appleseum-store", ipaPath, wire.StoreAddOptions{}); err != nil {
		t.Fatal(err)
	}
	ov, err = svc.PushDraft(ctx, "hyperion-cs", "appleseum-store")
	if err != nil {
		t.Fatalf("PushDraft empty repo with icons failed: %v", err)
	}
	if ov.Index == nil || len(ov.Index.Bundles) != 1 || ov.HasLocalChanges {
		t.Fatalf("expected clean synced draft on empty repo, got bundles=%v hasLocalChanges=%t", ov.Index, ov.HasLocalChanges)
	}
	mockGh.mu.Lock()
	var indexRaw []byte
	for _, a := range mockGh.releases[0].Assets {
		if a.Name == storeindex.IndexArchiveFilename {
			indexRaw = mockGh.assetBodies[a.Id]
		}
	}
	mockGh.mu.Unlock()
	idx, err := storeindex.ReadIndexZip(indexRaw)
	if err != nil {
		t.Fatal(err)
	}
	if idx.ReleaseId != "2026-12-05-001" {
		t.Fatalf("expected draft ReleaseId=2026-12-05-001 on empty repo push, got %q", idx.ReleaseId)
	}
}

func TestPublishRetriesWhenDraftTagMatchesNextTagWithStaleIndexReleaseId(t *testing.T) {
	const pat = "github_pat_retry_publish_test"
	ctx := context.Background()
	curNow := time.Date(2_026, 12, 5, 10, 0, 0, 0, time.UTC)

	mockGh := newMockGithubServer(t, pat)
	svc, err := New(Config{
		DataDir:    t.TempDir(),
		LocalKey:   bytes.Repeat([]byte{0x46}, 32),
		ApiBaseUrl: mockGh.apiSrv.URL,
		Now:        func() time.Time { return curNow },
		InspectFn:  syntheticZipInspector(t),
	})
	if err != nil {
		t.Fatal(err)
	}
	defer svc.Close()

	if _, err := svc.SetToken(ctx, "hyperion-cs", "appleseum-store", pat); err != nil {
		t.Fatal(err)
	}
	ipaPath := buildSyntheticStoreIpa(t, syntheticIpaSpec{
		bundleId:  "com.example.retry",
		appId:     300_002,
		name:      "Retry App",
		version:   "1.0.0",
		build:     "1",
		minimumOs: "15.0",
		cdHash:    strings.Repeat("f2", 20),
		iconPng:   makeTestPngBytes(t, color.NRGBA{R: 0xcc, G: 0x44, B: 0x22, A: 0xff}),
	})
	if _, err := svc.AddIpa(ctx, "hyperion-cs", "appleseum-store", ipaPath, wire.StoreAddOptions{}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.PushDraft(ctx, "hyperion-cs", "appleseum-store"); err != nil {
		t.Fatal(err)
	}

	// Simulate an interrupted prior publish: draft already has tag 2026-12-05-001,
	// while its uploaded index.zip still carries an empty ReleaseId.
	mockGh.mu.Lock()
	if len(mockGh.releases) != 1 || !mockGh.releases[0].Draft {
		mockGh.mu.Unlock()
		t.Fatalf("expected 1 draft release")
	}
	mockGh.releases[0].TagName = "2026-12-05-001"
	mockGh.mu.Unlock()

	pub, err := svc.Publish(ctx, "hyperion-cs", "appleseum-store")
	if err != nil {
		t.Fatalf("Publish retry with matching draft tag: %v", err)
	}
	if pub.ReleaseId != "2026-12-05-001" {
		t.Fatalf("expected ReleaseId=2026-12-05-001, got %q", pub.ReleaseId)
	}
	mockGh.mu.Lock()
	var indexRaw []byte
	for _, a := range mockGh.releases[0].Assets {
		if a.Name == storeindex.IndexArchiveFilename {
			indexRaw = mockGh.assetBodies[a.Id]
		}
	}
	mockGh.mu.Unlock()
	idx, err := storeindex.ReadIndexZip(indexRaw)
	if err != nil {
		t.Fatal(err)
	}
	if idx.ReleaseId != "2026-12-05-001" {
		t.Fatalf("expected stamped index ReleaseId=2026-12-05-001 on retry, got %q", idx.ReleaseId)
	}
}

func TestOverviewAndSnapshotIgnoreLegacyV1IndexWithTags(t *testing.T) {
	ctx := context.Background()
	prodId := storeindex.NewProductId()
	v2Idx := storeindex.Index{
		Version:   storeindex.FormatVersion,
		Store:     storeindex.StoreMeta{Id: storeindex.DefStoreId, Name: storeindex.DefStoreName, FilesUrl: storeindex.DefStoreFilesUrl},
		ReleaseId: "2026-12-07-001",
		Products: []storeindex.Product{
			{Id: prodId, Name: "Т-Банк"},
		},
		Bundles: []storeindex.Bundle{
			{
				Id:        "com.example.bank",
				ProductId: prodId,
				Name:      "Bank Clone",
				Versions: []storeindex.Version{
					{
						Version:    "1.0",
						Build:      "10",
						ReleasedAt: "2026-12-07T10:00:00Z",
						CdHash:     strings.Repeat("ab", 20),
						File: storeindex.AssetFile{
							Path:   "2026-12-07-001/com.example.bank-1.0-10-aaaaaaaa.ipa",
							Size:   1_024,
							Sha256: strings.Repeat("cd", 32),
						},
					},
				},
			},
		},
	}
	_, legacyYaml, err := storeindex.BuildLegacyIndexZip(v2Idx, 0)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(legacyYaml, []byte("version: 1")) || !bytes.Contains(legacyYaml, []byte("tags:")) {
		t.Fatalf("expected legacy v1 YAML with tags, got:\n%s", string(legacyYaml))
	}

	svc, err := New(Config{
		DataDir:  t.TempDir(),
		LocalKey: bytes.Repeat([]byte{0x47}, 32),
	})
	if err != nil {
		t.Fatal(err)
	}
	defer svc.Close()

	storeDb, err := svc.openExistingDb("hyperion-cs", "appleseum-store")
	if err != nil {
		t.Fatal(err)
	}
	if err := storeDb.SaveSyncState(ctx, 0, "", "", "2026-12-07-001", "", legacyYaml, nil, "2026-12-07T10:00:00Z"); err != nil {
		t.Fatal(err)
	}

	ov, err := svc.Overview(ctx, "hyperion-cs", "appleseum-store")
	if err != nil {
		t.Fatalf("Overview failed on cached legacy v1 index: %v", err)
	}
	if ov.Index != nil {
		t.Fatalf("expected nil Index for cached legacy v1 index, got %+v", ov.Index)
	}
	if ov.LatestTag != "2026-12-07-001" {
		t.Fatalf("expected LatestTag=2026-12-07-001, got %q", ov.LatestTag)
	}

	snap, _, _, rev, err := svc.DefSnapshot(ctx)
	if err != nil {
		t.Fatalf("DefSnapshot failed on cached legacy v1 index: %v", err)
	}
	if snap != nil || rev != "empty" {
		t.Fatalf("expected nil snapshot and rev=empty, got snap=%+v rev=%q", snap, rev)
	}

	st, err := storeDb.LoadState(ctx)
	if err != nil {
		t.Fatal(err)
	}
	curIdx, err := svc.currentIndexOrEmpty(st, "hyperion-cs", "appleseum-store")
	if err != nil {
		t.Fatalf("currentIndexOrEmpty failed on cached legacy v1 index: %v", err)
	}
	if curIdx.Version != storeindex.FormatVersion || len(curIdx.Bundles) != 0 {
		t.Fatalf("expected empty v2 index, got version=%d bundles=%d", curIdx.Version, len(curIdx.Bundles))
	}
}

func TestStoreAdminEntityChangesAndCategoryGuards(t *testing.T) {
	ctx := context.Background()
	svc, err := New(Config{
		DataDir:   t.TempDir(),
		LocalKey:  bytes.Repeat([]byte{0x52}, 32),
		InspectFn: syntheticZipInspector(t),
	})
	if err != nil {
		t.Fatal(err)
	}
	defer svc.Close()

	ipaPath := buildSyntheticStoreIpa(t, syntheticIpaSpec{
		bundleId:  "ru.novikom.logistin",
		appId:     500_001,
		name:      "LogistIn",
		version:   "1.0",
		build:     "1",
		minimumOs: "15.0",
		cdHash:    strings.Repeat("a1", 20),
		iconPng:   makeTestPngBytes(t, color.NRGBA{R: 0x10, G: 0x40, B: 0x90, A: 0xff}),
	})
	if _, err := svc.AddIpa(ctx, "hyperion-cs", "appleseum-store", ipaPath, wire.StoreAddOptions{}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.SaveCategory(ctx, "hyperion-cs", "appleseum-store", wire.StoreCategorySaveRequest{
		Id:   "finance",
		Name: storeindex.LocalizedText{"en": "Finance", "ru": "Финансы"},
	}); err != nil {
		t.Fatal(err)
	}
	iconRes, err := svc.UploadIcon("hyperion-cs", "appleseum-store", makeTestPngBytes(t, color.NRGBA{R: 0x20, G: 0x60, B: 0xa0, A: 0xff}))
	if err != nil {
		t.Fatal(err)
	}
	ov, err := svc.SaveProduct(ctx, "hyperion-cs", "appleseum-store", wire.StoreProductSaveRequest{
		Name:       "НовикомБанк",
		Icon:       iconRes.Icon,
		Country:    "ru",
		Categories: []string{"finance"},
		Bundles:    []string{"ru.novikom.logistin"},
	})
	if err != nil {
		t.Fatal(err)
	}
	prodId := ov.Index.Products[0].Id
	if !slices.Contains(ov.Changes.BundlesAdded, "ru.novikom.logistin") ||
		!slices.Contains(ov.Changes.ProductsAdded, prodId) ||
		!slices.Contains(ov.Changes.CategoriesAdded, "finance") {
		t.Fatalf("unexpected Changes: %+v", ov.Changes)
	}

	desc := storeindex.LocalizedText{"ru": "Нужна активация\nlogistin://common-host/facadeHost?qr=123"}
	ov, err = svc.UpdateBundle(ctx, "hyperion-cs", "appleseum-store", "ru.novikom.logistin", wire.StoreBundleUpdateRequest{
		ProductId:   prodId,
		Name:        "LogistIn",
		Country:     "us",
		Categories:  []string{"finance"},
		Aliases:     []string{"should-be-cleared"},
		Description: desc,
	})
	if err != nil {
		t.Fatal(err)
	}
	b, _, ok := storeindex.FindBundle(*ov.Index, "ru.novikom.logistin")
	if !ok || b.Country != "" || len(b.Categories) != 0 || len(b.Aliases) != 0 || !b.Description.Equal(desc) {
		t.Fatalf("expected product link to clear conflict fields and keep description, got %+v", b)
	}

	if _, err := svc.DeleteCategory(ctx, "hyperion-cs", "appleseum-store", "finance"); !errors.Is(err, fault.StoreCategoryRequiredByProducts) {
		t.Fatalf("expected StoreCategoryRequiredByProducts, got %v", err)
	} else {
		var det *fault.DetailError
		if !errors.As(err, &det) || !slices.Equal(det.Items, []string{prodId}) {
			t.Fatalf("unexpected DetailError: %+v", det)
		}
	}
}

func TestStoreAdminDefSnapshotTracksActiveDraft(t *testing.T) {
	ctx := context.Background()
	dataDir := t.TempDir()
	key := bytes.Repeat([]byte{0x53}, 32)

	mockGh := newMockGithubServer(t, "ghp_env_token")

	svc, err := New(Config{
		DataDir:    dataDir,
		LocalKey:   key,
		DefRepo:    "hyperion-cs/appleseum-store",
		EnvToken:   "ghp_env_token",
		ApiBaseUrl: mockGh.apiSrv.URL,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer svc.Close()

	// No DB yet -> DefSnapshot returns nil index without error.
	if snap, _, _, rev, err := svc.DefSnapshot(ctx); err != nil || snap != nil || rev != "empty" {
		t.Fatalf("expected empty snapshot before DB exists, got snap=%+v rev=%q err=%v", snap, rev, err)
	}

	// Empty synced repo without draft -> still nil snapshot.
	if _, err := svc.Sync(ctx, "hyperion-cs", "appleseum-store"); err != nil {
		t.Fatal(err)
	}
	if snap, _, _, rev, err := svc.DefSnapshot(ctx); err != nil || snap != nil || rev != "empty" {
		t.Fatalf("expected empty snapshot on clean repo without draft, got snap=%+v rev=%q err=%v", snap, rev, err)
	}

	// Local change creates active draft snapshot.
	if _, err := svc.SaveCategory(ctx, "hyperion-cs", "appleseum-store", wire.StoreCategorySaveRequest{
		Id:   "utils",
		Name: storeindex.LocalizedText{"en": "Utilities"},
	}); err != nil {
		t.Fatal(err)
	}
	if snap, _, _, rev, err := svc.DefSnapshot(ctx); err != nil || snap == nil || rev == "" || rev == "empty" {
		t.Fatalf("expected non-empty snapshot while local changes exist, got snap=%+v rev=%q err=%v", snap, rev, err)
	}

	// Pushing and publishing clears the draft snapshot immediately (invalidating cached rev).
	if _, err := svc.PushDraft(ctx, "hyperion-cs", "appleseum-store"); err != nil {
		t.Fatal(err)
	}
	if snap, _, _, _, err := svc.DefSnapshot(ctx); err != nil || snap == nil {
		t.Fatalf("expected draft snapshot while pushed draft release exists, got snap=%+v err=%v", snap, err)
	}
	if _, err := svc.Publish(ctx, "hyperion-cs", "appleseum-store"); err != nil {
		t.Fatal(err)
	}
	if snap, _, _, rev, err := svc.DefSnapshot(ctx); err != nil || snap != nil || rev != "empty" {
		t.Fatalf("expected empty snapshot after publish, got snap=%+v rev=%q err=%v", snap, rev, err)
	}
}

func TestStoreAdminRevertingLocalEditClearsLocalDirty(t *testing.T) {
	ctx := context.Background()
	dataDir := t.TempDir()
	key := bytes.Repeat([]byte{0x54}, 32)

	mockGh := newMockGithubServer(t, "ghp_env_token")
	svc, err := New(Config{
		DataDir:    dataDir,
		LocalKey:   key,
		DefRepo:    "hyperion-cs/appleseum-store",
		EnvToken:   "ghp_env_token",
		ApiBaseUrl: mockGh.apiSrv.URL,
		InspectFn:  syntheticZipInspector(t),
	})
	if err != nil {
		t.Fatal(err)
	}
	defer svc.Close()

	// Empty repo: creating and deleting a category clears LocalDirty immediately without PushDraft.
	if ov, err := svc.SaveCategory(ctx, "hyperion-cs", "appleseum-store", wire.StoreCategorySaveRequest{
		Id:   "temp",
		Name: storeindex.LocalizedText{"en": "Temp"},
	}); err != nil || !ov.HasLocalChanges {
		t.Fatalf("expected HasLocalChanges=true after SaveCategory, got ov=%+v err=%v", ov, err)
	}
	if ov, err := svc.DeleteCategory(ctx, "hyperion-cs", "appleseum-store", "temp"); err != nil || ov.HasLocalChanges {
		t.Fatalf("expected HasLocalChanges=false after reverting on empty repo, got ov=%+v err=%v", ov, err)
	}

	// Seed and publish an index with a product and an unassigned standalone bundle (without country/categories/aliases).
	ipaPath := buildSyntheticStoreIpa(t, syntheticIpaSpec{
		bundleId:  "com.example.revert",
		appId:     600_001,
		name:      "Revert App",
		version:   "1.0",
		build:     "1",
		minimumOs: "15.0",
		cdHash:    strings.Repeat("b2", 20),
		iconPng:   makeTestPngBytes(t, color.NRGBA{R: 0x30, G: 0x50, B: 0x70, A: 0xff}),
	})
	if _, err := svc.AddIpa(ctx, "hyperion-cs", "appleseum-store", ipaPath, wire.StoreAddOptions{}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.SaveCategory(ctx, "hyperion-cs", "appleseum-store", wire.StoreCategorySaveRequest{
		Id:   "apps",
		Name: storeindex.LocalizedText{"en": "Apps"},
	}); err != nil {
		t.Fatal(err)
	}
	iconRes, err := svc.UploadIcon("hyperion-cs", "appleseum-store", makeTestPngBytes(t, color.NRGBA{R: 0x40, G: 0x80, B: 0xc0, A: 0xff}))
	if err != nil {
		t.Fatal(err)
	}
	ov, err := svc.SaveProduct(ctx, "hyperion-cs", "appleseum-store", wire.StoreProductSaveRequest{
		Name:       "Prod",
		Icon:       iconRes.Icon,
		Country:    "ru",
		Categories: []string{"apps"},
	})
	if err != nil {
		t.Fatal(err)
	}
	prodId := ov.Index.Products[0].Id
	if _, err := svc.PushDraft(ctx, "hyperion-cs", "appleseum-store"); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Publish(ctx, "hyperion-cs", "appleseum-store"); err != nil {
		t.Fatal(err)
	}

	// Assign product to bundle -> HasLocalChanges=true and DefSnapshot!=nil.
	ov, err = svc.UpdateBundle(ctx, "hyperion-cs", "appleseum-store", "com.example.revert", wire.StoreBundleUpdateRequest{
		ProductId: prodId,
		Name:      "Revert App",
	})
	if err != nil || !ov.HasLocalChanges || ov.DraftReleaseId == "" {
		t.Fatalf("expected HasLocalChanges=true and DraftReleaseId set, got ov=%+v err=%v", ov, err)
	}
	if snap, _, _, _, err := svc.DefSnapshot(ctx); err != nil || snap == nil {
		t.Fatalf("expected active DefSnapshot after edit, got snap=%+v err=%v", snap, err)
	}

	// Revert product assignment back to "" -> HasLocalChanges=false, DraftReleaseId="", DefSnapshot==nil.
	ov, err = svc.UpdateBundle(ctx, "hyperion-cs", "appleseum-store", "com.example.revert", wire.StoreBundleUpdateRequest{
		ProductId: "",
		Name:      "Revert App",
	})
	if err != nil || ov.HasLocalChanges || ov.DraftReleaseId != "" || !ov.Diff.IsEmpty() {
		t.Fatalf("expected HasLocalChanges=false and clean state after reverting product, got ov=%+v err=%v", ov, err)
	}
	if snap, _, _, rev, err := svc.DefSnapshot(ctx); err != nil || snap != nil || rev != "empty" {
		t.Fatalf("expected empty DefSnapshot after reverting edit, got snap=%+v rev=%q err=%v", snap, rev, err)
	}
}

func TestDiscardDraftLocalWithoutTokenAndRemoteWithToken(t *testing.T) {
	ctx := context.Background()
	dataDir := t.TempDir()
	key := bytes.Repeat([]byte{0x55}, 32)
	mockGh := newMockGithubServer(t, "ghp_secret")

	svc, err := New(Config{
		DataDir:    dataDir,
		LocalKey:   key,
		DefRepo:    "hyperion-cs/appleseum-store",
		ApiBaseUrl: mockGh.apiSrv.URL,
		InspectFn:  syntheticZipInspector(t),
	})
	if err != nil {
		t.Fatal(err)
	}
	defer svc.Close()

	ipaPath := buildSyntheticStoreIpa(t, syntheticIpaSpec{
		bundleId:  "com.example.discard",
		appId:     888_001,
		name:      "Discard App",
		version:   "1.0",
		build:     "10",
		minimumOs: "15.0",
		cdHash:    strings.Repeat("c3", 20),
		iconPng:   makeTestPngBytes(t, color.NRGBA{R: 0x30, G: 0x50, B: 0x70, A: 0xff}),
	})

	// Local edits + staged IPA with NO token configured -> DiscardDraft works offline without token.
	if _, err := svc.AddIpa(ctx, "hyperion-cs", "appleseum-store", ipaPath, wire.StoreAddOptions{}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.SaveCategory(ctx, "hyperion-cs", "appleseum-store", wire.StoreCategorySaveRequest{
		Id:   "apps",
		Name: storeindex.LocalizedText{"en": "Apps"},
	}); err != nil {
		t.Fatal(err)
	}
	ov, err := svc.DiscardDraft(ctx, "hyperion-cs", "appleseum-store")
	if err != nil {
		t.Fatalf("DiscardDraft without token failed: %v", err)
	}
	if ov.HasLocalChanges || ov.PendingUploads != 0 || ov.DraftReleaseId != "" || ov.HasDraft {
		t.Fatalf("expected clean state after local DiscardDraft, got %+v", ov)
	}
	storeDb, err := svc.openExistingDb("hyperion-cs", "appleseum-store")
	if err != nil {
		t.Fatal(err)
	}
	stagedLeft, readErr := os.ReadDir(storeDb.IpaDir())
	if readErr != nil || len(stagedLeft) != 0 {
		t.Fatalf("expected staged IPA dir empty after DiscardDraft, got len=%d err=%v", len(stagedLeft), readErr)
	}
	if snap, _, _, rev, err := svc.DefSnapshot(ctx); err != nil || snap != nil || rev != "empty" {
		t.Fatalf("expected empty DefSnapshot after local DiscardDraft, got snap=%+v rev=%q err=%v", snap, rev, err)
	}

	// Configure token, stage and push a remote GitHub draft release.
	if _, err := svc.SetToken(ctx, "hyperion-cs", "appleseum-store", "ghp_secret"); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.AddIpa(ctx, "hyperion-cs", "appleseum-store", ipaPath, wire.StoreAddOptions{}); err != nil {
		t.Fatal(err)
	}
	ov, err = svc.PushDraft(ctx, "hyperion-cs", "appleseum-store")
	if err != nil || !ov.HasDraft || ov.DraftReleaseId == "" {
		t.Fatalf("expected pushed remote draft, got ov=%+v err=%v", ov, err)
	}

	// Removing token blocks discarding a remote GitHub draft release.
	if err := svc.DeleteToken(ctx, "hyperion-cs", "appleseum-store"); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.DiscardDraft(ctx, "hyperion-cs", "appleseum-store"); !errors.Is(err, fault.StoreTokenRequired) {
		t.Fatalf("expected StoreTokenRequired for remote draft without token, got %v", err)
	}

	// Restoring token deletes the remote draft release on GitHub and resets local state.
	if _, err := svc.SetToken(ctx, "hyperion-cs", "appleseum-store", "ghp_secret"); err != nil {
		t.Fatal(err)
	}
	ov, err = svc.DiscardDraft(ctx, "hyperion-cs", "appleseum-store")
	if err != nil {
		t.Fatalf("DiscardDraft remote failed: %v", err)
	}
	if ov.HasDraft || ov.HasLocalChanges || ov.DraftReleaseId != "" || ov.DraftUrl != "" {
		t.Fatalf("expected remote draft cleared after DiscardDraft, got %+v", ov)
	}
	mockGh.mu.Lock()
	relCount := len(mockGh.releases)
	mockGh.mu.Unlock()
	if relCount != 0 {
		t.Fatalf("expected remote draft release deleted on GitHub, got %d remaining", relCount)
	}
}

func TestDiscardDraftBackfillsLegacyLatestIndex(t *testing.T) {
	const pat = "github_pat_legacy_discard"
	ctx := context.Background()
	mockGh := newMockGithubServer(t, pat)

	svc, err := New(Config{
		DataDir:    t.TempDir(),
		LocalKey:   bytes.Repeat([]byte{0x66}, 32),
		ApiBaseUrl: mockGh.apiSrv.URL,
		Now:        func() time.Time { return time.Date(2_026, 12, 6, 12, 0, 0, 0, time.UTC) },
		InspectFn:  syntheticZipInspector(t),
	})
	if err != nil {
		t.Fatal(err)
	}
	defer svc.Close()

	if _, err := svc.SetToken(ctx, "hyperion-cs", "appleseum-store", pat); err != nil {
		t.Fatal(err)
	}
	ipaOne := buildSyntheticStoreIpa(t, syntheticIpaSpec{
		bundleId:  "com.example.base",
		appId:     900_001,
		name:      "Base App",
		version:   "1.0.0",
		build:     "1",
		minimumOs: "15.0",
		cdHash:    strings.Repeat("d1", 20),
		iconPng:   makeTestPngBytes(t, color.NRGBA{R: 0x12, G: 0x34, B: 0x56, A: 0xff}),
	})
	if _, err := svc.AddIpa(ctx, "hyperion-cs", "appleseum-store", ipaOne, wire.StoreAddOptions{}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.PushDraft(ctx, "hyperion-cs", "appleseum-store"); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Publish(ctx, "hyperion-cs", "appleseum-store"); err != nil {
		t.Fatal(err)
	}

	// Simulate migrated v1 store.db: LatestTag is set, LatestIndexYaml was never stored, and user made local draft edits.
	storeDb, err := svc.openExistingDb("hyperion-cs", "appleseum-store")
	if err != nil {
		t.Fatal(err)
	}
	if err := storeDb.SaveLatestIndex(ctx, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.SaveCategory(ctx, "hyperion-cs", "appleseum-store", wire.StoreCategorySaveRequest{
		Id:   "draft-cat",
		Name: storeindex.LocalizedText{"en": "Draft Category"},
	}); err != nil {
		t.Fatal(err)
	}

	ov, err := svc.DiscardDraft(ctx, "hyperion-cs", "appleseum-store")
	if err != nil {
		t.Fatalf("DiscardDraft failed: %v", err)
	}
	if ov.HasLocalChanges || !ov.Diff.IsEmpty() {
		t.Fatalf("expected clean state after DiscardDraft, got %+v", ov)
	}
	if len(ov.Index.Bundles) != 1 || ov.Index.Bundles[0].Id != "com.example.base" || len(ov.Index.Categories) != 0 {
		t.Fatalf("expected published baseline restored after DiscardDraft, got %+v", ov.Index)
	}
	stAfter, err := storeDb.LoadState(ctx)
	if err != nil || len(stAfter.LatestIndexYaml) == 0 || len(stAfter.IndexYaml) == 0 {
		t.Fatalf("expected LatestIndexYaml and IndexYaml populated after DiscardDraft, got latest=%d index=%d err=%v", len(stAfter.LatestIndexYaml), len(stAfter.IndexYaml), err)
	}
}

func TestPublishStampsPublishedAtOnlyOnUnpublishedVersions(t *testing.T) {
	const pat = "github_pat_publish_stamp_test"
	ctx := context.Background()
	curNow := time.Date(2_026, 12, 11, 22, 15, 30, 0, time.UTC)

	mockGh := newMockGithubServer(t, pat)
	svc, err := New(Config{
		DataDir:    t.TempDir(),
		LocalKey:   bytes.Repeat([]byte{0x47}, 32),
		ApiBaseUrl: mockGh.apiSrv.URL,
		Now:        func() time.Time { return curNow },
		InspectFn:  syntheticZipInspector(t),
	})
	if err != nil {
		t.Fatal(err)
	}
	defer svc.Close()

	if _, err := svc.SetToken(ctx, "hyperion-cs", "appleseum-store", pat); err != nil {
		t.Fatal(err)
	}
	ipaV1 := buildSyntheticStoreIpa(t, syntheticIpaSpec{
		bundleId:  "com.example.stamp",
		appId:     300_010,
		name:      "Stamp App",
		version:   "1.0.0",
		build:     "10",
		minimumOs: "15.0",
		cdHash:    strings.Repeat("a1", 20),
		iconPng:   makeTestPngBytes(t, color.NRGBA{R: 0x33, G: 0x66, B: 0x99, A: 0xff}),
	})
	if _, err := svc.AddIpa(ctx, "hyperion-cs", "appleseum-store", ipaV1, wire.StoreAddOptions{}); err != nil {
		t.Fatal(err)
	}
	pushed1, err := svc.PushDraft(ctx, "hyperion-cs", "appleseum-store")
	if err != nil {
		t.Fatal(err)
	}
	if got := pushed1.Index.Bundles[0].Versions[0].PublishedAt; got != "" {
		t.Fatalf("expected empty PublishedAt in draft before Publish, got %q", got)
	}

	// Publish happens the next day at a new timestamp: v1 gets stamped with publishTime.
	publish1Time := time.Date(2_026, 12, 12, 17, 45, 12, 0, time.UTC)
	curNow = publish1Time
	pub1, err := svc.Publish(ctx, "hyperion-cs", "appleseum-store")
	if err != nil {
		t.Fatalf("first Publish failed: %v", err)
	}
	if pub1.ReleaseId != "2026-12-12-001" {
		t.Fatalf("expected retagged release 2026-12-12-001, got %q", pub1.ReleaseId)
	}

	readLatestUploadedIdx := func(tag string) storeindex.Index {
		t.Helper()
		mockGh.mu.Lock()
		defer mockGh.mu.Unlock()
		for _, rel := range mockGh.releases {
			if rel.TagName != tag {
				continue
			}
			for _, a := range rel.Assets {
				if a.Name == storeindex.IndexArchiveFilename {
					idx, err := storeindex.ReadIndexZip(mockGh.assetBodies[a.Id])
					if err != nil {
						t.Fatal(err)
					}
					return idx
				}
			}
		}
		t.Fatalf("missing %s on release %s", storeindex.IndexArchiveFilename, tag)
		return storeindex.Index{}
	}

	idx1 := readLatestUploadedIdx(pub1.ReleaseId)
	want1 := publish1Time.Format(time.RFC3339)
	if got := idx1.Bundles[0].Versions[0].PublishedAt; got != want1 {
		t.Fatalf("expected v1 PublishedAt=%q in uploaded index, got %q", want1, got)
	}

	// Add v2 in a second release; v1 keeps want1 while v2 receives publish2Time.
	curNow = time.Date(2_026, 12, 12, 19, 0, 0, 0, time.UTC)
	ipaV2 := buildSyntheticStoreIpa(t, syntheticIpaSpec{
		bundleId:  "com.example.stamp",
		appId:     300_010,
		name:      "Stamp App",
		version:   "2.0.0",
		build:     "20",
		minimumOs: "15.0",
		cdHash:    strings.Repeat("b2", 20),
		iconPng:   makeTestPngBytes(t, color.NRGBA{R: 0x33, G: 0x66, B: 0x99, A: 0xff}),
	})
	if _, err := svc.AddIpa(ctx, "hyperion-cs", "appleseum-store", ipaV2, wire.StoreAddOptions{}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.PushDraft(ctx, "hyperion-cs", "appleseum-store"); err != nil {
		t.Fatal(err)
	}

	publish2Time := time.Date(2_026, 12, 12, 21, 10, 5, 0, time.UTC)
	curNow = publish2Time
	pub2, err := svc.Publish(ctx, "hyperion-cs", "appleseum-store")
	if err != nil {
		t.Fatalf("second Publish failed: %v", err)
	}
	idx2 := readLatestUploadedIdx(pub2.ReleaseId)
	want2 := publish2Time.Format(time.RFC3339)
	versions := idx2.Bundles[0].Versions
	if len(versions) != 2 {
		t.Fatalf("expected 2 versions, got %d", len(versions))
	}
	if versions[0].Version != "2.0.0" || versions[0].PublishedAt != want2 {
		t.Fatalf("expected v2 PublishedAt=%q, got %+v", want2, versions[0])
	}
	if versions[1].Version != "1.0.0" || versions[1].PublishedAt != want1 {
		t.Fatalf("expected v1 PublishedAt preserved as %q, got %+v", want1, versions[1])
	}
}
