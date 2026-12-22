import './httpEnvironment.ts'
import { test, type TestContext } from 'node:test'
import assert from 'node:assert/strict'
import { setImmediate } from 'node:timers/promises'
import { effectScope, ref } from 'vue'
import { useStoreCatalog } from '../src/composables/useStoreCatalog.ts'
import { readStoreFilters } from '../src/composables/storeFilterStorage.ts'
import type { State, StoreSourceInfo } from '../src/api/types.ts'

const defStoreId = 'hyperion-cs/appleseum-store'

function storeInfo(overrides: Partial<StoreSourceInfo> = {}): StoreSourceInfo {
  return {
    id: defStoreId,
    name: 'Appleseum Store',
    description: '',
    homepage: '',
    releaseId: '',
    syncedAt: '',
    syncing: false,
    error: '',
    appCount: 0,
    ...overrides,
  }
}

function storeCatalog(t: TestContext) {
  const requests: Array<{ path: string; finish: (body: unknown) => void }> = []
  t.mock.method(globalThis, 'fetch', (path: string) => {
    const entry = {
      path,
      finish: (_body: unknown) => {},
    }
    requests.push(entry)
    return new Promise<Response>((resolve) => {
      entry.finish = (body) => resolve(Response.json(body))
    })
  })
  const priorWindow = Object.getOwnPropertyDescriptor(globalThis, 'window')
  const priorStorage = Object.getOwnPropertyDescriptor(globalThis, 'localStorage')
  Object.defineProperty(globalThis, 'window', {
    configurable: true,
    value: { matchMedia: () => ({ matches: false }) },
  })
  Object.defineProperty(globalThis, 'localStorage', {
    configurable: true,
    value: { getItem: () => null, setItem: () => {} },
  })
  t.after(() => {
    for (const [key, prior] of [
      ['window', priorWindow],
      ['localStorage', priorStorage],
    ] as const) {
      if (prior) Object.defineProperty(globalThis, key, prior)
      else Reflect.deleteProperty(globalThis, key)
    }
  })

  const state = ref({
    tables: {},
    downloadsActive: false,
    mode: { public: false, sharedLibrary: false, service: false },
    catalog: { status: 'ready' },
  } as State)
  const context = { state, error: ref(''), active: ref(true) }
  const scope = effectScope()
  t.after(() => scope.stop())
  const store = scope.run(() => useStoreCatalog(context))!
  return { context, requests, store }
}

function nextPending(
  requests: Array<{ path: string; finish: (body: unknown) => void }>,
  prefix: string,
) {
  const index = requests.findIndex((item) => item.path.startsWith(prefix))
  assert.notEqual(index, -1, `expected pending request starting with ${prefix}`)
  return requests.splice(index, 1)[0]!
}

const catalogPage = (id: string) => ({
  total: 1,
  items: [{ id, bundleId: id, name: id, cursor: id, tags: [] }],
  next: false,
  previous: false,
})

test('initial catalog completion clears syncing flag without waiting for page reload', async (t) => {
  t.mock.timers.enable({ apis: ['setTimeout'] })
  const { requests, store } = storeCatalog(t)

  const initialCatalog = nextPending(requests, '/api/store/catalog')
  const initialStores = nextPending(requests, '/api/store/stores')

  initialStores.finish({
    stores: [storeInfo({ syncing: true })],
    defStore: defStoreId,
  })
  await setImmediate()
  assert.equal(store.selectedStore.value?.syncing, true)

  initialCatalog.finish(catalogPage('app.one'))
  await setImmediate()

  const refreshedStores = nextPending(requests, '/api/store/stores')
  refreshedStores.finish({
    stores: [
      storeInfo({
        releaseId: '2026-12-05-001',
        syncedAt: '2026-12-05T20:00:00Z',
        syncing: false,
        appCount: 1,
      }),
    ],
    defStore: defStoreId,
  })
  await setImmediate()

  assert.equal(store.selectedStore.value?.syncing, false)
  assert.equal(store.rows.value.length, 1)
  assert.equal(requests.length, 0)
})

test('background sync polls store status and reloads catalog when finished', async (t) => {
  t.mock.timers.enable({ apis: ['setTimeout'] })
  const { requests, store } = storeCatalog(t)

  const initialCatalog = nextPending(requests, '/api/store/catalog')
  const initialStores = nextPending(requests, '/api/store/stores')

  initialStores.finish({
    stores: [
      storeInfo({
        releaseId: '2026-12-04-001',
        syncedAt: '2026-12-04T20:00:00Z',
        syncing: true,
        appCount: 1,
      }),
    ],
    defStore: defStoreId,
  })
  initialCatalog.finish(catalogPage('app.old'))
  await setImmediate()

  const postLoadStores = nextPending(requests, '/api/store/stores')
  postLoadStores.finish({
    stores: [
      storeInfo({
        releaseId: '2026-12-04-001',
        syncedAt: '2026-12-04T20:00:00Z',
        syncing: true,
        appCount: 1,
      }),
    ],
    defStore: defStoreId,
  })
  await setImmediate()
  assert.equal(store.selectedStore.value?.syncing, true)

  t.mock.timers.tick(1_000)
  await setImmediate()

  const polledStores = nextPending(requests, '/api/store/stores')
  polledStores.finish({
    stores: [
      storeInfo({
        releaseId: '2026-12-05-001',
        syncedAt: '2026-12-05T20:00:00Z',
        syncing: false,
        appCount: 1,
      }),
    ],
    defStore: defStoreId,
  })
  await setImmediate()

  assert.equal(store.selectedStore.value?.syncing, false)
  const reloadedCatalog = nextPending(requests, '/api/store/catalog')
  reloadedCatalog.finish(catalogPage('app.new'))
  await setImmediate()

  assert.equal(store.rows.value[0]?.id, 'app.new')
})

test('deactivating the store tab stops sync polling and ignores late responses', async (t) => {
  t.mock.timers.enable({ apis: ['setTimeout'] })
  const { context, requests, store } = storeCatalog(t)

  const initialCatalog = nextPending(requests, '/api/store/catalog')
  const initialStores = nextPending(requests, '/api/store/stores')

  initialStores.finish({
    stores: [storeInfo({ syncing: true })],
    defStore: defStoreId,
  })
  await setImmediate()

  context.active.value = false
  await setImmediate()

  initialCatalog.finish(catalogPage('app.one'))
  await setImmediate()
  t.mock.timers.tick(5_000)
  await setImmediate()

  assert.equal(store.selectedStore.value?.syncing, true)
  assert.equal(requests.length, 0)
})

test('store catalog ignores persisted server table sort and persists/prunes localStorage filters', async (t) => {
  const savedFilters = new Map<string, string>()
  const requests: Array<{ path: string; finish: (body: unknown) => void }> = []
  t.mock.method(globalThis, 'fetch', (path: string) => {
    const entry = { path, finish: (_body: unknown) => {} }
    requests.push(entry)
    return new Promise<Response>((resolve) => {
      entry.finish = (body) => resolve(Response.json(body))
    })
  })
  const priorWindow = Object.getOwnPropertyDescriptor(globalThis, 'window')
  const priorStorage = Object.getOwnPropertyDescriptor(globalThis, 'localStorage')
  savedFilters.set(
    `appleseum.storeFilters.${defStoreId}`,
    JSON.stringify({
      countries: ['ru', 'none', 'zz', 'bad-country'],
      categories: ['cat1', 'bad category!'],
      tags: ['00000000-0000-4000-8000-000000000099', 'not-a-uuid'],
    }),
  )
  savedFilters.set(
    'appleseum.storeFilters',
    JSON.stringify({ countries: ['us'], categories: [], tags: [] }),
  )
  Object.defineProperty(globalThis, 'window', {
    configurable: true,
    value: { matchMedia: () => ({ matches: false }) },
  })
  Object.defineProperty(globalThis, 'localStorage', {
    configurable: true,
    value: {
      getItem: (k: string) => savedFilters.get(k) ?? null,
      setItem: (k: string, v: string) => {
        savedFilters.set(k, v)
      },
      removeItem: (k: string) => {
        savedFilters.delete(k)
      },
    },
  })
  t.after(() => {
    for (const [key, prior] of [
      ['window', priorWindow],
      ['localStorage', priorStorage],
    ] as const) {
      if (prior) Object.defineProperty(globalThis, key, prior)
      else Reflect.deleteProperty(globalThis, key)
    }
  })

  assert.deepEqual(readStoreFilters(defStoreId), {
    countries: ['ru', 'none', 'zz'],
    categories: ['cat1'],
    tags: ['00000000-0000-4000-8000-000000000099'],
  })
  assert.deepEqual(readStoreFilters('other/store'), {
    countries: [],
    categories: [],
    tags: [],
  })

  // Server table settings say size/desc, but StoreCatalog always opens on name/asc.
  const state = ref({
    tables: { store: { value: { sort: 'size', direction: 'desc' }, revision: 2 } },
    downloadsActive: false,
    mode: { public: false, sharedLibrary: false, service: false },
    catalog: { status: 'ready' },
  } as State)
  const scope = effectScope()
  t.after(() => scope.stop())
  const store = scope.run(() => useStoreCatalog({ state, error: ref(''), active: ref(true) }))!

  assert.equal(store.sort.value, 'popularity')
  assert.equal(store.direction.value, 'asc')

  const firstCat = nextPending(requests, '/api/store/catalog')
  assert.ok(firstCat.path.includes('sort=popularity&direction=asc'))
  assert.ok(firstCat.path.includes('countries=ru%2Cnone%2Czz'))
  const firstStores = nextPending(requests, '/api/store/stores')
  firstStores.finish({ stores: [storeInfo()], defStore: defStoreId })

  // Respond with facets lacking 'zz' country, 'none', and the stale tag UUID -> auto-prunes and reloads.
  firstCat.finish({
    total: 1,
    items: [],
    next: false,
    previous: false,
    facets: {
      countries: ['ru'],
      countryCounts: { ru: 1 },
      hasNoCountry: false,
      categories: [{ id: 'cat1', name: 'Cat 1' }],
      tags: [
        { id: '00000000-0000-4000-8000-000000000001', name: 'Tag 1', color: 'blue', weight: 1 },
      ],
    },
  })
  await setImmediate()

  assert.deepEqual(store.filters.value, { countries: ['ru'], categories: ['cat1'], tags: [] })
  const prunedReload = nextPending(requests, '/api/store/catalog')
  assert.ok(prunedReload.path.includes('countries=ru&categories=cat1'))
  assert.ok(!prunedReload.path.includes('tags='))
  prunedReload.finish({ total: 0, items: [], next: false, previous: false })
  await setImmediate()

  // Changing sort does NOT emit PUT /table-settings/store.
  store.changeSort('releasedAt')
  assert.equal(store.direction.value, 'desc')
  assert.equal(
    requests.some((r) => r.path.includes('table-settings')),
    false,
  )
})

function setupStoreEnv(
  t: TestContext,
  options: { storeAdmin?: boolean; initialStorage?: Record<string, string> } = {},
) {
  const storage = new Map<string, string>(Object.entries(options.initialStorage ?? {}))
  const requests: Array<{ path: string; finish: (body: unknown) => void }> = []
  t.mock.method(globalThis, 'fetch', (path: string) => {
    const entry = { path, finish: (_body: unknown) => {} }
    requests.push(entry)
    return new Promise<Response>((resolve) => {
      entry.finish = (body) => resolve(Response.json(body))
    })
  })
  const priorWindow = Object.getOwnPropertyDescriptor(globalThis, 'window')
  const priorStorage = Object.getOwnPropertyDescriptor(globalThis, 'localStorage')
  Object.defineProperty(globalThis, 'window', {
    configurable: true,
    value: { matchMedia: () => ({ matches: false }) },
  })
  Object.defineProperty(globalThis, 'localStorage', {
    configurable: true,
    value: {
      getItem: (k: string) => storage.get(k) ?? null,
      setItem: (k: string, v: string) => {
        storage.set(k, v)
      },
      removeItem: (k: string) => {
        storage.delete(k)
      },
    },
  })
  t.after(() => {
    for (const [key, prior] of [
      ['window', priorWindow],
      ['localStorage', priorStorage],
    ] as const) {
      if (prior) Object.defineProperty(globalThis, key, prior)
      else Reflect.deleteProperty(globalThis, key)
    }
  })

  const state = ref({
    tables: {},
    downloadsActive: false,
    mode: {
      public: false,
      sharedLibrary: false,
      service: false,
      storeAdmin: Boolean(options.storeAdmin),
    },
    catalog: { status: 'ready' },
  } as State)
  const error = ref('')
  const scope = effectScope()
  t.after(() => scope.stop())
  const store = scope.run(() => useStoreCatalog({ state, error, active: ref(true) }))!
  return { storage, requests, store, error }
}

test('store catalog persists selected source including admin draft when storeAdmin is enabled', async (t) => {
  const first = setupStoreEnv(t, { storeAdmin: true })
  const catReq = nextPending(first.requests, '/api/store/catalog')
  const storesReq = nextPending(first.requests, '/api/store/stores')
  storesReq.finish({
    stores: [storeInfo(), storeInfo({ id: 'local/draft', name: 'Draft', draft: true })],
    defStore: defStoreId,
  })
  catReq.finish(catalogPage('app.one'))
  await setImmediate()

  first.store.storeId.value = 'local/draft'
  assert.equal(first.storage.get('appleseum.storeSource'), 'local/draft')
  await setImmediate()
  const draftCat = nextPending(first.requests, '/api/store/catalog')
  assert.ok(draftCat.path.includes('store=local%2Fdraft'))
  draftCat.finish(catalogPage('draft.one'))
  await setImmediate()

  // Re-mounting with storeAdmin restores local/draft immediately.
  const second = setupStoreEnv(t, {
    storeAdmin: true,
    initialStorage: { 'appleseum.storeSource': 'local/draft' },
  })
  assert.equal(second.store.storeId.value, 'local/draft')
  const restoredCat = nextPending(second.requests, '/api/store/catalog')
  assert.ok(restoredCat.path.includes('store=local%2Fdraft'))
  restoredCat.finish(catalogPage('draft.one'))
  nextPending(second.requests, '/api/store/stores').finish({
    stores: [storeInfo(), storeInfo({ id: 'local/draft', name: 'Draft', draft: true })],
    defStore: defStoreId,
  })
  await setImmediate()
  assert.equal(second.store.storeId.value, 'local/draft')
})

test('store catalog ignores saved local/draft without storeAdmin and keeps saved preference', async (t) => {
  const { storage, requests, store } = setupStoreEnv(t, {
    storeAdmin: false,
    initialStorage: { 'appleseum.storeSource': 'local/draft' },
  })
  assert.equal(store.storeId.value, defStoreId)
  assert.equal(storage.get('appleseum.storeSource'), 'local/draft')

  const catReq = nextPending(requests, '/api/store/catalog')
  assert.ok(catReq.path.includes(`store=${encodeURIComponent(defStoreId)}`))
  catReq.finish(catalogPage('app.one'))
  nextPending(requests, '/api/store/stores').finish({
    stores: [storeInfo()],
    defStore: defStoreId,
  })
  await setImmediate()
  assert.equal(storage.get('appleseum.storeSource'), 'local/draft')
})

test('store catalog falls back to defStore and clears error when saved source is unavailable', async (t) => {
  const { storage, requests, store, error } = setupStoreEnv(t, {
    storeAdmin: true,
    initialStorage: { 'appleseum.storeSource': 'other/unavailable' },
  })
  assert.equal(store.storeId.value, 'other/unavailable')

  const badCat = nextPending(requests, '/api/store/catalog')
  assert.ok(badCat.path.includes('store=other%2Funavailable'))
  const storesReq = nextPending(requests, '/api/store/stores')

  error.value = 'store_unavailable'
  badCat.finish(catalogPage('empty'))
  storesReq.finish({
    stores: [storeInfo({ id: 'extra/repo' }), storeInfo({ id: defStoreId })],
    defStore: defStoreId,
  })
  await setImmediate()

  assert.equal(store.storeId.value, defStoreId)
  assert.equal(error.value, '')
  assert.equal(storage.get('appleseum.storeSource'), defStoreId)
  const fallbackCat = nextPending(requests, '/api/store/catalog')
  assert.ok(fallbackCat.path.includes(`store=${encodeURIComponent(defStoreId)}`))
  fallbackCat.finish(catalogPage('app.one'))
  await setImmediate()
  store.clearFilters()
  assert.equal(storage.has('appleseum.storeFilters'), false)
})

test('store catalog defaults to relevance sort during search, allows manual override, and restores prior sort when cleared', async (t) => {
  t.mock.timers.enable({ apis: ['setTimeout'] })
  const { requests, store } = storeCatalog(t)

  nextPending(requests, '/api/store/catalog').finish(catalogPage('app.one'))
  nextPending(requests, '/api/store/stores').finish({
    stores: [storeInfo({ syncing: false })],
    defStore: defStoreId,
  })
  await setImmediate()
  assert.equal(store.sort.value, 'popularity')

  // Entering search activates hidden relevance sort, and clearing restores popularity.
  store.query.value = 'vk'
  t.mock.timers.tick(300)
  const searchReq = nextPending(requests, '/api/store/catalog')
  assert.ok(searchReq.path.includes('sort=relevance'))
  assert.ok(searchReq.path.includes('direction=asc'))
  searchReq.finish(catalogPage('app.vk'))
  await setImmediate()

  store.query.value = ''
  t.mock.timers.tick(300)
  const restoredReq = nextPending(requests, '/api/store/catalog')
  assert.ok(restoredReq.path.includes('sort=popularity'))
  restoredReq.finish(catalogPage('app.one'))
  await setImmediate()

  store.query.value = 'vk'
  t.mock.timers.tick(300)
  nextPending(requests, '/api/store/catalog').finish(catalogPage('app.vk'))
  await setImmediate()

  // Manual column sort overrides relevance while searching.
  store.changeSort('size')
  const manualReq = nextPending(requests, '/api/store/catalog')
  assert.ok(manualReq.path.includes('sort=size'))
  assert.ok(manualReq.path.includes('q=vk'))
  manualReq.finish(catalogPage('app.vk'))
  await setImmediate()

  // Updating search to a new non-empty query resets back to relevance.
  store.query.value = 'sber'
  t.mock.timers.tick(300)
  const nextSearchReq = nextPending(requests, '/api/store/catalog')
  assert.ok(nextSearchReq.path.includes('sort=relevance'))
  nextSearchReq.finish(catalogPage('app.sber'))
  await setImmediate()

  // Clearing search restores the prior manual sort.
  store.query.value = ''
  t.mock.timers.tick(300)
  const clearedReq = nextPending(requests, '/api/store/catalog')
  assert.ok(clearedReq.path.includes('sort=size'))
  assert.ok(!clearedReq.path.includes('q='))
  clearedReq.finish(catalogPage('app.one'))
})

test('store catalog persists showPublished in localStorage and resets publishedAt sort when disabled', async (t) => {
  t.mock.timers.enable({ apis: ['setTimeout'] })
  const first = setupStoreEnv(t)
  nextPending(first.requests, '/api/store/catalog').finish(catalogPage('app.one'))
  nextPending(first.requests, '/api/store/stores').finish({
    stores: [storeInfo()],
    defStore: defStoreId,
  })
  await setImmediate()

  assert.equal(first.store.showPublished.value, false)
  first.store.showPublished.value = true
  assert.equal(first.storage.get('appleseum.storeShowPublished'), '1')

  // Sort by publishedAt (defaults to desc, newest first), toggle to asc, then disable showPublished -> resets sort back to popularity.
  first.store.changeSort('publishedAt')
  assert.equal(first.store.direction.value, 'desc')
  const sortedReq = nextPending(first.requests, '/api/store/catalog')
  assert.ok(sortedReq.path.includes('sort=publishedAt'))
  assert.ok(sortedReq.path.includes('direction=desc'))
  sortedReq.finish(catalogPage('app.one'))
  await setImmediate()

  first.store.changeSort('publishedAt')
  assert.equal(first.store.direction.value, 'asc')
  const toggledReq = nextPending(first.requests, '/api/store/catalog')
  assert.ok(toggledReq.path.includes('sort=publishedAt'))
  assert.ok(toggledReq.path.includes('direction=asc'))
  toggledReq.finish(catalogPage('app.one'))
  await setImmediate()

  first.store.showPublished.value = false
  assert.equal(first.storage.has('appleseum.storeShowPublished'), false)
  assert.equal(first.store.sort.value, 'popularity')
  const resetReq = nextPending(first.requests, '/api/store/catalog')
  assert.ok(resetReq.path.includes('sort=popularity'))
  resetReq.finish(catalogPage('app.one'))
  await setImmediate()

  // Stashed publishedAt sort behind search relevance also resets to popularity when disabled.
  first.store.showPublished.value = true
  first.store.changeSort('publishedAt')
  nextPending(first.requests, '/api/store/catalog').finish(catalogPage('app.one'))
  await setImmediate()

  first.store.query.value = 'vk'
  t.mock.timers.tick(300)
  nextPending(first.requests, '/api/store/catalog').finish(catalogPage('app.vk'))
  await setImmediate()
  assert.equal(first.store.sort.value, 'relevance')

  first.store.showPublished.value = false
  first.store.query.value = ''
  t.mock.timers.tick(300)
  const afterSearchReq = nextPending(first.requests, '/api/store/catalog')
  assert.ok(afterSearchReq.path.includes('sort=popularity'))
  afterSearchReq.finish(catalogPage('app.one'))
  await setImmediate()

  // Non-publishedAt sort (e.g. name) is preserved when toggling showPublished off.
  first.store.showPublished.value = true
  first.store.changeSort('name')
  nextPending(first.requests, '/api/store/catalog').finish(catalogPage('app.one'))
  await setImmediate()
  first.store.showPublished.value = false
  assert.equal(first.store.sort.value, 'name')

  // Re-mounting restores saved showPublished=true.
  const second = setupStoreEnv(t, {
    initialStorage: { 'appleseum.storeShowPublished': '1' },
  })
  assert.equal(second.store.showPublished.value, true)
  nextPending(second.requests, '/api/store/catalog').finish(catalogPage('app.one'))
  nextPending(second.requests, '/api/store/stores').finish({
    stores: [storeInfo()],
    defStore: defStoreId,
  })
  await setImmediate()
})
