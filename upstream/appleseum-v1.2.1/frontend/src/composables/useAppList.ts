import { computed, onScopeDispose, ref, watch, type Ref } from 'vue'
import { useTimeoutFn } from '@vueuse/core'
import { apiErrorCode } from '../api/errors.ts'
import { api } from '../api/http.ts'
import { createPageCache } from '../api/pageCache.ts'
import { nextSortDirection, type PageAction } from '../api/pagination.ts'
import type {
  CatalogPage,
  CatalogView,
  Direction,
  Filter,
  LibraryPage,
  LibrarySelectionResult,
  LibraryView,
  Selection,
  SelectionResult,
  State,
  StoreCatalogPage,
  StoreView,
} from '../api/types.ts'
import { useAlive, useLatest } from './lifetime.ts'
import { usePager } from './usePager.ts'
import { useSelectionSummary } from './useSelectionSummary.ts'
import { useTableSettings } from './useTableSettings.ts'

export type Resource = 'catalog' | 'store' | 'library'
type Page = CatalogPage | StoreCatalogPage | LibraryPage

export interface ListContext {
  state: Readonly<Ref<State>>
  error: Ref<string>
  // A tab kept alive off screen neither loads nor polls.
  active: Readonly<Ref<boolean>>
}

// What a list adds to the shared paging, search, settings and selection.
export interface ListHooks<Row> {
  // Persist sort/direction/filter in server table_preferences (defaults to true).
  persistSettings?: boolean
  // Hidden default sort key activated whenever a non-empty search query is entered.
  searchDefaultSort?: string
  // Extra filter key string included in selection summary invalidation and search filter selection.
  filterKey?: () => string
  selectFilter?: () => Partial<Filter>
  // Rows shown besides the server page.
  rows?: (items: Row[]) => Row[]
  params?: (params: URLSearchParams, filter: boolean) => void
  selectQuery?: () => string
  sortable?: (key: string, filter: boolean) => boolean
  // Adjusts a new selection before it applies; `rows` are the visible ones.
  select?: (ids: Set<string>, rows: Row[]) => void
  matched?: (result: SelectionResult | LibrarySelectionResult) => void
  loaded?: (items: Row[], current: () => boolean) => Promise<void> | void
}

const searchDelayMs = 300
const slowDelayMs = 300
// The catalog's filter shows delisted apps; the library's shows the user's own files.
type View = CatalogView | StoreView | LibraryView

const listEndpoint: Record<Resource, string> = {
  catalog: 'catalog',
  store: 'store/catalog',
  library: 'library',
}

const selectionEndpoint: Record<Resource, string> = {
  catalog: '/catalog/selection',
  store: '/store/selection',
  library: '/library/selection',
}

const defViews: Record<Resource, View> = {
  catalog: { sort: 'purchasedAt', direction: 'desc', delisted: true },
  store: { sort: 'popularity', direction: 'asc' },
  library: { sort: 'createdAt', direction: 'desc', mine: true },
}

const filterOf = (view: View) =>
  'delisted' in view ? view.delisted : 'mine' in view ? view.mine : false

function viewOf(resource: Resource, sort: string, direction: Direction, filter: boolean): View {
  if (resource === 'catalog') return { sort, direction, delisted: filter }
  if (resource === 'library') return { sort, direction, mine: filter }
  return { sort, direction }
}

// Apple reports no status for delisted apps, and Appleseum Store has no status column.
function normalize(resource: Resource, value: View): View {
  const view = viewOf(resource, value.sort, value.direction, filterOf(value))
  if (resource === 'catalog' && filterOf(view) && view.sort === 'status') {
    return viewOf(resource, 'name', 'asc', true)
  }
  return view
}

// One server-paged app table: search, sorting, one filter switch, paging and selection.
// The catalog's filter shows delisted apps; the library's shows the user's own files.
export function useAppList<P extends Page>(
  resource: Resource,
  { state, error, active }: ListContext,
  hooks: ListHooks<P['items'][number]> = {},
) {
  type Row = P['items'][number]
  const alive = useAlive()
  const latest = useLatest()
  const persistSettings = hooks.persistSettings !== false
  let saved = persistSettings
    ? normalize(resource, state.value.tables?.[resource]?.value ?? defViews[resource])
    : defViews[resource]

  const query = ref('')
  const sort = ref(saved.sort)
  const direction = ref(saved.direction)
  const filter = ref(filterOf(saved))
  const loaded = ref<P | null>(null) as Ref<P | null>
  const loading = ref(false)
  const slow = ref(false)
  const navigating = ref<PageAction | ''>('')
  const backgroundError = ref('')

  const shown = (items: Row[]) => hooks.rows?.(items) ?? items
  const extraRows = computed(
    () => shown(loaded.value?.items ?? []).length - (loaded.value?.items.length ?? 0),
  )
  const pager = usePager(
    () => resource,
    loaded,
    () => void load(),
    () => extraRows.value,
  )
  const rows = computed(() =>
    shown(loaded.value?.items ?? []).slice(
      0,
      (pager.visible.value?.items.length ?? 0) + extraRows.value,
    ),
  )

  const marked = ref(new Set<string>())
  const summary = useSelectionSummary(marked, () =>
    JSON.stringify([query.value, filter.value, hooks.filterKey?.() ?? '']),
  )

  const canSort = (key: string) => hooks.sortable?.(key, filter.value) ?? true

  function setSelection(ids: Iterable<string>) {
    const selected = new Set(ids)
    hooks.select?.(selected, rows.value)
    marked.value = selected
  }

  function deselect(ids: Iterable<string>) {
    const removed = new Set(ids)
    setSelection([...marked.value].filter((id) => !removed.has(id)))
  }

  // False when the limit forbids selecting one more.
  function toggle(id: string) {
    const next = summary.toggled(id)
    if (next) setSelection(next)
    return next !== null
  }

  // Selects every match on the server; false when the search changed meanwhile.
  async function selectAll() {
    const search = query.value
    const filtered = filter.value
    const filterKey = hooks.filterKey?.() ?? ''
    const extra = hooks.selectFilter?.()
    const input: Selection = {
      ids: [],
      filter: {
        query: search,
        delisted: resource === 'catalog' && filtered,
        mine: resource === 'library' && filtered,
        countries: extra?.countries ?? [],
        categories: extra?.categories ?? [],
        tags: extra?.tags ?? [],
      },
    }
    const suffix = hooks.selectQuery?.() ?? ''
    const result = await api.post<SelectionResult | LibrarySelectionResult>(
      selectionEndpoint[resource] + (suffix ? '?' + suffix : ''),
      input,
    )
    if (
      !alive() ||
      query.value !== search ||
      filter.value !== filtered ||
      (hooks.filterKey?.() ?? '') !== filterKey
    )
      return false
    setSelection(result.ids)
    hooks.matched?.(result)
    summary.rememberAll()
    return true
  }

  const pages = createPageCache((key, signal) => api.get<P>('/' + key, signal))
  const { start: searchLater, stop: cancelSearch } = useTimeoutFn(
    () => void load(),
    searchDelayMs,
    { immediate: false },
  )
  const { start: showSlow, stop: cancelSlow } = useTimeoutFn(
    () => {
      slow.value = true
    },
    slowDelayMs,
    { immediate: false },
  )

  function params() {
    const params = new URLSearchParams({ sort: sort.value, direction: direction.value })
    if (query.value) params.set('q', query.value)
    hooks.params?.(params, filter.value)
    return params
  }

  function invalidate() {
    latest.cancel()
    cancelSearch()
    cancelSlow()
    loading.value = slow.value = false
    navigating.value = ''
  }

  async function load(background = false) {
    if (!alive() || !active.value || (background && loading.value)) return
    invalidate()
    const current = latest.start()
    const key = listEndpoint[resource] + '?' + pager.query(params(), background)
    if (!background) {
      loaded.value = pages.peek(key) ?? loaded.value
      error.value = ''
      loading.value = true
      showSlow()
    }
    try {
      const next = await pages.read(key, true)
      if (!current()) return
      loaded.value = next
      backgroundError.value = ''
      await hooks.loaded?.(shown(next.items), current)
      if (!current()) return
      if (!next.items.length && pager.cursor.value) {
        pager.cursor.value = ''
        await load(background)
      }
    } catch (e) {
      if (current()) (background ? backgroundError : error).value = apiErrorCode(e)
    } finally {
      if (current()) {
        loading.value = slow.value = false
        navigating.value = ''
        cancelSlow()
      }
    }
  }

  function clearPages() {
    invalidate()
    pages.clear()
  }

  function changeSort(key: string) {
    if (!canSort(key)) return
    direction.value = nextSortDirection(sort.value, direction.value, key)
    sort.value = key
    manualSort = { sort: sort.value, direction: direction.value }
    pager.cursor.value = ''
    saveSettings()
    void load()
  }

  function resetSortIf(key: string) {
    const def = defViews[resource]
    if (manualSort.sort === key) {
      manualSort = { sort: def.sort, direction: def.direction }
    }
    if (sort.value !== key) return
    sort.value = def.sort
    direction.value = def.direction
    pager.cursor.value = ''
    saveSettings()
    void load()
  }

  function navigate(to: PageAction) {
    if (loading.value || !pager.step(to)) return
    void load()
    navigating.value = to
  }

  const tableSettings = persistSettings
    ? useTableSettings(
        () => state.value.tables,
        (table, incoming) => {
          if (table !== resource) return
          const value = normalize(resource, incoming as View)
          if (
            value.sort === saved.sort &&
            value.direction === saved.direction &&
            filterOf(value) === filterOf(saved)
          )
            return
          apply((saved = value))
          void load()
        },
        error,
      )
    : null

  function saveSettings() {
    saved = viewOf(resource, sort.value, direction.value, filter.value)
    tableSettings?.save(resource, saved)
  }

  // Settings saved elsewhere must not look like the user's own filter change.
  let applying = false
  let manualSort: { sort: string; direction: Direction } = {
    sort: sort.value,
    direction: direction.value,
  }

  function apply(value: View) {
    applying = true
    sort.value = value.sort
    direction.value = value.direction
    manualSort = { sort: value.sort, direction: value.direction }
    filter.value = filterOf(value)
    pager.cursor.value = ''
    applying = false
  }

  watch(
    [query, filter],
    ([queryNow, filterNow], [queryBefore, filterBefore]) => {
      if (applying) return
      invalidate() // Ignore the old response during the search debounce, too.
      pager.cursor.value = ''
      if (hooks.searchDefaultSort && queryNow !== queryBefore) {
        if (queryNow.trim()) {
          if (sort.value !== hooks.searchDefaultSort) {
            manualSort = { sort: sort.value, direction: direction.value }
          }
          sort.value = hooks.searchDefaultSort
          direction.value = 'asc'
        } else if (sort.value === hooks.searchDefaultSort) {
          sort.value = manualSort.sort
          direction.value = manualSort.direction
        }
      }
      if (filterNow !== filterBefore) {
        if (!canSort(sort.value)) {
          sort.value = 'name'
          direction.value = 'asc'
        }
        saveSettings()
        void load()
      } else {
        loading.value = true
        searchLater()
      }
    },
    { flush: 'sync' },
  )
  watch(active, (on) => (on ? void load() : invalidate()), { flush: 'sync' })
  onScopeDispose(clearPages)
  void load()

  return {
    query,
    sort,
    direction,
    filter,
    limit: pager.limit,
    automatic: pager.automatic,
    canFirst: pager.canFirst,
    fitPageSize: pager.fitPageSize,
    choosePageSize: pager.choosePageSize,
    autoPageSize: pager.autoPageSize,
    cursor: pager.cursor,
    // The whole server page; `page` is the part that fits on screen.
    loaded,
    page: pager.visible,
    rows,
    total: computed(() => (loaded.value?.total ?? 0) + extraRows.value),
    loading,
    slow,
    navigating,
    backgroundError,
    marked,
    allSelected: summary.allSelected,
    someSelected: summary.someSelected,
    canSort,
    load,
    navigate,
    changeSort,
    resetSortIf,
    setSelection,
    deselect,
    toggle,
    selectAll,
    clearPages,
  }
}
