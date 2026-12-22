import assert from 'node:assert/strict'
import { test, type TestContext } from 'node:test'
import { readTableSort, writeTableSort } from '../src/composables/tableSortStorage.ts'
import { useClientTable } from '../src/composables/useClientTable.ts'

function mockStorage(t: TestContext) {
  const values = new Map<string, string>()
  const overrides = {
    window: { matchMedia: () => ({ matches: false }) },
    localStorage: {
      getItem: (key: string) => values.get(key) ?? null,
      setItem: (key: string, value: string) => values.set(key, value),
      removeItem: (key: string) => values.delete(key),
    },
  }
  for (const [name, value] of Object.entries(overrides)) {
    const previous = Object.getOwnPropertyDescriptor(globalThis, name)
    Object.defineProperty(globalThis, name, { value, configurable: true })
    t.after(() => {
      if (previous) Object.defineProperty(globalThis, name, previous)
      else Reflect.deleteProperty(globalThis, name)
    })
  }
  return { values, storage: overrides.localStorage }
}

test('readTableSort and writeTableSort round-trip per store admin resource and ignore invalid data', (t) => {
  const { values, storage } = mockStorage(t)

  for (const resource of ['storeApps', 'storeProducts', 'storeCategories', 'storeTags'] as const) {
    assert.equal(readTableSort(resource), null)
    writeTableSort(resource, { sort: 'status', direction: 'desc' })
    assert.deepEqual(readTableSort(resource, ['name', 'status']), {
      sort: 'status',
      direction: 'desc',
    })
    assert.equal(readTableSort(resource, ['name', 'country']), null)
  }

  for (const raw of [
    '',
    '{',
    '[]',
    '{"sort":"","direction":"asc"}',
    '{"sort":"name","direction":"up"}',
  ]) {
    values.set('appleseum.tableSort.storeProducts', raw)
    assert.equal(readTableSort('storeProducts'), null)
  }

  storage.getItem = () => {
    throw new Error('blocked')
  }
  storage.setItem = () => {
    throw new Error('blocked')
  }
  assert.doesNotThrow(() => writeTableSort('storeApps', { sort: 'name', direction: 'asc' }))
  assert.equal(readTableSort('storeApps'), null)
})

test('useClientTable with persistSort keeps independent sort choices across tab remounts', (t) => {
  mockStorage(t)
  const items = [
    { id: '1', name: 'Alpha', status: 'published' },
    { id: '2', name: 'Beta', status: 'added' },
  ]
  const sortBy = (a: (typeof items)[number], b: (typeof items)[number], key: string, dir: 1 | -1) =>
    (key === 'status' ? a.status.localeCompare(b.status) : a.name.localeCompare(b.name)) * dir

  const firstProducts = useClientTable({
    items: () => items,
    getId: (item) => item.id,
    pageSizeKey: 'storeProducts',
    defaultSort: 'name',
    defaultDirection: 'asc',
    persistSort: true,
    validSortKeys: () => ['name', 'country', 'status'],
    sortBy,
  })
  assert.equal(firstProducts.sort.value, 'name')
  assert.equal(firstProducts.direction.value, 'asc')

  firstProducts.changeSort('status')
  assert.equal(firstProducts.sort.value, 'status')
  assert.equal(firstProducts.direction.value, 'asc')
  firstProducts.changeSort('status')
  assert.equal(firstProducts.direction.value, 'desc')

  // Switching to Bundles starts with its own defaults and writes only its own key.
  const bundles = useClientTable({
    items: () => items,
    getId: (item) => item.id,
    pageSizeKey: 'storeApps',
    defaultSort: 'name',
    defaultDirection: 'asc',
    persistSort: true,
    validSortKeys: () => ['name', 'product', 'versions', 'status'],
    sortBy,
  })
  assert.equal(bundles.sort.value, 'name')
  assert.equal(bundles.direction.value, 'asc')
  bundles.changeSort('versions')
  assert.equal(bundles.direction.value, 'desc')

  // Returning to Products restores the persisted status desc sort.
  const secondProducts = useClientTable({
    items: () => items,
    getId: (item) => item.id,
    pageSizeKey: 'storeProducts',
    defaultSort: 'name',
    defaultDirection: 'asc',
    persistSort: true,
    validSortKeys: () => ['name', 'country', 'status'],
    sortBy,
  })
  assert.equal(secondProducts.sort.value, 'status')
  assert.equal(secondProducts.direction.value, 'desc')

  // Unknown persisted sort keys fall back to the table defaults.
  const narrowedProducts = useClientTable({
    items: () => items,
    getId: (item) => item.id,
    pageSizeKey: 'storeProducts',
    defaultSort: 'name',
    defaultDirection: 'asc',
    persistSort: true,
    validSortKeys: () => ['name'],
    sortBy,
  })
  assert.equal(narrowedProducts.sort.value, 'name')
  assert.equal(narrowedProducts.direction.value, 'asc')
})
