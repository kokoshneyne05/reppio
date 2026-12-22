import { computed, onScopeDispose, ref } from 'vue'
import { apiErrorCode, isAbort } from '../api/errors.ts'
import * as storeApi from '../api/storeAdmin.ts'
import type {
  Bundle,
  LibraryItem,
  StoreAddOptions,
  StoreCheckResult,
  StoreOverview,
} from '../api/types.ts'
import { useAlive } from './lifetime.ts'

type BatchItemStatus =
  | 'queued'
  | 'checking'
  | 'valid'
  | 'duplicate_version'
  | 'invalid'
  | 'adding'
  | 'added'
  | 'add_failed'

export interface BatchIpaItem {
  key: string
  source: 'upload' | 'library'
  file?: File
  libraryItem?: LibraryItem
  label: string
  size: number
  status: BatchItemStatus
  progress: storeApi.StoreIpaProgress | null
  checkResult: StoreCheckResult | null
  errorCode: string
  allowSameVersion: boolean
  hadServerVersionDuplicate: boolean
  batchDuplicateKind: '' | 'cd_hash' | 'version'
  productId: string
  country: string
  categoryIds: string[]
  tagIds: string[]
  metaResolved?: boolean
}

interface UseStoreAddBatchOptions {
  owner: () => string
  repo: () => string
  bundles: () => Bundle[]
  onOverview: (next: StoreOverview) => void
}

function fileBatchKey(file: File): string {
  return `upload:${file.name}:${file.size}:${file.lastModified}`
}

function libraryBatchKey(id: string): string {
  return `library:${id}`
}

function isIpaFile(file: File): boolean {
  return file.name.toLowerCase().endsWith('.ipa')
}

function versionIdentity(res: StoreCheckResult): string {
  return `${res.bundleId}\0${res.version}\0${res.build}`
}

// Manages sequential multi-IPA validation and draft staging for StoreAddIpaDialog.
export function useStoreAddBatch(opts: UseStoreAddBatchOptions) {
  const alive = useAlive()
  const items = ref<BatchIpaItem[]>([])
  const checking = ref(false)
  const submitting = ref(false)
  const submitIndex = ref(0)
  const submitTotal = ref(0)
  let activeController: AbortController | null = null

  onScopeDispose(() => {
    activeController?.abort()
    activeController = null
  })

  const activeItem = computed(
    () =>
      items.value.find((item) => item.status === 'checking' || item.status === 'adding') ?? null,
  )
  const validCount = computed(() => items.value.filter((item) => item.status === 'valid').length)
  const pendingCount = computed(
    () =>
      items.value.filter((item) => item.status === 'queued' || item.status === 'checking').length,
  )
  const errorCount = computed(
    () =>
      items.value.filter(
        (item) =>
          item.status === 'invalid' ||
          item.status === 'duplicate_version' ||
          item.status === 'add_failed',
      ).length,
  )

  function reconcileBatchDuplicates() {
    const seenCdHash = new Set<string>()
    const seenVersion = new Set<string>()

    for (const item of items.value) {
      if (item.status !== 'added' || !item.checkResult) continue
      if (item.checkResult.cdHash) seenCdHash.add(item.checkResult.cdHash)
      if (item.checkResult.bundleId) seenVersion.add(versionIdentity(item.checkResult))
    }

    for (const item of items.value) {
      if (
        item.status === 'queued' ||
        item.status === 'checking' ||
        item.status === 'adding' ||
        item.status === 'added' ||
        item.status === 'add_failed'
      ) {
        continue
      }
      const res = item.checkResult
      if (!res) {
        item.status = 'invalid'
        item.batchDuplicateKind = ''
        continue
      }
      if (!res.valid && res.duplicateKind === 'version' && !item.allowSameVersion) {
        item.status = 'duplicate_version'
        item.batchDuplicateKind = ''
        continue
      }
      if (!res.valid) {
        item.status = 'invalid'
        item.batchDuplicateKind = ''
        continue
      }
      if (res.cdHash && seenCdHash.has(res.cdHash)) {
        item.status = 'invalid'
        item.batchDuplicateKind = 'cd_hash'
        continue
      }
      const vKey = versionIdentity(res)
      if (res.bundleId && seenVersion.has(vKey) && !item.allowSameVersion) {
        item.status = 'duplicate_version'
        item.batchDuplicateKind = 'version'
        continue
      }
      item.status = 'valid'
      item.batchDuplicateKind = ''
      if (res.cdHash) seenCdHash.add(res.cdHash)
      if (res.bundleId) seenVersion.add(vKey)
    }
  }

  let checkPromise: Promise<void> | null = null

  function drainCheckQueue(): Promise<void> {
    if (checkPromise) return checkPromise
    checkPromise = (async () => {
      checking.value = true
      try {
        while (alive()) {
          const next = items.value.find((item) => item.status === 'queued')
          if (!next) break
          next.status = 'checking'
          next.errorCode = ''
          next.batchDuplicateKind = ''
          next.progress =
            next.source === 'upload'
              ? { stage: 'transferring', percent: 0, sent: 0, total: next.size }
              : { stage: 'checking' }

          const controller = new AbortController()
          activeController = controller
          try {
            const owner = opts.owner()
            const repo = opts.repo()
            const res =
              next.source === 'upload' && next.file
                ? await storeApi.checkUploadIpa(
                    owner,
                    repo,
                    next.file,
                    next.allowSameVersion,
                    (prog) => {
                      if (alive() && next.status === 'checking') next.progress = prog
                    },
                    controller.signal,
                  )
                : next.libraryItem
                  ? await storeApi.checkLibraryIpa(
                      owner,
                      repo,
                      next.libraryItem.id,
                      next.allowSameVersion,
                      controller.signal,
                    )
                  : null
            if (!alive()) break
            if (!items.value.includes(next)) continue
            next.checkResult = res
            if (res?.duplicateKind === 'version') {
              next.hadServerVersionDuplicate = true
            }
            if (res?.bundleId && !next.metaResolved) {
              const peer = items.value.find(
                (entry) =>
                  entry.key !== next.key &&
                  entry.status !== 'added' &&
                  entry.checkResult?.bundleId === res.bundleId &&
                  entry.metaResolved,
              )
              if (peer) {
                next.productId = peer.productId
                next.country = peer.productId ? '' : peer.country
                next.categoryIds = peer.productId ? [] : [...peer.categoryIds]
                next.tagIds = [...peer.tagIds]
              } else {
                const existing = opts.bundles().find((bundle) => bundle.id === res.bundleId)
                next.productId = existing?.productId ?? ''
                next.country = next.productId ? '' : (existing?.country ?? '')
                next.categoryIds = next.productId ? [] : [...(existing?.categories ?? [])]
                next.tagIds = [...(existing?.tags ?? [])]
              }
              next.metaResolved = true
            }
            next.progress = null
            next.status = res?.valid ? 'valid' : 'invalid'
            reconcileBatchDuplicates()
          } catch (error) {
            if (!alive() || isAbort(error)) break
            if (!items.value.includes(next)) continue
            next.checkResult = null
            next.errorCode = apiErrorCode(error)
            next.status = 'invalid'
            next.progress = null
          } finally {
            if (activeController === controller) activeController = null
          }
        }
      } finally {
        if (alive()) checking.value = false
        checkPromise = null
      }
    })()
    return checkPromise
  }

  function enqueueFiles(files: File[]) {
    if (submitting.value) return
    let added = false
    for (const file of files) {
      if (!isIpaFile(file)) continue
      const key = fileBatchKey(file)
      if (items.value.some((item) => item.key === key)) continue
      items.value.push({
        key,
        source: 'upload',
        file,
        label: file.name,
        size: file.size,
        status: 'queued',
        progress: null,
        checkResult: null,
        errorCode: '',
        allowSameVersion: false,
        hadServerVersionDuplicate: false,
        batchDuplicateKind: '',
        productId: '',
        country: '',
        categoryIds: [],
        tagIds: [],
      })
      added = true
    }
    if (added) void drainCheckQueue()
  }

  function hasLibraryItem(id: string): boolean {
    const key = libraryBatchKey(id)
    return items.value.some((item) => item.key === key)
  }

  function toggleLibraryItem(item: LibraryItem) {
    if (submitting.value) return
    const key = libraryBatchKey(item.id)
    const existing = items.value.find((entry) => entry.key === key)
    if (existing) {
      if (
        existing.status === 'checking' ||
        existing.status === 'adding' ||
        existing.status === 'added'
      ) {
        return
      }
      items.value = items.value.filter((entry) => entry.key !== key)
      reconcileBatchDuplicates()
      return
    }
    items.value.push({
      key,
      source: 'library',
      libraryItem: item,
      label: item.name,
      size: item.size,
      status: 'queued',
      progress: null,
      checkResult: null,
      errorCode: '',
      allowSameVersion: false,
      hadServerVersionDuplicate: false,
      batchDuplicateKind: '',
      productId: '',
      country: '',
      categoryIds: [],
      tagIds: [],
    })
    void drainCheckQueue()
  }

  function removeItems(keys: Iterable<string>) {
    if (submitting.value) return
    const toRemove = new Set(keys)
    if (!toRemove.size) return
    items.value = items.value.filter(
      (item) => !toRemove.has(item.key) || item.status === 'checking' || item.status === 'adding',
    )
    reconcileBatchDuplicates()
  }

  function clearNonActive() {
    if (submitting.value) return
    items.value = items.value.filter(
      (item) => item.status === 'checking' || item.status === 'adding',
    )
    reconcileBatchDuplicates()
  }

  function toggleAllowSameVersion(key: string) {
    if (submitting.value) return
    const item = items.value.find((entry) => entry.key === key)
    if (
      !item ||
      item.status === 'checking' ||
      item.status === 'adding' ||
      item.status === 'added'
    ) {
      return
    }
    item.allowSameVersion = !item.allowSameVersion
    if (item.hadServerVersionDuplicate || item.checkResult?.duplicateKind === 'version') {
      item.status = 'queued'
      item.batchDuplicateKind = ''
      void drainCheckQueue()
    } else {
      reconcileBatchDuplicates()
    }
  }

  function propagateBundleMeta(target: BatchIpaItem, apply: (item: BatchIpaItem) => void) {
    const bid = target.checkResult?.bundleId
    if (!bid) return
    for (const item of items.value) {
      if (
        item.key !== target.key &&
        item.status !== 'added' &&
        item.checkResult?.bundleId === bid
      ) {
        apply(item)
      }
    }
  }

  function updateItemMeta(key: string, apply: (item: BatchIpaItem) => void) {
    if (submitting.value) return
    const target = items.value.find((entry) => entry.key === key)
    if (
      !target ||
      target.status === 'queued' ||
      target.status === 'checking' ||
      target.status === 'adding' ||
      target.status === 'added'
    ) {
      return
    }
    apply(target)
    target.metaResolved = true
    propagateBundleMeta(target, (item) => {
      apply(item)
      item.metaResolved = true
    })
  }

  function setItemProduct(key: string, productId: string) {
    const clean = productId.trim()
    updateItemMeta(key, (item) => {
      item.productId = clean
      if (clean) {
        item.country = ''
        item.categoryIds = []
      }
    })
  }

  function setItemCountry(key: string, country: string) {
    const clean = country.trim().toLowerCase()
    updateItemMeta(key, (item) => {
      item.country = clean
    })
  }

  function setItemCategories(key: string, categoryIds: string[]) {
    const clean = [...new Set(categoryIds.map((id) => id.trim()).filter(Boolean))]
    updateItemMeta(key, (item) => {
      item.categoryIds = [...clean]
    })
  }

  function setItemTags(key: string, tagIds: string[]) {
    const clean = [...new Set(tagIds.map((id) => id.trim()).filter(Boolean))]
    updateItemMeta(key, (item) => {
      item.tagIds = [...clean]
    })
  }

  async function submitAll(): Promise<{ addedCount: number; failedCount: number }> {
    if (submitting.value || checking.value) return { addedCount: 0, failedCount: 0 }
    const targets = items.value.filter((item) => item.status === 'valid')
    if (!targets.length) return { addedCount: 0, failedCount: 0 }

    submitting.value = true
    submitIndex.value = 0
    submitTotal.value = targets.length
    let added = 0
    let failed = 0

    try {
      const owner = opts.owner()
      const repo = opts.repo()
      for (const item of targets) {
        if (!alive()) break
        submitIndex.value += 1
        item.status = 'adding'
        item.errorCode = ''
        item.progress =
          item.source === 'upload'
            ? { stage: 'transferring', percent: 0, sent: 0, total: item.size }
            : { stage: 'preparing' }

        const addOpts: StoreAddOptions = {
          productId: item.productId,
          categoryIds: item.productId ? [] : [...item.categoryIds],
          tagIds: [...item.tagIds],
          country: item.productId ? '' : item.country,
          allowSameVersion: item.allowSameVersion,
        }

        const controller = new AbortController()
        activeController = controller
        try {
          const next =
            item.source === 'upload' && item.file
              ? await storeApi.addUploadIpa(
                  owner,
                  repo,
                  item.file,
                  addOpts,
                  (prog) => {
                    if (alive() && item.status === 'adding') item.progress = prog
                  },
                  controller.signal,
                )
              : item.libraryItem
                ? await storeApi.addLibraryIpa(
                    owner,
                    repo,
                    item.libraryItem.id,
                    addOpts,
                    (prog) => {
                      if (alive() && item.status === 'adding') item.progress = prog
                    },
                    controller.signal,
                  )
                : null
          if (!alive()) break
          if (next) {
            item.status = 'added'
            item.progress = null
            opts.onOverview(next)
            added += 1
          } else {
            item.status = 'add_failed'
            item.progress = null
            failed += 1
          }
        } catch (error) {
          if (!alive() || isAbort(error)) break
          item.status = 'add_failed'
          item.errorCode = apiErrorCode(error)
          item.progress = null
          failed += 1
        } finally {
          if (activeController === controller) activeController = null
        }
      }
      if (alive()) reconcileBatchDuplicates()
      return { addedCount: added, failedCount: failed }
    } finally {
      if (alive()) {
        submitting.value = false
        submitIndex.value = 0
        submitTotal.value = 0
      }
    }
  }

  return {
    items,
    checking,
    submitting,
    submitIndex,
    submitTotal,
    activeItem,
    validCount,
    pendingCount,
    errorCount,
    enqueueFiles,
    hasLibraryItem,
    toggleLibraryItem,
    removeItems,
    clearNonActive,
    toggleAllowSameVersion,
    setItemProduct,
    setItemCountry,
    setItemCategories,
    setItemTags,
    submitAll,
    whenChecked: () => checkPromise ?? Promise.resolve(),
  }
}
