'use strict';
const ipa='https://ipa.abdm.dpdns.org/';
const $=s=>document.querySelector(s),root=$('#root'),nav=$('#nav'),dlg=$('#dialog');
const esc=s=>String(s??'').replace(/[&<>"']/g,c=>({'&':'&amp;','<':'&lt;','>':'&gt;','"':'&quot;',"'":'&#39;'}[c]));
const size=n=>n>=1073741824?(n/1073741824).toFixed(1)+' ГБ':(n/1048576).toFixed(1)+' МБ';
let state,tab='members',filter='all',timer;
const wait=ms=>new Promise(resolve=>setTimeout(resolve,ms));
function toast(t){clearTimeout(timer);$('#toast').textContent=t;$('#toast').hidden=false;timer=setTimeout(()=>$('#toast').hidden=true,3600)}
async function call(route,body,headers={}){
  const init={cache:'no-store',headers:{'X-Portal':'1',...headers}};
  if(body!==undefined){
    init.method='POST';
    if(body instanceof Blob)init.body=body;
    else{init.headers['Content-Type']='application/json';init.body=JSON.stringify(body)}
  }
  const resp=await fetch('/gate/'+route,init);
  const data=await resp.json().catch(()=>({}));
  if(!resp.ok){if(resp.status===401&&route!=='login')login();throw Error(data.error||'Ошибка сервера '+resp.status)}
  return data;
}
function form(fn){
  const f=dlg.open?dlg.querySelector('form'):root.querySelector('form');
  f.onsubmit=async e=>{
    e.preventDefault();const button=f.querySelector('[type=submit]'),err=f.querySelector('.error');
    button.disabled=true;err.textContent='';
    try{await fn(f)}catch(ex){err.textContent=ex.message}finally{button.disabled=false}
  }
}
function field(name,title,type='text',val='',attr='required'){
  return '<label class="field">'+title+'<input name="'+name+'" type="'+type+'" value="'+esc(val)+'" '+attr+'></label>'
}
function login(){
  document.body.className='auth';
  nav.innerHTML='<span class="badge">Управление</span>';
  const username=field('login','Логин','text','','required maxlength="48" autocomplete="username" autocapitalize="off" autocorrect="off" spellcheck="false"');
  const password=field('password','Пароль','password','','required autocomplete="current-password"');
  root.innerHTML='<section class="login"><div class="mark"><img data-logo src="'+reppioTheme.logo()+'" alt=""></div><h1>Вход администратора</h1><p>Войдите, чтобы управлять Reppio</p><form class="stack">'+username+password+'<div role="alert" class="error"></div><button class="primary wide" type="submit">Войти</button></form></section>';
  form(async f=>{await call('login',Object.fromEntries(new FormData(f)));await load()})
}
function empty(title,body){return '<div class="empty"><h3>'+title+'</h3><p>'+body+'</p></div>'}
function modal(title,content){
  dlg.innerHTML='<div class="stack"><div class="between"><h2 class="app-title">'+esc(title)+'</h2><button class="close" aria-label="Закрыть" data-close>×</button></div>'+content+'</div>';
  dlg.querySelector('[data-close]').onclick=()=>dlg.close();if(!dlg.open)dlg.showModal();
}
function icon(a){return a.icon?'<img loading="lazy" alt="" src="/gate/icon/'+esc(a.icon)+'">':'<span class="tile">'+esc(a.name[0])+'</span>'}
function item(a,pick=false){
  return icon(a)+'<div class="info"><h3>'+esc(a.name)+'</h3><small>'+esc(a.version)+' · '+size(a.size)+(a.ios?' · iOS '+esc(a.ios)+'+':'')+'</small>'+(pick?'':'<small>'+esc(a.source==='local'?'Свой IPA':a.category||'Каталог')+'</small>')+'</div>'
}
function match(a,s){return [a.name,a.alias,a.bundle,a.category].join(' ').toLowerCase().includes(s.trim().toLowerCase())}
function head(title,subtitle,actions=''){return '<div class="head"><div><h1>'+title+'</h1><p>'+subtitle+'</p></div>'+actions+'</div>'}
async function load(){
  state=await call('state');
  if(!state.user)return login();
  state.apps.sort((a,b)=>a.name.localeCompare(b.name,'ru'));
  document.body.className='';
  nav.innerHTML='<span class="badge word">'+esc(state.user)+'</span><button id="pwd" class="compact">Пароль</button><button class="ghost" id="logout">Выйти</button>';
  $('#logout').onclick=async()=>{await call('logout',{});await load()};
  $('#pwd').onclick=changePassword;
  render();
}
function render(){
  const ready=state.botAdmin.config.live;
  if(ready&&tab==='users'&&!state.users.length)tab='members';
  const legacy=(!ready||state.users.length)?'<button id="users">Без Telegram <span>'+state.users.length+'</span></button>':'';
  root.innerHTML=head('Панель управления','На сервере свободно '+size(state.free))+'<div class="tabs">'+botAdmin.tabs()+'<button id="apps">Приложения <span>'+state.apps.length+'</span></button>'+legacy+'</div><section id="section"></section>';
  botAdmin.bind();
  for(const name of ['apps','users'])if($('#'+name))$('#'+name).onclick=()=>{tab=name;render()};
  $('#'+tab).classList.add('chosen');
  $('#'+tab).scrollIntoView({block:'nearest',inline:'nearest'});
  if(botAdmin.options.includes(tab))botAdmin.paint();else if(tab==='apps')library();else users()
}
function users(){
  $('#section').innerHTML='<div class="tools"><input type="search" id="find" placeholder="Поиск по логину" aria-label="Поиск по логину"><button class="primary" id="add">＋ Создать пользователя</button></div><div id="list"></div>';
  $('#add').hidden=!!state.botAdmin.config.live;$('#add').onclick=()=>editor();
  const draw=()=>{
    $('#list').innerHTML='<div class="stack list">'+state.users.filter(u=>u.login.toLowerCase().includes($('#find').value.toLowerCase())).map(u=>'<div class="item user"><span class="tile">'+esc(u.login[0].toUpperCase())+'</span><div class="info"><h3>'+esc(u.login)+'</h3><small>Приложений — '+u.apps.length+(u.active?'':' · Заблокирован')+'</small></div><span class="pill '+(u.active?'':'off')+'">'+(u.active?'Активен':'Отключён')+'</span><div class="toolbar"><button class="compact" data-attach="'+u.id+'">Привязать</button>'+(state.botAdmin.config.live?'':'<button class="compact" data-uid="'+u.id+'">Изменить</button>')+'</div></div>').join('')+'</div>';
    if(!$('#list').textContent)$('#list').innerHTML=state.users.length?empty('Ничего не найдено','Попробуйте другой логин.'):empty('Пока нет пользователей','Создайте первый аккаунт и отметьте приложения, которые будут ему доступны.');
    document.querySelectorAll('[data-attach]').forEach(b=>b.onclick=()=>botAdmin.attach(state.users.find(u=>u.id===+b.dataset.attach)));
    document.querySelectorAll('[data-uid]').forEach(b=>b.onclick=()=>editor(state.users.find(u=>u.id===+b.dataset.uid)))
  };
  $('#find').oninput=draw;draw()
}
const save='<div role="alert" class="error"></div><div class="end"><button type="submit" class="primary">Сохранить</button></div>';
function changePassword(){
  modal('Пароль администратора','<form class="stack">'+field('old','Текущий пароль','password')+field('password','Новый пароль · от 12 символов','password','','required minlength="12" autocomplete="new-password"')+field('again','Повторите пароль','password')+save+'</form>');
  form(async f=>{const x=Object.fromEntries(new FormData(f));if(x.password!==x.again)throw Error('Пароли не совпадают');await call('password',x);dlg.close();toast('Пароль изменён')})
}
function editor(u){
  const selected=new Set(u?.apps||[]);
  const loginField=field('login','Логин','text',u?.login||'','required minlength="3" maxlength="48" autocomplete="off" autocapitalize="off" spellcheck="false"');
  modal(u?'Изменить пользователя':'Новый пользователь','<form class="stack"><div class="stack">'+loginField+
    '<div class="between"><small>Логин даёт доступ без пароля. Не передавайте его посторонним.</small><button type="button" class="compact" id="generate">Сгенерировать</button></div></div><label class="row"><input type="checkbox" name="active" '+(!u||u.active?'checked':'')+'>Вход разрешён</label><div class="between"><h3>Приложения <span class="pill" id="count"></span></h3><button type="button" class="compact" id="clear">Снять все</button></div><input id="query" type="search" placeholder="Найти приложение" aria-label="Поиск приложений"><div class="choices" id="choices"></div><div role="alert" class="error"></div><div class="end">'+(u?'<button type="button" class="danger" id="remove">Удалить</button>':'')+'<button type="submit" class="primary">'+(u?'Сохранить':'Создать')+'</button></div></form>');
  $('#generate').onclick=()=>{
    const input=dlg.querySelector('[name=login]');
    const alphabet='abcdefghjkmnpqrstuvwxyz23456789';
    input.value=Array.from(crypto.getRandomValues(new Uint8Array(16)),x=>alphabet[x%alphabet.length]).join('');
    input.focus();input.select()
  };
  const count=()=>$('#count').textContent=selected.size;
  const draw=()=>{
    const list=state.apps.filter(a=>match(a,$('#query').value)).sort((a,b)=>Number(selected.has(b.id))-Number(selected.has(a.id)));
    $('#choices').innerHTML=list.map(a=>'<label class="item pick">'+item(a,true)+'<input type="checkbox" value="'+esc(a.id)+'" '+(selected.has(a.id)?'checked':'')+'></label>').join('')||'<p class="muted">Ничего не найдено</p>';
    $('#choices').scrollTop=0;count()
  };
  $('#choices').onchange=e=>{const box=e.target;box.checked?selected.add(box.value):selected.delete(box.value);count()};
  $('#query').oninput=draw;$('#clear').onclick=()=>{selected.clear();draw()};draw();
  if(u)$('#remove').onclick=async()=>{if(confirm('Удалить аккаунт '+u.login+' и отозвать доступ?')){await call('user',{id:u.id,delete:true});dlg.close();await load();toast('Аккаунт удалён')}};
  form(async f=>{
    const data=Object.fromEntries(new FormData(f));
    await call('user',{id:u?.id,login:data.login,active:!!data.active,apps:[...selected]});
    dlg.close();await load();toast(u?'Доступ обновлён':'Пользователь создан')
  })
}
function library(){
  $('#section').innerHTML='<div class="tools"><input type="search" id="find" placeholder="Поиск приложений" aria-label="Поиск приложений"><button data-src="all">Все</button><button data-src="store">Каталог</button><button data-src="local">Свои IPA</button><button class="primary" id="upload">＋ Загрузить IPA</button></div><div id="list"></div><p class="foot">Загруженные IPA хранятся на сервере Reppio.</p>';
  const draw=()=>{
    const list=state.apps.filter(a=>(filter==='all'||a.source===filter)&&match(a,$('#find').value));
    $('#list').innerHTML=list.length?'<div class="grid">'+list.map(a=>'<article class="item">'+item(a)+botAdmin.priceButton(a)+(a.source==='local'?'<button class="compact" data-edit="'+esc(a.id)+'">Изменить</button>':'')+'</article>').join('')+'</div>':empty(state.apps.length?'Ничего не найдено':'Библиотека пока пуста',state.apps.length?'Измените запрос или фильтр.':'Загрузите приложение.');
    document.querySelectorAll('[data-src]').forEach(b=>{b.classList.toggle('chosen',b.dataset.src===filter);b.onclick=()=>{filter=b.dataset.src;draw()}});
    document.querySelectorAll('[data-price]').forEach(b=>b.onclick=()=>botAdmin.price(state.apps.find(a=>a.id===b.dataset.price)));
    document.querySelectorAll('[data-edit]').forEach(b=>b.onclick=()=>editFile(state.apps.find(a=>a.id===b.dataset.edit)));
  };
  $('#find').oninput=draw;draw();$('#upload').onclick=upload;
}
function editFile(a){
  modal('Свой IPA','<form class="stack">'+field('name','Название','text',a.name)+'<p class="muted app-title">'+esc(a.bundle)+' · '+esc(a.version)+'</p><div class="error"></div><div class="end"><button type="button" id="delete" class="danger">Удалить</button><button type="submit" class="primary">Сохранить</button></div></form>');
  $('#delete').onclick=async()=>{if(confirm('Удалить IPA с сервера для всех пользователей?')){await call('file',{id:a.id,delete:true});dlg.close();await load()}};
  form(async f=>{await call('file',{id:a.id,name:f.elements.namedItem('name').value});dlg.close();await load()})
}
function upload(){
  modal('Загрузить IPA','<form class="stack"><p class="muted">Выберите подписанный файл до 4 ГБ. Доступ пользователям можно выдать после загрузки.</p><input type="file" id="file" accept=".ipa" required><progress max="100" value="0"></progress><p id="progress" class="fine">Оставьте страницу открытой во время загрузки.</p><div class="error"></div><button type="submit" class="primary">Загрузить</button></form>');
  const job=$('progress');
  form(async()=>{
    const f=$('#file').files[0];
    if(!f.name.toLowerCase().endsWith('.ipa')||!f.size||f.size>4294967296)throw Error('Выберите IPA до 4 ГБ');
    const {key}=await call('upload',{}),base='upload/'+key+'/';
    try{
      for(let pos=0;pos<f.size;pos+=8388608){
        if(!dlg.open||!job.isConnected)throw Error('Отменено');
        let data;
        for(let i=0;i<3;i++){try{data=await call(base+pos,f.slice(pos,pos+8388608));break}catch(err){if(i===2)throw err;await wait(1000)}}
        job.value=Math.round(data.size/f.size*100);$('#progress').textContent=job.value+'% · '+size(data.size)+' из '+size(f.size)
      }
      const a=await call(base+'finish',{}, {'X-Total':String(f.size)});
      dlg.close();filter='local';await load();toast(a.name+' добавлено');
      if(!a.profile)modal('Проверьте подпись','<p>В IPA нет встроенного профиля. Установка может потребовать дополнительной подготовки.</p>')
    }catch(err){await call(base+'cancel',{}).catch(()=>{});throw err}
  })
}
window.addEventListener('pageshow',e=>{if(e.persisted)location.reload()});
load().catch(e=>{root.textContent=e.message});
