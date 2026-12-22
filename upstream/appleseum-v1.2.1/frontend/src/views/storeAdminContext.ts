import { inject, provide, type InjectionKey } from 'vue'
import type { StoreAdminState } from '../composables/useStoreAdmin.ts'

const storeAdminKey: InjectionKey<StoreAdminState> = Symbol('storeAdmin')

export function provideStoreAdmin(store: StoreAdminState) {
  provide(storeAdminKey, store)
}

export function useStoreAdminContext(): StoreAdminState {
  const store = inject(storeAdminKey, null)
  if (!store) throw new Error('useStoreAdminContext called outside StoreAdminView')
  return store
}
