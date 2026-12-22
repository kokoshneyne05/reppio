"""Telegram Mini App identities, prepaid access and Telegram Stars accounting."""
import base64, hashlib, hmac, json, re, secrets, time
from urllib.parse import parse_qsl
from cryptography.exceptions import InvalidSignature
from cryptography.hazmat.primitives.asymmetric.ed25519 import Ed25519PublicKey

MINI='https://ipa.abdm.dpdns.org/gate/mini'
PUBLIC=Ed25519PublicKey.from_public_bytes(bytes.fromhex('e7bf03a2fa4602af4580703d88dda5bb59f32ed8b02a56c187fe7d34caed242d'))
HOUR=3600
TERMS=('1 звезда Telegram пополняет баланс на 1 единицу. Баланс действует только в этом боте. '
       'Оплата списывается сразу за одну передачу одного приложения. На неё даётся до 60 минут с момента покупки. '
       'Пока файл не передан полностью и срок не истёк, можно повторить попытку бесплатно. '
       'Как только сервер отправил весь IPA, установка засчитывается и заказ закрывается. '
       'iOS не подтверждает серверу установку на телефоне. Для повторной установки или после истечения срока нужна новая покупка. Автопродления нет. '
       'Установка зависит от совместимости iOS, подписи и доступности сервисов Apple. '
       'Спорные списания и возвраты рассматривает продавец через /paysupport, не Telegram.')
def now():return int(time.time())
def digest(s):return hashlib.sha256(s.encode()).hexdigest()
class ShopError(Exception):pass
def require(cond,text='Доступ закрыт',code=403):
    if not cond:raise ShopError(code,text)
def one(db,query,*args):return db.execute(query,args).fetchone()
def rows(db,query,*args):return [dict(r) for r in db.execute(query,args)]
def lock(db):
    if not db.in_transaction:db.execute('BEGIN IMMEDIATE')
def schema(db):
    db.executescript('''
    CREATE TABLE IF NOT EXISTS bot(
        id INTEGER PRIMARY KEY CHECK(id=1), botid INTEGER, name TEXT DEFAULT '', secret TEXT,
        support TEXT DEFAULT '', price INTEGER DEFAULT 0, live INTEGER DEFAULT 0,
        sales INTEGER DEFAULT 0, last_hook INTEGER DEFAULT 0, configured INTEGER DEFAULT 0);
    INSERT OR IGNORE INTO bot(id) VALUES(1);
    CREATE TABLE IF NOT EXISTS tg(uid INTEGER PRIMARY KEY REFERENCES users ON DELETE RESTRICT,
        tg_id INTEGER UNIQUE NOT NULL, handle TEXT DEFAULT '', display TEXT DEFAULT '',
        joined INTEGER NOT NULL, seen INTEGER NOT NULL DEFAULT 0);
    CREATE TABLE IF NOT EXISTS offers(app TEXT PRIMARY KEY, price INTEGER NOT NULL);
    CREATE TABLE IF NOT EXISTS launches(sig TEXT PRIMARY KEY, expires INTEGER NOT NULL);
    CREATE TABLE IF NOT EXISTS bills(payload TEXT PRIMARY KEY,uid INTEGER REFERENCES tg,amount INTEGER,
        created INTEGER,checkout TEXT,charge TEXT UNIQUE,paid INTEGER,refunded INTEGER);
    CREATE TABLE IF NOT EXISTS orders(id INTEGER PRIMARY KEY,uid INTEGER NOT NULL REFERENCES tg,
        app TEXT,title TEXT,price INTEGER,created INTEGER,expires INTEGER,refunded INTEGER,
        first_request INTEGER,request_count INTEGER DEFAULT 0);
    CREATE INDEX IF NOT EXISTS ix_orders ON orders(uid,app,expires);
    CREATE INDEX IF NOT EXISTS ix_last_order ON orders(uid,app,id);
    CREATE TABLE IF NOT EXISTS journal(id INTEGER PRIMARY KEY,uid INTEGER NOT NULL REFERENCES tg,
        delta INTEGER NOT NULL,kind TEXT,reference TEXT UNIQUE NOT NULL,note TEXT,stamp INTEGER NOT NULL);
    CREATE INDEX IF NOT EXISTS ix_journal ON journal(uid);
    CREATE TABLE IF NOT EXISTS handoff(hash TEXT PRIMARY KEY,oid INTEGER REFERENCES orders,expires INTEGER);
    CREATE TABLE IF NOT EXISTS scopes(sid TEXT PRIMARY KEY REFERENCES sessions ON DELETE CASCADE,
        oid INTEGER REFERENCES orders);
    CREATE TABLE IF NOT EXISTS served(token TEXT PRIMARY KEY,oid INTEGER REFERENCES orders,stamp INTEGER);
    ''')
    if 'completed_at' not in {r[1] for r in db.execute('PRAGMA table_info(orders)')}:
        db.execute('ALTER TABLE orders ADD COLUMN completed_at INTEGER')

def config(db):return one(db,'SELECT * FROM bot WHERE id=1')
def public_config(c):
    return {k:c[k] for k in ('name','support','sales','live','price')}
def member(db,uid):
    return one(db,'SELECT * FROM tg WHERE uid=?',uid)
def balance(db,uid):return one(db,'SELECT COALESCE(SUM(delta),0) FROM journal WHERE uid=?',uid)[0]
def change(db,uid,amount,kind,ref,note):
    db.execute('INSERT INTO journal(uid,delta,kind,reference,note,stamp) VALUES(?,?,?,?,?,?)',(uid,amount,kind,ref,note,now()))
def user(db,tgid):
    return one(db,'SELECT tg.*,users.active FROM tg JOIN users ON uid=users.id WHERE tg_id=?',tgid)
def identity(db,profile):
    tid=profile.get('id')
    require(type(tid)==int and 0<tid<2**53 and not profile.get('is_bot'))
    lock(db)
    m=user(db,tid)
    if not m:
        uid=db.execute("INSERT INTO users(login,active,admin) VALUES(?,1,0)",('tg-'+secrets.token_hex(14),)).lastrowid
        db.execute('INSERT INTO tg(uid,tg_id,joined) VALUES(?,?,?)',(uid,tid,now()))
    name=' '.join(str(profile.get(k) or '') for k in ('first_name','last_name')).strip()[:100]
    db.execute('UPDATE tg SET handle=?, display=?, seen=? WHERE tg_id=?',(str(profile.get('username') or '')[:64],name,now(),tid))
    return user(db,tid)
def validate(raw,bot_id,max_age=600):
    # Telegram's official third-party validation. No bot token or client-supplied ID is trusted.
    msg='Откройте мини-приложение заново через бота в Telegram.'
    require(bot_id and isinstance(raw,str) and 1<len(raw)<16384,msg,401)
    try:
        pairs=parse_qsl(raw,strict_parsing=True,keep_blank_values=True,max_num_fields=40)
        a=dict(pairs)
        require(len(a)==len(pairs) and all('\n' not in k+v and '\r' not in k+v for k,v in pairs),msg,401)
        signature=base64.b64decode(a.pop('signature')+'===',altchars=b'-_',validate=False)
        a.pop('hash',None)
        text=str(bot_id)+':WebAppData\n'+'\n'.join(k+'='+a[k] for k in sorted(a))
        PUBLIC.verify(signature,text.encode())
        require(-30<=now()-int(a['auth_date'])<=max_age,msg,401)
        p=json.loads(a['user'])
        require(isinstance(p,dict),msg,401)
        return p,hashlib.sha256(signature).hexdigest()
    except (KeyError,ValueError,TypeError,InvalidSignature):raise ShopError(401,msg)
def mini_member(db,token):
    m=one(db,"""SELECT tg.* FROM tg JOIN sessions s ON tg.uid=s.uid JOIN users u ON u.id=s.uid
        WHERE s.token=? AND s.host='mini' AND s.expires>unixepoch() AND u.active=1 AND u.admin=0""",digest(token))
    require(m,'Откройте мини-приложение заново через бота.',401)
    return m
def current(db,uid,app):
    return one(db,'SELECT * FROM orders WHERE uid=? AND app=? AND refunded IS NULL AND completed_at IS NULL AND expires>unixepoch() ORDER BY id DESC LIMIT 1',uid,app)
def scope(db,sid):
    return one(db,'''SELECT o.* FROM scopes x JOIN orders o ON o.id=x.oid JOIN sessions s ON s.token=x.sid
        WHERE x.sid=? AND s.uid=o.uid AND o.refunded IS NULL AND o.completed_at IS NULL AND o.expires>unixepoch() AND s.expires>unixepoch()''',sid)
def authorize(db,uid,sid,key):
    if member(db,uid):
        o=scope(db,sid)
        return bool(o and o['uid']==uid and o['app']==key)
    return not config(db)['live'] and bool(one(db,'SELECT 1 FROM rights WHERE uid=? AND app=?',uid,key))
def record_request(db,token):
    lock(db)
    r=one(db,'SELECT x.oid FROM tickets t JOIN scopes x ON t.sid=x.sid WHERE t.token=?',digest(token))
    if r and db.execute('INSERT OR IGNORE INTO served VALUES(?,?,?)',(digest(token),r[0],now())).rowcount:
        db.execute('UPDATE orders SET first_request=COALESCE(first_request,?),request_count=request_count+1 WHERE id=?',(now(),r[0]))
def price_for(c,a,offers):
    return offers.get(a['id'],c['price'] if a['source']=='store' else 0)
def prices(db):return dict(db.execute('SELECT app,price FROM offers'))
def view(db,m,cat):
    c=config(db)
    uid=m['uid']
    stamp=now()
    latest={r['app']:r for r in db.execute('''SELECT o.* FROM orders o JOIN
        (SELECT max(id) AS id FROM orders WHERE uid=? GROUP BY app) z ON o.id=z.id''',(uid,))}
    items=[]
    custom=prices(db)
    for a in cat['apps'].values():
        price=price_for(c,a,custom)
        o=latest.get(a['id'])
        active=o and not o['refunded'] and not o['completed_at'] and o['expires']>stamp
        if price==0 and not active:continue
        items.append(dict(a,price=price,until=o['expires'] if active else 0,orderId=o['id'] if o else 0))
    return dict(public_config(c),member=dict(m),balance=balance(db,uid),apps=items,clock=stamp,terms=TERMS,
        ledger=rows(db,'SELECT delta,kind,note,stamp FROM journal WHERE uid=? ORDER BY id DESC LIMIT 60',uid))
def mini(db,path,data,token,cat,*,resolved=None):
    if path=='auth':raise ShopError(401,'Обновите Reppio и откройте каталог заново.')
    if path not in ('view','order'):lock(db)
    m=resolved if resolved is not None else mini_member(db,token)
    uid=m['uid']
    if path=='view':return view(db,m,cat)
    if path=='order':
        o=one(db,'''SELECT o.id,o.expires,o.completed_at,o.refunded,
            EXISTS(SELECT 1 FROM transfers t JOIN portions p ON p.transfer=t.id WHERE t.oid=o.id) AS busy
            FROM orders o WHERE o.id=? AND o.uid=?''',data['orderId'],uid)
        require(o,'Заказ не найден.',404)
        # No tokens or package URLs leave this order-status endpoint.
        t=one(db,'''SELECT id,expires,started,file IS NOT NULL AS requested,
                     link IS NULL AND manifest IS NOT NULL AS redeemed
                     FROM transfers WHERE oid=? ORDER BY id DESC LIMIT 1''',o['id'])
        return dict(o,clock=now(),support=config(db)['support'],attempt=dict(t) if t else None)
    c=config(db)
    require(c['live'] and c['sales'] and c['support'],'Продажи пока закрыты.',409)
    require(data.get('agree') is True,'Примите условия.',400)
    if path=='invoice':
        value=data.get('amount')
        require(type(value)==int and 1<=value<=10000,'Укажите от 1 до 10 000 звёзд.',400)
        require(one(db,'SELECT count(*) FROM bills WHERE uid=? AND created>unixepoch()-60',uid)[0]<8,'Подождите минуту.',429)
        payload='pay_'+secrets.token_urlsafe(20)
        db.execute('INSERT INTO bills(payload,uid,amount,created) VALUES(?,?,?,?)',(payload,uid,value,now()))
        return {'link':'https://t.me/'+c['name']+'?start='+payload}
    require(path=='buy','Не найдено',404)
    app=cat['apps'].get(data['id'])
    require(app,'Приложение недоступно.',404)
    existing=current(db,uid,app['id'])
    if existing:return {'orderId':existing['id'],'until':existing['expires'],'balance':balance(db,uid),'support':c['support']}
    # A delayed/replayed POST must never buy a second copy after completion.
    last=one(db,'SELECT max(id) FROM orders WHERE uid=? AND app=?',uid,app['id'])[0] or 0
    require(data.get('previous')==last,'Состояние покупки изменилось. Обновите каталог и подтвердите покупку заново.',409)
    price=price_for(c,app,prices(db))
    require(price>0 and data.get('price')==price,'Цена изменилась. Обновите каталог.',409)
    require(balance(db,uid)>=price,'Недостаточно средств. Пополните баланс.',402)
    stamp=now()
    cursor=db.execute('INSERT INTO orders(uid,app,title,price,created,expires) VALUES(?,?,?,?,?,?)',(uid,app['id'],app['name'],price,stamp,stamp+HOUR))
    change(db,uid,-price,'order','order:'+str(cursor.lastrowid),app['name'])
    return {'orderId':cursor.lastrowid,'until':stamp+HOUR,'balance':balance(db,uid),'support':c['support']}

def button():
    return {'inline_keyboard':[[{'text':'Открыть Reppio','web_app':{'url':MINI}}]]}
def message(tid,body,**opts):
    return dict(method='sendMessage',chat_id=tid,text=body,**opts)
def invoice_match(db,m,payload,currency,total):
    if not m or currency!='XTR' or type(total)!=int or not isinstance(payload,str):return None
    return one(db,'SELECT * FROM bills WHERE payload=? AND uid=? AND amount=?',payload,m['uid'],total)
def refund_stars(db,uid,charge):
    b=one(db,'SELECT * FROM bills WHERE uid=? AND charge=? AND paid IS NOT NULL',uid,charge)
    require(b,'Платёж не найден.',404)
    if not b['refunded']:
        db.execute('UPDATE bills SET refunded=unixepoch() WHERE payload=?',(b['payload'],))
        change(db,uid,-b['amount'],'stars_refund','stars_refund:'+charge,'Возврат Telegram Stars')
def webhook(db,secret,update):
    c=config(db)
    require(c['secret'] and hmac.compare_digest(c['secret'],digest(secret)),'Не найдено',404)
    lock(db)
    db.execute('UPDATE bot SET last_hook=unixepoch() WHERE id=1')
    support='Поддержка — https://t.me/'+c['support'] if c['support'] else 'Контакт поддержки ещё не задан.'
    q=update.get('pre_checkout_query')
    if q:
        m=user(db,q['from']['id'])
        b=invoice_match(db,m,q.get('invoice_payload'),q.get('currency'),q.get('total_amount'))
        ok=bool(b and m['active'] and c['live'] and c['sales'] and not b['paid'] and b['created']>now()-1800 and
                (not b['checkout'] or b['checkout']==q['id']))
        answer=dict(method='answerPreCheckoutQuery',pre_checkout_query_id=q['id'],ok=ok)
        if ok:db.execute('UPDATE bills SET checkout=? WHERE payload=?',(q['id'],b['payload']))
        else:answer['error_message']='Счёт устарел или недоступен. Создайте новый в боте.'
        return answer
    msg=update.get('message',{})
    sender=msg.get('from',{})
    if msg.get('chat',{}).get('type')!='private' or sender.get('is_bot') or not sender.get('id'):return {}
    tid=sender['id']
    if msg['chat']['id']!=tid:return {}
    m=identity(db,sender)
    uid=m['uid']
    pay=msg.get('successful_payment') or msg.get('refunded_payment')
    if pay:
        charge=pay.get('telegram_payment_charge_id')
        b=invoice_match(db,m,pay.get('invoice_payload'),pay.get('currency'),pay.get('total_amount'))
        if not b or not charge:return message(tid,'Не удалось сопоставить счёт. '+support)
        if msg.get('refunded_payment'):
            if b['charge']==charge and b['paid']:refund_stars(db,uid,charge)
            return {}
        if one(db,'SELECT 1 FROM bills WHERE charge=?',charge):return {}
        if b['paid'] or not b['checkout']:return message(tid,'Нужно сверить платёж. '+support)
        db.execute('UPDATE bills SET paid=unixepoch(),charge=? WHERE payload=?',(charge,b['payload']))
        change(db,uid,b['amount'],'stars','stars:'+charge,'Пополнение в Telegram')
        return message(tid,f"Оплата получена. Баланс — {balance(db,uid)} ★. Выберите приложение и подтвердите покупку.",reply_markup=button())
    words=(msg.get('text') or '').strip().split()
    cmd=words[0].split('@')[0] if words else ''
    if cmd=='/terms':return message(tid,TERMS)
    if cmd in ('/support','/paysupport'):return message(tid,support+'\nВаш Telegram ID — '+str(tid)+'. Не присылайте пароли или коды подтверждения.')
    if not m['active']:return message(tid,'Аккаунт отключён. '+support)
    if cmd=='/start' and len(words)==2 and words[1].startswith('pay_'):
        b=one(db,'SELECT * FROM bills WHERE payload=? AND uid=?',words[1],uid)
        if not c['sales'] or not c['live'] or not b or b['paid'] or b['created']<=now()-1800:
            return message(tid,'Счёт недействителен. Создайте новый.',reply_markup=button())
        return {'method':'sendInvoice','chat_id':tid,'title':'Пополнение баланса',
            'description':'Пополнение для покупок в каталоге. Одна покупка даёт одну полную передачу IPA. На неё отводится до 60 минут.',
            'provider_token':'','currency':'XTR','prices':[{'label':'Баланс', 'amount':b['amount']}],
            'payload':b['payload'],'start_parameter':b['payload']}
    if cmd=='/balance':return message(tid,f'Ваш баланс — {balance(db,uid)} ★',reply_markup=button())
    return message(tid,'Reppio · Приложения для iPhone и iPad\n\nВыберите приложение в каталоге. На установку даётся до 60 минут с момента покупки. Когда сервер передаст весь файл, заказ закроется. Для следующей установки нужна новая покупка.\n\n/terms — условия\n/paysupport — помощь с оплатой',reply_markup=button())

def panel_summary(db):
    import devices
    c=config(db)
    conf=dict(public_config(c),sessionPolicy=devices.policy(db),botid=c['botid'],last_hook=c['last_hook'],configured=c['configured'])
    members=rows(db,'''SELECT t.*,u.active,
        (SELECT count(*) FROM devices d JOIN sessions s ON d.sid=s.token
          WHERE s.uid=t.uid AND s.expires>unixepoch()) AS devices,
        (SELECT COALESCE(sum(delta),0) FROM journal j WHERE j.uid=t.uid) AS balance,
        (SELECT count(*) FROM orders o WHERE o.uid=t.uid AND o.refunded IS NULL) AS purchases,
        (SELECT count(*) FROM orders o WHERE o.uid=t.uid AND o.completed_at IS NOT NULL) AS downloads
        FROM tg t JOIN users u ON t.uid=u.id ORDER BY t.seen DESC''')
    return dict(config=conf,members=members,offers=prices(db),
      orders=rows(db,'''SELECT o.*,tg.tg_id,tg.handle FROM orders o JOIN tg ON o.uid=tg.uid ORDER BY o.id DESC LIMIT 100'''),
      ledger=rows(db,'''SELECT j.id,j.uid,tg.tg_id,j.delta,j.stamp,j.kind,j.note FROM journal j JOIN tg ON tg.uid=j.uid ORDER BY j.id DESC LIMIT 100'''),
      stats=dict(one(db,'''SELECT (SELECT count(*) FROM tg) people,
          (SELECT COALESCE(sum(amount),0) FROM bills WHERE paid IS NOT NULL AND refunded IS NULL) paid,
          (SELECT count(*) FROM orders WHERE refunded IS NULL) purchases,
          (SELECT count(*) FROM orders WHERE completed_at IS NOT NULL) downloads''')))
def admin(db,route,d,cat):
    import devices
    lock(db)
    c=config(db)
    if route=='summary':return panel_summary(db)
    if route=='session-policy':return devices.configure(db,d)
    if route=='configure':
        tid=d['botid']
        name=d['name']
        require(type(tid)==int and 0<tid<2**53 and re.fullmatch('[a-zA-Z0-9_]{3,48}',name),'Проверьте бота.',400)
        require(not c['botid'] or c['botid']==tid,'У панели уже есть бот. Настройте тот же Telegram ID.',409)
        secret=secrets.token_urlsafe(32)
        db.execute('UPDATE bot SET botid=?,name=?,secret=?,configured=unixepoch(),last_hook=0 WHERE id=1',(tid,name,digest(secret)))
        return {'hook':secret}
    if route=='settings':
        support=re.sub('^(https?://t[.]me/|@)','',d.get('support','').strip()).strip('/')
        require(not support or re.fullmatch('[A-Za-z][A-Za-z0-9_]{3,31}',support),'Укажите Telegram @username поддержки.',400)
        p=d['price']
        require(type(p)==int and 0<=p<=10000,'Цена от 0 до 10 000.',400)
        live=bool(c['live'] or d.get('live') is True)
        sales=d.get('sales') is True
        if live and not c['live']:
            require(c['last_hook'] and c['name'],'Сначала подключите бота и отправьте ему /start.',409)
            db.execute("DELETE FROM sessions WHERE host='ipa.abdm.dpdns.org'")
        if not support:
            require(not one(db,'SELECT 1 FROM orders WHERE expires>unixepoch() AND refunded IS NULL AND completed_at IS NULL'),'Укажите поддержку для действующих заказов.',400)
        if sales:
            require(live and support,'Укажите поддержку и подключите бота.',400)
            require(p or one(db,'SELECT 1 FROM offers WHERE price>0'),'Задайте цену хотя бы одному приложению.',400)
        db.execute('UPDATE bot SET price=?,support=?,live=?,sales=? WHERE id=1',(p,support,live,sales))
        return {}
    if route=='price':
        k=d['id'];p=d.get('price')
        require(k in cat['apps'],'Приложение не найдено.',404)
        if p is None:db.execute('DELETE FROM offers WHERE app=?',(k,))
        else:
            require(type(p)==int and 0<=p<=10000,'Цена от 0 до 10 000.',400)
            db.execute('INSERT OR REPLACE INTO offers VALUES(?,?)',(k,p))
        return {}
    if route=='attach':
        uid=d['uid'];tid=int(d['telegram'])
        require(0<tid<2**53 and one(db,'SELECT 1 FROM users WHERE id=? AND admin=0',uid),'Укажите Telegram ID пользователя.',400)
        require(not member(db,uid) and not user(db,tid),'Этот профиль или Telegram ID уже привязан.',409)
        db.execute('INSERT INTO tg(uid,tg_id,joined) VALUES(?,?,?)',(uid,tid,now()))
        db.execute('DELETE FROM sessions WHERE uid=?',(uid,))
        return {}
    if route=='refund':
        order=one(db,'SELECT * FROM orders WHERE id=?',d['id'])
        require(order and not order['refunded'],'Заказ уже возвращён или не найден.',409)
        db.execute('UPDATE orders SET refunded=unixepoch() WHERE id=?',(order['id'],))
        db.execute('DELETE FROM scopes WHERE oid=?',(order['id'],))
        db.execute('DELETE FROM transfers WHERE oid=?',(order['id'],))
        db.execute('DELETE FROM prepared WHERE oid=?',(order['id'],))
        change(db,order['uid'],order['price'],'refund','refund:'+str(order['id']),order['title'])
        return {}
    uid=d['uid']
    require(member(db,uid),'Профиль не найден.',404)
    if route=='adjust':
        amount=d.get('amount');reason=str(d.get('reason','')).strip()
        require(type(amount)==int and 0<abs(amount)<=100000 and 1<=len(reason)<=140,'Укажите сумму и причину.',400)
        require(amount>0 or balance(db,uid)+amount>=0,'На балансе недостаточно средств.',409)
        ref=d['ref']
        require(re.fullmatch('[a-f0-9-]{24,64}',ref),'Обновите страницу.',400)
        if not one(db,'SELECT 1 FROM journal WHERE reference=?','admin:'+ref):
            change(db,uid,amount,'admin','admin:'+ref,reason)
    elif route=='stars-refund':
        refund_stars(db,uid,d['charge'])
    elif route=='revoke-one':return devices.revoke_one(db,uid,d.get('ref'))
    elif route=='revoke':
        db.execute('DELETE FROM sessions WHERE uid=?',(uid,))
        db.execute('DELETE FROM prepared WHERE oid IN (SELECT id FROM orders WHERE uid=?)',(uid,))
        db.execute('''DELETE FROM transfers WHERE oid IN (SELECT id FROM orders WHERE uid=?)
                   AND started IS NULL''',(uid,))
    elif route=='block':
        db.execute('UPDATE users SET active=? WHERE id=? AND admin=0',(int(d['active'] is True),uid))
        db.execute('DELETE FROM sessions WHERE uid=?',(uid,))
        db.execute('DELETE FROM transfers WHERE oid IN (SELECT id FROM orders WHERE uid=?)',(uid,))
        db.execute('DELETE FROM prepared WHERE oid IN (SELECT id FROM orders WHERE uid=?)',(uid,))
        db.execute('DELETE FROM handoff WHERE oid IN (SELECT id FROM orders WHERE uid=?)',(uid,))
    elif route=='history':
        return dict(sessions=devices.list_for(db,uid),orders=rows(db,'SELECT * FROM orders WHERE uid=? ORDER BY id DESC LIMIT 100',uid),
                    ledger=rows(db,'SELECT stamp,delta,note,kind FROM journal WHERE uid=? ORDER BY id DESC LIMIT 100',uid),
                    payments=rows(db,'SELECT charge,amount,paid,refunded FROM bills WHERE uid=? AND paid IS NOT NULL ORDER BY paid DESC LIMIT 100',uid))
    else:require(False,'Не найдено',404)
    return {}
