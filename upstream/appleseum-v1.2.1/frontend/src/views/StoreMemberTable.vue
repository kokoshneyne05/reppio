<script setup lang="ts" generic="T">
import { useTemplateRef } from 'vue'
import type { SearchQuery } from '../api/searchNorm.ts'
import type { PageSizeResource } from '../composables/pageSizeStorage.ts'
import { t } from '../i18n/index.ts'
import ClientDataTable from '../components/ClientDataTable.vue'
import Icon from '../components/Icon.vue'
import type { TableColumn } from '../components/table.ts'

const props = defineProps<{
  items: readonly T[]
  getId: (item: T) => string
  getRowLabel: (item: T) => string
  columns: readonly TableColumn[]
  pageSizeKey: PageSizeResource
  searchLabel: string
  emptyText: string
  addLabel: string
  addDisabled?: boolean
  busy: boolean
  filter: (item: T, q: SearchQuery) => boolean
  sortBy: (a: T, b: T, sort: string, dir: 1 | -1) => number
  wrapperClass?: string
}>()

const emit = defineEmits<{ add: []; remove: [ids: string[]] }>()

const tableRef = useTemplateRef<{ clearSelection: () => void }>('tableRef')

function removeSelected(selected: Set<string>) {
  if (props.busy || !selected.size) return
  const ids = [...selected]
  tableRef.value?.clearSelection()
  emit('remove', ids)
}
</script>

<template>
  <div class="member-table" :class="wrapperClass">
    <ClientDataTable
      ref="tableRef"
      :items="items"
      :get-id="getId"
      :get-row-label="getRowLabel"
      :columns="columns"
      :page-size-key="pageSizeKey"
      :search-label="searchLabel"
      :empty-text="emptyText"
      :filter="filter"
      :sort-by="sortBy"
      :disabled="busy"
      dense
    >
      <template #toolbar="{ selected }">
        <button
          type="button"
          :disabled="busy || addDisabled"
          :aria-label="addLabel"
          :title="addLabel"
          @click="emit('add')"
        >
          <Icon name="plus" :size="18" />
          <span>{{ addLabel }}</span>
        </button>
        <button
          type="button"
          class="danger"
          :disabled="busy || !selected.size"
          :aria-label="t.storeMemberDetach"
          :title="t.storeMemberDetach"
          @click="removeSelected(selected)"
        >
          <Icon name="trash" :size="18" />
          <span>{{ t.storeMemberDetach }}</span>
          <span v-if="selected.size">{{ t.countInParens(selected.size) }}</span>
        </button>
      </template>
      <template #row="{ item }">
        <slot name="row" :item="item" />
      </template>
    </ClientDataTable>
  </div>
</template>
