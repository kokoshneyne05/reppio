import { computed, onScopeDispose, ref, watch } from 'vue'
import { useTimeoutFn } from '@vueuse/core'
import { apiErrorCode } from '../api/errors.ts'
import { api } from '../api/http.ts'
import type {
  StoreCatalogPage,
  StoreFacets,
  StoreListResult,
  StoreSourceInfo,
} from '../api/types.ts'
import { useAlive, useLatest } from './lifetime.ts'
import {
  emptyStoreFilters,
  normalizeStoreFilters,
  readStoreFilters,
  writeStoreFilters,
  type StoreFilters,
} from './storeFilterStorage.ts'
import { readStoreShowPublished, writeStoreShowPublished } from './storePublishedStorage.ts'
import { adminDraftStoreId, readStoreSource, writeStoreSource } from './storeSourceStorage.ts'
import { useAppList, type ListContext } from './useAppList.ts'

const defaultStoreId = 'hyperion-cs/appleseum-store'
const syncPollMs = 1_000

const emptyFacets: StoreFacets = {
  countries: [],
  countryCounts: {},
  hasNoCountry: false,
  categories: [],
  tags: [],
}

// Storefront backed by GitHub Releases index caches and optional local admin draft preview.
export function useStoreCatalog(context: ListContext) {
  const { state, active, error } = context
  const alive = useAlive()
  const latestStores = useLatest()

  const stores = ref<StoreSourceInfo[]>([])
  const defStore = ref(defaultStoreId)
  const savedStoreId = readStoreSource()
  const initialStoreId =
    savedStoreId === adminDraftStoreId && !state.value.mode.storeAdmin
      ? defaultStoreId
      : savedStoreId || defaultStoreId
  const rawStoreId = ref(initialStoreId)
  const storeId = computed({
    get: () => rawStoreId.value,
    set(next: string) {
      if (!next || next === rawStoreId.value) return
      rawStoreId.value = next
      writeStoreSource(next)
    },
  })
  const filters = ref<StoreFilters>(readStoreFilters(initialStoreId))

  const selectedStore = computed(
    () => stores.value.find((item) => item.id === rawStoreId.value) ?? null,
  )

  const { start: pollSyncLater, stop: stopSyncPoll } = useTimeoutFn(
    () => void loadStores(),
    syncPollMs,
    { immediate: false },
  )

  const filterKey = () => `${rawStoreId.value}:${JSON.stringify(filters.value)}`

  const list = useAppList<StoreCatalogPage>('store', context, {
    persistSettings: false,
    searchDefaultSort: 'relevance',
    filterKey,
    selectFilter() {
      return {
        countries: filters.value.countries,
        categories: filters.value.categories,
        tags: filters.value.tags,
      }
    },
    params(params) {
      if (rawStoreId.value) params.set('store', rawStoreId.value)
      if (filters.value.countries.length) params.set('countries', filters.value.countries.join(','))
      if (filters.value.categories.length)
        params.set('categories', filters.value.categories.join(','))
      if (filters.value.tags.length) params.set('tags', filters.value.tags.join(','))
    },
    selectQuery() {
      return rawStoreId.value ? new URLSearchParams({ store: rawStoreId.value }).toString() : ''
    },
  })

  const rawShowPublished = ref(readStoreShowPublished())
  const showPublished = computed({
    get: () => rawShowPublished.value,
    set(next: boolean) {
      if (next === rawShowPublished.value) return
      rawShowPublished.value = next
      writeStoreShowPublished(next)
      if (!next) {
        list.resetSortIf('publishedAt')
      }
    },
  })

  const facets = computed<StoreFacets>(() => list.loaded.value?.facets ?? emptyFacets)
  const activeFilterCount = computed(
    () =>
      filters.value.countries.length + filters.value.categories.length + filters.value.tags.length,
  )

  // Prune persisted filter IDs if they disappear from the loaded index facets.
  watch(
    () => list.loaded.value?.facets,
    (nextFacets) => {
      if (!nextFacets || selectedStore.value?.syncing) return
      if (
        !nextFacets.countries.length &&
        !nextFacets.hasNoCountry &&
        !nextFacets.categories.length &&
        !nextFacets.tags.length &&
        !list.loaded.value?.total
      ) {
        return
      }
      const validCountries = new Set(nextFacets.countries)
      if (nextFacets.hasNoCountry) validCountries.add('none')
      const validCategories = new Set(nextFacets.categories.map((c) => c.id))
      const validTags = new Set(nextFacets.tags.map((t) => t.id))

      const pruned: StoreFilters = {
        countries: filters.value.countries.filter((c) => validCountries.has(c)),
        categories: filters.value.categories.filter((c) => validCategories.has(c)),
        tags: filters.value.tags.filter((t) => validTags.has(t)),
      }
      if (JSON.stringify(pruned) === JSON.stringify(filters.value)) return
      applyFilters(pruned)
    },
  )

  function applyFilters(next: StoreFilters, reload = true) {
    const clean = normalizeStoreFilters(next)
    if (JSON.stringify(clean) === JSON.stringify(filters.value)) return
    filters.value = clean
    writeStoreFilters(clean, rawStoreId.value)
    list.setSelection([])
    list.cursor.value = ''
    list.clearPages()
    if (reload && active.value) void list.load()
  }

  function removeFilterChip(kind: keyof StoreFilters, value: string) {
    const next = { ...filters.value }
    if (kind === 'countries') next.countries = next.countries.filter((v) => v !== value)
    else if (kind === 'categories') next.categories = next.categories.filter((v) => v !== value)
    else next.tags = next.tags.filter((v) => v !== value)
    applyFilters(next)
  }

  function clearFilters() {
    applyFilters(emptyStoreFilters())
  }

  let storesInFlight = false

  async function loadStores(reloadAfterSync = true) {
    stopSyncPoll()
    if (!alive() || !active.value) return
    const current = latestStores.start()
    storesInFlight = true
    const targetStoreId = rawStoreId.value
    const prevStore = stores.value.find((item) => item.id === targetStoreId) ?? null
    const wasSyncing = Boolean(prevStore?.syncing)
    const prevReleaseId = prevStore?.releaseId ?? ''
    const prevSyncedAt = prevStore?.syncedAt ?? ''
    try {
      const result = await api.get<StoreListResult>('/store/stores')
      if (!current() || !alive()) return
      stores.value = result.stores
      defStore.value = result.defStore || defaultStoreId
      if (!result.stores.some((item) => item.id === rawStoreId.value)) {
        const fallback = result.stores.some((item) => item.id === defStore.value)
          ? defStore.value
          : (result.stores[0]?.id ?? defStore.value)
        storeId.value = fallback
      }
      const nextStore = selectedStore.value
      if (active.value && nextStore?.syncing) {
        pollSyncLater()
      } else if (
        reloadAfterSync &&
        wasSyncing &&
        rawStoreId.value === targetStoreId &&
        nextStore &&
        !nextStore.syncing &&
        (nextStore.releaseId !== prevReleaseId ||
          nextStore.syncedAt !== prevSyncedAt ||
          !list.rows.value.length)
      ) {
        list.clearPages()
        void list.load(true)
      }
    } catch (e) {
      if (!current() || !alive()) return
      if (wasSyncing) {
        stores.value = stores.value.map((item) =>
          item.id === targetStoreId ? { ...item, syncing: false } : item,
        )
      }
      if (!error.value) error.value = apiErrorCode(e)
    } finally {
      if (current()) storesInFlight = false
    }
  }

  watch(
    () => list.loading.value,
    (loading, was) => {
      if (
        was &&
        !loading &&
        !storesInFlight &&
        (selectedStore.value?.syncing || !stores.value.length)
      ) {
        void loadStores(false)
      }
    },
  )

  watch(active, (on) => {
    if (on) {
      void loadStores()
    } else {
      stopSyncPoll()
      latestStores.cancel()
    }
  })

  onScopeDispose(() => {
    stopSyncPoll()
    latestStores.cancel()
  })

  watch(
    () => state.value.downloadsActive,
    () => {
      list.clearPages()
      if (active.value) void list.load(true)
    },
  )

  watch(rawStoreId, (next, prev) => {
    if (next === prev) return
    error.value = ''
    filters.value = readStoreFilters(next)
    list.loaded.value = null
    list.setSelection([])
    list.cursor.value = ''
    list.clearPages()
    if (active.value) void list.load()
  })

  if (active.value) void loadStores()

  return {
    ...list,
    canSelect: () => true,
    stores,
    defStore,
    storeId,
    selectedStore,
    facets,
    filters,
    activeFilterCount,
    applyFilters,
    removeFilterChip,
    clearFilters,
    loadStores,
    showPublished,
  }
}
