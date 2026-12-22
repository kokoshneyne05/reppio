import { defPageSize, defVersionPageSize } from './pagination.ts'
import fixtures from '../assets/demo.json' with { type: 'json' }
import { maxPageSize, maxSelectionSize, minSearchLength, productVersion } from './types.ts'
import { matchesSearch, prepareSearchQuery, searchRelevanceRank } from './searchNorm.ts'
import { base64Url, demoStorage, randomId } from '../platform/browser.ts'
import deviceModels from '../../../applekit/assets/device-models.json' with { type: 'json' }
import macOsVersions from '../../../applekit/assets/macos-versions.json' with { type: 'json' }
import type { UploadProgress } from './upload.ts'
import type {
  Share,
  SharePreflight,
  ShareRequest,
  CatalogItem,
  DownloadRequest,
  DrmKeyExport,
  DrmKeyImportRequest,
  DrmKeySummary,
  Selection,
  DeviceSettings,
  DeviceProfile,
  InstallationProgress,
  LibraryDeleteRequest,
  LibraryItem,
  LibraryVersion,
  LibraryVersionGroup,
  LibraryVersionsRequest,
  OneTimeDrmLoginRequest,
  PackageDetails,
  PreferencesInput,
  ProfileSummary,
  State,
  StoreCatalogItem,
  StoreCategory,
  StoreDownloadRequest,
  StoreFacets,
  StoreSourceInfo,
  StoreTag,
  StoreVersionsRequest,
  VersionPageRequest,
} from './types.ts'

function json(value: unknown, status = 200) {
  return new Response(JSON.stringify(value), {
    status,
    headers: { 'Content-Type': 'application/json' },
  })
}

function failure(code: string, status: number) {
  return json({ code }, status)
}

function empty(status = 204) {
  return new Response(null, { status })
}

const { apps, files, colors, symbols } = fixtures

export function createDemo(now: () => number = Date.now) {
  const downloadSpeed = 6_250_000 // 50 Mbit/s.
  const preparationMs = 1_800
  const catalog: CatalogItem[] = apps.map((app, index) => ({
    cursor: '',
    id: app.id,
    name: app.name,
    delisted: index < 12,
    inLibrary: false,
    size: app.size,
    purchasedAt: app.purchasedAt,
    icon:
      'data:image/svg+xml,' +
      encodeURIComponent(
        `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 64 64"><rect width="64" height="64" rx="14" fill="${colors[index % colors.length]}"/><path d="${symbols[index % symbols.length]}" fill="none" stroke="white" stroke-width="3" stroke-linecap="round" stroke-linejoin="round"/></svg>`,
      ),
  }))

  let library: LibraryItem[] = files.map((file) => {
    const app = apps.find((app) => app.id === file.appId)!
    const size = file.size ?? app.size
    return {
      cursor: '',
      id: file.id,
      appId: app.id,
      name: app.name,
      icon: catalog.find((item) => item.id === app.id)!.icon,
      version: file.version,
      minimumOs: app.versions.find(([version]) => version === file.version)![1],
      releasedAt: file.createdAt,
      versionCount: 1,
      size,
      createdAt: file.createdAt,
      status: 'done',
      received: size,
      total: size,
      speed: 0,
      error: '',
      canManage: true,
      canRetry: false,
      source: 'appstore',
      sourceStore: '',
      bundle: `com.demo.app.${app.id}`,
      productId: '',
      bundleName: app.name,
      tags: [],
    }
  })
  const state: State = {
    csrf: '',
    mode: {
      public: false,
      sharedLibrary: false,
      service: false,
      admin: true,
      storeAdmin: false,
      debug: false,
      ish: false,
    },
    account: {
      email: 'alex.morgan@example.com',
      name: 'Alex Morgan',
      id: '9461832075',
      country: 'US',
      storefront: '143441',
      signedInAt: '2026-11-09T18:42:16Z',
    },
    auth: { state: 'ready', busy: false, error: '' },
    catalog: { status: 'ready', progress: 100, error: '', cached: true },
    storageError: '',
    downloadsActive: library.some((file) => file.status === 'downloading'),
    shareCount: 0,
    tables: {
      shares: { value: { sort: 'createdAt', direction: 'desc' }, revision: 1 },
      catalog: { value: { sort: 'purchasedAt', direction: 'desc', delisted: true }, revision: 1 },
      store: { value: { sort: 'name', direction: 'asc' }, revision: 1 },
      library: { value: { sort: 'createdAt', direction: 'desc', mine: true }, revision: 1 },
    },
    preferences: { language: 'en', theme: 'dark', revision: 1 },
  }
  const profile: ProfileSummary = {
    catalogApps: catalog.length,
    delistedApps: catalog.filter((app) => app.delisted).length,
    signedInAt: state.account!.signedInAt,
    passwordSaved: true,
    drm: {
      status: 'ready',
      error: '',
      userHex: '12345678',
      keyIds: [5],
      updatedAt: '2026-11-09T18:42:20Z',
    },
  }
  let drmKeys: DrmKeySummary[] = [
    {
      dsid: state.account!.id,
      label: state.account!.email,
      userHex: '12345678',
      keyIds: [5],
      source: 'auto',
      current: true,
      updatedAt: '2026-11-09T18:42:20Z',
    },
  ]
  const settings = {
    model: 'MacBookPro18,1',
    osVersion: '26.5',
    locale: 'en-US',
    timeZone: 'America/New_York',
  }
  const demoMachinePrefixes = ['Orph', 'Aur', 'Sol', 'Lun', 'Th', 'Cael', 'Orion', 'Delph']
  function demoMachineName(id: string, modelId: string): string {
    const model = deviceModels.find((item) => item.id === modelId)
    const family = model ? model.name.split(' (')[0].trim() : 'Mac'
    let hash = 0
    for (const char of id) hash = (hash * 31 + char.charCodeAt(0)) >>> 0
    const prefix = demoMachinePrefixes[hash % demoMachinePrefixes.length]
    return `${prefix}eseum’s ${family}`
  }

  const defaultDeviceSettings = { ...settings }
  const device: DeviceProfile = {
    readOnly: false,
    models: deviceModels.map(({ id, name, minOS, maxOS }) => ({
      id,
      name,
      minOs: minOS,
      maxOs: maxOS,
    })),
    osVersions: macOsVersions.map(({ version }) => ({ version })),
    settings: { ...defaultDeviceSettings },
    id: '7fc8d2ea-6b49-45c3-91df-8b351e92a407',
    guid: '7FC8D2EA6B49',
    machineName: demoMachineName('7fc8d2ea-6b49-45c3-91df-8b351e92a407', settings.model),
    clientVersion: 'Configurator 2.21',
  }

  const transfers = new Map<string, { file: LibraryItem; startedAt: number }>()
  let shares: Share[] = []
  const shareFiles = new Map<string, string[]>()
  const unboundIds = new Set<string>()
  const storeDownloadedIds = new Set<string>()
  const account = state.account
  let refreshingAt: number | null = null

  const timestamp = () => new Date(now()).toISOString()

  function readSaved(key: string): unknown {
    try {
      return JSON.parse(demoStorage.getItem('appleseum.' + key) ?? 'null')
    } catch {
      return null
    }
  }

  function save(key: string, value: unknown) {
    try {
      demoStorage.setItem('appleseum.' + key, JSON.stringify(value))
    } catch {}
  }

  const saved = readSaved('preferences') as PreferencesInput | null
  if (saved && ['en', 'ru'].includes(saved.language) && ['light', 'dark'].includes(saved.theme))
    Object.assign(state.preferences, saved)
  for (const resource of ['catalog', 'store', 'library', 'shares'] as const) {
    const value = readSaved('table-settings.' + resource) as
      State['tables'][typeof resource]['value'] | null
    if (value && typeof value.sort === 'string' && ['asc', 'desc'].includes(value.direction))
      Object.assign(state.tables[resource].value, value)
  }

  function duration(file: LibraryItem) {
    return (file.total / downloadSpeed) * 1_000 + preparationMs
  }

  function update() {
    const at = now()
    for (const [key, transfer] of transfers) {
      const elapsed = at - transfer.startedAt
      const downloadingMs = (transfer.file.total / downloadSpeed) * 1_000
      Object.assign(transfer.file, {
        received: Math.min(
          transfer.file.total,
          Math.max(0, Math.floor((elapsed / 1_000) * downloadSpeed)),
        ),
        speed: elapsed >= 0 && elapsed < downloadingMs ? downloadSpeed : 0,
        status:
          elapsed < 0
            ? 'queued'
            : elapsed < downloadingMs
              ? 'downloading'
              : elapsed < downloadingMs + preparationMs
                ? 'preparing'
                : 'done',
      })
      if (transfer.file.status === 'done') transfers.delete(key)
    }
    if (refreshingAt !== null) {
      state.catalog.progress = Math.min(100, Math.floor((at - refreshingAt) / 25))
      if (state.catalog.progress === 100) {
        state.catalog.cached = true
        state.catalog.status = 'ready'
        refreshingAt = null
      }
    }
    state.downloadsActive = transfers.size > 0
    for (const app of catalog) {
      const file = library.find((file) => file.appId === app.id && file.status === 'done')
      app.inLibrary = Boolean(file)
      app.size = file?.size ?? apps.find((item) => item.id === app.id)!.size
    }
    profile.catalogApps = state.catalog.cached ? catalog.length : 0
    profile.delistedApps = state.catalog.cached ? catalog.filter((app) => app.delisted).length : 0
  }

  function enqueue(file: LibraryItem) {
    let startedAt = now()
    for (const transfer of transfers.values())
      startedAt = Math.max(startedAt, transfer.startedAt + duration(transfer.file))
    file.status = startedAt > now() ? 'queued' : 'downloading'
    library.unshift(file)
    transfers.set(file.id, { file, startedAt })
    update()
  }

  const demoStoreCategory: StoreCategory = {
    id: 'utilities',
    name: { en: 'Utilities', ru: 'Утилиты' },
  }
  const demoStoreTag: StoreTag = {
    id: '00000000-0000-4000-8000-000000000001',
    name: { en: 'Banking RU', ru: 'Банки РФ' },
    color: 'green',
    weight: 10,
  }

  function demoStoreCatalogItems(): StoreCatalogItem[] {
    return apps.slice(0, 8).map((app, index) => {
      const isProduct = index === 0
      const bundleId = `com.demo.app.${app.id}`
      return {
        cursor: '',
        id: isProduct ? 'product:demo-product-1' : bundleId,
        productId: isProduct ? 'demo-product-1' : '',
        bundleId,
        appId: app.id,
        name: app.name,
        artistName: 'Demo Publisher',
        icon: catalog[index]?.icon ?? '',
        country: index % 2 === 0 ? 'ru' : '',
        categories: index % 2 === 0 ? [demoStoreCategory] : [],
        tags: index % 2 === 0 ? [demoStoreTag] : [],
        version: app.versions[0]?.[0] ?? '1.0',
        build: '200',
        minimumOs: app.versions[0]?.[1] ?? '15.0',
        releasedAt: app.purchasedAt,
        publishedAt: app.purchasedAt,
        size: app.size ?? 10_000_000,
        versionCount: app.versions.length,
        inLibrary: library.some((item) => item.appId === app.id && item.status === 'done'),
      }
    })
  }

  function demoStoreDownloads(id: string): number {
    if (id === 'product:demo-product-1') return apps.length ? Math.min(8, apps.length) * 25 : 0
    const slice = apps.slice(0, 8)
    const idx = slice.findIndex((app) => `com.demo.app.${app.id}` === id)
    return idx >= 0 ? (slice.length - idx) * 25 : 0
  }

  function demoStoreFacets(): StoreFacets {
    return {
      countries: ['ru'],
      countryCounts: { ru: 1 },
      hasNoCountry: true,
      categories: [demoStoreCategory],
      tags: [demoStoreTag],
    }
  }

  function demoStoreMatches(
    item: StoreCatalogItem,
    needle: string,
    countries: string[] = [],
    categories: string[] = [],
    tags: string[] = [],
  ): boolean {
    if (
      [...needle].length >= minSearchLength &&
      !matchesSearch(
        [
          item.name,
          item.bundleId,
          item.artistName,
          item.appId,
          ...item.categories.flatMap((c) => Object.values(c.name)),
          ...item.tags.flatMap((t) => Object.values(t.name)),
        ],
        needle,
      )
    ) {
      return false
    }
    if (countries.length) {
      const has = item.country ? countries.includes(item.country) : countries.includes('none')
      if (!has) return false
    }
    if (categories.length && !item.categories.some((c) => categories.includes(c.id))) {
      return false
    }
    if (tags.length && !item.tags.some((t) => tags.includes(t.id))) {
      return false
    }
    return true
  }

  function selectDemoStoreBundleIds(selection: Selection): string[] {
    const f = selection.filter
    const needle = (f?.query ?? '').trim()
    return demoStoreCatalogItems()
      .filter((item) =>
        f
          ? demoStoreMatches(item, needle, f.countries ?? [], f.categories ?? [], f.tags ?? [])
          : selection.ids.includes(item.id),
      )
      .map((item) => item.id)
  }

  function reschedule() {
    let at = now()
    for (const transfer of transfers.values()) {
      if (transfer.startedAt > now()) transfer.startedAt = at
      at = Math.max(at, transfer.startedAt + duration(transfer.file))
    }
    update()
  }

  function groupKeyFor(item: LibraryItem) {
    return item.appId ? `a:${item.appId}` : `p:${item.id}`
  }

  function compareDemoVersions(a: LibraryItem, b: LibraryItem) {
    return (
      b.releasedAt.localeCompare(a.releasedAt) ||
      b.version.localeCompare(a.version, undefined, { numeric: true }) ||
      b.createdAt.localeCompare(a.createdAt) ||
      b.id.localeCompare(a.id)
    )
  }

  function versionsForGroup(key: string): LibraryVersion[] {
    return library
      .filter((item) => item.status === 'done' && groupKeyFor(item) === key)
      .sort(compareDemoVersions)
      .map((item) => ({
        id: item.id,
        name: item.bundleName || item.name,
        bundle: item.bundle,
        icon: item.icon,
        source: item.source,
        sourceStore: item.sourceStore,
        version: item.version,
        minimumOs: item.minimumOs,
        releasedAt: item.releasedAt,
        size: item.size,
        createdAt: item.createdAt,
        canManage: item.canManage,
      }))
  }

  function groupedLibrary(items = library): LibraryItem[] {
    const readyGroups = new Map<string, LibraryItem[]>()
    const active: LibraryItem[] = []
    for (const item of items) {
      if (item.status !== 'done') {
        active.push({ ...item, versionCount: 1 })
        continue
      }
      const key = groupKeyFor(item)
      const bucket = readyGroups.get(key)
      if (bucket) bucket.push(item)
      else readyGroups.set(key, [item])
    }
    const grouped: LibraryItem[] = []
    for (const bucket of readyGroups.values()) {
      const sorted = [...bucket].sort(compareDemoVersions)
      const head = sorted[0]!
      const maxCreatedAt = sorted.reduce(
        (acc, cur) => (cur.createdAt > acc ? cur.createdAt : acc),
        head.createdAt,
      )
      grouped.push({
        ...head,
        createdAt: maxCreatedAt,
        versionCount: sorted.length,
        canManage: sorted.some((cur) => cur.canManage),
      })
    }
    return [...grouped, ...active]
  }

  function selectedLibrary(input: Selection) {
    return matching(library, input.filter?.query ?? '').filter(
      (file) => input.filter || input.ids.includes(file.id),
    )
  }

  function matchingShares(query = '') {
    const trimmed = query.trim()
    if (!trimmed) return shares
    const prepared = prepareSearchQuery(trimmed)
    return shares.filter((share) =>
      matchesSearch(
        [
          share.owner,
          ...(shareFiles.get(share.id) ?? []).map(
            (id) => library.find((file) => file.id === id)?.name ?? '',
          ),
        ],
        prepared,
      ),
    )
  }

  function newIdentity() {
    device.id = randomId()
    device.guid = device.id.replaceAll('-', '').slice(0, 12).toUpperCase()
    device.machineName = demoMachineName(device.id, device.settings.model)
    state.account = null
  }

  function applyDevice(value: DeviceSettings) {
    if (device.settings.model !== value.model) newIdentity()
    device.settings = { ...value }
    device.machineName = demoMachineName(device.id, device.settings.model)
  }

  function versionsFor(app: (typeof apps)[number]) {
    return app.versions.map(([version, minimumOs], index) => {
      let hash = 2_166_136_261
      for (const char of app.id + '/' + version)
        hash = Math.imul(hash ^ char.charCodeAt(0), 16_777_619) >>> 0
      return {
        id: String(820_000_000 + (hash % 140_000_000)),
        version,
        minimumOs: minimumOs,
        releasedAt: '2026-10-01T12:00:00Z',
        latest: index === 0,
        inLibrary: library.some(
          (file) => file.appId === app.id && file.status === 'done' && file.version === version,
        ),
        error: '',
      }
    })
  }

  function matching<T extends CatalogItem | LibraryItem>(
    items: T[],
    query: string,
    delisted = false,
  ) {
    const trimmed = query.trim()
    const prepared = trimmed ? prepareSearchQuery(trimmed) : null
    return items.filter(
      (app) =>
        (!prepared || matchesSearch([app.name, 'appId' in app ? app.appId : app.id], prepared)) &&
        (!delisted || ('delisted' in app && app.delisted)),
    )
  }

  function page<T extends { id: string }>(
    items: T[],
    params: URLSearchParams,
    value: (item: T, index: number) => unknown = (_, i) => i,
  ) {
    const limit = Math.min(maxPageSize, Math.max(1, Number(params.get('limit')) || defPageSize))
    const desc = params.get('direction') !== 'asc'

    const compareValue = (a: unknown, b: unknown) =>
      typeof a === 'number' && typeof b === 'number'
        ? a - b
        : String(a ?? '').localeCompare(String(b ?? ''), undefined, { numeric: true })

    const compare = (a: [unknown, string], b: [unknown, string]) =>
      (compareValue(a[0], b[0]) || compareValue(a[1], b[1])) * (desc ? -1 : 1)

    const ordered = items
      .map((item, i) => ({ item, key: [value(item, i), item.id] as [unknown, string] }))
      .sort((a, b) => compare(a.key, b.key))
    const raw = params.get('cursor')
    let boundary: [unknown, string] | null = null
    if (raw)
      boundary = JSON.parse(
        new TextDecoder().decode(
          Uint8Array.from(atob(raw.replaceAll('-', '+').replaceAll('_', '/')), (c) =>
            c.charCodeAt(0),
          ),
        ),
      )
    const back = params.get('move') === 'prev'
    const matching = boundary
      ? ordered.filter((row) =>
          back ? compare(row.key, boundary!) < 0 : compare(row.key, boundary!) > 0,
        )
      : ordered
    const selected = back ? matching.slice(-limit) : matching.slice(0, limit)

    const encode = (key: [unknown, string]) =>
      base64Url(new TextEncoder().encode(JSON.stringify(key)))

    return {
      total: items.length,
      items: selected.map((row) => ({ ...row.item, cursor: encode(row.key) })),
      next: !!selected.length && ordered.indexOf(selected.at(-1)!) < ordered.length - 1,
      previous: !!selected.length && ordered.indexOf(selected[0]!) > 0,
    }
  }

  function request(path: string, method = 'GET', body?: unknown): Response {
    update()
    const [route, query = ''] = path.split('?')
    const params = new URLSearchParams(query)
    // A selection is the body itself or, for downloads, its selection field.
    const selection =
      (body as DownloadRequest | undefined)?.selection ?? (body as Selection | undefined)
    const search = params.get('q') ?? selection?.filter?.query ?? ''
    if (
      /^\/(catalog|store|library|shares|downloads)(\/|$)/.test(route!) &&
      (typeof search !== 'string' || (search && [...search].length < minSearchLength))
    )
      return failure('invalid_request', 400)
    if (Array.isArray(selection?.ids) && selection.ids.length > maxSelectionSize)
      return failure('selection_too_large', 400)
    switch (method + ' ' + route) {
      case 'GET /state': {
        state.shareCount = shares.length
        return json(state)
      }
      case 'GET /update': {
        return json({
          available: false,
          currentVersion: productVersion,
          latestVersion: '',
          publishedAt: '',
        })
      }
      case 'GET /shares': {
        const items = matchingShares(params.get('q') ?? '')
        const key = (params.get('sort') || 'createdAt') as keyof Share
        return json(page(items, params, (item) => item[key]))
      }
      case 'GET /profile': {
        return json(profile)
      }
      case 'GET /admin/device': {
        return json(device)
      }
      case 'GET /catalog':
      case 'GET /library': {
        const items = matching<CatalogItem | LibraryItem>(
          route === '/catalog' ? (state.catalog.cached ? catalog : []) : groupedLibrary(),
          params.get('q') ?? '',
          route === '/catalog' && params.get('delisted') === 'true',
        )
        const key = params.get('sort') || (route === '/catalog' ? 'purchasedAt' : 'createdAt')

        const field = (item: CatalogItem | LibraryItem) =>
          key === 'status' && 'delisted' in item
            ? Number(item.delisted)
            : item[key as keyof typeof item]

        return json(page(items, params, field))
      }
      case 'PUT /preferences': {
        const value = body as PreferencesInput
        if (
          !value ||
          !['ru', 'en'].includes(value.language) ||
          !['light', 'dark'].includes(value.theme)
        )
          return failure('invalid_request', 400)
        state.preferences = {
          language: value.language,
          theme: value.theme,
          revision: state.preferences.revision + 1,
        }
        save('preferences', state.preferences)
        return json(state.preferences)
      }
      case 'GET /store/stores': {
        const stores: StoreSourceInfo[] = [
          {
            id: 'hyperion-cs/appleseum-store',
            name: 'Appleseum Store',
            description: 'Community IPA archive',
            homepage: 'https://github.com/hyperion-cs/appleseum-store',
            releaseId: 'demo-release',
            syncedAt: timestamp(),
            draft: false,
            syncing: false,
            error: '',
            appCount: Math.min(8, apps.length),
          },
        ]
        return json({ stores, defStore: 'hyperion-cs/appleseum-store' })
      }
      case 'GET /store/catalog': {
        const needle = (params.get('q') ?? '').trim()
        const splitCsv = (name: string) =>
          (params.get(name) ?? '')
            .split(',')
            .map((v) => v.trim())
            .filter(Boolean)
        const countries = splitCsv('countries')
        const categories = splitCsv('categories')
        const tags = splitCsv('tags')
        const items = demoStoreCatalogItems().filter((item) =>
          demoStoreMatches(item, needle, countries, categories, tags),
        )
        const sortKey = params.get('sort') || 'popularity'
        const popularitySortKey = (item: StoreCatalogItem) =>
          `${String(999_999 - demoStoreDownloads(item.id)).padStart(6, '0')}:${item.name.toLowerCase()}`
        if (sortKey === 'relevance' && needle) {
          return json({
            ...page(items, params, (item) => {
              const rank = searchRelevanceRank(
                item.name,
                [],
                [
                  item.bundleId,
                  item.artistName,
                  item.appId,
                  ...item.categories.flatMap((c) => Object.values(c.name)),
                  ...item.tags.flatMap((t) => Object.values(t.name)),
                ],
                needle,
              )
              return `${String(rank).padStart(2, '0')}:${popularitySortKey(item)}`
            }),
            facets: demoStoreFacets(),
          })
        }
        const effectiveSort = sortKey === 'relevance' ? 'popularity' : sortKey
        if (effectiveSort === 'popularity') {
          return json({
            ...page(items, params, popularitySortKey),
            facets: demoStoreFacets(),
          })
        }
        return json({
          ...page(items, params, (item) => item[effectiveSort as keyof StoreCatalogItem]),
          facets: demoStoreFacets(),
        })
      }
      case 'GET /store-admin/library': {
        const needle = (params.get('q') ?? '').trim()
        const items = library
          .filter(
            (item) =>
              item.status === 'done' &&
              ([...needle].length < minSearchLength ||
                matchesSearch([item.name, item.appId, item.version], needle)),
          )
          .sort(
            (a, b) =>
              a.name.localeCompare(b.name) ||
              a.version.localeCompare(b.version, undefined, { numeric: true }),
          )
        return json({ total: items.length, items, next: false, previous: false })
      }
      case 'PUT /table-settings/catalog':
      case 'PUT /table-settings/store':
      case 'PUT /table-settings/library':
      case 'PUT /table-settings/shares': {
        const resource = route.split('/').at(-1) as keyof State['tables']
        const value = body as State['tables'][typeof resource]['value']
        const tables = state.tables as unknown as Record<
          string,
          { value: unknown; revision: number }
        >
        tables[resource] = { value: { ...value }, revision: state.tables[resource].revision + 1 }
        save('table-settings.' + resource, value)
        return json(state.tables[resource])
      }
      case 'POST /catalog/selection':
      case 'POST /library/selection': {
        const value = body as Selection
        const isLibrary = route === '/library/selection'
        const items = matching<CatalogItem | LibraryItem>(
          isLibrary ? groupedLibrary() : catalog,
          value.filter?.query ?? '',
          !isLibrary && Boolean(value.filter?.delisted),
        ).filter((item) => value.filter || value.ids.includes(item.id))
        if (items.length > maxSelectionSize) return failure('selection_too_large', 400)
        if (isLibrary) {
          const libItems = items as LibraryItem[]
          return json({
            ids: libItems.map((item) => item.id),
            readyIds: libItems.filter((item) => item.status === 'done').map((item) => item.id),
            manageIds: libItems.filter((item) => item.canManage).map((item) => item.id),
            retryIds: libItems
              .filter(
                (item) => item.status === 'failed' && Number(item.appId) > 0 && item.canManage,
              )
              .map((item) => item.id),
            multiVersionIds: libItems
              .filter((item) => item.status === 'done' && item.versionCount > 1)
              .map((item) => item.id),
          })
        }
        return json({
          ids: (items as CatalogItem[]).map((item) => item.id),
        })
      }
      case 'POST /library/versions': {
        const value = body as LibraryVersionsRequest
        const ids = value?.ids ?? []
        if (!ids.length) return failure('invalid_selection', 400)
        if (ids.length > maxSelectionSize) return failure('selection_too_large', 400)
        const ready = library.filter((item) => item.status === 'done')
        const seen = new Set<string>()
        const groups: LibraryVersionGroup[] = []
        for (const id of ids) {
          const target = ready.find((item) => item.id === id)
          if (!target) return failure('not_found', 404)
          const key = groupKeyFor(target)
          if (seen.has(key)) continue
          seen.add(key)
          groups.push({
            id,
            productId: target.productId,
            name: target.name,
            icon: target.icon,
            versions: versionsForGroup(key),
          })
        }
        return json({ groups })
      }
      case 'POST /downloads': {
        if (!state.account) return failure('sign_in_required', 401)
        const value = body as DownloadRequest
        const { ids, filter } = value.selection
        const selected = matching(catalog, filter?.query ?? '', Boolean(filter?.delisted)).filter(
          (app) => filter || ids.includes(app.id),
        )
        const added: LibraryItem[] = []
        for (const app of selected) {
          const versions = versionsFor(apps.find((item) => item.id === app.id)!)
          const choice = value.versions?.find((choice) => choice.appId === app.id)
          const version = choice
            ? versions.find((item) => item.id === choice.versionId)
            : versions[0]
          if (!version) return failure('invalid_request', 400)
          if (
            library.some(
              (file) =>
                file.appId === app.id &&
                file.version === version.version &&
                ['done', 'queued', 'downloading', 'preparing'].includes(file.status),
            )
          )
            continue
          added.push({
            cursor: '',
            id: randomId(),
            appId: app.id,
            name: app.name,
            icon: app.icon,
            canManage: true,
            canRetry: false,
            source: 'appstore',
            sourceStore: '',
            bundle: `com.demo.app.${app.id}`,
            productId: '',
            bundleName: app.name,
            tags: [],
            status: 'queued',
            received: 0,
            total: app.size!,
            size: app.size!,
            speed: 0,
            error: '',
            version: version.version,
            minimumOs: version.minimumOs,
            releasedAt: version.releasedAt,
            versionCount: 1,
            createdAt: timestamp(),
          })
        }
        for (const file of added) enqueue(file)
        return empty(202)
      }
      case 'POST /downloads/retry': {
        if (!state.account) return failure('sign_in_required', 401)
        const selected = selectedLibrary(body as Selection).filter(
          (file) => file.status === 'failed' && Number(file.appId) > 0 && file.canManage,
        )
        if (!selected.length) return failure('action_unavailable', 409)
        for (const file of selected) {
          file.error = ''
          file.received = 0
          file.speed = 0
          library = library.filter((item) => item.id !== file.id)
          enqueue(file)
        }
        return empty(202)
      }
      case 'POST /library/delete': {
        const payload = body as LibraryDeleteRequest
        const removed = new Set(selectedLibrary(payload).map((file) => file.id))
        const conflictingShares = shares.filter((share) =>
          shareFiles.get(share.id)?.some((key) => removed.has(key)),
        )
        if (conflictingShares.length) {
          if (!payload.stopShares) return failure('shared_files', 409)
          const stopped = new Set(conflictingShares.map((share) => share.id))
          shares = shares.filter((share) => !stopped.has(share.id))
          for (const id of stopped) shareFiles.delete(id)
        }
        library = library.filter((file) => !removed.has(file.id))
        for (const key of removed) {
          transfers.delete(key)
          unboundIds.delete(key)
        }
        reschedule()
        return empty()
      }
      case 'POST /shares/selection': {
        const ids = matchingShares((body as Selection).filter?.query).map((share) => share.id)
        return ids.length > maxSelectionSize ? failure('selection_too_large', 400) : json({ ids })
      }
      case 'POST /shares/stop': {
        const ids = new Set((body as Selection).ids)
        shares = shares.filter((share) => !ids.has(share.id))
        for (const id of ids) shareFiles.delete(id)
        return empty()
      }
      case 'POST /shares/preflight': {
        const selected = selectedLibrary(body as Selection)
        if (!selected.length) return failure('invalid_selection', 400)
        if (selected.some((file) => file.status !== 'done'))
          return failure('action_unavailable', 409)
        const currentUserHex =
          drmKeys.find((item) => item.dsid === state.account?.id)?.userHex ??
          drmKeys[0]?.userHex ??
          '12345678'
        const preflight: SharePreflight = {
          items: selected.map((file) => {
            const isUnbound = unboundIds.has(file.id)
            return {
              id: file.id,
              name: file.name,
              icon: file.icon,
              productId: file.productId,
              bundleName: file.bundleName,
              canManage: file.canManage,
              fairPlay: isUnbound ? 'portable' : 'bound',
              sinfUserHex: isUnbound ? '' : currentUserHex,
              accountHint: isUnbound
                ? ''
                : `${state.account?.email ?? 'demo@example.com'}; 0x${currentUserHex}`,
              canUnbind: !isUnbound && drmKeys.length > 0,
              signature: 'ok',
              codeSignStatus: 'apple_app_store',
              codeSignIntegrity: 'valid',
              hasProvisioningProfile: false,
              profileType: '',
              profileDeviceCount: 0,
              profileExpired: false,
              certExpired: false,
            }
          }),
          keys: drmKeys.map((item) => ({
            ...item,
            current: Boolean(state.account && item.dsid === state.account.id),
          })),
          currentAccountUserHex: currentUserHex,
        }
        return json(preflight)
      }
      case 'POST /shares': {
        const req = body as ShareRequest
        const selected = req.filter
          ? matching(groupedLibrary(), req.filter.query ?? '')
          : selectedLibrary({ ids: req.ids, filter: null })
        if (!selected.length || selected.some((file) => file.status !== 'done'))
          return failure('action_unavailable', 409)
        const groupsSeen = new Set<string>()
        for (const file of selected) {
          const gk = groupKeyFor(file)
          if (groupsSeen.has(gk)) return failure('invalid_selection', 400)
          groupsSeen.add(gk)
        }
        const ids = selected.map((file) => file.id).sort()
        const targetKey =
          (req.targetDsid
            ? drmKeys.find((item) => item.dsid === req.targetDsid)
            : (drmKeys.find((item) => item.dsid === state.account?.id) ?? drmKeys[0])) ?? null
        const targetAccount = targetKey
          ? `${targetKey.label || targetKey.dsid}; 0x${targetKey.userHex}`
          : ''
        if (
          shares.some(
            (existing) =>
              existing.targetAccount === targetAccount &&
              JSON.stringify(shareFiles.get(existing.id) ?? []) === JSON.stringify(ids),
          )
        )
          return failure('sharing_duplicate', 409)
        if (shares.length >= 8) return failure('sharing_limit', 409)
        const key = randomId()
        const share: Share = {
          cursor: '',
          owner: state.account?.email ?? '',
          targetAccount,
          createdAt: timestamp(),
          id: key,
          name: selected[0].name,
          count: selected.length,
          icon: selected[0].icon,
          url: 'about:blank#' + key,
          qrUrl: 'about:blank#' + key,
          items: selected.map((file) => ({
            id: file.id,
            name: file.name,
            icon: file.icon,
            productId: file.productId,
            bundleName: file.bundleName,
            bundleIcon: file.icon,
            version: file.version,
            minimumOs: file.minimumOs,
            releasedAt: file.releasedAt,
          })),
        }
        shareFiles.set(key, ids)
        shares.push(share)
        return json(share, 201)
      }
      case 'POST /store/selection': {
        return json({ ids: selectDemoStoreBundleIds(body as Selection) })
      }
      case 'POST /store/refresh': {
        return json({
          id: 'hyperion-cs/appleseum-store',
          name: 'Appleseum Store',
          description: 'Community IPA archive',
          homepage: 'https://github.com/hyperion-cs/appleseum-store',
          releaseId: 'demo-release',
          syncedAt: timestamp(),
          draft: false,
          syncing: false,
          error: '',
          appCount: Math.min(8, apps.length),
        } satisfies StoreSourceInfo)
      }
      case 'POST /store/versions': {
        const value = body as StoreVersionsRequest
        const items = demoStoreCatalogItems()
        const catalogById = new Map(items.map((item) => [item.id, item]))
        const selected = apps
          .slice(0, 8)
          .map((app, index) => ({ app, entry: items[index]! }))
          .filter(
            ({ app, entry }) =>
              value.ids.includes(entry.id) || value.ids.includes(`com.demo.app.${app.id}`),
          )
        if (!selected.length) return failure('not_found', 404)
        return json({
          apps: selected.map(({ app, entry }) => {
            const bundleId = `com.demo.app.${app.id}`
            const isProduct = entry.productId !== ''
            return {
              id: entry.id,
              productId: entry.productId,
              bundleId,
              appId: app.id,
              name: app.name,
              artistName: entry.artistName || 'Demo Publisher',
              developerUrl: 'https://example.com/developer/demo',
              icon: catalogById.get(entry.id)?.icon ?? '',
              country: entry.country,
              categories: entry.categories,
              tags: entry.tags,
              aliases: [],
              downloads: demoStoreDownloads(entry.id),
              versions: app.versions.map(([ver, minOs], idx) => {
                const verBundleId = isProduct && idx % 2 === 1 ? `${bundleId}.mimic` : bundleId
                const verBundleName = isProduct && idx % 2 === 1 ? `${app.name} Lite` : app.name
                return {
                  bundleId: verBundleId,
                  bundleName: verBundleName,
                  developerName: entry.artistName || 'Demo Publisher',
                  developerUrl: 'https://example.com/developer/demo',
                  appId: app.id,
                  icon: entry.icon,
                  tags: [],
                  version: ver,
                  build: String(200 - idx),
                  minimumOs: minOs,
                  releasedAt: app.purchasedAt,
                  cdHash: `${app.id}-${ver}`,
                  sha256: '0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef',
                  filePath: `demo/${app.id}-${ver}.ipa`,
                  size: app.size ?? 10_000_000,
                  inLibrary: library.some(
                    (item) =>
                      item.appId === app.id && item.version === ver && item.status === 'done',
                  ),
                  latest: idx === 0,
                }
              }),
            }
          }),
        })
      }
      case 'POST /store/downloads': {
        const value = body as StoreDownloadRequest
        const itemIds = selectDemoStoreBundleIds(value.selection)
        if (!itemIds.length) return failure('not_found', 404)
        const catalogItems = demoStoreCatalogItems()
        const selected = apps
          .slice(0, 8)
          .map((app, index) => ({ app, entry: catalogItems[index]!, isProduct: index === 0 }))
          .filter(({ entry }) => itemIds.includes(entry.id))
        if (!selected.length) return failure('not_found', 404)
        const queued: LibraryItem[] = []
        for (const { app, entry, isProduct } of selected) {
          const baseBundleId = `com.demo.app.${app.id}`
          const picked = value.versions?.find(
            (v) =>
              v.itemId === entry.id ||
              v.bundleId === baseBundleId ||
              (isProduct && v.bundleId === `${baseBundleId}.mimic`),
          )
          let chosenVer = app.versions[0]!
          if (picked) {
            const matched = app.versions.find(([v], idx) => {
              const verBundleId =
                isProduct && idx % 2 === 1 ? `${baseBundleId}.mimic` : baseBundleId
              return (
                `${app.id}-${v}` === picked.cdHash &&
                (!picked.bundleId || picked.bundleId === verBundleId)
              )
            })
            if (!matched) return failure('invalid_request', 400)
            chosenVer = matched
          }
          const pickedIdx = Math.max(0, app.versions.indexOf(chosenVer))
          const verBundleId =
            isProduct && pickedIdx % 2 === 1 ? `${baseBundleId}.mimic` : baseBundleId
          const [ver, minOs] = chosenVer
          const duplicate = library.some(
            (item) =>
              item.appId === app.id &&
              item.version === ver &&
              (item.status === 'done' ||
                item.status === 'queued' ||
                item.status === 'downloading' ||
                item.status === 'preparing'),
          )
          if (duplicate) continue
          const fileSize = app.size ?? 10_000_000
          const libId = randomId()
          queued.push({
            cursor: '',
            id: libId,
            appId: app.id,
            name: app.name,
            icon: catalog.find((item) => item.id === app.id)?.icon ?? '',
            canManage: true,
            canRetry: false,
            source: 'store',
            sourceStore: 'hyperion-cs/appleseum-store',
            bundle: verBundleId,
            productId: entry.productId,
            bundleName: isProduct && pickedIdx % 2 === 1 ? `${app.name} Lite` : app.name,
            tags: entry.tags,
            status: 'queued',
            received: 0,
            total: fileSize,
            size: fileSize,
            speed: 0,
            error: '',
            version: ver,
            minimumOs: minOs,
            releasedAt: app.purchasedAt,
            versionCount: 1,
            createdAt: timestamp(),
          })
        }
        for (const item of queued) {
          storeDownloadedIds.add(item.id)
          enqueue(item)
        }
        return empty(202)
      }
      case 'POST /catalog/refresh': {
        refreshingAt = now()
        state.catalog.status = 'loading'
        state.catalog.progress = 0
        return empty(202)
      }
      case 'DELETE /catalog': {
        refreshingAt = null
        state.catalog.cached = false
        state.catalog.status = 'idle'
        update()
        return empty()
      }
      case 'GET /drm-keys': {
        return json({
          items: drmKeys.map((item) => ({
            ...item,
            current: Boolean(state.account && item.dsid === state.account.id),
          })),
        })
      }
      case 'POST /drm-keys/retry': {
        profile.drm = {
          status: 'ready',
          error: '',
          userHex: '12345678',
          keyIds: [5],
          updatedAt: timestamp(),
        }
        if (state.account && !drmKeys.some((item) => item.dsid === state.account!.id)) {
          drmKeys = [
            {
              dsid: state.account.id,
              label: state.account.email,
              userHex: '12345678',
              keyIds: [5],
              source: 'auto',
              current: true,
              updatedAt: timestamp(),
            },
            ...drmKeys,
          ]
        }
        return empty(202)
      }
      case 'POST /drm-keys/one-time-login': {
        const req = body as OneTimeDrmLoginRequest
        const email = (req?.email ?? '').trim()
        if (!email || !req?.password) return failure('invalid_credentials', 400)
        const summary: DrmKeySummary = {
          dsid: '9988776655',
          label: email,
          userHex: '22334455',
          keyIds: [1],
          source: 'one_time',
          current: Boolean(state.account && '9988776655' === state.account.id),
          updatedAt: timestamp(),
        }
        drmKeys = [summary, ...drmKeys.filter((item) => item.dsid !== summary.dsid)]
        return json(summary)
      }
      case 'POST /drm-keys/import': {
        const req = body as DrmKeyImportRequest
        const raw = (req?.data ?? '').trim()
        let doc: {
          v?: number
          dsid?: string
          user?: string
          keys?: Array<{ id: number }>
          label?: string
        }
        try {
          doc = JSON.parse(raw.startsWith('{') ? raw : atob(raw))
        } catch {
          return failure('invalid_drm_key', 400)
        }
        if (doc.v !== 1 || !doc.dsid || !doc.user || !doc.keys?.length)
          return failure('invalid_drm_key', 400)
        const summary: DrmKeySummary = {
          dsid: doc.dsid,
          label: req.label?.trim() || doc.label || '',
          userHex: doc.user.replace(/^0x/i, '').toLowerCase(),
          keyIds: doc.keys.map((item) => Number(item.id)),
          source: 'imported',
          current: Boolean(state.account && doc.dsid === state.account.id),
          updatedAt: timestamp(),
        }
        drmKeys = [summary, ...drmKeys.filter((item) => item.dsid !== summary.dsid)]
        return json(summary)
      }
      case 'POST /logout': {
        state.account = null
        return empty()
      }
      case 'POST /login': {
        const value = body as { email?: string; password?: string; remember?: boolean }
        if (!value?.email || !value.password) return failure('invalid_credentials', 400)
        state.account = account
        account!.signedInAt = timestamp()
        profile.passwordSaved = Boolean(value.remember)
        return json(account)
      }
      case 'PUT /admin/device': {
        const value = body as DeviceSettings
        if (
          !value ||
          !deviceModels.some((model) => model.id === value.model) ||
          !macOsVersions.some((os) => os.version === value.osVersion)
        )
          return failure('invalid_device_settings', 400)
        applyDevice(value)
        return json(device)
      }
      case 'POST /admin/device/reset': {
        device.settings = { ...defaultDeviceSettings }
        newIdentity()
        return json(device)
      }
    }
    if (method === 'POST' && /^\/catalog\/[^/]+\/versions$/.test(route)) {
      const app = apps.find((item) => item.id === route.split('/')[2])
      if (!app) return failure('invalid_request', 400)
      const value = body as VersionPageRequest
      const versions = versionsFor(app)
      return json({
        name: app.name,
        revision: 'demo',
        ...page(
          versions,
          new URLSearchParams({
            cursor: value?.cursor ?? '',
            move: value?.move ?? '',
            direction: 'asc',
            limit: String(value?.limit ?? defVersionPageSize),
          }),
        ),
      })
    }
    if (method === 'POST' && /^\/downloads\/[^/]+\/cancel$/.test(route)) {
      const transfer = transfers.get(route.split('/')[2])
      if (!transfer) return failure('not_found', 404)
      Object.assign(transfer.file, { status: 'canceled', speed: 0 })
      transfers.delete(transfer.file.id)
      reschedule()
      return empty()
    }
    if (method === 'POST' && /^\/drm-keys\/[^/]+\/export$/.test(route!)) {
      const dsid = route!.split('/')[2]!
      const entry = drmKeys.find((item) => item.dsid === dsid)
      if (!entry) return failure('not_found', 404)
      const payload = {
        v: 1,
        dsid: entry.dsid,
        user: entry.userHex,
        keys: entry.keyIds.map((id) => ({ id, key: '00112233445566778899aabbccddeeff' })),
        ...(entry.label ? { label: entry.label } : {}),
      }
      return json({
        token: btoa(JSON.stringify(payload)),
        json: JSON.stringify(payload, null, 2) + '\n',
        filename: `appleseum-drm-key-${entry.dsid}.json`,
      } satisfies DrmKeyExport)
    }
    if (method === 'DELETE' && /^\/drm-keys\/[^/]+$/.test(route!)) {
      const dsid = route!.split('/')[2]!
      const prev = drmKeys.length
      drmKeys = drmKeys.filter((item) => item.dsid !== dsid)
      return drmKeys.length === prev ? failure('not_found', 404) : empty()
    }
    function demoPackageDetails(item: LibraryItem, isUnbound: boolean): PackageDetails {
      const currentKey = drmKeys.find((k) => k.dsid === state.account?.id) ?? drmKeys[0] ?? null
      const userHex = currentKey?.userHex ?? '12345678'
      const fromStore = storeDownloadedIds.has(item.id)
      const storeEntry = fromStore
        ? demoStoreCatalogItems().find(
            (entry) =>
              (item.productId && entry.productId === item.productId) ||
              entry.bundleId === item.bundle ||
              item.bundle.startsWith(entry.bundleId + '.'),
          )
        : undefined
      return {
        id: item.id,
        appId: item.appId,
        name: item.name,
        customName: '',
        bundle: item.bundle || 'com.example.demo',
        developer: storeEntry?.artistName || 'Demo Developer',
        developerUrl: fromStore ? 'https://example.com/developer/demo' : '',
        description: {},
        source: fromStore ? ('store' as const) : ('appstore' as const),
        sourceStore: fromStore ? 'hyperion-cs/appleseum-store' : '',
        productId: item.productId,
        productName: item.productId ? item.name : '',
        productIcon: item.productId ? item.icon : '',
        country: storeEntry?.country ?? '',
        categories: storeEntry?.categories ?? [],
        tags: item.tags,
        bundleTags: fromStore && item.productId ? [demoStoreTag] : [],
        version: item.version,
        minimumOs: item.minimumOs,
        releasedAt: item.releasedAt || '2026-10-01T12:00:00Z',
        size: item.size,
        createdAt: item.createdAt,
        canManage: item.canManage,
        canRename: false,
        versions: versionsForGroup(groupKeyFor(item)),
        codeSign: {
          status: 'apple_app_store',
          integrity: 'valid',
          signature: 'ok',
          signer: 'Apple iPhone OS Application Signing',
          issuer: 'Apple iPhone Certification Authority',
          teamId: 'TEAM123456',
          identifier: 'com.example.demo',
          hasCodeResources: true,
          hasProvisioningProfile: false,
          profileType: '',
          profileDeviceCount: 0,
          profileExpiresAt: '',
          profileExpired: false,
          certExpiresAt: '',
          certExpired: false,
          hasPreEncryptHashes: true,
        },
        fairPlay: isUnbound
          ? {
              encrypted: true,
              sinf: 'absent',
              recipe: 'ready',
              canUnbind: false,
              canBindCurrentAccount: drmKeys.some((k) => k.dsid === state.account?.id),
              canBindAnyAccount: drmKeys.length > 0,
              metadata: 'catalog',
              privacy: 'clean',
              accountHint: '',
              portableManifest: 'valid',
              portableRecipeCount: 1,
              portableVerify: 'verified',
              manifestSinfPaths: [],
              manifestReplicationCount: 0,
            }
          : {
              encrypted: true,
              sinf: 'bound',
              recipe: 'absent',
              canUnbind: drmKeys.length > 0,
              canBindCurrentAccount: drmKeys.some((k) => k.dsid === state.account?.id),
              canBindAnyAccount: drmKeys.length > 0,
              metadata: 'catalog',
              privacy: 'sinf_traces',
              accountHint: `${state.account?.email ?? 'demo@example.com'}; 0x${userHex}`,
              portableManifest: 'absent',
              portableRecipeCount: 0,
              portableVerify: '',
              manifestSinfPaths: [],
              manifestReplicationCount: 0,
            },
        sinfs: isUnbound
          ? []
          : [
              {
                path: `Payload/${item.name}.app/SC_Info/${item.name}.sinf`,
                size: 1_032,
                format: 'apph',
                scheme: 'itun',
                userHex,
                keyId: currentKey?.keyIds[0] ?? 5,
                ivivHex: '00112233445566778899aabbccddeeff',
                name: state.account?.email ?? 'demo@example.com',
                righ: [],
                privSize: 440,
                privSha256: '0123456789abcdef',
                signSize: 128,
                signZero: false,
                signSha256: 'fedcba9876543210',
                synthetic: false,
                itemMatch: true,
                vendorMatch: true,
                keyMatched: drmKeys.length > 0,
                privVerified: drmKeys.length > 0 ? true : null,
                machoVerify: drmKeys.length > 0 ? 'verified' : '',
                userCurrent: drmKeys.some((k) => k.dsid === state.account?.id),
                userInKeyring: drmKeys.length > 0,
                userLabel: state.account?.email ?? drmKeys[0]?.label ?? '',
              },
            ],
      }
    }
    if (method === 'POST' && route!.startsWith('/library/unbind/')) {
      const id = route!.split('/').at(-1)!
      const item = library.find((file) => file.id === id)
      if (!item) return failure('not_found', 404)
      unboundIds.add(item.id)
      return json(demoPackageDetails(item, true))
    }
    if (method === 'GET' && route!.startsWith('/library/details/')) {
      const id = route!.split('/').at(-1)!
      const item = library.find((file) => file.id === id)
      if (!item) return failure('not_found', 404)
      return json(demoPackageDetails(item, unboundIds.has(item.id)))
    }
    if (method === 'GET' && route.startsWith('/shares/')) {
      const share = shares.find((share) => share.id === route.split('/')[2])
      if (share && /^\/shares\/[^/]+\/progress\/[a-z0-9]{7}$/.test(route))
        return json({ stage: 'waiting', percent: 0, skipped: 0 } satisfies InstallationProgress)
      return share ? json(share) : failure('not_found', 404)
    }
    return failure('operation_unavailable', 403)
  }

  async function upload(
    file: File,
    key: string,
    progress: (value: UploadProgress) => void,
    signal: AbortSignal,
  ) {
    if (signal.aborted) throw new DOMException('Upload canceled', 'AbortError')
    const name = file.name.replace(/\.ipa$/i, '')
    const row: LibraryItem = {
      cursor: '',
      id: key,
      appId: String(9_000_000_000 + file.size),
      name,
      icon: catalog[0].icon,
      canManage: true,
      canRetry: false,
      source: 'import',
      sourceStore: '',
      bundle: 'com.example.import',
      productId: '',
      bundleName: name,
      tags: [],
      status: 'downloading',
      received: 0,
      total: file.size,
      size: file.size,
      speed: downloadSpeed,
      error: '',
      version: '1.0',
      minimumOs: '15.0',
      releasedAt: timestamp(),
      versionCount: 1,
      createdAt: timestamp(),
    }
    enqueue(row)
    while (transfers.has(key)) {
      if (signal.aborted) {
        transfers.delete(key)
        row.status = 'canceled'
        row.speed = 0
        reschedule()
        throw new DOMException('Upload canceled', 'AbortError')
      }
      update()
      progress({
        received: row.received,
        total: row.total,
        speed: row.speed,
        status: row.status === 'preparing' || row.status === 'done' ? 'preparing' : 'downloading',
      })
      if (transfers.has(key)) await new Promise((resolve) => setTimeout(resolve, 100))
    }
    if (signal.aborted || row.status === 'canceled')
      throw new DOMException('Upload canceled', 'AbortError')
  }

  update()
  return { request, upload }
}
