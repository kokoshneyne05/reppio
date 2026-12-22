-- Store index projection for grouping mimicry bundles into products, search by product/aliases, and live metadata lookup.
CREATE TABLE store_index_bundles (
 store_id TEXT NOT NULL,
 bundle_id TEXT NOT NULL,
 product_id TEXT NOT NULL DEFAULT '',
 display_name TEXT NOT NULL DEFAULT '',
 search_norm TEXT NOT NULL DEFAULT '',
 search_compact TEXT NOT NULL DEFAULT '',
 PRIMARY KEY(store_id, bundle_id)
);
CREATE INDEX store_index_bundles_bundle ON store_index_bundles(bundle_id);

DROP VIEW library;
DROP VIEW transfers;

CREATE VIEW transfers AS
 SELECT p.id,p.account_id,p.app_id,p.name,p.created_at,d.session_id,d.version_id,d.status,d.received,d.total,d.speed,d.error,
  CASE WHEN p.source!='' THEN p.source WHEN p.app_id>0 THEN 'appstore' ELSE 'import' END AS source,
  p.source_store,d.store_bundle AS bundle
 FROM downloads d JOIN packages p ON p.id=d.package_id;

CREATE VIEW library AS
 SELECT id,account_id,app_id,name,shown_version AS version,minimum_os,size,created_at,
  'done' AS status,size AS received,size AS total,0 AS speed,'' AS error,source,source_store,bundle
 FROM ready_packages
 UNION ALL
 SELECT id,account_id,app_id,name,'','',total,created_at,status,received,total,speed,error,source,source_store,bundle
 FROM transfers WHERE status NOT IN ('done','canceled');

UPDATE table_preferences SET sort='name', direction='asc'
 WHERE resource='store' AND sort NOT IN ('name','releasedAt','size');

PRAGMA user_version=4;
