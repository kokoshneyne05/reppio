package db

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/hyperion-cs/appleseum/applekit/ipa"

	"appleseum/backend/internal/fault"
	"appleseum/backend/internal/wire"
)

func publishedFixture(t *testing.T, s *Db) string {
	t.Helper()
	id := NewId()
	if _, err := s.conn.Exec("INSERT OR IGNORE INTO accounts(id) VALUES('owner'); INSERT INTO packages(id,account_id,app_id,name,created_at,size) VALUES(?,'owner',1,'Fixture','',1)", id); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(s.PackagePath(id), []byte("x"), 0600); err != nil {
		t.Fatal(err)
	}
	return id
}

func TestDeletionFailurePreservesLibraryAndRestoresStagedFiles(t *testing.T) {
	s := testStore(t)
	first := publishedFixture(t, s)
	second := publishedFixture(t, s)
	if err := os.Remove(s.PackagePath(second)); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(s.PackagePath(second), 0700); err != nil {
		t.Fatal(err)
	}
	if err := s.DeletePackages(context.Background(), Scope{}, []string{first, second}, false); !fault.Is(err, fault.StorageFailed) {
		t.Fatal("deletion failure was hidden", err)
	}
	for _, id := range []string{first, second} {
		if exists, err := s.PackageExists(context.Background(), id); err != nil || !exists {
			t.Fatal("failed delete lost its record", id, err)
		}
	}
	if raw, err := os.ReadFile(s.PackagePath(first)); err != nil || string(raw) != "x" {
		t.Fatal("staged file was not restored", err)
	}
}

func TestStartupRecoversFilesAndKeepsWaitingQueue(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()
	kept := publishedFixture(t, s)
	if err := os.Rename(s.PackagePath(kept), s.PackagePath(kept)+".delete"); err != nil {
		t.Fatal(err)
	}
	orphan, deleted := NewId(), NewId()
	for _, name := range []string{orphan + ".ipa", deleted + ".ipa.delete", ".download-fixture", ".ipa-fixture", ".import-fixture.tmp"} {
		if err := os.WriteFile(filepath.Join(s.Directory(), "packages", name), []byte("incomplete"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.conn.Exec("INSERT INTO sessions(id,scope,csrf) VALUES('local','local','fixture')"); err != nil {
		t.Fatal(err)
	}
	for i, status := range []wire.DownloadStatus{wire.Queued, wire.Downloading} {
		id := NewId()
		if err := s.BeginImport(ctx, Import{Id: id, SessionId: "local", Name: "Fixture", AppId: int64(i + 1)}); err != nil {
			t.Fatal(err)
		}
		if _, err := s.conn.Exec("UPDATE downloads SET status=? WHERE package_id=?", status, id); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.prepare(ctx); err != nil {
		t.Fatal(err)
	}
	if raw, err := os.ReadFile(s.PackagePath(kept)); err != nil || string(raw) != "x" {
		t.Fatal("committed library file was not restored", err)
	}
	files, err := os.ReadDir(filepath.Join(s.Directory(), "packages"))
	if err != nil || len(files) != 1 {
		t.Fatal("startup left orphaned files", files, err)
	}
	var queued, failed int
	if err := s.conn.QueryRow("SELECT sum(status='queued'),sum(status='failed' AND error='interrupted') FROM downloads").Scan(&queued, &failed); err != nil || queued != 1 || failed != 1 {
		t.Fatal("wrong restart states", queued, failed, err)
	}
}

func writeTestIpa(t *testing.T, path, versionId string, releaseTime time.Time) {
	t.Helper()
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()

	zw := zip.NewWriter(f)
	writeEntry := func(name, content string, modified time.Time) {
		hdr := &zip.FileHeader{Name: name, Method: zip.Deflate}
		if !modified.IsZero() {
			hdr.Modified = modified
		}
		w, err := zw.CreateHeader(hdr)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}

	writeEntry("Payload/Test.app/Info.plist", `<?xml version="1.0" encoding="UTF-8"?>
<plist version="1.0"><dict>
	<key>CFBundleIdentifier</key><string>test.backfill</string>
	<key>CFBundleVersion</key><string>10</string>
	<key>CFBundleShortVersionString</key><string>1.0.0</string>
	<key>CFBundleExecutable</key><string>Test</string>
</dict></plist>`, time.Time{})
	writeEntry("Payload/Test.app/_CodeSignature/CodeResources", "<plist/>", releaseTime)
	writeEntry("iTunesMetadata.plist", `<?xml version="1.0" encoding="UTF-8"?>
<plist version="1.0"><dict>
	<key>softwareVersionExternalIdentifier</key><integer>`+versionId+`</integer>
</dict></plist>`, time.Time{})

	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestMigrationV2ToV3BackfillsReleasedAtAndVersionId(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "packages"), 0o700); err != nil {
		t.Fatal(err)
	}

	rawDb, err := sql.Open("sqlite", filepath.Join(dir, "metadata.db")+connectionPragmas)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"migrations/001.sql"} {
		script, err := migrations.ReadFile(name)
		if err != nil {
			rawDb.Close()
			t.Fatal(err)
		}
		if _, err := rawDb.Exec(string(script)); err != nil {
			rawDb.Close()
			t.Fatal(name, err)
		}
	}

	idWithFile, idDownloadOnly := NewId(), NewId()
	for _, stmt := range []struct {
		sql  string
		args []any
	}{
		{"INSERT INTO accounts(id) VALUES('owner')", nil},
		{"INSERT INTO sessions(id,scope,csrf) VALUES('local','local','fixture')", nil},
		{"INSERT INTO packages(id,account_id,app_id,name,created_at,bundle,version,display_version,size) VALUES(?,'owner',1,'WithFile','2024-06-01T00:00:00Z','test.backfill','10','1.0.0',100)", []any{idWithFile}},
		{"INSERT INTO packages(id,account_id,app_id,name,created_at,bundle,version,display_version,size) VALUES(?,'owner',2,'DownloadOnly','2024-06-01T00:00:00Z','test.missing','1','1.0',100)", []any{idDownloadOnly}},
		{"INSERT INTO downloads(package_id,session_id,version_id,status) VALUES(?,'local','777','done')", []any{idDownloadOnly}},
	} {
		if _, err := rawDb.Exec(stmt.sql, stmt.args...); err != nil {
			rawDb.Close()
			t.Fatal(err)
		}
	}
	if err := rawDb.Close(); err != nil {
		t.Fatal(err)
	}

	writeTestIpa(t, filepath.Join(dir, "packages", idWithFile+".ipa"), "865432100", time.Date(2_024, 5, 10, 12, 34, 56, 0, time.UTC))

	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	var gotVersionId, gotReleasedAt string
	if err := s.conn.QueryRow("SELECT version_id,released_at FROM packages WHERE id=?", idWithFile).Scan(&gotVersionId, &gotReleasedAt); err != nil {
		s.Close()
		t.Fatal(err)
	}
	if gotVersionId != "865432100" || gotReleasedAt != "2024-05-10T12:34:56Z" {
		s.Close()
		t.Fatalf("unexpected backfilled metadata for IPA package: version_id=%q released_at=%q", gotVersionId, gotReleasedAt)
	}

	if err := s.conn.QueryRow("SELECT version_id,released_at FROM packages WHERE id=?", idDownloadOnly).Scan(&gotVersionId, &gotReleasedAt); err != nil {
		s.Close()
		t.Fatal(err)
	}
	if gotVersionId != "777" || gotReleasedAt != "" {
		s.Close()
		t.Fatalf("unexpected backfilled metadata for missing-IPA package: version_id=%q released_at=%q", gotVersionId, gotReleasedAt)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}

	reopened, err := Open(dir)
	if err != nil {
		t.Fatal("reopen migrated db:", err)
	}
	if err := reopened.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestMigrationV1ToV2CreatesAppPlatforms(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "packages"), 0o700); err != nil {
		t.Fatal(err)
	}

	rawDb, err := sql.Open("sqlite", filepath.Join(dir, "metadata.db")+connectionPragmas)
	if err != nil {
		t.Fatal(err)
	}
	script, err := migrations.ReadFile("migrations/001.sql")
	if err != nil {
		rawDb.Close()
		t.Fatal(err)
	}
	if _, err := rawDb.Exec(string(script)); err != nil {
		rawDb.Close()
		t.Fatal("migrations/001.sql", err)
	}
	if err := rawDb.Close(); err != nil {
		t.Fatal(err)
	}

	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	var version int
	if err := s.conn.QueryRow("PRAGMA user_version").Scan(&version); err != nil || version != schemaVersion {
		t.Fatalf("expected schema version %d, got %d (%v)", schemaVersion, version, err)
	}

	ctx := context.Background()
	if err := s.SaveAppPlatforms(ctx, "owner-a", map[int64]bool{6_504_287_215: true, 1_037_126_344: false}); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveAppPlatforms(ctx, "owner-a", map[int64]bool{1_037_126_344: true}); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveAppPlatforms(ctx, "owner-b", map[int64]bool{1_037_126_344: false}); err != nil {
		t.Fatal(err)
	}

	gotA, err := s.AppPlatforms(ctx, "owner-a")
	if err != nil || len(gotA) != 2 || !gotA[6_504_287_215] || !gotA[1_037_126_344] {
		t.Fatalf("unexpected platforms for owner-a: %+v (%v)", gotA, err)
	}
	if _, err := s.ClearCatalog(ctx, "owner-a"); err != nil {
		t.Fatal(err)
	}
	gotA, err = s.AppPlatforms(ctx, "owner-a")
	if err != nil || len(gotA) != 0 {
		t.Fatalf("ClearCatalog did not clear app_platforms for owner-a: %+v (%v)", gotA, err)
	}
	gotB, err := s.AppPlatforms(ctx, "owner-b")
	if err != nil || len(gotB) != 1 || gotB[1_037_126_344] {
		t.Fatalf("ClearCatalog touched owner-b platforms: %+v (%v)", gotB, err)
	}
}

func TestMigrationV4ToV5PreservesLegacyAndSupportsBlobs(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "packages"), 0o700); err != nil {
		t.Fatal(err)
	}
	rawDb, err := sql.Open("sqlite", filepath.Join(dir, "metadata.db")+connectionPragmas)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"migrations/001.sql", "migrations/002.sql", "migrations/003.sql", "migrations/004.sql"} {
		script, err := migrations.ReadFile(name)
		if err != nil {
			rawDb.Close()
			t.Fatal(err)
		}
		if _, err := rawDb.Exec(string(script)); err != nil {
			rawDb.Close()
			t.Fatal(name, err)
		}
	}
	legacyId := NewId()
	if _, err := rawDb.Exec("INSERT INTO accounts(id) VALUES('owner'); INSERT INTO sessions(id,scope,csrf) VALUES('local','local','fixture'); INSERT INTO packages(id,account_id,app_id,name,created_at,bundle,version,display_version,size) VALUES(?,'owner',1,'Legacy','','test.legacy','1','1.0',6)", legacyId); err != nil {
		rawDb.Close()
		t.Fatal(err)
	}
	if err := rawDb.Close(); err != nil {
		t.Fatal(err)
	}
	legacyPath := filepath.Join(dir, "packages", legacyId+".ipa")
	if err := os.WriteFile(legacyPath, []byte("legacy"), 0o600); err != nil {
		t.Fatal(err)
	}

	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	var version int
	if err := s.conn.QueryRow("PRAGMA user_version").Scan(&version); err != nil || version != schemaVersion {
		t.Fatalf("expected schema version %d, got %d (%v)", schemaVersion, version, err)
	}
	detail, err := s.PackageDetailRecord(context.Background(), Scope{Owner: "owner"}, legacyId)
	if err != nil || detail.BlobSha256 != "" {
		t.Fatalf("legacy detail = %+v, err=%v", detail, err)
	}
	if raw, err := os.ReadFile(s.PackageFilePath(legacyId, detail.BlobSha256)); err != nil || string(raw) != "legacy" {
		t.Fatalf("legacy file missing after migration: %v", err)
	}

	blobId := NewId()
	partial := filepath.Join(dir, "packages", blobId+".partial")
	blobBytes := []byte("blob-data")
	sum := sha256.Sum256(blobBytes)
	blobSha := hex.EncodeToString(sum[:])
	if err := os.WriteFile(partial, blobBytes, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := s.BeginImport(context.Background(), Import{Id: blobId, Owner: "owner", SessionId: "local", Name: "Blob", AppId: -2, Total: int64(len(blobBytes))}); err != nil {
		t.Fatal(err)
	}
	if err := s.PublishImport(context.Background(), blobId, "owner", -2, partial, ipa.Metadata{Bundle: "test.blob", Name: "Blob", Version: "1"}, int64(len(blobBytes)), "", blobSha); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}

	reopened, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	if raw, err := os.ReadFile(legacyPath); err != nil || string(raw) != "legacy" {
		t.Fatalf("legacy file lost on reopen: %v", err)
	}
	if raw, err := os.ReadFile(reopened.BlobPath(blobSha)); err != nil || string(raw) != "blob-data" {
		t.Fatalf("blob file lost on reopen: %v", err)
	}
}

func TestStartupRecoversBlobOrphansAndStagedDeletes(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()
	keptSha := strings.Repeat("a", 64)
	restoredSha := strings.Repeat("b", 64)
	orphanSha := strings.Repeat("c", 64)
	deletedOrphanSha := strings.Repeat("d", 64)

	if _, err := s.conn.Exec("INSERT INTO accounts(id) VALUES('owner')"); err != nil {
		t.Fatal(err)
	}
	for _, pair := range [][2]string{{NewId(), keptSha}, {NewId(), restoredSha}} {
		if _, err := s.conn.Exec("INSERT INTO packages(id,account_id,app_id,name,created_at,blob_sha256,size) VALUES(?,'owner',1,'App','',?,4)", pair[0], pair[1]); err != nil {
			t.Fatal(err)
		}
	}
	writePkg := func(name, content string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(s.Directory(), "packages", name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	writePkg(keptSha+".ipa", "kept")
	writePkg(restoredSha+".ipa.nonce-1.delete", "restored")
	writePkg(orphanSha+".ipa", "orphan")
	writePkg(deletedOrphanSha+".ipa.nonce-2.delete", "orphan-del")

	if err := s.prepare(ctx); err != nil {
		t.Fatal(err)
	}
	for sha, want := range map[string]string{keptSha: "kept", restoredSha: "restored"} {
		if got, err := os.ReadFile(s.BlobPath(sha)); err != nil || string(got) != want {
			t.Fatalf("blob %s: got=%q err=%v", sha, string(got), err)
		}
	}
	entries, err := os.ReadDir(filepath.Join(s.Directory(), "packages"))
	if err != nil || len(entries) != 2 {
		t.Fatalf("expected 2 files left after recovery, got %d (%v)", len(entries), err)
	}
}

func TestDeletePackagesBlobRefcount(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()
	sharedSha := strings.Repeat("e", 64)
	idA, idB := NewId(), NewId()
	if _, err := s.conn.Exec("INSERT INTO accounts(id) VALUES('a'),('b')"); err != nil {
		t.Fatal(err)
	}
	for _, pair := range [][2]string{{idA, "a"}, {idB, "b"}} {
		if _, err := s.conn.Exec("INSERT INTO packages(id,account_id,app_id,name,created_at,blob_sha256,size) VALUES(?,?,1,'App','',?,5)", pair[0], pair[1], sharedSha); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(s.BlobPath(sharedSha), []byte("hello"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := s.DeletePackages(ctx, Scope{}, []string{idA}, false); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(s.BlobPath(sharedSha)); err != nil {
		t.Fatalf("shared blob deleted while still referenced: %v", err)
	}
	if err := s.DeletePackages(ctx, Scope{}, []string{idB}, false); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(s.BlobPath(sharedSha)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("unreferenced blob still exists: %v", err)
	}
}
