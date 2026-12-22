import { computed, onBeforeUnmount, ref } from 'vue'
import { apiErrorCode, isAbort } from '../api/errors.ts'
import { api } from '../api/http.ts'
import type {
  StoreAppVersions,
  StoreVersionOption,
  StoreVersionsRequest,
  StoreVersionsResult,
} from '../api/types.ts'
import { useLatest } from './lifetime.ts'
import { t } from '../i18n/index.ts'
import { deviceOs, osCompatibility, type OsCompatibility } from '../platform/device.ts'

export type AnnotatedStoreVersion = StoreVersionOption & {
  compatibility: OsCompatibility
}

export function useStoreVersions() {
  const latest = useLatest()
  const currentOs = deviceOs(navigator.userAgent, navigator.maxTouchPoints)
  const apps = ref<StoreAppVersions[]>([])
  const loading = ref(false)
  const errorCode = ref('')
  let controller: AbortController | null = null

  function abort() {
    controller?.abort()
    controller = null
  }

  onBeforeUnmount(abort)

  const compatibilityTitles = computed<Record<OsCompatibility, string | undefined>>(() => ({
    compatible: t.value.osCompatible,
    incompatible: t.value.osIncompatible,
    unknown: undefined,
  }))

  function decorate(versions: readonly StoreVersionOption[] | undefined): AnnotatedStoreVersion[] {
    return (versions ?? []).map((ver) => ({
      ...ver,
      compatibility: osCompatibility(ver.minimumOs, currentOs),
    }))
  }

  async function fetchVersions(
    storeId: string,
    ids: string[],
    onReset?: () => void,
  ): Promise<StoreAppVersions[] | null> {
    abort()
    const current = latest.start()
    loading.value = true
    errorCode.value = ''
    apps.value = []
    onReset?.()
    if (!ids.length) {
      loading.value = false
      return []
    }
    const nextController = new AbortController()
    controller = nextController
    try {
      const res = await api.post<StoreVersionsResult>(
        '/store/versions',
        { storeId, ids } satisfies StoreVersionsRequest,
        nextController.signal,
      )
      if (!current()) return null
      apps.value = res.apps
      return res.apps
    } catch (e) {
      if (!current() || isAbort(e)) return null
      errorCode.value = apiErrorCode(e)
      return null
    } finally {
      if (controller === nextController) controller = null
      if (current()) loading.value = false
    }
  }

  return {
    apps,
    loading,
    errorCode,
    compatibilityTitles,
    decorate,
    fetchVersions,
    abort,
  }
}
