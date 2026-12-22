"""Reppio device sessions. Only hashed, host-only cookies are bearer credentials."""
import secrets, calendar
from datetime import datetime, timezone
from shop import config, digest, identity, lock, now, one, require, validate, HOUR

WINDOW=24*HOUR
REOPEN='Откройте Reppio из меню бота в Telegram.'

def schema(db):
    db.executescript('''
    CREATE INDEX IF NOT EXISTS sessions_by_owner ON sessions(uid,host,expires);
    CREATE TABLE IF NOT EXISTS devices(
      sid TEXT PRIMARY KEY NOT NULL REFERENCES sessions(token) ON DELETE CASCADE,
      context TEXT UNIQUE NOT NULL, created INTEGER NOT NULL, seen INTEGER NOT NULL);
    CREATE TABLE IF NOT EXISTS device_launches(
      sig TEXT PRIMARY KEY NOT NULL REFERENCES launches(sig) ON DELETE CASCADE,
      sid TEXT NOT NULL REFERENCES devices(sid) ON DELETE CASCADE);
    CREATE INDEX IF NOT EXISTS launches_by_device ON device_launches(sid);
    CREATE TABLE IF NOT EXISTS session_policy(
        id INTEGER PRIMARY KEY CHECK(id=1), n INTEGER NOT NULL, unit TEXT NOT NULL,
        CHECK((unit='months' AND n BETWEEN 1 AND 12) OR (unit='days' AND n BETWEEN 1 AND 365)));
    INSERT OR IGNORE INTO session_policy(id,n,unit) VALUES(1,3,'months');
    CREATE TABLE IF NOT EXISTS device_details(
        sid TEXT PRIMARY KEY REFERENCES devices(sid) ON DELETE CASCADE,
        ref TEXT UNIQUE NOT NULL, renewed INTEGER NOT NULL, platform TEXT NOT NULL);
    CREATE TABLE IF NOT EXISTS device_deliveries(
        tid INTEGER PRIMARY KEY REFERENCES transfers(id) ON DELETE CASCADE,
        sid TEXT NOT NULL REFERENCES devices(sid) ON DELETE CASCADE);
    CREATE INDEX IF NOT EXISTS ix_device_deliveries ON device_deliveries(sid);
    CREATE TRIGGER IF NOT EXISTS revoke_device_links BEFORE DELETE ON devices
    BEGIN
      UPDATE transfers SET link=NULL,manifest=NULL,file=NULL
        WHERE id IN (SELECT tid FROM device_deliveries WHERE sid=OLD.sid) AND finished IS NULL;
    END;
    ''')
    # Populate public references only once. Never revive an expired session.
    cfg=policy(db)
    for d in db.execute('''SELECT d.sid,d.seen FROM devices d JOIN sessions s ON s.token=d.sid
            LEFT JOIN device_details x ON d.sid=x.sid WHERE x.sid IS NULL AND s.expires>unixepoch()''').fetchall():
        db.execute('INSERT INTO device_details VALUES(?,?,?,?)',(d['sid'],secrets.token_hex(12),d['seen'],'Telegram'))
        db.execute('UPDATE sessions SET expires=? WHERE token=?',(expiry(d['seen'],**cfg),d['sid']))

def policy(db):
    return dict(one(db,'SELECT n,unit FROM session_policy WHERE id=1'))

def expiry(stamp,n,unit):
    if unit=='days':return stamp+n*86400
    dt=datetime.fromtimestamp(stamp,timezone.utc)
    y,m=divmod(dt.year*12+dt.month-1+n,12)
    return int(dt.replace(year=y,month=m+1,day=min(dt.day,calendar.monthrange(y,m+1)[1])).timestamp())

def configure(db,data):
    n=data.get('n')
    unit=data.get('unit')
    require(type(n)==int and ((unit=='days' and 1<=n<=365) or (unit=='months' and 1<=n<=12)),
            'Укажите от 1 до 12 месяцев или от 1 до 365 дней.',400)
    lock(db)
    db.execute('UPDATE session_policy SET n=?,unit=? WHERE id=1',(n,unit))
    stamp=now()
    active=db.execute('''SELECT x.sid,x.renewed FROM device_details x JOIN sessions s
       ON s.token=x.sid WHERE s.expires>?''',(stamp,)).fetchall()
    ended=0
    for d in active:
        until=expiry(d['renewed'],n,unit)
        if until<=stamp:
            db.execute('DELETE FROM sessions WHERE token=?',(d['sid'],))
            ended+=1
        else:
            db.execute('UPDATE sessions SET expires=? WHERE token=?',(until,d['sid']))
    return {'ended':ended}

def list_for(db,uid):
    return [dict(row) for row in db.execute('''SELECT x.ref,x.renewed,x.platform,d.created,d.seen,s.expires
        FROM sessions s JOIN devices d ON d.sid=s.token JOIN device_details x ON x.sid=d.sid
        WHERE s.uid=? AND s.expires>unixepoch() ORDER BY d.seen DESC,d.created DESC''',(uid,))]

def revoke_one(db,uid,ref):
    require(isinstance(ref,str) and len(ref)==24,'Неизвестный сеанс.',400)
    cursor=db.execute('''DELETE FROM sessions WHERE uid=? AND token IN
        (SELECT sid FROM device_details WHERE ref=?)''',(uid,ref))
    require(cursor.rowcount==1,'Сеанс уже завершён или не найден.',404)
    return {}

def platform(ua):
    ua=ua[:512].lower()
    for name in ('iPhone','iPad','Android','Windows','Macintosh','Linux'):
        if name.lower() in ua:return 'Mac' if name=='Macintosh' else name
    return 'Telegram'

def set_cookie(headers,name,value,ttl=0):
    headers.append(('Set-Cookie',f'{name}={value}; Path=/; Max-Age={ttl}; Secure; HttpOnly; SameSite=Lax'))

def enter(db,data,headers,host,sid,cookie,provider,ua=''):
    # A fresh signature is mandatory to enrol or change devices. A reload must
    # match the very same Telegram launch AND its original device cookie.
    c=config(db)
    require(c['live'],REOPEN,401)
    raw=data.get('initData')
    profile,sig=validate(raw,c['botid'],max_age=WINDOW)
    lock(db)
    stamp=now()
    db.execute('DELETE FROM launches WHERE expires<=?',(stamp,))
    db.execute('DELETE FROM sessions WHERE expires<=?',(stamp,))
    db.execute('DELETE FROM handoff WHERE expires<=?',(stamp,))
    db.execute('DELETE FROM served WHERE stamp<?',(stamp-86400,))
    prior=one(db,'''SELECT s.uid,d.context,t.tg_id,u.active FROM sessions s
        JOIN tg t ON t.uid=s.uid JOIN users u ON u.id=s.uid
        LEFT JOIN devices d ON s.token=d.sid
        WHERE s.token=? AND s.host=? AND u.admin=0 AND s.expires>?''',sid,host,stamp)
    same=prior and prior['tg_id']==profile.get('id')
    if one(db,'SELECT 1 FROM launches WHERE sig=?',sig):
        # A previous build may be returning from a provider with its old
        # short-lived Mini App session. Migrate once without transferring it.
        if same and prior['context']:
            require(prior['active'] and one(db,'SELECT 1 FROM device_launches WHERE sig=? AND sid=?',sig,sid),REOPEN,401)
            db.execute('UPDATE devices SET seen=? WHERE sid=?',(stamp,sid))
            return {'context':prior['context']}
        old=data.get('previous')
        require(same and prior['active'] and not prior['context'] and isinstance(old,str)
                and one(db,"SELECT 1 FROM sessions WHERE host='mini' AND token=? AND uid=? AND expires>?",digest(old),prior['uid'],stamp),REOPEN,401)
        db.execute("DELETE FROM sessions WHERE host='mini' AND token=?",(digest(old),))
        db.execute('UPDATE launches SET expires=? WHERE sig=?',(stamp+WINDOW,sig))
    else:
        validate(raw,c['botid'])
        db.execute('INSERT INTO launches VALUES(?,?)',(sig,stamp+WINDOW))
    member=identity(db,profile)
    require(member['active'],'Аккаунт отключён. Обратитесь в поддержку.')
    until=expiry(stamp,**policy(db))
    if same:
        secret=cookie[1]
        db.execute('UPDATE sessions SET expires=? WHERE token=?',(until,sid))
    else:
        db.execute('DELETE FROM sessions WHERE token=? AND host=?',(sid,host))
        set_cookie(headers,provider,'')
        secret=secrets.token_urlsafe(32)
        sid=digest(secret)
        db.execute('INSERT INTO sessions VALUES(?,?,?,?)',(sid,member['uid'],host,until))
    context=prior['context'] if same and prior['context'] else secrets.token_urlsafe(18)
    db.execute('''INSERT INTO devices VALUES(?,?,?,?) ON CONFLICT(sid)
                DO UPDATE SET seen=excluded.seen''',(sid,context,stamp,stamp))
    db.execute('INSERT INTO device_launches VALUES(?,?)',(sig,sid))
    db.execute('''INSERT INTO device_details(sid,ref,renewed,platform) VALUES(?,?,?,?)
        ON CONFLICT(sid) DO UPDATE SET renewed=excluded.renewed,platform=excluded.platform''',
        (sid,secrets.token_hex(12),stamp,platform(ua)))
    set_cookie(headers,cookie[0],secret,until-stamp)
    return {'context':context}

def resolve(db,sid,context,host):
    # The tab identifier alone cannot authenticate, and prevents an old tab
    # using the cookie of another Telegram user after an account switch.
    m=one(db,'''SELECT t.* FROM devices d JOIN sessions s ON d.sid=s.token
      JOIN tg t ON t.uid=s.uid JOIN users u ON u.id=t.uid
      WHERE d.sid=? AND d.context=? AND s.host=? AND s.expires>unixepoch()
        AND u.active=1 AND u.admin=0''',sid,context,host)
    require(m,REOPEN,401)
    return m

def forget(db,sid,headers,cookie,provider):
    db.execute('DELETE FROM sessions WHERE token=?',(sid,))
    set_cookie(headers,cookie,'')
    set_cookie(headers,provider,'')
    return {}
