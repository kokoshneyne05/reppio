import { computed, ref, watch, type Ref } from 'vue'
import {
  pageCursor,
  pageMove,
  type CursorPage,
  type PageAction,
  type PageDirection,
  shortenPage,
} from '../api/pagination.ts'
import type { PageSizeResource } from './pageSizeStorage.ts'
import { usePageSizing } from './usePageSizing.ts'

// Page size and cursor position of one table. Fitting a page to the window only hides
// loaded rows: the last visible row's cursor continues to the hidden ones.
export function usePager<P extends CursorPage>(
  resource: () => PageSizeResource,
  page: Readonly<Ref<P | null>>,
  reload: () => void,
  extraRows: () => number = () => 0,
) {
  const sizing = usePageSizing(resource)
  const { limit, automatic } = sizing
  const cursor = ref('')
  const direction = ref<PageDirection>('next')
  const pageIndex = ref(0)
  let pendingPageIndex: number | null = null
  let steppingFirst = false
  let loaded = limit.value
  const visible = computed(
    () =>
      page.value &&
      (automatic.value
        ? shortenPage(page.value, Math.max(1, limit.value - extraRows()))
        : page.value),
  )
  watch(
    cursor,
    (value) => {
      if (!value && !steppingFirst) {
        pendingPageIndex = null
        pageIndex.value = 0
      }
    },
    { flush: 'sync' },
  )
  watch(
    page,
    (next) => {
      if (!next) {
        pendingPageIndex = null
        pageIndex.value = 0
        return
      }
      if (pendingPageIndex !== null) {
        pageIndex.value = next.previous ? pendingPageIndex : 0
        pendingPageIndex = null
      } else if (!next.previous) {
        pageIndex.value = 0
      }
    },
    { flush: 'sync' },
  )
  const canFirst = computed(() => pageIndex.value >= 2 && Boolean(visible.value?.previous))

  // A refresh repeats the loaded request, so a fitted page keeps its size and boundary.
  function query(filters: URLSearchParams, refresh = false) {
    if (!refresh || !page.value) loaded = limit.value
    filters.set('limit', String(loaded))
    if (cursor.value) {
      filters.set('cursor', cursor.value)
      filters.set('move', pageMove(direction.value))
    }
    return filters.toString()
  }

  function step(to: PageAction) {
    if (to === 'first') {
      if (!canFirst.value) return false
      pendingPageIndex = 0
      steppingFirst = true
      cursor.value = ''
      steppingFirst = false
      direction.value = 'next'
      return true
    }
    if (!visible.value?.[to]) return false
    cursor.value = pageCursor(visible.value, to)
    direction.value = to
    pendingPageIndex = to === 'next' ? pageIndex.value + 1 : Math.max(0, pageIndex.value - 1)
    return true
  }

  function fitPageSize(rows: number) {
    // Rows shown above the server page do not move its boundary off a server row.
    const size = Math.max(1 + extraRows(), rows)
    if (page.value?.items[size - extraRows() - 1]?.cursor) sizing.fitPageSize(size)
  }

  function restart() {
    cursor.value = ''
    reload()
  }

  function choosePageSize(size: number) {
    sizing.choosePageSize(size)
    restart()
  }

  function autoPageSize() {
    sizing.autoPageSize()
    restart()
  }

  return {
    limit,
    automatic,
    cursor,
    direction,
    visible,
    canFirst,
    query,
    step,
    fitPageSize,
    choosePageSize,
    autoPageSize,
  }
}
