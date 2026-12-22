import { productName } from '../api/types.ts'
import { browserStorage } from '../platform/browser.ts'

export const adminDraftStoreId = 'local/draft'

const storageKey = productName + '.storeSource'
const storeIdRe = /^[A-Za-z0-9._-]+\/[A-Za-z0-9._-]+$/

// Persists the selected store source (including 'local/draft' for the active admin draft).
export function readStoreSource(): string {
  try {
    const raw = browserStorage.getItem(storageKey)?.trim() ?? ''
    return raw.length <= 128 && storeIdRe.test(raw) ? raw : ''
  } catch {
    return ''
  }
}

export function writeStoreSource(storeId: string): void {
  try {
    const clean = storeId.trim()
    if (!clean || clean.length > 128 || !storeIdRe.test(clean)) {
      browserStorage.removeItem(storageKey)
      return
    }
    browserStorage.setItem(storageKey, clean)
  } catch {}
}
