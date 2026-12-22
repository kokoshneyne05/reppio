"""One-use Telegram handoff, OTA manifest and resumable single IPA transfer."""
from contextlib import closing, ExitStack
import hmac
import http.client, json, plistlib, re, secrets
from urllib.parse import quote, urlsplit
import shop
from shop import digest, lock, now, one, require

HOST='ipa.abdm.dpdns.org'
ORIGIN='https://'+HOST
SHORT=180
EXPIRED='Ссылка использована или устарела. Снова нажмите «Установить» в Telegram.'
TOKEN=r'[A-Za-z0-9_-]{43}'
PATH=re.compile(r'/ota/once/('+TOKEN+r')/(manifest\.plist|app\.ipa)')

def schema(db):
    db.executescript('''
    CREATE TABLE IF NOT EXISTS prepared(
      proof TEXT PRIMARY KEY,oid INTEGER REFERENCES orders,share TEXT,expires INTEGER);
    CREATE TABLE IF NOT EXISTS transfers(
      id INTEGER PRIMARY KEY AUTOINCREMENT,oid INTEGER REFERENCES orders,
      link TEXT UNIQUE,manifest TEXT UNIQUE,file TEXT UNIQUE,share TEXT,package TEXT,
      expires INTEGER,started INTEGER,finished INTEGER,size INTEGER,covered TEXT DEFAULT '[]');
    CREATE INDEX IF NOT EXISTS transfers_orders ON transfers(oid);
    CREATE TABLE IF NOT EXISTS portions(
      id INTEGER PRIMARY KEY AUTOINCREMENT,transfer INTEGER REFERENCES transfers ON DELETE CASCADE,
      first INTEGER,last INTEGER);
    ''')
    # Only one Waitress process serves the portal. A restart ends all in-flight responses.
    db.execute('DELETE FROM portions')

def verify(value):
    require(isinstance(value,str) and re.fullmatch(TOKEN,value),EXPIRED,410)
    return digest(value)

def preparation_proof(sid,oid,share):
    # Bound to a high-entropy server-side session identifier and a single order.
    return hmac.digest(sid.encode(),f'prepared:{oid}:{share}'.encode(),'sha256').hex()

def stage(db,m,key,headers,sid,cookie,apple,cat,*,device=False):
    """Selecting an order changes permission, never the device identity."""
    lock(db)
    o=shop.current(db,m['uid'],key)
    require(o and cat['apps'].get(key,{}).get('source')=='store','Выберите действующую покупку в Telegram.',409)
    prior=one(db,'SELECT uid FROM sessions WHERE token=? AND host=? AND expires>unixepoch()',sid,HOST)
    same=prior and prior['uid']==m['uid']
    linked=one(db,'SELECT 1 FROM devices WHERE sid=?',sid)
    require(not linked or device,'Обновите Reppio.',409)
    require(not device or (linked and same),'Откройте Reppio через Telegram.',401)
    if same:
        previous=shop.scope(db,sid)
        if device or (previous and previous['id']==o['id']):
            if not previous or previous['id']!=o['id']:
                db.execute('DELETE FROM tickets WHERE sid=?',(sid,))
                db.execute('INSERT INTO scopes VALUES(?,?) ON CONFLICT(sid) DO UPDATE SET oid=excluded.oid',(sid,o['id']))
            for p in db.execute('SELECT proof,share FROM prepared WHERE oid=? AND expires>unixepoch() ORDER BY rowid DESC',(o['id'],)):
                proof=preparation_proof(sid,o['id'],p['share'])
                if hmac.compare_digest(digest(proof),p['proof']):
                    return {'id':key,'prepared':proof}
            return {'id':key}
        db.execute('DELETE FROM sessions WHERE token=?',(sid,))
    session=secrets.token_urlsafe(32)
    db.execute('INSERT INTO sessions VALUES(?,?,?,?)',(digest(session),m['uid'],HOST,o['expires']))
    db.execute('INSERT INTO scopes VALUES(?,?)',(digest(session),o['id']))
    headers.append(('Set-Cookie',f'{cookie}={session}; Path=/; Max-Age=3600; Secure; HttpOnly; SameSite=Lax'))
    if not prior or prior['uid']!=m['uid']:
        headers.append(('Set-Cookie',apple+'=; Path=/; Max-Age=0; Secure; HttpOnly; SameSite=Strict'))
    return {'id':key}

def ready(db,sid,key,share):
    lock(db)
    o=shop.scope(db,sid)
    require(o and o['app']==key,'Покупка истекла или изменилось выбранное приложение.',409)
    require(isinstance(share,str) and re.fullmatch(r'[A-Za-z0-9_-]{1,100}',share),'Не удалось подготовить приложение.',502)
    proof=preparation_proof(sid,o['id'],share)
    db.execute('DELETE FROM prepared WHERE expires<=unixepoch()')
    db.execute('INSERT INTO prepared VALUES(?,?,?,?) ON CONFLICT(proof) DO NOTHING',(digest(proof),o['id'],share,o['expires']))
    return {'prepared':proof}

def issue(db,m,data,cat,*,sid=None):
    lock(db)
    key=data['id']
    o=shop.current(db,m['uid'],key)
    app=cat['apps'].get(key)
    require(o and app and o['id']==data.get('orderId'),'Заказ закрыт. Проверьте покупки в Telegram.',409)
    require(not one(db,'''SELECT 1 FROM portions p JOIN transfers t ON t.id=p.transfer
                   WHERE t.oid=?''',o['id']),'Файл уже передаётся. Дождитесь окончания загрузки.',409)
    share=None
    if app['source']=='store':
        p=one(db,'SELECT * FROM prepared WHERE proof=? AND oid=? AND expires>unixepoch()',
              digest(str(data.get('prepared',''))),o['id'])
        require(p,'Подготовьте приложение ещё раз в Telegram.',409)
        share=p['share']
        if sid:
            expected=preparation_proof(sid,o['id'],share)
            require(hmac.compare_digest(digest(expected),p['proof']),'Подготовьте приложение на этом устройстве.',409)
    else:
        require(app['source']=='local')
    # One current link per order, including attempts interrupted mid-transfer.
    db.execute('''DELETE FROM transfers WHERE oid=? OR (expires<=unixepoch()
                  AND NOT EXISTS(SELECT 1 FROM portions WHERE transfer=transfers.id))''',(o['id'],))
    token=secrets.token_urlsafe(32)
    expires=min(now()+SHORT,o['expires'])
    # Both launch methods point at one transfer. Consuming either revokes the other.
    direct=secrets.token_urlsafe(32) if data.get('direct') is True else None
    transfer=db.execute('INSERT INTO transfers(oid,link,share,expires,manifest) VALUES(?,?,?,?,?)',
                        (o['id'],digest(token),share,expires,digest(direct) if direct else None)).lastrowid
    if sid:
        db.execute('INSERT INTO device_deliveries(tid,sid) VALUES(?,?)',(transfer,sid))
    result={'token':token,'expires':expires,'transfer':transfer}
    if direct:
        result['url']=install_url(direct)
    return result

def install_url(token):
    path=ORIGIN+'/ota/once/'+token+'/manifest.plist'
    return 'itms-services://?action=download-manifest&url='+quote(path,safe='')

def active(db,kind,key):
    assert kind in ('link','manifest','file')
    t=one(db,'''SELECT t.*,o.app,o.title,o.expires AS until FROM transfers t
       JOIN orders o ON t.oid=o.id JOIN users u ON u.id=o.uid
       WHERE t.'''+kind+'''=? AND u.active=1 AND u.admin=0 AND o.refunded IS NULL
       AND t.finished IS NULL AND o.completed_at IS NULL AND min(o.expires,t.expires)>unixepoch()''',key)
    require(t,EXPIRED,410)
    return t

def redeem(db,value):
    lock(db)
    t=active(db,'link',verify(value))
    manifest=secrets.token_urlsafe(32)
    expires=min(now()+SHORT,t['until'])
    db.execute('UPDATE transfers SET link=NULL,manifest=?,expires=? WHERE id=?',(digest(manifest),expires,t['id']))
    return {'title':t['title'],'url':install_url(manifest),
            'expires':expires,'clock':now(),'support':shop.config(db)['support']}

def manifest(db,token,method,native,reply):
    key=verify(token)
    t=active(db,'manifest',key)
    file=secrets.token_urlsafe(32)
    path=None
    if t['share']:
        status,document=native('','/manifests/'+t['share']+'.plist')
        require(status==200,'Снова подготовьте приложение в Telegram.',410)
        items=plistlib.loads(document)['items']
        require(len(items)==1)
        assets=[a for a in items[0]['assets'] if a['kind']=='software-package']
        require(len(assets)==1)
        url=urlsplit(assets[0]['url'])
        path=url.path
        require(url.hostname==HOST and re.fullmatch('/packages/'+re.escape(t['share'])+r'/[\w-]+\.ipa',path))
        metadata=items[0]['metadata']
    else:
        row=one(db,'SELECT info FROM files WHERE id=?',t['app'])
        require(row,EXPIRED,410)
        a=json.loads(row['info'])
        metadata={'bundle-identifier':a['bundle'],'bundle-version':a['build'],'kind':'software','title':t['title']}
    # Do not expose the original reusable distribution URL in any public response.
    asset={'kind':'software-package','url':ORIGIN+'/ota/once/'+file+'/app.ipa'}
    body=plistlib.dumps({'items':[{'metadata':metadata,'assets':[asset]}]})
    if method=='GET':
        lock(db)
        active(db,'manifest',key)
        db.execute('UPDATE transfers SET link=NULL,manifest=NULL,file=?,package=?,expires=? WHERE id=?',
                   (digest(file),path,min(now()+300,t['until']),t['id']))
    return reply(body,'application/xml')

def reserve(db,key,first,last,size):
    lock(db)
    t=active(db,'file',key)
    require(not t['size'] or t['size']==size,EXPIRED,410)
    # Parallel, nonoverlapping ranges are fine. Never serve a second concurrent copy.
    require(not one(db,'SELECT 1 FROM portions WHERE transfer=? AND first<=? AND last>=?',t['id'],last,first),
            'Передача уже идёт.',409)
    covered=json.loads(t['covered'])
    require(len(covered)<2048 and not any(a<=first and b>=last for a,b in covered),EXPIRED,410)
    job=db.execute('INSERT INTO portions(transfer,first,last) VALUES(?,?,?)',(t['id'],first,last)).lastrowid
    if not t['started']:
        db.execute('UPDATE orders SET first_request=COALESCE(first_request,?),request_count=request_count+1 WHERE id=?',(now(),t['oid']))
        db.execute('UPDATE transfers SET started=?,expires=?,size=? WHERE id=?',(now(),t['until'],size,t['id']))
    return job

def finish(database,job,complete):
    with closing(database()) as db,db:
        lock(db)
        r=one(db,'''SELECT p.transfer,p.first,p.last,t.covered,t.size,t.oid
            FROM portions p JOIN transfers t ON t.id=p.transfer WHERE p.id=?''',job)
        if not r:return
        db.execute('DELETE FROM portions WHERE id=?',(job,))
        if not complete:return
        intervals=[]
        for a,b in sorted(json.loads(r['covered'])+[[r['first'],r['last']]]):
            if intervals and a<=intervals[-1][1]+1:
                intervals[-1][1]=max(intervals[-1][1],b)
            else:intervals.append([a,b])
        if intervals==[[0,r['size']-1]]:
            # Finalization, revocation and account history commit in a single transaction.
            stamp=now()
            oid=r['oid']
            db.execute('''UPDATE orders SET completed_at=?
                      WHERE id=? AND completed_at IS NULL AND refunded IS NULL''',(stamp,oid))
            db.execute('''UPDATE transfers SET link=NULL,manifest=NULL,file=NULL,share=NULL,package=NULL,
                       finished=?,covered=? WHERE id=?''',(stamp,json.dumps(intervals),r['transfer']))
            db.execute('DELETE FROM transfers WHERE oid=? AND id<>?',(oid,r['transfer']))
            db.execute('DELETE FROM prepared WHERE oid=?',(oid,))
            db.execute('DELETE FROM handoff WHERE oid=?',(oid,))
            db.execute('DELETE FROM tickets WHERE sid IN (SELECT sid FROM scopes WHERE oid=?)',(oid,))
            # Retain only the prior user binding so another purchase in this same
            # Mini App can reuse the native login without inheriting any permissions.
            db.execute('DELETE FROM scopes WHERE oid=?',(oid,))
        else:
            db.execute('UPDATE transfers SET covered=? WHERE id=?',(json.dumps(intervals),r['transfer']))

def stream(database,job,resources,src,length):
    complete=False
    try:
        # HTTPResponse.read(n) can stall until all n bytes have arrived.
        # Forward available bytes even if the verified source is still sending.
        read=getattr(src,'read1',src.read)
        while length:
            block=read(min(length,64*1024))
            if not block:raise OSError('Incomplete package from storage')
            length-=len(block)
            yield block
        complete=True
    finally:
        try:resources.close()
        finally:finish(database,job,complete)

def limits(r,size):
    if not r:return 0,size-1
    m=re.fullmatch(r'bytes=([0-9]{0,15})-([0-9]{0,15})',r)
    require(m and (m[1] or m[2]),'Некорректный диапазон.',416)
    first=int(m[1]) if m[1] else max(0,size-int(m[2]))
    last=min(int(m[2]),size-1) if m[1] and m[2] else size-1
    require(first<=last,'Некорректный диапазон.',416)
    return first,last

def package(db,e,token,start,database,folder):
    key=verify(token)
    t=active(db,'file',key)
    method=e['REQUEST_METHOD']
    ran=e.get('HTTP_RANGE','')
    with ExitStack() as stack:
        if t['share']:
            require(t['package'] and t['package'].startswith('/packages/'+t['share']+'/'))
            con=stack.enter_context(closing(http.client.HTTPConnection('127.0.0.1',18761,timeout=60)))
            h={'Host':HOST,'X-Forwarded-Proto':'https'}
            if ran:
                require(re.fullmatch(r'bytes=[0-9]{0,15}-[0-9]{0,15}',ran),'Некорректный диапазон.',416)
                h['Range']=ran
            con.request(method,t['package'],headers=h)
            src=stack.enter_context(closing(con.getresponse()))
            require(src.status!=416,'Некорректный диапазон.',416)
            require(src.status in (200,206),'Снова подготовьте приложение в Telegram.',410)
            length=int(src.getheader('Content-Length') or 0)
            if src.status==206:
                m=re.fullmatch(r'bytes (\d+)-(\d+)/(\d+)',src.getheader('Content-Range') or '')
                require(m,'Ошибка диапазона.',502)
                first,last,size=map(int,m.groups())
                require(0<=first<=last<size and last-first+1==length,'Ошибка передачи.',502)
            else:
                first,last,size=0,length-1,length
                ran=''
        else:
            require(re.fullmatch('local:[a-f0-9]{32}',t['app']))
            f=folder/(t['app'][6:]+'.ipa')
            size=f.stat().st_size
            first,last=limits(ran,size)
            src=stack.enter_context(f.open('rb'))
            src.seek(first)
        require(size>0,'Пустой файл.',502)
        headers=[('Accept-Ranges','bytes')]
        if ran:headers.append(('Content-Range',f'bytes {first}-{last}/{size}'))
        if method=='GET':job=reserve(db,key,first,last,size)
        start(206 if ran else 200,'application/octet-stream',last-first+1,headers)
        if method=='HEAD':return []
        return stream(database,job,stack.pop_all(),src,last-first+1)
