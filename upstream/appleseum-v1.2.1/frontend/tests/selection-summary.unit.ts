import test from 'node:test'
import assert from 'node:assert/strict'
import { effectScope, reactive, ref } from 'vue'
import { maxSelectionSize } from '../src/api/types.ts'
import { useListScreen } from '../src/composables/useListScreen.ts'
import { useSelectionSummary } from '../src/composables/useSelectionSummary.ts'

test('the header tracks the full matching selection, not the visible page', () => {
  const scope = effectScope()
  try {
    const selected = ref(new Set(['page-one'])),
      query = ref('')
    const summary = scope.run(() => useSelectionSummary(selected, () => query.value))!
    assert.equal(summary.allSelected.value, false)
    assert.equal(summary.someSelected.value, true)
    selected.value = new Set(['page-one', 'page-two', 'page-three'])
    summary.rememberAll()
    assert.equal(summary.allSelected.value, true)
    selected.value.delete('page-two')
    assert.equal(summary.allSelected.value, false)
    assert.equal(summary.someSelected.value, true)
    selected.value.add('page-two')
    assert.equal(summary.allSelected.value, true)
    query.value = 'another filter'
    assert.equal(summary.allSelected.value, false)
    selected.value = new Set(Array.from({ length: maxSelectionSize }, (_, i) => String(i)))
    assert.equal(summary.toggled('0')?.size, maxSelectionSize - 1)
    assert.equal(summary.toggled('off-page'), null)
    selected.value.clear()
    assert.equal(summary.someSelected.value, false)
  } finally {
    scope.stop()
  }
})

test('header toggle clears whenever any row is selected and selects all only when empty', async () => {
  let selectCalls = 0
  const list = reactive({
    marked: new Set<string>(),
    allSelected: false,
    canSelect: () => true,
    toggle: () => true,
    selectAll: async () => {
      selectCalls += 1
      list.marked = new Set(['a', 'b'])
      list.allSelected = true
      return true
    },
    setSelection: (ids: Iterable<string>) => {
      list.marked = new Set(ids)
      list.allSelected = false
    },
  })
  const screen = useListScreen(list, ref(''), () => {})

  screen.toggleAll()
  while (screen.busy.value) await Promise.resolve()
  assert.equal(selectCalls, 1)
  assert.deepEqual([...list.marked], ['a', 'b'])

  // Partial selection clears rather than selecting the remaining items.
  list.marked = new Set(['a'])
  list.allSelected = false
  screen.toggleAll()
  assert.equal(selectCalls, 1)
  assert.equal(list.marked.size, 0)

  // Full selection also clears.
  list.marked = new Set(['a', 'b'])
  list.allSelected = true
  screen.toggleAll()
  assert.equal(selectCalls, 1)
  assert.equal(list.marked.size, 0)
})
