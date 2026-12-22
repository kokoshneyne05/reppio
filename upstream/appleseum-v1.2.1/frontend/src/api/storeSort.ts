export function parseIsoTimestampMs(raw: string | undefined): number | null {
  const trimmed = raw?.trim()
  if (!trimmed) return null
  const ms = Date.parse(trimmed)
  return Number.isFinite(ms) ? ms : null
}

export function compareIsoTimestamps(
  a: string | undefined,
  b: string | undefined,
  dir: 1 | -1,
): number {
  const aMs = parseIsoTimestampMs(a)
  const bMs = parseIsoTimestampMs(b)
  if (aMs !== null && bMs !== null) {
    return aMs !== bMs ? (aMs - bMs) * dir : 0
  }
  if (aMs === null && bMs === null) return 0
  return aMs === null ? 1 : -1
}

export function compareVersionStrings(a: string | undefined, b: string | undefined): number {
  return (a || '').localeCompare(b || '', undefined, { numeric: true })
}

export function comparePinnedFirst<T>(
  a: T,
  b: T,
  pinned: ReadonlySet<string>,
  getId: (item: T) => string,
  fallback: () => number,
): number {
  if (pinned.size > 0) {
    const aPinned = pinned.has(getId(a)) ? 0 : 1
    const bPinned = pinned.has(getId(b)) ? 0 : 1
    if (aPinned !== bPinned) return aPinned - bPinned
  }
  return fallback()
}
