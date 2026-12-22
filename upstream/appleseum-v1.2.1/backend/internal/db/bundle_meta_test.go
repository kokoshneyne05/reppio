package db

import (
	"context"
	"slices"
	"testing"

	"appleseum/backend/internal/fault"
	"appleseum/backend/internal/paging"
	"appleseum/backend/internal/searchnorm"
	"appleseum/backend/internal/wire"
)

func TestBundleMetaRenameSearchSharesAndExportRecords(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()
	if _, err := s.conn.Exec("INSERT INTO accounts(id) VALUES('local')"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.conn.Exec("INSERT INTO sessions(id,scope,csrf) VALUES('s1','local','csrf')"); err != nil {
		t.Fatal(err)
	}

	localScope := Scope{Owner: "local"}
	pubUserScope := Scope{Owner: "local", Public: true}
	pubRootScope := Scope{Owner: "local", Public: true, Service: true}

	pkg1 := NewId()
	pkg2 := NewId()
	storePkg := NewId()
	for _, p := range []struct {
		id, bundle, name, ver, source, storeId string
		appId                                  int64
	}{
		{pkg1, "ru.vk.admin", "VK Admin: Manage communities", "1.28.4", "", "", 1_219_369_741},
		{pkg2, "ru.vk.admin", "VK Admin: Manage communities", "1.29.0", "", "", 1_219_369_741},
		{storePkg, "io.lithiclabs.strata", "Strata Archeology", "1.4.1", "store", "org/repo", 6_736_723_640},
	} {
		if _, err := s.conn.Exec(
			`INSERT INTO packages(id,account_id,app_id,name,created_at,bundle,version,display_version,minimum_os,size,source,source_store,blob_sha256)
 VALUES(?,'local',?,?,?,?,?,?, '15.0', 1024, ?, ?, ?)`,
			p.id, p.appId, p.name, "2026-12-12T10:00:00Z", p.bundle, p.ver, p.ver, p.source, p.storeId, p.id,
		); err != nil {
			t.Fatal(err)
		}
	}

	s.SetDefaultStore("org/repo")
	doc := searchnorm.PrepareDoc("Т-Банк")
	if err := s.ReplaceStoreProjection(ctx, "org/repo", []StoreBundleProjection{{
		BundleId:      "io.lithiclabs.strata",
		ProductId:     "prod-tbank",
		DisplayName:   "Т-Банк",
		SearchNorm:    doc.IndexNorm(),
		SearchCompact: doc.IndexCompact(),
	}}); err != nil {
		t.Fatal(err)
	}

	if err := s.SetBundleCustomName(ctx, "ru.vk.admin", "VK Админ"); err != nil {
		t.Fatal(err)
	}
	// Writing a row into bundle_meta for a store bundle must be ignored by display/details/export queries.
	if err := s.SetBundleCustomName(ctx, "io.lithiclabs.strata", "Ignored"); err != nil {
		t.Fatal(err)
	}

	detail, err := s.PackageDetailRecord(ctx, localScope, pkg1)
	if err != nil {
		t.Fatal(err)
	}
	if detail.CustomName != "VK Админ" || detail.Name != "VK Admin: Manage communities" || !detail.CanRename {
		t.Fatalf("unexpected non-store package details: %+v", detail)
	}
	if dUser, err := s.PackageDetailRecord(ctx, pubUserScope, pkg1); err != nil || dUser.CanRename {
		t.Fatalf("expected public non-root CanRename=false, got %+v err=%v", dUser, err)
	}
	if dRoot, err := s.PackageDetailRecord(ctx, pubRootScope, pkg1); err != nil || !dRoot.CanRename {
		t.Fatalf("expected public root CanRename=true, got %+v err=%v", dRoot, err)
	}
	if dStore, err := s.PackageDetailRecord(ctx, localScope, storePkg); err != nil || dStore.CanRename || dStore.CustomName != "" {
		t.Fatalf("expected store package CanRename=false and empty CustomName, got %+v err=%v", dStore, err)
	}

	// Library displays custom name and matches searches for custom name (incl. translit) and original name.
	for _, query := range []string{"админ", "vk admin", "admin"} {
		page, err := s.Library(ctx, localScope, Query{Sort: "name", Search: query, Page: paging.Page{Limit: 10}, Mine: true})
		if err != nil {
			t.Fatal(err)
		}
		if len(page.Items) != 1 || page.Items[0].Name != "VK Админ" || page.Items[0].BundleName != "VK Admin: Manage communities" {
			t.Fatalf("query %q unexpected library result: %+v", query, page.Items)
		}
	}

	// Share creation, search, SharePackages, and HostedFiles use the custom name.
	shareId := NewId()
	if err := s.CreateShare(ctx, NewShare{Id: shareId, SessionId: "s1", Owner: "local", Name: "local", Packages: []string{pkg1}, Limit: 8}); err != nil {
		t.Fatal(err)
	}
	shares, err := s.Shares(ctx, localScope, Query{Sort: "name", Search: "админ", Page: paging.Page{Limit: 10}})
	if err != nil || len(shares.Items) != 1 || shares.Items[0].Name != "VK Админ" {
		t.Fatalf("unexpected share search result: %+v err=%v", shares.Items, err)
	}
	hosted, err := s.HostedFiles(ctx, shareId)
	if err != nil || len(hosted) != 1 || hosted[0].DisplayName != "VK Админ" {
		t.Fatalf("unexpected hosted file display name: %+v err=%v", hosted, err)
	}

	// ExportRecords resolves ProductName for store products and CustomName for non-store bundles.
	exports, err := s.ExportRecords(ctx, []string{pkg1, storePkg})
	if err != nil || len(exports) != 2 {
		t.Fatalf("ExportRecords: %+v err=%v", exports, err)
	}
	byId := map[string]ExportRecord{}
	for _, rec := range exports {
		byId[rec.Id] = rec
	}
	if byId[pkg1].CustomName != "VK Админ" || byId[pkg1].ProductName != "" {
		t.Fatalf("unexpected export record for renamed bundle: %+v", byId[pkg1])
	}
	if byId[storePkg].ProductName != "Т-Банк" || byId[storePkg].CustomName != "" {
		t.Fatalf("unexpected export record for store product: %+v", byId[storePkg])
	}

	// Clearing custom name reverts display name to original.
	if err := s.SetBundleCustomName(ctx, "ru.vk.admin", "   "); err != nil {
		t.Fatal(err)
	}
	page, err := s.Library(ctx, localScope, Query{Sort: "name", Search: "админ", Page: paging.Page{Limit: 10}, Mine: true})
	if err != nil || len(page.Items) != 0 {
		t.Fatalf("expected cleared custom name no longer matched: %+v err=%v", page.Items, err)
	}
	allPage, err := s.Library(ctx, localScope, Query{Sort: "name", Page: paging.Page{Limit: 10}, Mine: true})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(allPage.Items, func(it wire.LibraryItem) bool {
		return it.Bundle == "ru.vk.admin" && it.Name == "VK Admin: Manage communities"
	}) {
		t.Fatalf("expected original name restored in Library, got %+v", allPage.Items)
	}

	if err := s.SetBundleCustomName(ctx, "", "nope"); err != fault.InvalidRequest {
		t.Fatalf("expected InvalidRequest for empty bundle, got %v", err)
	}
}
