package db

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"strings"

	"github.com/google/uuid"
	"github.com/hyperion-cs/appleseum/applekit/ipa"
)

// recoverPackagesDir restores staged deletions whose records survived and removes
// orphaned package files. Pre-migration passes use includeBlobs=false before blob_sha256 exists.
func (d *Db) recoverPackagesDir(ctx context.Context, includeBlobs bool) error {
	entries, err := os.ReadDir(filepath.Join(d.dir, "packages"))
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		kind, key, staged := parsePackageFileName(entry.Name())
		if kind == "" || (!includeBlobs && kind != "legacy") {
			continue
		}
		var referenced bool
		var target string
		switch {
		case kind == "legacy" && !includeBlobs:
			referenced, err = exists(ctx, d.conn, "SELECT 1 FROM packages WHERE id=? AND size IS NOT NULL", key)
			target = d.PackagePath(key)
		case kind == "legacy":
			referenced, err = exists(ctx, d.conn, "SELECT 1 FROM packages WHERE id=? AND size IS NOT NULL AND blob_sha256=''", key)
			target = d.PackagePath(key)
		case kind == "blob":
			referenced, err = exists(ctx, d.conn, "SELECT 1 FROM packages WHERE blob_sha256=? AND blob_sha256!='' AND size IS NOT NULL", key)
			target = d.BlobPath(key)
		}
		if err != nil {
			return err
		}
		path := filepath.Join(d.dir, "packages", entry.Name())
		if staged && referenced {
			if _, statErr := os.Stat(target); errors.Is(statErr, os.ErrNotExist) {
				err = os.Rename(path, target)
			} else {
				err = os.Remove(path)
			}
		} else if staged || !referenced {
			err = os.Remove(path)
		}
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	return nil
}

func parsePackageFileName(name string) (kind, key string, staged bool) {
	base := name
	if trimmed, ok := strings.CutSuffix(name, ".delete"); ok {
		staged = true
		if before, _, hasNonce := strings.Cut(trimmed, ".ipa."); hasNonce {
			key = before
		} else if k, ok := strings.CutSuffix(trimmed, ".ipa"); ok {
			key = k
		} else {
			return "", "", false
		}
	} else if k, ok := strings.CutSuffix(base, ".ipa"); ok {
		key = k
	} else {
		return "", "", false
	}
	switch {
	case validPackageId(key):
		return "legacy", key, staged
	case ValidBlobSha256(key):
		return "blob", key, staged
	default:
		return "", "", false
	}
}

func validPackageId(id string) bool {
	parsed, err := uuid.Parse(id)
	return err == nil && parsed.String() == id
}

func (d *Db) backfillPackageMetadataTx(ctx context.Context, tx *sql.Tx) error {
	type pending struct {
		id, versionId, downloadVersionId, releasedAt string
	}
	rows, err := collect(ctx, tx, func(row scanner) (pending, error) {
		var p pending
		return p, row.Scan(&p.id, &p.versionId, &p.downloadVersionId, &p.releasedAt)
	}, "SELECT p.id,p.version_id,COALESCE(d.version_id,''),p.released_at FROM packages p LEFT JOIN downloads d ON d.package_id=p.id WHERE p.size IS NOT NULL AND (p.released_at='' OR p.version_id='')")
	if err != nil {
		return err
	}
	if len(rows) == 0 {
		return nil
	}
	stmt, err := tx.PrepareContext(ctx, "UPDATE packages SET version_id=?,released_at=? WHERE id=?")
	if err != nil {
		return err
	}
	defer stmt.Close()
	for _, r := range rows {
		versionId := cmp.Or(r.versionId, r.downloadVersionId)
		releasedAt := r.releasedAt
		if versionId == "" || releasedAt == "" {
			if meta, err := ipa.Inspect(d.PackagePath(r.id)); err == nil {
				versionId = cmp.Or(versionId, meta.VersionId)
				releasedAt = cmp.Or(releasedAt, meta.ReleasedAt)
			}
		}
		if versionId != r.versionId || releasedAt != r.releasedAt {
			if _, err := stmt.ExecContext(ctx, versionId, releasedAt, r.id); err != nil {
				return err
			}
		}
	}
	return nil
}
