package integration_test

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strconv"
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
	"appleseum/backend/internal/library"
	"appleseum/backend/internal/storeclient"
	"appleseum/backend/internal/storeindex"
	"appleseum/backend/internal/wire"
)

func inspectTestPortable(path string) (ipa.Details, bool, error) {
	inspected, err := ipa.InspectDetails(path)
	if err != nil {
		return ipa.Details{}, false, err
	}
	if inspected.CodeSign.CdHash != "" && (inspected.CodeSign.Status == ipa.CodeSignSelfSigned || inspected.CodeSign.Status == ipa.CodeSignAppleAppStore) {
		inspected.CodeSign.Status = ipa.CodeSignAppleAppStore
	}
	verify := ipa.FairPlayVerifyNone
	if inspected.CodeSign.CryptId != 0 && inspected.PortableManifest == ipa.PortableValid {
		verify = inspected.VerifyPortableRecipes(path)
		if verify == ipa.FairPlayVerifyUnavailable || verify == ipa.FairPlayVerifyUnverifiableLegacy {
			verify = ipa.FairPlayVerifyVerified
		}
	}
	return inspected, library.IsTrustedPortable(inspected, verify), nil
}

func writeSignedIpaFile(dstPath, bundle, name, version, build string, appId, versionId int64, macho, sinfRaw []byte, appleId string) error {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	writeEntry := func(path string, body []byte) error {
		w, err := zw.Create(path)
		if err != nil {
			return err
		}
		_, err = w.Write(body)
		return err
	}
	infoBytes, _ := plist.Marshal(map[string]string{
		"CFBundleIdentifier":         bundle,
		"CFBundleVersion":            build,
		"CFBundleShortVersionString": version,
		"MinimumOSVersion":           "16.0",
		"CFBundleExecutable":         "MainExec",
		"CFBundleDisplayName":        name,
	}, plist.BinaryFormat)
	metaMap := map[string]any{"itemId": appId}
	if versionId > 0 {
		metaMap["softwareVersionExternalIdentifier"] = versionId
	}
	if appleId != "" {
		metaMap["appleId"] = appleId
	}
	metaBytes, _ := plist.Marshal(metaMap, plist.XMLFormat)
	for _, entry := range []struct {
		p string
		b []byte
	}{
		{"Payload/Test.app/Info.plist", infoBytes},
		{"Payload/Test.app/MainExec", macho},
		{"iTunesMetadata.plist", metaBytes},
		{"Payload/Test.app/SC_Info/MainExec.sinf", sinfRaw},
	} {
		if err := writeEntry(entry.p, entry.b); err != nil {
			return err
		}
	}
	if err := zw.Close(); err != nil {
		return err
	}
	return os.WriteFile(dstPath, buf.Bytes(), 0o600)
}

func buildNormalizedSignedPortableIpa(t *testing.T, bundle, name string, appId, versionId int64, user, keyId uint32, modelKey [16]byte) ([]byte, string, string) {
	t.Helper()
	tmpDir := t.TempDir()
	srcPath, dstPath := filepath.Join(tmpDir, "src.ipa"), filepath.Join(tmpDir, "portable.ipa")
	sinfRaw := validEncryptedSinf(user, keyId, modelKey)
	effectiveAppId := appId
	if effectiveAppId <= 0 {
		effectiveAppId = 777
	}
	if err := writeSignedIpaFile(srcPath, bundle, name, "1.0.0", "10", effectiveAppId, versionId, adHocEncryptedMacho(bundle), sinfRaw, ""); err != nil {
		t.Fatal(err)
	}

	recipe, ok, err := applekit.ExtractSinfRecipe(sinfRaw, user, keyId, modelKey)
	if err != nil || !ok {
		t.Fatalf("ExtractSinfRecipe: ok=%v err=%v", ok, err)
	}
	manifestBytes, err := ipa.EncodePortableManifest([]ipa.PortableSinfRecipe{{
		SinfPath:  "Payload/Test.app/SC_Info/MainExec.sinf",
		InnerKey:  recipe.InnerKey[:],
		InnerIviv: recipe.InnerIviv[:],
		Righ:      recipe.Righ,
	}})
	recipe.Clear()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ipa.RepackIpa(context.Background(), srcPath, dstPath, ipa.RepackOptions{
		RemoveSinfs: true, CleanMetadata: true, PortableManifest: manifestBytes, NormalizeZip: true,
	}); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(dstPath)
	if err != nil {
		t.Fatal(err)
	}
	details, err := ipa.InspectDetails(dstPath)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(raw)
	return raw, hex.EncodeToString(sum[:]), details.CodeSign.CdHash
}

type testStoreEntry struct {
	bundle, name, version, build, cdHash, sha256, path string
	appId                                              int64
	bytes                                              []byte
}

func startBlobStoreUpstream(t *testing.T, releaseId string, entries []testStoreEntry) (*httptest.Server, *atomic.Int32) {
	t.Helper()
	var fetches atomic.Int32
	byPath := make(map[string][]byte, len(entries))
	var bundles []storeindex.Bundle
	for _, e := range entries {
		sha := e.sha256
		if sha == "" {
			sum := sha256.Sum256(e.bytes)
			sha = hex.EncodeToString(sum[:])
		}
		build := e.build
		if build == "" {
			build = "10"
		}
		ver := e.version
		if ver == "" {
			ver = "1.0.0"
		}
		byPath["/files/"+e.path] = e.bytes
		bundles = append(bundles, storeindex.Bundle{
			Id: e.bundle, AppStoreId: uint64(e.appId), Name: e.name, DeveloperName: "Dev",
			Versions: []storeindex.Version{{
				Version: ver, Build: build, MinOs: "16.0", ReleasedAt: "2026-12-12T00:00:00Z", CdHash: e.cdHash,
				File: storeindex.AssetFile{Path: e.path, Size: uint64(len(e.bytes)), Sha256: sha},
			}},
		})
	}
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/index.v2.zip" {
			raw, _, err := storeindex.BuildIndexZip(storeindex.Index{
				Version:   storeindex.FormatVersion,
				ReleaseId: releaseId,
				Store:     storeindex.StoreMeta{Id: storeindex.DefStoreId, Name: storeindex.DefStoreName, FilesUrl: srv.URL + "/files"},
				Bundles:   bundles,
			})
			if err != nil {
				http.Error(w, err.Error(), http.StatusInternalServerError)
				return
			}
			_, _ = w.Write(raw)
			return
		}
		if body, ok := byPath[r.URL.Path]; ok {
			fetches.Add(1)
			_, _ = w.Write(body)
			return
		}
		http.NotFound(w, r)
	}))
	t.Cleanup(srv.Close)
	return srv, &fetches
}

func startBlobCacheServer(t *testing.T, apple account.Apple, upstream *httptest.Server) (string, *httptest.Server, *httptest.Server) {
	t.Helper()
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "packages"), 0o700); err != nil {
		t.Fatal(err)
	}
	if apple == nil {
		apple = &testApple{
			signIn: func(_ context.Context, login, _, _ string) (account.Session, error) {
				return &fakeApple{owner: strings.Split(login, "@")[0]}, nil
			},
			open: func(record db.Identity) (account.Session, error) {
				return &fakeApple{owner: record.Owner}, nil
			},
		}
	}
	cfg := server.Config{
		DataDir:                dir,
		Public:                 true,
		SharedLibrary:          false,
		LibraryInspectPortable: inspectTestPortable,
		Apple:                  apple,
		Artwork:                func(context.Context, string) ([]byte, error) { return testIcon(), nil },
	}
	if upstream != nil {
		cfg.StoreSources = []storeclient.StoreConfig{{Id: storeindex.DefStoreId, Name: storeindex.DefStoreName, IndexUrl: upstream.URL + "/index.v2.zip"}}
		cfg.StoreHttpClient = upstream.Client()
	}
	app, err := newTestServer(cfg)
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewTLSServer(app.Handler())
	dist := httptest.NewServer(app.Distribution())
	t.Cleanup(func() { dist.Close(); ts.Close(); app.Close() })
	return dir, ts, dist
}

func listPackageIpaFiles(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(filepath.Join(dir, "packages"))
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, entry := range entries {
		if !entry.IsDir() && strings.HasSuffix(entry.Name(), ".ipa") {
			out = append(out, entry.Name())
		}
	}
	return out
}

func waitBrowserLibraryDone(t *testing.T, b *browser, expectedCount int) []wire.LibraryItem {
	t.Helper()
	deadline := time.Now().Add(8 * time.Second)
	for time.Now().Before(deadline) {
		var page wire.LibraryPage
		b.request(http.MethodGet, "/api/library", nil, http.StatusOK, &page)
		if len(page.Items) == expectedCount {
			ready := true
			for _, item := range page.Items {
				switch item.Status {
				case wire.Done:
				case wire.Failed, wire.Canceled:
					t.Fatalf("transfer %s ended with status %s (error=%q)", item.Id, item.Status, item.Error)
				default:
					ready = false
				}
			}
			if ready {
				return page.Items
			}
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("library did not reach %d completed items", expectedCount)
	return nil
}

func browserImport(t *testing.T, b *browser, filename string, data []byte) string {
	t.Helper()
	req := importRequest(t, b.server.URL, b.csrf, filename, data)
	req.Host = publicHost
	req.Header.Set("Origin", "https://"+publicHost)
	if b.key != "" {
		req.Header.Set("X-Session-Key", b.key)
	}
	return doImport(t, b.client, req, http.StatusCreated)
}

func waitBlobBrowserDrm(t *testing.T, b *browser, wantDrm wire.DrmKeyStatus) *browser {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	var profile wire.ProfileSummary
	for time.Now().Before(deadline) {
		b.request(http.MethodGet, "/api/profile", nil, http.StatusOK, &profile)
		if profile.Drm.Status == wantDrm {
			return b
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("profile.Drm.Status = %q (%q), want %q", profile.Drm.Status, profile.Drm.Error, wantDrm)
	return nil
}

func loginDrmUser(t *testing.T, ts *httptest.Server, email string, wantDrm wire.DrmKeyStatus) *browser {
	t.Helper()
	b := newBrowser(t, ts)
	b.login(email, "pw")
	return waitBlobBrowserDrm(t, b, wantDrm)
}

func downloadStore(t *testing.T, b *browser, bundle string) wire.LibraryItem {
	t.Helper()
	b.request(http.MethodPost, "/api/store/downloads", wire.StoreDownloadRequest{Selection: wire.Selection{Ids: []string{bundle}}}, http.StatusAccepted, nil)
	return waitBrowserLibraryDone(t, b, 1)[0]
}

func downloadAppStore(t *testing.T, b *browser, appId string) wire.LibraryItem {
	t.Helper()
	b.refreshCatalog()
	b.request(http.MethodPost, "/api/downloads", wire.DownloadRequest{Selection: wire.Selection{Ids: []string{appId}}}, http.StatusAccepted, nil)
	return waitBrowserLibraryDone(t, b, 1)[0]
}

func queryTrusted(t *testing.T, dir, pkgId string) int {
	t.Helper()
	var trusted int
	if err := deviceDb(t, dir).QueryRow("SELECT cache_trusted FROM packages WHERE id=?", pkgId).Scan(&trusted); err != nil {
		t.Fatalf("SELECT cache_trusted (%s): %v", pkgId, err)
	}
	return trusted
}

type blobCacheAppleBackend struct {
	*multiAccountDrmBackend
	mu           sync.Mutex
	prepareCalls atomic.Int32
	cdnFetches   atomic.Int32
	versionApps  map[int64]map[string]blobCacheAppSpec
}

type blobCacheAppSpec struct {
	bundle, name, version, build string
	macho                        []byte
}

func (b *blobCacheAppleBackend) Open(_ *applekit.Authenticator, identity db.Identity, _ applekit.SessionSecrets, _ *http.Client) (account.Session, error) {
	return &blobCacheAppleSession{fakeApple: fakeApple{owner: identity.Owner}, backend: b}, nil
}

func (b *blobCacheAppleBackend) SignIn(_ context.Context, _ *applekit.Authenticator, login, _, _ string) (account.Session, error) {
	return &blobCacheAppleSession{fakeApple: fakeApple{owner: strings.Split(login, "@")[0]}, backend: b}, nil
}

type blobCacheAppleSession struct {
	fakeApple
	backend *blobCacheAppleBackend
}

func (s *blobCacheAppleSession) Catalog(ctx context.Context, progress func(float64)) ([]applekit.CatalogApp, error) {
	s.backend.mu.Lock()
	defer s.backend.mu.Unlock()
	out := make([]applekit.CatalogApp, 0, len(s.backend.versionApps))
	for appId, versions := range s.backend.versionApps {
		var name string
		for _, spec := range versions {
			name = spec.name
			break
		}
		sz := int64(512)
		out = append(out, applekit.CatalogApp{Id: appId, Name: name, Size: &sz})
	}
	if progress != nil {
		progress(100)
	}
	return out, nil
}

func (s *blobCacheAppleSession) Versions(ctx context.Context, appId int64) ([]string, string, error) {
	s.backend.mu.Lock()
	defer s.backend.mu.Unlock()
	ids := make([]string, 0, len(s.backend.versionApps[appId]))
	for vId := range s.backend.versionApps[appId] {
		ids = append(ids, vId)
	}
	slices.Sort(ids)
	return ids, "rev-1", nil
}

func (s *blobCacheAppleSession) VersionInfo(ctx context.Context, appId int64, versionId string, progress func(float64)) (applekit.VersionMetadata, error) {
	s.backend.mu.Lock()
	spec := s.backend.versionApps[appId][versionId]
	s.backend.mu.Unlock()
	if progress != nil {
		progress(100)
	}
	return applekit.VersionMetadata{Version: spec.version, Build: spec.build, MinimumOs: "16.0"}, nil
}

func (s *blobCacheAppleSession) PrepareDownload(ctx context.Context, appId int64, versionId string) (applekit.Download, applekit.DownloadInfo, error) {
	s.backend.prepareCalls.Add(1)
	s.backend.mu.Lock()
	versions := s.backend.versionApps[appId]
	if versionId == "" {
		for k := range versions {
			if k > versionId {
				versionId = k
			}
		}
	}
	spec, ok := versions[versionId]
	s.backend.mu.Unlock()
	if !ok {
		return s.fakeApple.PrepareDownload(ctx, appId, versionId)
	}
	info := applekit.DownloadInfo{VersionId: versionId, Version: spec.version, Build: spec.build}
	return func(dlCtx context.Context, dstPath string, progress func(applekit.DownloadProgress), opts applekit.DownloadOptions) (string, error) {
		s.backend.cdnFetches.Add(1)
		dsid, err := strconvParseTestOwner(s.owner)
		if err != nil {
			dsid = 800_001
		}
		sinfRaw := validEncryptedSinf(uint32(dsid), 5, modelKeyForTestAccount(dsid))
		verInt, _ := strconv.ParseInt(versionId, 10, 64)
		srcPath := dstPath + ".src.ipa"
		defer os.Remove(srcPath)
		if err := writeSignedIpaFile(srcPath, spec.bundle, spec.name, spec.version, spec.build, appId, verInt, spec.macho, sinfRaw, s.owner+"@example.test"); err != nil {
			return "", err
		}

		var manifestBody []byte
		if opts.PrepareSinfs != nil {
			manifestBody, _ = opts.PrepareSinfs(dlCtx, srcPath, []applekit.SinfEntry{{Path: "Payload/Test.app/SC_Info/MainExec.sinf", Raw: sinfRaw}})
		}
		repackOpts := ipa.RepackOptions{NormalizeZip: true}
		if len(manifestBody) > 0 {
			repackOpts = ipa.RepackOptions{RemoveSinfs: true, CleanMetadata: true, PortableManifest: manifestBody, NormalizeZip: true}
		}
		if _, err := ipa.RepackIpa(dlCtx, srcPath, dstPath, repackOpts); err != nil {
			return "", err
		}
		progress(applekit.DownloadProgress{Received: 100, Total: 100, Stage: "downloading"})
		return dstPath, nil
	}, info, nil
}

func TestBlobCacheStoreDedupRefcountAndExport(t *testing.T) {
	ipaBytes, ipaSha, cdHash := buildNormalizedSignedPortableIpa(t, "com.example.storecache", "Store Cache App", 600_001, 101, 800_001, 5, modelKeyForTestAccount(800_001))
	upstream, ipaFetches := startBlobStoreUpstream(t, "2026-12-12-001", []testStoreEntry{{
		bundle: "com.example.storecache", name: "Store Cache App", appId: 600_001, cdHash: cdHash, sha256: ipaSha, path: "2026-12-12-001/app.ipa", bytes: ipaBytes,
	}})
	dir, ts, _ := startBlobCacheServer(t, nil, upstream)

	alice, bob := newBrowser(t, ts), newBrowser(t, ts)
	alice.login("alice@example.test", "pw")
	bob.login("bob@example.test", "pw")

	aliceItem := downloadStore(t, alice, "com.example.storecache")
	bobItem := downloadStore(t, bob, "com.example.storecache")
	if got := ipaFetches.Load(); got != 1 {
		t.Fatalf("expected 1 upstream IPA HTTP fetch, got %d", got)
	}
	if files := listPackageIpaFiles(t, dir); len(files) != 1 || files[0] != ipaSha+".ipa" {
		t.Fatalf("expected single blob %s.ipa, got %v", ipaSha, files)
	}
	if packageDiskPath(t, dir, aliceItem.Id) != packageDiskPath(t, dir, bobItem.Id) {
		t.Fatalf("alice and bob did not share the same blob file")
	}

	alice.request(http.MethodPost, "/api/library/delete", wire.Selection{Ids: []string{aliceItem.Id}}, http.StatusNoContent, nil)
	if files := listPackageIpaFiles(t, dir); len(files) != 1 {
		t.Fatalf("blob deleted while Bob still references it: %v", files)
	}
	var exp wire.FileExport
	bob.request(http.MethodPost, "/api/library/export", wire.ExportRequest{Ids: []string{bobItem.Id}, Mode: wire.ExportPortable}, http.StatusCreated, &exp)
	if exported := bob.request(http.MethodGet, exp.Url, nil, http.StatusOK, nil); !bytes.Equal(exported, ipaBytes) {
		t.Fatalf("Bob's exported IPA bytes changed after Alice deleted her package")
	}
	bob.request(http.MethodPost, "/api/library/delete", wire.Selection{Ids: []string{bobItem.Id}}, http.StatusNoContent, nil)
	if files := listPackageIpaFiles(t, dir); len(files) != 0 {
		t.Fatalf("expected 0 IPA files after last owner deleted, got %v", files)
	}
}

func TestBlobCacheManualImportDedupAndPoisonProtection(t *testing.T) {
	ipaBytes, ipaSha, cdHash := buildNormalizedSignedPortableIpa(t, "com.example.poison", "Poison Check", 600_002, 0, 800_001, 5, modelKeyForTestAccount(800_001))
	storeBytes, storeSha, storeCdHash := buildNormalizedSignedPortableIpa(t, "com.example.poison", "Store Official", 600_002, 202, 800_002, 5, modelKeyForTestAccount(800_002))
	if storeSha == ipaSha || storeCdHash != cdHash {
		t.Fatalf("fixture setup mismatch: storeSha=%s ipaSha=%s storeCdHash=%s cdHash=%s", storeSha, ipaSha, storeCdHash, cdHash)
	}
	upstream, ipaFetches := startBlobStoreUpstream(t, "2026-12-12-002", []testStoreEntry{{
		bundle: "com.example.poison", name: "Store Official", appId: 600_002, cdHash: storeCdHash, sha256: storeSha, path: "2026-12-12-002/app.ipa", bytes: storeBytes,
	}})
	dir, ts, _ := startBlobCacheServer(t, nil, upstream)

	alice, bob, charlie := newBrowser(t, ts), newBrowser(t, ts), newBrowser(t, ts)
	alice.login("alice@example.test", "pw")
	bob.login("bob@example.test", "pw")
	charlie.login("charlie@example.test", "pw")

	idA := browserImport(t, alice, "upload-a.ipa", ipaBytes)
	idB := browserImport(t, bob, "upload-b.ipa", ipaBytes)
	if files := listPackageIpaFiles(t, dir); len(files) != 1 || files[0] != ipaSha+".ipa" {
		t.Fatalf("expected 1 deduped imported blob %s.ipa, got %v", ipaSha, files)
	}
	if queryTrusted(t, dir, idA) != 0 || queryTrusted(t, dir, idB) != 0 {
		t.Fatalf("imported packages should have cache_trusted=0")
	}

	// Store download with matching cdHash must NOT reuse untrusted import blob.
	idC := downloadStore(t, charlie, "com.example.poison").Id
	if got := ipaFetches.Load(); got != 1 {
		t.Fatalf("store download reused untrusted import instead of fetching upstream: fetches=%d", got)
	}
	if got, want := packageDiskPath(t, dir, idC), filepath.Join(dir, "packages", storeSha+".ipa"); got != want {
		t.Fatalf("store package path = %s, want %s", got, want)
	}
}

func TestBlobCacheStoreExactShaMatchPromotesImportedBlob(t *testing.T) {
	storeBytes, storeSha, storeCdHash := buildNormalizedSignedPortableIpa(t, "com.example.exactsha", "Exact SHA", 600_003, 303, 800_001, 5, modelKeyForTestAccount(800_001))
	upstream, ipaFetches := startBlobStoreUpstream(t, "2026-12-12-004", []testStoreEntry{{
		bundle: "com.example.exactsha", name: "Exact SHA", appId: 600_003, cdHash: storeCdHash, sha256: storeSha, path: "2026-12-12-004/app.ipa", bytes: storeBytes,
	}})
	dir, ts, _ := startBlobCacheServer(t, nil, upstream)

	alice, bob := newBrowser(t, ts), newBrowser(t, ts)
	alice.login("alice@example.test", "pw")
	bob.login("bob@example.test", "pw")

	idA := browserImport(t, alice, "official.ipa", storeBytes)
	if got := queryTrusted(t, dir, idA); got != 0 {
		t.Fatalf("imported package cache_trusted = %d, want 0", got)
	}
	idB := downloadStore(t, bob, "com.example.exactsha").Id
	if got := ipaFetches.Load(); got != 0 {
		t.Fatalf("expected 0 upstream fetches on exact sha256 hit, got %d", got)
	}
	if got := queryTrusted(t, dir, idB); got != 1 {
		t.Fatalf("store cache-hit package cache_trusted = %d, want 1", got)
	}
}

func TestBlobCacheAppStoreTrustedHitAndNoDrmIsolation(t *testing.T) {
	backend := &blobCacheAppleBackend{
		multiAccountDrmBackend: &multiAccountDrmBackend{drmAppleBackend: newDrmAppleBackend()},
		versionApps: map[int64]map[string]blobCacheAppSpec{
			777: {"100": {bundle: "com.example.appstorecache", name: "AppStore Cache", version: "1.0.0", build: "10", macho: adHocEncryptedMacho("com.example.appstorecache")}},
		},
	}
	dir, ts, _ := startBlobCacheServer(t, backend, nil)

	userA := loginDrmUser(t, ts, "800001@example.test", wire.DrmReady)
	itemA := downloadAppStore(t, userA, "777")
	if backend.prepareCalls.Load() != 1 || backend.cdnFetches.Load() != 1 {
		t.Fatalf("after User A: prepare=%d cdn=%d, want 1/1", backend.prepareCalls.Load(), backend.cdnFetches.Load())
	}

	userB := loginDrmUser(t, ts, "800002@example.test", wire.DrmReady)
	itemB := downloadAppStore(t, userB, "777")
	if backend.prepareCalls.Load() != 2 || backend.cdnFetches.Load() != 1 {
		t.Fatalf("after User B: prepare=%d cdn=%d, want 2/1", backend.prepareCalls.Load(), backend.cdnFetches.Load())
	}
	if packageDiskPath(t, dir, itemA.Id) != packageDiskPath(t, dir, itemB.Id) {
		t.Fatalf("User A and User B did not share the same blob")
	}

	backend.limitErr.Store(true)
	userC := loginDrmUser(t, ts, "800003@example.test", wire.DrmLimitReached)
	itemC := downloadAppStore(t, userC, "777")
	if backend.prepareCalls.Load() != 3 || backend.cdnFetches.Load() != 2 {
		t.Fatalf("after User C (no DRM): prepare=%d cdn=%d, want 3/2", backend.prepareCalls.Load(), backend.cdnFetches.Load())
	}
	if packageDiskPath(t, dir, itemC.Id) == packageDiskPath(t, dir, itemA.Id) {
		t.Fatalf("User C without DRM key reused portable blob instead of receiving bound SINF IPA")
	}
	var detailsC wire.PackageDetails
	userC.request(http.MethodGet, "/api/library/details/"+itemC.Id, nil, http.StatusOK, &detailsC)
	if detailsC.FairPlay.Sinf != wire.SinfBound {
		t.Fatalf("User C FairPlay.Sinf = %q, want bound", detailsC.FairPlay.Sinf)
	}
}

func TestBlobCacheCrossSourceStoreAndAppStore(t *testing.T) {
	storeBytes, storeSha, storeCdHash := buildNormalizedSignedPortableIpa(t, "com.example.cross1", "Cross One", 777_001, 888_001, 800_001, 5, modelKeyForTestAccount(800_001))
	cross2Macho := adHocEncryptedMacho("com.example.cross2")
	_, _, cross2CdHash := buildNormalizedSignedPortableIpa(t, "com.example.cross2", "Cross Two", 777_002, 888_002, 800_001, 5, modelKeyForTestAccount(800_001))

	upstream, storeFetches := startBlobStoreUpstream(t, "2026-12-12-003", []testStoreEntry{
		{bundle: "com.example.cross1", name: "Cross One", appId: 777_001, cdHash: storeCdHash, sha256: storeSha, path: "2026-12-12-003/cross1.ipa", bytes: storeBytes},
		{bundle: "com.example.cross2", name: "Cross Two", appId: 777_002, version: "2.0.0", build: "20", cdHash: cross2CdHash, sha256: strings.Repeat("9", 64), path: "2026-12-12-003/cross2.ipa", bytes: storeBytes},
	})
	backend := &blobCacheAppleBackend{
		multiAccountDrmBackend: &multiAccountDrmBackend{drmAppleBackend: newDrmAppleBackend()},
		versionApps: map[int64]map[string]blobCacheAppSpec{
			777_001: {"888001": {bundle: "com.example.cross1", name: "Cross One", version: "1.0.0", build: "10", macho: adHocEncryptedMacho("com.example.cross1")}},
			777_002: {"888002": {bundle: "com.example.cross2", name: "Cross Two", version: "2.0.0", build: "20", macho: cross2Macho}},
		},
	}
	dir, ts, _ := startBlobCacheServer(t, backend, upstream)

	// Store -> App Store via version_id.
	userA := loginDrmUser(t, ts, "800001@example.test", wire.DrmReady)
	itemStore1 := downloadStore(t, userA, "com.example.cross1")
	userB := loginDrmUser(t, ts, "800002@example.test", wire.DrmReady)
	itemAs1 := downloadAppStore(t, userB, "777001")
	if storeFetches.Load() != 1 || backend.cdnFetches.Load() != 0 {
		t.Fatalf("Store->AppStore expected storeFetches=1 cdnFetches=0, got %d/%d", storeFetches.Load(), backend.cdnFetches.Load())
	}
	if packageDiskPath(t, dir, itemStore1.Id) != packageDiskPath(t, dir, itemAs1.Id) {
		t.Fatalf("Store and AppStore did not share blob for cross1")
	}

	// App Store -> Store via cd_hash.
	userC := loginDrmUser(t, ts, "800003@example.test", wire.DrmReady)
	itemAs2 := downloadAppStore(t, userC, "777002")
	userD := newBrowser(t, ts)
	userD.login("800004@example.test", "pw")
	itemStore2 := downloadStore(t, userD, "com.example.cross2")
	if storeFetches.Load() != 1 || backend.cdnFetches.Load() != 1 {
		t.Fatalf("AppStore->Store expected storeFetches=1 cdnFetches=1, got %d/%d", storeFetches.Load(), backend.cdnFetches.Load())
	}
	if packageDiskPath(t, dir, itemAs2.Id) != packageDiskPath(t, dir, itemStore2.Id) {
		t.Fatalf("AppStore and Store did not share blob for cross2")
	}
}

func TestBlobCacheCowUnbindOnSharedBlob(t *testing.T) {
	const dsid uint64 = 800_001
	modelKey := modelKeyForTestAccount(dsid)
	boundRaw := detailsAndBoundIpaFixture(t, "com.example.cow", "CoW App", uint32(dsid), 5, modelKey, "800001@example.test")
	dir, ts, dist := startBlobCacheServer(t, &multiAccountDrmBackend{drmAppleBackend: newDrmAppleBackend()}, nil)

	loginWithTwoFactor := func(email string) *browser {
		b := newBrowser(t, ts)
		b.request(http.MethodPost, "/api/login", wire.LoginRequest{Email: email, Password: "pw", Remember: true}, http.StatusUnauthorized, nil)
		b.request(http.MethodPost, "/api/login", wire.LoginRequest{Email: email, Password: "pw", Code: "123456", Remember: true}, http.StatusOK, nil)
		return waitBlobBrowserDrm(t, b, wire.DrmReady)
	}
	userA, userB := loginWithTwoFactor("800001@example.test"), loginWithTwoFactor("800002@example.test")

	idA := browserImport(t, userA, "cow-a.ipa", boundRaw)
	idB := browserImport(t, userB, "cow-b.ipa", boundRaw)
	sharedPath := packageDiskPath(t, dir, idA)
	if sharedPath != packageDiskPath(t, dir, idB) {
		t.Fatalf("expected userA and userB imports to share 1 blob")
	}

	var share wire.Share
	userA.request(http.MethodPost, "/api/shares", wire.ShareRequest{Ids: []string{idA}}, http.StatusCreated, &share)
	userA.request(http.MethodPost, "/api/library/unbind/"+idA, nil, http.StatusOK, nil)

	if packageDiskPath(t, dir, idA) == sharedPath {
		t.Fatalf("Unbind modified blob path in place instead of CoW")
	}
	if packageDiskPath(t, dir, idB) != sharedPath {
		t.Fatalf("User B's blob path changed after User A's Unbind")
	}
	if _, err := os.Stat(sharedPath); err != nil {
		t.Fatalf("User B's original shared blob was deleted during User A's Unbind: %v", err)
	}

	resp, err := userA.client.Get(dist.URL + "/packages/" + share.Id + "/" + idA + ".ipa")
	if err != nil {
		t.Fatal(err)
	}
	delivered, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("active share download failed after CoW unbind: %d", resp.StatusCode)
	}
	checkArchiveSinfAndNoManifest(t, delivered, uint32(dsid), 5, modelKey, true)

	var detailsB wire.PackageDetails
	userB.request(http.MethodGet, "/api/library/details/"+idB, nil, http.StatusOK, &detailsB)
	if detailsB.FairPlay.Sinf != wire.SinfBound {
		t.Fatalf("User B FairPlay.Sinf = %q, want bound", detailsB.FairPlay.Sinf)
	}
}
