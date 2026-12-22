'use strict';
(async()=>{
 const root=document.querySelector('#root');
 const {safe,support,countdown}=shopUI;
 const token=location.hash.slice(1);
 history.replaceState(null,'','/gate/install');
 const title=()=>'<div class="brand"><img data-logo src="'+reppioTheme.logo()+'" width="36" alt="">Reppio</div>';
 const again='Вернитесь в Telegram и откройте «Мои покупки». Если файл передан не полностью и срок заказа ещё не истёк, получите новую ссылку бесплатно.';
 function expired(){root.innerHTML=title()+'<h1>Ссылка недействительна</h1><p>'+again+'</p>'}
 window.addEventListener('pageshow',e=>{if(e.persisted)expired()});
 if(!/^[A-Za-z0-9_-]{43}$/.test(token)){expired();return}
 try{
  const r=await fetch('/gate/redeem',{method:'POST',credentials:'omit',cache:'no-store',
   headers:{'X-Portal':'1','Content-Type':'application/json'},body:JSON.stringify({token})});
  if(!r.ok){expired();return}
  const data=await r.json();
  if(!data.url?.startsWith('itms-services://?action=download-manifest&url=')){expired();return}
  root.innerHTML=title()+'<h1 class="app-title">'+safe(data.title)+'</h1><p>После полной передачи файла заказ закроется.</p><a id="ota" class="btn primary wide" rel="noreferrer">Установить</a><small>Ссылка для запуска действует ещё <b id="ttl"></b></small>'+support(data.support);
  const a=document.querySelector('#ota');
  a.href=data.url;
  countdown(document.querySelector('#ttl'),data.expires-data.clock,expired);
  a.onclick=e=>{
   if(!a.isConnected||a.dataset.waiting){e.preventDefault();return}
   a.dataset.waiting='1';
   root.querySelector('p').textContent='Если iOS покажет запрос, подтвердите установку. Проверьте экран «Домой».';
   setTimeout(()=>{
    if(!a.isConnected)return;
    delete a.dataset.waiting;
    a.textContent='Запросить установку ещё раз';
    root.querySelector('p').textContent='Если запрос не появился, нажмите ещё раз в Safari. Если загрузка началась, проверьте экран «Домой».'
   },4500)
  }
 }catch{root.innerHTML=title()+'<h1>Нет соединения</h1><p>'+again+'</p>'}
})();
