'use strict';
window.prepareStore=async function(a,{phase,live,onLogin,onReady,again,call}){
  const wait=n=>new Promise(resolve=>setTimeout(resolve,n));
  const size=n=>(n/1048576).toFixed(1)+' МБ';
  function connect(){
    if(!live())return;
    phase.innerHTML='<p>Требуется подтверждение Apple Account</p><small>Откроется сторонний сервис авторизации на сервере Reppio. Данные входа обрабатывает этот сервис. Это не страница Apple. Продолжайте только при доверии владельцу сервера. Не отправляйте пароль и код в чат.</small><button type="button" class="primary wide" id="connect">Перейти к авторизации</button>';
    phase.querySelector('#connect').onclick=onLogin
  }
  function showActions(message,actions){
    if(!live())return;
    phase.replaceChildren();
    const text=document.createElement('p');
    text.textContent=message;
    phase.append(text);
    for(const [label,action] of actions){
      const b=document.createElement('button');
      b.textContent=label;
      if(phase.children.length===1)b.className='primary';
      b.onclick=async()=>{
        if(!live())return;
        phase.querySelectorAll('button').forEach(el=>el.disabled=true);
        try{await action()}catch(error){failure(error)}
      };
      phase.append(b)
    }
  }
  let api,request,credentials,packageId;
  async function signInAgain(){
    phase.textContent='Выходим из аккаунта Apple…';
    try{await api.post('/logout')}catch(e){
      if(!['session_expired','sign_in_required'].includes(e.code))throw e;
    }
    if(!live())return;
    onLogin()
  }
  const relogin=['Войти в Apple заново',signInAgain];
  const retry=['Повторить установку',again];
  const authorize=['Повторить авторизацию',async()=>{
    phase.textContent='Проверяем авторизацию…';
    await api.post('/drm-keys/retry');
    await wait(1500);
    await checkAccount(true);
  }];
  function failure(err){
    if(!live())return;
    const code=err.code||'';
    if(['sign_in_required','session_expired'].includes(code)){connect();return}
    if(['session_key_required','reauthentication_failed','password_rejected','authentication_required','account_credentials_rejected','two_factor_required','session_invalid'].includes(code)){
      showActions('Нужно снова подтвердить вход в Apple Account. Войдите в аккаунт, который используется для покупок на этом устройстве.',[relogin]);return
    }
    if(code==='drm_slot_limit'){limit();return}
    if(code==='apple_unavailable'){showActions('Сервис Apple временно недоступен. Повторите попытку позже.',[retry]);return}
    if(['drm_unavailable','drm_key_missing'].includes(code)){
      showActions('Не удалось подтвердить авторизацию Apple. Попробуйте ещё раз позже.',[authorize]);return
    }
    if(code==='sharing_duplicate'){
      showActions('Установка уже подготовлена. Откройте заказ повторно. Если ссылка не появилась, обратитесь в поддержку.',[['Проверить ещё раз',again]]);return
    }
    if(!code&&err instanceof TypeError){
      showActions('Не удалось получить ответ от сервера. Проверьте соединение и повторите попытку.',[retry]);return
    }
    const msg=code?'Сервис не смог завершить операцию. Код ошибки — '+code:err.message;
    showActions(msg,[retry])
  }
  function limit(){
    showActions('Заняты все 5 авторизаций компьютеров для этого аккаунта Apple. Снимите авторизацию с ненужного компьютера в приложении Apple Music или iTunes, затем повторите авторизацию.',[authorize,relogin])
  }
  async function checkAccount(afterRetry=false){
    const until=Date.now()+45000;
    let pending=false;
    while(live()){
      phase.textContent='Проверяем готовность аккаунта Apple…';
      const profile=await api.get('/profile');
      if(!live())return;
      const {status,error}=profile.drm||{};
      if(status==='ready'){await startShare(false);return}
      if(status==='limit_reached'||error==='drm_slot_limit'){limit();return}
      if(status==='pending'){
        pending=true;
        if(Date.now()>=until){
          showActions('Ждём подтверждения от Apple. Проверьте статус чуть позже.',[['Проверить статус',()=>checkAccount(afterRetry)]]);return
        }
        phase.textContent='Ожидаем подтверждения Apple. Установка продолжится автоматически.';
        await wait(1800);continue
      }
      if(status==='absent'&&afterRetry&&!pending&&Date.now()<until-38500){
        await wait(1500);continue
      }
      if(status==='failed'&&error&&['session_key_required','reauthentication_failed','authentication_required','password_rejected'].includes(error)){
        failure({code:error});return
      }
      const reason=error?' Код ошибки — '+error+'.':'';
      const message=afterRetry?'Apple пока не подтвердила доступ. Войдите в Apple Account заново и подтвердите вход.':
        'Приложение уже на сервере. Для установки требуется авторизация покупок Apple. Повторите авторизацию для текущего аккаунта.';
      showActions(message+reason,afterRetry?[relogin,authorize]:[authorize,relogin]);return
    }
  }
  async function startShare(checkOnMissing=true){
    if(!live())return;
    phase.textContent='Проверяем приложение и готовим установку…';
    let r;
    try{
      r=await request('POST','/shares',{body:{ids:[packageId]},headers:{'X-Portal-App':a.id}});
    }catch(error){
      if(!live())return;
      if(error.code!=='drm_key_missing')throw error;
      if(checkOnMissing){await checkAccount();return}
      showActions('Сервис пока не может подтвердить доступ к приложению для этого аккаунта. Повторите вход в Apple.',[relogin,retry]);return
    }
    if(!live())return;
    return onReady(r.data)
  }
  try{
    ({i:api,c:credentials,o:request}=await import('/assets/lifetime-Y2o8E4cZ.js'));
    let info=await api.get('/state');
    for(let i=0;live()&&info.auth?.busy&&i<12;i++){
      phase.textContent='Дожидаемся подтверждения входа…';await wait(1000);info=await api.get('/state')
    }
    if(!live())return;
    if(info.auth?.busy){showActions('Вход ещё проверяется. Дождитесь ответа и проверьте снова.',[['Проверить вход',again]]);return}
    if(!info.account||(info.auth&&info.auth.state!=='ready')){connect();return}
    if(!credentials.accept(info)){failure({code:'session_key_required'});return}
    let polls=0;
    let p=await call('prepare',{id:a.id});
    while(live()&&p.status!=='done'){
      if(['failed','canceled'].includes(p.status))throw Error('Не удалось загрузить пакет. Попробуйте ещё раз.');
      const received=Number(p.received)||0,total=Number(p.total)||0;
      const complete=total>0&&received>=total;
      phase.innerHTML='<p></p><progress></progress><small></small>';
      phase.querySelector('p').textContent=complete?'Проверяем файл перед установкой…':
        received?'Загружаем приложение из библиотеки…':'Ищем готовую копию приложения…';
      if(total&&!complete){
        phase.querySelector('progress').value=received/total;
        phase.querySelector('small').textContent=size(received)+' из '+size(total)
      }
      await wait(polls++<2?550:complete?900:1800);
      if(!live())return;
      p=await call('progress',{id:a.id})
    }
    if(!live())return;
    packageId=p.id;
    await startShare()
  }catch(err){failure(err)}
}
