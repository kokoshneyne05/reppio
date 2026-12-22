package db

import (
	"database/sql"
	"strings"
	"testing"

	"appleseum/backend/internal/paging"
)

func TestCurrentQueryPlans(t *testing.T) {
	s := testStore(t)
	if _, err := s.conn.Exec(`INSERT INTO accounts(id) VALUES('fixture');
 WITH RECURSIVE n(i) AS (VALUES(1) UNION ALL SELECT i+1 FROM n WHERE i<1000)
 INSERT INTO catalog(id,account_id,app_id,name,delisted,purchased_at)
 SELECT printf('%08d',i),'fixture',i,'Fixture',0,'2026-11-01' FROM n;
 INSERT INTO packages(id,account_id,app_id,name,created_at,bundle,version_id,cd_hash,blob_sha256,cache_trusted,size)
 VALUES('fixture','fixture',1,'Fixture','','com.example.fixture','100','cd1234','aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa',1,10)`); err != nil {
		t.Fatal(err)
	}
	scope := Scope{Owner: "fixture", Public: true}
	catalog := list{columns: "app_id," + scope.catalogSize(), source: "catalog", where: "WHERE account_id=?", filter: []any{scope.Owner}}
	query, args := catalog.pageSql(scope.catalogSorts()["purchasedAt"], true, paging.Page{Limit: 5})
	assertQueryPlan(t, s.conn, query, args, "catalog_purchased", "packages_account_app")
	for _, back := range []bool{false, true} {
		query, args := versionPageSql(scope, 1, paging.Page{Limit: 5, After: &paging.Key{Id: "5", Value: 5}, Back: back})
		assertQueryPlan(t, s.conn, query, args, "app_versions_position")
	}
	assertQueryPlan(t, s.conn, duplicateShareSql, []any{"fixture", "", 1, jsonArray[string]{"fixture"}}, "share_packages_package")
	assertQueryPlan(t, s.conn, "SELECT DISTINCT icon FROM app_assets", nil, "app_assets_icon")
	assertQueryPlan(t, s.conn, "SELECT app_id,is_ios FROM app_platforms WHERE account_id=?", []any{"fixture"}, "app_platforms")
	assertQueryPlan(t, s.conn, "SELECT EXISTS(SELECT 1 FROM packages WHERE blob_sha256=? AND blob_sha256!='')", []any{strings.Repeat("a", 64)}, "packages_blob_sha256")
	assertQueryPlan(t, s.conn, "SELECT blob_sha256,cd_hash,bundle,version,display_version,minimum_os,released_at,version_id,size,cache_trusted FROM packages WHERE size IS NOT NULL AND cache_trusted=1 AND app_id=? AND version_id=? AND version_id!='' AND blob_sha256!='' ORDER BY id DESC LIMIT 1", []any{int64(1), "100"}, "packages_trusted_app_version")
	assertQueryPlan(t, s.conn, "SELECT blob_sha256,cd_hash,bundle,version,display_version,minimum_os,released_at,version_id,size,cache_trusted FROM packages WHERE size IS NOT NULL AND cache_trusted=1 AND bundle=? AND cd_hash=? AND cd_hash!='' AND blob_sha256!='' ORDER BY id DESC LIMIT 1", []any{"com.example.fixture", "cd1234"}, "packages_trusted_bundle_cdhash")
}

func assertQueryPlan(t *testing.T, db *sql.DB, query string, args []any, indexes ...string) {
	t.Helper()
	rows, err := db.Query("EXPLAIN QUERY PLAN "+query, args...)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var plan []string
	for rows.Next() {
		var id, parent, unused int
		var detail string
		if err := rows.Scan(&id, &parent, &unused, &detail); err != nil {
			t.Fatal(err)
		}
		plan = append(plan, detail)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	text := strings.Join(plan, "\n")
	if strings.Contains(text, "TEMP B-TREE") {
		t.Fatalf("hot query sorts into a temporary tree:\n%s", text)
	}
	for _, index := range indexes {
		if !strings.Contains(text, index) {
			t.Fatalf("hot query does not use %s:\n%s", index, text)
		}
	}
}
