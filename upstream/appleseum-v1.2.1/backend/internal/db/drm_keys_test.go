package db

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"appleseum/backend/internal/fault"
	"appleseum/backend/internal/wire"
)

func TestDrmKeyringLifecycleAndStatusProtection(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()
	if _, err := s.conn.Exec("INSERT INTO sessions(id,scope,csrf) VALUES('local','local','fixture')"); err != nil {
		t.Fatal(err)
	}

	if err := s.MarkDrmKeyStatus(ctx, "local", "1001", "user@example.test", wire.DrmPending, ""); err != nil {
		t.Fatal(err)
	}
	rec, err := s.GetDrmKey(ctx, "local", "1001")
	if err != nil || rec.Status != wire.DrmPending {
		t.Fatalf("expected pending status, got (%+v, %v)", rec, err)
	}
	if ready, err := s.HasReadyDrmKey(ctx, "local", "1001"); err != nil || ready {
		t.Fatalf("HasReadyDrmKey should be false while pending: %t %v", ready, err)
	}
	if anyReady, err := s.HasAnyReadyDrmKey(ctx, "local"); err != nil || anyReady {
		t.Fatalf("HasAnyReadyDrmKey should be false while pending: %t %v", anyReady, err)
	}

	if err := s.SaveDrmKey(ctx, DrmKeyRecord{
		SessionId: "local",
		Dsid:      "1001",
		UserId:    0x12345678,
		Label:     "user@example.test",
		Source:    wire.DrmSourceAuto,
		KeyIds:    []uint32{10, 20},
		Secrets:   []byte("sealed-secret-blob"),
		Status:    wire.DrmReady,
	}); err != nil {
		t.Fatal(err)
	}
	if anyReady, err := s.HasAnyReadyDrmKey(ctx, "local"); err != nil || !anyReady {
		t.Fatalf("HasAnyReadyDrmKey should be true when a ready key exists: %t %v", anyReady, err)
	}

	// Marking failed afterwards must not wipe an existing ready key.
	if err := s.MarkDrmKeyStatus(ctx, "local", "1001", "", wire.DrmFailed, fault.DrmUnavailable); err != nil {
		t.Fatal(err)
	}
	rec, err = s.GetDrmKey(ctx, "local", "1001")
	if err != nil || rec.Status != wire.DrmReady || len(rec.KeyIds) != 2 || len(rec.Secrets) == 0 {
		t.Fatalf("ready key was altered by MarkDrmKeyStatus: %+v, err=%v", rec, err)
	}

	hasLocal, err := s.HasLocalSecrets(ctx)
	if err != nil || !hasLocal {
		t.Fatalf("HasLocalSecrets should be true with local drm_key even without session secrets: %t %v", hasLocal, err)
	}

	byUser, err := s.ListDrmKeysByUser(ctx, "local", 0x12345678)
	if err != nil || len(byUser) != 1 || byUser[0].Dsid != "1001" {
		t.Fatalf("ListDrmKeysByUser unexpected: %+v, err=%v", byUser, err)
	}

	if err := s.DeleteDrmKey(ctx, "local", "1001"); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteDrmKey(ctx, "local", "1001"); !errors.Is(err, fault.NotFound) {
		t.Fatalf("expected NotFound deleting absent key, got %v", err)
	}
}

func TestClearDrmKeyTombstoneAndReSave(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()
	if _, err := s.conn.Exec("INSERT INTO sessions(id,scope,csrf) VALUES('local','local','fixture')"); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveDrmKey(ctx, DrmKeyRecord{
		SessionId: "local",
		Dsid:      "1001",
		UserId:    0x12345678,
		Label:     "user@example.test",
		Source:    wire.DrmSourceAuto,
		KeyIds:    []uint32{5, 12},
		Secrets:   []byte("sealed-secret"),
		Status:    wire.DrmReady,
	}); err != nil {
		t.Fatal(err)
	}

	if err := s.ClearDrmKey(ctx, "local", "1001"); err != nil {
		t.Fatal(err)
	}
	rec, err := s.GetDrmKey(ctx, "local", "1001")
	if err != nil {
		t.Fatal(err)
	}
	if rec.Status != wire.DrmAbsent || rec.UserId != 0 || len(rec.KeyIds) != 0 || rec.Secrets != nil || rec.UpdatedAt != "" || rec.Error != "" {
		t.Fatalf("unexpected cleared tombstone record: %+v", rec)
	}
	if list, err := s.ListDrmKeys(ctx, "local"); err != nil || len(list) != 0 {
		t.Fatalf("expected cleared key absent from ListDrmKeys: %+v %v", list, err)
	}
	if ready, err := s.HasReadyDrmKey(ctx, "local", "1001"); err != nil || ready {
		t.Fatalf("HasReadyDrmKey = (%t, %v), want false", ready, err)
	}
	if anyReady, err := s.HasAnyReadyDrmKey(ctx, "local"); err != nil || anyReady {
		t.Fatalf("HasAnyReadyDrmKey = (%t, %v), want false", anyReady, err)
	}
	if hasLocal, err := s.HasLocalSecrets(ctx); err != nil || hasLocal {
		t.Fatalf("HasLocalSecrets = (%t, %v), want false", hasLocal, err)
	}
	if err := s.ClearDrmKey(ctx, "local", "1001"); !errors.Is(err, fault.NotFound) {
		t.Fatalf("second ClearDrmKey = %v, want NotFound", err)
	}

	if err := s.SaveDrmKey(ctx, DrmKeyRecord{
		SessionId: "local",
		Dsid:      "1001",
		UserId:    0x12345678,
		Label:     "user@example.test",
		Source:    wire.DrmSourceAuto,
		KeyIds:    []uint32{7},
		Secrets:   []byte("sealed-secret-2"),
		Status:    wire.DrmReady,
	}); err != nil {
		t.Fatal(err)
	}
	rec, err = s.GetDrmKey(ctx, "local", "1001")
	if err != nil || rec.Status != wire.DrmReady || !slices.Equal(rec.KeyIds, []uint32{7}) || len(rec.Secrets) == 0 {
		t.Fatalf("restored record mismatch: %+v %v", rec, err)
	}
}

func TestMigrationV1ToV2SupportsDrmKeysAndAbsent(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "packages"), 0o700); err != nil {
		t.Fatal(err)
	}
	conn, err := sql.Open("sqlite", filepath.Join(dir, "metadata.db")+connectionPragmas)
	if err != nil {
		t.Fatal(err)
	}
	script, err := migrations.ReadFile("migrations/001.sql")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Exec(string(script)); err != nil {
		t.Fatalf("apply 001.sql: %v", err)
	}
	if _, err := conn.Exec("INSERT INTO sessions(id,scope,csrf) VALUES('local','local','fixture')"); err != nil {
		t.Fatal(err)
	}
	if err := conn.Close(); err != nil {
		t.Fatal(err)
	}

	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	var version int
	if err := s.conn.QueryRow("PRAGMA user_version").Scan(&version); err != nil || version != schemaVersion {
		t.Fatalf("user_version = %d, err=%v, want %d", version, err, schemaVersion)
	}
	ctx := context.Background()
	if err := s.SaveDrmKey(ctx, DrmKeyRecord{
		SessionId: "local",
		Dsid:      "2001",
		UserId:    12_345,
		Label:     "keep@example.test",
		Source:    wire.DrmSourceAuto,
		KeyIds:    []uint32{5},
		Secrets:   []byte{1, 2, 3},
		Status:    wire.DrmReady,
		UpdatedAt: "2026-12-05T00:00:00Z",
	}); err != nil {
		t.Fatal(err)
	}
	rec, err := s.GetDrmKey(ctx, "local", "2001")
	if err != nil || rec.Status != wire.DrmReady || rec.Label != "keep@example.test" || len(rec.Secrets) != 3 {
		t.Fatalf("unexpected drm_keys row after migration: %+v, err=%v", rec, err)
	}
	if err := s.ClearDrmKey(ctx, "local", "2001"); err != nil {
		t.Fatalf("ClearDrmKey after migration failed: %v", err)
	}
	rec, err = s.GetDrmKey(ctx, "local", "2001")
	if err != nil || rec.Status != wire.DrmAbsent {
		t.Fatalf("expected absent tombstone after ClearDrmKey: %+v, err=%v", rec, err)
	}
}
