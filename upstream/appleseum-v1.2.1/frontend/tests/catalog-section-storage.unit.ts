import assert from 'node:assert/strict'
import { test, type TestContext } from 'node:test'
import {
  readCatalogSection,
  writeCatalogSection,
} from '../src/composables/catalogSectionStorage.ts'

function mockLocalStorage(t: TestContext, initial: Record<string, string> = {}, blocked = false) {
  const values = new Map<string, string>(Object.entries(initial))
  const previous = Object.getOwnPropertyDescriptor(globalThis, 'localStorage')
  Object.defineProperty(globalThis, 'localStorage', {
    configurable: true,
    value: {
      getItem: (key: string) => {
        if (blocked) throw new Error('blocked')
        return values.get(key) ?? null
      },

      setItem: (key: string, value: string) => {
        if (blocked) throw new Error('blocked')
        values.set(key, value)
      },

      removeItem: (key: string) => {
        if (blocked) throw new Error('blocked')
        values.delete(key)
      },
    },
  })
  t.after(() => {
    if (previous) Object.defineProperty(globalThis, 'localStorage', previous)
    else Reflect.deleteProperty(globalThis, 'localStorage')
  })
  return values
}

test('catalog section defaults to store when missing or invalid', (t) => {
  const values = mockLocalStorage(t)
  assert.equal(readCatalogSection(), 'store')
  values.set('appleseum.catalogSection', 'unknown')
  assert.equal(readCatalogSection(), 'store')
  values.set('appleseum.catalogSection', '')
  assert.equal(readCatalogSection(), 'store')
})

test('catalog section persists store and appstore under appleseum.catalogSection', (t) => {
  const values = mockLocalStorage(t)
  writeCatalogSection('store')
  assert.equal(values.get('appleseum.catalogSection'), 'store')
  assert.equal(readCatalogSection(), 'store')
  writeCatalogSection('appstore')
  assert.equal(values.get('appleseum.catalogSection'), 'appstore')
  assert.equal(readCatalogSection(), 'appstore')
})

test('blocked localStorage falls back to store without throwing', (t) => {
  mockLocalStorage(t, {}, true)
  assert.equal(readCatalogSection(), 'store')
  assert.doesNotThrow(() => writeCatalogSection('appstore'))
})
