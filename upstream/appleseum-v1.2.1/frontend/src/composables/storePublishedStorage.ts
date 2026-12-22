import { productName } from '../api/types.ts'
import { browserStorage } from '../platform/browser.ts'

const storageKey = productName + '.storeShowPublished'

// Persists whether the optional "Published" column is shown in the store catalog table.
export function readStoreShowPublished(): boolean {
  try {
    return browserStorage.getItem(storageKey) === '1'
  } catch {
    return false
  }
}

export function writeStoreShowPublished(show: boolean): void {
  try {
    if (show) {
      browserStorage.setItem(storageKey, '1')
    } else {
      browserStorage.removeItem(storageKey)
    }
  } catch {}
}
