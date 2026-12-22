import { productName } from '../api/types.ts'
import { browserStorage } from '../platform/browser.ts'

export interface StoreFilters {
  countries: string[]
  categories: string[]
  tags: string[]
}

const storageKey = productName + '.storeFilters'
export const maxFilterValues = 64
const countryRe = /^[a-z]{2}$/
const categoryRe = /^[a-z0-9][a-z0-9-]*[a-z0-9]$|^[a-z0-9]$/
const uuidV4Re = /^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$/

export function emptyStoreFilters(): StoreFilters {
  return { countries: [], categories: [], tags: [] }
}

function uniqueValid(list: unknown, normalize: (value: string) => string | null): string[] {
  if (!Array.isArray(list)) return []
  const out: string[] = []
  const seen = new Set<string>()
  for (const item of list) {
    if (typeof item !== 'string') continue
    const clean = normalize(item.trim())
    if (!clean || seen.has(clean)) continue
    seen.add(clean)
    out.push(clean)
    if (out.length >= maxFilterValues) break
  }
  return out
}

function normalizeCountryFilter(value: string): string | null {
  const lower = value.toLowerCase()
  if (lower === 'none' || countryRe.test(lower)) return lower
  return null
}

function normalizeCategoryFilter(value: string): string | null {
  const lower = value.toLowerCase()
  if (lower.length <= maxFilterValues && categoryRe.test(lower)) return lower
  return null
}

function normalizeTagFilter(value: string): string | null {
  const lower = value.toLowerCase()
  return uuidV4Re.test(lower) ? lower : null
}

export function normalizeStoreFilters(
  value: Partial<StoreFilters> | null | undefined,
): StoreFilters {
  return {
    countries: uniqueValid(value?.countries, normalizeCountryFilter),
    categories: uniqueValid(value?.categories, normalizeCategoryFilter),
    tags: uniqueValid(value?.tags, normalizeTagFilter),
  }
}

function keyForStore(storeId?: string): string {
  return storeId ? `${storageKey}.${storeId}` : storageKey
}

export function readStoreFilters(storeId?: string): StoreFilters {
  try {
    const raw = browserStorage.getItem(keyForStore(storeId))
    if (!raw) return emptyStoreFilters()
    return normalizeStoreFilters(JSON.parse(raw) as Partial<StoreFilters>)
  } catch {
    return emptyStoreFilters()
  }
}

export function writeStoreFilters(filters: StoreFilters, storeId?: string): void {
  try {
    const key = keyForStore(storeId)
    const clean = normalizeStoreFilters(filters)
    if (!clean.countries.length && !clean.categories.length && !clean.tags.length) {
      browserStorage.removeItem(key)
      if (storeId) browserStorage.removeItem(storageKey)
      return
    }
    browserStorage.setItem(key, JSON.stringify(clean))
  } catch {}
}
