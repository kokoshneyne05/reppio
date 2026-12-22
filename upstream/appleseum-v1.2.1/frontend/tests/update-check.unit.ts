import assert from 'node:assert/strict'
import { test } from 'node:test'
import {
  createUpdateDismissal,
  dismissTtlMs,
  updateGuideUrl,
} from '../src/composables/updateCheck.ts'

test('updateGuideUrl matches interface language', () => {
  assert.equal(
    updateGuideUrl('ru'),
    'https://github.com/hyperion-cs/appleseum/blob/main/README_RU.md#3.4-updates',
  )
  assert.equal(updateGuideUrl('en'), 'https://github.com/hyperion-cs/appleseum#3.4-updates')
})

test('createUpdateDismissal suppresses same version for 24h and keeps newer visible', () => {
  const values = new Map<string, string>()
  const storage = {
    getItem: (key: string) => values.get(key) ?? null,
    setItem: (key: string, value: string) => {
      values.set(key, value)
    },
  }
  const dismissal = createUpdateDismissal(storage)
  const start = 1_700_000_000_000

  assert.equal(dismissal.isDismissed('1.3.0', start), false)

  dismissal.dismiss('1.3.0', start)
  assert.equal(dismissal.isDismissed('1.3.0', start + 1_000), true)
  assert.equal(dismissal.isDismissed('1.3.0', start + dismissTtlMs - 1), true)
  assert.equal(dismissal.isDismissed('1.4.0', start + 1_000), false)
  assert.equal(dismissal.isDismissed('1.3.0', start + dismissTtlMs), false)
})

test('createUpdateDismissal handles malformed JSON and throwing storage', () => {
  const malformed = createUpdateDismissal({
    getItem: () => '{bad json',
    setItem: () => {},
  })
  assert.equal(malformed.isDismissed('1.3.0', 1_000), false)

  const blocked = createUpdateDismissal({
    getItem: () => {
      throw new Error('blocked')
    },
    setItem: () => {
      throw new Error('blocked')
    },
  })
  assert.equal(blocked.isDismissed('1.3.0', 1_000), false)
  assert.doesNotThrow(() => blocked.dismiss('1.3.0', 1_000))
  assert.equal(blocked.isDismissed('1.3.0', 2_000), true)
})
