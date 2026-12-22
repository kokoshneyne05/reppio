-- Reppio rp14. Structure only. No account data.

CREATE TABLE users(id INTEGER PRIMARY KEY AUTOINCREMENT, login TEXT UNIQUE COLLATE NOCASE, password TEXT, admin INTEGER DEFAULT 0, active INTEGER DEFAULT 1);

CREATE TABLE rights(uid INTEGER REFERENCES users ON DELETE CASCADE, app TEXT, PRIMARY KEY(uid,app));

CREATE TABLE sessions(token TEXT PRIMARY KEY, uid INTEGER REFERENCES users ON DELETE CASCADE, host TEXT, expires INTEGER);

CREATE TABLE tickets(token TEXT PRIMARY KEY, sid TEXT REFERENCES sessions ON DELETE CASCADE, app TEXT, expires INTEGER);

CREATE TABLE files(id TEXT PRIMARY KEY, info TEXT);

CREATE TABLE attempts(peer TEXT, stamp INTEGER);

CREATE TABLE bot(
        id INTEGER PRIMARY KEY CHECK(id=1), botid INTEGER, name TEXT DEFAULT '', secret TEXT,
        support TEXT DEFAULT '', price INTEGER DEFAULT 0, live INTEGER DEFAULT 0,
        sales INTEGER DEFAULT 0, last_hook INTEGER DEFAULT 0, configured INTEGER DEFAULT 0);

CREATE TABLE tg(uid INTEGER PRIMARY KEY REFERENCES users ON DELETE RESTRICT,
        tg_id INTEGER UNIQUE NOT NULL, handle TEXT DEFAULT '', display TEXT DEFAULT '',
        joined INTEGER NOT NULL, seen INTEGER NOT NULL DEFAULT 0);

CREATE TABLE offers(app TEXT PRIMARY KEY, price INTEGER NOT NULL);

CREATE TABLE launches(sig TEXT PRIMARY KEY, expires INTEGER NOT NULL);

CREATE TABLE bills(payload TEXT PRIMARY KEY,uid INTEGER REFERENCES tg,amount INTEGER,
        created INTEGER,checkout TEXT,charge TEXT UNIQUE,paid INTEGER,refunded INTEGER);

CREATE TABLE orders(id INTEGER PRIMARY KEY,uid INTEGER NOT NULL REFERENCES tg,
        app TEXT,title TEXT,price INTEGER,created INTEGER,expires INTEGER,refunded INTEGER,
        first_request INTEGER,request_count INTEGER DEFAULT 0, completed_at INTEGER);

CREATE TABLE journal(id INTEGER PRIMARY KEY,uid INTEGER NOT NULL REFERENCES tg,
        delta INTEGER NOT NULL,kind TEXT,reference TEXT UNIQUE NOT NULL,note TEXT,stamp INTEGER NOT NULL);

CREATE TABLE handoff(hash TEXT PRIMARY KEY,oid INTEGER REFERENCES orders,expires INTEGER);

CREATE TABLE scopes(sid TEXT PRIMARY KEY REFERENCES sessions ON DELETE CASCADE,
        oid INTEGER REFERENCES orders);

CREATE TABLE served(token TEXT PRIMARY KEY,oid INTEGER REFERENCES orders,stamp INTEGER);

CREATE TABLE prepared(
      proof TEXT PRIMARY KEY,oid INTEGER REFERENCES orders,share TEXT,expires INTEGER);

CREATE TABLE transfers(
      id INTEGER PRIMARY KEY AUTOINCREMENT,oid INTEGER REFERENCES orders,
      link TEXT UNIQUE,manifest TEXT UNIQUE,file TEXT UNIQUE,share TEXT,package TEXT,
      expires INTEGER,started INTEGER,finished INTEGER,size INTEGER,covered TEXT DEFAULT '[]');

CREATE TABLE portions(
      id INTEGER PRIMARY KEY AUTOINCREMENT,transfer INTEGER REFERENCES transfers ON DELETE CASCADE,
      first INTEGER,last INTEGER);

CREATE TABLE devices(
      sid TEXT PRIMARY KEY NOT NULL REFERENCES sessions(token) ON DELETE CASCADE,
      context TEXT UNIQUE NOT NULL, created INTEGER NOT NULL, seen INTEGER NOT NULL);

CREATE TABLE device_launches(
      sig TEXT PRIMARY KEY NOT NULL REFERENCES launches(sig) ON DELETE CASCADE,
      sid TEXT NOT NULL REFERENCES devices(sid) ON DELETE CASCADE);

CREATE TABLE session_policy(
        id INTEGER PRIMARY KEY CHECK(id=1), n INTEGER NOT NULL, unit TEXT NOT NULL,
        CHECK((unit='months' AND n BETWEEN 1 AND 12) OR (unit='days' AND n BETWEEN 1 AND 365)));

CREATE TABLE device_details(
        sid TEXT PRIMARY KEY REFERENCES devices(sid) ON DELETE CASCADE,
        ref TEXT UNIQUE NOT NULL, renewed INTEGER NOT NULL, platform TEXT NOT NULL);

CREATE TABLE device_deliveries(
        tid INTEGER PRIMARY KEY REFERENCES transfers(id) ON DELETE CASCADE,
        sid TEXT NOT NULL REFERENCES devices(sid) ON DELETE CASCADE);

CREATE INDEX ix_orders ON orders(uid,app,expires);

CREATE INDEX ix_last_order ON orders(uid,app,id);

CREATE INDEX ix_journal ON journal(uid);

CREATE INDEX transfers_orders ON transfers(oid);

CREATE INDEX sessions_by_owner ON sessions(uid,host,expires);

CREATE INDEX launches_by_device ON device_launches(sid);

CREATE INDEX ix_device_deliveries ON device_deliveries(sid);

CREATE TRIGGER revoke_device_links BEFORE DELETE ON devices
    BEGIN
      UPDATE transfers SET link=NULL,manifest=NULL,file=NULL
        WHERE id IN (SELECT tid FROM device_deliveries WHERE sid=OLD.sid) AND finished IS NULL;
    END;
