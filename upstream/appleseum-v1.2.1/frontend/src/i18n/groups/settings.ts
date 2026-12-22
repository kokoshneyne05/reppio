// Virtual device settings.
export const ru = {
  settingsLoading: 'Загрузка настроек…',
  deviceTitle: 'Устройство Apple',
  deviceDescription:
    'Профиль виртуального устройства для входа и запросов к Apple. Создаётся автоматически; обычно менять ничего не нужно.',
  deviceIdentity: 'Идентификаторы и совместимость',
  deviceAuthenticationRequired: 'Войдите в аккаунт, чтобы изменить сохранённое устройство.',
  deviceSessionsEnd: 'Все сессии этого устройства будут завершены.',
  deviceModel: 'Модель',
  deviceSoftware: 'Клиент',
  deviceOs: 'Версия macOS',
  deviceOsHelp:
    'Версия macOS виртуального устройства. Список зависит от модели; номер сборки подставляется автоматически. Можно менять без выхода: идентификаторы устройства и сессия сохраняются.',
  deviceId: 'ID устройства',
  deviceIdHelp:
    'Идентификатор виртуального устройства, от имени которого утилита обращается к Apple. Создаётся автоматически и сохраняется между запусками; меняется при смене модели или кнопкой «Создать новое устройство».',
  deviceGuidHelp:
    'Короткий идентификатор того же виртуального устройства для запросов и скачиваний. Вычисляется из ID устройства и меняется вместе с ним.',
  deviceName: 'Имя устройства',
  deviceNameHelp:
    'Имя виртуального устройства, которое передаётся в Apple при авторизации машины. Вычисляется из ID устройства и модели и меняется вместе с ними.',
  deviceModelHelp:
    'Модель виртуального устройства, которую утилита сообщает Apple. В списке — ноутбуки с поддержкой Configurator 2.21, от новых к старым. Смена модели создаёт новое устройство после подтверждения.',
  deviceSoftwareHelp:
    'Версия Configurator фиксирована: по его протоколу утилита обращается к Apple.',
  deviceLocale: 'Локаль',
  deviceLocaleHelp:
    'Язык и регион виртуального устройства в формате BCP 47. Не меняет регион App Store вашего аккаунта.',
  deviceTimeZone: 'Часовой пояс',
  deviceTimeZoneHelp: 'Часовой пояс, который утилита передаёт в Apple.',
  saveSettings: 'Сохранить',
  deviceModelChange: 'Сменить модель устройства?',
  deviceChange: 'Изменить',
  deviceModelChangeConfirm:
    'Смена модели создаст новые идентификаторы устройства и удалит данные проверки запросов. При следующем входе Apple может повторно запросить код двухфакторной аутентификации.',
  deviceNew: 'Создать новое устройство',
  deviceCreate: 'Создать',
  deviceNewConfirm:
    'Настройки устройства сбросятся к штатным, ID устройства и GUID будут заменены, а данные проверки запросов удалены. При следующем входе Apple может повторно запросить код двухфакторной аутентификации.',
  drmKeyringTitle: 'Связка DRM-ключей',
  drmKeyringDescription:
    'Сохранённые DRM-ключи аккаунтов (FairPlay). Позволяют проверять и переупаковывать приложения под нужный аккаунт.',
  drmKeyringEmpty: 'Сохранённых DRM-ключей пока нет.',
  drmKeyringAdd: 'Добавить ключ',
  drmKeyringExport: 'Экспортировать',
  drmKeyringCurrentAccount: 'Текущий аккаунт',
  drmKeyringSourceAuto: 'Получен автоматически',
  drmKeyringSourceImported: 'Импортирован',
  drmKeyringSourceOneTime: 'Одноразовый вход',
  drmKeyringAccount: 'Аккаунт',
  drmKeyringDsid: 'DSID',
  drmKeyringKeyIds: 'Поколение',
  drmKeyringSource: 'Источник',
  drmKeyringUpdatedAt: 'Обновлён',
  drmKeyringSearch: 'Поиск ключей',
  drmKeyringDeleteSelectedTitle: (count: number) =>
    count === 1 ? 'Удалить DRM-ключ?' : `Удалить выбранные DRM-ключи (${count} шт.)?`,
  drmKeyringAddTitle: 'Добавить DRM-ключ',
  drmKeyringImportLabel: 'Метка аккаунта (необязательно)',
  drmKeyringImportData: 'Содержимое ключа',
  drmKeyringImportHint: 'Вставьте скопированный ключ или выберите файл .json.',
  drmKeyringChooseFile: 'Выбрать файл',
  drmKeyringExportTitle: 'Экспортировать DRM-ключ',
  drmKeyringExportHint:
    'Храните ключ в надёжном месте. Вы можете скопировать его в буфер обмена или сохранить в файл .json.',
  drmKeyringCopy: 'Скопировать',
  drmKeyringCopied: 'Скопировано',
  drmKeyringDownloadFile: 'Скачать файл',
  drmKeyringDeleteConfirmText:
    'DRM-ключ (FairPlay) выбранного аккаунта будет удалён из связки на этом сервере. Скачанные .ipa и данные для привязки сохранятся.',
}

export const en: typeof ru = {
  settingsLoading: 'Loading settings…',
  deviceTitle: 'Apple device',
  deviceDescription:
    'A virtual device profile for signing in and contacting Apple. Created automatically; you usually do not need to change it.',
  deviceIdentity: 'Identifiers and compatibility',
  deviceAuthenticationRequired: 'Sign in to change the saved device.',
  deviceSessionsEnd: 'All sessions using this device will be signed out.',
  deviceModel: 'Model',
  deviceSoftware: 'Client',
  deviceOs: 'macOS version',
  deviceOsHelp:
    'The virtual device’s macOS version. Available versions depend on the model; the build number is filled in automatically. Editable without signing out: device identifiers and the session are kept.',
  deviceId: 'Device ID',
  deviceIdHelp:
    'Identifies the virtual device this utility presents to Apple. Generated automatically and kept across restarts; replaced when changing the model or using “Create a new device”.',
  deviceGuidHelp:
    'A short identifier for the same virtual device, used for requests and downloads. Derived from the device ID and changes with it.',
  deviceName: 'Device name',
  deviceNameHelp:
    'Name of the virtual device reported to Apple during machine authorization. Derived from the device ID and model, and changes with them.',
  deviceModelHelp:
    'The virtual device model reported to Apple. The list includes notebooks supporting Configurator 2.21, from newest to oldest. Changing the model creates a new device after confirmation.',
  deviceSoftwareHelp:
    'The Configurator version is fixed: this utility uses its protocol to communicate with Apple.',
  deviceLocale: 'Locale',
  deviceLocaleHelp:
    'Language and region of the virtual device, expressed as a BCP 47 tag. Does not change your account’s App Store region.',
  deviceTimeZone: 'Time zone',
  deviceTimeZoneHelp: 'Time zone reported to Apple.',
  saveSettings: 'Save',
  deviceModelChange: 'Change the device model?',
  deviceChange: 'Change',
  deviceModelChangeConfirm:
    'Changing the model will create new device identifiers and delete request verification data. Apple may request a two-factor authentication code again at your next sign-in.',
  deviceNew: 'Create a new device',
  deviceCreate: 'Create',
  deviceNewConfirm:
    'Device settings will be reset to defaults, the device ID and GUID will be replaced, and request verification data will be deleted. Apple may request a two-factor authentication code again at your next sign-in.',
  drmKeyringTitle: 'DRM keyring',
  drmKeyringDescription:
    'Saved account DRM keys (FairPlay). Used to verify and prepare apps for target accounts.',
  drmKeyringEmpty: 'No DRM keys saved yet.',
  drmKeyringAdd: 'Add key',
  drmKeyringExport: 'Export',
  drmKeyringCurrentAccount: 'Current account',
  drmKeyringSourceAuto: 'Obtained automatically',
  drmKeyringSourceImported: 'Imported',
  drmKeyringSourceOneTime: 'One-time sign-in',
  drmKeyringAccount: 'Account',
  drmKeyringDsid: 'DSID',
  drmKeyringKeyIds: 'Generation',
  drmKeyringSource: 'Source',
  drmKeyringUpdatedAt: 'Updated',
  drmKeyringSearch: 'Search keys',
  drmKeyringDeleteSelectedTitle: (count: number) =>
    count === 1 ? 'Delete DRM key?' : `Delete selected DRM keys (${count})?`,
  drmKeyringAddTitle: 'Add DRM key',
  drmKeyringImportLabel: 'Account label (optional)',
  drmKeyringImportData: 'Key content',
  drmKeyringImportHint: 'Paste the copied key or choose a .json file.',
  drmKeyringChooseFile: 'Choose file',
  drmKeyringExportTitle: 'Export DRM key',
  drmKeyringExportHint:
    'Keep this key safe. You can copy it to the clipboard or download it as a .json file.',
  drmKeyringCopy: 'Copy',
  drmKeyringCopied: 'Copied',
  drmKeyringDownloadFile: 'Download file',
  drmKeyringDeleteConfirmText:
    'This account’s FairPlay DRM key will be removed from the server keyring. Downloaded apps and rebinding data will be kept.',
}
