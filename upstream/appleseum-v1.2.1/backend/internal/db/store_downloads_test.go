package db

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"appleseum/backend/internal/fault"
	"appleseum/backend/internal/paging"
	"appleseum/backend/internal/searchnorm"
	"appleseum/backend/internal/wire"
	"github.com/hyperion-cs/appleseum/applekit/ipa"
)

func TestStoreDownloadLifecycleAndSourceDetails(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()
	if _, err := s.conn.Exec("INSERT INTO sessions(id,scope,csrf) VALUES('local','local','fixture')"); err != nil {
		t.Fatal(err)
	}
	scope := Scope{}
	id := NewId()
	cdHash := "0123456789abcdef0123456789abcdef01234567"
	item := StoreDownloadInput{
		Id:         id,
		StoreId:    "hyperion-cs/appleseum-store",
		Name:       "РСХБ",
		Bundle:     "ru.rshb.dbo",
		Version:    "22.10.2",
		Build:      "22.10.2",
		MinOs:      "12.0",
		ReleasedAt: "2022-11-08T08:03:06Z",
		CdHash:     cdHash,
		Url:        "https://example.com/rshb.ipa",
		Sha256:     "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
		AppId:      1_117_817_509,
		Size:       100,
	}
	enqueued, err := s.EnqueueStoreDownloads(ctx, scope, "local", []StoreDownloadInput{item})
	if err != nil || enqueued != 1 {
		t.Fatalf("enqueue store download: enqueued=%d err=%v", enqueued, err)
	}
	// Duplicate active store job is deduplicated.
	dupItem := item
	dupItem.Id = NewId()
	if dup, err := s.EnqueueStoreDownloads(ctx, scope, "local", []StoreDownloadInput{dupItem}); err != nil || dup != 0 {
		t.Fatalf("expected active dedup: dup=%d err=%v", dup, err)
	}
	// App Store session queue must ignore store jobs.
	if queued, err := s.Queued(ctx, "local"); err != nil || queued {
		t.Fatalf("apple Queued saw store job: queued=%v err=%v", queued, err)
	}
	if queued, err := s.HasQueuedStoreDownloads(ctx); err != nil || !queued {
		t.Fatalf("HasQueuedStoreDownloads: queued=%v err=%v", queued, err)
	}
	job, ok, err := s.ClaimStoreDownload(ctx)
	if err != nil || !ok || job.Id != id || job.CdHash != cdHash || job.Url != item.Url {
		t.Fatalf("ClaimStoreDownload: ok=%v job=%+v err=%v", ok, job, err)
	}
	// Fail then requeue via Retry (without Apple sign-in).
	if err := s.FinishDownload(ctx, id, wire.Failed, fault.DownloadFailed); err != nil {
		t.Fatal(err)
	}
	appCount, storeCount, err := s.RequeueFailedDownloads(ctx, scope, "local", false, []string{id})
	if err != nil || appCount != 0 || storeCount != 1 {
		t.Fatalf("RequeueFailedDownloads: app=%d store=%d err=%v", appCount, storeCount, err)
	}
	job, ok, err = s.ClaimStoreDownload(ctx)
	if err != nil || !ok {
		t.Fatalf("re-claim after retry: ok=%v err=%v", ok, err)
	}
	partial := filepath.Join(s.Directory(), "packages", id+".partial")
	if err := os.WriteFile(partial, []byte("ipa-bytes"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := s.PublishStoreDownload(ctx, scope, partial, ipa.Metadata{
		Bundle:         "ru.rshb.dbo",
		Name:           "РСХБ",
		DisplayVersion: "22.10.2",
		Version:        "22.10.2",
		MinimumOs:      "12.0",
	}, job, 9, "", false); err != nil {
		t.Fatalf("PublishStoreDownload: %v", err)
	}
	detail, err := s.PackageDetailRecord(ctx, scope, id)
	if err != nil || detail.Source != wire.PackageSourceStore || detail.SourceStore != "hyperion-cs/appleseum-store" || detail.ReleasedAt != item.ReleasedAt {
		t.Fatalf("PackageDetailRecord: %+v err=%v", detail, err)
	}
	snap, err := s.StoreLibrarySnapshot(ctx, scope)
	if err != nil || len(snap) != 1 || snap[0].Bundle != "ru.rshb.dbo" || snap[0].CdHash != cdHash {
		t.Fatalf("StoreLibrarySnapshot: %+v err=%v", snap, err)
	}
	// Ready package prevents enqueueing the same version again.
	again := item
	again.Id = NewId()
	if enq, err := s.EnqueueStoreDownloads(ctx, scope, "local", []StoreDownloadInput{again}); err != nil || enq != 0 {
		t.Fatalf("expected ready dedup: enq=%d err=%v", enq, err)
	}
}

func TestStoreProjectionGroupingSearchFallbackAndIsolation(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()
	if _, err := s.conn.Exec("INSERT INTO sessions(id,scope,csrf) VALUES('local','local','fixture')"); err != nil {
		t.Fatal(err)
	}
	scope := Scope{}

	publishStorePkg := func(storeId, bundle, name, version, releasedAt string, appId int64) string {
		t.Helper()
		id := NewId()
		in := StoreDownloadInput{
			Id:         id,
			StoreId:    storeId,
			Name:       name,
			Bundle:     bundle,
			Version:    version,
			Build:      version,
			MinOs:      "15.0",
			ReleasedAt: releasedAt,
			CdHash:     (strings.ReplaceAll(id, "-", "") + "00000000")[:40],
			Url:        "https://example.com/" + id + ".ipa",
			Sha256:     "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb",
			AppId:      appId,
			Size:       128,
		}
		if _, err := s.EnqueueStoreDownloads(ctx, scope, "local", []StoreDownloadInput{in}); err != nil {
			t.Fatal(err)
		}
		job, ok, err := s.ClaimStoreDownload(ctx)
		if err != nil || !ok || job.Id != id {
			t.Fatalf("ClaimStoreDownload(%s): ok=%v job=%+v err=%v", id, ok, job, err)
		}
		partial := filepath.Join(s.Directory(), "packages", id+".partial")
		if err := os.WriteFile(partial, []byte("ipa-data"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := s.PublishStoreDownload(ctx, scope, partial, ipa.Metadata{
			Bundle:         bundle,
			Name:           name,
			DisplayVersion: version,
			Version:        version,
			MinimumOs:      "15.0",
		}, job, 8, "", false); err != nil {
			t.Fatal(err)
		}
		return id
	}

	origId := publishStorePkg("org/repo", "ru.rshb.dbo", "РСХБ Оригинал", "1.0", "2025-01-01T00:00:00Z", 101)
	mimicId := publishStorePkg("org/repo", "ru.rshb.mimic", "Учет финансов", "2.0", "2026-01-01T00:00:00Z", 102)
	draftId := publishStorePkg("local/draft", "com.draft.shared", "Draft Mimic", "1.0", "2026-02-01T00:00:00Z", 103)

	// App Store package with overlapping bundle ID must remain completely isolated from store_index_bundles.
	appStoreId := NewId()
	partialAs := filepath.Join(s.Directory(), "packages", appStoreId+".partial")
	if err := os.WriteFile(partialAs, []byte("as-ipa"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := s.BeginImport(ctx, Import{Id: appStoreId, SessionId: "local", Name: "AppStore RSHB", AppId: 201}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.conn.Exec("UPDATE packages SET source='appstore' WHERE id=?", appStoreId); err != nil {
		t.Fatal(err)
	}
	if err := s.PublishDownload(ctx, scope, appStoreId, partialAs, ipa.Metadata{
		Bundle:         "ru.rshb.dbo",
		Name:           "AppStore RSHB",
		DisplayVersion: "1.0",
		Version:        "1.0",
		MinimumOs:      "15.0",
	}, 6, "1", "", "", false); err != nil {
		t.Fatal(err)
	}

	// Project two RSHB bundles into one product + one fallback bundle in org/repo (not local/draft).
	s.SetDefaultStore("org/repo")
	docRshb := searchnorm.PrepareDoc("Россельхозбанк", "РСХБ", "RSHB")
	docShared := searchnorm.PrepareDoc("Общий Продукт", "супер алиас")
	normRshb, compactRshb := docRshb.IndexNorm(), docRshb.IndexCompact()
	normShared, compactShared := docShared.IndexNorm(), docShared.IndexCompact()
	if err := s.ReplaceStoreProjection(ctx, "org/repo", []StoreBundleProjection{
		{
			BundleId:      "ru.rshb.dbo",
			ProductId:     "prod-rshb",
			DisplayName:   "Россельхозбанк",
			SearchNorm:    normRshb,
			SearchCompact: compactRshb,
		},
		{
			BundleId:      "ru.rshb.mimic",
			ProductId:     "prod-rshb",
			DisplayName:   "Россельхозбанк",
			SearchNorm:    normRshb,
			SearchCompact: compactRshb,
		},
		{
			BundleId:      "com.draft.shared",
			ProductId:     "prod-shared",
			DisplayName:   "Общий Продукт",
			SearchNorm:    normShared,
			SearchCompact: compactShared,
		},
	}); err != nil {
		t.Fatal(err)
	}

	// Library groups the two store packages under sp:prod-rshb; AppStore package stays separate; draft falls back to org/repo.
	libPage, err := s.Library(ctx, scope, Query{Sort: "name", Page: paging.Page{Limit: 10}})
	if err != nil {
		t.Fatal(err)
	}
	if libPage.Total != 3 {
		t.Fatalf("expected 3 library groups (1 store product + 1 fallback store product + 1 appstore), got %d: %+v", libPage.Total, libPage.Items)
	}
	byId := map[string]wire.LibraryItem{}
	for _, it := range libPage.Items {
		byId[it.Id] = it
	}
	if rshb, ok := byId[mimicId]; !ok || rshb.ProductId != "prod-rshb" || rshb.Name != "Россельхозбанк" || rshb.VersionCount != 2 {
		t.Fatalf("expected grouped store product head on mimicId=%s, got %+v", mimicId, libPage.Items)
	}
	if asItem, ok := byId[appStoreId]; !ok || asItem.ProductId != "" || asItem.Name != "AppStore RSHB" || asItem.VersionCount != 1 {
		t.Fatalf("expected appstore item unaffected by store projection, got %+v", byId[appStoreId])
	}
	if draftItem, ok := byId[draftId]; !ok || draftItem.ProductId != "prod-shared" || draftItem.Name != "Общий Продукт" {
		t.Fatalf("expected draft store item to fall back to default store projection, got %+v", byId[draftId])
	}

	// PackageVersions and LibraryVersionGroups return both versions regardless of which member ID is passed.
	vers, err := s.PackageVersions(ctx, scope, false, origId)
	if err != nil || len(vers) != 2 {
		t.Fatalf("PackageVersions(%s): %+v err=%v", origId, vers, err)
	}
	groups, err := s.LibraryVersionGroups(ctx, scope, false, []string{origId})
	if err != nil || len(groups) != 1 || groups[0].Id != origId || groups[0].ProductId != "prod-rshb" || len(groups[0].Versions) != 2 {
		t.Fatalf("LibraryVersionGroups: %+v err=%v", groups, err)
	}

	// Grouped selection and raw selection support product/alias search; AppStore item does not match "россельхоз".
	groupedSel, err := s.LibraryGroupedSelection(ctx, scope, wire.Selection{Filter: &wire.Filter{Query: "рсхб"}}, false)
	if err != nil || len(groupedSel) != 1 || groupedSel[0].VersionCount != 2 {
		t.Fatalf("LibraryGroupedSelection by product alias failed: %+v err=%v", groupedSel, err)
	}
	sel, err := s.LibrarySelection(ctx, scope, wire.Selection{Filter: &wire.Filter{Query: "россельхоз"}}, false)
	if err != nil || len(sel) != 2 {
		t.Fatalf("expected 2 store packages matching product name (excluding appstore), got %d: %+v err=%v", len(sel), sel, err)
	}
	translitSel, err := s.LibraryGroupedSelection(ctx, scope, wire.Selection{Filter: &wire.Filter{Query: "rosselhozbank"}}, false)
	if err != nil || len(translitSel) != 1 || translitSel[0].VersionCount != 2 {
		t.Fatalf("LibraryGroupedSelection by transliterated product name failed: %+v err=%v", translitSel, err)
	}
	ruFromLatinAlias, err := s.LibraryGroupedSelection(ctx, scope, wire.Selection{Filter: &wire.Filter{Query: "super"}}, false)
	if err != nil || len(ruFromLatinAlias) != 1 {
		t.Fatalf("LibraryGroupedSelection by transliterated query for Cyrillic alias failed: %+v err=%v", ruFromLatinAlias, err)
	}

	// Create share on mimicId and verify SharePackages + Shares search by product alias.
	shareId := NewId()
	if err := s.CreateShare(ctx, NewShare{
		Id:        shareId,
		SessionId: "local",
		Owner:     "local-user",
		Name:      "Local",
		Packages:  []string{mimicId},
		Limit:     8,
	}); err != nil {
		t.Fatal(err)
	}
	sharePkgs, err := s.SharePackages(ctx, []string{shareId})
	if err != nil || len(sharePkgs[shareId]) != 1 || sharePkgs[shareId][0].Bundle != "ru.rshb.mimic" || sharePkgs[shareId][0].SourceStore != "org/repo" {
		t.Fatalf("SharePackages: %+v err=%v", sharePkgs, err)
	}
	sharesPage, err := s.Shares(ctx, scope, Query{Search: "рсхб", Sort: "createdAt", Desc: true, Page: paging.Page{Limit: 10}})
	if err != nil || sharesPage.Total != 1 || sharesPage.Items[0].Id != shareId {
		t.Fatalf("Shares search by product alias failed: %+v err=%v", sharesPage, err)
	}

	// Pruning inactive stores removes their projection rows and disbands product groups.
	if err := s.PruneStoreProjections(ctx, []string{"other/repo"}); err != nil {
		t.Fatal(err)
	}
	afterPrune, err := s.Library(ctx, scope, Query{Sort: "name", Page: paging.Page{Limit: 10}})
	if err != nil || afterPrune.Total != 3 {
		t.Fatalf("expected 3 rows after pruning org/repo projection (mimic split from dbo, dbo rows share bundle key), got total=%d err=%v", afterPrune.Total, err)
	}
	for _, it := range afterPrune.Items {
		if it.ProductId != "" {
			t.Fatalf("expected empty ProductId after pruning projection, got %+v", it)
		}
	}
}

func TestLegacyStoreSortPreferencesNormalized(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()
	sessionId := NewId()
	if _, err := s.conn.ExecContext(ctx, `INSERT INTO sessions(id,scope,csrf) VALUES(?,'local','fixture')`, sessionId); err != nil {
		t.Fatal(err)
	}
	if _, err := s.conn.ExecContext(ctx, `INSERT INTO table_preferences(session_id,resource,sort,direction,delisted,mine,revision) VALUES(?,?,?,?,0,1,1)`, sessionId, string(wire.StoreTable), "status", "desc"); err != nil {
		t.Fatal(err)
	}
	tables, err := s.Tables(ctx, sessionId)
	if err != nil {
		t.Fatal(err)
	}
	if tables.Store.Value.Sort != "name" || tables.Store.Value.Direction != wire.Ascending {
		t.Fatalf("expected invalid store sort preference normalized to name/asc, got %+v", tables.Store.Value)
	}
}

func TestPublishStoreDownloadRespectsPublicIsolation(t *testing.T) {
	const (
		bundle  = "com.example.yaqin"
		cdHash  = "1111111111111111111111111111111111111111"
		version = "1.0.0"
		build   = "10"
	)
	s := testStore(t)
	ctx := context.Background()
	for _, sid := range []string{"sess-a", "sess-b"} {
		if _, err := s.conn.ExecContext(ctx, `INSERT INTO sessions(id,scope,csrf) VALUES(?,'public','fixture')`, sid); err != nil {
			t.Fatal(err)
		}
	}
	meta := ipa.Metadata{
		Bundle:         bundle,
		Name:           "Yaqin Messenger",
		DisplayVersion: version,
		Version:        build,
		MinimumOs:      "15.0",
	}
	queueAndClaim := func(owner, sessionId string) (string, StoreJob, string) {
		t.Helper()
		id := NewId()
		in := StoreDownloadInput{
			Id:      id,
			StoreId: "hyperion-cs/appleseum-store",
			Name:    "Yaqin Messenger",
			Bundle:  bundle,
			Version: version,
			Build:   build,
			MinOs:   "15.0",
			CdHash:  cdHash,
			Url:     "https://example.com/" + id + ".ipa",
			Sha256:  strings.Repeat("a", 64),
			AppId:   777_001,
			Size:    9,
		}
		if enq, err := s.EnqueueStoreDownloads(ctx, Scope{Owner: owner, Public: true}, sessionId, []StoreDownloadInput{in}); err != nil || enq != 1 {
			t.Fatalf("EnqueueStoreDownloads(%s): enq=%d err=%v", owner, enq, err)
		}
		job, ok, err := s.ClaimStoreDownload(ctx)
		if err != nil || !ok || job.Id != id {
			t.Fatalf("ClaimStoreDownload(%s): ok=%v job=%+v err=%v", owner, ok, job, err)
		}
		partial := filepath.Join(s.Directory(), "packages", id+".partial")
		if err := os.WriteFile(partial, []byte("ipa-bytes"), 0o600); err != nil {
			t.Fatal(err)
		}
		return id, job, partial
	}

	// Queue for both isolated accounts before publishing either, then publish both.
	idA, jobA, partialA := queueAndClaim("acc-a", "sess-a")
	idB, jobB, partialB := queueAndClaim("acc-b", "sess-b")

	scopeA := Scope{Owner: "acc-a", Public: true}
	scopeB := Scope{Owner: "acc-b", Public: true}
	if err := s.PublishStoreDownload(ctx, scopeA, partialA, meta, jobA, 9, "", false); err != nil {
		t.Fatalf("PublishStoreDownload(acc-a): %v", err)
	}
	if err := s.PublishStoreDownload(ctx, scopeB, partialB, meta, jobB, 9, "", false); err != nil {
		t.Fatalf("PublishStoreDownload(acc-b) in isolated public mode failed: %v", err)
	}
	for _, pair := range []struct {
		id    string
		scope Scope
	}{{idA, scopeA}, {idB, scopeB}} {
		detail, err := s.PackageDetailRecord(ctx, pair.scope, pair.id)
		if err != nil || detail.Owner != pair.scope.Owner {
			t.Fatalf("PackageDetailRecord(%s): %+v err=%v", pair.scope.Owner, detail, err)
		}
		snap, err := s.StoreLibrarySnapshot(ctx, pair.scope)
		if err != nil || len(snap) != 1 || snap[0].Bundle != bundle || snap[0].CdHash != cdHash {
			t.Fatalf("StoreLibrarySnapshot(%s): %+v err=%v", pair.scope.Owner, snap, err)
		}
	}

	// Same-account duplicate publish must still cancel.
	dupId := NewId()
	if _, err := s.conn.ExecContext(ctx, "INSERT INTO packages(id,account_id,app_id,name,created_at,source,source_store) VALUES(?,?,?,?,?,'store','hyperion-cs/appleseum-store')", dupId, "acc-b", 777_001, "Yaqin Messenger", now()); err != nil {
		t.Fatal(err)
	}
	if _, err := s.conn.ExecContext(ctx, "INSERT INTO downloads(package_id,session_id,status,total,store_id,store_bundle,store_version,store_build,store_cd_hash) VALUES(?,?,?,?,?,?,?,?,?)", dupId, "sess-b", wire.Queued, 9, "hyperion-cs/appleseum-store", bundle, version, build, cdHash); err != nil {
		t.Fatal(err)
	}
	dupJob, ok, err := s.ClaimStoreDownload(ctx)
	if err != nil || !ok || dupJob.Id != dupId {
		t.Fatalf("ClaimStoreDownload(dup): ok=%v job=%+v err=%v", ok, dupJob, err)
	}
	dupPartial := filepath.Join(s.Directory(), "packages", dupId+".partial")
	if err := os.WriteFile(dupPartial, []byte("ipa-bytes"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := s.PublishStoreDownload(ctx, scopeB, dupPartial, meta, dupJob, 9, "", false); !errors.Is(err, fault.Canceled) {
		t.Fatalf("same-account duplicate PublishStoreDownload = %v, want fault.Canceled", err)
	}

	// Shared-library public mode must still deduplicate across accounts.
	sharedId := NewId()
	if _, err := s.conn.ExecContext(ctx, "INSERT INTO accounts(id) VALUES('acc-c')"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.conn.ExecContext(ctx, "INSERT INTO packages(id,account_id,app_id,name,created_at,source,source_store) VALUES(?,?,?,?,?,'store','hyperion-cs/appleseum-store')", sharedId, "acc-c", 777_001, "Yaqin Messenger", now()); err != nil {
		t.Fatal(err)
	}
	if _, err := s.conn.ExecContext(ctx, "INSERT INTO downloads(package_id,session_id,status,total,store_id,store_bundle,store_version,store_build,store_cd_hash) VALUES(?,?,?,?,?,?,?,?,?)", sharedId, "sess-b", wire.Queued, 9, "hyperion-cs/appleseum-store", bundle, version, build, cdHash); err != nil {
		t.Fatal(err)
	}
	sharedJob, ok, err := s.ClaimStoreDownload(ctx)
	if err != nil || !ok || sharedJob.Id != sharedId {
		t.Fatalf("ClaimStoreDownload(shared): ok=%v job=%+v err=%v", ok, sharedJob, err)
	}
	sharedPartial := filepath.Join(s.Directory(), "packages", sharedId+".partial")
	if err := os.WriteFile(sharedPartial, []byte("ipa-bytes"), 0o600); err != nil {
		t.Fatal(err)
	}
	sharedScope := Scope{Owner: "acc-c", Public: true, SharedLibrary: true}
	if err := s.PublishStoreDownload(ctx, sharedScope, sharedPartial, meta, sharedJob, 9, "", false); !errors.Is(err, fault.Canceled) {
		t.Fatalf("shared-library cross-account PublishStoreDownload = %v, want fault.Canceled", err)
	}
}
