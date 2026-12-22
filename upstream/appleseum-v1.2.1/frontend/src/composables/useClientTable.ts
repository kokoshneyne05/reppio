import { computed, ref, watch, type ComputedRef, type Ref } from 'vue'
import { nextSortDirection, type PageAction } from '../api/pagination.ts'
import { prepareSearchQuery, type SearchQuery } from '../api/searchNorm.ts'
import { type PageSizeResource } from './pageSizeStorage.ts'
import { readTableSort, writeTableSort } from './tableSortStorage.ts'
import { usePageSizing } from './usePageSizing.ts'

export interface UseClientTableOptions<T> {
  items: () => readonly T[]
  getId: (item: T) => string
  pageSizeKey: PageSizeResource | (() => PageSizeResource)
  defaultSort?: string
  defaultDirection?: 'asc' | 'desc'
  persistSort?: boolean
  validSortKeys?: () => readonly string[]
  filter?: (item: T, q: SearchQuery) => boolean
  sortBy?: (a: T, b: T, sort: string, dir: 1 | -1) => number
  disabled?: () => boolean
  pruneSelection?: boolean
  single?: boolean
}

export interface ClientTableState<T> {
  query: Ref<string>
  sort: Ref<string>
  direction: Ref<'asc' | 'desc'>
  pageIndex: Ref<number>
  selected: Ref<Set<string>>
  menu: Ref<boolean>
  limit: Ref<number>
  filtered: ComputedRef<readonly T[]>
  sorted: ComputedRef<readonly T[]>
  pageCount: ComputedRef<number>
  pageRows: ComputedRef<readonly T[]>
  allFilteredSelected: ComputedRef<boolean>
  someFilteredSelected: ComputedRef<boolean>
  changeSort: (key: string) => void
  toggle: (id: string) => void
  selectAll: () => void
  clearSelection: () => void
  toggleAll: () => void
  navigate: (dir: PageAction) => void
  changePageSize: (size: number) => void
}

export function useClientTable<T>(opts: UseClientTableOptions<T>): ClientTableState<T> {
  const sizeKey =
    typeof opts.pageSizeKey === 'function'
      ? opts.pageSizeKey
      : () => opts.pageSizeKey as PageSizeResource
  const fallbackSort = opts.defaultSort ?? 'name'
  const fallbackDirection = opts.defaultDirection ?? 'asc'
  const readInitialSort = () =>
    opts.persistSort ? readTableSort(sizeKey(), opts.validSortKeys?.()) : null
  const initialSort = readInitialSort()

  const query = ref('')
  const sort = ref(initialSort?.sort ?? fallbackSort)
  const direction = ref<'asc' | 'desc'>(initialSort?.direction ?? fallbackDirection)
  const pageIndex = ref(0)
  const selected = ref(new Set<string>())
  const menu = ref(false)
  const { limit, choosePageSize } = usePageSizing(sizeKey)

  if (opts.persistSort) {
    watch(sizeKey, () => {
      const saved = readTableSort(sizeKey(), opts.validSortKeys?.())
      sort.value = saved?.sort ?? fallbackSort
      direction.value = saved?.direction ?? fallbackDirection
    })
  }

  const filtered = computed<readonly T[]>(() => {
    const list = opts.items()
    if (!opts.filter) return list
    const q = prepareSearchQuery(query.value)
    if (!q.norm) return q.hasInput ? [] : list
    return list.filter((item) => opts.filter!(item, q))
  })

  const sorted = computed<readonly T[]>(() => {
    if (!opts.sortBy) return filtered.value
    const dir: 1 | -1 = direction.value === 'asc' ? 1 : -1
    const key = sort.value
    return [...filtered.value].sort((a, b) => opts.sortBy!(a, b, key, dir))
  })

  const pageCount = computed(() => Math.max(1, Math.ceil(sorted.value.length / limit.value)))
  const pageRows = computed(() => {
    const start = pageIndex.value * limit.value
    return sorted.value.slice(start, start + limit.value)
  })

  const allFilteredSelected = computed(
    () =>
      filtered.value.length > 0 &&
      selected.value.size === filtered.value.length &&
      filtered.value.every((item) => selected.value.has(opts.getId(item))),
  )
  const someFilteredSelected = computed(() => selected.value.size > 0 && !allFilteredSelected.value)

  watch(pageCount, () => {
    if (pageIndex.value >= pageCount.value) pageIndex.value = pageCount.value - 1
  })

  watch([query, sort, direction, limit], () => {
    pageIndex.value = 0
  })

  if (opts.pruneSelection !== false) {
    watch(opts.items, (list) => {
      const valid = new Set(list.map(opts.getId))
      const next = new Set([...selected.value].filter((id) => valid.has(id)))
      if (next.size !== selected.value.size) selected.value = next
    })
  }

  function changeSort(key: string) {
    direction.value = nextSortDirection(sort.value, direction.value, key)
    sort.value = key
    if (opts.persistSort) {
      writeTableSort(sizeKey(), { sort: sort.value, direction: direction.value })
    }
  }

  function toggle(id: string) {
    if (opts.disabled?.()) return
    if (opts.single) {
      selected.value = selected.value.has(id) ? new Set() : new Set([id])
      return
    }
    const next = new Set(selected.value)
    if (next.has(id)) next.delete(id)
    else next.add(id)
    selected.value = next
  }

  function selectAll() {
    if (opts.disabled?.() || opts.single) return
    const next = new Set(selected.value)
    for (const item of filtered.value) next.add(opts.getId(item))
    selected.value = next
    menu.value = false
  }

  function clearSelection() {
    if (opts.disabled?.()) return
    selected.value = new Set()
    menu.value = false
  }

  function toggleAll() {
    if (opts.disabled?.()) return
    if (selected.value.size > 0) {
      clearSelection()
      return
    }
    if (!opts.single) selectAll()
  }

  function navigate(dir: PageAction) {
    if (dir === 'first') pageIndex.value = 0
    else if (dir === 'previous' && pageIndex.value > 0) pageIndex.value -= 1
    else if (dir === 'next' && pageIndex.value + 1 < pageCount.value) pageIndex.value += 1
  }

  function changePageSize(size: number) {
    choosePageSize(size)
  }

  return {
    query,
    sort,
    direction,
    pageIndex,
    selected,
    menu,
    limit,
    filtered,
    sorted,
    pageCount,
    pageRows,
    allFilteredSelected,
    someFilteredSelected,
    changeSort,
    toggle,
    selectAll,
    clearSelection,
    toggleAll,
    navigate,
    changePageSize,
  }
}
