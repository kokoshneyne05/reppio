package storeclient

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"appleseum/backend/internal/db"
	"appleseum/backend/internal/fault"
	"appleseum/backend/internal/library"
	"appleseum/backend/internal/paging"
	"appleseum/backend/internal/storeindex"
	"appleseum/backend/internal/wire"
	"github.com/hyperion-cs/appleseum/applekit/ipa"
)

func makeStorePng(t *testing.T, c color.NRGBA) (string, []byte) {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, 8, 8))
	for y := range 8 {
		for x := range 8 {
			img.Set(x, y, c)
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	name, normalized, err := storeindex.NormalizeIcon(buf.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	return name, normalized
}

func makeStoreIpa(t *testing.T, bundleId, name, version, build, minOs string) ([]byte, string) {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	plist := `<?xml version="1.0" encoding="UTF-8"?>
<plist version="1.0"><dict>
	<key>CFBundleIdentifier</key><string>` + bundleId + `</string>
	<key>CFBundleDisplayName</key><string>` + name + `</string>
	<key>CFBundleVersion</key><string>` + build + `</string>
	<key>CFBundleShortVersionString</key><string>` + version + `</string>
	<key>MinimumOSVersion</key><string>` + minOs + `</string>
	<key>CFBundleExecutable</key><string>App</string>
</dict></plist>`
	w, err := zw.Create("Payload/Test.app/Info.plist")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.Write([]byte(plist)); err != nil {
		t.Fatal(err)
	}
	macho := make([]byte, 32)
	binary.LittleEndian.PutUint32(macho[0:4], 0xfeedfacf)
	binary.LittleEndian.PutUint32(macho[4:8], 0x0100000c)
	binary.LittleEndian.PutUint32(macho[12:16], 2)
	execW, err := zw.Create("Payload/Test.app/App")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := execW.Write(macho); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	raw := buf.Bytes()
	sum := sha256.Sum256(raw)
	return raw, hex.EncodeToString(sum[:])
}

func TestStoreClientV2ProductsFiltersCollationAndDownload(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "packages"), 0o700); err != nil {
		t.Fatal(err)
	}
	s, err := db.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	ctx := context.Background()
	if err := s.EnsureLocalSession(ctx, "csrf"); err != nil {
		t.Fatal(err)
	}
	lib := library.New(s, nil, func(string, error) {}, false)

	prodIconName, prodIconBytes := makeStorePng(t, color.NRGBA{R: 20, G: 120, B: 220, A: 255})
	mimicIconName, mimicIconBytes := makeStorePng(t, color.NRGBA{R: 220, G: 80, B: 40, A: 255})
	ipaOrig, shaOrig := makeStoreIpa(t, "ru.rshb.dbo", "РСХБ", "22.10.2", "22102", "12.0")
	ipaMimic, shaMimic := makeStoreIpa(t, "ru.rshb.mimic", "Урожай Онлайн", "2.18.1", "2181", "15.4")
	ipaVk, shaVk := makeStoreIpa(t, "com.vk.client", "VK Клиент", "8.0", "800", "14.0")

	iconsZip, iconsAsset, err := storeindex.BuildIconsZip(
		map[string][]byte{
			prodIconName:  prodIconBytes,
			mimicIconName: mimicIconBytes,
		},
		[]string{prodIconName, mimicIconName},
	)
	if err != nil {
		t.Fatal(err)
	}

	prodId := storeindex.NewProductId()
	badgeId := storeindex.NewTagId()

	var srv *httptest.Server
	var corruptNextIpa bool
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/releases/latest/download/index.v2.zip":
			idx := storeindex.Index{
				Version:     storeindex.FormatVersion,
				ReleaseId:   "2026-12-09-001",
				IconsSha256: iconsAsset.Sha256,
				Store: storeindex.StoreMeta{
					Id:       storeindex.DefStoreId,
					Name:     "Appleseum Store",
					Homepage: "https://example.com",
					FilesUrl: srv.URL + "/releases/download",
				},
				Categories: []storeindex.Category{
					{Id: "finance", Name: storeindex.LocalizedText{"en": "Finance", "ru": "Финансы"}, Aliases: []string{"Банки"}},
					{Id: "social", Name: storeindex.LocalizedText{"en": "Social", "ru": "Соцсети"}},
				},
				Tags: []storeindex.Tag{
					{Id: badgeId, Name: storeindex.LocalizedText{"en": "SBP", "ru": "СБП"}, Aliases: []string{"SBP"}, Color: storeindex.TagColorGreen, Weight: 100},
				},
				Products: []storeindex.Product{
					{
						Id:         prodId,
						Name:       "Россельхозбанк",
						Aliases:    []string{"РСХБ", "RSHB"},
						Icon:       prodIconName,
						Country:    "ru",
						Categories: []string{"finance"},
						Tags:       []string{badgeId},
					},
				},
				Bundles: []storeindex.Bundle{
					{
						Id:            "ru.rshb.dbo",
						ProductId:     prodId,
						AppStoreId:    1_117_817_509,
						Name:          "РСХБ",
						DeveloperName: "Russian Agricultural Bank",
						Icon:          prodIconName,
						Versions: []storeindex.Version{{
							Version:    "22.10.2",
							Build:      "22102",
							MinOs:      "12.0",
							ReleasedAt: "2022-11-08T08:03:06Z",
							CdHash:     strings.Repeat("a", 40),
							File:       storeindex.AssetFile{Path: "2026-12-05-001/rshb-orig.ipa", Size: uint64(len(ipaOrig)), Sha256: shaOrig},
						}},
					},
					{
						Id:            "ru.rshb.mimic",
						ProductId:     prodId,
						AppStoreId:    6_444_000_123,
						Name:          "Урожай Онлайн",
						DeveloperName: "Mimic Dev",
						Icon:          mimicIconName,
						Versions: []storeindex.Version{{
							Version:    "2.18.1",
							Build:      "2181",
							MinOs:      "15.4",
							ReleasedAt: "2026-12-08T10:00:00Z",
							CdHash:     strings.Repeat("c", 40),
							File:       storeindex.AssetFile{Path: "2026-12-09-001/rshb-mimic.ipa", Size: uint64(len(ipaMimic)), Sha256: shaMimic},
						}},
					},
					{
						Id:            "com.vk.client",
						AppStoreId:    564_000_001,
						Name:          "VK Клиент",
						DeveloperName: "VK LLC",
						Icon:          prodIconName,
						Country:       "kz",
						Aliases:       []string{"ВКонтакте"},
						Categories:    []string{"social"},
						Versions: []storeindex.Version{{
							Version: "8.0",
							Build:   "800",
							MinOs:   "14.0",
							CdHash:  strings.Repeat("b", 40),
							File:    storeindex.AssetFile{Path: "2026-12-09-001/vk.ipa", Size: uint64(len(ipaVk)), Sha256: shaVk},
						}},
					},
				},
			}
			indexZip, _, err := storeindex.BuildIndexZip(idx)
			if err != nil {
				http.Error(w, err.Error(), http.StatusInternalServerError)
				return
			}
			_, _ = w.Write(indexZip)
		case "/releases/download/2026-12-09-001/icons.zip":
			_, _ = w.Write(iconsZip)
		case "/releases/download/2026-12-09-001/rshb-mimic.ipa":
			if corruptNextIpa {
				_, _ = w.Write([]byte("corrupted"))
				return
			}
			_, _ = w.Write(ipaMimic)
		case "/releases/download/2026-12-05-001/rshb-orig.ipa":
			_, _ = w.Write(ipaOrig)
		case "/releases/download/2026-12-09-001/vk.ipa":
			_, _ = w.Write(ipaVk)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	now := time.Date(2_026, 12, 9, 17, 0, 0, 0, time.UTC)
	svc, err := New(ctx, Config{
		DataDir: dir,
		Stores: []StoreConfig{{
			Id:       storeindex.DefStoreId,
			Name:     storeindex.DefStoreName,
			Homepage: storeindex.DefStoreHomepage,
			IndexUrl: srv.URL + "/releases/latest/download/index.v2.zip",
		}},
		HttpClient: srv.Client(),
		Now:        func() time.Time { return now },
	}, s, lib)
	if err != nil {
		t.Fatal(err)
	}
	defer svc.Close()

	scope := db.Scope{}
	// Default sort (Russian collation): Cyrillic "Россельхозбанк" before Latin "VK Клиент".
	fullPage, err := svc.Catalog(ctx, scope, "", db.Query{Sort: "name", Page: paging.Page{Limit: 10}})
	if err != nil || fullPage.Total != 2 || len(fullPage.Items) != 2 {
		t.Fatalf("unexpected catalog page: %+v err=%v", fullPage, err)
	}
	if fullPage.Items[0].Id != "product:"+prodId || fullPage.Items[0].BundleId != "ru.rshb.mimic" || fullPage.Items[0].VersionCount != 2 {
		t.Fatalf("expected merged product first by Russian collation with newest mimicry latest: %+v", fullPage.Items[0])
	}
	if fullPage.Items[1].Id != "com.vk.client" {
		t.Fatalf("expected VK Клиент second: %+v", fullPage.Items[1])
	}
	if !slices.Equal(fullPage.Facets.Countries, []string{"kz", "ru"}) || fullPage.Facets.HasNoCountry || len(fullPage.Facets.Categories) != 2 || len(fullPage.Facets.Tags) != 1 {
		t.Fatalf("unexpected facets: %+v", fullPage.Facets)
	}
	if fullPage.Facets.CountryCounts["kz"] != 1 || fullPage.Facets.CountryCounts["ru"] != 1 {
		t.Fatalf("unexpected country counts: %+v", fullPage.Facets.CountryCounts)
	}

	// Country MUST NOT match in text search.
	noCountrySearch, err := svc.Catalog(ctx, scope, "", db.Query{Sort: "name", Search: "kz", Page: paging.Page{Limit: 10}})
	if err != nil || noCountrySearch.Total != 0 {
		t.Fatalf("expected country code excluded from text search, got %+v err=%v", noCountrySearch, err)
	}
	// Smart search with diacritics + hyphen + homoglyph: category alias "банки" -> "Россельхозбанк".
	catSearch, err := svc.Catalog(ctx, scope, "", db.Query{Sort: "name", Search: "банки", Page: paging.Page{Limit: 10}})
	if err != nil || catSearch.Total != 1 || catSearch.Items[0].Id != "product:"+prodId {
		t.Fatalf("category alias search failed: %+v err=%v", catSearch, err)
	}
	// Country filter: "kz" finds VK Клиент, "ru" finds Россельхозбанк.
	vkByCountry, err := svc.Catalog(ctx, scope, "", db.Query{Sort: "name", Countries: []string{"kz"}, Page: paging.Page{Limit: 10}})
	if err != nil || vkByCountry.Total != 1 || vkByCountry.Items[0].Id != "com.vk.client" {
		t.Fatalf("country=kz filter failed: %+v err=%v", vkByCountry, err)
	}

	// releasedAt sorting: dated items precede undated items in BOTH asc and desc.
	for _, desc := range []bool{false, true} {
		datePage, err := svc.Catalog(ctx, scope, "", db.Query{Sort: "releasedAt", Desc: desc, Page: paging.Page{Limit: 10}})
		if err != nil || len(datePage.Items) != 2 {
			t.Fatalf("releasedAt desc=%t failed: %+v err=%v", desc, datePage, err)
		}
		if datePage.Items[0].Id != "product:"+prodId || datePage.Items[1].Id != "com.vk.client" {
			t.Fatalf("expected dated before undated when desc=%t, got %+v", desc, datePage.Items)
		}
	}

	// Cursor paging across Russian-collated items.
	p1, err := svc.Catalog(ctx, scope, "", db.Query{Sort: "name", Page: paging.Page{Limit: 1}})
	if err != nil || len(p1.Items) != 1 || !p1.Next {
		t.Fatalf("page 1: %+v err=%v", p1, err)
	}
	cursor, err := paging.ParseCursor(p1.Items[0].Cursor)
	if err != nil {
		t.Fatal(err)
	}
	p2, err := svc.Catalog(ctx, scope, "", db.Query{Sort: "name", Page: paging.Page{Limit: 1, After: &cursor}})
	if err != nil || len(p2.Items) != 1 || p2.Next || !p2.Previous || p2.Items[0].Id == p1.Items[0].Id {
		t.Fatalf("page 2: %+v err=%v", p2, err)
	}

	// Versions for product:<uuid> merges both member bundles sorted by releasedAt DESC.
	vers, err := svc.Versions(ctx, scope, wire.StoreVersionsRequest{Ids: []string{"product:" + prodId}})
	if err != nil || len(vers.Apps) != 1 || len(vers.Apps[0].Versions) != 2 {
		t.Fatalf("product Versions: %+v err=%v", vers, err)
	}
	if vers.Apps[0].Versions[0].BundleId != "ru.rshb.mimic" || vers.Apps[0].Versions[1].BundleId != "ru.rshb.dbo" {
		t.Fatalf("unexpected merged version order/bundleId: %+v", vers.Apps[0].Versions)
	}

	// Download merged product (latest -> mimicry) fails on corrupt IPA, Retry recovers, Versions reflects InLibrary.
	corruptNextIpa = true
	if err := svc.QueueDownloads(ctx, scope, "local", wire.StoreDownloadRequest{
		Selection: wire.Selection{Ids: []string{"product:" + prodId}},
	}); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	var failedId string
	for time.Now().Before(deadline) {
		libPage, err := s.Library(ctx, scope, db.Query{Sort: "createdAt", Desc: true, Page: paging.Page{Limit: 10}})
		if err == nil && len(libPage.Items) == 1 && libPage.Items[0].Status == wire.Failed {
			item := libPage.Items[0]
			if item.Source != wire.PackageSourceStore {
				t.Fatalf("unexpected failed store item source: %q", item.Source)
			}
			if !library.CanRetry(db.LibraryEntry{Status: item.Status, Source: item.Source, Owner: scope.Owner}, scope, item.CanManage, false) {
				t.Fatal("expected failed store download to be retryable without Apple ID sign-in")
			}
			failedId = item.Id
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if failedId == "" {
		t.Fatal("corrupted IPA download did not fail")
	}

	corruptNextIpa = false
	if _, _, err := lib.Retry(ctx, scope, "local", false, true, wire.Selection{Ids: []string{failedId}}); err != nil {
		t.Fatal(err)
	}
	svc.Wake()

	var doneItem wire.LibraryItem
	deadline = time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		libPage, err := s.Library(ctx, scope, db.Query{Sort: "createdAt", Desc: true, Page: paging.Page{Limit: 10}})
		if err == nil && len(libPage.Items) == 1 && libPage.Items[0].Status == wire.Done {
			doneItem = libPage.Items[0]
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if doneItem.Status != wire.Done {
		t.Fatal("retried store download did not finish")
	}

	versAfter, err := svc.Versions(ctx, scope, wire.StoreVersionsRequest{Ids: []string{"product:" + prodId}})
	if err != nil || !versAfter.Apps[0].Versions[0].InLibrary || versAfter.Apps[0].Versions[1].InLibrary {
		t.Fatalf("unexpected InLibrary flags after product download: %+v err=%v", versAfter, err)
	}

	// Verify raw index.v2.yaml cached on disk works offline.
	if _, err := os.Stat(filepath.Join(dir, "stores", "hyperion-cs__appleseum-store", "index.v2.yaml")); err != nil {
		t.Fatalf("expected raw index.v2.yaml on disk: %v", err)
	}
}

func TestStoreClientNoV1FallbackUnsupportedVersionAndLocalDraft(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "packages"), 0o700); err != nil {
		t.Fatal(err)
	}
	s, err := db.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	ctx := context.Background()
	lib := library.New(s, nil, func(string, error) {}, false)

	ipaBytes, ipaSha := makeStoreIpa(t, "com.example.one", "Legacy App", "1.0", "10", "15.0")
	v2Idx := storeindex.Index{
		Version:   storeindex.FormatVersion,
		ReleaseId: "2026-12-09-001",
		Store: storeindex.StoreMeta{
			Id:       storeindex.DefStoreId,
			Name:     storeindex.DefStoreName,
			FilesUrl: "https://example.invalid/releases/download",
		},
		Bundles: []storeindex.Bundle{{
			Id:   "com.example.one",
			Name: "Legacy App",
			Versions: []storeindex.Version{{
				Version: "1.0",
				Build:   "10",
				MinOs:   "15.0",
				CdHash:  strings.Repeat("d", 40),
				File:    storeindex.AssetFile{Path: "2026-12-09-001/one.ipa", Size: uint64(len(ipaBytes)), Sha256: ipaSha},
			}},
		}},
	}
	legacyZip, _, err := storeindex.BuildLegacyIndexZip(v2Idx, 0)
	if err != nil {
		t.Fatal(err)
	}

	var mode string
	var legacyHits int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch mode {
		case "v3":
			if r.URL.Path == "/releases/latest/download/index.v2.zip" {
				z, _, _ := storeindex.BuildIndexZip(v2Idx)
				// Inject version: 3 into raw zip by replacing v2 YAML string.
				zr, _ := zip.NewReader(bytes.NewReader(z), int64(len(z)))
				f, _ := zr.File[0].Open()
				var buf bytes.Buffer
				_, _ = buf.ReadFrom(f)
				_ = f.Close()
				patched := bytes.Replace(buf.Bytes(), []byte("version: 2"), []byte("version: 3"), 1)
				var out bytes.Buffer
				zw := zip.NewWriter(&out)
				ew, _ := zw.Create(storeindex.IndexFilename)
				_, _ = ew.Write(patched)
				_ = zw.Close()
				_, _ = w.Write(out.Bytes())
				return
			}
			http.NotFound(w, r)
		default:
			if r.URL.Path == "/releases/latest/download/index.zip" {
				legacyHits++
				_, _ = w.Write(legacyZip)
				return
			}
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	draftIconsDir := t.TempDir()
	iconName, iconPng := makeStorePng(t, color.NRGBA{R: 10, G: 20, B: 30, A: 255})
	if err := os.WriteFile(filepath.Join(draftIconsDir, iconName), iconPng, 0o600); err != nil {
		t.Fatal(err)
	}
	draftIdx := v2Idx.Clone()
	draftIdx.Bundles[0].Icon = iconName
	draftIdx.Bundles[0].Name = "Draft Edited Name"

	svc, err := New(ctx, Config{
		DataDir: dir,
		Stores: []StoreConfig{
			{
				Id:       storeindex.DefStoreId,
				Name:     storeindex.DefStoreName,
				IndexUrl: srv.URL + "/releases/latest/download/index.v2.zip",
			},
			{
				Id:    "local/draft",
				Name:  "Draft Preview",
				Draft: true,
				LocalSnapshot: func(context.Context) (LocalSnapshot, error) {
					return LocalSnapshot{
						Index:    &draftIdx,
						IconsDir: draftIconsDir,
						SyncedAt: time.Date(2_026, 12, 9, 18, 0, 0, 0, time.UTC),
					}, nil
				},
			},
		},
		HttpClient:   srv.Client(),
		SyncInterval: -1,
	}, s, lib)
	if err != nil {
		t.Fatal(err)
	}
	defer svc.Close()

	// V2 404 treats release as empty without falling back to legacy index.zip (v1).
	scope := db.Scope{}
	page, err := svc.Catalog(ctx, scope, "", db.Query{Sort: "name", Page: paging.Page{Limit: 10}})
	if err != nil || page.Total != 0 || legacyHits != 0 {
		t.Fatalf("expected empty catalog with zero legacy index.zip hits, got total=%d hits=%d err=%v", page.Total, legacyHits, err)
	}

	// LocalSnapshot draft source returns edited name & serves icons from draftIconsDir.
	draftPage, err := svc.Catalog(ctx, scope, "local/draft", db.Query{Sort: "name", Page: paging.Page{Limit: 10}})
	if err != nil || draftPage.Total != 1 || draftPage.Items[0].Name != "Draft Edited Name" {
		t.Fatalf("draft preview catalog failed: %+v err=%v", draftPage, err)
	}
	if _, err := svc.IconFile(ctx, "local/draft", iconName); err != nil {
		t.Fatalf("expected draft IconFile to resolve: %v", err)
	}

	// Punctuation-only query matches nothing (consistent with SQLite FTS search).
	emptySearchPage, err := svc.Catalog(ctx, scope, "local/draft", db.Query{Search: "---", Sort: "name", Page: paging.Page{Limit: 10}})
	if err != nil || emptySearchPage.Total != 0 {
		t.Fatalf("expected 0 rows for punctuation-only query, got total=%d err=%v", emptySearchPage.Total, err)
	}

	// Version 3 index surfaces StoreUnsupportedVersion.
	mode = "v3"
	if _, err := svc.Refresh(ctx, storeindex.DefStoreId); !fault.Is(err, fault.StoreUnsupportedVersion) {
		t.Fatalf("expected StoreUnsupportedVersion on v3 index, got %v", err)
	}
	if stores := svc.Stores(ctx); stores.Stores[0].Error != fault.StoreUnsupportedVersion || !stores.Stores[1].Draft {
		t.Fatalf("unexpected store source states: %+v", stores)
	}
}

func TestBackgroundSyncUpdatesProjectionAndResolveFallback(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "packages"), 0o700); err != nil {
		t.Fatal(err)
	}
	s, err := db.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	ctx := context.Background()
	lib := library.New(s, nil, func(string, error) {}, false)

	prodId := storeindex.NewProductId()
	tagId := storeindex.NewTagId()
	buildZip := func(releaseId, prodName string, color storeindex.TagColor) []byte {
		idx := storeindex.Index{
			Version:   storeindex.FormatVersion,
			ReleaseId: releaseId,
			Store: storeindex.StoreMeta{
				Id:       storeindex.DefStoreId,
				Name:     storeindex.DefStoreName,
				FilesUrl: "https://example.invalid/releases/download",
			},
			Tags: []storeindex.Tag{{
				Id:    tagId,
				Name:  storeindex.LocalizedText{"en": "Featured"},
				Color: color,
			}},
			Products: []storeindex.Product{{
				Id:   prodId,
				Name: prodName,
				Tags: []string{tagId},
			}},
			Bundles: []storeindex.Bundle{{
				Id:            "com.example.mimic",
				ProductId:     prodId,
				Name:          "Mimic Name",
				DeveloperName: "Example Dev",
				Versions: []storeindex.Version{{
					Version:    "1.0",
					Build:      "10",
					MinOs:      "15.0",
					ReleasedAt: "2026-12-09T12:00:00Z",
					CdHash:     strings.Repeat("e", 40),
					File:       storeindex.AssetFile{Path: "2026-12-10-001/m.ipa", Size: 100, Sha256: strings.Repeat("f", 64)},
				}},
			}},
		}
		zipBytes, _, err := storeindex.BuildIndexZip(idx)
		if err != nil {
			t.Fatal(err)
		}
		return zipBytes
	}
	zip1 := buildZip("2026-12-10-001", "Initial Name", storeindex.TagColorBlue)
	zip2 := buildZip("2026-12-10-002", "Renamed Product", storeindex.TagColorAmber)

	var rev atomic.Int32
	rev.Store(1)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/releases/latest/download/index.v2.zip" {
			http.NotFound(w, r)
			return
		}
		if rev.Load() >= 2 {
			_, _ = w.Write(zip2)
			return
		}
		_, _ = w.Write(zip1)
	}))
	defer srv.Close()

	svc, err := New(ctx, Config{
		DataDir: dir,
		Stores: []StoreConfig{{
			Id:       storeindex.DefStoreId,
			Name:     storeindex.DefStoreName,
			IndexUrl: srv.URL + "/releases/latest/download/index.v2.zip",
		}},
		HttpClient:   srv.Client(),
		SyncInterval: 25 * time.Millisecond,
	}, s, lib)
	if err != nil {
		t.Fatal(err)
	}
	defer svc.Close()

	// Wait for initial background sync to populate ResolveBundle + DB projection.
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if meta, ok := svc.ResolveBundle(ctx, storeindex.DefStoreId, "com.example.mimic"); ok && meta.ProductName == "Initial Name" {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	meta, ok := svc.ResolveBundle(ctx, storeindex.DefStoreId, "com.example.mimic")
	if !ok || meta.ProductName != "Initial Name" || len(meta.Tags) != 1 || meta.Tags[0].Color != storeindex.TagColorBlue {
		t.Fatalf("unexpected initial ResolveBundle: ok=%v meta=%+v", ok, meta)
	}

	// Publish one ready store package in s so we can observe SQLite store_index_bundles updates via s.Library.
	if err := s.EnsureLocalSession(ctx, "fixture"); err != nil {
		t.Fatal(err)
	}
	pkgId := db.NewId()
	if _, err := s.EnqueueStoreDownloads(ctx, db.Scope{}, "local", []db.StoreDownloadInput{{
		Id:         pkgId,
		StoreId:    storeindex.DefStoreId,
		Name:       "Mimic Name",
		Bundle:     "com.example.mimic",
		Version:    "1.0",
		Build:      "10",
		MinOs:      "15.0",
		ReleasedAt: "2026-12-09T12:00:00Z",
		CdHash:     strings.Repeat("e", 40),
		Url:        "https://example.invalid/m.ipa",
		Sha256:     strings.Repeat("f", 64),
		Size:       100,
	}}); err != nil {
		t.Fatal(err)
	}
	job, ok, err := s.ClaimStoreDownload(ctx)
	if err != nil || !ok {
		t.Fatalf("ClaimStoreDownload: ok=%v err=%v", ok, err)
	}
	partial := filepath.Join(dir, "packages", pkgId+".partial")
	if err := os.WriteFile(partial, []byte("ipa"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := s.PublishStoreDownload(ctx, db.Scope{}, partial, ipa.Metadata{
		Bundle:         "com.example.mimic",
		Name:           "Mimic Name",
		DisplayVersion: "1.0",
		Version:        "1.0",
		MinimumOs:      "15.0",
	}, job, 3, "", false); err != nil {
		t.Fatal(err)
	}

	// Switch index on server; periodic ticker refreshes without any page load call.
	rev.Store(2)
	deadline = time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if m, ok := svc.ResolveBundle(ctx, "", "com.example.mimic"); ok && m.ProductName == "Renamed Product" && len(m.Tags) == 1 && m.Tags[0].Color == storeindex.TagColorAmber {
			if mDraft, okDraft := svc.ResolveBundle(ctx, "local/draft", "com.example.mimic"); !okDraft || mDraft.ProductName != "Renamed Product" {
				t.Fatalf("ResolveBundle fallback from inactive source failed: ok=%v meta=%+v", okDraft, mDraft)
			}
			libPage, libErr := s.Library(ctx, db.Scope{}, db.Query{Search: "Renamed Product", Sort: "name", Page: paging.Page{Limit: 10}})
			if libErr == nil && libPage.Total == 1 && libPage.Items[0].Id == pkgId && libPage.Items[0].Name == "Renamed Product" {
				return
			}
		}
		time.Sleep(15 * time.Millisecond)
	}
	t.Fatalf("background sync did not update projection and ResolveBundle within timeout")
}

func TestStoreClientConcurrentDownloads(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "packages"), 0o700); err != nil {
		t.Fatal(err)
	}
	s, err := db.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	ctx := context.Background()
	if err := s.EnsureLocalSession(ctx, "fixture"); err != nil {
		t.Fatal(err)
	}
	lib := library.New(s, nil, func(string, error) {}, false)

	ipa1, sha1 := makeStoreIpa(t, "com.example.c1", "App 1", "1.0", "10", "15.0")
	ipa2, sha2 := makeStoreIpa(t, "com.example.c2", "App 2", "1.0", "10", "15.0")
	ipa3, sha3 := makeStoreIpa(t, "com.example.c3", "App 3", "1.0", "10", "15.0")
	files := map[string][]byte{
		"/releases/download/2026-12-10-001/c1.ipa": ipa1,
		"/releases/download/2026-12-10-001/c2.ipa": ipa2,
		"/releases/download/2026-12-10-001/c3.ipa": ipa3,
	}

	var inFlight, maxInFlight atomic.Int32
	var reachedThree atomic.Bool
	allStarted := make(chan struct{})

	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/releases/latest/download/index.v2.zip" {
			idx := storeindex.Index{
				Version:   storeindex.FormatVersion,
				ReleaseId: "2026-12-10-001",
				Store: storeindex.StoreMeta{
					Id:       storeindex.DefStoreId,
					Name:     storeindex.DefStoreName,
					FilesUrl: srv.URL + "/releases/download",
				},
				Bundles: []storeindex.Bundle{
					{
						Id: "com.example.c1", Name: "App 1", DeveloperName: "Dev",
						Versions: []storeindex.Version{{
							Version: "1.0", Build: "10", MinOs: "15.0", CdHash: strings.Repeat("1", 40),
							File: storeindex.AssetFile{Path: "2026-12-10-001/c1.ipa", Size: uint64(len(ipa1)), Sha256: sha1},
						}},
					},
					{
						Id: "com.example.c2", Name: "App 2", DeveloperName: "Dev",
						Versions: []storeindex.Version{{
							Version: "1.0", Build: "10", MinOs: "15.0", CdHash: strings.Repeat("2", 40),
							File: storeindex.AssetFile{Path: "2026-12-10-001/c2.ipa", Size: uint64(len(ipa2)), Sha256: sha2},
						}},
					},
					{
						Id: "com.example.c3", Name: "App 3", DeveloperName: "Dev",
						Versions: []storeindex.Version{{
							Version: "1.0", Build: "10", MinOs: "15.0", CdHash: strings.Repeat("3", 40),
							File: storeindex.AssetFile{Path: "2026-12-10-001/c3.ipa", Size: uint64(len(ipa3)), Sha256: sha3},
						}},
					},
				},
			}
			zipBytes, _, err := storeindex.BuildIndexZip(idx)
			if err != nil {
				http.Error(w, err.Error(), http.StatusInternalServerError)
				return
			}
			_, _ = w.Write(zipBytes)
			return
		}
		payload, ok := files[r.URL.Path]
		if !ok {
			http.NotFound(w, r)
			return
		}
		cur := inFlight.Add(1)
		defer inFlight.Add(-1)
		for {
			prev := maxInFlight.Load()
			if cur <= prev || maxInFlight.CompareAndSwap(prev, cur) {
				break
			}
		}
		if cur >= int32(library.AccountTransfers) && reachedThree.CompareAndSwap(false, true) {
			close(allStarted)
		}
		select {
		case <-allStarted:
		case <-time.After(3 * time.Second):
		}
		_, _ = w.Write(payload)
	}))
	defer srv.Close()

	svc, err := New(ctx, Config{
		DataDir: dir,
		Stores: []StoreConfig{{
			Id:       storeindex.DefStoreId,
			Name:     storeindex.DefStoreName,
			IndexUrl: srv.URL + "/releases/latest/download/index.v2.zip",
		}},
		HttpClient:   srv.Client(),
		SyncInterval: -1,
	}, s, lib)
	if err != nil {
		t.Fatal(err)
	}
	defer svc.Close()

	scope := db.Scope{}
	if _, err := svc.Refresh(ctx, storeindex.DefStoreId); err != nil {
		t.Fatal(err)
	}
	if err := svc.QueueDownloads(ctx, scope, "local", wire.StoreDownloadRequest{
		Selection: wire.Selection{Ids: []string{"com.example.c1", "com.example.c2", "com.example.c3"}},
	}); err != nil {
		t.Fatal(err)
	}

	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		page, err := s.Library(ctx, scope, db.Query{Sort: "name", Page: paging.Page{Limit: 10}})
		if err == nil && page.Total == 3 {
			done := 0
			for _, it := range page.Items {
				if it.Status == wire.Done {
					done++
				}
			}
			if done == 3 {
				if got := maxInFlight.Load(); got < int32(library.AccountTransfers) {
					t.Fatalf("expected %d concurrent store downloads, got maxInFlight=%d", library.AccountTransfers, got)
				}
				return
			}
		}
		time.Sleep(15 * time.Millisecond)
	}
	t.Fatalf("concurrent store downloads did not complete in time (maxInFlight=%d)", maxInFlight.Load())
}

func TestStoreClientProductTagsIgnoreBundleTags(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "packages"), 0o700); err != nil {
		t.Fatal(err)
	}
	s, err := db.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	ctx := context.Background()
	lib := library.New(s, nil, func(string, error) {}, false)

	prodId := storeindex.NewProductId()
	prodTagId := storeindex.NewTagId()
	bundleOnlyTagId := storeindex.NewTagId()
	standaloneTagId := storeindex.NewTagId()

	idx := storeindex.Index{
		Version:   storeindex.FormatVersion,
		ReleaseId: "2026-12-10-001",
		Store: storeindex.StoreMeta{
			Id:       storeindex.DefStoreId,
			Name:     storeindex.DefStoreName,
			FilesUrl: "https://example.invalid/releases/download",
		},
		Tags: []storeindex.Tag{
			{Id: prodTagId, Name: storeindex.LocalizedText{"en": "Product Tag"}, Color: storeindex.TagColorGreen, Weight: 30},
			{Id: bundleOnlyTagId, Name: storeindex.LocalizedText{"en": "Bundle Only Tag"}, Color: storeindex.TagColorAmber, Weight: 20},
			{Id: standaloneTagId, Name: storeindex.LocalizedText{"en": "Standalone Tag"}, Color: storeindex.TagColorBlue, Weight: 10},
		},
		Products: []storeindex.Product{
			{Id: prodId, Name: "Product App", Tags: []string{prodTagId}},
		},
		Bundles: []storeindex.Bundle{
			{
				Id: "com.example.bundleA", ProductId: prodId, Name: "Bundle A", DeveloperName: "Dev A",
				Tags: []string{bundleOnlyTagId},
				Versions: []storeindex.Version{{
					Version: "2.0", Build: "20", MinOs: "15.0", ReleasedAt: "2026-12-10T10:00:00Z",
					CdHash: strings.Repeat("1", 40),
					File:   storeindex.AssetFile{Path: "2026-12-10-001/a.ipa", Size: 100, Sha256: strings.Repeat("a", 64)},
				}},
			},
			{
				Id: "com.example.bundleB", ProductId: prodId, Name: "Bundle B", DeveloperName: "Dev B",
				Versions: []storeindex.Version{{
					Version: "1.0", Build: "10", MinOs: "14.0", ReleasedAt: "2026-12-09T10:00:00Z",
					CdHash: strings.Repeat("2", 40),
					File:   storeindex.AssetFile{Path: "2026-12-10-001/b.ipa", Size: 90, Sha256: strings.Repeat("b", 64)},
				}},
			},
			{
				Id: "com.example.standalone", Name: "Standalone App", DeveloperName: "Dev S",
				Tags: []string{standaloneTagId},
				Versions: []storeindex.Version{{
					Version: "3.0", Build: "30", MinOs: "15.0", ReleasedAt: "2026-12-10T12:00:00Z",
					CdHash: strings.Repeat("3", 40),
					File:   storeindex.AssetFile{Path: "2026-12-10-001/s.ipa", Size: 80, Sha256: strings.Repeat("c", 64)},
				}},
			},
		},
	}
	zipBytes, _, err := storeindex.BuildIndexZip(idx)
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/releases/latest/download/index.v2.zip" {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write(zipBytes)
	}))
	defer srv.Close()

	svc, err := New(ctx, Config{
		DataDir: dir,
		Stores: []StoreConfig{{
			Id:       storeindex.DefStoreId,
			Name:     storeindex.DefStoreName,
			IndexUrl: srv.URL + "/releases/latest/download/index.v2.zip",
		}},
		HttpClient:   srv.Client(),
		SyncInterval: -1,
	}, s, lib)
	if err != nil {
		t.Fatal(err)
	}
	defer svc.Close()

	if _, err := svc.Refresh(ctx, storeindex.DefStoreId); err != nil {
		t.Fatal(err)
	}

	scope := db.Scope{}
	page, err := svc.Catalog(ctx, scope, "", db.Query{Sort: "name", Page: paging.Page{Limit: 10}})
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Facets.Tags) != 2 || page.Facets.Tags[0].Id != prodTagId || page.Facets.Tags[1].Id != standaloneTagId {
		t.Fatalf("expected facets to include only prodTag and standaloneTag, got %+v", page.Facets.Tags)
	}
	var prodItem *wire.StoreCatalogItem
	for i := range page.Items {
		if page.Items[i].ProductId == prodId {
			prodItem = &page.Items[i]
			break
		}
	}
	if prodItem == nil || len(prodItem.Tags) != 1 || prodItem.Tags[0].Id != prodTagId {
		t.Fatalf("expected product catalog item to have only prodTag, got %+v", prodItem)
	}

	filtered, err := svc.Catalog(ctx, scope, "", db.Query{Sort: "name", Tags: []string{bundleOnlyTagId}, Page: paging.Page{Limit: 10}})
	if err != nil {
		t.Fatal(err)
	}
	if filtered.Total != 0 {
		t.Fatalf("expected bundle-only tag filter to match 0 catalog items, got %d", filtered.Total)
	}

	verRes, err := svc.Versions(ctx, scope, wire.StoreVersionsRequest{Ids: []string{"product:" + prodId, "com.example.standalone"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(verRes.Apps) != 2 {
		t.Fatalf("expected 2 version apps, got %+v", verRes.Apps)
	}
	prodApp := verRes.Apps[0]
	if len(prodApp.Tags) != 1 || prodApp.Tags[0].Id != prodTagId {
		t.Fatalf("expected product summary tags=[prodTag], got %+v", prodApp.Tags)
	}
	if len(prodApp.Versions) != 2 {
		t.Fatalf("expected 2 product versions, got %+v", prodApp.Versions)
	}
	if prodApp.Versions[0].BundleId != "com.example.bundleA" || len(prodApp.Versions[0].Tags) != 1 || prodApp.Versions[0].Tags[0].Id != bundleOnlyTagId {
		t.Fatalf("expected bundleA version option tags=[bundleOnlyTag], got %+v", prodApp.Versions[0])
	}
	if prodApp.Versions[1].BundleId != "com.example.bundleB" || len(prodApp.Versions[1].Tags) != 0 {
		t.Fatalf("expected bundleB version option empty tags, got %+v", prodApp.Versions[1])
	}
	standaloneApp := verRes.Apps[1]
	if len(standaloneApp.Tags) != 1 || standaloneApp.Tags[0].Id != standaloneTagId {
		t.Fatalf("expected standalone summary tags=[standaloneTag], got %+v", standaloneApp.Tags)
	}
	if len(standaloneApp.Versions) != 1 || len(standaloneApp.Versions[0].Tags) != 0 {
		t.Fatalf("expected standalone version option empty tags, got %+v", standaloneApp.Versions)
	}

	metaA, ok := svc.ResolveBundle(ctx, storeindex.DefStoreId, "com.example.bundleA")
	if !ok || len(metaA.Tags) != 1 || metaA.Tags[0].Id != prodTagId || len(metaA.BundleTags) != 1 || metaA.BundleTags[0].Id != bundleOnlyTagId {
		t.Fatalf("unexpected ResolveBundle(bundleA): ok=%t meta=%+v", ok, metaA)
	}
	metaB, ok := svc.ResolveBundle(ctx, storeindex.DefStoreId, "com.example.bundleB")
	if !ok || len(metaB.Tags) != 1 || metaB.Tags[0].Id != prodTagId || len(metaB.BundleTags) != 0 {
		t.Fatalf("unexpected ResolveBundle(bundleB): ok=%t meta=%+v", ok, metaB)
	}
	metaS, ok := svc.ResolveBundle(ctx, storeindex.DefStoreId, "com.example.standalone")
	if !ok || len(metaS.Tags) != 1 || metaS.Tags[0].Id != standaloneTagId || len(metaS.BundleTags) != 0 {
		t.Fatalf("unexpected ResolveBundle(standalone): ok=%t meta=%+v", ok, metaS)
	}
}

func TestCatalogRelevanceSortAndCursorPaging(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "packages"), 0o700); err != nil {
		t.Fatal(err)
	}
	s, err := db.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	lib := library.New(s, nil, func(string, error) {}, false)

	idx := storeindex.Index{
		Version: storeindex.FormatVersion,
		Store: storeindex.StoreMeta{
			Id:       storeindex.DefStoreId,
			Name:     storeindex.DefStoreName,
			FilesUrl: "https://example.invalid/releases/download",
		},
		Bundles: []storeindex.Bundle{
			{
				Id: "ru.dzen.vk", Name: "Дзен", DeveloperName: "VK LLC",
				Versions: []storeindex.Version{{
					Version: "1.0", Build: "1", MinOs: "15.0", ReleasedAt: "2026-12-01T00:00:00Z",
					CdHash: strings.Repeat("1", 40),
					File:   storeindex.AssetFile{Path: "2026-12-10-001/dzen.ipa", Size: 10, Sha256: strings.Repeat("a", 64)},
				}},
			},
			{
				Id: "ru.lenta.app", Name: "Лента", DeveloperName: "Lenta", Aliases: []string{"доставка"},
				Versions: []storeindex.Version{{
					Version: "1.0", Build: "1", MinOs: "15.0", ReleasedAt: "2026-12-02T00:00:00Z",
					CdHash: strings.Repeat("2", 40),
					File:   storeindex.AssetFile{Path: "2026-12-10-001/lenta.ipa", Size: 20, Sha256: strings.Repeat("b", 64)},
				}},
			},
			{
				Id: "ru.sovkom.app", Name: "Совкомбанк", DeveloperName: "Sovcom",
				Versions: []storeindex.Version{{
					Version: "1.0", Build: "1", MinOs: "15.0", ReleasedAt: "2026-12-03T00:00:00Z",
					CdHash: strings.Repeat("3", 40),
					File:   storeindex.AssetFile{Path: "2026-12-10-001/sovkom.ipa", Size: 30, Sha256: strings.Repeat("c", 64)},
				}},
			},
			{
				Id: "ru.vk.music", Name: "VK Музыка", DeveloperName: "VK LLC",
				Versions: []storeindex.Version{{
					Version: "1.0", Build: "1", MinOs: "15.0", ReleasedAt: "2026-12-04T00:00:00Z",
					CdHash: strings.Repeat("4", 40),
					File:   storeindex.AssetFile{Path: "2026-12-10-001/vkmusic.ipa", Size: 40, Sha256: strings.Repeat("d", 64)},
				}},
			},
			{
				Id: "ru.vk.client", Name: "ВКонтакте", DeveloperName: "VK LLC",
				Versions: []storeindex.Version{{
					Version: "1.0", Build: "1", MinOs: "15.0", ReleasedAt: "2026-12-05T00:00:00Z",
					CdHash: strings.Repeat("5", 40),
					File:   storeindex.AssetFile{Path: "2026-12-10-001/vk.ipa", Size: 50, Sha256: strings.Repeat("e", 64)},
				}},
			},
		},
	}

	svc, err := New(ctx, Config{
		DataDir: dir,
		Stores: []StoreConfig{{
			Id:    storeindex.DefStoreId,
			Name:  storeindex.DefStoreName,
			Draft: true,
			LocalSnapshot: func(context.Context) (LocalSnapshot, error) {
				return LocalSnapshot{Index: &idx, IconsDir: dir}, nil
			},
		}},
		SyncInterval: -1,
	}, s, lib)
	if err != nil {
		t.Fatal(err)
	}
	defer svc.Close()

	scope := db.Scope{}
	vkCyr, err := svc.Catalog(ctx, scope, "", db.Query{Sort: "relevance", Search: "вк", Page: paging.Page{Limit: 10}})
	if err != nil || vkCyr.Total != 5 {
		t.Fatalf("relevance search 'вк' failed: %+v err=%v", vkCyr, err)
	}
	wantCyr := []string{"ru.vk.client", "ru.vk.music", "ru.sovkom.app", "ru.lenta.app", "ru.dzen.vk"}
	for i, wantId := range wantCyr {
		if vkCyr.Items[i].Id != wantId {
			t.Fatalf("relevance 'вк' pos %d: got %s, want %s (all=%+v)", i, vkCyr.Items[i].Id, wantId, vkCyr.Items)
		}
	}

	vkLat, err := svc.Catalog(ctx, scope, "", db.Query{Sort: "relevance", Search: "vk", Page: paging.Page{Limit: 10}})
	if err != nil || vkLat.Total != 5 {
		t.Fatalf("relevance search 'vk' failed: %+v err=%v", vkLat, err)
	}
	wantLat := []string{"ru.vk.music", "ru.vk.client", "ru.sovkom.app", "ru.lenta.app", "ru.dzen.vk"}
	for i, wantId := range wantLat {
		if vkLat.Items[i].Id != wantId {
			t.Fatalf("relevance 'vk' pos %d: got %s, want %s", i, vkLat.Items[i].Id, wantId)
		}
	}

	// Empty search falls back to name sorting even when sort=relevance is requested.
	emptyPage, err := svc.Catalog(ctx, scope, "", db.Query{Sort: "relevance", Page: paging.Page{Limit: 10}})
	if err != nil || emptyPage.Total != 5 || emptyPage.Items[0].Id != "ru.vk.client" {
		t.Fatalf("expected relevance with empty search to fall back to name sort, got %+v err=%v", emptyPage, err)
	}

	// Forward & backward cursor paging preserves relevance order.
	p1, err := svc.Catalog(ctx, scope, "", db.Query{Sort: "relevance", Search: "вк", Page: paging.Page{Limit: 2}})
	if err != nil || len(p1.Items) != 2 || !p1.Next || p1.Items[0].Id != "ru.vk.client" || p1.Items[1].Id != "ru.vk.music" {
		t.Fatalf("relevance page 1: %+v err=%v", p1, err)
	}
	c1, err := paging.ParseCursor(p1.Items[1].Cursor)
	if err != nil {
		t.Fatal(err)
	}
	p2, err := svc.Catalog(ctx, scope, "", db.Query{Sort: "relevance", Search: "вк", Page: paging.Page{Limit: 2, After: &c1}})
	if err != nil || len(p2.Items) != 2 || !p2.Next || !p2.Previous || p2.Items[0].Id != "ru.sovkom.app" || p2.Items[1].Id != "ru.lenta.app" {
		t.Fatalf("relevance page 2: %+v err=%v", p2, err)
	}
	cBack, err := paging.ParseCursor(p2.Items[0].Cursor)
	if err != nil {
		t.Fatal(err)
	}
	pBack, err := svc.Catalog(ctx, scope, "", db.Query{Sort: "relevance", Search: "вк", Page: paging.Page{Limit: 2, After: &cBack, Back: true}})
	if err != nil || len(pBack.Items) != 2 || pBack.Items[0].Id != "ru.vk.client" || pBack.Items[1].Id != "ru.vk.music" {
		t.Fatalf("relevance back page: %+v err=%v", pBack, err)
	}
}

func TestStoreClientHidesEmptyLocalDraftSource(t *testing.T) {
	dir := t.TempDir()
	ctx := context.Background()
	if err := os.MkdirAll(filepath.Join(dir, "packages"), 0o700); err != nil {
		t.Fatal(err)
	}

	s, err := db.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Close() }()
	lib := library.New(s, nil, func(string, error) {}, false)

	var draftIdx *storeindex.Index
	var draftRev = "empty"

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.NotFound(w, r)
	}))
	defer srv.Close()

	svc, err := New(ctx, Config{
		DataDir: dir,
		Stores: []StoreConfig{
			{
				Id:       storeindex.DefStoreId,
				Name:     storeindex.DefStoreName,
				IndexUrl: srv.URL + "/releases/latest/download/index.v2.zip",
			},
			{
				Id:    "local/draft",
				Name:  "Admin: draft",
				Draft: true,
				LocalSnapshot: func(context.Context) (LocalSnapshot, error) {
					return LocalSnapshot{
						Index:    draftIdx,
						Revision: draftRev,
						SyncedAt: time.Date(2_026, 12, 11, 12, 0, 0, 0, time.UTC),
					}, nil
				},
			},
		},
		HttpClient:   srv.Client(),
		SyncInterval: -1,
	}, s, lib)
	if err != nil {
		t.Fatal(err)
	}
	defer svc.Close()

	stores := svc.Stores(ctx)
	if len(stores.Stores) != 1 || stores.Stores[0].Draft {
		t.Fatalf("expected empty draft source to be hidden, got %+v", stores.Stores)
	}

	idx := storeindex.Index{
		Version: storeindex.FormatVersion,
		Store:   storeindex.StoreMeta{Id: storeindex.DefStoreId, Name: storeindex.DefStoreName},
		Bundles: []storeindex.Bundle{{Id: "com.example.draft", Name: "Draft App"}},
	}
	draftIdx = &idx
	draftRev = "rev-1"

	stores = svc.Stores(ctx)
	if len(stores.Stores) != 2 || !stores.Stores[1].Draft || stores.Stores[1].Id != "local/draft" {
		t.Fatalf("expected active draft source to appear, got %+v", stores.Stores)
	}

	draftIdx = nil
	draftRev = "empty"
	stores = svc.Stores(ctx)
	if len(stores.Stores) != 1 || stores.Stores[0].Draft {
		t.Fatalf("expected published/cleared draft source to disappear, got %+v", stores.Stores)
	}
}

func TestCatalogIgnoresLegacyFieldsOnProductAttachedBundles(t *testing.T) {
	dir := t.TempDir()
	ctx := context.Background()
	if err := os.MkdirAll(filepath.Join(dir, "packages"), 0o700); err != nil {
		t.Fatal(err)
	}

	s, err := db.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Close() }()
	lib := library.New(s, nil, func(string, error) {}, false)

	prodWithCountryId := storeindex.NewProductId()
	prodEmptyCountryId := storeindex.NewProductId()
	idx := storeindex.Index{
		Version:   storeindex.FormatVersion,
		ReleaseId: "2026-12-12-001",
		Store:     storeindex.StoreMeta{Id: storeindex.DefStoreId, Name: storeindex.DefStoreName},
		Categories: []storeindex.Category{
			{Id: "finance", Name: storeindex.LocalizedText{"en": "Finance", "ru": "Финансы"}},
			{Id: "social", Name: storeindex.LocalizedText{"en": "Social", "ru": "Соцсети"}},
		},
		Products: []storeindex.Product{
			{
				Id:         prodWithCountryId,
				Name:       "СберБанк",
				Aliases:    []string{"Сбер"},
				Country:    "ru",
				Categories: []string{"finance"},
			},
			{
				Id:         prodEmptyCountryId,
				Name:       "Без Страны",
				Categories: []string{"finance"},
			},
		},
		Bundles: []storeindex.Bundle{
			{
				Id:            "ru.sberbank.mimic",
				ProductId:     prodWithCountryId,
				Name:          "Sber Mimic",
				DeveloperName: "Legacy Dev",
				AppStoreId:    123_456,
				Country:       "kz",
				Categories:    []string{"social"},
				Aliases:       []string{"LegacyAlias"},
				Versions: []storeindex.Version{{
					Version: "1.0.0", Build: "1", MinOs: "15.0", ReleasedAt: "2026-12-12T00:00:00Z",
					CdHash: strings.Repeat("1", 40),
					File:   storeindex.AssetFile{Path: "2026-12-12-001/sber.ipa", Size: 100, Sha256: strings.Repeat("a", 64)},
				}},
			},
			{
				Id:        "com.example.nocountry",
				ProductId: prodEmptyCountryId,
				Name:      "No Country Bundle",
				Country:   "kz",
				Versions: []storeindex.Version{{
					Version: "1.0.0", Build: "1", MinOs: "15.0", ReleasedAt: "2026-12-12T01:00:00Z",
					CdHash: strings.Repeat("2", 40),
					File:   storeindex.AssetFile{Path: "2026-12-12-001/nc.ipa", Size: 100, Sha256: strings.Repeat("b", 64)},
				}},
			},
		},
	}

	svc, err := New(ctx, Config{
		DataDir: dir,
		Stores: []StoreConfig{{
			Id:    storeindex.DefStoreId,
			Name:  storeindex.DefStoreName,
			Draft: true,
			LocalSnapshot: func(context.Context) (LocalSnapshot, error) {
				return LocalSnapshot{Index: &idx, IconsDir: dir}, nil
			},
		}},
		SyncInterval: -1,
	}, s, lib)
	if err != nil {
		t.Fatal(err)
	}
	defer svc.Close()

	scope := db.Scope{}
	page, err := svc.Catalog(ctx, scope, "", db.Query{Sort: "name", Page: paging.Page{Limit: 10}})
	if err != nil || page.Total != 2 {
		t.Fatalf("expected 2 catalog items, got %+v err=%v", page, err)
	}
	byProduct := make(map[string]wire.StoreCatalogItem, len(page.Items))
	for _, it := range page.Items {
		byProduct[it.ProductId] = it
	}
	sber := byProduct[prodWithCountryId]
	if sber.Country != "ru" {
		t.Fatalf("expected product country 'ru' (not bundle 'kz'), got %q", sber.Country)
	}
	if len(sber.Categories) != 1 || sber.Categories[0].Id != "finance" {
		t.Fatalf("expected only product category 'finance' (not 'social'), got %+v", sber.Categories)
	}
	vers, err := svc.Versions(ctx, scope, wire.StoreVersionsRequest{Ids: []string{sber.Id}})
	if err != nil || len(vers.Apps) != 1 {
		t.Fatalf("Versions failed: %+v err=%v", vers, err)
	}
	if slices.Contains(vers.Apps[0].Aliases, "LegacyAlias") || !slices.Contains(vers.Apps[0].Aliases, "Сбер") {
		t.Fatalf("expected product aliases without legacy bundle alias, got %+v", vers.Apps[0].Aliases)
	}
	noCountry := byProduct[prodEmptyCountryId]
	if noCountry.Country != "" {
		t.Fatalf("expected empty product country not to fall back to bundle 'kz', got %q", noCountry.Country)
	}
	if !slices.Equal(page.Facets.Countries, []string{"ru"}) || !page.Facets.HasNoCountry {
		t.Fatalf("expected facets countries=['ru'] and HasNoCountry=true, got %+v", page.Facets)
	}
	if len(page.Facets.Categories) != 1 || page.Facets.Categories[0].Id != "finance" {
		t.Fatalf("expected only 'finance' category in facets, got %+v", page.Facets.Categories)
	}

	// Legacy bundle alias must not match text search, whereas bundle name / ID / developer / AppStoreId still match.
	legacySearch, err := svc.Catalog(ctx, scope, "", db.Query{Sort: "name", Search: "LegacyAlias", Page: paging.Page{Limit: 10}})
	if err != nil || legacySearch.Total != 0 {
		t.Fatalf("expected legacy bundle alias excluded from search, got %+v err=%v", legacySearch, err)
	}
	for _, q := range []string{"Sber Mimic", "ru.sberbank.mimic", "Legacy Dev", "123456"} {
		res, err := svc.Catalog(ctx, scope, "", db.Query{Sort: "name", Search: q, Page: paging.Page{Limit: 10}})
		if err != nil || res.Total != 1 || res.Items[0].ProductId != prodWithCountryId {
			t.Fatalf("expected bundle search %q to find product, got %+v err=%v", q, res, err)
		}
	}
}

func TestResolveStatsUrl(t *testing.T) {
	cases := []struct {
		name string
		cfg  StoreConfig
		want string
	}{
		{
			name: "github source uses stats branch",
			cfg:  StoreConfig{Id: "hyperion-cs/appleseum-store", IndexUrl: "https://github.com/hyperion-cs/appleseum-store/releases/latest/download/index.v2.zip"},
			want: "https://raw.githubusercontent.com/hyperion-cs/appleseum-store/stats/stats.yaml",
		},
		{
			name: "custom github source uses its own repo",
			cfg:  StoreConfig{Id: "other-org/custom-store", IndexUrl: "https://github.com/other-org/custom-store/releases/latest/download/index.v2.zip"},
			want: "https://raw.githubusercontent.com/other-org/custom-store/stats/stats.yaml",
		},
		{
			name: "explicit StatsUrl overrides default",
			cfg:  StoreConfig{Id: "hyperion-cs/appleseum-store", IndexUrl: "http://127.0.0.1:8080/index.v2.zip", StatsUrl: "http://127.0.0.1:8080/stats.yaml"},
			want: "http://127.0.0.1:8080/stats.yaml",
		},
		{
			name: "local snapshot skips stats",
			cfg:  StoreConfig{Id: "hyperion-cs/appleseum-store", LocalSnapshot: func(context.Context) (LocalSnapshot, error) { return LocalSnapshot{}, nil }},
			want: "",
		},
		{
			name: "non-github index url without StatsUrl skips stats",
			cfg:  StoreConfig{Id: "hyperion-cs/appleseum-store", IndexUrl: "http://127.0.0.1:9000/index.v2.zip"},
			want: "",
		},
	}
	for _, tc := range cases {
		if got := resolveStatsUrl(tc.cfg); got != tc.want {
			t.Fatalf("%s: got %q, want %q", tc.name, got, tc.want)
		}
	}
}

func TestStorePopularitySortStatsCacheAndResilience(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "packages"), 0o700); err != nil {
		t.Fatal(err)
	}
	s, err := db.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	lib := library.New(s, nil, func(string, error) {}, false)

	prodMultiId := "11111111-1111-4111-8111-111111111111"
	idx := storeindex.Index{
		Version: storeindex.FormatVersion,
		Store: storeindex.StoreMeta{
			Id:       storeindex.DefStoreId,
			Name:     storeindex.DefStoreName,
			FilesUrl: "https://example.invalid/files",
		},
		ReleaseId: "2026-12-12-001",
		Products: []storeindex.Product{{
			Id:   prodMultiId,
			Name: "Alpha Product",
		}},
		Bundles: []storeindex.Bundle{
			{
				Id:        "com.alpha.main",
				ProductId: prodMultiId,
				Name:      "Alpha Main",
				Versions: []storeindex.Version{
					{Version: "2.0", Build: "2", MinOs: "15.0", CdHash: strings.Repeat("1", 40), File: storeindex.AssetFile{Path: "2026-12-12-001/a2.ipa", Size: 100, Sha256: strings.Repeat("a", 64)}},
					{Version: "1.0", Build: "1", MinOs: "15.0", CdHash: strings.Repeat("2", 40), File: storeindex.AssetFile{Path: "2026-12-12-001/a1.ipa", Size: 100, Sha256: strings.Repeat("b", 64)}},
				},
			},
			{
				Id:        "com.alpha.alt",
				ProductId: prodMultiId,
				Name:      "Alpha Alt",
				Versions: []storeindex.Version{
					{Version: "1.0", Build: "1", MinOs: "15.0", CdHash: strings.Repeat("3", 40), File: storeindex.AssetFile{Path: "2026-12-12-001/alt.ipa", Size: 100, Sha256: strings.Repeat("c", 64)}},
				},
			},
			{
				Id:      "com.top.single",
				Name:    "Beta Top",
				Aliases: []string{"findme"},
				Versions: []storeindex.Version{
					{Version: "1.0", Build: "1", MinOs: "15.0", CdHash: strings.Repeat("4", 40), File: storeindex.AssetFile{Path: "2026-12-12-001/top.ipa", Size: 100, Sha256: strings.Repeat("d", 64)}},
				},
			},
			{
				Id:      "com.tie.first",
				Name:    "Gamma Tie",
				Aliases: []string{"findme"},
				Versions: []storeindex.Version{
					{Version: "1.0", Build: "1", MinOs: "15.0", CdHash: strings.Repeat("5", 40), File: storeindex.AssetFile{Path: "2026-12-12-001/g1.ipa", Size: 100, Sha256: strings.Repeat("e", 64)}},
				},
			},
			{
				Id:      "com.tie.second",
				Name:    "Delta Tie",
				Aliases: []string{"findme"},
				Versions: []storeindex.Version{
					{Version: "1.0", Build: "1", MinOs: "15.0", CdHash: strings.Repeat("6", 40), File: storeindex.AssetFile{Path: "2026-12-12-001/d1.ipa", Size: 100, Sha256: strings.Repeat("f", 64)}},
				},
			},
		},
	}
	indexZip, _, err := storeindex.BuildIndexZip(idx)
	if err != nil {
		t.Fatal(err)
	}

	var statsMode atomic.Int32
	var statsHits atomic.Int32
	var lastIfNoneMatch atomic.Value
	lastIfNoneMatch.Store("")

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/releases/latest/download/index.v2.zip":
			_, _ = w.Write(indexZip)
		case "/stats.yaml":
			statsHits.Add(1)
			lastIfNoneMatch.Store(r.Header.Get("If-None-Match"))
			switch statsMode.Load() {
			case 0:
				w.Header().Set("ETag", `"etag-1"`)
				// Alpha Product has 120 + 80 = 200 (not double-counted across 2 versions of com.alpha.main).
				_, _ = w.Write([]byte("version: 1\ngeneratedAt: \"2026-12-12T03:17:00Z\"\nbundles:\n  com.top.single:\n    total: 350\n  com.alpha.main:\n    total: 120\n  com.alpha.alt:\n    total: 80\n"))
			case 1:
				if r.Header.Get("If-None-Match") == `"etag-1"` {
					w.WriteHeader(http.StatusNotModified)
					return
				}
				w.WriteHeader(http.StatusInternalServerError)
			case 2:
				w.Header().Set("ETag", `"etag-2"`)
				_, _ = w.Write([]byte("version: 1\ngeneratedAt: \"2026-12-12T04:17:00Z\"\nbundles:\n  com.tie.first:\n    total: 900\n"))
			case 3:
				http.NotFound(w, r)
			}
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	now := time.Unix(1_797_069_600, 0).UTC()
	svc, err := New(ctx, Config{
		DataDir: dir,
		Stores: []StoreConfig{{
			Id:       storeindex.DefStoreId,
			Name:     storeindex.DefStoreName,
			IndexUrl: srv.URL + "/releases/latest/download/index.v2.zip",
			StatsUrl: srv.URL + "/stats.yaml",
		}},
		HttpClient:   srv.Client(),
		Now:          func() time.Time { return now },
		SyncInterval: -1,
	}, s, lib)
	if err != nil {
		t.Fatal(err)
	}
	defer svc.Close()

	if info, err := svc.Refresh(ctx, storeindex.DefStoreId); err != nil || info.Error != "" {
		t.Fatalf("Refresh failed: info=%+v err=%v", info, err)
	}

	scope := db.Scope{}
	page, err := svc.Catalog(ctx, scope, "", db.Query{Sort: "", Page: paging.Page{Limit: 10}})
	if err != nil || page.Total != 4 {
		t.Fatalf("default popularity catalog failed: %+v err=%v", page, err)
	}
	wantOrder := []string{"com.top.single", "product:" + prodMultiId, "com.tie.second", "com.tie.first"}
	for i, wantId := range wantOrder {
		if page.Items[i].Id != wantId {
			t.Fatalf("popularity pos %d: got %s, want %s", i, page.Items[i].Id, wantId)
		}
	}

	// Cursor paging forward & backward preserves popularity order across zero-download ties.
	p1, err := svc.Catalog(ctx, scope, "", db.Query{Sort: "popularity", Page: paging.Page{Limit: 2}})
	if err != nil || len(p1.Items) != 2 || !p1.Next || p1.Items[0].Id != "com.top.single" || p1.Items[1].Id != "product:"+prodMultiId {
		t.Fatalf("popularity page 1 failed: %+v err=%v", p1, err)
	}
	c1, err := paging.ParseCursor(p1.Items[1].Cursor)
	if err != nil {
		t.Fatal(err)
	}
	p2, err := svc.Catalog(ctx, scope, "", db.Query{Sort: "popularity", Page: paging.Page{Limit: 2, After: &c1}})
	if err != nil || len(p2.Items) != 2 || p2.Items[0].Id != "com.tie.second" || p2.Items[1].Id != "com.tie.first" {
		t.Fatalf("popularity page 2 failed: %+v err=%v", p2, err)
	}
	cBack, err := paging.ParseCursor(p2.Items[0].Cursor)
	if err != nil {
		t.Fatal(err)
	}
	pBack, err := svc.Catalog(ctx, scope, "", db.Query{Sort: "popularity", Page: paging.Page{Limit: 2, After: &cBack, Back: true}})
	if err != nil || len(pBack.Items) != 2 || pBack.Items[0].Id != "com.top.single" || pBack.Items[1].Id != "product:"+prodMultiId {
		t.Fatalf("popularity back page failed: %+v err=%v", pBack, err)
	}

	// Relevance tie-breaker prefers popularity, then alphabetical.
	relPage, err := svc.Catalog(ctx, scope, "", db.Query{Sort: "relevance", Search: "findme", Page: paging.Page{Limit: 10}})
	if err != nil || len(relPage.Items) != 3 {
		t.Fatalf("relevance search failed: %+v err=%v", relPage, err)
	}
	wantRel := []string{"com.top.single", "com.tie.second", "com.tie.first"}
	for i, wantId := range wantRel {
		if relPage.Items[i].Id != wantId {
			t.Fatalf("relevance tie pos %d: got %s, want %s", i, relPage.Items[i].Id, wantId)
		}
	}

	// Versions returns summed product downloads and omits zero downloads.
	verRes, err := svc.Versions(ctx, scope, wire.StoreVersionsRequest{Ids: []string{"product:" + prodMultiId, "com.tie.first"}})
	if err != nil || len(verRes.Apps) != 2 {
		t.Fatalf("Versions failed: %+v err=%v", verRes, err)
	}
	if verRes.Apps[0].Downloads != 200 || verRes.Apps[1].Downloads != 0 {
		t.Fatalf("unexpected Downloads in Versions: prod=%d zero=%d", verRes.Apps[0].Downloads, verRes.Apps[1].Downloads)
	}

	// Disk persistence across restart loads cached stats immediately without hitting network.
	svc2, err := New(ctx, Config{
		DataDir: dir,
		Stores: []StoreConfig{{
			Id:       storeindex.DefStoreId,
			Name:     storeindex.DefStoreName,
			IndexUrl: srv.URL + "/releases/latest/download/index.v2.zip",
			StatsUrl: srv.URL + "/stats.yaml",
		}},
		HttpClient:   srv.Client(),
		Now:          func() time.Time { return now },
		SyncInterval: -1,
	}, s, lib)
	if err != nil {
		t.Fatal(err)
	}
	defer svc2.Close()

	hitsBefore := statsHits.Load()
	diskPage, err := svc2.Catalog(ctx, scope, "", db.Query{Sort: "popularity", Page: paging.Page{Limit: 10}})
	if err != nil || diskPage.Items[0].Id != "com.top.single" || statsHits.Load() != hitsBefore {
		t.Fatalf("expected disk cache popularity without network hit, got %+v hits=%d->%d err=%v", diskPage, hitsBefore, statsHits.Load(), err)
	}

	// Hourly TTL triggers conditional request with ETag -> 304 Not Modified preserves cache.
	statsMode.Store(1)
	now = now.Add(statsSyncTtl + time.Second)
	entry2, err := svc2.resolveEntry(storeindex.DefStoreId)
	if err != nil {
		t.Fatal(err)
	}
	if err := svc2.syncEntry(ctx, entry2, false, false); err != nil {
		t.Fatal(err)
	}
	if lastIfNoneMatch.Load() != `"etag-1"` {
		t.Fatalf("expected If-None-Match \"etag-1\", got %q", lastIfNoneMatch.Load())
	}

	// Updated stats after another hour re-ranks catalog.
	statsMode.Store(2)
	now = now.Add(statsSyncTtl + time.Second)
	if err := svc2.syncEntry(ctx, entry2, false, false); err != nil {
		t.Fatal(err)
	}
	updatedPage, err := svc2.Catalog(ctx, scope, "", db.Query{Sort: "popularity", Page: paging.Page{Limit: 10}})
	if err != nil || updatedPage.Items[0].Id != "com.tie.first" {
		t.Fatalf("expected com.tie.first first after stats update, got %+v err=%v", updatedPage, err)
	}

	// Missing stats.yaml on disk clears stale StatsEtag/StatsSyncedAt so reload recovers without 304 lock-out.
	if err := os.Remove(filepath.Join(dir, "stores", "hyperion-cs__appleseum-store", statsCacheFilename)); err != nil {
		t.Fatal(err)
	}
	svc3, err := New(ctx, Config{
		DataDir: dir,
		Stores: []StoreConfig{{
			Id:       storeindex.DefStoreId,
			Name:     storeindex.DefStoreName,
			IndexUrl: srv.URL + "/releases/latest/download/index.v2.zip",
			StatsUrl: srv.URL + "/stats.yaml",
		}},
		HttpClient:   srv.Client(),
		Now:          func() time.Time { return now },
		SyncInterval: -1,
	}, s, lib)
	if err != nil {
		t.Fatal(err)
	}
	entry3, err := svc3.resolveEntry(storeindex.DefStoreId)
	if err != nil {
		svc3.Close()
		t.Fatal(err)
	}
	if err := svc3.syncEntry(ctx, entry3, false, false); err != nil {
		svc3.Close()
		t.Fatal(err)
	}
	if lastIfNoneMatch.Load() != "" {
		svc3.Close()
		t.Fatalf("expected empty If-None-Match when stats.yaml missing on disk, got %q", lastIfNoneMatch.Load())
	}
	recoveredPage, err := svc3.Catalog(ctx, scope, "", db.Query{Sort: "popularity", Page: paging.Page{Limit: 10}})
	svc3.Close()
	if err != nil || recoveredPage.Items[0].Id != "com.tie.first" {
		t.Fatalf("expected com.tie.first first after missing stats.yaml recovery, got %+v err=%v", recoveredPage, err)
	}

	// 404 on stats.yaml clears cached stats and falls back cleanly to alphabetical without error.
	statsMode.Store(3)
	now = now.Add(statsSyncTtl + time.Second)
	if err := svc2.syncEntry(ctx, entry2, false, false); err != nil {
		t.Fatal(err)
	}
	fallbackPage, err := svc2.Catalog(ctx, scope, "", db.Query{Sort: "popularity", Page: paging.Page{Limit: 10}})
	if err != nil || fallbackPage.Items[0].Id != "product:"+prodMultiId {
		t.Fatalf("expected alphabetical fallback ('Alpha Product' first) after 404, got %+v err=%v", fallbackPage, err)
	}
}

func TestStorePublishedAtAggregationSortingAndCursorPaging(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "packages"), 0o700); err != nil {
		t.Fatal(err)
	}
	s, err := db.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	lib := library.New(s, nil, func(string, error) {}, false)

	prodId := "22222222-2222-4222-8222-222222222222"
	idx := storeindex.Index{
		Version:   storeindex.FormatVersion,
		Store:     storeindex.StoreMeta{Id: storeindex.DefStoreId, Name: storeindex.DefStoreName, FilesUrl: "https://example.invalid/files"},
		ReleaseId: "2026-12-12-003",
		Products: []storeindex.Product{{
			Id:   prodId,
			Name: "Merged Product",
		}},
		Bundles: []storeindex.Bundle{
			{
				Id:        "com.prod.older",
				ProductId: prodId,
				Name:      "Prod Older",
				Versions: []storeindex.Version{
					{Version: "2.0", Build: "2", MinOs: "15.0", PublishedAt: "2026-12-12T10:00:00Z", CdHash: strings.Repeat("1", 40), File: storeindex.AssetFile{Path: "2026-12-12-001/p1.ipa", Size: 100, Sha256: strings.Repeat("a", 64)}},
				},
			},
			{
				Id:        "com.prod.newer",
				ProductId: prodId,
				Name:      "Prod Newer",
				Versions: []storeindex.Version{
					// Different bundle in the same product has a newer PublishedAt on the same day.
					{Version: "1.0", Build: "1", MinOs: "15.0", PublishedAt: "2026-12-12T20:00:00Z", CdHash: strings.Repeat("2", 40), File: storeindex.AssetFile{Path: "2026-12-12-003/p2.ipa", Size: 100, Sha256: strings.Repeat("b", 64)}},
				},
			},
			{
				Id:   "com.tie.alpha",
				Name: "Alpha Tie",
				Versions: []storeindex.Version{
					{Version: "1.0", Build: "1", MinOs: "15.0", PublishedAt: "2026-12-12T15:00:00Z", CdHash: strings.Repeat("3", 40), File: storeindex.AssetFile{Path: "2026-12-12-002/ta.ipa", Size: 100, Sha256: strings.Repeat("c", 64)}},
				},
			},
			{
				Id:   "com.tie.beta",
				Name: "Beta Tie",
				Versions: []storeindex.Version{
					{Version: "1.0", Build: "1", MinOs: "15.0", PublishedAt: "2026-12-12T15:00:00Z", CdHash: strings.Repeat("4", 40), File: storeindex.AssetFile{Path: "2026-12-12-002/tb.ipa", Size: 100, Sha256: strings.Repeat("d", 64)}},
				},
			},
			{
				Id:   "com.no.published",
				Name: "Legacy Unstamped",
				Versions: []storeindex.Version{
					{Version: "1.0", Build: "1", MinOs: "15.0", CdHash: strings.Repeat("5", 40), File: storeindex.AssetFile{Path: "2026-12-10-001/old.ipa", Size: 100, Sha256: strings.Repeat("e", 64)}},
				},
			},
		},
	}
	indexZip, _, err := storeindex.BuildIndexZip(idx)
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/releases/latest/download/index.v2.zip":
			_, _ = w.Write(indexZip)
		case "/stats.yaml":
			// Give Beta Tie higher downloads so tie-breaking puts Beta Tie before Alpha Tie.
			_, _ = w.Write([]byte("version: 1\ngeneratedAt: \"2026-12-12T20:05:00Z\"\nbundles:\n  com.tie.beta:\n    total: 500\n  com.tie.alpha:\n    total: 50\n"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	now := time.Unix(1_797_090_000, 0).UTC()
	svc, err := New(ctx, Config{
		DataDir: dir,
		Stores: []StoreConfig{{
			Id:       storeindex.DefStoreId,
			Name:     storeindex.DefStoreName,
			IndexUrl: srv.URL + "/releases/latest/download/index.v2.zip",
			StatsUrl: srv.URL + "/stats.yaml",
		}},
		HttpClient:   srv.Client(),
		Now:          func() time.Time { return now },
		SyncInterval: -1,
	}, s, lib)
	if err != nil {
		t.Fatal(err)
	}
	defer svc.Close()

	if info, err := svc.Refresh(ctx, storeindex.DefStoreId); err != nil || info.Error != "" {
		t.Fatalf("Refresh failed: info=%+v err=%v", info, err)
	}
	scope := db.Scope{}

	descPage, err := svc.Catalog(ctx, scope, "", db.Query{Sort: "publishedAt", Desc: true, Page: paging.Page{Limit: 10}})
	if err != nil || len(descPage.Items) != 4 {
		t.Fatalf("publishedAt desc failed: %+v err=%v", descPage, err)
	}
	if descPage.Items[0].Id != "product:"+prodId || descPage.Items[0].PublishedAt != "2026-12-12T20:00:00Z" {
		t.Fatalf("expected merged product max PublishedAt first in desc, got %+v", descPage.Items[0])
	}
	wantDesc := []string{"product:" + prodId, "com.tie.beta", "com.tie.alpha", "com.no.published"}
	for i, wantId := range wantDesc {
		if descPage.Items[i].Id != wantId {
			t.Fatalf("desc pos %d: got %s, want %s", i, descPage.Items[i].Id, wantId)
		}
	}

	// Ascending still keeps empty PublishedAt at the bottom and breaks ties by downloads desc.
	ascPage, err := svc.Catalog(ctx, scope, "", db.Query{Sort: "publishedAt", Desc: false, Page: paging.Page{Limit: 10}})
	if err != nil || len(ascPage.Items) != 4 {
		t.Fatalf("publishedAt asc failed: %+v err=%v", ascPage, err)
	}
	wantAsc := []string{"com.tie.beta", "com.tie.alpha", "product:" + prodId, "com.no.published"}
	for i, wantId := range wantAsc {
		if ascPage.Items[i].Id != wantId {
			t.Fatalf("asc pos %d: got %s, want %s", i, ascPage.Items[i].Id, wantId)
		}
	}

	// Cursor paging forward & backward keeps exact publishedAt ordering.
	p1, err := svc.Catalog(ctx, scope, "", db.Query{Sort: "publishedAt", Desc: true, Page: paging.Page{Limit: 2}})
	if err != nil || len(p1.Items) != 2 || !p1.Next || p1.Items[0].Id != "product:"+prodId || p1.Items[1].Id != "com.tie.beta" {
		t.Fatalf("publishedAt desc page 1 failed: %+v err=%v", p1, err)
	}
	c1, err := paging.ParseCursor(p1.Items[1].Cursor)
	if err != nil {
		t.Fatal(err)
	}
	p2, err := svc.Catalog(ctx, scope, "", db.Query{Sort: "publishedAt", Desc: true, Page: paging.Page{Limit: 2, After: &c1}})
	if err != nil || len(p2.Items) != 2 || p2.Items[0].Id != "com.tie.alpha" || p2.Items[1].Id != "com.no.published" {
		t.Fatalf("publishedAt desc page 2 failed: %+v err=%v", p2, err)
	}
	cBack, err := paging.ParseCursor(p2.Items[0].Cursor)
	if err != nil {
		t.Fatal(err)
	}
	pBack, err := svc.Catalog(ctx, scope, "", db.Query{Sort: "publishedAt", Desc: true, Page: paging.Page{Limit: 2, After: &cBack, Back: true}})
	if err != nil || len(pBack.Items) != 2 || pBack.Items[0].Id != "product:"+prodId || pBack.Items[1].Id != "com.tie.beta" {
		t.Fatalf("publishedAt desc back page failed: %+v err=%v", pBack, err)
	}
}
