import { ApiError } from './errors.ts'
import { api, request } from './http.ts'
import { withBase } from '../platform/basePath.ts'
import { matchesSearch, prepareSearchQuery } from './searchNorm.ts'
import {
  type LibraryItem,
  type LibraryPage,
  type StoreAddEvent,
  type StoreAddOptions,
  type StoreAddStage,
  type StoreBundleUpdateRequest,
  type StoreCategorySaveRequest,
  type StoreCheckResult,
  type StoreIconUploadResult,
  type StoreList,
  type StoreOverview,
  type StoreProductSaveRequest,
  type StorePublishResult,
  type StoreRepoRef,
  type StoreTagSaveRequest,
  type StoreTokenCheckResult,
  type StoreTokenRequest,
  minSearchLength,
} from './types.ts'
import { attachment } from './upload.ts'

const maxStoreEventLength = 1_048_576

type StoreIpaProgressStage = 'transferring' | 'checking' | StoreAddStage

export interface StoreIpaProgress {
  stage: StoreIpaProgressStage
  percent?: number
  sent?: number
  total?: number
  fileIndex?: number
  fileCount?: number
}

function storeBase(owner: string, repo: string) {
  return `/store-admin/stores/${encodeURIComponent(owner)}/${encodeURIComponent(repo)}`
}

function uploadQuery(opts: Partial<StoreAddOptions>): string {
  const params = new URLSearchParams()
  if (opts.productId?.trim()) params.set('productId', opts.productId.trim())
  if (opts.country?.trim()) params.set('country', opts.country.trim().toLowerCase())
  const categoryIds = (opts.categoryIds ?? []).map((id) => id.trim()).filter(Boolean)
  if (categoryIds.length) params.set('categoryIds', categoryIds.join(','))
  const tagIds = (opts.tagIds ?? []).map((id) => id.trim()).filter(Boolean)
  if (tagIds.length) params.set('tagIds', tagIds.join(','))
  if (opts.allowSameVersion) params.set('allowSameVersion', '1')
  const query = params.toString()
  return query ? `?${query}` : ''
}

export function storeIconUrl(owner: string, repo: string, name: string): string {
  return withBase(`/api${storeBase(owner, repo)}/icons/${encodeURIComponent(name)}`)
}

export function listStores(signal?: AbortSignal): Promise<StoreList> {
  return api.get<StoreList>('/store-admin/stores', signal)
}

export function addStore(ref: StoreRepoRef): Promise<StoreOverview> {
  return api.post<StoreOverview>('/store-admin/stores', ref)
}

export function removeStore(owner: string, repo: string): Promise<void> {
  return api.delete(storeBase(owner, repo))
}

export function getOverview(
  owner: string,
  repo: string,
  signal?: AbortSignal,
): Promise<StoreOverview> {
  return api.get<StoreOverview>(storeBase(owner, repo), signal)
}

export function setToken(
  owner: string,
  repo: string,
  token: string,
): Promise<StoreTokenCheckResult> {
  return api.put<StoreTokenCheckResult>(storeBase(owner, repo) + '/token', {
    token,
  } satisfies StoreTokenRequest)
}

export function deleteToken(owner: string, repo: string): Promise<void> {
  return api.delete(storeBase(owner, repo) + '/token')
}

export function checkToken(owner: string, repo: string): Promise<StoreTokenCheckResult> {
  return api.post<StoreTokenCheckResult>(storeBase(owner, repo) + '/token/check')
}

export function syncStore(owner: string, repo: string): Promise<StoreOverview> {
  return api.post<StoreOverview>(storeBase(owner, repo) + '/sync')
}

async function openPushStream(
  method: 'GET' | 'POST',
  owner: string,
  repo: string,
  onProgress?: (progress: StoreIpaProgress) => void,
  signal?: AbortSignal,
): Promise<StoreOverview> {
  const response = await request<ReadableStream<Uint8Array>>(
    method,
    storeBase(owner, repo) + '/push',
    {
      signal,
      responseType: 'stream',
      headers: { Accept: 'application/x-ndjson' },
    },
  )
  return readStoreAddStream(response.headers as Record<string, unknown>, response.data, onProgress)
}

export function pushDraft(
  owner: string,
  repo: string,
  onProgress?: (progress: StoreIpaProgress) => void,
  signal?: AbortSignal,
): Promise<StoreOverview> {
  return openPushStream('POST', owner, repo, onProgress, signal)
}

export function watchPush(
  owner: string,
  repo: string,
  onProgress?: (progress: StoreIpaProgress) => void,
  signal?: AbortSignal,
): Promise<StoreOverview> {
  return openPushStream('GET', owner, repo, onProgress, signal)
}

export function checkLibraryIpa(
  owner: string,
  repo: string,
  id: string,
  allowSameVersion = false,
  signal?: AbortSignal,
): Promise<StoreCheckResult> {
  const suffix = allowSameVersion ? '?allowSameVersion=1' : ''
  return api.post<StoreCheckResult>(
    `${storeBase(owner, repo)}/check/library/${encodeURIComponent(id)}${suffix}`,
    undefined,
    signal,
  )
}

export async function addLibraryIpa(
  owner: string,
  repo: string,
  id: string,
  opts: StoreAddOptions,
  onProgress?: (progress: StoreIpaProgress) => void,
  signal?: AbortSignal,
): Promise<StoreOverview> {
  const response = await request<ReadableStream<Uint8Array>>(
    'POST',
    `${storeBase(owner, repo)}/add/library/${encodeURIComponent(id)}`,
    {
      body: opts,
      signal,
      responseType: 'stream',
      headers: { Accept: 'application/x-ndjson' },
    },
  )
  return readStoreAddStream(response.headers as Record<string, unknown>, response.data, onProgress)
}

function parseStoreAddLine(
  line: string,
  onProgress?: (progress: StoreIpaProgress) => void,
): StoreOverview | null {
  if (!line.trim()) return null
  if (line.length > maxStoreEventLength) throw new ApiError('error')
  let value: StoreAddEvent
  try {
    value = JSON.parse(line) as StoreAddEvent
  } catch {
    throw new ApiError('error')
  }
  if (!value || typeof value !== 'object') throw new ApiError('error')
  if (value.error) throw new ApiError(value.error)
  if (value.stage === 'uploading') {
    onProgress?.({
      stage: 'uploading',
      percent: Math.max(0, Math.min(99, Math.floor(value.progress ?? 0))),
      sent: value.sent,
      total: value.total,
      fileIndex: value.fileIndex || undefined,
      fileCount: value.fileCount || undefined,
    })
  } else if (value.stage && value.stage !== 'done') {
    onProgress?.({ stage: value.stage })
  }
  return value.overview ?? null
}

async function readStoreAddStream(
  headers: Record<string, unknown>,
  body: ReadableStream<Uint8Array> | null,
  onProgress?: (progress: StoreIpaProgress) => void,
): Promise<StoreOverview> {
  if (!String(headers['content-type']).startsWith('application/x-ndjson')) {
    return (await new Response(body).json()) as StoreOverview
  }
  if (!body) throw new ApiError('error')
  const reader = body.getReader()
  const decoder = new TextDecoder()
  let pending = ''
  let overview: StoreOverview | null = null

  try {
    while (true) {
      const { value, done } = await reader.read()
      pending += decoder.decode(value, { stream: !done })
      let newline: number
      while ((newline = pending.indexOf('\n')) >= 0) {
        const next = parseStoreAddLine(pending.slice(0, newline), onProgress)
        if (next) overview = next
        pending = pending.slice(newline + 1)
      }
      if (pending.length > maxStoreEventLength) throw new ApiError('error')
      if (done) break
    }
    const last = parseStoreAddLine(pending, onProgress)
    if (last) overview = last
    if (!overview) throw new ApiError('error')
    return overview
  } finally {
    await reader.cancel().catch(() => {})
    reader.releaseLock()
  }
}

function createUploadTracker(
  fileSize: number,
  nextStage: 'checking' | 'syncing',
  onProgress?: (progress: StoreIpaProgress) => void,
  signal?: AbortSignal,
) {
  let received = 0
  let finished = false
  let target: EventTarget | undefined

  function markUploaded() {
    if (finished || signal?.aborted) return
    finished = true
    onProgress?.({ stage: nextStage })
  }

  return {
    markUploaded,
    cleanup() {
      target?.removeEventListener('load', markUploaded)
    },
    onUploadProgress({
      loaded,
      total,
      progress,
      event,
    }: {
      loaded: number
      total?: number
      progress?: number
      event?: unknown
    }) {
      if (finished || signal?.aborted) return
      const eventTarget =
        (event as { target?: EventTarget | null } | undefined)?.target ?? undefined
      if (!target && eventTarget) {
        target = eventTarget
        target.addEventListener('load', markUploaded, { once: true })
      }
      const totalBytes = total || fileSize
      const sentBytes = totalBytes ? Math.max(received, Math.min(totalBytes, loaded)) : loaded
      received = sentBytes
      const ratio = progress ?? (totalBytes ? sentBytes / totalBytes : 0)
      if (ratio >= 1) {
        markUploaded()
        return
      }
      onProgress?.({
        stage: 'transferring',
        percent: Math.max(0, Math.min(99, Math.floor(ratio * 100))),
        sent: sentBytes,
        total: totalBytes,
      })
    },
  }
}

export async function checkUploadIpa(
  owner: string,
  repo: string,
  file: File,
  allowSameVersion = false,
  onProgress?: (progress: StoreIpaProgress) => void,
  signal?: AbortSignal,
): Promise<StoreCheckResult> {
  const path = `${storeBase(owner, repo)}/check/upload${uploadQuery({ allowSameVersion })}`
  const tracker = createUploadTracker(file.size, 'checking', onProgress, signal)
  try {
    const response = await request<StoreCheckResult>('POST', path, {
      body: file,
      signal,
      adapter: typeof XMLHttpRequest !== 'undefined' ? 'xhr' : 'fetch',
      headers: { 'Content-Disposition': attachment(file.name) },
      onUploadProgress: tracker.onUploadProgress,
    })
    tracker.markUploaded()
    return response.data
  } finally {
    tracker.cleanup()
  }
}

export async function addUploadIpa(
  owner: string,
  repo: string,
  file: File,
  opts: StoreAddOptions,
  onProgress?: (progress: StoreIpaProgress) => void,
  signal?: AbortSignal,
): Promise<StoreOverview> {
  const path = `${storeBase(owner, repo)}/add/upload${uploadQuery(opts)}`
  if (typeof XMLHttpRequest === 'undefined') {
    const response = await request<ReadableStream<Uint8Array>>('POST', path, {
      body: file,
      signal,
      adapter: 'fetch',
      responseType: 'stream',
      headers: {
        Accept: 'application/x-ndjson',
        'Content-Disposition': attachment(file.name),
      },
    })
    return readStoreAddStream(
      response.headers as Record<string, unknown>,
      response.data,
      onProgress,
    )
  }

  const tracker = createUploadTracker(file.size, 'syncing', onProgress, signal)
  let consumed = 0
  let overview: StoreOverview | null = null
  let streamError: ApiError | null = null

  function consumeLines(text: string, flush: boolean) {
    if (streamError || !text) return
    while (true) {
      const newline = text.indexOf('\n', consumed)
      if (newline < 0) {
        if (!flush && text.length - consumed > maxStoreEventLength) {
          streamError = new ApiError('error')
        }
        break
      }
      const line = text.slice(consumed, newline)
      consumed = newline + 1
      try {
        const next = parseStoreAddLine(line, onProgress)
        if (next) overview = next
      } catch (err) {
        streamError = err instanceof ApiError ? err : new ApiError('error')
        return
      }
    }
    if (flush && consumed < text.length) {
      const tail = text.slice(consumed)
      consumed = text.length
      try {
        const next = parseStoreAddLine(tail, onProgress)
        if (next) overview = next
      } catch (err) {
        streamError = err instanceof ApiError ? err : new ApiError('error')
      }
    }
  }

  try {
    const response = await request<string>('POST', path, {
      body: file,
      signal,
      adapter: 'xhr',
      responseType: 'text',
      headers: {
        Accept: 'application/x-ndjson',
        'Content-Disposition': attachment(file.name),
      },
      onUploadProgress: tracker.onUploadProgress,
      onDownloadProgress: ({ event }) => {
        tracker.markUploaded()
        const xhr = (
          event as
            | {
                target?: {
                  responseText?: string
                  getResponseHeader?: (name: string) => string | null
                } | null
              }
            | undefined
        )?.target
        const contentType = String(xhr?.getResponseHeader?.('content-type') ?? '')
        if (
          contentType.startsWith('application/x-ndjson') &&
          typeof xhr?.responseText === 'string'
        ) {
          consumeLines(xhr.responseText, false)
        }
      },
    })
    tracker.markUploaded()
    if (!String(response.headers['content-type']).startsWith('application/x-ndjson')) {
      return JSON.parse(response.data) as StoreOverview
    }
    consumeLines(response.data ?? '', true)
    if (streamError) throw streamError
    if (!overview) throw new ApiError('error')
    return overview
  } finally {
    tracker.cleanup()
  }
}

export function removeVersion(
  owner: string,
  repo: string,
  bundleId: string,
  cdHash: string,
): Promise<StoreOverview> {
  return api.delete<StoreOverview>(
    `${storeBase(owner, repo)}/versions/${encodeURIComponent(bundleId)}/${encodeURIComponent(cdHash)}`,
  )
}

export async function uploadIcon(
  owner: string,
  repo: string,
  blob: Blob,
): Promise<StoreIconUploadResult> {
  const response = await request<StoreIconUploadResult>('POST', `${storeBase(owner, repo)}/icons`, {
    body: blob,
    headers: { 'Content-Type': blob.type || 'image/png' },
  })
  return response.data
}

export function saveCategory(
  owner: string,
  repo: string,
  req: StoreCategorySaveRequest,
): Promise<StoreOverview> {
  return api.post<StoreOverview>(storeBase(owner, repo) + '/categories', req)
}

export function deleteCategory(owner: string, repo: string, id: string): Promise<StoreOverview> {
  return api.delete<StoreOverview>(`${storeBase(owner, repo)}/categories/${encodeURIComponent(id)}`)
}

export function saveProduct(
  owner: string,
  repo: string,
  req: StoreProductSaveRequest,
): Promise<StoreOverview> {
  return api.post<StoreOverview>(storeBase(owner, repo) + '/products', req)
}

export function deleteProduct(owner: string, repo: string, id: string): Promise<StoreOverview> {
  return api.delete<StoreOverview>(`${storeBase(owner, repo)}/products/${encodeURIComponent(id)}`)
}

export function saveTag(
  owner: string,
  repo: string,
  req: StoreTagSaveRequest,
): Promise<StoreOverview> {
  return api.post<StoreOverview>(storeBase(owner, repo) + '/tags', req)
}

export function deleteTag(owner: string, repo: string, tagId: string): Promise<StoreOverview> {
  return api.delete<StoreOverview>(`${storeBase(owner, repo)}/tags/${encodeURIComponent(tagId)}`)
}

export function updateBundle(
  owner: string,
  repo: string,
  bundleId: string,
  req: StoreBundleUpdateRequest,
): Promise<StoreOverview> {
  return api.put<StoreOverview>(
    `${storeBase(owner, repo)}/bundles/${encodeURIComponent(bundleId)}`,
    req,
  )
}

export function deleteBundle(
  owner: string,
  repo: string,
  bundleId: string,
): Promise<StoreOverview> {
  return api.delete<StoreOverview>(
    `${storeBase(owner, repo)}/bundles/${encodeURIComponent(bundleId)}`,
  )
}

export function publishStore(owner: string, repo: string): Promise<StorePublishResult> {
  return api.post<StorePublishResult>(storeBase(owner, repo) + '/publish')
}

export function discardDraft(owner: string, repo: string): Promise<StoreOverview> {
  return api.delete<StoreOverview>(storeBase(owner, repo) + '/draft')
}

export async function listReadyLibraryItems(
  query = '',
  signal?: AbortSignal,
): Promise<LibraryItem[]> {
  const trimmed = query.trim()
  const runeCount = [...trimmed].length
  const params = new URLSearchParams()
  if (runeCount >= minSearchLength) params.set('q', trimmed)
  const qs = params.toString()
  const page = await api.get<LibraryPage>(
    qs ? `/store-admin/library?${qs}` : '/store-admin/library',
    signal,
  )
  const done = page.items.filter((item) => item.status === 'done')
  if (!trimmed || runeCount >= minSearchLength) return done
  const q = prepareSearchQuery(trimmed)
  return done.filter((item) => matchesSearch([item.name, item.appId, item.version], q))
}
