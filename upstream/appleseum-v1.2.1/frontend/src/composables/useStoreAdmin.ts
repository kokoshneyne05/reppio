import { computed, onScopeDispose, ref, watch, type Ref } from 'vue'
import { apiErrorCode, isAbort } from '../api/errors.ts'
import * as storeApi from '../api/storeAdmin.ts'
import {
  type StoreBundleUpdateRequest,
  type StoreCategorySaveRequest,
  type StoreIconUploadResult,
  type StoreOverview,
  type StoreProductSaveRequest,
  type StorePublishResult,
  type StorePushStatus,
  type StoreRepoRef,
  type StoreRepoSummary,
  type StoreTagSaveRequest,
  type StoreTokenCheckResult,
  productName,
} from '../api/types.ts'
import { browserStorage } from '../platform/browser.ts'
import { useAlive, useLatest } from './lifetime.ts'
import { type ActionRunOptions, useAction } from './useAction.ts'

export type StoreEntityStatus = 'added' | 'updated' | 'published'

export function storeEntityStatusRank(status: StoreEntityStatus): number {
  switch (status) {
    case 'added':
      return 0
    case 'updated':
      return 1
    case 'published':
      return 2
  }
}

const repoStorageKey = productName + '.storeAdmin.repo'
const repoPartPattern = /^[A-Za-z0-9._-]{1,100}$/

export function parseRepoSlug(raw: string): StoreRepoRef | null {
  let value = raw.trim()
  if (!value) return null
  value = value.replace(/^(?:https?:\/\/)?github\.com\//i, '')
  value = value.replace(/\/+$/, '').replace(/\.git$/i, '')
  const parts = value.split('/')
  if (parts.length !== 2) return null
  const [owner, repo] = parts
  if (
    !owner ||
    !repo ||
    owner === '.' ||
    owner === '..' ||
    repo === '.' ||
    repo === '..' ||
    !repoPartPattern.test(owner) ||
    !repoPartPattern.test(repo)
  ) {
    return null
  }
  return { owner, repo }
}

function readSavedRepo(): string {
  try {
    return browserStorage.getItem(repoStorageKey) ?? ''
  } catch {
    return ''
  }
}

function writeSavedRepo(slug: string) {
  try {
    if (slug) browserStorage.setItem(repoStorageKey, slug)
    else browserStorage.removeItem(repoStorageKey)
  } catch {
    // Ignore storage restrictions.
  }
}

function pushStatusToProgress(status: StorePushStatus): storeApi.StoreIpaProgress {
  if (status.stage === 'uploading') {
    return {
      stage: 'uploading',
      percent: Math.max(0, Math.min(99, Math.floor(status.progress ?? 0))),
      sent: status.sent,
      total: status.total,
      fileIndex: status.fileIndex || undefined,
      fileCount: status.fileCount || undefined,
    }
  }
  return { stage: status.stage }
}

function indexById<T extends { id: string }>(items: readonly T[]): Map<string, T> {
  const map = new Map<string, T>()
  for (const item of items) map.set(item.id, item)
  return map
}

function groupByKeys<T>(
  items: readonly T[],
  keysOf: (item: T) => readonly string[] | undefined,
): Map<string, T[]> {
  const map = new Map<string, T[]>()
  for (const item of items) {
    for (const key of keysOf(item) ?? []) {
      if (!key) continue
      const list = map.get(key)
      if (list) list.push(item)
      else map.set(key, [item])
    }
  }
  return map
}

export type StoreAdminState = ReturnType<typeof useStoreAdmin>

export function useStoreAdmin(errorCode: Ref<string>) {
  const alive = useAlive()
  const overviewOrder = useLatest()
  const action = useAction(errorCode)
  let overviewController: AbortController | null = null
  let pushController: AbortController | null = null

  onScopeDispose(() => {
    overviewController?.abort()
    overviewController = null
    pushController?.abort()
    pushController = null
  })

  const stores = ref<StoreRepoSummary[]>([])
  const selectedSlug = ref('')
  const overview = ref<StoreOverview | null>(null)
  const tokenCheck = ref<StoreTokenCheckResult | null>(null)
  const publishedResult = ref<StorePublishResult | null>(null)
  const loadingOverview = ref(false)
  const pushProgress = ref<storeApi.StoreIpaProgress | null>(null)

  const syncing = computed(() => action.running.value === 'sync')
  const pushing = computed(() => action.running.value === 'push')
  const selectedRepo = computed(() => parseRepoSlug(selectedSlug.value))
  const draftPathSet = computed(() => new Set(overview.value?.draftVersionPaths ?? []))
  const bundles = computed(() => overview.value?.index?.bundles ?? [])
  const products = computed(() => overview.value?.index?.products ?? [])
  const categories = computed(() => overview.value?.index?.categories ?? [])
  const tags = computed(() => overview.value?.index?.tags ?? [])
  const bundleById = computed(() => indexById(bundles.value))
  const categoryById = computed(() => indexById(categories.value))
  const tagById = computed(() => indexById(tags.value))
  const productById = computed(() => indexById(products.value))
  const bundlesByProductId = computed(() =>
    groupByKeys(bundles.value, (b) => (b.productId ? [b.productId] : undefined)),
  )
  const bundlesByTagId = computed(() => groupByKeys(bundles.value, (b) => b.tags))
  const productsByTagId = computed(() => groupByKeys(products.value, (p) => p.tags))
  const bundlesByCategoryId = computed(() => groupByKeys(bundles.value, (b) => b.categories))
  const productsByCategoryId = computed(() => groupByKeys(products.value, (p) => p.categories))
  const countryUsageCounts = computed(() => {
    const counts = new Map<string, number>()
    const bump = (code: string | undefined) => {
      const norm = code?.trim().toLowerCase() ?? ''
      if (!norm) return
      counts.set(norm, (counts.get(norm) ?? 0) + 1)
    }
    for (const p of products.value) bump(p.country)
    for (const b of bundles.value) {
      if (!b.productId) bump(b.country)
    }
    return counts
  })
  const changeSets = computed(() => {
    const c = overview.value?.changes
    return {
      bundleAdded: new Set(c?.bundlesAdded ?? []),
      bundleUpdated: new Set(c?.bundlesUpdated ?? []),
      productAdded: new Set(c?.productsAdded ?? []),
      productUpdated: new Set(c?.productsUpdated ?? []),
      categoryAdded: new Set(c?.categoriesAdded ?? []),
      categoryUpdated: new Set(c?.categoriesUpdated ?? []),
      tagAdded: new Set(c?.tagsAdded ?? []),
      tagUpdated: new Set(c?.tagsUpdated ?? []),
    }
  })

  function entityStatus(
    kind: 'bundle' | 'product' | 'category' | 'tag',
    id: string,
  ): StoreEntityStatus {
    const sets = changeSets.value
    if (kind === 'bundle') {
      if (sets.bundleAdded.has(id)) return 'added'
      if (sets.bundleUpdated.has(id)) return 'updated'
      return 'published'
    }
    if (kind === 'product') {
      if (sets.productAdded.has(id)) return 'added'
      if (sets.productUpdated.has(id)) return 'updated'
      return 'published'
    }
    if (kind === 'category') {
      if (sets.categoryAdded.has(id)) return 'added'
      if (sets.categoryUpdated.has(id)) return 'updated'
      return 'published'
    }
    if (sets.tagAdded.has(id)) return 'added'
    if (sets.tagUpdated.has(id)) return 'updated'
    return 'published'
  }
  const pendingPushAttach = ref(false)

  watch(
    () => action.busy.value,
    (busyNow) => {
      if (busyNow || !pendingPushAttach.value) return
      pendingPushAttach.value = false
      const current = overview.value
      const slug = current ? `${current.owner}/${current.repo}` : ''
      if (alive() && current?.push && selectedSlug.value === slug) {
        void attachPush(current.owner, current.repo, current.push)
      }
    },
  )

  function applyOverview(next: StoreOverview, clearPublish = true, attachActivePush = true) {
    const slug = `${next.owner}/${next.repo}`
    if (!selectedSlug.value || slug !== selectedSlug.value) return
    overviewOrder.cancel()
    overviewController?.abort()
    overviewController = null
    overview.value = next
    if (clearPublish) publishedResult.value = null
    stores.value = stores.value.map((item) =>
      item.id === slug
        ? {
            ...item,
            hasToken: next.hasToken,
            tokenSource: next.tokenSource,
            releaseId: next.draftReleaseId || next.latestTag,
            hasDraft: next.hasDraft,
            hasLocalChanges: next.hasLocalChanges,
            pendingUploads: next.pendingUploads,
            syncedAt: next.syncedAt,
          }
        : item,
    )
    if (attachActivePush && next.push) {
      if (!action.busy.value) {
        pendingPushAttach.value = false
        void attachPush(next.owner, next.repo, next.push)
      } else {
        pendingPushAttach.value = true
      }
    } else if (!next.push) {
      pendingPushAttach.value = false
    }
  }

  async function runValue<T>(
    name: string,
    fn: () => Promise<T>,
    options?: ActionRunOptions,
  ): Promise<T | null> {
    let result: T | null = null
    await action.run(
      async () => {
        result = await fn()
      },
      name,
      options,
    )
    return result
  }

  async function runOverview(
    name: string,
    fn: (repo: StoreRepoRef) => Promise<StoreOverview>,
    options?: ActionRunOptions,
  ): Promise<StoreOverview | null> {
    return runValue(
      name,
      async () => {
        const next = await fn(currentRepo())
        if (alive()) applyOverview(next)
        return next
      },
      options,
    )
  }

  async function loadOverviewFor(owner: string, repo: string) {
    overviewController?.abort()
    const controller = new AbortController()
    overviewController = controller
    const current = overviewOrder.start()
    loadingOverview.value = true
    try {
      const next = await storeApi.getOverview(owner, repo, controller.signal)
      if (!alive() || !current()) return null
      applyOverview(next, false)
      return next
    } catch (error) {
      if (!alive() || !current() || isAbort(error)) return null
      errorCode.value = apiErrorCode(error)
      return null
    } finally {
      if (overviewController === controller) overviewController = null
      if (alive() && current()) loadingOverview.value = false
    }
  }

  function pickInitialSlug(items: StoreRepoSummary[], fallbackRepo: string): string {
    const candidates = [selectedSlug.value, readSavedRepo(), fallbackRepo, items[0]?.id ?? '']
    return candidates.find((slug) => slug && items.some((item) => item.id === slug)) ?? ''
  }

  async function refreshStores(): Promise<void> {
    const data = await storeApi.listStores()
    if (!alive()) return
    stores.value = data.stores
    const chosen = pickInitialSlug(data.stores, data.defRepo)
    if (chosen !== selectedSlug.value) {
      overview.value = null
      tokenCheck.value = null
    }
    selectedSlug.value = chosen
    writeSavedRepo(chosen)
    const refRepo = parseRepoSlug(chosen)
    if (refRepo) {
      await loadOverviewFor(refRepo.owner, refRepo.repo)
    } else {
      overview.value = null
    }
  }

  async function loadStores() {
    errorCode.value = ''
    try {
      await refreshStores()
    } catch (error) {
      if (!alive() || isAbort(error)) return
      errorCode.value = apiErrorCode(error)
    }
  }

  async function selectStore(slug: string) {
    const refRepo = parseRepoSlug(slug)
    if (!refRepo) return
    const normalized = `${refRepo.owner}/${refRepo.repo}`
    pushController?.abort()
    pushController = null
    pushProgress.value = null
    selectedSlug.value = normalized
    writeSavedRepo(normalized)
    overview.value = null
    tokenCheck.value = null
    publishedResult.value = null
    errorCode.value = ''
    await loadOverviewFor(refRepo.owner, refRepo.repo)
  }

  async function addStore(owner: string, repo: string): Promise<boolean> {
    const added = await runValue('addStore', async () => {
      const next = await storeApi.addStore({ owner, repo })
      const list = await storeApi.listStores()
      if (!alive()) return false
      stores.value = list.stores
      const slug = `${next.owner}/${next.repo}`
      selectedSlug.value = slug
      writeSavedRepo(slug)
      tokenCheck.value = null
      publishedResult.value = null
      applyOverview(next)
      return true
    })
    return added === true
  }

  async function removeStore(owner: string, repo: string): Promise<boolean> {
    const removed = await runValue('removeStore', async () => {
      await storeApi.removeStore(owner, repo)
      if (!alive()) return false
      const slug = `${owner}/${repo}`
      if (selectedSlug.value === slug) {
        selectedSlug.value = ''
        overview.value = null
        writeSavedRepo('')
      }
      tokenCheck.value = null
      publishedResult.value = null
      await refreshStores()
      return true
    })
    return removed === true
  }

  function currentRepo(): StoreRepoRef {
    if (!selectedRepo.value) throw new Error('no store selected')
    return selectedRepo.value
  }

  async function saveToken(token: string): Promise<StoreTokenCheckResult | null> {
    return runValue('saveToken', async () => {
      const repo = currentRepo()
      const res = await storeApi.setToken(repo.owner, repo.repo, token)
      if (!alive()) return res
      tokenCheck.value = res
      const next = await storeApi.getOverview(repo.owner, repo.repo)
      if (alive()) applyOverview(next, false)
      return res
    })
  }

  async function removeToken(): Promise<boolean> {
    const ok = await runValue('removeToken', async () => {
      const repo = currentRepo()
      await storeApi.deleteToken(repo.owner, repo.repo)
      if (!alive()) return false
      tokenCheck.value = null
      const next = await storeApi.getOverview(repo.owner, repo.repo)
      if (alive()) applyOverview(next, false)
      return true
    })
    return ok === true
  }

  async function verifyToken(): Promise<StoreTokenCheckResult | null> {
    return runValue('checkToken', async () => {
      const repo = currentRepo()
      const res = await storeApi.checkToken(repo.owner, repo.repo)
      if (alive()) tokenCheck.value = res
      return res
    })
  }

  function sync(): Promise<StoreOverview | null> {
    return runOverview('sync', (repo) => storeApi.syncStore(repo.owner, repo.repo))
  }

  async function streamPush(
    owner: string,
    repo: string,
    initialProgress: storeApi.StoreIpaProgress,
    runStream: (
      onProgress: (progress: storeApi.StoreIpaProgress) => void,
      signal: AbortSignal,
    ) => Promise<StoreOverview>,
  ): Promise<StoreOverview | null> {
    const slug = `${owner}/${repo}`
    return runValue('push', async () => {
      pushController?.abort()
      const controller = new AbortController()
      pushController = controller
      pushProgress.value = initialProgress
      try {
        const next = await runStream((prog) => {
          if (alive() && selectedSlug.value === slug) pushProgress.value = prog
        }, controller.signal)
        if (alive() && selectedSlug.value === slug) applyOverview(next, true, false)
        return next
      } catch (err) {
        if (!alive() || isAbort(err)) return null
        const fresh = await storeApi.getOverview(owner, repo).catch(() => null)
        if (fresh && alive() && selectedSlug.value === slug) applyOverview(fresh, false, false)
        throw err
      } finally {
        if (pushController === controller) pushController = null
        if (alive()) pushProgress.value = null
      }
    })
  }

  function attachPush(
    owner: string,
    repo: string,
    status: StorePushStatus,
  ): Promise<StoreOverview | null> {
    return streamPush(owner, repo, pushStatusToProgress(status), (onProgress, signal) =>
      storeApi.watchPush(owner, repo, onProgress, signal),
    )
  }

  async function pushDraft(): Promise<StoreOverview | null> {
    const repo = selectedRepo.value
    if (!repo) return null
    return streamPush(repo.owner, repo.repo, { stage: 'syncing' }, (onProgress, signal) =>
      storeApi.pushDraft(repo.owner, repo.repo, onProgress, signal),
    )
  }

  function removeVersion(bundleId: string, cdHash: string): Promise<StoreOverview | null> {
    return runOverview('removeVersion', (repo) =>
      storeApi.removeVersion(repo.owner, repo.repo, bundleId, cdHash),
    )
  }

  async function uploadIcon(blob: Blob): Promise<StoreIconUploadResult | null> {
    return runValue('uploadIcon', async () => {
      const repo = currentRepo()
      return storeApi.uploadIcon(repo.owner, repo.repo, blob)
    })
  }

  function saveCategory(
    req: StoreCategorySaveRequest,
    options?: ActionRunOptions,
  ): Promise<StoreOverview | null> {
    return runOverview(
      'saveCategory',
      (repo) => storeApi.saveCategory(repo.owner, repo.repo, req),
      options,
    )
  }

  function deleteCategory(id: string, options?: ActionRunOptions): Promise<StoreOverview | null> {
    return runOverview(
      'deleteCategory',
      (repo) => storeApi.deleteCategory(repo.owner, repo.repo, id),
      options,
    )
  }

  function saveProduct(
    req: StoreProductSaveRequest,
    options?: ActionRunOptions,
  ): Promise<StoreOverview | null> {
    return runOverview(
      'saveProduct',
      (repo) => storeApi.saveProduct(repo.owner, repo.repo, req),
      options,
    )
  }

  function deleteProduct(id: string): Promise<StoreOverview | null> {
    return runOverview('deleteProduct', (repo) => storeApi.deleteProduct(repo.owner, repo.repo, id))
  }

  function saveTag(req: StoreTagSaveRequest): Promise<StoreOverview | null> {
    return runOverview('saveTag', (repo) => storeApi.saveTag(repo.owner, repo.repo, req))
  }

  function deleteTag(tagId: string): Promise<StoreOverview | null> {
    return runOverview('deleteTag', (repo) => storeApi.deleteTag(repo.owner, repo.repo, tagId))
  }

  function updateBundle(
    bundleId: string,
    req: StoreBundleUpdateRequest,
  ): Promise<StoreOverview | null> {
    return runOverview('updateBundle', (repo) =>
      storeApi.updateBundle(repo.owner, repo.repo, bundleId, req),
    )
  }

  function deleteBundle(bundleId: string): Promise<StoreOverview | null> {
    return runOverview('deleteBundle', (repo) =>
      storeApi.deleteBundle(repo.owner, repo.repo, bundleId),
    )
  }

  async function publish(): Promise<StorePublishResult | null> {
    return runValue('publish', async () => {
      const repo = currentRepo()
      const res = await storeApi.publishStore(repo.owner, repo.repo)
      if (!alive()) return res
      publishedResult.value = res
      const next = await storeApi.getOverview(repo.owner, repo.repo)
      if (alive()) applyOverview(next, false)
      return res
    })
  }

  function discardDraft(): Promise<StoreOverview | null> {
    return runOverview('discardDraft', (repo) => storeApi.discardDraft(repo.owner, repo.repo))
  }

  return {
    stores,
    selectedSlug,
    selectedRepo,
    overview,
    tokenCheck,
    publishedResult,
    loadingOverview,
    syncing,
    pushing,
    busy: action.busy,
    pushProgress,
    draftPathSet,
    bundles,
    products,
    categories,
    tags,
    bundleById,
    categoryById,
    tagById,
    productById,
    bundlesByProductId,
    bundlesByTagId,
    productsByTagId,
    bundlesByCategoryId,
    productsByCategoryId,
    countryUsageCounts,
    entityStatus,
    loadStores,
    selectStore,
    applyOverview,
    addStore,
    removeStore,
    saveToken,
    removeToken,
    verifyToken,
    sync,
    pushDraft,
    removeVersion,
    uploadIcon,
    saveCategory,
    deleteCategory,
    saveProduct,
    deleteProduct,
    saveTag,
    deleteTag,
    updateBundle,
    deleteBundle,
    publish,
    discardDraft,
  }
}
