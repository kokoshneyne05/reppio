-- Upgrade search_documents and FTS5 indexes for smart search normalization (spaces + compact form).
ALTER TABLE search_documents ADD COLUMN compact TEXT NOT NULL DEFAULT '';

DROP TRIGGER search_documents_insert;
DROP TRIGGER search_documents_delete;
DROP TRIGGER search_documents_update;

DROP TRIGGER search_catalog_insert;
DROP TRIGGER search_catalog_update;
DROP TRIGGER search_packages_insert;
DROP TRIGGER search_packages_update;
DROP TRIGGER search_shares_insert;
DROP TRIGGER search_shares_update;

DROP TABLE search_names;
DROP TABLE search_words;

DELETE FROM search_documents;
INSERT INTO search_documents(source,entity_id,name,compact)
 SELECT 'catalog',id,fold(name),fold_compact(name) FROM catalog;
INSERT INTO search_documents(source,entity_id,name,compact)
 SELECT 'packages',id,fold(name),fold_compact(name) FROM packages;
INSERT INTO search_documents(source,entity_id,name,compact)
 SELECT 'shares',id,fold(owner_name),fold_compact(owner_name) FROM shares;

CREATE VIRTUAL TABLE search_names USING fts5(
 name, compact, content='search_documents', content_rowid='id', tokenize='trigram case_sensitive 1'
);
CREATE VIRTUAL TABLE search_words USING fts5(
 name, content='search_documents', content_rowid='id', tokenize='unicode61 remove_diacritics 0', prefix='2'
);

INSERT INTO search_names(search_names) VALUES('rebuild');
INSERT INTO search_words(search_words) VALUES('rebuild');

CREATE TRIGGER search_documents_insert AFTER INSERT ON search_documents BEGIN
 INSERT INTO search_names(rowid,name,compact) VALUES(new.id,new.name,new.compact);
 INSERT INTO search_words(rowid,name) VALUES(new.id,new.name);
END;
CREATE TRIGGER search_documents_delete AFTER DELETE ON search_documents BEGIN
 INSERT INTO search_names(search_names,rowid,name,compact) VALUES('delete',old.id,old.name,old.compact);
 INSERT INTO search_words(search_words,rowid,name) VALUES('delete',old.id,old.name);
END;
CREATE TRIGGER search_documents_update AFTER UPDATE OF name,compact ON search_documents
 WHEN old.name IS NOT new.name OR old.compact IS NOT new.compact BEGIN
 INSERT INTO search_names(search_names,rowid,name,compact) VALUES('delete',old.id,old.name,old.compact);
 INSERT INTO search_words(search_words,rowid,name) VALUES('delete',old.id,old.name);
 INSERT INTO search_names(rowid,name,compact) VALUES(new.id,new.name,new.compact);
 INSERT INTO search_words(rowid,name) VALUES(new.id,new.name);
END;

CREATE TRIGGER search_catalog_insert AFTER INSERT ON catalog BEGIN
 INSERT INTO search_documents(source,entity_id,name,compact) VALUES('catalog',new.id,fold(new.name),fold_compact(new.name));
END;
CREATE TRIGGER search_catalog_update AFTER UPDATE OF id,name ON catalog BEGIN
 UPDATE search_documents SET entity_id=new.id,name=fold(new.name),compact=fold_compact(new.name)
  WHERE source='catalog' AND entity_id=old.id;
END;

CREATE TRIGGER search_packages_insert AFTER INSERT ON packages BEGIN
 INSERT INTO search_documents(source,entity_id,name,compact) VALUES('packages',new.id,fold(new.name),fold_compact(new.name));
END;
CREATE TRIGGER search_packages_update AFTER UPDATE OF id,name ON packages BEGIN
 UPDATE search_documents SET entity_id=new.id,name=fold(new.name),compact=fold_compact(new.name)
  WHERE source='packages' AND entity_id=old.id;
END;

CREATE TRIGGER search_shares_insert AFTER INSERT ON shares BEGIN
 INSERT INTO search_documents(source,entity_id,name,compact) VALUES('shares',new.id,fold(new.owner_name),fold_compact(new.owner_name));
END;
CREATE TRIGGER search_shares_update AFTER UPDATE OF id,owner_name ON shares BEGIN
 UPDATE search_documents SET entity_id=new.id,name=fold(new.owner_name),compact=fold_compact(new.owner_name)
  WHERE source='shares' AND entity_id=old.id;
END;

PRAGMA user_version=3;
