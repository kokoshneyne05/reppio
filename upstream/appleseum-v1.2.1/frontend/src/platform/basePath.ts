export function normalizeBasePath(raw: string | null | undefined): string {
  const trimmed = (raw ?? '').trim().replace(/\/+$/, '')
  if (!trimmed || trimmed === '/') return ''
  return trimmed.startsWith('/') ? trimmed : `/${trimmed}`
}

export function readBasePath(doc?: Pick<Document, 'querySelector'> | null): string {
  const target = doc === undefined ? (typeof document !== 'undefined' ? document : null) : doc
  const meta = target?.querySelector('meta[name="appleseum-base"]')
  return normalizeBasePath(meta?.getAttribute('content'))
}

export const basePath = readBasePath()

export function withBase(path: string, base = basePath): string {
  const normalizedBase = normalizeBasePath(base)
  if (!normalizedBase || !path.startsWith('/')) return path
  if (path === normalizedBase || path.startsWith(`${normalizedBase}/`)) return path
  return `${normalizedBase}${path}`
}
