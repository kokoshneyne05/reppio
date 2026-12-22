'use strict';
window.botAdmin=(()=>{
 const {date,ledger}=shopUI;
 const bot=()=>state.botAdmin;
 const request=(route,body={})=>call('bot/'+route,body);
 const options=['members','orders','payments','settings'];
 const tabs=()=>'<button id="members">Telegram <span>'+bot().members.length+'</span></button><button id="orders">Установки</button><button id="payments">Баланс</button><button id="settings">Настройки бота</button>';
 const bind=()=>{for(const t of options)$('#'+t).onclick=()=>{tab=t;render()}};
 function metrics(){
  const m=bot().stats;
  return '<div class="metrics">'+[['Профили',m.people],['Пополнено',m.paid+' ★'],['Покупки',m.purchases],['Засчитано',m.downloads]].map(([label,v])=>'<div><small>'+label+'</small><strong>'+v+'</strong></div>').join('')+'</div>'
 }
 function handle(el,action){
  el.onclick=async()=>{
   el.disabled=true;
   try{await action()}catch(e){if(dlg.open&&dlg.querySelector('.error'))dlg.querySelector('.error').textContent=e.message;else toast(e.message)}
   finally{el.disabled=false}
  }
 }
 function paint(){
  const s=$('#section');
  if(tab==='settings'){settings(s);return}
  s.className='stack';s.innerHTML=metrics()+'<div id="body"></div>';
  if(tab==='payments'){
   $('#body').innerHTML='<div class="between"><h2>Операции</h2><button id="reload">Обновить</button></div>'+ledger(bot().ledger);
   handle($('#reload'),load);return
  }
  if(tab==='orders'){
   $('#body').innerHTML='<div class="between"><h2>Покупки и установки</h2><button id="reload">Обновить</button></div><p class="fine subline">Установка засчитывается, когда сервер передал весь IPA. В этот момент заказ закрывается. Саму установку на устройстве iOS не подтверждает.</p>'+orders(bot().orders);
   handle($('#reload'),load);refunds();return
  }
  const b=bot();
  $('#body').innerHTML='<div class="tools"><input type="search" id="lookup" placeholder="Имя, @username или Telegram ID"><button id="reload">Обновить</button><button class="primary" id="connectbot">'+(b.config.name?'Настройки бота':'Подключить бота')+'</button></div><div class="stack list" id="tgusers"></div>';
  handle($('#reload'),load);$('#connectbot').onclick=()=>{tab='settings';render()};
  function draw(){
   const q=$('#lookup').value.trim().toLowerCase().replace(/^@/,'');
   const ms=b.members.filter(m=>(m.handle+' '+m.display+' '+m.tg_id).toLowerCase().includes(q));
   $('#tgusers').innerHTML=ms.map(m=>'<div class="item"><div class="info"><h3>'+esc(m.display||m.handle||'Профиль')+(!m.active?' · Заблокирован':'')+'</h3><small>'+esc(m.handle?'@'+m.handle+' · ':'')+'ID '+m.tg_id+'</small><small>'+m.purchases+' покупок · '+m.downloads+' засчитанных установок</small></div><strong>'+m.balance+' ★</strong><button class="compact" data-member="'+m.uid+'">Профиль</button></div>').join('')||empty('Нет профилей',q?'Проверьте поиск.':'Здесь появятся пользователи, которые запустят бота.');
   s.querySelectorAll('[data-member]').forEach(x=>handle(x,()=>profile(ms.find(m=>m.uid===Number(x.dataset.member)))))
  }
  $('#lookup').oninput=draw;draw()
 }
 function orders(list){
  return list.map(o=>'<div class="historyline"><div><strong>№'+o.id+' · '+esc(o.title)+'</strong><small>'+date(o.created)+(o.tg_id?' · ID '+o.tg_id:'')+' · '+o.price+' ★</small><small>'+(o.refunded?'Возвращено':o.completed_at?'Установка засчитана · '+date(o.completed_at):o.expires*1000>Date.now()?'До '+date(o.expires):'Срок истёк')+' · запросов IPA '+o.request_count+'</small></div>'+(o.refunded?'':'<button class="compact" data-refund="'+o.id+'">Вернуть</button>')+'</div>').join('')||'<p class="muted">Покупок ещё нет</p>'
 }
 function refunds(){
  document.querySelectorAll('[data-refund]').forEach(b=>handle(b,async()=>{
   if(!confirm('Вернуть стоимость покупки №'+b.dataset.refund+' на внутренний баланс и закрыть доступ?'))return;
   await request('refund',{id:Number(b.dataset.refund)});dlg.close();await load();toast('Возврат на баланс выполнен')
  }))
 }
 function sessionList(list){
  if(!list.length)return '<p class="fine">Активных сеансов нет.</p>';
  return '<details open><summary>Активные сеансы · '+list.length+'</summary><div class="logs">'+list.map((x,i)=>
   '<div class="historyline"><div><strong>'+esc(x.platform)+' · '+esc(x.ref.slice(-5))+'</strong>'+
   '<small>Первый вход — '+date(x.created)+'</small><small>Последний запуск — '+date(x.renewed)+'</small><small>До '+date(x.expires)+'</small></div>'+
   '<button class="compact" data-terminate="'+i+'">Завершить</button></div>').join('')+'</div></details>'
 }
 async function profile(m){
  const h=await request('history',{uid:m.uid});
  modal(m.display||'Профиль Telegram','<div><div class="wraptext">'+esc(m.handle?'@'+m.handle+' · ':'')+'ID '+m.tg_id+'</div><small>Устройств в Reppio — '+h.sessions.length+'</small><small>Последний вход — '+date(m.seen)+'</small></div><div class="between"><h2>'+m.balance+' ★</h2><button id="adjust" class="primary">Изменить баланс</button></div><div class="toolbar"><button id="revoke" class="compact">Завершить все сеансы</button><button id="block"  class="compact">'+(m.active?'Заблокировать':'Включить')+'</button></div>'+sessionList(h.sessions)+'<details open><summary>Покупки и установки</summary><div class="logs">'+orders(h.orders)+'</div></details><details><summary>Движение баланса</summary><div class="logs">'+ledger(h.ledger)+'</div></details><details><summary>Платежи Stars</summary><div class="logs">'+h.payments.map((x,i)=>'<div class="historyline"><div>'+date(x.paid)+' · '+x.amount+' ★<small>'+esc(x.charge)+'</small></div>'+(x.refunded?'Возврат':'<button class="compact" data-stars="'+i+'">Вернуть Stars</button>')+'</div>').join('')+'</div></details><div class="error"></div>');
  refunds();
  dlg.querySelectorAll('[data-terminate]').forEach(button=>handle(button,async()=>{
   const session=h.sessions[Number(button.dataset.terminate)];
   if(!confirm('Завершить сеанс '+session.platform+' · '+session.ref.slice(-5)+'? Остальные устройства сохранят доступ.'))return;
   await request('revoke-one',{uid:m.uid,ref:session.ref});
   await profile(m)
  }));
  handle($('#revoke'),async()=>{
   if(!confirm('Завершить сеансы Reppio на всех устройствах этого пользователя? Баланс и заказы сохранятся.'))return;
   await request('revoke',{uid:m.uid});dlg.close();await load();toast('Сеансы завершены')
  });
  handle($('#block'),async()=>{
   if(!confirm('Изменить доступ пользователя '+m.tg_id+'?'))return;
   await request('block',{uid:m.uid,active:!m.active});dlg.close();await load()
  });
  $('#adjust').onclick=()=>{
   const ref=crypto.randomUUID();
   modal('Баланс · '+m.tg_id,'<form class="stack"><p>Сейчас '+m.balance+' ★. Положительное число добавляет средства, отрицательное списывает их.</p>'+field('amount','Изменение баланса','number')+field('reason','Причина')+'<div class="error"></div><button type="submit" class="primary">Применить</button></form>');
   form(async f=>{const d=Object.fromEntries(new FormData(f));await request('adjust',{uid:m.uid,amount:Number(d.amount),reason:d.reason,ref});dlg.close();await load();toast('Баланс обновлён')})
  };
  dlg.querySelectorAll('[data-stars]').forEach(b=>b.onclick=()=>{
   const pay=h.payments[Number(b.dataset.stars)];
   modal('Возврат Telegram Stars','<form class="stack"><p>Вернуть '+pay.amount+' ★ пользователю '+m.tg_id+' в Telegram? После подтверждения Telegram сумма будет вычтена с внутреннего баланса, он может стать отрицательным.</p>'+botToken()+'<div class="error"></div><button type="submit" class="danger">Вернуть Stars</button></form>');
   form(async f=>{
    const tg=telegram(f);
    const me=await tg('getMe');
    if(me.id!==bot().config.botid)throw Error('Это токен другого бота.');
    await tg('refundStarPayment',{user_id:m.tg_id,telegram_payment_charge_id:pay.charge});
    try{
     await request('stars-refund',{uid:m.uid,charge:pay.charge});
    }catch{
     modal('Telegram принял возврат','<p>Проверьте журнал баланса. Если возврат не появился, сверьте операцию с Telegram перед ручной корректировкой.</p>');return
    }
    dlg.close();await load();toast('Telegram подтвердил возврат. Баланс обновлён.')
   })
  })
 }
 function botToken(){
  return field('botToken','Токен от @BotFather','password','','required autocomplete="off" spellcheck="false"')+'<small>Токен отправляется напрямую в Telegram из этого браузера. Панель его не хранит.</small>'
 }
 function telegram(f){
  const token=f.elements.namedItem('botToken').value.trim();
  if(!/^\d{5,17}:[a-zA-Z0-9_-]{25,100}$/.test(token))throw Error('Проверьте токен от @BotFather.');
  f.elements.namedItem('botToken').value='';
  return async(method,params={})=>{
   const args=params instanceof FormData?params:new URLSearchParams();
   if(args!==params)for(const [k,v] of Object.entries(params))args.set(k,typeof v==='object'?JSON.stringify(v):String(v));
   let data;
   try{
    const r=await fetch('https://api.telegram.org/bot'+token+'/'+method,{method:'POST',body:args,referrerPolicy:'no-referrer',credentials:'omit',cache:'no-store',redirect:'error'});
    data=await r.json()
   }catch{throw Error('Браузер не смог связаться с api.telegram.org. Проверьте доступ к Telegram Bot API.')}
   if(!data.ok)throw Error('Telegram отклонил запрос '+method+' ('+data.error_code+'). Проверьте токен и настройки бота.');
   return data.result
  }
 }
 function connect(){
  modal('Подключить Telegram-бота','<form class="stack"><p>Создайте отдельного бота командой /newbot в @BotFather. Здесь будут установлены кнопка меню, команды и адрес вебхука.</p>'+botToken()+'<details><summary>Параметры подключения</summary><label class="row"><input type="checkbox" name="direct">Направлять события на домен панели напрямую</label><small>По умолчанию Telegram отправляет их на ipa.abdm.dpdns.org через Cloudflare. Если бот не отвечает на /start, попробуйте другой маршрут.</small></details><div id="step" class="fine"></div><div class="error"></div><button type="submit" class="primary">Подключить</button></form>');
  form(async f=>{
   const tg=telegram(f),step=$('#step');
   const endpoints=[ipa+'gate/tg-hook',location.origin+'/gate/tg-hook'];
   const url=endpoints[f.elements.direct.checked?1:0];
   step.textContent='Проверяем бота…';
   const me=await tg('getMe'),info=await tg('getWebhookInfo');
   if(info.url&&!endpoints.includes(info.url))throw Error('У бота уже есть другой вебхук. Подключите нового бота, чтобы не остановить существующий.');
   if(!confirm('Подключить @'+me.username+' к этой панели и установить меню?')){step.textContent='';return}
   step.textContent='Настраиваем вебхук…';
   const {hook}=await request('configure',{name:me.username,botid:me.id});
   await tg('setWebhook',{url,secret_token:hook,allowed_updates:['message','pre_checkout_query'],max_connections:8});
   await tg('setChatMenuButton',{menu_button:{type:'web_app',text:'Reppio',web_app:{url:ipa+'gate/mini'}}});
   await tg('setMyCommands',{commands:[{command:'start',description:'Открыть каталог'},{command:'balance',description:'Проверить баланс'},{command:'terms',description:'Условия покупки'},{command:'support',description:'Поддержка'},{command:'paysupport',description:'Помощь с оплатой'}]});
   dlg.close();await load();
   modal('Бот подключён','<p>Откройте бота и нажмите «Запустить». Затем обновите статус здесь. До активации продажи закрыты.</p><a class="btn primary" target="_blank" rel="noopener" href="https://t.me/'+esc(me.username)+'?start=setup">Перейти к боту</a>')
  })
 }
 async function avatar(){
  const image=new Image();
  image.src=reppioTheme.logo();
  await image.decode();
  const canvas=document.createElement('canvas');
  canvas.width=canvas.height=640;
  const g=canvas.getContext('2d');
  g.drawImage(image,0,0,640,640);
  const blob=await new Promise(ok=>canvas.toBlob(ok,'image/jpeg',.97));
  if(!blob)throw Error('Не удалось подготовить аватар.');
  const body=new FormData();
  body.set('photo',JSON.stringify({type:'static',photo:'attach://avatar'}));
  body.set('avatar',blob,'Reppio.jpg');
  return body
 }
 function brand(){
  modal('Оформление Reppio','<form class="stack"><div class="brand"><img width="58" data-logo src="'+reppioTheme.logo()+'" alt=""> Reppio</div><p>Обновятся имя, описания, кнопка каталога и аватар подключённого бота. Для аватара будет использован логотип выбранной темы. Адрес @username, платежи и вебхук сохранятся.</p>'+botToken()+'<small id="brandStage"></small><div class="error"></div><button class="primary" type="submit">Применить в Telegram</button></form>');
  form(async f=>{
   const tg=telegram(f),step=$('#brandStage');
   step.textContent='Проверяем бота…';
   const me=await tg('getMe');
   if(me.id!==bot().config.botid)throw Error('Это токен другого бота.');
   const photo=await avatar();
   const description='Каталог приложений для iPhone и iPad. Выбирайте приложения, проверяйте баланс и открывайте свои покупки в Reppio.';
   const short_description='Приложения для iPhone и iPad в Telegram.';
   const ops=[['setMyName',{name:'Reppio'}],['setMyShortDescription',{short_description}],['setMyDescription',{description}]];
   for(const language_code of ['', 'ru']){
    for(const [method,fields] of ops){
     step.textContent='Обновляем имя и описание…';
     await tg(method,{...fields,language_code})
    }
   }
   step.textContent='Настраиваем меню…';
   await tg('setChatMenuButton',{menu_button:{type:'web_app',text:'Reppio',web_app:{url:ipa+'gate/mini'}}});
   step.textContent='Имя, описание и меню обновлены. Загружаем аватар…';
   await tg('setMyProfilePhoto',photo);
   dlg.close();toast('Оформление бота обновлено')
  })
 }
 function editPolicy(current){
  modal('Срок сеанса','<form class="stack"><div class="period">'+
   field('n','Завершать через','number',current.n,'required min="1" step="1" inputmode="numeric"')+
   '<label class="field">Единица<select name="unit"><option value="months">Месяцы</option><option value="days">Дни</option></select></label></div>'+
   '<small id="range"></small><p>Срок отсчитывается с последнего подтверждённого запуска в Telegram. При сокращении срока старые сеансы могут завершиться сразу.</p><small>Баланс, покупки и вход администратора сохранятся. Срок оплаченной загрузки остаётся прежним.</small>'+
   '<div class="error"></div><button type="submit" class="primary">Сохранить срок</button></form>');
  const unit=dlg.querySelector('[name=unit]'),n=dlg.querySelector('[name=n]');
  unit.value=current.unit;
  unit.onchange=()=>{
   n.max=unit.value==='months'?12:365;
   $('#range').textContent=unit.value==='months'?'От 1 до 12 календарных месяцев. По умолчанию 3 месяца.':'От 1 до 365 дней.'
  };
  unit.onchange();
  form(async()=>{
   const value=Number(n.value);
   if(value===current.n&&unit.value===current.unit){dlg.close();return}
   if(!confirm('Применить новый срок ко всем пользователям, включая действующие сеансы?'))return;
   const result=await request('session-policy',{n:value,unit:unit.value});
   dlg.close();await load();toast(result.ended?'Завершено сеансов — '+result.ended:'Срок сеанса обновлён')
  })
 }
 function settings(s){
  const c=bot().config;
  s.innerHTML='<div class="botconfig stack"><div class="box stack"><div class="between"><h2>'+(c.name?'Telegram':'Telegram-бот')+'</h2><button id="setup" class="compact">'+(c.name?'Подключение':'Подключить')+'</button></div>'+(c.botid?'<div class="between"><small>Бот № '+esc(c.botid)+'</small><button class="tint compact" id="rebrand">Оформление Reppio</button></div>':'')+'<small>'+(c.last_hook?'Последнее событие — '+date(c.last_hook):'Подключите бота и отправьте ему /start для проверки вебхука.')+'</small><div class="between"><span class="pill">'+(c.sales?'Продажи открыты':c.live?'Продажи приостановлены':'Настройка')+'</span><button id="statuscheck" class="compact">Обновить статус</button></div></div>'+
   '<div class="box stack"><div class="between"><div><h3>Сеансы Reppio</h3><small id="policyValue">Автовыход через '+c.sessionPolicy.n+(c.sessionPolicy.unit==='months'?' мес.':' дн.')+'</small></div><button class="compact tint" id="sessionSettings">Изменить срок</button></div><small>От последнего подтверждённого запуска в Telegram. Отдельные сеансы можно завершить в профиле пользователя.</small></div>'+
   '<form class="box stack">'+field('support','Поддержка · @username','text',c.support?'@'+c.support:'','placeholder="@support" autocomplete="off"')+'<small>Появится в оплаченном заказе рядом с кнопкой «Установить» и в ответах бота.</small>'+
   field('price','Цена одной установки, ★','number',c.price,'min="0" max="10000" required')+
   '<small>Общая цена для каталога. Ноль скрывает приложения без индивидуальной цены. Для своих IPA задавайте цены в разделе «Приложения».</small>'+
   (!c.live?'<label class="row"><input name="live" type="checkbox" '+(!c.last_hook?'disabled':'')+'>Перейти на вход через Telegram и отключить старые логины</label>':'<small>Вход в библиотеку только через Telegram.</small>')+
   '<label class="row"><input type="checkbox" name="sales" '+(c.sales?'checked':'')+'>Открыть продажи и пополнения</label><small>Публикуйте только приложения, на распространение которых у вас есть права.</small><div class="error"></div><button type="submit" class="primary">Сохранить</button></form></div>';
  $('#sessionSettings').onclick=()=>editPolicy(c.sessionPolicy);
  if($('#rebrand'))$('#rebrand').onclick=brand;
  $('#setup').onclick=connect;handle($('#statuscheck'),load);
  form(async f=>{
   const d=Object.fromEntries(new FormData(f));
   if(d.live&&!confirm('Старый вход по логину отключится. У пользователей будет отдельный профиль по Telegram ID. Продолжить?'))return;
   await request('settings',{price:Number(d.price),support:d.support,sales:!!d.sales,live:!!d.live});
   await load();toast('Настройки сохранены')
  })
 }
 function price(a){
  const p=bot().offers[a.id];
  modal(a.name,'<form class="stack">'+field('price','Цена одной установки в звёздах','number',p??'','min="0" max="10000" placeholder="По умолчанию"')+'<p class="muted">Ноль скрывает приложение. Пустое поле возвращает '+(a.source==='local'?'скрытый режим для загруженного IPA.':'общую цену каталога.')+'</p><div class="error"></div><button type="submit" class="primary">Сохранить</button></form>');
  form(async f=>{const v=f.elements.namedItem('price').value;await request('price',{id:a.id,price:v===''?null:Number(v)});dlg.close();await load();toast('Цена обновлена')})
 }
 function priceButton(a){
  const cost=bot().offers[a.id]??(a.source==='store'?bot().config.price:0);
  return '<button class="compact tint priceedit" data-price="'+esc(a.id)+'">'+(cost?cost+' ★':'Скрыто')+'</button>'
 }
 function attach(u){
  modal('Привязка Telegram','<form class="stack"><p>Привяжите профиль '+esc(u.login)+' до первого запуска бота пользователем. Вход по старому логину отключится. Покупки будут привязаны к указанному ID.</p>'+field('telegram','Числовой Telegram ID','text','','required inputmode="numeric" pattern="[0-9]+"')+'<div class="error"></div><button type="submit" class="primary">Привязать</button></form>');
  form(async f=>{await request('attach',{uid:u.id,telegram:f.elements.namedItem('telegram').value});dlg.close();await load();toast('Аккаунт привязан')})
 }
 return {options,tabs,bind,paint,price,priceButton,attach}
})();
