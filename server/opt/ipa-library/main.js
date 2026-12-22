'use strict';
const $=s=>document.querySelector(s),root=$('#root'),nav=$('#nav'),dlg=$('#dialog');
const esc=s=>String(s??'').replace(/[&<>"']/g,c=>({'&':'&amp;','<':'&lt;','>':'&gt;','"':'&quot;',"'":'&#39;'}[c]));
const size=n=>n>=1073741824?(n/1073741824).toFixed(1)+' ГБ':(n/1048576).toFixed(1)+' МБ';
let state,timer;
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
  nav.innerHTML='<span class="badge">Библиотека</span>';
  const username=field('login','Логин','text','','required maxlength="48" autocomplete="username" autocapitalize="off" autocorrect="off" spellcheck="false"');
  root.innerHTML='<section class="login"><div class="mark"><img data-logo src="'+reppioTheme.logo()+'" alt=""></div><h1>Моя библиотека</h1><p>Введите логин для доступа к приложениям.</p><form class="stack">'+username+'<div role="alert" class="error"></div><button class="primary wide" type="submit">Войти</button></form></section>';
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
  if(!state.user&&state.bot){
    document.body.className='auth front';
    root.innerHTML='<section class="login stack landing"><div class="mark"><img data-logo src="'+reppioTheme.logo()+'" alt=""></div><h1>Reppio</h1><p>Приложения для iPhone и iPad. Покупки и баланс привязаны к вашему профилю Telegram.</p><a class="btn primary wide" href="https://t.me/'+esc(state.bot)+'?start=catalog">Открыть в Telegram</a></section>';
    nav.replaceChildren();return
  }
  if(!state.user)return login();
  state.apps.sort((a,b)=>a.name.localeCompare(b.name,'ru'));
  document.body.className='';
  nav.innerHTML='<span class="badge word">'+esc(state.user)+'</span><button class="ghost" id="logout">Выйти</button>';
  $('#logout').onclick=async()=>{await call('logout',{});sessionStorage.removeItem('ipa.open');await load()};
  library()
}
function library(){
  root.innerHTML=head('Моя библиотека','Доступно приложений — '+state.apps.length)+
    '<div class="tools"><input type="search" id="find" placeholder="Поиск приложений" aria-label="Поиск приложений"></div><div id="list"></div><p class="foot">Для установки откройте эту страницу в Safari на iPhone или iPad.</p>';
  const draw=()=>{
    const list=state.apps.filter(a=>match(a,$('#find').value));
    $('#list').innerHTML=list.length?'<div class="grid">'+list.map(a=>'<article class="item">'+item(a)+(a.url?'<a class="btn tint compact" href="'+esc(a.url)+'">Установить</a>':'<button class="tint compact" data-go="'+esc(a.id)+'">Установить</button>')+'</article>').join('')+'</div>':empty(state.apps.length?'Ничего не найдено':'Библиотека пока пуста',state.apps.length?'Измените запрос.':'Здесь появятся доступные вам приложения.');
    document.querySelectorAll('[data-go]').forEach(b=>b.onclick=()=>install(state.apps.find(a=>a.id===b.dataset.go)));
  };
  $('#find').oninput=draw;draw();
  const chosen=sessionStorage.getItem('ipa.open');sessionStorage.removeItem('ipa.open');
  const app=state.apps.find(a=>a.id===chosen);if(app)install(app)
}
async function install(a){
  modal(a.name,'<div id="phase" class="stack"><p>Проверяем доступ…</p></div>');
  const phase=$('#phase'),live=()=>dlg.open&&phase.isConnected;
  await prepareStore(a,{phase,live,again:()=>install(a),call,
    onLogin(){sessionStorage.setItem('ipa.open',a.id);location.assign('/login?connect')},
    onReady(data){
      if(!data.url?.startsWith('itms-services://'))throw Error('Reppio не вернул ссылку установки.');
      phase.innerHTML='<p>Приложение готово. Нажмите «Установить» и подтвердите действие в iOS.</p><a id="ota" class="btn primary wide">Установить</a>';
      $('#ota').href=data.url
    }
  })
}
window.addEventListener('pageshow',e=>{if(e.persisted)location.reload()});
document.addEventListener('visibilitychange',()=>{if(!document.hidden&&state?.user&&!dlg.open)load().catch(()=>location.reload())});
load().catch(e=>{root.textContent=e.message});
