import { api } from '../api/http.ts'

export async function unbindPackages(
  ids: readonly string[],
  ignoreErrors = false,
): Promise<number> {
  let unbound = 0
  for (const id of ids) {
    try {
      await api.post('/library/unbind/' + id)
      unbound += 1
    } catch (e) {
      if (!ignoreErrors) throw e
    }
  }
  return unbound
}
