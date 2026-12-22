package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"appleseum/backend/internal/fault"
	"appleseum/backend/internal/wire"
)

const (
	storeAdminDirName    = "store-admin"
	storeAdminDbFilename = "store.db"
	storeAdminSchemaVer  = 2
)

// StoreAdminState holds persisted metadata and sealed credentials for one managed store repository.
type StoreAdminState struct {
	Owner           string
	Repo            string
	SealedToken     []byte
	DraftReleaseId  int64
	DraftTag        string
	DraftUrl        string
	LatestTag       string
	LatestUrl       string
	IndexYaml       []byte
	LatestIndexYaml []byte
	SyncedAt        string
	LocalDirty      bool
	PendingJson     []byte
}

// StoreVersionMeta caches app-level metadata per (bundleId, cdHash) for version removal fallback.
type StoreVersionMeta struct {
	BundleId   string
	CdHash     string
	AppId      uint64
	Name       string
	ArtistName string
	ArtistId   uint64
	Icon       string
}

// StoreAdminDb isolates one managed store repository's SQLite database and staging files.
type StoreAdminDb struct {
	conn *sql.DB
	dir  string
}

// StoreAdminSlug returns the filesystem directory name <owner>__<repo> after validating both parts.
func StoreAdminSlug(owner, repo string) (string, error) {
	if !wire.ValidRepoPart(owner) || !wire.ValidRepoPart(repo) {
		return "", fmt.Errorf("db: invalid store repository %q/%q", owner, repo)
	}
	return owner + "__" + repo, nil
}

// OpenStoreAdminDb opens or initializes <dataDir>/store-admin/<owner>__<repo>/store.db.
func OpenStoreAdminDb(dataDir, owner, repo string) (*StoreAdminDb, error) {
	return openStoreAdminDb(dataDir, owner, repo, true)
}

// OpenExistingStoreAdminDb opens an already-configured store.db without creating directories or files on disk.
func OpenExistingStoreAdminDb(dataDir, owner, repo string) (*StoreAdminDb, error) {
	return openStoreAdminDb(dataDir, owner, repo, false)
}

func openStoreAdminDb(dataDir, owner, repo string, create bool) (*StoreAdminDb, error) {
	slug, err := StoreAdminSlug(owner, repo)
	if err != nil {
		return nil, err
	}
	storeDir := filepath.Join(dataDir, storeAdminDirName, slug)
	dbPath := filepath.Join(storeDir, storeAdminDbFilename)
	if !create {
		info, statErr := os.Stat(dbPath)
		if errors.Is(statErr, os.ErrNotExist) {
			return nil, fault.NotFound
		}
		if statErr != nil {
			return nil, statErr
		}
		if info.IsDir() {
			return nil, fault.NotFound
		}
	} else {
		for _, sub := range []string{storeDir, filepath.Join(storeDir, "ipa"), filepath.Join(storeDir, "icons")} {
			if err := os.MkdirAll(sub, 0o700); err != nil {
				return nil, err
			}
		}
	}
	conn, err := sql.Open("sqlite", dbPath+connectionPragmas)
	if err != nil {
		return nil, err
	}
	conn.SetMaxOpenConns(1)
	s := &StoreAdminDb{conn: conn, dir: storeDir}
	if err := s.prepare(context.Background(), owner, repo); err != nil {
		conn.Close()
		return nil, err
	}
	if err := os.Chmod(dbPath, 0o600); err != nil {
		conn.Close()
		return nil, err
	}
	return s, nil
}

func (d *StoreAdminDb) Close() error { return d.conn.Close() }

func (d *StoreAdminDb) Dir() string { return d.dir }

func (d *StoreAdminDb) IpaDir() string { return filepath.Join(d.dir, "ipa") }

func (d *StoreAdminDb) IconsDir() string { return filepath.Join(d.dir, "icons") }

func (d *StoreAdminDb) prepare(ctx context.Context, owner, repo string) error {
	var version int
	if err := d.conn.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version); err != nil {
		return err
	}
	if version > storeAdminSchemaVer {
		return fmt.Errorf("store-admin database schema %d is newer than this build", version)
	}
	tx, err := d.conn.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if version == 0 {
		const schema = `
CREATE TABLE IF NOT EXISTS store_meta (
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
 latest_index_yaml BLOB,
 synced_at TEXT NOT NULL DEFAULT '',
 local_dirty INTEGER NOT NULL DEFAULT 0,
 pending_json BLOB
);
CREATE TABLE IF NOT EXISTS version_meta (
 bundle_id TEXT NOT NULL,
 cd_hash TEXT NOT NULL,
 app_id INTEGER NOT NULL DEFAULT 0,
 name TEXT NOT NULL DEFAULT '',
 artist_name TEXT NOT NULL DEFAULT '',
 artist_id INTEGER NOT NULL DEFAULT 0,
 icon TEXT NOT NULL DEFAULT '',
 PRIMARY KEY(bundle_id,cd_hash)
);
PRAGMA user_version = 2;`
		if _, err := tx.ExecContext(ctx, schema); err != nil {
			return err
		}
	} else if version == 1 {
		const migrate = `
ALTER TABLE store_meta ADD COLUMN latest_index_yaml BLOB;
ALTER TABLE store_meta DROP COLUMN diff_json;
PRAGMA user_version = 2;`
		if _, err := tx.ExecContext(ctx, migrate); err != nil {
			return err
		}
	}
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO store_meta(id,owner,repo) VALUES(1,?,?) ON CONFLICT(id) DO UPDATE SET owner=excluded.owner, repo=excluded.repo`,
		owner, repo,
	); err != nil {
		return err
	}
	return tx.Commit()
}

// LoadState returns the current persisted state for this store repository.
func (d *StoreAdminDb) LoadState(ctx context.Context) (StoreAdminState, error) {
	var st StoreAdminState
	var dirty int
	err := d.conn.QueryRowContext(ctx,
		`SELECT owner,repo,sealed_token,draft_release_id,draft_tag,draft_url,latest_tag,latest_url,index_yaml,latest_index_yaml,synced_at,local_dirty,pending_json FROM store_meta WHERE id=1`,
	).Scan(&st.Owner, &st.Repo, &st.SealedToken, &st.DraftReleaseId, &st.DraftTag, &st.DraftUrl, &st.LatestTag, &st.LatestUrl, &st.IndexYaml, &st.LatestIndexYaml, &st.SyncedAt, &dirty, &st.PendingJson)
	st.LocalDirty = dirty != 0
	return st, err
}

// SaveToken stores an encrypted GitHub PAT for this repository.
func (d *StoreAdminDb) SaveToken(ctx context.Context, sealed []byte) error {
	_, err := d.conn.ExecContext(ctx, `UPDATE store_meta SET sealed_token=? WHERE id=1`, sealed)
	return err
}

// DeleteToken clears any stored GitHub PAT for this repository.
func (d *StoreAdminDb) DeleteToken(ctx context.Context) error {
	_, err := d.conn.ExecContext(ctx, `UPDATE store_meta SET sealed_token=NULL WHERE id=1`)
	return err
}

// SaveSyncState updates the synced GitHub release pointers, cached index.yaml, and latest release index.yaml, clearing local staging flags.
func (d *StoreAdminDb) SaveSyncState(ctx context.Context, draftReleaseId int64, draftTag, draftUrl, latestTag, latestUrl string, indexYaml, latestIndexYaml []byte, syncedAt string) error {
	_, err := d.conn.ExecContext(ctx,
		`UPDATE store_meta SET draft_release_id=?,draft_tag=?,draft_url=?,latest_tag=?,latest_url=?,index_yaml=?,latest_index_yaml=?,synced_at=?,local_dirty=0,pending_json=NULL WHERE id=1`,
		draftReleaseId, draftTag, draftUrl, latestTag, latestUrl, indexYaml, latestIndexYaml, syncedAt,
	)
	return err
}

// SaveLatestIndex caches the last published release's index.yaml without touching local working state.
func (d *StoreAdminDb) SaveLatestIndex(ctx context.Context, latestIndexYaml []byte) error {
	_, err := d.conn.ExecContext(ctx, `UPDATE store_meta SET latest_index_yaml=? WHERE id=1`, latestIndexYaml)
	return err
}

// SaveDraftPointer records the GitHub draft release identity without touching local staging flags or pending changes.
func (d *StoreAdminDb) SaveDraftPointer(ctx context.Context, draftReleaseId int64, draftTag, draftUrl string) error {
	_, err := d.conn.ExecContext(ctx,
		`UPDATE store_meta SET draft_release_id=?,draft_tag=?,draft_url=? WHERE id=1`,
		draftReleaseId, draftTag, draftUrl,
	)
	return err
}

// SaveLocalState stores local staged edits to index.yaml and pending asset operations without touching remote sync pointers.
func (d *StoreAdminDb) SaveLocalState(ctx context.Context, indexYaml, pendingJson []byte, dirty bool) error {
	dirtyInt := 0
	if dirty {
		dirtyInt = 1
	}
	_, err := d.conn.ExecContext(ctx,
		`UPDATE store_meta SET index_yaml=?,pending_json=?,local_dirty=? WHERE id=1`,
		indexYaml, pendingJson, dirtyInt,
	)
	return err
}

// BackfillVersionMeta records historical version metadata only when absent, in a single transaction,
// so syncing newer releases does not overwrite older versions' names or icons.
func (d *StoreAdminDb) BackfillVersionMeta(ctx context.Context, items []StoreVersionMeta) error {
	if len(items) == 0 {
		return nil
	}
	tx, err := d.conn.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	stmt, err := tx.PrepareContext(ctx,
		`INSERT INTO version_meta(bundle_id,cd_hash,app_id,name,artist_name,artist_id,icon) VALUES(?,?,?,?,?,?,?)
		 ON CONFLICT(bundle_id,cd_hash) DO NOTHING`,
	)
	if err != nil {
		return err
	}
	defer stmt.Close()
	for _, meta := range items {
		if _, err := stmt.ExecContext(ctx, meta.BundleId, meta.CdHash, int64(meta.AppId), meta.Name, meta.ArtistName, int64(meta.ArtistId), meta.Icon); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// UpsertVersionMeta stores or updates cached metadata for a single (bundleId, cdHash) build.
func (d *StoreAdminDb) UpsertVersionMeta(ctx context.Context, meta StoreVersionMeta) error {
	_, err := d.conn.ExecContext(ctx,
		`INSERT INTO version_meta(bundle_id,cd_hash,app_id,name,artist_name,artist_id,icon) VALUES(?,?,?,?,?,?,?)
		 ON CONFLICT(bundle_id,cd_hash) DO UPDATE SET app_id=excluded.app_id, name=excluded.name, artist_name=excluded.artist_name, artist_id=excluded.artist_id, icon=excluded.icon`,
		meta.BundleId, meta.CdHash, int64(meta.AppId), meta.Name, meta.ArtistName, int64(meta.ArtistId), meta.Icon,
	)
	return err
}

// LookupVersionMeta returns cached metadata for (bundleId, cdHash), or ok=false if absent.
func (d *StoreAdminDb) LookupVersionMeta(ctx context.Context, bundleId, cdHash string) (StoreVersionMeta, bool, error) {
	var meta StoreVersionMeta
	var appId int64
	var artistId int64
	err := d.conn.QueryRowContext(ctx,
		`SELECT bundle_id,cd_hash,app_id,name,artist_name,artist_id,icon FROM version_meta WHERE bundle_id=? AND cd_hash=?`,
		bundleId, cdHash,
	).Scan(&meta.BundleId, &meta.CdHash, &appId, &meta.Name, &meta.ArtistName, &artistId, &meta.Icon)
	if errors.Is(err, sql.ErrNoRows) {
		return StoreVersionMeta{}, false, nil
	}
	if err != nil {
		return StoreVersionMeta{}, false, err
	}
	if appId > 0 {
		meta.AppId = uint64(appId)
	}
	if artistId > 0 {
		meta.ArtistId = uint64(artistId)
	}
	return meta, true, nil
}

// ListStoreAdminRepos discovers all configured store workspaces under <dataDir>/store-admin/.
func ListStoreAdminRepos(dataDir string) ([]wire.StoreRepoRef, error) {
	root := filepath.Join(dataDir, storeAdminDirName)
	entries, err := os.ReadDir(root)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []wire.StoreRepoRef
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		dbPath := filepath.Join(root, entry.Name(), storeAdminDbFilename)
		if _, err := os.Stat(dbPath); err != nil {
			continue
		}
		ref, ok := readStoreRef(dbPath, entry.Name())
		if ok {
			out = append(out, ref)
		}
	}
	slices.SortFunc(out, func(a, b wire.StoreRepoRef) int {
		if c := strings.Compare(a.Owner, b.Owner); c != 0 {
			return c
		}
		return strings.Compare(a.Repo, b.Repo)
	})
	return out, nil
}

// DeleteStoreAdminDir removes the local store-admin workspace directory for owner/repo.
func DeleteStoreAdminDir(dataDir, owner, repo string) error {
	slug, err := StoreAdminSlug(owner, repo)
	if err != nil {
		return err
	}
	return os.RemoveAll(filepath.Join(dataDir, storeAdminDirName, slug))
}

func readStoreRef(dbPath, slug string) (wire.StoreRepoRef, bool) {
	conn, err := sql.Open("sqlite", dbPath+"?mode=ro&_pragma=busy_timeout(5000)")
	if err == nil {
		conn.SetMaxOpenConns(1)
		defer conn.Close()
		var owner, repo string
		if scanErr := conn.QueryRow(`SELECT owner,repo FROM store_meta WHERE id=1`).Scan(&owner, &repo); scanErr == nil && wire.ValidRepoPart(owner) && wire.ValidRepoPart(repo) {
			return wire.StoreRepoRef{Owner: owner, Repo: repo}, true
		}
	}
	owner, repo, ok := strings.Cut(slug, "__")
	if !ok || !wire.ValidRepoPart(owner) || !wire.ValidRepoPart(repo) {
		return wire.StoreRepoRef{}, false
	}
	return wire.StoreRepoRef{Owner: owner, Repo: repo}, true
}
