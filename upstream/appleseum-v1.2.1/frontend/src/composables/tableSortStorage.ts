import { productName } from '../api/types.ts'
import { browserStorage } from '../platform/browser.ts'
import type { PageSizeResource } from './pageSizeStorage.ts'

export interface SavedTableSort {
  sort: string
  direction: 'asc' | 'desc'
}

function storageKey(resource: PageSizeResource) {
  return productName + '.tableSort.' + resource
}

/** Reads the persisted sort column and direction for a client table, if still valid. */
export function readTableSort(
  resource: PageSizeResource,
  validKeys?: readonly string[],
): SavedTableSort | null {
  try {
    const raw = browserStorage.getItem(storageKey(resource))
    if (!raw) return null
    const parsed: unknown = JSON.parse(raw)
    if (!parsed || typeof parsed !== 'object') return null
    const candidate = parsed as Record<string, unknown>
    const sort = typeof candidate.sort === 'string' ? candidate.sort.trim() : ''
    const direction = candidate.direction
    if (!sort || (direction !== 'asc' && direction !== 'desc')) return null
    if (validKeys?.length && !validKeys.includes(sort)) return null
    return { sort, direction }
  } catch {
    return null
  }
}

/** Persists the user's sort column and direction; blocked storage only loses persistence. */
export function writeTableSort(resource: PageSizeResource, value: SavedTableSort): void {
  try {
    const sort = value.sort.trim()
    if (!sort || (value.direction !== 'asc' && value.direction !== 'desc')) return
    browserStorage.setItem(
      storageKey(resource),
      JSON.stringify({ sort, direction: value.direction }),
    )
  } catch {}
}
