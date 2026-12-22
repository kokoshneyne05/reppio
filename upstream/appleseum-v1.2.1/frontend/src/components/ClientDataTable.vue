<script setup lang="ts" generic="T">
import { watch } from 'vue'
import type { SearchQuery } from '../api/searchNorm.ts'
import type { PageSizeResource } from '../composables/pageSizeStorage.ts'
import { useClientTable } from '../composables/useClientTable.ts'
import { t } from '../i18n/index.ts'
import DataTable from './DataTable.vue'
import ListMenu from './ListMenu.vue'
import Modal from './Modal.vue'
import TableRow from './TableRow.vue'
import TableToolbar from './TableToolbar.vue'
import type { TableColumn } from './table.ts'

const props = withDefaults(
  defineProps<{
    items: readonly T[]
    getId: (item: T) => string
    getRowLabel: (item: T) => string
    columns: readonly TableColumn[]
    pageSizeKey: PageSizeResource
    searchLabel: string
    emptyText: string
    emptySearchText?: string
    filter?: (item: T, q: SearchQuery) => boolean
    sortBy?: (a: T, b: T, sort: string, dir: 1 | -1) => number
    defaultSort?: string
    defaultDirection?: 'asc' | 'desc'
    persistSort?: boolean
    dense?: boolean
    scrollable?: boolean
    activatable?: boolean
    disabled?: boolean
    selectable?: boolean
    single?: boolean
    mobileMenu?: boolean
    pruneSelection?: boolean
    rowDisabled?: (item: T) => boolean
    initialSelected?: readonly string[]
    wrapperClass?: string
    searchClass?: string
    minSearchLength?: number
    menuError?: string
    ariaLabel?: string
  }>(),
  {
    defaultSort: 'name',
    defaultDirection: 'asc',
    persistSort: false,
    dense: false,
    scrollable: false,
    activatable: false,
    disabled: false,
    selectable: true,
    single: false,
    mobileMenu: true,
    pruneSelection: true,
  },
)

const emit = defineEmits<{
  activate: [item: T]
  'update:selected': [selected: Set<string>]
}>()

const table = useClientTable<T>({
  items: () => props.items,
  getId: props.getId,
  pageSizeKey: () => props.pageSizeKey,
  defaultSort: props.defaultSort,
  defaultDirection: props.defaultDirection,
  persistSort: props.persistSort,
  validSortKeys: () => props.columns.filter((c) => c.sortable !== false).map((c) => c.key),
  filter: props.filter,
  sortBy: props.sortBy,
  disabled: () => props.disabled,
  pruneSelection: props.pruneSelection,
  single: props.single,
})

if (props.initialSelected?.length) {
  table.selected.value = new Set(props.initialSelected)
}

watch(
  () => table.selected.value,
  (next) => {
    emit('update:selected', next)
  },
)

function setSelected(ids: Iterable<string>) {
  table.selected.value = new Set(ids)
}

function closeMenu() {
  table.menu.value = false
}

function reset() {
  table.query.value = ''
  table.pageIndex.value = 0
  table.selected.value = new Set()
  table.menu.value = false
}

defineExpose({
  selected: table.selected,
  filtered: table.filtered,
  query: table.query,
  clearSelection: table.clearSelection,
  setSelected,
  closeMenu,
  reset,
})
</script>

<template>
  <DataTable
    :columns="columns"
    :sort="table.sort.value"
    :direction="table.direction.value"
    :dense="dense"
    :scrollable="scrollable"
    :skeleton-visible="false"
    :wrapper-class="wrapperClass"
    :aria-label="ariaLabel ?? searchLabel"
    :selection="
      selectable
        ? single
          ? {
              checked: false,
              partial: table.selected.value.size > 0,
              disabled: disabled || !table.selected.value.size,
            }
          : {
              checked: table.allFilteredSelected.value,
              partial: table.someFilteredSelected.value,
              disabled: disabled || (!table.filtered.value.length && !table.selected.value.size),
            }
        : undefined
    "
    :pagination="{
      size: table.limit.value,
      total: table.filtered.value.length,
      first: table.pageIndex.value >= 2,
      previous: table.pageIndex.value > 0,
      next: table.pageIndex.value + 1 < table.pageCount.value,
      pending: '',
    }"
    :empty="!table.filtered.value.length"
    :empty-text="table.query.value.trim() ? (emptySearchText ?? t.emptySearch) : emptyText"
    @sort="table.changeSort"
    @toggle-all="table.toggleAll"
    @page-size="table.changePageSize"
    @navigate="table.navigate"
  >
    <template #toolbar>
      <TableToolbar
        v-model:query="table.query.value"
        :search-label="searchLabel"
        :search-class="searchClass"
        :min-search-length="minSearchLength"
        menu
        :mobile-menu="mobileMenu"
        @menu="table.menu.value = true"
      >
        <slot
          name="toolbar"
          :selected="table.selected.value"
          :filtered="table.filtered.value"
          :clear-selection="table.clearSelection"
          :close-menu="closeMenu"
        />
        <template v-if="$slots['toolbar-filters']" #filters>
          <slot name="toolbar-filters" />
        </template>
      </TableToolbar>
    </template>

    <TableRow
      v-for="item in table.pageRows.value"
      :key="getId(item)"
      :selection="selectable"
      :selectable="selectable"
      :activatable="activatable"
      :selected="table.selected.value.has(getId(item))"
      :disabled="disabled || Boolean(rowDisabled?.(item))"
      :label="getRowLabel(item)"
      @toggle="table.toggle(getId(item))"
      @activate="emit('activate', item)"
    >
      <slot name="row" :item="item" :selected="table.selected.value.has(getId(item))" />
    </TableRow>
  </DataTable>

  <Modal v-if="table.menu.value" :title="t.more" @close="table.menu.value = false">
    <ListMenu
      :columns="columns"
      :sort="table.sort.value"
      :direction="table.direction.value"
      :error="menuError ?? ''"
      :busy="disabled"
      :searching="Boolean(table.query.value.trim())"
      :rows="table.filtered.value.length"
      :selected="table.selected.value.size"
      :selectable="selectable && !single"
      @sort="table.changeSort"
      @select-all="table.selectAll"
      @clear="table.clearSelection"
    >
      <slot name="menu" :selected="table.selected.value" :close-menu="closeMenu" />
    </ListMenu>
  </Modal>
</template>
