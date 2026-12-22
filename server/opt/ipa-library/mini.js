'use strict';
const web=window.Telegram?.WebApp;
const {safe,date,countdown,support,ledger}=shopUI;
const $=s=>document.querySelector(s),root=$('#root'),dlg=$('#dialog');
let watchOrder=null;
let auth='',state,offset=0,mode='catalog',topic='',query='',loading=false,refreshTimer,revision=0;
const clock=()=>Math.floor((Date.now()+offset)/1000);
const amount=a=>(a.size/1048576).toFixed(1)+' МБ';
const art=a=>a.icon?'<img loading="lazy" alt="" src="/gate/art/'+safe(a.icon)+'">':'<span class="tile">'+safe(a.name[0])+'</span>';
const meta=a=>'<div class="info"><h3>'+safe(a.name)+'</h3><small>'+safe(a.category||'IPA')+'</small><small>'+safe(a.version)+' · '+amount(a)+(a.ios?' · iOS '+safe(a.ios)+'+':'')+'</small></div>';
function note(t){const n=$('#toast');n.textContent=t;n.hidden=false;clearTimeout(n.timer);n.timer=setTimeout(()=>n.hidden=true,4500)}
function sessionEnded(message){
 auth='';state=null;revision++;watchOrder=null;
 clearTimeout(refreshTimer);
 if(dlg.open)dlg.close();
 dlg.replaceChildren();
 try{sessionStorage.removeItem('mini.return')}catch{}
 root.innerHTML='<div class="empty launchError"><img data-logo src="'+reppioTheme.logo()+'" width="56" alt=""><h2>Сеанс завершён</h2><p>'+safe(message)+'</p></div>'
}
async function post(route,data={}){
 const r=await fetch('/gate/mini/'+route,{method:'POST',credentials:'same-origin',cache:'no-store',headers:{'X-Portal':'1','X-Reppio-Context':auth,'Content-Type':'application/json'},body:JSON.stringify(data)});
 const j=await r.json().catch(()=>({}));
 if(r.status===401&&auth)sessionEnded('Откройте Reppio из меню бота, чтобы войти заново.');
 if(!r.ok)throw Error(j.error||'Запрос не выполнен. Проверьте соединение.');
 return j
}
function dialog(title,content){
 watchOrder=null;
 dlg.innerHTML='<div class="stack"><div class="between"><h2 class="app-title">'+safe(title)+'</h2><button class="close" aria-label="Закрыть">×</button></div>'+content+'<div role="alert" class="error"></div></div>';
 dlg.querySelector('.close').onclick=()=>dlg.close();
 if(!dlg.open)dlg.showModal();
 web?.BackButton?.show()
}
function run(btn,fn){
 btn.onclick=async()=>{
  btn.disabled=true;
  const error=dlg.querySelector('.error');if(error)error.textContent='';
  try{await fn()}catch(err){
   if(dlg.open&&error?.isConnected)error.textContent=err.message;else note(err.message)
  }finally{btn.disabled=false}
 }
}
function acceptTerms(){
 return '<details class="fine"><summary>Условия оплаты</summary><p>'+safe(state.terms)+'</p></details><label class="row"><input type="checkbox" id="consent"><span>Принимаю условия оплаты</span></label>'
}
function consent(){if(!$('#consent').checked)throw Error('Сначала подтвердите условия оплаты.')}
function topup(suggest=100){
 dialog('Пополнить баланс','<p>Сейчас на балансе <b>'+state.balance+' ★</b>. В чате бота нажмите «Запустить», если Telegram предложит. Оплатите счёт в Stars и вернитесь в каталог, чтобы купить приложение.</p><div class="presets">'+[50,100,250,500].map(v=>'<button data-amt="'+v+'">'+v+' ★</button>').join('')+'</div><label class="field">Сумма в звёздах<input id="amount" type="number" inputmode="numeric" min="1" max="10000" value="'+Math.min(suggest,10000)+'"></label>'+acceptTerms()+'<button id="invoice" class="primary wide">Получить счёт в чате</button>');
 dlg.querySelectorAll('[data-amt]').forEach(b=>b.onclick=()=>$('#amount').value=b.dataset.amt);
 run($('#invoice'),async()=>{
  consent();const amount=Number($('#amount').value);
  if(!Number.isInteger(amount)||amount<1||amount>10000)throw Error('Введите от 1 до 10 000 звёзд.');
  const r=await post('invoice',{amount,agree:true});dlg.close();
  web.openTelegramLink(r.link)
 })
}
function confirmBuy(a){
 if(a.until>clock()){paid(a);return}
 const missing=a.price-state.balance;
 dialog(a.name,'<div class="item">'+art(a)+meta(a)+'</div><div class="stack pricebox"><div class="between"><span>На балансе</span><strong>'+state.balance+' ★</strong></div><div class="between"><span>Одна установка</span><strong>'+a.price+' ★</strong></div></div>'+
 '<p>Сумма спишется сразу. На загрузку даётся до 60 минут. Как только сервер передаст весь IPA, установка будет засчитана, а заказ закроется. Повторная установка оплачивается отдельно.</p>'+
 (a.source==='store'?'<small>Для этого приложения может потребоваться вход в Apple Account через сторонний сервис на сервере Reppio. Время авторизации входит в оплаченный час.</small>':'')+
 (missing>0?'<button id="fund" class="primary wide">Пополнить на '+missing+' ★</button>':acceptTerms()+'<button id="buy" class="primary wide">Купить за '+a.price+' ★</button>'));
 if(missing>0){$('#fund').onclick=()=>topup(missing);return}
 run($('#buy'),async()=>{
  consent();
  const r=await post('buy',{id:a.id,price:a.price,agree:true,previous:a.orderId});
  revision++;
  state.balance=r.balance;state.support=r.support;a.until=r.until;a.orderId=r.orderId;
  const selected=state.apps.find(x=>x.id===a.id);
  if(selected){selected.until=r.until;selected.orderId=r.orderId}
  web?.HapticFeedback?.notificationOccurred('success');
  render();
  paid(a,true);
 })
}
async function portal(route,body){
 const r=await fetch('/gate/'+route,{method:'POST',credentials:'same-origin',cache:'no-store',headers:{'X-Portal':'1','Content-Type':'application/json'},body:JSON.stringify(body)});
 const j=await r.json().catch(()=>({}));
 if(!r.ok)throw Error(j.error||'Откройте покупку заново.');
 return j
}
function paid(a,resumed=false){
 const current=state.apps.find(x=>x.id===a.id)||a;
 dialog('Оплачено','<div class="item">'+art(current)+meta(current)+'</div><div class="receipt"><small>Осталось времени на загрузку</small><strong id="remaining"></strong><small>Крайний срок — '+date(current.until)+'</small></div><div id="phase" class="stack" aria-live="polite"></div>'+support(state.support)+'<small>После полной передачи файла заказ закроется. Если загрузка прервётся, до истечения времени можно повторить попытку бесплатно.</small>');
 const phase=$('#phase'),live=()=>dlg.open&&phase.isConnected&&clock()<current.until;
 const oid=current.orderId;
 let checking=false,onAttempt=null;
 async function checkOrder(){
  if(!phase.isConnected||!dlg.open||checking||document.hidden)return;
  checking=true;
  try{
   const observer=onAttempt;
   const status=await post('order',{orderId:oid});
   if(!dlg.open||!phase.isConnected||watchOrder!==checkOrder)return;
   if(status.completed_at||status.refunded||status.clock>=status.expires){
    const refunded=!!status.refunded,completed=!refunded&&!!status.completed_at;
    const title=refunded?'Покупка возвращена':completed?'Установка засчитана':'Время истекло';
    const line=refunded?'Стоимость покупки вернулась на баланс.':completed?
      'Сервер передал весь файл. Проверьте приложение на экране «Домой». Для повторной установки нужна новая покупка.':
      'Срок покупки закончился. Чтобы запустить установку, купите приложение заново.';
    revision++;
    const selected=state.apps.find(x=>x.id===current.id);
    if(selected?.orderId===oid)selected.until=0;
    dialog(title,'<div class="item">'+art(current)+meta(current)+'</div><small>Заказ №'+oid+(completed?' · '+date(status.completed_at):'')+'</small><p>'+line+'</p><button id="done" class="wide primary">В каталог</button>'+support(status.support||state.support));
    $('#done').onclick=()=>{mode='catalog';topic='';query='';dlg.close();render()};
    const help=dlg.querySelector('[data-support]');
    if(help)help.onclick=e=>{e.preventDefault();web.openTelegramLink(help.href)};
    render();wake();return
   }
   if(observer&&observer===onAttempt)observer(status)
  }catch(e){
   if(live()&&onAttempt)onAttempt(null)
   if(phase.isConnected&&dlg.open&&e.message.includes('заново'))note(e.message)
  }
  finally{checking=false}
 }
 watchOrder=checkOrder;
 checkOrder();
 const help=dlg.querySelector('[data-support]');
 if(help)help.onclick=e=>{e.preventDefault();web.openTelegramLink(help.href)};
 function expired(){
  onAttempt=null;
  phase.innerHTML='<p>Время истекло. Для новой покупки вернитесь в каталог.</p>';
  checkOrder();wake()
 }
 countdown($('#remaining'),current.until-clock(),expired);
 function next(title,description,action){
  if(!live())return;
  phase.innerHTML='<button class="wide primary" id="install">'+safe(title)+'</button><small>'+safe(description)+'</small>';
  run(phase.querySelector('button'),action)
 }
 async function ready(data={}){
  if(current.source==='store'&&!data.prepared)throw Error('Подготовьте приложение ещё раз.');
  if(!live())return;
  onAttempt=null;
  phase.textContent='Готовим ссылку установки…';
  let r;
  const prefix='itms-services://?action=download-manifest&url=';
  try{
   r=await post('open',{id:current.id,orderId:oid,prepared:data.prepared,direct:true});
   if(!live())return;
   if(!/^[A-Za-z0-9_-]{43}$/.test(r.token)||!Number.isInteger(r.transfer)||
      !Number.isFinite(r.expires)||!r.url?.startsWith(prefix))throw Error('Неверная ссылка установки.');
   const manifest=decodeURIComponent(r.url.slice(prefix.length));
   if(!manifest.startsWith(location.origin+'/ota/once/')||
      !/^\/ota\/once\/[A-Za-z0-9_-]{43}\/manifest\.plist$/.test(manifest.slice(location.origin.length)))
    throw Error('Неверная ссылка установки.')
  }catch(e){
   if(live()){
    next('Повторить',e instanceof TypeError?'Нет ответа от сервера. Проверьте соединение.':e.message,()=>ready(data));
    checkOrder()
   }
   return
  }
  const browserUrl=location.origin+'/gate/install#'+r.token;
  phase.innerHTML='<a class="btn primary wide" rel="noopener noreferrer" target="_blank" id="direct">Установить на iPhone</a><small id="hint"></small><button class="wide" id="fallback">Открыть в Safari</button>';
  const direct=phase.querySelector('#direct'),hint=phase.querySelector('#hint'),fallback=phase.querySelector('#fallback');
  const ios=web.platform==='ios'||/iPhone|iPad|iPod/.test(navigator.userAgent);
  let mode='ready',pressed=0,seen=false;
  const active=()=>live()&&phase.contains(hint);
  const stale=()=>clock()>=r.expires-2;
  function retry(message){
   if(!active())return;
   onAttempt=null;
   next('Повторить установку',message,()=>ready(data))
  }
  function safari(message){
   direct.remove();
   fallback.className='wide primary';fallback.disabled=false;
   phase.prepend(fallback);hint.textContent=message
  }
  function expiredLink(){
   if(active()&&!seen&&stale())retry('Срок ссылки истёк. Заказ ещё действует.')
  }
  function observe(status){
   if(!active())return;
   if(!status){
    hint.textContent='Не удалось проверить статус. Проверьте соединение.';
    return
   }
   const t=status.attempt;
   if(!t||t.id!==r.transfer){
    retry('Ссылка больше не действует. Получите новую для этого заказа.');return
   }
   if(status.busy){
    seen=true;mode='busy';phase.replaceChildren(hint);
    hint.textContent='Передаём файл на устройство. Проверьте экран «Домой».';return
   }
   if(t.started){
    retry('Сейчас файл не передаётся. Если загрузка прервалась, повторите попытку.');return
   }
   if(t.requested){
    if(mode!=='requested'){
     mode='requested';seen=true;direct.remove();fallback.remove();
     hint.textContent='Устройство запросило установку. Подтвердите её в iOS.';
     const btn=document.createElement('button');
     btn.textContent='Если загрузка не началась';btn.className='wide';
     btn.onclick=()=>retry('Если установка не началась, можно получить новую ссылку.');
     phase.append(btn)
    }
    return
   }
   if(stale()){expiredLink();return}
   if(t.redeemed){
    retry('Ссылка открыта в браузере. Нажмите там «Установить». Если страница закрыта, получите новую ссылку.');return
   }
   if(mode==='direct'&&Date.now()-pressed>=4000){
    mode='fallback';
    safari('Сервер пока не получил запрос от iOS. Если окно не появилось, продолжите в Safari.')
   }else if(mode==='browser'&&Date.now()-pressed>=4000){
    mode='fallback';
    safari('Страница ещё не запросила ссылку. Если браузер не открылся, нажмите снова.')
   }
  }
  function waitForRequest(kind){
   mode=kind;pressed=Date.now();
   hint.textContent=kind==='direct'?'Ждём запроса от iOS…':'Ждём открытия страницы установки…';
   fallback.disabled=true;
   setTimeout(()=>{if(active()&&!seen)fallback.disabled=false},1200);
   setTimeout(()=>{if(active())checkOrder()},1300);
   setTimeout(()=>{if(active())checkOrder()},4100)
  }
  direct.href=r.url;
  hint.textContent='Подтвердите установку в iOS. Если Telegram не откроет окно, используйте Safari.';
  direct.onclick=e=>{
   if(!active()||mode!=='ready'||stale()){e.preventDefault();expiredLink();return}
   // A real user tap opens a new target via Telegram's native navigation handler.
   direct.textContent='Ждём ответа iOS…';
   waitForRequest('direct')
  };
  fallback.onclick=()=>{
   if(!active()||seen||fallback.disabled)return;
   if(stale()){expiredLink();return}
   try{
    web.openLink(browserUrl,{try_instant_view:false,try_browser:'safari'});
    direct.remove();waitForRequest('browser')
   }catch{
    safari('Не удалось открыть браузер. Нажмите ещё раз или обновите Telegram.')
   }
  };
  if(!ios)safari('Для установки откройте заказ на iPhone или iPad.');
  onAttempt=observe;
  setTimeout(expiredLink,Math.max(0,r.expires-clock()-2)*1000)
 }
 function login(){
  if(!live())return;
  // Only transient Mini App state is resumed. The provider handles its own sign-in.
  try{
   sessionStorage.setItem('mini.return',JSON.stringify({id:current.id,orderId:oid,until:current.until,tg:state.member.tg_id}));
  }catch{note('Разрешите хранение данных в Telegram и повторите попытку.');return}
  web.BackButton?.hide();
  location.replace('/login?connect')
 }
 async function start(){
  if(!live())return;
  phase.innerHTML='<p>Подготавливаем приложение…</p><progress></progress>';
  try{
   const stage=await post('stage',{id:current.id});
   if(stage.prepared)return ready(stage);
   if(!live())return;
   await prepareStore(current,{phase,live,call:portal,onLogin:login,onReady:ready,again:start})
  }catch(e){if(live())next('Повторить подготовку',e instanceof TypeError?'Нет ответа от сервера. Проверьте соединение.':e.message,start)}
 }
 if(current.source==='local')ready();
 else if(resumed)start();
 else next('Продолжить установку','Проверим готовность приложения. Повторного списания не будет.',start)
}
function account(){
 dialog('Мой профиль','<div><h3>'+safe(state.member.display||state.member.handle)+'</h3><small>Telegram ID '+state.member.tg_id+'</small></div><div class="between"><h2>'+state.balance+' ★</h2><button id="fund" class="primary" '+(state.sales?'':'disabled')+'>Пополнить</button></div><h3>Операции</h3><div class="logs">'+ledger(state.ledger)+'</div><button id="refresh">Обновить баланс</button><button id="forget" class="ghost">Выйти на этом устройстве</button>');
 $('#fund').onclick=()=>topup();
 run($('#forget'),async()=>{
  if(!confirm('Завершить сеанс на этом устройстве? При следующем открытии Reppio проверит аккаунт Telegram заново.'))return;
  await post('forget');sessionEnded('Откройте каталог из меню бота, чтобы войти заново.')
 });
 run($('#refresh'),async()=>{await refresh(true);account()})
}
function render(){
 const name=state.member.display||state.member.handle||'Профиль';
 const active=state.apps.filter(a=>a.until>clock()).length;
 root.innerHTML='<div class="between minihead"><span class="brand"><img width="36" height="36" data-logo src="'+reppioTheme.logo()+'" alt="">Reppio</span><div class="row"><button type="button" class="scheme" data-theme-toggle aria-label="Сменить тему"></button><button id="wallet" class="tint" aria-label="Баланс '+state.balance+' звёзд"><span class="star">★</span>'+state.balance+'<span class="add">+</span></button><button id="me" aria-label="Профиль '+safe(name)+'">'+safe(Array.from(name.trim())[0]?.toUpperCase()||'Я')+'</button></div></div>'+
 '<section class="shophead"><h1>Приложения</h1><p>Для iPhone и iPad</p><div class="orbit" aria-hidden="true"><i></i><i></i><i></i><b></b></div></section>'+
 (!state.sales?'<p class="notice">Продажи пока закрыты. Оплаченные заказы действуют до полной передачи файла или окончания срока.</p>':'')+
 '<div class="tabs"><button id="catalog">Каталог <span>'+state.apps.length+'</span></button><button id="mine">Мои покупки <span>'+active+'</span></button></div>'+
 '<label class="search"><input type="search" placeholder="Найти приложение" aria-label="Поиск" id="find"></label><div class="chips"></div><section id="items" class="grid"></section>';
 reppioTheme.sync();
 $('#wallet').onclick=account;$('#me').onclick=account;
 for(const id of ['mine','catalog']){
  $('#'+id).classList.toggle('chosen',mode===id);
  $('#'+id).onclick=()=>{mode=id;query='';topic='';render()}
 }
 const topics=[...new Set(state.apps.flatMap(a=>a.category?a.category.split(', '):['Свои IPA']))].sort((a,b)=>a.localeCompare(b,'ru'));
 function chips(){
  $('.chips').innerHTML=['',...topics].map(t=>'<button class="compact '+(topic===t?'tint':'ghost')+'" data-topic="'+safe(t)+'">'+safe(t||'Все')+'</button>').join('');
  root.querySelectorAll('[data-topic]').forEach(b=>b.onclick=()=>{topic=b.dataset.topic;chips();draw()})
 }
 function draw(){
  const q=query.toLowerCase().trim();
  const list=state.apps.filter(a=>(mode!=='mine'||a.until>clock())&&(!topic||(a.category||'Свои IPA').split(', ').includes(topic))&&[a.name,a.alias,a.bundle,a.category].join(' ').toLowerCase().includes(q));
  $('#items').innerHTML=list.map(a=>'<article class="item">'+art(a)+meta(a)+'<button class="compact '+(a.until>clock()?'primary':'tint')+'" data-id="'+safe(a.id)+'" '+(a.until<=clock()&&(!state.sales||!a.price)?'disabled':'')+'>'+(a.until>clock()?'Установить':a.price+' <span class="star">★</span>')+'</button></article>').join('')||
    '<div class="empty"><h3>'+(mode==='mine'?'Нет активных покупок':'Пока нет приложений')+'</h3><p>'+(query||topic?'Измените запрос или категорию.':'Обновите каталог позже.')+'</p></div>';
  root.querySelectorAll('[data-id]').forEach(b=>b.onclick=()=>confirmBuy(state.apps.find(a=>a.id===b.dataset.id)))
 }
 $('#find').value=query;$('#find').oninput=e=>{query=e.target.value;draw()};chips();draw();
}
async function refresh(force=false){
 if(!auth||loading)return;
 loading=true;
 try{
  const version=revision,next=await post('view');
  if(revision!==version)return;
  state=next;offset=state.clock*1000-Date.now();
  state.apps.sort((a,b)=>a.name.localeCompare(b.name,'ru'));
  if(!dlg.open||force)render()
 }finally{loading=false}
}
function wake(){watchOrder?.();clearTimeout(refreshTimer);refreshTimer=setTimeout(()=>refresh().catch(e=>note(e.message)),300)}
setInterval(()=>{if(!document.hidden&&dlg.open)watchOrder?.()},3500);
setInterval(()=>{if(auth&&!document.hidden&&!watchOrder)post('check').catch(()=>{})},60000);
setInterval(()=>{
 if(auth&&!document.hidden&&!dlg.open&&state?.apps.some(a=>a.until))wake()
},20000);
dlg.addEventListener('close',()=>{watchOrder=null;web?.BackButton?.hide();wake()});
document.addEventListener('visibilitychange',()=>{if(!document.hidden)wake()});
(async()=>{
 try{
  if(!web?.initData)throw Error('Откройте каталог через кнопку в чате Telegram-бота.');
  web.ready();web.expand();
  web.BackButton?.onClick(()=>dlg.close());
  web.onEvent('activated',wake);
  let saved=null;
  try{
   saved=JSON.parse(sessionStorage.getItem('mini.return')||'null');
   sessionStorage.removeItem('mini.return')
  }catch{}
  const resume=location.search==='?resume';
  const order=(resume||location.search==='?back')?saved:null;
  if(resume||location.search==='?back')history.replaceState(null,'','/gate/mini');
  const t=await post('enter',{initData:web.initData,previous:order?.access});
  auth=t.context;
  if(order)mode='mine';
  await refresh(true);
  if(order&&order.tg===state.member.tg_id){
   const app=state.apps.find(a=>a.id===order.id&&a.orderId===order.orderId&&a.until===order.until&&a.until>clock());
   if(app)paid(app,resume);else note('Время покупки истекло или доступ закрыт.')
  }
 }catch(err){
  root.innerHTML='<div class="empty launchError"><img data-logo src="'+reppioTheme.logo()+'" width="52" alt=""><h2>Reppio</h2><p>'+safe(err instanceof TypeError?'Нет ответа от сервера. Проверьте соединение.':err.message)+'</p></div>'
 }
})();
