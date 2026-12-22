"""Reppio — private catalog, access control and OTA."""
import shop, delivery, devices
import hashlib, http.client, http.cookies, http, json, os, plistlib, re, secrets, shutil
import sqlite3, threading, time, traceback, zipfile
from contextlib import closing
from pathlib import Path
from urllib.parse import quote, urlsplit

ROOT=Path(__file__).resolve().parent
DATA=Path(os.getenv('PORTAL_DATA','/var/lib/ipa-library'))
CACHE=Path(os.getenv('PORTAL_CACHE','/opt/ipa-library/catalog'))
IPA='ipa.abdm.dpdns.org'
PANEL='panel.abdm.dpdns.org'
COOKIE='__Host-ipa-access'
APPLE='__Host-appleseum'
MB=1<<20
CHUNK=8*MB
upload_lock=threading.Lock()
auth_limit=threading.BoundedSemaphore(2)

def database():
    db=sqlite3.connect(DATA/'catalog.sqlite',timeout=10)
    db.row_factory=sqlite3.Row
    db.execute('pragma foreign_keys=on')
    return db

def init():
    DATA.mkdir(exist_ok=True,mode=0o700)
    with closing(database()) as db,db:
        db.executescript('''
        PRAGMA journal_mode=WAL;
        CREATE TABLE IF NOT EXISTS users(id INTEGER PRIMARY KEY AUTOINCREMENT, login TEXT UNIQUE COLLATE NOCASE, password TEXT, admin INTEGER DEFAULT 0, active INTEGER DEFAULT 1);
        CREATE TABLE IF NOT EXISTS rights(uid INTEGER REFERENCES users ON DELETE CASCADE, app TEXT, PRIMARY KEY(uid,app));
        CREATE TABLE IF NOT EXISTS sessions(token TEXT PRIMARY KEY, uid INTEGER REFERENCES users ON DELETE CASCADE, host TEXT, expires INTEGER);
        CREATE TABLE IF NOT EXISTS tickets(token TEXT PRIMARY KEY, sid TEXT REFERENCES sessions ON DELETE CASCADE, app TEXT, expires INTEGER);
        CREATE TABLE IF NOT EXISTS files(id TEXT PRIMARY KEY, info TEXT);
        CREATE TABLE IF NOT EXISTS attempts(peer TEXT, stamp INTEGER);
        ''')
        shop.schema(db)
        delivery.schema(db)
        devices.schema(db)
        if not db.execute('SELECT 1 FROM users WHERE admin=1').fetchone():
            db.execute("INSERT INTO users(login,password,admin) VALUES('admin',?,1)",((ROOT/'initial.hash').read_text().strip(),))
        db.execute('DELETE FROM sessions WHERE host=? AND uid IN (SELECT id FROM users WHERE admin=1)',(IPA,))
        for p in DATA.glob('*.part'):
            if p.stat().st_mtime<time.time()-7200:p.unlink(missing_ok=True)

def password_hash(p,salt=None):
    salt=salt or secrets.token_hex(16)
    return salt+':'+hashlib.scrypt(p.encode(),salt=bytes.fromhex(salt),n=32768,r=8,p=1,maxmem=64*MB).hex()

def matches(p,stored):
    return secrets.compare_digest(password_hash(p,stored.split(':')[0]),stored)

def digest(s):return hashlib.sha256(s.encode()).hexdigest()

class Problem(Exception): pass
def check(ok,status=403,msg='Доступ закрыт'):
    if not ok: raise Problem(status,msg)

def catalog(db):
    data=json.loads((CACHE/'catalog.json').read_bytes())
    for i,info in db.execute('select * from files'):
        data['apps'][i]=json.loads(info)
    return data

def allowed(db,user,key):
    return user and (user['admin'] or shop.authorize(db,user['id'],user['sid'] if 'sid' in user.keys() else '',key))

def info(path,key):
    try:
        with zipfile.ZipFile(path) as z:
            names=[a for a in z.namelist() if re.fullmatch(r'Payload/[^/]+\.app/Info\.plist',a)]
            assert len(names)==1
            name=names[0]
            assert z.getinfo(name).file_size<2*MB
            p=plistlib.loads(z.read(name))
            bundle=p['CFBundleIdentifier']
            assert re.fullmatch('[a-zA-Z0-9.-]{1,255}',bundle)
            base=name[:-10]
            exe=z.getinfo(base+p['CFBundleExecutable'])
            assert exe.file_size
            title=str(p.get('CFBundleDisplayName') or p.get('CFBundleName') or bundle)[:120]
            version=str(p.get('CFBundleShortVersionString') or p['CFBundleVersion'])[:64]
            build=str(p.get('CFBundleVersion') or version)[:64]
            assert title and version and build and not re.search(r'[\x00-\x1f]',title+build)
            return dict(id=key,bundle=bundle,name=title,version=version,build=build,ios=str(p.get('MinimumOSVersion',''))[:20],source='local',size=path.stat().st_size,profile=base+'embedded.mobileprovision' in z.namelist())
    except Exception:
        raise Problem(400,'Не удалось прочитать IPA. Проверьте Payload, Info.plist и исполняемый файл.')

def upload(db,e,path):
    with upload_lock:
        for old in DATA.glob('*.part'):
            if old.stat().st_mtime<time.time()-7200:old.unlink(missing_ok=True)
        if path=='/gate/upload':
            key=secrets.token_hex(16)
            (DATA/(key+'.part')).touch(mode=0o600,exist_ok=False)
            return {'key':key}
        m=re.fullmatch('/gate/upload/([0-9a-f]{32})/(finish|cancel|[0-9]{1,12})',path)
        check(m,404)
        key,offset=m.groups()
        f=DATA/(key+'.part')
        check(f.exists(),404,'Загрузка истекла')
        if offset=='cancel':
            f.unlink()
            return {}
        size=f.stat().st_size
        if offset=='finish':
            check(size==int(e['HTTP_X_TOTAL']),409,'Получен неполный файл')
            a=info(f,'local:'+key)
            db.execute('INSERT INTO files VALUES(?,?)',(a['id'],json.dumps(a)))
            f.replace(DATA/(key+'.ipa'))
            return a
        n=int(e.get('CONTENT_LENGTH') or 0)
        check(0<n<=CHUNK and size+n<=4*1024*MB,413,'Максимум 4 ГБ на IPA')
        if int(offset)+n==size:return {'size':size}
        check(size==int(offset),409,'Нарушена последовательность частей')
        check(shutil.disk_usage(DATA).free>1024*MB+n,507,'Оставьте минимум 1 ГБ свободного места')
        chunk=e['wsgi.input'].read(n)
        check(len(chunk)==n,400,'Неполная часть')
        with f.open('ab') as out:out.write(chunk)
        return {'size':size+n}

def ticket(db,sid,app,token=None):
    token=token or secrets.token_urlsafe(32)
    db.execute('INSERT OR REPLACE INTO tickets VALUES(?,?,?,?)',(digest(token),sid,app,int(time.time())+3600))
    return token

def verify_ticket(db,token,host=IPA):
    r=db.execute('''SELECT u.*,t.app,s.token AS sid FROM tickets t JOIN sessions s ON s.token=t.sid JOIN users u ON u.id=s.uid
        WHERE t.token=? AND t.expires>unixepoch() AND s.expires>unixepoch() AND u.active=1
        AND s.host=? AND u.admin=?''',(digest(token),host,int(host==PANEL))).fetchone()
    check(r and allowed(db,r,r['app']),404,'Ссылка недействительна')
    return r['app']

def manifest(a,token):
    package='https://'+IPA+'/ota/'+token+'/app.ipa'
    return plistlib.dumps({'items':[{'assets':[{'kind':'software-package','url':package}],
        'metadata':{'bundle-identifier':a['bundle'],'bundle-version':a['build'],'kind':'software','title':a['name']}}]})

def chunks(f,start,n):
    with f:
        f.seek(start)
        while n:
            block=f.read(min(256*1024,n))
            if not block:break
            n-=len(block)
            yield block

def native(cookie,path,body=None,extra=None):
    con=http.client.HTTPConnection('127.0.0.1',18761,timeout=80)
    headers={'Host':IPA,'Cookie':APPLE+'='+cookie,'X-Forwarded-Proto':'https'}
    if extra:headers.update(extra)
    try:
        con.request('GET' if body is None else 'POST',path,body,headers)
        r=con.getresponse()
        return r.status,r.read()
    finally:con.close()

def apple(cookie):
    st,raw=native(cookie,'/api/state')
    check(st==200,503,'Сервис занят. Повторите позже.')
    s=json.loads(raw)
    check(s.get('account'),409,'Подтвердите вход в Apple Account')
    return s['csrf']

def package(cookie,key):
    status,raw=native(cookie,'/api/library?limit=256&mine=true&sort=createdAt&direction=desc')
    check(status==200,409,'Не удалось открыть список загрузок')
    for item in json.loads(raw)['items']:
        if item['source']!='store':continue
        rowkey='product:'+item['productId'] if item['productId'] else item['bundle']
        if rowkey==key:return item

def prepare(db,user,cookie,key,begin):
    check(allowed(db,user,key))
    item=catalog(db)['apps'].get(key)
    check(item and item['source']=='store',404)
    csrf=apple(cookie)
    p=package(cookie,key)
    if begin and (not p or p['status'] in ['failed','canceled']):
        check(shutil.disk_usage(DATA).free>1024*MB+item['size'],507,'Недостаточно места на сервере')
        path='/api/store/downloads'
        body={'selection':{'ids':[key]},'versions':[]}
        if p:
            body={'ids':[p['id']]}
            path='/api/downloads/retry'
        code,_=native(cookie,path,json.dumps(body),{'Content-Type':'application/json','X-CSRF-Token':csrf})
        check(code in (200,202,204),409,'Не удалось начать загрузку')
        return {'status':'queued'}
    if not p:return {'status':'queued'}
    return {k:p[k] for k in ('id','status','received','total','error')}

def login(db,host,peer,data,sid,headers):
    name=str(data.get('login','')).strip()
    check(host in (IPA,PANEL),404)
    check(len(name)<=64,400,'Проверьте логин')
    # Keep successful library entries independent of failed panel attempts.
    peer=host+'|'+peer
    db.execute('DELETE FROM attempts WHERE stamp<unixepoch()-300')
    check(db.execute('SELECT count(*) FROM attempts WHERE peer=?',(peer,)).fetchone()[0]<18,429,'Слишком много попыток. Подождите 5 минут.')
    db.execute('INSERT INTO attempts VALUES(?,unixepoch())',(peer,))
    db.commit()
    u=db.execute('SELECT * FROM users WHERE login=? AND admin=? AND active=1',(name,int(host==PANEL))).fetchone()
    if host==IPA:
        check(not shop.config(db)['live'] and not (u and shop.member(db,u['id'])),401,'Откройте библиотеку через Telegram.')
    if host==PANEL:
        password=data.get('password')
        check(isinstance(password,str) and 1<=len(password)<=256,401,'Неверный логин или пароль')
        with auth_limit:
            valid=matches(password,u['password'] if u else db.execute('SELECT password FROM users WHERE admin=1').fetchone()[0])
        check(valid and u,401,'Неверный логин или пароль')
    else:
        check(u,401,'Проверьте логин или обратитесь к администратору.')
    db.execute('DELETE FROM attempts WHERE peer=?',(peer,))
    db.execute('DELETE FROM sessions WHERE (token=? AND host=?) OR expires<=unixepoch()',(sid,host))
    db.execute('DELETE FROM tickets WHERE expires<=unixepoch()')
    secret=secrets.token_urlsafe()
    ttl=43200 if u['admin'] else 604800
    db.execute('INSERT INTO sessions VALUES (?,?,?,unixepoch()+?)',(digest(secret),u['id'],host,ttl))
    headers.append(('Set-Cookie',f'{COOKIE}={secret}; Path=/; Max-Age={ttl}; Secure; HttpOnly; SameSite=Lax'))
    headers.append(('Set-Cookie',APPLE+'=; Path=/; Max-Age=0; Secure; HttpOnly; SameSite=Strict'))

def manage(db,data,path,u,sid):
    check(u and u['admin'])
    if path.startswith('/gate/bot/'):
        return shop.admin(db,path.split('/')[-1],data,catalog(db))
    if path=='/gate/password':
        check(matches(str(data.get('old','')),u['password']),400,'Текущий пароль неверен')
        p=data['password']
        check(isinstance(p,str) and 12<=len(p)<=128,400,'Нужно от 12 до 128 символов')
        db.execute('UPDATE users SET password=? WHERE id=?',(password_hash(p),u['id']))
        db.execute('DELETE FROM sessions WHERE uid=? AND token<>?',(u['id'],sid))
        return {}
    if path=='/gate/file':
        key=data['id']
        check(re.fullmatch('local:[a-f0-9]{32}',key),400)
        row=db.execute('SELECT info FROM files WHERE id=?',(key,)).fetchone()
        check(row,404)
        if data.get('delete') is True:
            check(not db.execute('SELECT 1 FROM orders WHERE app=? AND expires>unixepoch() AND refunded IS NULL AND completed_at IS NULL',(key,)).fetchone(),409,'Дождитесь окончания оплаченного доступа.')
            db.execute('DELETE FROM offers WHERE app=?',(key,))
            db.execute('DELETE FROM rights WHERE app=?',(key,))
            db.execute('DELETE FROM tickets WHERE app=?',(key,))
            db.execute('DELETE FROM files WHERE id=?',(key,))
            db.commit()
            (DATA/(key[6:]+'.ipa')).unlink(missing_ok=True)
        else:
            title=data['name'].strip()
            check(0<len(title)<=120 and title.isprintable(),400,'Укажите название')
            db.execute('UPDATE files SET info=? WHERE id=?',(json.dumps(dict(json.loads(row[0]),name=title)),key))
        return {}
    check(path=='/gate/user',404)
    check(not shop.config(db)['live'],409,'Управляйте аккаунтами в разделе Telegram.')
    uid=data.get('id')
    if uid is not None:check(not shop.member(db,uid),409,'Это уже профиль Telegram.')
    if uid is not None:
        previous=db.execute('SELECT login FROM users WHERE id=? AND admin=0',(uid,)).fetchone() if type(uid)==int else None
        check(previous,404)
        if data.get('delete') is True:
            db.execute('DELETE FROM users WHERE id=?',(uid,))
            return {}
    name=data['login'].strip()
    check(re.fullmatch('[A-Za-z0-9_.@-]{3,48}',name),400,'Логин от 3 до 48 знаков. Используйте латиницу, цифры и . _ @ -')
    rights=set(data['apps'])
    check(rights<=catalog(db)['apps'].keys(),400,'Нужно обновить каталог')
    active=data.get('active') is True
    if uid:
        db.execute('UPDATE users SET login=?,active=? WHERE id=?',(name,active,uid))
        if previous['login'].lower()!=name.lower() or not active:
            db.execute('DELETE FROM sessions WHERE uid=?',(uid,))
        db.execute('DELETE FROM rights WHERE uid=?',(uid,))
        db.execute('DELETE FROM tickets WHERE sid IN (SELECT token FROM sessions WHERE uid=?)',(uid,))
    else:
        uid=db.execute('INSERT INTO users(login,active) VALUES(?,?)',(name,active)).lastrowid
    db.executemany('INSERT INTO rights VALUES(?,?)',[(uid,k) for k in rights])
    return {'id':uid}

# Only shared styles, logo variants, and generic presentation helpers cross the two hosts.
COMMON_FILES=('style.css','shop.css','shop.js','theme.css','theme.js','logo-dark.webp','logo-light.webp')
HOST_FILES={
    PANEL:COMMON_FILES+('admin.js','panel.js','panel.css'),
    IPA:COMMON_FILES+('main.js','mini.js','telegram.js','install.js','prepare.js','return.js','return.css'),
}
PAGES={
    PANEL:{'/':'panel.html'},
    IPA:{'/':'index.html','/gate/mini':'mini.html','/gate/install':'install.html'},
}
MIME={'.js':'text/javascript','.css':'text/css','.html':'text/html; charset=utf-8','.webp':'image/webp'}
FILES={h:{**PAGES[h],**{'/gate/'+name:name for name in assets}} for h,assets in HOST_FILES.items()}
# Keep previously embedded icon URLs functional after the redesign.
for mapping in FILES.values():mapping['/gate/logo.svg']='logo-dark.webp'
APP_POSTS={'/gate/mini/'+a for a in ('auth','enter','check','forget','stage','open','view','order','invoice','buy')}
APP_POSTS.update(('/gate/prepare','/gate/progress','/gate/redeem'))
SHARED_POSTS={'/gate/login','/gate/logout','/gate/tg-hook','/api/shares'}

def valid_post(host,path):
    if path in SHARED_POSTS:return True
    if host==IPA:return path in APP_POSTS
    return path in ('/gate/user','/gate/file','/gate/upload','/gate/password') or path.startswith(('/gate/bot/','/gate/upload/'))

def request(db,e,start):
    host=e['HTTP_HOST'].lower().split(':')[0]
    path=e['PATH_INFO']
    method=e['REQUEST_METHOD']
    post=method=='POST'
    check(host in (IPA,PANEL),404)
    if post and path!='/_check':check(valid_post(host,path),404,'Не найдено')
    headers=[]
    def reply(data=b'',mime='application/json',status=200):
        if not isinstance(data,bytes):data=json.dumps(data,ensure_ascii=False).encode()
        start(status,mime,len(data),headers)
        return [data] if method!='HEAD' else []
    cookies=http.cookies.SimpleCookie(e.get('HTTP_COOKIE',''))
    def cookie(name):return cookies[name].value if name in cookies else ''
    sid=digest(cookie(COOKIE))
    native_session=cookie(APPLE)
    u=db.execute('''SELECT u.*,s.token AS sid FROM sessions s JOIN users u ON u.id=s.uid
        WHERE s.token=? AND s.host=? AND s.expires>unixepoch() AND u.active=1 AND u.admin=?''',
        (sid,host,int(host==PANEL))).fetchone()
    if u and host==IPA and (shop.config(db)['live'] or shop.member(db,u['id'])):
        if not shop.scope(db,sid):u=None
    if path=='/gate/tg-hook' and post:
        n=int(e.get('CONTENT_LENGTH') or 0)
        check(0<n<=1048576,400)
        return reply(shop.webhook(db,e.get('HTTP_X_TELEGRAM_BOT_API_SECRET_TOKEN',''),json.loads(e['wsgi.input'].read(n))))
    if path=='/_check':
        route=e.get('HTTP_X_PORTAL_ROUTE','')
        check(route.startswith('/') and '//' not in route and '..' not in route)
        if host==IPA and re.match(r'^/(?:api/)?(?:admin|panel)(?:[./]|$)',route,re.I):
            raise Problem(404,'Не найдено')
        if route.startswith(('/packages/','/manifests/')):
            match=re.fullmatch(r'/(?:packages/([\w-]+)/[\w-]+\.(?:ipa|png)|manifests/([\w-]+)\.plist)',route)
            check(match,404)
            verify_ticket(db,match[1] or match[2],host)
            if match[1] and route.endswith('.ipa') and e.get('HTTP_X_FORWARDED_METHOD','GET')=='GET':
                shop.record_request(db,match[1])
        elif not u:
            if not route.startswith('/api/'):
                headers.append(('Location','/'))
                return reply(status=302)
            check(False,401)
        elif host==IPA:
            check(route in ('/api/state','/api/login','/api/logout','/api/preferences','/api/health',
                            '/api/profile','/api/drm-keys/retry','/favicon.png','/logo.svg')
                  or re.fullmatch('/assets/[A-Za-z0-9._-]+',route))
        return reply(status=204)
    check(method in ('GET','HEAD','POST'),405)
    if not post:
        filename=FILES[host].get(path)
        if filename:
            file=ROOT/filename
            return reply(file.read_bytes(),MIME[file.suffix])
        if host==IPA and re.fullmatch('/gate/art/[0-9a-f]{16}[.]png',path):
            headers.append(('Cross-Origin-Resource-Policy','same-origin'))
            return reply((CACHE/path.split('/')[-1]).read_bytes(),'image/png')
        if path=='/login' and host==IPA:
            if not u:
                headers.append(('Location','/'))
                return reply(status=302)
            status,html=native('','/login')
            check(status==200,503)
            html=html.replace(b'</body>',b'<script src="/gate/return.js" defer></script></body>')
            return reply(html,'text/html; charset=utf-8')
        if host==IPA and (once:=delivery.PATH.fullmatch(path)):
            if once[2]=='manifest.plist':return delivery.manifest(db,once[1],method,native,reply)
            return delivery.package(db,e,once[1],start,database,DATA)
        ota=re.fullmatch('/ota/([A-Za-z0-9_-]{43})/(manifest.plist|app.ipa)',path)
        if host==IPA and ota:
            appid=verify_ticket(db,ota[1])
            row=db.execute('SELECT info FROM files WHERE id=?',(appid,)).fetchone()
            check(row,404)
            a=json.loads(row[0])
            if ota[2]=='manifest.plist':return reply(manifest(a,ota[1]),'application/xml')
            f=DATA/(appid[6:]+'.ipa')
            size=f.stat().st_size
            first,last=0,size-1
            r=e.get('HTTP_RANGE')
            if r:
                m=re.fullmatch('bytes=([0-9]{0,15})-([0-9]{0,15})',r)
                if m and m[1]:
                    first=int(m[1])
                    if m[2]:last=min(int(m[2]),last)
                elif m and m[2]:first=max(0,size-int(m[2]))
                else:first=size
                if first>last:
                    headers.append(('Content-Range','bytes */'+str(size)))
                    return reply(status=416)
                headers.append(('Content-Range',f'bytes {first}-{last}/{size}'))
            headers.append(('Accept-Ranges','bytes'))
            if method=='GET':shop.record_request(db,ota[1])
            start(206 if r else 200,'application/octet-stream',last-first+1,headers)
            return [] if method=='HEAD' else chunks(f.open('rb'),first,last-first+1)
        if path=='/gate/state':
            cfg=shop.config(db)
            if not u or (host==IPA and shop.member(db,u['id'])):return reply({'user':None,'bot':cfg['name'] if host==IPA and cfg['live'] else ''})
            cat=catalog(db)
            result={'user':u['login'],'apps':[]}
            for k,a in cat['apps'].items():
                if not allowed(db,u,k):continue
                if host==IPA and a['source']=='local':
                    token=ticket(db,sid,k)
                    a['url']='itms-services://?action=download-manifest&url='+quote('https://'+IPA+'/ota/'+token+'/manifest.plist',safe='')
                result['apps'].append(a)
            if host==PANEL:
                result.update(admin=True,release=cat['release'],botAdmin=shop.panel_summary(db))
                result['free']=shutil.disk_usage(DATA).free
                result['users']=[dict(x,apps=[r[0] for r in db.execute('SELECT app FROM rights WHERE uid=?',(x['id'],))]) for x in db.execute('SELECT id,login,active FROM users WHERE admin=0 AND NOT EXISTS(SELECT 1 FROM tg WHERE tg.uid=users.id) ORDER BY login')]
            return reply(result)
        if u and re.fullmatch('/gate/icon/[0-9a-f]+[.]png',path):
            name=path.split('/')[-1]
            check(any(a.get('icon')==name and allowed(db,u,k) for k,a in catalog(db)['apps'].items()),404)
            return reply((CACHE/name).read_bytes(),'image/png')
        raise Problem(404,'Не найдено')
    check(e.get('HTTP_ORIGIN')=='https://'+host)
    if path.startswith('/gate/'):check(e.get('HTTP_X_PORTAL')=='1')
    if path.startswith('/gate/upload'):
        check(u and u['admin'] and host==PANEL)
        return reply(upload(db,e,path))
    n=int(e.get('CONTENT_LENGTH') or 0)
    check(n<=131072,413)
    raw=e['wsgi.input'].read(n)
    data=json.loads(raw or b'{}')
    check(isinstance(data,dict),400)
    if host==IPA and path=='/gate/redeem':
        return reply(delivery.redeem(db,data['token']))
    if host==IPA and path.startswith('/gate/mini/'):
        action=path[len('/gate/mini/'):]
        if action=='enter':
            return reply(devices.enter(db,data,headers,IPA,sid,(COOKIE,cookie(COOKIE)),APPLE,e.get('HTTP_USER_AGENT','')))
        if action not in ('view','order','auth','check'):shop.lock(db)
        context=e.get('HTTP_X_REPPIO_CONTEXT','')
        legacy=e.get('HTTP_X_MINI_SESSION','')
        m=devices.resolve(db,sid,context,IPA) if context else None
        if action=='check':
            check(m,401)
            return reply({})
        if action=='forget':
            check(m,401)
            return reply(devices.forget(db,sid,headers,COOKIE,APPLE))
        if action in ('stage','open'):
            owner=m if m is not None else shop.mini_member(db,legacy)
            if action=='stage':
                return reply(delivery.stage(db,owner,data['id'],headers,sid,COOKIE,APPLE,catalog(db),device=bool(m)))
            return reply(delivery.issue(db,owner,data,catalog(db),sid=sid if m else None))
        return reply(shop.mini(db,action,data,legacy,catalog(db) if action in ('view','buy') else None,resolved=m))
    if path=='/gate/login':
        peer=e.get('HTTP_X_REAL_IP','unknown')[:64]
        login(db,host,peer,data,sid,headers)
        return reply({})
    check(u,401,'Войдите снова')
    if path=='/gate/logout':
        db.execute('DELETE FROM sessions WHERE token=?',(sid,))
        for c in [COOKIE,APPLE]:
            headers.append(('Set-Cookie',c+'=; Path=/; Max-Age=0; Secure; HttpOnly; SameSite=Lax'))
        return reply({})
    if host==PANEL and path!='/api/shares':return reply(manage(db,data,path,u,sid))
    if path in ('/gate/prepare','/gate/progress'):
        return reply(prepare(db,u,native_session,data['id'],path.endswith('/prepare')))
    if path=='/api/shares':
        key='@admin'
        h={'Content-Type':'application/json','Origin':'https://'+host,'Host':host,'X-CSRF-Token':e.get('HTTP_X_CSRF_TOKEN',''),'X-Session-Key':e.get('HTTP_X_SESSION_KEY','')}
        # The portal only shares the assigned package with the active Apple account.
        # The original admin interface handles its own selection and preflight.
        if host==IPA:
            key=e.get('HTTP_X_PORTAL_APP','')
            check(allowed(db,u,key))
            item=package(native_session,key)
            check(item and item['status']=='done' and data.get('ids')==[item['id']])
            selection={'ids':[item['id']]}
            code,body=native(native_session,'/api/shares/preflight',json.dumps(selection),h)
            if code!=200:return reply(body,status=code)
            readiness=json.loads(body)
            items=readiness.get('items') or []
            check(len(items)==1 and items[0]['id']==item['id'],409,'Обновите библиотеку')
            current=next((k['dsid'] for k in readiness.get('keys') or [] if k.get('current')),'')
            if items[0]['fairPlay']=='portable' and not current:
                return reply({'code':'drm_key_missing'},status=409)
            raw=json.dumps(dict(selection,targetDsid=current)).encode()
        status,body=native(native_session,path,raw,h)
        if status==201:
            check(allowed(db,u,key),403,'Время установки закончилось')
            share=json.loads(body)
            if host==IPA and shop.member(db,u['id']):
                return reply(delivery.ready(db,sid,key,share['id']),status=201)
            ticket(db,sid,key,share['id'])
        return reply(body,status=status)
    raise Problem(404,'Не найдено')

def app(e,start_response):
    def start(status,mime,n,extra):
        hs=[('Content-Type',mime),('Cache-Control','private, no-store, max-age=0'),('Referrer-Policy','no-referrer'),('X-Content-Type-Options','nosniff'),('X-Frame-Options','DENY'),('Content-Security-Policy',"default-src 'self'; frame-ancestors 'none'; img-src 'self' data:; base-uri 'none'; object-src 'none'; form-action 'self'")]
        if e.get('HTTP_HOST')==PANEL:
            hs.append(('Cross-Origin-Resource-Policy','same-origin'))
        if e.get('PATH_INFO')=='/gate/mini' and e.get('HTTP_HOST')==IPA:
            hs=[(k,v.replace("frame-ancestors 'none'","frame-ancestors https://web.telegram.org https://*.telegram.org")) for k,v in hs if k!='X-Frame-Options']
        if e.get('HTTP_HOST')==PANEL and e.get('PATH_INFO')=='/':
            hs=[(k,v.replace("form-action 'self'","form-action 'none'")+"; connect-src 'self' https://api.telegram.org" if k=='Content-Security-Policy' else v) for k,v in hs]
        if status!=204:hs.append(('Content-Length',str(n)))
        start_response(str(status)+' '+http.HTTPStatus(status).phrase,hs+extra)
    try:
        with closing(database()) as db,db:return request(db,e,start)
    except (Problem,shop.ShopError) as ex:status,msg=ex.args
    except (http.client.HTTPException,ConnectionError,TimeoutError,plistlib.InvalidFileException):
        status,msg=502,'Сервер не ответил. Повторите попытку в Telegram.'
    except sqlite3.IntegrityError:status,msg=409,'Этот логин уже занят'
    except FileNotFoundError:status,msg=404,'Файл не найден'
    except (ValueError,TypeError,KeyError,AttributeError):status,msg=400,'Проверьте введённые данные'
    except Exception:
        traceback.print_exc()
        status,msg=500,'Ошибка сервера'
    data=json.dumps({'error':msg},ensure_ascii=False).encode()
    start(status,'application/json',len(data),[])
    return [data]

if __name__=='__main__':
    from waitress import serve
    init()
    serve(app,host='127.0.0.1',port=18762,threads=8,max_request_body_size=9*MB,channel_timeout=180,
          outbuf_high_watermark=256*1024)
