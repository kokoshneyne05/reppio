import { computed, ref, watch, type Ref } from 'vue'
import type { PageAction } from '../api/pagination.ts'

export function useClientPagination<T>(
  items: () => readonly T[],
  options: {
    pageSize?: Ref<number>
    choosePageSize?: (size: number) => void
    defaultSize?: number
  } = {},
) {
  const localSize = ref(options.defaultSize ?? 5)
  const pageSize = options.pageSize ?? localSize
  const pageIndex = ref(0)

  watch([() => items().length, pageSize], ([total, size]) => {
    const maxPage = Math.max(0, Math.ceil(total / size) - 1)
    if (pageIndex.value > maxPage) pageIndex.value = maxPage
  })

  const pagedItems = computed(() =>
    items().slice(pageIndex.value * pageSize.value, (pageIndex.value + 1) * pageSize.value),
  )

  function choosePageSize(size: number) {
    if (options.choosePageSize) options.choosePageSize(size)
    else localSize.value = size
    pageIndex.value = 0
  }

  function navigate(direction: PageAction) {
    if (direction === 'first') pageIndex.value = 0
    else if (direction === 'previous' && pageIndex.value > 0) pageIndex.value -= 1
    else if (direction === 'next' && (pageIndex.value + 1) * pageSize.value < items().length) {
      pageIndex.value += 1
    }
  }

  function pagination(disabled = false) {
    return {
      size: pageSize.value,
      total: items().length,
      first: pageIndex.value >= 2,
      previous: pageIndex.value > 0,
      next: (pageIndex.value + 1) * pageSize.value < items().length,
      disabled,
    }
  }

  return { pageSize, pageIndex, pagedItems, choosePageSize, navigate, pagination }
}
