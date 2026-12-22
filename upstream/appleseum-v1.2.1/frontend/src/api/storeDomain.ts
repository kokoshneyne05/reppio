import type { Bundle, Tag } from './types.ts'

export function bundleHasOwnFields(
  bundle?: Pick<Bundle, 'country' | 'categories' | 'aliases'>,
): boolean {
  return Boolean(
    bundle && (bundle.country?.trim() || bundle.categories?.length || bundle.aliases?.length),
  )
}

export function bundleMissingFields(bundle: Pick<Bundle, 'productId' | 'country' | 'categories'>): {
  category: boolean
  country: boolean
} {
  if (bundle.productId) return { category: false, country: false }
  return {
    category: !bundle.categories?.length,
    country: !bundle.country?.trim(),
  }
}

export function parseAliases(raw: string): string[] {
  const seen = new Set<string>()
  const out: string[] = []
  for (const part of raw.split(',')) {
    const clean = part.trim()
    if (clean && !seen.has(clean)) {
      seen.add(clean)
      out.push(clean)
    }
  }
  return out
}

export function mergeAliases(existing: readonly string[], raw: string): string[] {
  const next = [...existing]
  const seen = new Set(existing)
  for (const alias of parseAliases(raw)) {
    if (!seen.has(alias)) {
      seen.add(alias)
      next.push(alias)
    }
  }
  return next
}

export function sortTagsByWeight(
  tags: readonly Tag[],
  labelOf: (tag: Tag) => string = (tag) => tag.name.en || Object.values(tag.name)[0] || '',
): Tag[] {
  return [...tags].sort(
    (a, b) => (b.weight ?? 0) - (a.weight ?? 0) || labelOf(a).localeCompare(labelOf(b)),
  )
}

export function sameStringSet(a: readonly string[], b: readonly string[]): boolean {
  const setA = new Set(a)
  const setB = new Set(b)
  if (setA.size !== setB.size) return false
  for (const val of setA) {
    if (!setB.has(val)) return false
  }
  return true
}

export function sameStringList(a: readonly string[], b: readonly string[]): boolean {
  return a.length === b.length && a.every((val, i) => val === b[i])
}
