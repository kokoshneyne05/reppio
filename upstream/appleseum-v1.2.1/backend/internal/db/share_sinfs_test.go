package db

import (
	"bytes"
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"testing"

	"appleseum/backend/internal/wire"
	"github.com/hyperion-cs/appleseum/applekit/ipa"
)

func TestCollapsedMigrationUpgradesExistingLibrary(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "packages"), 0o700); err != nil {
		t.Fatal(err)
	}
	conn, err := sql.Open("sqlite", filepath.Join(dir, "metadata.db")+connectionPragmas)
	if err != nil {
		t.Fatal(err)
	}
	first, err := migrations.ReadFile("migrations/001.sql")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Exec(string(first)); err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Exec("INSERT INTO accounts(id,name) VALUES('existing','Saved account')"); err != nil {
		t.Fatal(err)
	}
	if err := conn.Close(); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		s, err := Open(dir)
		if err != nil {
			t.Fatal(err)
		}
		var version int
		var name string
		if err := s.conn.QueryRow("PRAGMA user_version").Scan(&version); err != nil || version != schemaVersion {
			t.Fatal("schema version", version, err)
		}
		if err := s.conn.QueryRow("SELECT name FROM accounts WHERE id='existing'").Scan(&name); err != nil || name != "Saved account" {
			t.Fatal("existing account was lost", name, err)
		}
		for _, table := range []string{"drm_keys", "share_package_sinfs", "app_platforms"} {
			var found int
			if err := s.conn.QueryRow("SELECT count(*) FROM sqlite_master WHERE type='table' AND name=?", table).Scan(&found); err != nil || found != 1 {
				t.Fatalf("missing table %s after migration: %d %v", table, found, err)
			}
		}
		if err := s.Close(); err != nil {
			t.Fatal(err)
		}
	}
}

func TestSharePackageSinfsPersistAndCascadeOnStop(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()
	if _, err := s.conn.Exec("INSERT INTO sessions(id,scope,csrf) VALUES('local','local','fixture')"); err != nil {
		t.Fatal(err)
	}
	pkgId := NewId()
	partial := filepath.Join(s.Directory(), "packages", pkgId+".partial")
	if err := s.BeginImport(ctx, Import{Id: pkgId, SessionId: "local", Name: "Example", AppId: -1}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(partial, []byte("ipa"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := s.PublishDownload(ctx, Scope{}, pkgId, partial, ipa.Metadata{Bundle: "com.example.app", Version: "1"}, 3, "", "", "", false); err != nil {
		t.Fatal(err)
	}

	sinfPath := "Payload/Example.app/SC_Info/Example.sinf"
	sinfBlob := bytes.Repeat([]byte{0x42}, 128)
	shareId := NewId()
	if err := s.CreateShare(ctx, NewShare{
		Id:        shareId,
		SessionId: "local",
		Owner:     "local",
		Packages:  []string{pkgId},
		Limit:     8,
		Sinfs:     map[string]map[string][]byte{pkgId: {sinfPath: sinfBlob}},
	}); err != nil {
		t.Fatal(err)
	}

	got, err := s.SharePackageSinfs(ctx, shareId, pkgId)
	if err != nil || !bytes.Equal(got[sinfPath], sinfBlob) {
		t.Fatalf("SharePackageSinfs = (%v, %v)", got, err)
	}

	if err := s.StopShares(ctx, Scope{Owner: "local"}, wire.Selection{Ids: []string{shareId}}); err != nil {
		t.Fatal(err)
	}
	got, err = s.SharePackageSinfs(ctx, shareId, pkgId)
	if err != nil || len(got) != 0 {
		t.Fatalf("stopped share left SINFs behind: %v %v", got, err)
	}
}
