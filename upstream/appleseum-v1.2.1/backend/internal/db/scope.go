package db

import "appleseum/backend/internal/wire"

// Scope is what one requester may see: their own rows, or more in local,
// shared-library and service modes. Lists and actions apply the same rules.
type Scope struct {
	Owner                          string
	Public, Service, SharedLibrary bool
}

// shared reports whether published files of every owner are visible.
func (s Scope) shared() bool { return !s.Public || s.SharedLibrary }

// ManagesAll reports whether files of every owner may be changed.
func (s Scope) ManagesAll() bool { return !s.Public || s.Service }

// Owns reports whether a row of this owner may be changed.
func (s Scope) Owns(owner string) bool { return s.ManagesAll() || owner == s.Owner }

func (s Scope) libraryFilter(mine bool) (string, []any) {
	switch {
	case s.Service:
		return "WHERE 1=1", nil
	case !s.shared():
		return "WHERE account_id=?", []any{s.Owner}
	case mine && s.Public:
		return "WHERE account_id=?", []any{s.Owner}
	}
	return "WHERE (account_id=? OR status=?)", []any{s.Owner, wire.Done}
}

func (s Scope) readyFilter(mine bool) (string, []any) {
	switch {
	case s.Service:
		return "WHERE 1=1", nil
	case !s.shared():
		return "WHERE account_id=?", []any{s.Owner}
	case mine && s.Public:
		return "WHERE account_id=?", []any{s.Owner}
	}
	return "WHERE 1=1", nil
}

func (s Scope) transferFilter() (string, []any) {
	if s.Service {
		return "WHERE status NOT IN ('done','canceled')", nil
	}
	return "WHERE status NOT IN ('done','canceled') AND account_id=?", []any{s.Owner}
}

func (s Scope) catalogPackages() string {
	query := "FROM ready_packages f WHERE f.app_id=catalog.app_id"
	if !s.shared() {
		query += " AND f.account_id=catalog.account_id"
	}
	return query
}

// catalogSize is the newest visible IPA size, so display, sorting and cursors agree.
func (s Scope) catalogSize() string {
	return "COALESCE((SELECT f.size " + s.catalogPackages() + " ORDER BY f.id DESC LIMIT 1),catalog.size)"
}

// packageIconSql resolves an icon for a grouped or ready package row, falling
// back cross-account only in shared or service modes where CanReadIcon authorizes it.
func (s Scope) packageIconSql(alias string) string {
	own := "(SELECT icon FROM app_assets a WHERE a.account_id=" + alias + ".account_id AND a.app_id=" + alias + ".app_id)"
	if !s.shared() && !s.Service {
		return "COALESCE(" + own + ",'')"
	}
	fallback := "CASE WHEN " + alias + ".app_id>0 THEN (SELECT a.icon FROM app_assets a WHERE a.app_id=" + alias + ".app_id AND EXISTS(SELECT 1 FROM ready_packages f WHERE f.account_id=a.account_id AND f.app_id=a.app_id) ORDER BY a.account_id LIMIT 1) ELSE '' END"
	return "COALESCE(" + own + "," + fallback + ",'')"
}

func (s Scope) savedVersionSql(appExpr, ownerExpr, versionExpr string) string {
	readyFilter := "f.app_id=" + appExpr
	if !s.shared() {
		readyFilter += " AND f.account_id=" + ownerExpr
	}
	return "EXISTS(SELECT 1 FROM ready_packages f WHERE " + readyFilter +
		" AND (f.version_id=" + versionExpr +
		" OR EXISTS(SELECT 1 FROM downloads d WHERE d.package_id=f.id AND d.version_id=" + versionExpr + ")" +
		" OR (f.version_id='' AND EXISTS(SELECT 1 FROM app_versions v WHERE v.account_id=" + ownerExpr + " AND v.app_id=" + appExpr + " AND v.version_id=" + versionExpr +
		" AND v.version!='' AND f.shown_version=v.version AND (v.build='' OR f.version=v.build)))))"
}

// catalogDownloadableVersion checks whether a catalog item can be queued for the
// requested versionId (empty means latest, resolved later by the worker).
func (s Scope) catalogDownloadableVersion(versionParam string) string {
	return "(" + versionParam + "='' OR NOT " + s.savedVersionSql("catalog.app_id", "catalog.account_id", versionParam) + ")" +
		" AND NOT EXISTS(SELECT 1 FROM transfers j WHERE j.account_id=catalog.account_id AND j.app_id=catalog.app_id AND j.version_id=" + versionParam + " AND j.status IN " + activeStatuses + ")"
}

// versionInLibrarySql builds a SQL predicate testing whether a ready package in scope
// matches (appExpr, ownerExpr, versionIdExpr, displayExpr, buildExpr).
func (s Scope) versionInLibrarySql(appExpr, ownerExpr, versionIdExpr, displayExpr, buildExpr string) string {
	query := "SELECT 1 FROM ready_packages f WHERE f.app_id=" + appExpr
	if !s.shared() {
		query += " AND f.account_id=" + ownerExpr
	}
	query += " AND ((" + versionIdExpr + "!='' AND (f.version_id=" + versionIdExpr +
		" OR EXISTS(SELECT 1 FROM downloads d WHERE d.package_id=f.id AND d.version_id=" + versionIdExpr + ")))" +
		" OR ((f.version_id='' OR " + versionIdExpr + "='') AND " + displayExpr + "!='' AND f.shown_version=" + displayExpr +
		" AND (" + buildExpr + "='' OR f.version=" + buildExpr + ")))"
	return "EXISTS(" + query + ")"
}
