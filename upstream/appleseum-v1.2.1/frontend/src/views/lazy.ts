export const loadProfile = () => import('./ProfileView.vue')

export const loadSettings = () => import('./SettingsView.vue')

export const loadDebug = () => import('./DebugView.vue')

export const loadStoreAdmin = () => import('./StoreAdminView.vue')

export const loadDownloadDialog = () => import('./DownloadDialog.vue')
export const loadStoreDownloadDialog = () => import('./StoreDownloadDialog.vue')

export const loadSharePrepareDialog = () => import('./SharePrepareDialog.vue')

export const loadPackageDetailsDialog = () => import('./PackageDetailsDialog.vue')
export const loadStoreAppDetailsDialog = () => import('./StoreAppDetailsDialog.vue')

export const loadLibraryVersionPickerDialog = () => import('./LibraryVersionPickerDialog.vue')

// Fetches a screen's code while the pointer is still on its way to the control.
export function warm(load: () => Promise<unknown>) {
  void load().catch(() => {})
}
