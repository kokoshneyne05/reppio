ALTER TABLE packages ADD COLUMN blob_sha256 TEXT NOT NULL DEFAULT '';
ALTER TABLE packages ADD COLUMN cache_trusted INTEGER NOT NULL DEFAULT 0 CHECK(cache_trusted IN (0,1));

CREATE INDEX packages_blob_sha256 ON packages(blob_sha256) WHERE blob_sha256!='';
CREATE INDEX packages_trusted_app_version ON packages(app_id,version_id,id) WHERE size IS NOT NULL AND cache_trusted=1 AND version_id!='';
CREATE INDEX packages_trusted_bundle_cdhash ON packages(bundle,cd_hash,id) WHERE size IS NOT NULL AND cache_trusted=1 AND cd_hash!='';

DROP VIEW library;
DROP VIEW ready_packages;

CREATE VIEW ready_packages AS
 SELECT id,account_id,app_id,name,created_at,bundle,version,display_version,minimum_os,size,version_id,released_at,
  CASE WHEN source!='' THEN source WHEN app_id>0 THEN 'appstore' ELSE 'import' END AS source,
  source_store,cd_hash,blob_sha256,cache_trusted,
  COALESCE(NULLIF(display_version,''),version) AS shown_version
 FROM packages WHERE size IS NOT NULL;

CREATE VIEW library AS
 SELECT id,account_id,app_id,name,shown_version AS version,minimum_os,size,created_at,
  'done' AS status,size AS received,size AS total,0 AS speed,'' AS error,source,source_store,bundle,blob_sha256
 FROM ready_packages
 UNION ALL
 SELECT id,account_id,app_id,name,'','',total,created_at,status,received,total,speed,error,source,source_store,bundle,'' AS blob_sha256
 FROM transfers WHERE status NOT IN ('done','canceled');

-- User-defined per-bundle metadata overrides for non-store library apps.
CREATE TABLE bundle_meta (
 bundle_id TEXT PRIMARY KEY,
 custom_name TEXT NOT NULL DEFAULT '',
 search_norm TEXT NOT NULL DEFAULT '',
 search_compact TEXT NOT NULL DEFAULT ''
);

PRAGMA user_version=5;
