import { maxSelectionSize } from '../../api/types.ts'

// Messages for API and browser error codes.
export const ru = {
  errors: {
    installation_no_manifest:
      'Устройство пока не запросило данные установки. Возможно, установка не началась.',
    installation_no_ipa: 'Манифест запрошен, но скачивание приложения пока не началось.',
    installation_interrupted: 'Скачивание прервалось. Ожидаем повторного подключения.',
    installation_manifest_failed: 'Не удалось передать манифест. Можно повторить установку.',
    installation_status_unavailable:
      'Не удаётся получить состояние скачивания. Установка может продолжаться.',
    installation_status_expired: 'Данные о скачивании больше недоступны.',
    copy_failed: 'Не удалось скопировать ссылку. Повторите попытку.',

    invalid_ipa: 'Не удалось прочитать приложение. Выберите корректный файл .ipa.',
    import_too_large: 'Файл превышает лимит 4 ГиБ.',
    import_busy: 'Сервер добавляет другие IPA. Повторите попытку чуть позже.',
    import_failed: 'Не удалось добавить IPA. Повторите попытку.',
    reauthentication_failed: 'Повторный вход не восстановил доступ к Apple. Войдите заново.',
    purchase_history_authentication_required:
      'Apple не разрешила прочитать историю покупок. Для обновления списка выйдите и войдите снова.',
    invalid_device_settings: 'Проверьте модель, версию macOS, локаль и часовой пояс.',
    device_authentication_required: 'Войдите в аккаунт, чтобы изменить сохранённое устройство.',
    read_only: 'Эта загрузка принадлежит другому аккаунту.',
    operation_unavailable: 'Действие недоступно.',
    session_key_required: 'Не удалось восстановить вход. Войдите заново.',
    browser_storage_unavailable: 'Разрешите хранение данных этого сайта в браузере.',
    https_required: 'Откройте Appleseum по HTTPS.',
    action_unavailable: 'Дождитесь завершения скачивания выбранных приложений.',
    invalid_request: 'Проверьте введённые данные.',
    invalid_credentials: 'Укажите почту или телефон, пароль и корректный код подтверждения.',
    login_failed: 'Не удалось завершить вход. Подробности — в журнале сервера.',
    two_factor_required: 'Введите код подтверждения.',
    account_credentials_rejected:
      'Apple не приняла данные для входа. Проверьте их и повторите попытку.',
    password_rejected: 'Введите корректный пароль для этого аккаунта Apple и повторите попытку.',
    verification_code_rejected:
      'Apple не приняла код подтверждения. Проверьте код и введите его снова.',
    verification_expired: 'Проверку входа нужно начать заново. Введите Apple ID и пароль.',
    apple_device_verification_failed:
      'Apple не удалось проверить устройство для входа. Это не означает, что пароль неверный. Повторите попытку позже.',
    apple_response_unexpected:
      'Не удалось завершить вход: неожиданный ответ Apple. Подробности — в журнале сервера.',
    login_processing_failed: 'Не удалось обработать данные входа. Подробности — в журнале сервера.',
    sign_in_required: 'Войдите в Apple ID.',
    session_expired: 'Apple не принимает сессию. Войдите снова.',
    apple_unavailable: 'Не удалось связаться с App Store. Попробуйте ещё раз.',
    apple_sign_in_denied:
      'Apple отклонил запрос входа (HTTP 403). Это не означает, что данные для входа введены неверно. Попробуйте позже или подключите сервер к другой сети.',
    storage_full:
      'На сервере недостаточно свободного места. Освободите место; очередь продолжится автоматически.',
    queue_full:
      'Очередь заполнена. Выберите меньше приложений или дождитесь завершения скачиваний.',
    file_too_large: 'Файл превышает лимит 4 ГиБ.',
    download_timeout: 'Скачивание не завершилось за 30 минут.',
    storage_failed: 'Не удалось сохранить данные на сервере.',
    invalid_drm_key: 'Некорректный DRM-ключ. Проверьте его и попробуйте ещё раз.',
    drm_slot_limit:
      'Заняты все 5 слотов DRM-авторизации Apple. Освободите один слот на другом Mac (App Store / iTunes) и попробуйте снова — или импортируйте готовый DRM-ключ в Настройках.',
    drm_unavailable: 'Не удалось получить DRM-ключ (FairPlay). Попробуйте ещё раз.',
    drm_key_missing:
      'Не найден сохранённый DRM-ключ для этого аккаунта. Получите или импортируйте ключ в Настройках.',
    server_unavailable: 'Сервер останавливается или перегружен. Попробуйте чуть позже.',
    busy: 'Дождитесь завершения текущего действия.',
    sharing_limit: 'Можно запустить не больше 8 раздач. Остановите одну из активных.',
    sharing_duplicate: 'Раздача с таким набором файлов уже запущена.',
    delivery_verification_failed:
      'Не удалось подтвердить подлинность элемента доставки. Используйте два устройства: одно для раздачи, другое для установки.',
    shared_files:
      'Некоторые выбранные файлы используются в раздачах. Сначала остановите эти раздачи.',
    rate_limited: 'Слишком много попыток. Повторите немного позже.',
    version_unavailable: 'Версия недоступна',
    versions_changed: 'Список версий обновился. Загрузите его заново.',
    download_failed: 'Не удалось скачать приложение. Попробуйте снова.',
    interrupted: 'Скачивание прервано перезапуском сервера.',
    canceled: 'Скачивание отменено.',
    invalid_package: 'Не удалось подготовить приложение к установке.',
    missing_package: 'Файл приложения не найден. Скачайте его заново.',
    invalid_selection: 'Выбранные приложения больше недоступны. Обновите список.',
    selection_too_large: `Можно выбрать не более ${maxSelectionSize} записей. Уточните фильтры или выберите меньше.`,
    files_in_use: 'Файлы сейчас передаются. Повторите удаление позже.',
    not_found: 'Запись больше недоступна.',
    store_unavailable: 'Не удалось загрузить каталог магазина. Попробуйте ещё раз.',
    store_unsupported_version:
      'Эта версия магазина не поддерживается — формат индекса новее текущей утилиты. Проверьте обновления утилиты Appleseum.',
    store_token_required: 'Укажите GitHub Fine-grained PAT с правами записи для этого репозитория.',
    store_token_rejected: 'GitHub отклонил токен или не хватает прав записи.',
    store_github_unavailable: 'Не удалось связаться с GitHub API. Попробуйте позже.',
    store_github_rejected:
      'GitHub отклонил операцию. Проверьте репозиторий и теги релизов на GitHub.',
    store_repo_empty:
      'Нельзя опубликовать релиз в пустом репозитории GitHub. Добавьте хотя бы один коммит (например, README.md), чтобы GitHub мог создать тег.',
    store_duplicate_cd_hash:
      'Точно такой же IPA (совпадает хеш сборки) уже есть в индексе магазина.',
    store_duplicate_version:
      'Эта версия и билд уже есть в индексе. Подтвердите добавление, если нужно добавить вариант.',
    store_invalid_tag: 'Проверьте название тега, цвет, список приложений и псевдонимы.',
    store_invalid_category: 'Проверьте идентификатор (slug), название и псевдонимы категории.',
    store_category_required_by_products:
      'Категория является единственной для одного или нескольких продуктов. Сначала назначьте им другую категорию.',
    store_bundle_assigned_to_product:
      'Этот бандл привязан к продукту — его категории, страну и псевдонимы задаёт продукт.',
    store_invalid_product: 'Проверьте название, иконку, страну, категории, теги и бандлы продукта.',
    store_invalid_icon: 'Не удалось прочитать изображение иконки. Загрузите PNG, JPEG или WebP.',
    store_no_draft: 'Нет активного черновика релиза для публикации.',
    store_sync_conflict:
      'Состояние на GitHub изменилось с момента последнего обновления. Сначала обновите с GitHub.',
    store_local_changes:
      'Есть неотправленные локальные изменения. Сначала отправьте их в черновик.',
  },
}

export const en: typeof ru = {
  errors: {
    installation_no_manifest:
      'Your device has not requested installation data yet. Installation may not have started.',
    installation_no_ipa: 'The manifest was requested, but the app download has not started yet.',
    installation_interrupted: 'The download was interrupted. Waiting for reconnection.',
    installation_manifest_failed: 'Could not send the manifest. You can try installing again.',
    installation_status_unavailable:
      'Download status is unavailable. Installation may still be in progress.',
    installation_status_expired: 'Download activity is no longer available.',
    copy_failed: 'Could not copy the link. Please try again.',

    invalid_ipa: 'Could not read this app. Choose a valid .ipa file.',
    import_too_large: 'This file exceeds the 4 GiB limit.',
    import_busy: 'The server is adding other IPAs. Try again shortly.',
    import_failed: 'Could not add this IPA. Please try again.',
    reauthentication_failed:
      'Signing in again did not restore access to Apple. Please sign in manually.',
    purchase_history_authentication_required:
      'Apple denied access to purchase history. Sign out and back in to refresh the list.',
    invalid_device_settings: 'Check the model, macOS version, locale and time zone.',
    device_authentication_required: 'Sign in to change the saved device.',
    read_only: 'This download belongs to another account.',
    operation_unavailable: 'This action is unavailable.',
    session_key_required: 'Your sign-in could not be restored. Sign in again.',
    browser_storage_unavailable: 'Allow this site to store data in your browser.',
    https_required: 'Open Appleseum over HTTPS.',
    action_unavailable: 'Wait for the selected apps to finish downloading.',
    invalid_request: 'Check the entered values.',
    invalid_credentials:
      'Enter your email or phone number, password and a valid verification code.',
    login_failed: 'Could not complete sign-in. See the server log for details.',
    two_factor_required: 'Enter your verification code.',
    account_credentials_rejected:
      'Apple did not accept your credentials. Check them and try again.',
    password_rejected: 'Enter the correct password for this Apple Account and try again.',
    verification_code_rejected:
      'Apple did not accept the verification code. Check it and enter it again.',
    verification_expired: 'Start sign-in verification again. Enter your Apple ID and password.',
    apple_device_verification_failed:
      'Apple could not verify the device for sign-in. This does not mean the password is incorrect. Try again later.',
    apple_response_unexpected:
      'Could not complete sign-in: unexpected response from Apple. See the server log for details.',
    login_processing_failed: 'Could not process sign-in data. See the server log for details.',
    sign_in_required: 'Sign in to Apple ID.',
    session_expired: 'Apple no longer accepts this session. Please sign in again.',
    apple_unavailable: 'Could not connect to App Store. Please try again.',
    apple_sign_in_denied:
      'Apple refused the sign-in request (HTTP 403). This does not mean your sign-in details are incorrect. Try later or connect the server to another network.',
    storage_full:
      'The server is out of free space. Free some space; the queue will resume automatically.',
    queue_full: 'The queue is full. Select fewer apps or wait for downloads to finish.',
    file_too_large: 'The file exceeds the 4 GiB limit.',
    download_timeout: 'The download did not finish within 30 minutes.',
    storage_failed: 'Could not save data on this server.',
    invalid_drm_key: 'Invalid DRM key. Check it and try again.',
    drm_slot_limit:
      'All 5 Apple DRM authorization slots are in use. Deauthorize another Mac (App Store / iTunes) and try again — or import an existing DRM key in Settings.',
    drm_unavailable: 'Could not obtain the FairPlay DRM key. Please try again.',
    drm_key_missing: 'No saved DRM key found for this account. Fetch or import a key in Settings.',
    server_unavailable: 'The server is shutting down or busy. Try again shortly.',
    busy: 'Wait for the current action to finish.',
    sharing_limit: 'You can host up to 8 sets of files. Stop an existing session first.',
    sharing_duplicate: 'The same set of files is already being hosted.',
    delivery_verification_failed:
      'A delivery component could not be authenticated. Use two devices: one to host apps and another to install them.',
    shared_files: 'Some selected files are being hosted. Stop those hosting sessions first.',
    rate_limited: 'Too many attempts. Try again shortly.',
    version_unavailable: 'Version unavailable',
    versions_changed: 'The version list has changed. Load it again.',
    download_failed: 'Could not download this app. Please try again.',
    interrupted: 'Download was interrupted when the server restarted.',
    canceled: 'Download canceled.',
    invalid_package: 'Could not prepare this app for installation.',
    missing_package: 'The app file is missing. Download it again.',
    invalid_selection: 'Selected apps are no longer available. Refresh the list.',
    selection_too_large: `Select up to ${maxSelectionSize} items. Narrow the filters or select fewer items.`,
    files_in_use: 'Apps are being installed. Try deleting them later.',
    not_found: 'This item is no longer available.',
    store_unavailable: 'Could not load the store catalog. Please try again.',
    store_unsupported_version:
      'This store format version is newer than your Appleseum version. Check for updates of the Appleseum utility.',
    store_token_required:
      'Configure a GitHub Fine-grained PAT with write permissions for this repository.',
    store_token_rejected: 'GitHub rejected the token or write permissions are missing.',
    store_github_unavailable: 'Could not reach GitHub API. Please try again.',
    store_github_rejected:
      'GitHub rejected the operation. Check the repository and release tags on GitHub.',
    store_repo_empty:
      'Cannot publish a release in an empty GitHub repository. Add at least one commit (for example, README.md) so GitHub can create a tag.',
    store_duplicate_cd_hash: 'This exact IPA (matching build hash) is already in the store index.',
    store_duplicate_version:
      'This version and build already exist in the index. Confirm to add another variant.',
    store_invalid_tag: 'Check the tag name, color, attached apps, and search aliases.',
    store_invalid_category: 'Check the category slug id, display name, and search aliases.',
    store_category_required_by_products:
      'This category is the only category for one or more products. Assign another category to them first.',
    store_bundle_assigned_to_product:
      'This bundle is linked to a product — its categories, country, and aliases come from that product.',
    store_invalid_product: 'Check the product name, icon, country, categories, tags, and bundles.',
    store_invalid_icon: 'Could not decode icon image. Upload a valid PNG, JPEG, or WebP image.',
    store_no_draft: 'There is no active draft release to publish.',
    store_sync_conflict:
      'GitHub releases changed since your last pull. Pull from GitHub before pushing.',
    store_local_changes: 'Push your local staged changes to the draft release before publishing.',
  },
}
