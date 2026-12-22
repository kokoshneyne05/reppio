import type { StoreIpaProgress } from '../api/storeAdmin.ts'
import type { LocalizedText } from '../api/types.ts'
import { bytes } from '../i18n/format.ts'
import { t } from '../i18n/index.ts'
import type { StoreEntityStatus } from '../composables/useStoreAdmin.ts'
import type { BatchIpaItem } from '../composables/useStoreAddBatch.ts'
import './storeAdmin.css'

export function splitLocalizedName(name?: LocalizedText): {
  en: string
  ru: string
  extra: Record<string, string>
} {
  if (!name) return { en: '', ru: '', extra: {} }
  const extra: Record<string, string> = {}
  for (const [key, value] of Object.entries(name)) {
    if (key !== 'en' && key !== 'ru' && value) extra[key] = value
  }
  return {
    en: name.en ?? '',
    ru: name.ru ?? '',
    extra,
  }
}

export function buildLocalizedName(
  en: string,
  ru: string,
  extra: Record<string, string> = {},
): LocalizedText {
  const out: LocalizedText = { ...extra }
  const trimmedEn = en.trim()
  const trimmedRu = ru.trim()
  if (trimmedEn) out.en = trimmedEn
  if (trimmedRu) out.ru = trimmedRu
  return out
}

export function formatStoreProgress(prog: StoreIpaProgress): string {
  const details = prog.total ? `${bytes(prog.sent ?? 0)} / ${bytes(prog.total)}` : ''
  switch (prog.stage) {
    case 'transferring':
      return t.value.storeProgressTransferring(prog.percent ?? 0, details)
    case 'checking':
      return t.value.storeCheckLoading
    case 'syncing':
      return t.value.storeProgressSyncing
    case 'preparing':
      return t.value.storeProgressPreparing
    case 'uploading':
      return prog.fileIndex !== undefined
        ? t.value.storeProgressUploadingFile(
            prog.fileIndex,
            prog.fileCount ?? 1,
            prog.percent ?? 0,
            details,
          )
        : t.value.storeProgressUploading(prog.percent ?? 0, details)
    case 'updating':
    case 'done':
      return t.value.storeProgressUpdating
  }
}

export function formatAliasesPreview(aliases: readonly string[] | undefined, max = 3): string {
  if (!aliases?.length) return t.value.noValue
  const head = aliases.slice(0, max).join(', ')
  return aliases.length > max ? `${head} ${t.value.andMore(aliases.length - max)}` : head
}

export function formatNamesPreview(names: readonly string[], max = 2): string {
  const count = t.value.itemCount(names.length)
  if (!names.length) return count
  const head = names.slice(0, max).join(', ')
  return names.length > max
    ? `${count}: ${head} ${t.value.andMore(names.length - max)}`
    : `${count}: ${head}`
}

export function hasBatchItemWarnings(item: BatchIpaItem): boolean {
  return Boolean(item.checkResult?.warnings.length || item.checkResult?.needsRepack)
}

export function batchItemStatusLabel(item: BatchIpaItem, includeProgress = false): string {
  switch (item.status) {
    case 'queued':
      return t.value.storeBatchStatusQueued
    case 'checking':
      return includeProgress &&
        item.progress?.stage === 'transferring' &&
        item.progress.percent !== undefined
        ? `${t.value.storeBatchStatusChecking} ${item.progress.percent}%`
        : t.value.storeBatchStatusChecking
    case 'valid':
      return hasBatchItemWarnings(item)
        ? t.value.storeBatchStatusWarning
        : t.value.storeBatchStatusReady
    case 'duplicate_version':
      return t.value.storeBatchStatusDuplicate
    case 'invalid':
    case 'add_failed':
      return t.value.storeBatchStatusError
    case 'adding':
      return includeProgress && item.progress?.percent !== undefined
        ? `${t.value.storeBatchStatusAdding} ${item.progress.percent}%`
        : t.value.storeBatchStatusAdding
    case 'added':
      return t.value.storeBatchStatusAdded
  }
}

export function batchItemStatusClass(item: BatchIpaItem): string {
  switch (item.status) {
    case 'valid':
      return hasBatchItemWarnings(item) ? 'warning' : 'status-ok'
    case 'added':
      return 'status-ok'
    case 'duplicate_version':
      return 'warning'
    case 'invalid':
    case 'add_failed':
      return 'status-bad'
    default:
      return ''
  }
}

export function storeEntityStatusLabel(status: StoreEntityStatus): string {
  switch (status) {
    case 'added':
      return t.value.storeStatusAdded
    case 'updated':
      return t.value.storeStatusUpdated
    case 'published':
      return t.value.storeStatusPublished
  }
}

export function storeEntityStatusClass(status: StoreEntityStatus): string {
  switch (status) {
    case 'added':
      return 'status-ok'
    case 'updated':
      return 'warning'
    case 'published':
      return ''
  }
}
