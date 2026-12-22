export class ApiError extends Error {
  code: string
  fields: string[]
  items: string[]

  constructor(code: string, fields: string[] = [], items: string[] = []) {
    super(code)
    this.name = 'ApiError'
    this.code = code
    this.fields = fields
    this.items = items
  }

  static from(body: unknown, fallback = 'error') {
    const value = body as { code?: unknown; fields?: unknown; items?: unknown } | null
    const fields = Array.isArray(value?.fields)
      ? value.fields.filter((v): v is string => typeof v === 'string')
      : []
    const items = Array.isArray(value?.items)
      ? value.items.filter((v): v is string => typeof v === 'string')
      : []
    return new ApiError(typeof value?.code === 'string' ? value.code : fallback, fields, items)
  }
}

export function apiErrorCode(error: unknown, fallback = 'error') {
  return error instanceof ApiError ? error.code : fallback
}

export function apiErrorFields(error: unknown): string[] {
  return error instanceof ApiError ? error.fields : []
}

export function apiErrorItems(error: unknown): string[] {
  return error instanceof ApiError ? error.items : []
}

export function isAbort(error: unknown) {
  return error instanceof DOMException && error.name === 'AbortError'
}

export function sessionEnded(code: string) {
  return code === 'sign_in_required' || code === 'session_expired'
}
