'use strict';
window.reppioTheme=(()=>{
 const key='reppio.theme.v1';
 const tg=window.Telegram?.WebApp;
 const system=matchMedia('(prefers-color-scheme: dark)');
 const page=document.documentElement;
 const colors={dark:'#0d1017',light:'#f4f8fc'};
 const day='<circle cx="12" cy="12" r="4"/><path d="M12 2v2m0 16v2M2 12h2m16 0h2M4.93 4.93l1.42 1.42m11.3 11.3 1.42 1.42M4.93 19.07l1.42-1.42m11.3-11.3 1.42-1.42"/>';
 const night='<path d="M20.8 13.2A9 9 0 0 1 10.8 3.2a9 9 0 1 0 10 10Z"/>';
 const logo=()=>'/gate/logo-'+page.dataset.theme+'.webp?v=rp14';
 let choice='';
 try{choice=localStorage.getItem(key)}catch{}
 function automatic(){
  if(tg?.initData&&tg.themeParams?.bg_color)return tg.colorScheme==='dark'?'dark':'light';
  return system.matches?'dark':'light'
 }
 function sync(){
  document.querySelectorAll('img[data-logo]').forEach(icon=>{
   if(icon.getAttribute('src')!==logo())icon.src=logo()
  });
  const button=document.querySelector('[data-theme-toggle]');
  if(!button)return;
  const dark=page.dataset.theme==='dark';
  button.title=dark?'Включить светлую тему':'Включить тёмную тему';
  button.setAttribute('aria-label',button.title);
  button.innerHTML='<svg width="20" height="20" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.85" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">'+(dark?day:night)+'</svg>'
 }
 function apply(){
  const scheme=choice==='dark'||choice==='light'?choice:automatic();
  page.dataset.theme=scheme;
  const color=colors[scheme];
  document.querySelector('meta[name="theme-color"]').content=color;
  document.querySelector('link[rel="icon"]').href=logo();
  sync();
  if(!tg?.initData)return;
  try{
   if(tg.isVersionAtLeast?.('6.9')){
    tg.setHeaderColor?.(color);tg.setBackgroundColor?.(color)
   }
   if(tg.isVersionAtLeast?.('7.10'))tg.setBottomBarColor?.(color)
  }catch{}
 }
 document.addEventListener('click',e=>{
  if(!e.target.closest?.('[data-theme-toggle]'))return;
  choice=page.dataset.theme==='dark'?'light':'dark';
  try{localStorage.setItem(key,choice)}catch{}
  apply()
 });
 document.addEventListener('DOMContentLoaded',sync,{once:true});
 window.addEventListener('storage',e=>{if(e.key===key){choice=e.newValue;apply()}});
 system.addEventListener?.('change',()=>{if(!choice)apply()});
 tg?.onEvent?.('themeChanged',()=>{if(!choice)apply()});
 apply();
 return {logo,sync}
})();
