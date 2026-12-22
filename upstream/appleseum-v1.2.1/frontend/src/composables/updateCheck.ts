import { onScopeDispose, ref, watch } from 'vue'
import { api } from '../api/http.ts'
import { productName, repositoryUrl, type Language, type UpdateStatus } from '../api/types.ts'
import { browserStorage, demoEnabled } from '../platform/browser.ts'
import { useAlive } from './lifetime.ts'

const storageKey = productName + '.updateDismissed'
export const dismissTtlMs = 24 * 60 * 60 * 1_000
const checkIntervalMs = 60 * 60 * 1_000

interface DismissalRecord {
  version: string
  until: number
}

export function updateGuideUrl(lang: Language): string {
  return lang === 'ru'
    ? `${repositoryUrl}/blob/main/README_RU.md#3.4-updates`
    : `${repositoryUrl}#3.4-updates`
}

export function createUpdateDismissal(
  storage: Pick<Storage, 'getItem' | 'setItem'> = browserStorage,
) {
  let memory: DismissalRecord | null = null

  function read(): DismissalRecord | null {
    try {
      const raw = storage.getItem(storageKey)
      if (!raw) return memory
      const parsed = JSON.parse(raw) as Partial<DismissalRecord> | null
      if (
        !parsed ||
        typeof parsed.version !== 'string' ||
        parsed.version === '' ||
        typeof parsed.until !== 'number' ||
        !Number.isFinite(parsed.until)
      ) {
        return null
      }
      return { version: parsed.version, until: parsed.until }
    } catch {
      return memory
    }
  }

  function write(record: DismissalRecord): void {
    memory = record
    try {
      storage.setItem(storageKey, JSON.stringify(record))
    } catch {}
  }

  return {
    isDismissed(version: string, now = Date.now()): boolean {
      const record = read()
      return record !== null && record.version === version && now < record.until
    },

    dismiss(version: string, now = Date.now()): void {
      if (!version) return
      write({ version, until: now + dismissTtlMs })
    },
  }
}

export function useUpdateCheck(eligible: () => boolean) {
  const availableUpdate = ref<UpdateStatus | null>(null)
  if (demoEnabled) {
    return {
      availableUpdate,
      close: () => {
        availableUpdate.value = null
      },
      postpone: () => {
        availableUpdate.value = null
      },
    }
  }

  const alive = useAlive()
  const dismissal = createUpdateDismissal()
  let timer: ReturnType<typeof setInterval> | undefined
  let inFlight = false

  function stopTimer() {
    if (timer !== undefined) {
      clearInterval(timer)
      timer = undefined
    }
  }

  async function check() {
    if (inFlight || !eligible()) return
    inFlight = true
    try {
      const status = await api.get<UpdateStatus>('/update')
      if (!alive() || !eligible()) return
      if (
        status.available &&
        status.latestVersion &&
        !dismissal.isDismissed(status.latestVersion)
      ) {
        availableUpdate.value = status
      } else {
        availableUpdate.value = null
      }
    } catch {
    } finally {
      inFlight = false
    }
  }

  watch(
    eligible,
    (active) => {
      if (active) {
        if (timer === undefined) {
          timer = setInterval(check, checkIntervalMs)
        }
        void check()
      } else {
        stopTimer()
        availableUpdate.value = null
      }
    },
    { immediate: true },
  )

  onScopeDispose(stopTimer)

  function close() {
    availableUpdate.value = null
  }

  function postpone() {
    const version = availableUpdate.value?.latestVersion
    if (version) dismissal.dismiss(version)
    availableUpdate.value = null
  }

  return { availableUpdate, close, postpone }
}
