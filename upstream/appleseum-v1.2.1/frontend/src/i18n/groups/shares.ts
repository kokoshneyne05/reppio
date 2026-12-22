// Hosting: active shares and installation.
export const ru = {
  searchShares: 'Поиск раздач',
  shareOwner: 'Владелец',
  shareStarted: 'Начало раздачи',
  noShares: 'Раздач пока нет',
  viewShare: 'Посмотреть раздачу',
  confirmStopShare: 'Остановить раздачу?',
  confirmStopShares: 'Остановить выбранные раздачи?',
  shareMimicryListTitle: 'Приложения в раздаче',
  shareTitle: 'Приложения готовы к установке',
  shareSafariRequired: (publicMode: boolean) =>
    `Откройте эту страницу в Safari на iPhone/iPad${publicMode ? '' : ' в той же локальной сети'} и следуйте инструкциям установки.`,
  shareCopyAlternative:
    'Можно также скопировать ссылку и вставить её в адресную строку Safari на устройстве.',
  shareQrIntro: (publicMode: boolean) =>
    `Отсканируйте QR-код камерой iPhone/iPad${publicMode ? '' : ' в той же локальной сети'} и подтвердите установку.`,
  shareQrAlt: 'QR-код для установки приложений',
  shareQrCopyAlternative:
    'Либо скопируйте ссылку и вставьте её в адресную строку Safari на устройстве.',
  shareText: 'Нажмите «Установить» и подтвердите установку в системном окне iOS.',
  copy: 'Скопировать ссылку',
  install: 'Установить',
  installConfirm: 'Подтвердите установку в системном окне iOS.',
  installManifest: 'Загрузка манифеста…',
  installWaitingIpa: 'Манифест передан. Ожидаем начала скачивания.',
  installTransferring: (percent: number) => `Загрузка IPA-файлов (${percent}%)…`,
  installComplete: 'Все файлы переданы. Раздачу можно остановить, если она больше не нужна.',
  installSkipped: (count: number) =>
    `Все запрошенные файлы переданы. Ещё ${count} шт. устройство не запросило — вероятно, они уже установлены. Раздачу можно остановить, если она больше не нужна.`,
  installNothingRequested:
    'Устройство не стало скачивать приложения — вероятно, они уже установлены. Раздачу можно остановить, если она больше не нужна.',
  installHomeScreen: 'Завершение установки проверьте на экране «Домой». Браузер можно свернуть.',
  shareFallback:
    'Если установка не началась, можно попробовать скопировать ссылку и вставить её в адресную строку Safari.',
  copied: 'Скопировано',
  stop: 'Остановить',
  stopShareText: 'Ссылка установки станет недоступна. Приложения останутся в разделе «Загрузки».',
  sharePrepareTitle: 'Подготовка к раздаче',
  shareTargetKey: 'Целевой аккаунт Apple',
  shareTargetHint: 'Выберите тот аккаунт Apple, который используется на целевом устройстве.',
  shareTargetOtherAccount: 'Другой аккаунт',
  shareTargetNone: 'Не выбран',
  shareTargetCurrentNoKey: 'Текущий аккаунт; без DRM-ключа',
  shareTargetFromFileNoKey: 'Из файла; без DRM-ключа',
  shareReady: (count: number) =>
    count === 1
      ? 'Выбранное приложение готово к установке.'
      : `Все выбранные приложения (${count} шт.) готовы к установке.`,
  shareReadyPartial: (ready: number, total: number) => {
    const readySingular = ready % 10 === 1 && ready % 100 !== 11
    const totalNoun = total % 10 === 1 && total % 100 !== 11 ? 'приложения' : 'приложений'
    return `${ready} из ${total} ${totalNoun} ${readySingular ? 'готово' : 'готовы'} к установке.`
  },
  sharePortableNeedKey:
    'Добавьте целевой аккаунт Apple, чтобы раздать выбранные приложения на iPhone.',
  sharePortableNeedKeyForSelected: 'Для отвязанных приложений нужен DRM-ключ выбранного аккаунта.',
  shareIssuesHeading: (count: number) => `Не удастся установить: ${count} шт.`,
  shareWarningsHeading: (count: number) => `Ограничения установки: ${count} шт.`,
  shareIssueReason: 'Причина',
  shareIssueMissingLicense: 'Нет лицензии FairPlay',
  shareIssueForeignCanUnbind: (account: string) =>
    account ? `Другой аккаунт (${account}) — можно отвязать` : 'Другой аккаунт — можно отвязать',
  shareIssueForeignNeedKey: (account: string) =>
    account
      ? `Привязано к аккаунту (${account}), для которого нет DRM-ключа — получить его можно в «Деталях» приложения`
      : 'Привязано к другому аккаунту, для которого нет DRM-ключа — получить его можно в «Деталях» приложения',
  shareSigReasonUnsigned: 'Нет подписи кода',
  shareSigReasonSelfSigned: 'Самоподписано / сторонний сертификат',
  shareSigReasonInvalid: 'Подпись повреждена',
  shareSigReasonDeveloper: 'Сертификат разработчика / Enterprise',
  shareSigReasonEnterprise: 'Корпоративный сертификат (Enterprise — нужно доверие профилю)',
  shareSigReasonAdHoc: 'Сборка Ad Hoc (только для устройств из профиля)',
  shareSigReasonAdHocDevices: (count: number) =>
    `Сборка Ad Hoc (только для ${count} ${count % 10 === 1 && count % 100 !== 11 ? 'устройства' : 'устройств'} из профиля)`,
  shareSigReasonDevelopment: 'Сборка для разработки (только для устройств из профиля)',
  shareSigReasonDevelopmentDevices: (count: number) =>
    `Сборка для разработки (только для ${count} ${count % 10 === 1 && count % 100 !== 11 ? 'устройства' : 'устройств'} из профиля)`,
  shareSigReasonAppStoreUpload: 'Сборка для App Store Connect — напрямую не установится',
  shareSigReasonTestFlight: 'Бета-сборка TestFlight (только для тестовых устройств)',
  shareSigReasonNoProfile: 'Нет профиля (provisioning profile) — не установится',
  shareSigExpiredProfile: 'профиль истёк',
  shareSigExpiredCert: 'сертификат истёк',
  shareSigExpiredBoth: 'профиль и сертификат истекли',
  shareSigReasonIntegrityExec: 'Нарушена целостность кода',
  shareSigReasonIntegrityMeta: 'Нарушена целостность метаданных',
  shareSigReasonIntegrityBoth: 'Нарушена целостность кода и метаданных',
  shareSigReasonOther: 'Нет подписи App Store',
  shareUnbindAll: (count: number) => `Отвязать (${count} шт.)`,
  shareGetDrmKey: 'Добавить аккаунт Apple',
  shareAnyway: 'Всё равно раздать',
  oneTimeDrmTitle: 'DRM-ключ аккаунта',
  oneTimeDrmTabLogin: 'Вход в Apple ID',
  oneTimeDrmTabImport: 'Добавить ключ вручную',
  oneTimeDrmLoginHint:
    'Вход здесь нужен только для получения DRM-ключа в связку — текущий аккаунт Appleseum останется прежним.',
  oneTimeDrmAccountHint: (hint: string) => `Ожидаемый аккаунт: ${hint}`,
  oneTimeDrmFetch: 'Получить ключ',
  oneTimeDrmVerify: 'Подтвердить код',
  oneTimeDrmAddConfirm: 'Добавить',
}

export const en: typeof ru = {
  searchShares: 'Search hosting sessions',
  shareOwner: 'Owner',
  shareStarted: 'Hosting started',
  noShares: 'No active hosting sessions',
  viewShare: 'View hosting session',
  confirmStopShare: 'Stop hosting?',
  confirmStopShares: 'Stop selected hosting sessions?',
  shareMimicryListTitle: 'Apps in share',
  shareTitle: 'Your apps are ready to install',
  shareSafariRequired: (publicMode: boolean) =>
    `Open this page in Safari on your iPhone/iPad${publicMode ? '' : ' on the same local network'} and follow the installation instructions.`,
  shareCopyAlternative:
    'Alternatively, copy the link and paste it into the Safari address bar on your device.',
  shareQrIntro: (publicMode: boolean) =>
    `Scan the QR code with your iPhone/iPad camera${publicMode ? '' : ' on the same local network'} and confirm the installation.`,
  shareQrAlt: 'QR code to install apps',
  shareQrCopyAlternative:
    'Or copy the link and paste it into the Safari address bar on your device.',
  shareText: 'Tap Install, then confirm the installation in the iOS system prompt.',
  copy: 'Copy link',
  install: 'Install',
  installConfirm: 'Confirm the installation in the iOS system prompt.',
  installManifest: 'Downloading the manifest…',
  installWaitingIpa: 'Manifest sent. Waiting for the download to start.',
  installTransferring: (percent: number) => `Downloading IPA files (${percent}%)…`,
  installComplete: 'All files have been sent. You can stop hosting if you no longer need it.',
  installSkipped: (count: number) =>
    `All requested files have been sent. The device did not request ${count} more ${count === 1 ? 'app' : 'apps'}, probably because ${count === 1 ? 'it is' : 'they are'} already installed. You can stop hosting if you no longer need it.`,
  installNothingRequested:
    'The device did not download the apps, probably because they are already installed. You can stop hosting if you no longer need it.',
  installHomeScreen:
    'Check that installation has finished on your Home Screen. You can leave the browser in the background.',
  shareFallback:
    'If installation does not start, you can try copying the link and pasting it into the Safari address bar.',
  copied: 'Copied',
  stop: 'Stop',
  stopShareText: 'The install link will stop working. Your apps will stay in Downloads.',
  sharePrepareTitle: 'Prepare for hosting',
  shareTargetKey: 'Target Apple account',
  shareTargetHint: 'Select the Apple account signed in on the target device.',
  shareTargetOtherAccount: 'Another account',
  shareTargetNone: 'Not selected',
  shareTargetCurrentNoKey: 'Current account; no DRM key',
  shareTargetFromFileNoKey: 'From file; no DRM key',
  shareReady: (count: number) =>
    count === 1
      ? 'The selected app is ready to install.'
      : `All ${count} selected apps are ready to install.`,
  shareReadyPartial: (ready: number, total: number) =>
    ready === 1
      ? `1 of ${total} apps is ready to install.`
      : `${ready} of ${total} apps are ready to install.`,
  sharePortableNeedKey: 'Add a target Apple account to host the selected apps for an iPhone.',
  sharePortableNeedKeyForSelected: 'Unbound apps require a DRM key for the selected account.',
  shareIssuesHeading: (count: number) => `Cannot be installed: ${count}`,
  shareWarningsHeading: (count: number) => `Installation restrictions: ${count}`,
  shareIssueReason: 'Reason',
  shareIssueMissingLicense: 'Missing FairPlay license',
  shareIssueForeignCanUnbind: (account: string) =>
    account ? `Another account (${account}) — can be unbound` : 'Another account — can be unbound',
  shareIssueForeignNeedKey: (account: string) =>
    account
      ? `Bound to account (${account}) whose DRM key is missing — you can get it in app Details`
      : 'Bound to another account whose DRM key is missing — you can get it in app Details',
  shareSigReasonUnsigned: 'Unsigned',
  shareSigReasonSelfSigned: 'Self-signed / third-party certificate',
  shareSigReasonInvalid: 'Invalid signature',
  shareSigReasonDeveloper: 'Developer / Enterprise certificate',
  shareSigReasonEnterprise: 'Enterprise certificate (requires trusting profile)',
  shareSigReasonAdHoc: 'Ad Hoc build (provisioned devices only)',
  shareSigReasonAdHocDevices: (count: number) =>
    `Ad Hoc build (${count} provisioned ${count === 1 ? 'device' : 'devices'} only)`,
  shareSigReasonDevelopment: 'Development build (provisioned devices only)',
  shareSigReasonDevelopmentDevices: (count: number) =>
    `Development build (${count} provisioned ${count === 1 ? 'device' : 'devices'} only)`,
  shareSigReasonAppStoreUpload: 'App Store Connect upload build — cannot be installed directly',
  shareSigReasonTestFlight: 'TestFlight beta build (test devices only)',
  shareSigReasonNoProfile: 'Missing provisioning profile — will not install',
  shareSigExpiredProfile: 'profile expired',
  shareSigExpiredCert: 'certificate expired',
  shareSigExpiredBoth: 'profile and certificate expired',
  shareSigReasonIntegrityExec: 'Broken executable integrity',
  shareSigReasonIntegrityMeta: 'Broken metadata integrity',
  shareSigReasonIntegrityBoth: 'Broken executable and metadata integrity',
  shareSigReasonOther: 'No App Store signature',
  shareUnbindAll: (count: number) => `Unbind (${count})`,
  shareGetDrmKey: 'Add Apple account',
  shareAnyway: 'Host anyway',
  oneTimeDrmTitle: 'Account DRM key',
  oneTimeDrmTabLogin: 'Sign in with Apple ID',
  oneTimeDrmTabImport: 'Add key manually',
  oneTimeDrmLoginHint:
    'Signing in here is only used to fetch the account’s DRM key into the keyring — your current Appleseum account stays unchanged.',
  oneTimeDrmAccountHint: (hint: string) => `Expected account: ${hint}`,
  oneTimeDrmFetch: 'Fetch DRM key',
  oneTimeDrmVerify: 'Submit code',
  oneTimeDrmAddConfirm: 'Add',
}
