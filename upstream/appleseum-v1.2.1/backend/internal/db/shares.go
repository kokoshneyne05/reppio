package db

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"strings"

	"appleseum/backend/internal/fault"
	"appleseum/backend/internal/wire"
)

const (
	duplicateShareSql = `SELECT 1 FROM share_packages candidate
 JOIN shares s ON s.id=candidate.share_id
 WHERE candidate.package_id=? AND s.target_dsid=?
 AND (SELECT count(*) FROM share_packages WHERE share_id=candidate.share_id)=?
 AND NOT EXISTS(SELECT 1 FROM share_packages sp WHERE sp.share_id=candidate.share_id
 AND sp.package_id NOT IN (SELECT value FROM json_each(?)))`
)

// Only the service account sees other owners, so only it sorts by owner.
func (s Scope) shareSorts() map[string]sortKey {
	sorts := map[string]sortKey{
		"name":      {expr: "name COLLATE APP_TEXT"},
		"createdAt": {expr: "created_at"},
		"count":     {expr: "count", numeric: true},
	}
	if s.Service {
		sorts["owner"] = sortKey{expr: "owner_name COLLATE APP_TEXT"}
	}
	return sorts
}

func (d *Db) shareFilter(scope Scope, query string) (string, []any) {
	where, args := "WHERE 1=1", []any{}
	if scope.Public && !scope.Service {
		where, args = "WHERE owner_id=?", []any{scope.Owner}
	}
	if query != "" {
		owners, ownerArgs := searchIds(shareSearch, query)
		packages, packageArgs := searchIds(packageSearch, query)
		extraConds, extraArgs := d.extraPackageSearchPredicates("p", query)
		if len(extraConds) == 0 {
			where += " AND (id IN (" + owners + ") OR id IN (SELECT share_id FROM share_packages WHERE package_id IN (" + packages + ")))"
			args = slices.Concat(args, ownerArgs, packageArgs)
		} else {
			pkgConds := append([]string{"p.id IN (" + packages + ")"}, extraConds...)
			where += " AND (id IN (" + owners + ") OR id IN (SELECT sp.share_id FROM share_packages sp JOIN packages p ON p.id=sp.package_id WHERE " + strings.Join(pkgConds, " OR ") + "))"
			args = slices.Concat(args, ownerArgs, packageArgs, extraArgs)
		}
	}
	return where, args
}

func (d *Db) shareListCte() (string, []any) {
	dispExpr, dispArgs := d.packageDisplayNameExpr("cand")
	cte := `WITH resolved_share_list AS (
  SELECT s.id,s.owner_id,s.owner_name,s.target_account,s.created_at,
   (SELECT count(*) FROM share_packages sp WHERE sp.share_id=s.id) AS count,
   (` + dispExpr + `) AS name,COALESCE(a.icon,'') AS icon
  FROM shares s
  JOIN packages cand ON cand.id=(SELECT sp.package_id FROM share_packages sp JOIN packages cand ON cand.id=sp.package_id
   WHERE sp.share_id=s.id ORDER BY (` + dispExpr + `) COLLATE APP_TEXT, cand.id LIMIT 1)
  LEFT JOIN app_assets a ON a.account_id=cand.account_id AND a.app_id=cand.app_id
 )`
	return cte, slices.Concat(dispArgs, dispArgs)
}

func scanShare(row scanner) (wire.Share, error) {
	item := wire.Share{Items: []wire.ShareItem{}}
	return item, row.Scan(&item.Id, &item.Name, &item.Icon, &item.Count, &item.Owner, &item.TargetAccount, &item.CreatedAt)
}

func (d *Db) Shares(ctx context.Context, scope Scope, q Query) (wire.SharePage, error) {
	where, filter := d.shareFilter(scope, q.Search)
	cte, cteArgs := d.shareListCte()
	return readPage(ctx, d.conn, list{
		cte:     cte,
		cteArgs: cteArgs,
		columns: "id,name,icon,count,owner_name,target_account,created_at",
		source:  "resolved_share_list", where: where, filter: filter, sorts: scope.shareSorts(),
	}, q, func(item *wire.Share) ([]any, *string) {
		return []any{&item.Id, &item.Name, &item.Icon, &item.Count, &item.Owner, &item.TargetAccount, &item.CreatedAt}, &item.Cursor
	})
}

func (d *Db) Share(ctx context.Context, scope Scope, id string) (wire.Share, error) {
	where, args := d.shareFilter(scope, "")
	cte, cteArgs := d.shareListCte()
	item, err := scanShare(d.conn.QueryRowContext(ctx, cte+" SELECT id,name,icon,count,owner_name,target_account,created_at FROM resolved_share_list "+where+" AND id=?", slices.Concat(cteArgs, args, []any{id})...))
	return item, found(err)
}

func (d *Db) SelectShares(ctx context.Context, scope Scope, query string) ([]string, error) {
	where, args := d.shareFilter(scope, query)
	ids, err := collect(ctx, d.conn, value[string], "SELECT id FROM shares "+where+" ORDER BY id LIMIT ?", append(args, wire.MaxSelectionSize+1)...)
	if err == nil && len(ids) > wire.MaxSelectionSize {
		return nil, fault.SelectionTooLarge
	}
	return ids, err
}

func (d *Db) ShareCount(ctx context.Context, scope Scope) (int64, error) {
	where, args := d.shareFilter(scope, "")
	return value[int64](d.conn.QueryRowContext(ctx, "SELECT count(*) FROM shares "+where, args...))
}

type SharePackageRow struct {
	ShareId     string
	Id          string
	Name        string
	DisplayName string
	Bundle      string
	Source      wire.PackageSource
	SourceStore string
	Version     string
	MinimumOs   string
	ReleasedAt  string
	Icon        string
}

// SharePackages loads the packages of multiple shares ordered identically to share_list.
func (d *Db) SharePackages(ctx context.Context, shareIds []string) (map[string][]SharePackageRow, error) {
	out := make(map[string][]SharePackageRow, len(shareIds))
	if len(shareIds) == 0 {
		return out, nil
	}
	dispExpr, dispArgs := d.packageDisplayNameExpr("p")
	rows, err := collect(ctx, d.conn, func(row scanner) (SharePackageRow, error) {
		var r SharePackageRow
		return r, row.Scan(&r.ShareId, &r.Id, &r.Name, &r.DisplayName, &r.Bundle, &r.Source, &r.SourceStore, &r.Version, &r.MinimumOs, &r.ReleasedAt, &r.Icon)
	}, `SELECT sp.share_id,p.id,p.name,`+dispExpr+` AS display_name,p.bundle,
  CASE WHEN p.source!='' THEN p.source WHEN p.app_id>0 THEN 'appstore' ELSE 'import' END,
  p.source_store,COALESCE(NULLIF(p.display_version,''),p.version),p.minimum_os,p.released_at,
  COALESCE((SELECT a.icon FROM app_assets a WHERE a.account_id=p.account_id AND a.app_id=p.app_id),'')
 FROM share_packages sp
 JOIN packages p ON p.id=sp.package_id
 WHERE sp.share_id IN (SELECT value FROM json_each(?))
 ORDER BY display_name COLLATE APP_TEXT, p.id`, slices.Concat(dispArgs, []any{jsonArray[string](shareIds)})...)
	if err != nil {
		return nil, err
	}
	for _, r := range rows {
		out[r.ShareId] = append(out[r.ShareId], r)
	}
	return out, nil
}

type NewShare struct {
	Id, SessionId, Owner, Name string
	TargetDsid, TargetAccount  string
	Packages                   []string
	Limit                      int64
	Sinfs                      map[string]map[string][]byte
}

// CreateShare checks the duplicate and the owner's limit in the same transaction as the insert.
func (d *Db) CreateShare(ctx context.Context, share NewShare) error {
	return d.tx(ctx, func(tx *sql.Tx) error {
		duplicate, err := exists(ctx, tx, duplicateShareSql, share.Packages[0], share.TargetDsid, len(share.Packages), jsonArray[string](share.Packages))
		if err != nil {
			return err
		}
		if duplicate {
			return fault.SharingDuplicate
		}
		count, err := value[int64](tx.QueryRowContext(ctx, "SELECT count(*) FROM shares WHERE owner_id=?", share.Owner))
		if err != nil {
			return err
		}
		if count >= share.Limit {
			return fault.SharingLimit
		}
		if _, err = tx.ExecContext(ctx, "INSERT INTO shares(id,created_at,creator_session_id,owner_id,owner_name,target_dsid,target_account) VALUES(?,?,?,?,?,?,?)", share.Id, now(), share.SessionId, share.Owner, share.Name, share.TargetDsid, share.TargetAccount); err != nil {
			return err
		}
		n, err := changed(ctx, tx, "INSERT INTO share_packages(share_id,package_id) SELECT ?,id FROM ready_packages WHERE id IN (SELECT value FROM json_each(?))", share.Id, jsonArray[string](share.Packages))
		if err != nil {
			return err
		}
		if n != int64(len(share.Packages)) {
			return fault.MissingPackage
		}
		for pkgId, byPath := range share.Sinfs {
			if len(byPath) == 0 {
				continue
			}
			if err = saveShareSinfsTx(ctx, tx, share.Id, pkgId, byPath); err != nil {
				return err
			}
		}
		return nil
	})
}

// ClearShares ends every share. It also drops package rows whose share is
// already gone, which a connection without foreign keys could once leave.
func (d *Db) ClearShares(ctx context.Context) error {
	_, err := d.conn.ExecContext(ctx, "DELETE FROM share_package_sinfs; DELETE FROM share_packages; DELETE FROM shares")
	return err
}

// ExpireShares removes shares by id regardless of owner.
func (d *Db) ExpireShares(ctx context.Context, ids []string) (int64, error) {
	if len(ids) == 0 {
		return 0, nil
	}
	return changed(ctx, d.conn, "DELETE FROM shares WHERE id IN (SELECT value FROM json_each(?))", jsonArray[string](ids))
}

// StopShares ends the selected shares. Stopping one that already ended is not
// an error; naming another owner's share is, as if it did not exist.
func (d *Db) StopShares(ctx context.Context, scope Scope, input wire.Selection) error {
	if f := input.Filter; f != nil {
		where, args := d.shareFilter(scope, f.Query)
		_, err := d.conn.ExecContext(ctx, "DELETE FROM shares "+where, args...)
		return err
	}
	where, args := d.shareFilter(scope, "")
	ids := jsonArray[string](input.Ids)
	return d.tx(ctx, func(tx *sql.Tx) error {
		if scope.Public && !scope.Service {
			foreign, err := exists(ctx, tx, "SELECT 1 FROM shares WHERE owner_id!=? AND id IN (SELECT value FROM json_each(?))", scope.Owner, ids)
			if err != nil {
				return err
			}
			if foreign {
				return fault.NotFound
			}
		}
		_, err := tx.ExecContext(ctx, "DELETE FROM shares "+where+" AND id IN (SELECT value FROM json_each(?))", append(args, ids)...)
		return err
	})
}

type HostedFile struct {
	Id, Bundle, Version, Name string
	DisplayName               string
	Source                    wire.PackageSource
	SourceStore               string
	Icon                      string
	BlobSha256                string
	Size                      int64
}

func scanHostedFile(row scanner) (HostedFile, error) {
	var f HostedFile
	return f, row.Scan(&f.Id, &f.Bundle, &f.Version, &f.Name, &f.DisplayName, &f.Source, &f.SourceStore, &f.Icon, &f.BlobSha256, &f.Size)
}

func (d *Db) hostedFileQuery(where string) (string, []any) {
	dispExpr, dispArgs := d.packageDisplayNameExpr("p")
	query := `SELECT p.id,p.bundle,p.version,p.name,` + dispExpr + ` AS display_name,
  CASE WHEN p.source!='' THEN p.source WHEN p.app_id>0 THEN 'appstore' ELSE 'import' END,
  p.source_store,
  COALESCE((SELECT a.icon FROM app_assets a WHERE a.account_id=p.account_id AND a.app_id=p.app_id),''),
  p.blob_sha256,p.size
 FROM ready_packages p
 JOIN share_packages sp ON sp.package_id=p.id
 WHERE ` + where
	return query, dispArgs
}

func (d *Db) HostedFiles(ctx context.Context, shareId string) ([]HostedFile, error) {
	query, dispArgs := d.hostedFileQuery("sp.share_id=? ORDER BY display_name COLLATE APP_TEXT, p.id")
	return collect(ctx, d.conn, scanHostedFile, query, slices.Concat(dispArgs, []any{shareId})...)
}

func (d *Db) HostedPackage(ctx context.Context, shareId, fileId string) (HostedFile, error) {
	query, dispArgs := d.hostedFileQuery("sp.share_id=? AND sp.package_id=?")
	item, err := scanHostedFile(d.conn.QueryRowContext(ctx, query, slices.Concat(dispArgs, []any{shareId, fileId})...))
	return item, found(err)
}

// HostedPackageBlob returns the blob hash of a package while the share includes it.
func (d *Db) HostedPackageBlob(ctx context.Context, shareId, fileId string) (string, error) {
	blobSha256, err := value[string](d.conn.QueryRowContext(ctx, "SELECT p.blob_sha256 FROM ready_packages p JOIN share_packages sp ON sp.package_id=p.id WHERE sp.share_id=? AND sp.package_id=?", shareId, fileId))
	if errors.Is(err, sql.ErrNoRows) {
		return "", fault.NotFound
	}
	return blobSha256, err
}
