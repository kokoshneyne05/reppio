'use strict';
// Observe navigation and check the same authenticated session. Never replay a login.
const fromMini=!!sessionStorage.getItem('mini.return');
const home=document.createElement('a');
home.href=fromMini?'/gate/mini?back':'/';home.textContent=fromMini?'← К покупке':'← Библиотека';home.className='portalBack';
home.onclick=()=>sessionStorage.removeItem('ipa.open');
const css=document.createElement('link');css.rel='stylesheet';css.href='/gate/return.css';
const statusBox=document.createElement('div');statusBox.className='portal-status';statusBox.hidden=true;
const label=document.createElement('span'),retry=document.createElement('button');
retry.textContent='Проверить вход';retry.type='button';
statusBox.append(label,retry);
document.head.append(css);document.body.append(home,statusBox);
let running=false,until=0,done=false,attempt=0,timer,pending=false;
function wake(){
  if(done)return;
  clearTimeout(timer);
  until=Date.now()+14000;
  attempt=0;
  if(running)pending=true;else check()
}
function report(t,manual=false){label.textContent=t;retry.hidden=!manual;statusBox.hidden=false}
async function check(){
  if(done||running)return;
  running=true;
  let polling=true,network=false;
  const abort=new AbortController(),timeout=setTimeout(()=>abort.abort(),6000);
  try{
    const r=await fetch('/api/state',{cache:'no-store',credentials:'same-origin',signal:abort.signal});
    if(!r.ok)throw Error();
    const s=await r.json();
    if(s.account&&s.auth?.state==='ready'&&!s.auth.busy){
      done=true;
      report('Вход подтверждён. Возвращаемся в библиотеку…');
      location.replace(fromMini?'/gate/mini?resume':'/');return
    }
    if(s.auth?.busy){report('Проверяем состояние входа…')}
    else if(s.auth?.state==='code'){statusBox.hidden=true;polling=false}
    else if(attempt>2){report('Если вы уже ввели код, проверьте состояние входа.',true)}
  }catch{network=true;report('Нет ответа от сервера. Проверьте соединение.',true)}
  finally{
    clearTimeout(timeout);running=false;
    attempt++;
    if(!done&&pending){pending=false;wake()}
    else if(!done&&polling&&Date.now()<until)timer=setTimeout(check,Math.min(2300,450*attempt));
    else if(!done&&polling&&!network)report('Вход пока не подтверждён. Проверьте статус.',true)
  }
}
retry.onclick=wake;
let moved=false;
setInterval(()=>{if(!done&&!moved&&location.pathname!=='/login'){moved=true;wake()}},300);
if(window.PerformanceObserver){
  try{
    const observer=new PerformanceObserver(events=>{
      if(events.getEntries().some(x=>new URL(x.name).pathname==='/api/login'))wake()
    });
    observer.observe({type:'resource',buffered:true})
  }catch{}
}
document.addEventListener('visibilitychange',()=>{if(!document.hidden&&moved)wake()});
