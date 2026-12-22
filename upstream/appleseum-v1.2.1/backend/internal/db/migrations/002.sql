-- Account FairPlay DRM keyring sealed by the workspace's secret key.
CREATE TABLE drm_keys (
 session_id TEXT NOT NULL REFERENCES sessions(id) ON DELETE CASCADE,
 dsid TEXT NOT NULL,
 user_id INTEGER NOT NULL DEFAULT 0,
 label TEXT NOT NULL DEFAULT '',
 source TEXT NOT NULL DEFAULT 'auto' CHECK(source IN ('auto','imported','one_time')),
 key_ids TEXT NOT NULL DEFAULT '[]',
 secrets BLOB,
 status TEXT NOT NULL DEFAULT 'ready' CHECK(status IN ('absent','pending','ready','failed','limit_reached')),
 error TEXT NOT NULL DEFAULT '',
 updated_at TEXT NOT NULL DEFAULT '',
 PRIMARY KEY(session_id,dsid)
);
CREATE INDEX drm_keys_session_user ON drm_keys(session_id,user_id);

-- Pre-synthesized lightweight SINF blobs for active shares.
CREATE TABLE share_package_sinfs (
 share_id TEXT NOT NULL,
 package_id TEXT NOT NULL,
 sinf_path TEXT NOT NULL,
 sinf BLOB NOT NULL CHECK(length(sinf)>0),
 PRIMARY KEY(share_id,package_id,sinf_path),
 FOREIGN KEY(share_id,package_id) REFERENCES share_packages(share_id,package_id) ON DELETE CASCADE
);

-- Detected platform suitability (iOS vs Apple Silicon Mac) for App Store purchases.
CREATE TABLE app_platforms (
 account_id TEXT NOT NULL,
 app_id INTEGER NOT NULL,
 is_ios INTEGER NOT NULL CHECK(is_ios IN (0,1)),
 PRIMARY KEY(account_id,app_id)
);

ALTER TABLE sessions ADD COLUMN password_saved INTEGER NOT NULL DEFAULT 0 CHECK(password_saved IN (0,1));

ALTER TABLE shares ADD COLUMN target_dsid TEXT NOT NULL DEFAULT '';
ALTER TABLE shares ADD COLUMN target_account TEXT NOT NULL DEFAULT '';

DROP VIEW share_list;
CREATE VIEW share_list AS
 SELECT s.id,s.owner_id,s.owner_name,s.target_account,s.created_at,
  (SELECT count(*) FROM share_packages sp WHERE sp.share_id=s.id) AS count,
  p.name,COALESCE(a.icon,'') AS icon
 FROM shares s
 JOIN packages p ON p.id=(SELECT sp.package_id FROM share_packages sp JOIN packages candidate ON candidate.id=sp.package_id
  WHERE sp.share_id=s.id ORDER BY candidate.name COLLATE APP_TEXT,candidate.id LIMIT 1)
 LEFT JOIN app_assets a ON a.account_id=p.account_id AND a.app_id=p.app_id;

ALTER TABLE accounts DROP COLUMN profile;
ALTER TABLE accounts DROP COLUMN profile_error;
ALTER TABLE accounts DROP COLUMN profile_attempted_at;

ALTER TABLE packages ADD COLUMN version_id TEXT NOT NULL DEFAULT '';
ALTER TABLE packages ADD COLUMN released_at TEXT NOT NULL DEFAULT '';
ALTER TABLE packages ADD COLUMN source TEXT NOT NULL DEFAULT '' CHECK(source IN ('','appstore','store','import'));
ALTER TABLE packages ADD COLUMN source_store TEXT NOT NULL DEFAULT '';
ALTER TABLE packages ADD COLUMN cd_hash TEXT NOT NULL DEFAULT '';
UPDATE packages SET source=CASE WHEN app_id>0 THEN 'appstore' ELSE 'import' END WHERE source='';
CREATE INDEX packages_bundle_version ON packages(bundle,version,display_version,cd_hash) WHERE size IS NOT NULL;

ALTER TABLE app_versions ADD COLUMN released_at TEXT NOT NULL DEFAULT '';

ALTER TABLE downloads ADD COLUMN store_id TEXT NOT NULL DEFAULT '';
ALTER TABLE downloads ADD COLUMN store_url TEXT NOT NULL DEFAULT '';
ALTER TABLE downloads ADD COLUMN store_sha256 TEXT NOT NULL DEFAULT '';
ALTER TABLE downloads ADD COLUMN store_bundle TEXT NOT NULL DEFAULT '';
ALTER TABLE downloads ADD COLUMN store_version TEXT NOT NULL DEFAULT '';
ALTER TABLE downloads ADD COLUMN store_build TEXT NOT NULL DEFAULT '';
ALTER TABLE downloads ADD COLUMN store_min_os TEXT NOT NULL DEFAULT '';
ALTER TABLE downloads ADD COLUMN store_released_at TEXT NOT NULL DEFAULT '';
ALTER TABLE downloads ADD COLUMN store_cd_hash TEXT NOT NULL DEFAULT '';
ALTER TABLE downloads ADD COLUMN store_icon_path TEXT NOT NULL DEFAULT '';

DROP VIEW library;
DROP VIEW transfers;
DROP VIEW ready_packages;

CREATE VIEW ready_packages AS
 SELECT id,account_id,app_id,name,created_at,bundle,version,display_version,minimum_os,size,version_id,released_at,
  CASE WHEN source!='' THEN source WHEN app_id>0 THEN 'appstore' ELSE 'import' END AS source,
  source_store,cd_hash,
  COALESCE(NULLIF(display_version,''),version) AS shown_version
 FROM packages WHERE size IS NOT NULL;

CREATE VIEW transfers AS
 SELECT p.id,p.account_id,p.app_id,p.name,p.created_at,d.session_id,d.version_id,d.status,d.received,d.total,d.speed,d.error,
  CASE WHEN p.source!='' THEN p.source WHEN p.app_id>0 THEN 'appstore' ELSE 'import' END AS source
 FROM downloads d JOIN packages p ON p.id=d.package_id;

CREATE VIEW library AS
 SELECT id,account_id,app_id,name,shown_version AS version,minimum_os,size,created_at,
  'done' AS status,size AS received,size AS total,0 AS speed,'' AS error,source
 FROM ready_packages
 UNION ALL
 SELECT id,account_id,app_id,name,'','',total,created_at,status,received,total,speed,error,source
 FROM transfers WHERE status NOT IN ('done','canceled');

CREATE TABLE table_preferences_new (
 session_id TEXT NOT NULL,
 resource TEXT NOT NULL CHECK(resource IN ('catalog','store','library','shares')),
 sort TEXT NOT NULL,
 direction TEXT NOT NULL CHECK(direction IN ('asc','desc')),
 delisted INTEGER NOT NULL DEFAULT 0 CHECK(delisted IN (0,1)),
 mine INTEGER NOT NULL DEFAULT 0 CHECK(mine IN (0,1)),
 revision INTEGER NOT NULL DEFAULT 1 CHECK(revision>0),
 PRIMARY KEY(session_id,resource)
);
INSERT INTO table_preferences_new(session_id,resource,sort,direction,delisted,mine,revision)
 SELECT session_id,resource,sort,direction,delisted,mine,revision FROM table_preferences;
DROP TABLE table_preferences;
ALTER TABLE table_preferences_new RENAME TO table_preferences;
INSERT OR IGNORE INTO table_preferences(session_id,resource,sort,direction,delisted,mine)
 SELECT DISTINCT session_id,'store','name','asc',0,0 FROM table_preferences;

CREATE VIRTUAL TABLE search_words USING fts5(
 name, content='search_documents', content_rowid='id', tokenize='unicode61 remove_diacritics 0', prefix='2'
);
INSERT INTO search_words(search_words) VALUES('rebuild');

DROP TRIGGER search_documents_insert;
DROP TRIGGER search_documents_delete;
DROP TRIGGER search_documents_update;

CREATE TRIGGER search_documents_insert AFTER INSERT ON search_documents BEGIN
 INSERT INTO search_names(rowid,name) VALUES(new.id,new.name);
 INSERT INTO search_words(rowid,name) VALUES(new.id,new.name);
END;
CREATE TRIGGER search_documents_delete AFTER DELETE ON search_documents BEGIN
 INSERT INTO search_names(search_names,rowid,name) VALUES('delete',old.id,old.name);
 INSERT INTO search_words(search_words,rowid,name) VALUES('delete',old.id,old.name);
END;
CREATE TRIGGER search_documents_update AFTER UPDATE OF name ON search_documents
 WHEN old.name IS NOT new.name BEGIN
 INSERT INTO search_names(search_names,rowid,name) VALUES('delete',old.id,old.name);
 INSERT INTO search_words(search_words,rowid,name) VALUES('delete',old.id,old.name);
 INSERT INTO search_names(rowid,name) VALUES(new.id,new.name);
 INSERT INTO search_words(rowid,name) VALUES(new.id,new.name);
END;
