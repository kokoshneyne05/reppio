import { productName } from '../api/types.ts'
import { browserStorage } from '../platform/browser.ts'

export type CatalogSection = 'appstore' | 'store'

const storageKey = productName + '.catalogSection'

// Blocked browser storage loses persistence while keeping the active tab in memory.
export function readCatalogSection(): CatalogSection {
  try {
    return browserStorage.getItem(storageKey) === 'appstore' ? 'appstore' : 'store'
  } catch {
    return 'store'
  }
}

export function writeCatalogSection(section: CatalogSection): void {
  try {
    browserStorage.setItem(storageKey, section)
  } catch {}
}
