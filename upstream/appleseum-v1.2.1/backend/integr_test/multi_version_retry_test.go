package integration_test

import (
	"archive/zip"
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"appleseum/backend/internal/account"
	server "appleseum/backend/internal/app"
	"appleseum/backend/internal/wire"
	"github.com/hyperion-cs/appleseum/applekit"
	"howett.net/plist"
)

type multiVersionApple struct {
	*fakeApple
	mu       sync.Mutex
	latest   string
	versions map[string]applekit.VersionMetadata
	cdnCalls atomic.Int32
	failApp1 atomic.Bool
}

func (f *multiVersionApple) Versions(context.Context, int64) ([]string, string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return []string{"101", "102", "103"}, f.latest, nil
}

func (f *multiVersionApple) VersionInfo(_ context.Context, _ int64, id string, _ func(float64)) (applekit.VersionMetadata, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	meta, ok := f.versions[id]
	if !ok {
		return applekit.VersionMetadata{}, errors.New("unknown version")
	}
	return meta, nil
}

func (f *multiVersionApple) PrepareDownload(_ context.Context, appId int64, versionId string) (applekit.Download, applekit.DownloadInfo, error) {
	if appId == 1 && f.failApp1.Load() {
		return nil, applekit.DownloadInfo{}, errors.New("download temporarily failed")
	}
	f.mu.Lock()
	target := versionId
	if target == "" {
		target = f.latest
	}
	meta := f.versions[target]
	f.mu.Unlock()
	info := applekit.DownloadInfo{VersionId: target, Version: meta.Version, Build: meta.Build}
	return func(_ context.Context, path string, progress func(applekit.DownloadProgress), _ applekit.DownloadOptions) (string, error) {
		f.cdnCalls.Add(1)
		file, err := os.Create(path)
		if err != nil {
			return "", err
		}
		defer file.Close()
		archive := zip.NewWriter(file)
		mod, _ := time.Parse(time.RFC3339, meta.ReleasedAt)
		infoBytes, err := plist.Marshal(map[string]string{
			"CFBundleIdentifier":         fmt.Sprintf("test.multi.%d", appId),
			"CFBundleVersion":            meta.Build,
			"CFBundleShortVersionString": meta.Version,
			"MinimumOSVersion":           meta.MinimumOs,
			"CFBundleExecutable":         "App",
		}, plist.XMLFormat)
		if err != nil {
			return "", err
		}
		w, err := archive.CreateHeader(&zip.FileHeader{Name: "Payload/App.app/Info.plist", Method: zip.Deflate, Modified: mod})
		if err != nil {
			return "", err
		}
		if _, err = w.Write(infoBytes); err != nil {
			return "", err
		}
		execWriter, err := archive.CreateHeader(&zip.FileHeader{Name: "Payload/App.app/App", Method: zip.Deflate, Modified: mod})
		if err != nil {
			return "", err
		}
		if _, err = execWriter.Write(adHocEncryptedMacho(fmt.Sprintf("test.multi.%d", appId))); err != nil {
			return "", err
		}
		cr, err := archive.CreateHeader(&zip.FileHeader{Name: "Payload/App.app/_CodeSignature/CodeResources", Method: zip.Deflate, Modified: mod})
		if err != nil {
			return "", err
		}
		if _, err = cr.Write([]byte("sig")); err != nil {
			return "", err
		}
		itunesBytes, err := plist.Marshal(map[string]any{"softwareVersionExternalIdentifier": target}, plist.XMLFormat)
		if err != nil {
			return "", err
		}
		im, err := archive.Create("iTunesMetadata.plist")
		if err != nil {
			return "", err
		}
		if _, err = im.Write(itunesBytes); err != nil {
			return "", err
		}
		if err = archive.Close(); err != nil {
			return "", err
		}
		progress(applekit.DownloadProgress{Received: int64(len(infoBytes)), Total: int64(len(infoBytes))})
		return path, nil
	}, info, nil
}

func TestMultiVersionDownloadsReleaseDatesAndWorkerDedup(t *testing.T) {
	fake := &multiVersionApple{
		fakeApple: &fakeApple{owner: "multi"},
		latest:    "101",
		versions: map[string]applekit.VersionMetadata{
			"101": {Version: "1.0", Build: "101", MinimumOs: "16.0", ReleasedAt: "2024-05-01T10:00:00Z"},
			"102": {Version: "1.1", Build: "102", MinimumOs: "16.0", ReleasedAt: "2025-06-01T12:00:00Z"},
			"103": {Version: "1.2", Build: "103", MinimumOs: "17.0", ReleasedAt: "2026-01-15T08:30:00Z"},
		},
	}
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "packages"), 0o700); err != nil {
		t.Fatal(err)
	}
	app, err := newTestServer(server.Config{DataDir: dir, Apple: &testApple{signIn: func(context.Context, string, string, string) (account.Session, error) { return fake, nil }}})
	if err != nil {
		t.Fatal(err)
	}
	h := &harness{app: app, http: httptest.NewServer(app.Handler()), dist: httptest.NewServer(app.Distribution()), client: &http.Client{Timeout: 5 * time.Second}}
	defer h.close()
	var state wire.State
	h.request(t, "GET", "/api/state", nil, 200, &state)
	h.csrf = state.Csrf
	h.request(t, "POST", "/api/login", wire.LoginRequest{Email: "multi@example.test", Password: "synthetic"}, 200, &state)
	h.refresh(t)

	// 1. Download latest (101).
	h.request(t, "POST", "/api/downloads", wire.DownloadRequest{Selection: wire.Selection{Ids: []string{"1"}}}, 202, nil)
	h.waitDone(t, 1)

	var library wire.LibraryPage
	h.request(t, "GET", "/api/library", nil, 200, &library)
	if len(library.Items) != 1 || library.Items[0].Version != "1.0" {
		t.Fatalf("unexpected library: %+v", library)
	}

	// Verify ReleasedAt in PackageDetails.
	var details wire.PackageDetails
	h.request(t, "GET", "/api/library/details/"+library.Items[0].Id, nil, 200, &details)
	if details.ReleasedAt != "2024-05-01T10:00:00Z" {
		t.Fatalf("missing or wrong ReleasedAt in details: %+v", details.ReleasedAt)
	}

	// 2. Load versions: 101 must be marked InLibrary=true, others false, with ReleasedAt populated.
	var vpage wire.VersionPage
	h.request(t, "POST", "/api/catalog/1/versions", wire.VersionPageRequest{Limit: 10}, 200, &vpage)
	byId := map[string]wire.AppVersion{}
	for _, v := range vpage.Items {
		byId[v.Id] = v
	}
	if !byId["101"].InLibrary || byId["102"].InLibrary || byId["103"].InLibrary {
		t.Fatalf("unexpected InLibrary flags: %+v", byId)
	}
	if byId["102"].ReleasedAt != "2025-06-01T12:00:00Z" {
		t.Fatalf("missing ReleasedAt in VersionPage: %+v", byId["102"])
	}

	// 3. Re-queuing explicit version 101 must be ignored (already in library).
	cdnBefore := fake.cdnCalls.Load()
	h.request(t, "POST", "/api/downloads", wire.DownloadRequest{
		Selection: wire.Selection{Ids: []string{"1"}},
		Versions:  []wire.DownloadVersion{{AppId: "1", VersionId: "101"}},
	}, 202, nil)
	requireAppFiles(t, dir, 1, 1)
	if fake.cdnCalls.Load() != cdnBefore {
		t.Fatal("duplicate explicit version hit CDN")
	}

	// 4. Download specific version 102 alongside 101.
	h.request(t, "POST", "/api/downloads", wire.DownloadRequest{
		Selection: wire.Selection{Ids: []string{"1"}},
		Versions:  []wire.DownloadVersion{{AppId: "1", VersionId: "102"}},
	}, 202, nil)
	h.waitDone(t, 1)
	requireAppFiles(t, dir, 1, 2)

	h.request(t, "GET", "/api/library", nil, 200, &library)
	if library.Total != 1 || len(library.Items) != 1 || library.Items[0].VersionCount != 2 || library.Items[0].Version != "1.1" || library.Items[0].ReleasedAt != "2025-06-01T12:00:00Z" {
		t.Fatalf("expected grouped row for 2 versions at 1.1: %+v", library)
	}
	v102Id := library.Items[0].Id

	// 5. Switch latest to 103 and queue latest (empty versionId) -> worker downloads 103 alongside 101 & 102.
	fake.mu.Lock()
	fake.latest = "103"
	fake.mu.Unlock()
	h.request(t, "POST", "/api/downloads", wire.DownloadRequest{Selection: wire.Selection{Ids: []string{"1"}}}, 202, nil)
	h.waitDone(t, 1)
	requireAppFiles(t, dir, 1, 3)

	h.request(t, "GET", "/api/library", nil, 200, &library)
	if library.Total != 1 || library.Items[0].VersionCount != 3 || library.Items[0].Version != "1.2" {
		t.Fatalf("expected grouped row for 3 versions at 1.2: %+v", library)
	}
	v103Id := library.Items[0].Id

	// Check PackageDetails includes all 3 versions ordered newest-first.
	h.request(t, "GET", "/api/library/details/"+v103Id, nil, 200, &details)
	if len(details.Versions) != 3 || details.Versions[0].Version != "1.2" || details.Versions[1].Version != "1.1" || details.Versions[2].Version != "1.0" {
		t.Fatalf("unexpected details.Versions order: %+v", details.Versions)
	}

	// Check LibrarySelection and /api/library/versions report multi-version group.
	var sel wire.LibrarySelectionResult
	h.request(t, "POST", "/api/library/selection", wire.Selection{Filter: &wire.Filter{}}, 200, &sel)
	if len(sel.Ids) != 1 || sel.Ids[0] != v103Id || len(sel.MultiVersionIds) != 1 || sel.MultiVersionIds[0] != v103Id {
		t.Fatalf("unexpected grouped selection: %+v", sel)
	}
	var vers wire.LibraryVersionsResult
	h.request(t, "POST", "/api/library/versions", wire.LibraryVersionsRequest{Ids: []string{v103Id}}, 200, &vers)
	if len(vers.Groups) != 1 || vers.Groups[0].Id != v103Id || len(vers.Groups[0].Versions) != 3 {
		t.Fatalf("unexpected library/versions result: %+v", vers)
	}

	// Sharing two versions of the same app is rejected; sharing one chosen version works.
	h.request(t, "POST", "/api/shares", wire.Selection{Ids: []string{v102Id, v103Id}}, 400, nil)
	var share wire.Share
	h.request(t, "POST", "/api/shares", wire.Selection{Ids: []string{v102Id}}, 201, &share)
	if share.Count != 1 {
		t.Fatalf("unexpected share count: %+v", share)
	}
	h.request(t, "POST", "/api/shares/stop", wire.Selection{Ids: []string{share.Id}}, 204, nil)

	// Deleting a single non-latest version removes only that version; latest stays.
	v101Id := details.Versions[2].Id
	h.request(t, "POST", "/api/library/delete", wire.Selection{Ids: []string{v101Id}}, 204, nil)
	h.request(t, "GET", "/api/library", nil, 200, &library)
	if library.Total != 1 || library.Items[0].Id != v103Id || library.Items[0].VersionCount != 2 {
		t.Fatalf("expected 2 remaining versions after single-version delete: %+v", library)
	}

	// 6. Queue latest again (still 103) -> worker sees 103 already saved in PrepareDownload and skips CDN download.
	cdnBefore = fake.cdnCalls.Load()
	h.request(t, "POST", "/api/downloads", wire.DownloadRequest{Selection: wire.Selection{Ids: []string{"1"}}}, 202, nil)
	h.request(t, "POST", "/api/downloads", wire.DownloadRequest{Selection: wire.Selection{Ids: []string{"2"}}}, 202, nil)
	h.waitDone(t, 2)
	requireAppFiles(t, dir, 1, 2)
	if fake.cdnCalls.Load() != cdnBefore+1 {
		t.Fatalf("duplicate latest download was not skipped before CDN: cdnBefore=%d now=%d", cdnBefore, fake.cdnCalls.Load())
	}
}

func TestRetryFailedDownloadsAndSelection(t *testing.T) {
	fake := &multiVersionApple{
		fakeApple: &fakeApple{owner: "retry"},
		latest:    "101",
		versions: map[string]applekit.VersionMetadata{
			"101": {Version: "1.0", Build: "101", MinimumOs: "16.0", ReleasedAt: "2024-05-01T10:00:00Z"},
		},
	}
	fake.failApp1.Store(true)
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "packages"), 0o700); err != nil {
		t.Fatal(err)
	}
	app, err := newTestServer(server.Config{DataDir: dir, Apple: &testApple{signIn: func(context.Context, string, string, string) (account.Session, error) { return fake, nil }}})
	if err != nil {
		t.Fatal(err)
	}
	h := &harness{app: app, http: httptest.NewServer(app.Handler()), dist: httptest.NewServer(app.Distribution()), client: &http.Client{Timeout: 5 * time.Second}}
	defer h.close()
	var state wire.State
	h.request(t, "GET", "/api/state", nil, 200, &state)
	h.csrf = state.Csrf
	h.request(t, "POST", "/api/login", wire.LoginRequest{Email: "retry@example.test", Password: "synthetic"}, 200, &state)
	h.refresh(t)

	// Queue app 1 (fails) and app 2 (succeeds).
	h.request(t, "POST", "/api/downloads", wire.DownloadRequest{Selection: wire.Selection{Ids: []string{"1", "2"}}}, 202, nil)
	var failedId, readyId string
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		var page wire.LibraryPage
		h.request(t, "GET", "/api/library", nil, 200, &page)
		failedId, readyId = "", ""
		for _, item := range page.Items {
			if item.AppId == "1" && item.Status == wire.Failed {
				failedId = item.Id
			}
			if item.AppId == "2" && item.Status == wire.Done {
				readyId = item.Id
			}
		}
		if failedId != "" && readyId != "" {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if failedId == "" || readyId == "" {
		t.Fatalf("expected one failed and one ready download: failed=%q ready=%q", failedId, readyId)
	}

	// Failed import cannot be retried.
	doImport(t, h.client, importRequest(t, h.http.URL, h.csrf, "bad.ipa", []byte("not-an-ipa")), 400)

	var sel wire.LibrarySelectionResult
	h.request(t, "POST", "/api/library/selection", wire.Selection{Filter: &wire.Filter{}}, 200, &sel)
	if len(sel.ReadyIds) != 1 || sel.ReadyIds[0] != readyId {
		t.Fatalf("unexpected ReadyIds: %+v", sel)
	}
	if len(sel.RetryIds) != 1 || sel.RetryIds[0] != failedId {
		t.Fatalf("unexpected RetryIds: %+v", sel)
	}
	var importId string
	for _, id := range sel.Ids {
		if id != failedId && id != readyId {
			importId = id
		}
	}
	if importId == "" {
		t.Fatalf("missing failed import row in selection: %+v", sel)
	}

	// Retrying only the ready item or failed import returns 409 action_unavailable.
	h.request(t, "POST", "/api/downloads/retry", wire.Selection{Ids: []string{readyId}}, 409, nil)
	h.request(t, "POST", "/api/downloads/retry", wire.Selection{Ids: []string{importId}}, 409, nil)
	h.request(t, "POST", "/api/library/delete", wire.Selection{Ids: []string{importId}}, 204, nil)

	// Allow app 1 to succeed and retry it.
	fake.failApp1.Store(false)
	h.request(t, "POST", "/api/downloads/retry", wire.Selection{Ids: []string{failedId}}, 202, nil)
	h.waitDone(t, 2)
	requireAppFiles(t, dir, 1, 1)
}

func TestRetryRejectsForeignAccountInPublicMode(t *testing.T) {
	_, ts, _ := publicAppWithSharedApps(t, true)
	one, two := newBrowser(t, ts), newBrowser(t, ts)
	one.login("one@example.test", "fixture")
	two.login("two@example.test", "fixture")
	item := one.download("1")
	two.request("POST", "/api/downloads/retry", wire.Selection{Ids: []string{item.Id}}, 403, nil)
}

func TestSharedLibraryMixedOwnershipGroupingAndCreatedAtBump(t *testing.T) {
	_, ts, _ := publicAppWithSharedApps(t, true)
	one, two := newBrowser(t, ts), newBrowser(t, ts)
	one.login("one@example.test", "fixture")
	two.login("two@example.test", "fixture")

	uploadPublic := func(b *browser, name string, raw []byte) string {
		r := importRequest(t, ts.URL, b.csrf, name, raw)
		r.Host = publicHost
		r.Header.Set("Origin", "https://"+publicHost)
		return doImport(t, b.client, r, 201)
	}

	olderId := uploadPublic(one, "old.ipa", testIpaFixtureWithDates(t, "com.example.grouped", "Grouped App", "1.0", "10", "15.0", "2024-01-01T00:00:00Z"))
	// Ensure a slightly different created_at timestamp for the second upload.
	time.Sleep(15 * time.Millisecond)
	newerRaw := testIpaFixtureWithDates(t, "com.example.grouped", "Grouped App", "2.0", "20", "17.0", "2026-11-11T00:00:00Z")
	newerId := uploadPublic(two, "new.ipa", newerRaw)

	var page wire.LibraryPage
	one.request("GET", "/api/library?mine=false", nil, 200, &page)
	if page.Total != 1 || page.Items[0].Id != newerId || page.Items[0].VersionCount != 2 || !page.Items[0].CanManage {
		t.Fatalf("expected combined grouped row manageable by one: %+v", page)
	}
	combinedCreatedAt := page.Items[0].CreatedAt

	// Upload an even older version under account one -> representative stays newerId, CreatedAt bumps.
	time.Sleep(15 * time.Millisecond)
	olderAgainRaw := testIpaFixtureWithDates(t, "com.example.grouped", "Grouped App", "0.9", "9", "14.0", "2023-01-01T00:00:00Z")
	olderAgainId := uploadPublic(one, "oldest.ipa", olderAgainRaw)

	one.request("GET", "/api/library?mine=false", nil, 200, &page)
	if page.Total != 1 || page.Items[0].Id != newerId || page.Items[0].VersionCount != 3 || page.Items[0].CreatedAt <= combinedCreatedAt {
		t.Fatalf("expected bumped CreatedAt and newest representative: %+v (prev=%s)", page, combinedCreatedAt)
	}

	// With mine=true, one sees only its own 2 versions.
	one.request("GET", "/api/library?mine=true", nil, 200, &page)
	if page.Total != 1 || page.Items[0].Id != olderId || page.Items[0].VersionCount != 2 {
		t.Fatalf("expected mine=true to group only own versions: %+v", page)
	}

	// POST /api/library/versions with mine=false reports per-version CanManage accurately.
	var vers wire.LibraryVersionsResult
	one.request("POST", "/api/library/versions", wire.LibraryVersionsRequest{Ids: []string{newerId}, Mine: false}, 200, &vers)
	if len(vers.Groups) != 1 || len(vers.Groups[0].Versions) != 3 {
		t.Fatalf("unexpected mixed-ownership versions: %+v", vers)
	}
	v := vers.Groups[0].Versions
	if v[0].Id != newerId || v[0].CanManage {
		t.Fatalf("foreign newer version must not be manageable: %+v", v[0])
	}
	if !v[1].CanManage || !v[2].CanManage || v[2].Id != olderAgainId {
		t.Fatalf("own older versions must be manageable: %+v", v)
	}

	// Clean up own files.
	one.request("POST", "/api/library/delete", wire.Selection{Ids: []string{olderId, olderAgainId}}, 204, nil)
	two.request("POST", "/api/library/delete", wire.Selection{Ids: []string{newerId}}, 204, nil)
}

func testIpaFixtureWithDates(t *testing.T, bundle, name, version, build, minOs, modIso string) []byte {
	t.Helper()
	path := filepath.Join(t.TempDir(), "fixture.ipa")
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	archive := zip.NewWriter(file)
	mod, err := time.Parse(time.RFC3339, modIso)
	if err != nil {
		t.Fatal(err)
	}
	infoBytes, err := plist.Marshal(map[string]string{
		"CFBundleIdentifier":         bundle,
		"CFBundleDisplayName":        name,
		"CFBundleShortVersionString": version,
		"CFBundleVersion":            build,
		"MinimumOSVersion":           minOs,
		"CFBundleExecutable":         "App",
	}, plist.XMLFormat)
	if err != nil {
		t.Fatal(err)
	}
	w, err := archive.CreateHeader(&zip.FileHeader{Name: "Payload/App.app/Info.plist", Method: zip.Deflate, Modified: mod})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = w.Write(infoBytes); err != nil {
		t.Fatal(err)
	}
	cr, err := archive.CreateHeader(&zip.FileHeader{Name: "Payload/App.app/_CodeSignature/CodeResources", Method: zip.Deflate, Modified: mod})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = cr.Write([]byte("sig")); err != nil {
		t.Fatal(err)
	}
	if err = archive.Close(); err != nil {
		t.Fatal(err)
	}
	if err = file.Close(); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}
