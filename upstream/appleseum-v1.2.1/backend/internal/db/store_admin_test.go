package db

import (
	"bytes"
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"testing"
)

func TestStoreAdminDbIsolationAndPersistence(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()

	if _, err := OpenStoreAdminDb(dir, "../bad", "repo"); err == nil {
		t.Fatal("expected invalid owner to fail")
	}

	first, err := OpenStoreAdminDb(dir, "hyperion-cs", "appleseum-store")
	if err != nil {
		t.Fatal(err)
	}
	defer first.Close()

	if _, err := os.Stat(filepath.Join(dir, "metadata.db")); !os.IsNotExist(err) {
		t.Fatal("main metadata.db must not be created by OpenStoreAdminDb")
	}
	info, err := os.Stat(filepath.Join(first.Dir(), storeAdminDbFilename))
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("unexpected store.db mode: err=%v mode=%v", err, info.Mode().Perm())
	}

	if err := first.SaveToken(ctx, []byte("sealed-bytes")); err != nil {
		t.Fatal(err)
	}
	if err := first.SaveSyncState(ctx, 42, "2026-12-04-001", "https://github.com/hyperion-cs/appleseum-store/releases/tag/untagged-42", "2026-12-03-001", "https://github.com/hyperion-cs/appleseum-store/releases/tag/2026-12-03-001", []byte("version: 1\n"), []byte("version: 1\nreleaseId: \"2026-12-03-001\"\n"), "2026-12-04T12:00:00Z"); err != nil {
		t.Fatal(err)
	}
	if err := first.UpsertVersionMeta(ctx, StoreVersionMeta{
		BundleId:   "com.example.alpha",
		CdHash:     "0123456789012345678901234567890123456789",
		AppId:      123_456,
		Name:       "Alpha",
		ArtistName: "Example",
		Icon:       "0123456789abcdef.png",
	}); err != nil {
		t.Fatal(err)
	}

	st, err := first.LoadState(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if st.Owner != "hyperion-cs" || st.Repo != "appleseum-store" || !bytes.Equal(st.SealedToken, []byte("sealed-bytes")) ||
		st.DraftReleaseId != 42 || st.DraftTag != "2026-12-04-001" ||
		st.DraftUrl != "https://github.com/hyperion-cs/appleseum-store/releases/tag/untagged-42" ||
		st.LatestTag != "2026-12-03-001" ||
		st.LatestUrl != "https://github.com/hyperion-cs/appleseum-store/releases/tag/2026-12-03-001" ||
		!bytes.Contains(st.LatestIndexYaml, []byte("2026-12-03-001")) ||
		st.LocalDirty {
		t.Fatalf("unexpected store state: %+v", st)
	}

	if err := first.SaveLocalState(ctx, []byte("version: 1\nreleaseId: \"2026-12-04-001\"\n"), []byte(`{"uploadAssets":["a.ipa"]}`), true); err != nil {
		t.Fatal(err)
	}
	st, err = first.LoadState(ctx)
	if err != nil || !st.LocalDirty || !bytes.Contains(st.PendingJson, []byte("a.ipa")) || st.DraftReleaseId != 42 || !bytes.Contains(st.LatestIndexYaml, []byte("2026-12-03-001")) {
		t.Fatalf("expected SaveLocalState to keep remote pointers and latestIndexYaml and set localDirty, got %+v err=%v", st, err)
	}
	if err := first.SaveSyncState(ctx, 43, "2026-12-04-002", "https://github.com/hyperion-cs/appleseum-store/releases/tag/untagged-43", "2026-12-04-001", "https://github.com/hyperion-cs/appleseum-store/releases/tag/2026-12-04-001", []byte("version: 1\n"), []byte("version: 1\nreleaseId: \"2026-12-04-001\"\n"), "2026-12-04T13:00:00Z"); err != nil {
		t.Fatal(err)
	}
	st, err = first.LoadState(ctx)
	if err != nil || st.LocalDirty || len(st.PendingJson) != 0 {
		t.Fatalf("expected SaveSyncState to clear localDirty and pendingJson, got %+v err=%v", st, err)
	}

	vm, ok, err := first.LookupVersionMeta(ctx, "com.example.alpha", "0123456789012345678901234567890123456789")
	if err != nil || !ok || vm.AppId != 123_456 || vm.Name != "Alpha" || vm.ArtistName != "Example" {
		t.Fatalf("LookupVersionMeta failed: ok=%v err=%v vm=%+v", ok, err, vm)
	}

	if err := first.DeleteToken(ctx); err != nil {
		t.Fatal(err)
	}
	st, err = first.LoadState(ctx)
	if err != nil || len(st.SealedToken) != 0 {
		t.Fatalf("expected cleared token, got len=%d err=%v", len(st.SealedToken), err)
	}

	second, err := OpenStoreAdminDb(dir, "other", "my__store")
	if err != nil {
		t.Fatal(err)
	}
	second.Close()

	repos, err := ListStoreAdminRepos(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(repos) != 2 || repos[0].Owner != "hyperion-cs" || repos[1].Repo != "my__store" {
		t.Fatalf("unexpected listed repos: %+v", repos)
	}

	if err := DeleteStoreAdminDir(dir, "other", "my__store"); err != nil {
		t.Fatal(err)
	}
	repos, err = ListStoreAdminRepos(dir)
	if err != nil || len(repos) != 1 {
		t.Fatalf("expected 1 repo after delete, got %+v err=%v", repos, err)
	}
}

func TestStoreAdminDbMigratesV1ToV2(t *testing.T) {
	const v1Schema = `
CREATE TABLE store_meta (
 id INTEGER PRIMARY KEY CHECK(id=1),
 owner TEXT NOT NULL,
 repo TEXT NOT NULL,
 sealed_token BLOB,
 draft_release_id INTEGER NOT NULL DEFAULT 0,
 draft_tag TEXT NOT NULL DEFAULT '',
 draft_url TEXT NOT NULL DEFAULT '',
 latest_tag TEXT NOT NULL DEFAULT '',
 latest_url TEXT NOT NULL DEFAULT '',
 index_yaml BLOB,
 diff_json BLOB,
 synced_at TEXT NOT NULL DEFAULT '',
 local_dirty INTEGER NOT NULL DEFAULT 0,
 pending_json BLOB
);
CREATE TABLE version_meta (
 bundle_id TEXT NOT NULL,
 cd_hash TEXT NOT NULL,
 app_id INTEGER NOT NULL DEFAULT 0,
 name TEXT NOT NULL DEFAULT '',
 artist_name TEXT NOT NULL DEFAULT '',
 artist_id INTEGER NOT NULL DEFAULT 0,
 icon TEXT NOT NULL DEFAULT '',
 PRIMARY KEY(bundle_id,cd_hash)
);
PRAGMA user_version = 1;`
	ctx := context.Background()
	dir := t.TempDir()
	slug, err := StoreAdminSlug("hyperion-cs", "appleseum-store")
	if err != nil {
		t.Fatal(err)
	}
	storeDir := filepath.Join(dir, storeAdminDirName, slug)
	if err := os.MkdirAll(storeDir, 0o700); err != nil {
		t.Fatal(err)
	}
	dbPath := filepath.Join(storeDir, storeAdminDbFilename)

	conn, err := sql.Open("sqlite", dbPath+connectionPragmas)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := conn.ExecContext(ctx, v1Schema); err != nil {
		conn.Close()
		t.Fatal(err)
	}
	if _, err := conn.ExecContext(ctx,
		`INSERT INTO store_meta(id,owner,repo,sealed_token,latest_tag,index_yaml,diff_json) VALUES(1,?,?,?,?,?,?)`,
		"hyperion-cs", "appleseum-store", []byte("tok"), "2026-12-07-001", []byte("version: 1\n"), []byte(`{"added":[]}`),
	); err != nil {
		conn.Close()
		t.Fatal(err)
	}
	if err := conn.Close(); err != nil {
		t.Fatal(err)
	}

	migrated, err := OpenStoreAdminDb(dir, "hyperion-cs", "appleseum-store")
	if err != nil {
		t.Fatal(err)
	}
	defer migrated.Close()

	var ver int
	if err := migrated.conn.QueryRowContext(ctx, "PRAGMA user_version").Scan(&ver); err != nil || ver != 2 {
		t.Fatalf("expected migrated user_version=2, got %d err=%v", ver, err)
	}
	st, err := migrated.LoadState(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(st.SealedToken, []byte("tok")) || st.LatestTag != "2026-12-07-001" || !bytes.Equal(st.IndexYaml, []byte("version: 1\n")) || len(st.LatestIndexYaml) != 0 {
		t.Fatalf("unexpected migrated state: %+v", st)
	}
	if err := migrated.SaveLatestIndex(ctx, []byte("version: 1\nreleaseId: \"2026-12-07-001\"\n")); err != nil {
		t.Fatal(err)
	}
	st, err = migrated.LoadState(ctx)
	if err != nil || !bytes.Contains(st.LatestIndexYaml, []byte("2026-12-07-001")) {
		t.Fatalf("SaveLatestIndex failed after migration: %+v err=%v", st, err)
	}
}

func TestReadyPackagesOrderedByCreatedAtDesc(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()
	if _, err := s.conn.Exec("INSERT INTO accounts(id) VALUES('fixture')"); err != nil {
		t.Fatal(err)
	}
	rows := []struct {
		id        string
		name      string
		createdAt string
	}{
		{id: "pkg-old", name: "Alpha", createdAt: "2026-12-01T10:00:00Z"},
		{id: "pkg-tie-a", name: "Charlie", createdAt: "2026-12-05T10:00:00Z"},
		{id: "pkg-tie-b", name: "Bravo", createdAt: "2026-12-05T10:00:00Z"},
		{id: "pkg-new", name: "Zulu", createdAt: "2026-12-08T10:00:00Z"},
	}
	for i, row := range rows {
		if _, err := s.conn.Exec(
			"INSERT INTO packages(id,account_id,app_id,name,created_at,size) VALUES(?,?,?,?,?,?)",
			row.id, "fixture", i+1, row.name, row.createdAt, 1_024,
		); err != nil {
			t.Fatal(err)
		}
	}

	got, err := s.ReadyPackages(ctx, Scope{}, "", 3)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 {
		t.Fatalf("expected 3 items with limit=3, got %d", len(got))
	}
	wantIds := []string{"pkg-new", "pkg-tie-b", "pkg-tie-a"}
	for i, want := range wantIds {
		if got[i].Id != want {
			t.Fatalf("item %d: got id %q, want %q (all=%+v)", i, got[i].Id, want, got)
		}
	}
}
