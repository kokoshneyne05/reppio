import { ref } from 'vue'

export function useSequentialDelete() {
  const confirmOpen = ref(false)
  const pendingIds = ref<string[]>([])
  const deleting = ref(false)

  function requestDelete(ids: Iterable<string>) {
    const next = [...ids].filter(Boolean)
    if (!next.length) return
    pendingIds.value = next
    confirmOpen.value = true
  }

  function closeConfirm() {
    if (deleting.value) return
    confirmOpen.value = false
    pendingIds.value = []
  }

  async function confirmDelete(
    removeOne: (id: string) => Promise<boolean>,
    onDone?: () => void,
  ): Promise<boolean> {
    if (deleting.value || !pendingIds.value.length) return false
    deleting.value = true
    try {
      for (const id of [...pendingIds.value]) {
        if (!(await removeOne(id))) return false
      }
      confirmOpen.value = false
      pendingIds.value = []
      onDone?.()
      return true
    } finally {
      deleting.value = false
    }
  }

  return {
    confirmOpen,
    pendingIds,
    deleting,
    requestDelete,
    closeConfirm,
    confirmDelete,
  }
}
