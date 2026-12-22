import './httpEnvironment.ts'
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { effectScope, ref } from 'vue'
import { matchesSearch } from '../src/api/searchNorm.ts'
import { comparePinnedFirst } from '../src/api/storeSort.ts'
import { useClientPagination } from '../src/composables/useClientPagination.ts'
import { useClientTable } from '../src/composables/useClientTable.ts'

interface Item {
  id: string
  name: string
}

test('useClientTable clears hidden selections when toggling all under active search', () => {
  const scope = effectScope()
  try {
    scope.run(() => {
      const items = ref<Item[]>([
        { id: 'a', name: 'Alpha' },
        { id: 'b', name: 'Beta' },
      ])
      const table = useClientTable({
        items: () => items.value,
        getId: (item) => item.id,
        pageSizeKey: 'storeApps',
        filter: (item, q) => matchesSearch([item.name], q),
      })

      table.toggle('a')
      assert.deepEqual([...table.selected.value], ['a'])
      assert.equal(table.allFilteredSelected.value, false)
      assert.equal(table.someFilteredSelected.value, true)

      // Search hides 'a' and shows only 'b'. Header checkbox stays partial and clears everything.
      table.query.value = 'Beta'
      assert.equal(table.filtered.value.length, 1)
      assert.equal(table.allFilteredSelected.value, false)
      assert.equal(table.someFilteredSelected.value, true)

      table.toggleAll()
      assert.equal(table.selected.value.size, 0)
      assert.equal(table.someFilteredSelected.value, false)

      // Select hidden 'a', then search for 'zzz' (0 matching rows): toggleAll still clears 'a'.
      table.query.value = ''
      table.toggle('a')
      table.query.value = 'zzzz'
      assert.equal(table.filtered.value.length, 0)
      assert.equal(table.someFilteredSelected.value, true)
      table.toggleAll()
      assert.equal(table.selected.value.size, 0)
    })
  } finally {
    scope.stop()
  }
})

test('useClientTable enforces single selection when single is true', () => {
  const scope = effectScope()
  try {
    scope.run(() => {
      const items = ref<Item[]>([
        { id: 'a', name: 'Alpha' },
        { id: 'b', name: 'Beta' },
      ])
      const table = useClientTable({
        items: () => items.value,
        getId: (item) => item.id,
        pageSizeKey: 'storePickProducts',
        single: true,
      })

      table.toggle('a')
      assert.deepEqual([...table.selected.value], ['a'])
      table.toggle('b')
      assert.deepEqual([...table.selected.value], ['b'])
      table.toggle('b')
      assert.equal(table.selected.value.size, 0)

      table.toggleAll()
      assert.equal(table.selected.value.size, 0)

      table.toggle('a')
      table.toggleAll()
      assert.equal(table.selected.value.size, 0)
    })
  } finally {
    scope.stop()
  }
})

test('comparePinnedFirst keeps initially selected items on top across sort directions and toggles', () => {
  const scope = effectScope()
  try {
    scope.run(() => {
      const items = ref<Item[]>([
        { id: '1', name: 'Alpha' },
        { id: '2', name: 'Beta' },
        { id: '3', name: 'Delta' },
        { id: '4', name: 'Gamma' },
      ])
      const pinned = ref(new Set<string>(['4', '2']))
      const baseSort = (a: Item, b: Item, _sort: string, dir: 1 | -1) =>
        a.name.localeCompare(b.name) * dir
      const table = useClientTable({
        items: () => items.value,
        getId: (item) => item.id,
        pageSizeKey: 'storePickCategories',
        sortBy: (a, b, sort, dir) =>
          comparePinnedFirst(
            a,
            b,
            pinned.value,
            (item) => item.id,
            () => baseSort(a, b, sort, dir),
          ),
      })

      // Default asc: pinned (Beta, Gamma) first, then unpinned (Alpha, Delta).
      assert.deepEqual(
        table.sorted.value.map((item) => item.id),
        ['2', '4', '1', '3'],
      )

      // Flip to desc: pinned still stay on top, reversed within each group.
      table.changeSort('name')
      assert.deepEqual(
        table.sorted.value.map((item) => item.id),
        ['4', '2', '3', '1'],
      )

      // Toggling live selection does not jump rows under the cursor.
      table.toggle('1')
      table.toggle('2')
      assert.deepEqual(
        table.sorted.value.map((item) => item.id),
        ['4', '2', '3', '1'],
      )

      // Empty pinned set matches base comparator ordering.
      pinned.value = new Set()
      assert.deepEqual(
        table.sorted.value.map((item) => item.id),
        ['4', '3', '2', '1'],
      )
    })
  } finally {
    scope.stop()
  }
})

test('client pagination and client table jump to page 0 on navigate("first") from page 3+', () => {
  const items = Array.from({ length: 12 }, (_, i) => ({ id: String(i + 1), name: String(i + 1) }))
  const scope = effectScope()
  try {
    scope.run(() => {
      const pager = useClientPagination(() => items, { defaultSize: 3 })
      assert.equal(pager.pagination().first, false)
      pager.navigate('next')
      assert.equal(pager.pageIndex.value, 1)
      assert.equal(pager.pagination().first, false)
      pager.navigate('next')
      assert.equal(pager.pageIndex.value, 2)
      assert.equal(pager.pagination().first, true)
      pager.navigate('first')
      assert.equal(pager.pageIndex.value, 0)
      assert.equal(pager.pagination().first, false)

      const table = useClientTable({
        items: () => items,
        getId: (item) => item.id,
        pageSizeKey: 'storeApps',
      })
      table.changePageSize(3)
      table.navigate('next')
      table.navigate('next')
      assert.equal(table.pageIndex.value, 2)
      table.navigate('first')
      assert.equal(table.pageIndex.value, 0)
    })
  } finally {
    scope.stop()
  }
})
