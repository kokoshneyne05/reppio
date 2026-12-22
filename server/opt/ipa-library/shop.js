'use strict';
window.shopUI=(()=>{
  const safe=s=>String(s??'').replace(/[&<>"']/g,c=>({'&':'&amp;','<':'&lt;','>':'&gt;','"':'&quot;',"'":'&#39;'}[c]));
  const date=t=>t?new Date(t*1000).toLocaleString('ru-RU',{day:'2-digit',month:'2-digit',year:'2-digit',hour:'2-digit',minute:'2-digit'}):'—';
  const timeLeft=n=>[Math.floor(n/60),n%60].map(x=>String(Math.max(0,x)).padStart(2,'0')).join(':');
  function countdown(node,seconds,done){
    const until=Date.now()+1000*seconds;
    const run=()=>{
      if(!node.isConnected)return;
      const left=Math.max(0,Math.ceil((until-Date.now())/1000));
      node.textContent=timeLeft(left);
      if(left>0)setTimeout(run,500);
      else if(done)done()
    };
    run();
  }
  function support(name){
    return name?'<p class="contact">Если возникнут проблемы с установкой, <a href="https://t.me/'+safe(name)+'" target="_blank" rel="noopener" data-support>обратитесь в поддержку</a>.</p>':'';
  }
  function ledger(list){
    return list.map(x=>'<div class="historyline"><div><strong>'+safe(x.note)+'</strong><small>'+date(x.stamp)+(x.tg_id?' · ID '+safe(x.tg_id):'')+'</small></div><b class="'+(x.delta>0?'plus':'minus')+'">'+(x.delta>0?'+':'')+x.delta+' ★</b></div>').join('')||'<p class="muted">Операций пока нет</p>'
  }
  return {safe,date,countdown,support,ledger};
})();
