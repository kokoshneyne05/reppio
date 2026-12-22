<script setup lang="ts" generic="T">
import { computed, useTemplateRef, watch } from 'vue'
import type { SearchQuery } from '../api/searchNorm.ts'
import { comparePinnedFirst } from '../api/storeSort.ts'
import type { PageSizeResource } from '../composables/pageSizeStorage.ts'
import { t } from '../i18n/index.ts'
import ClientDataTable from '../components/ClientDataTable.vue'
import Icon from '../components/Icon.vue'
import Modal from '../components/Modal.vue'
import type { TableColumn } from '../components/table.ts'
import './storeAdmin.css'

const props = withDefaults(
  defineProps<{
    title: string
    items: readonly T[]
    getId: (item: T) => string
    getRowLabel: (item: T) => string
    columns: readonly TableColumn[]
    pageSizeKey: PageSizeResource
    searchLabel: string
    emptyText: string
    mode: 'add' | 'select'
    single?: boolean
    initialSelected?: readonly string[]
    clearLabel?: string
    defaultSort?: string
    defaultDirection?: 'asc' | 'desc'
    busy?: boolean
    filter: (item: T, q: SearchQuery) => boolean
    sortBy: (a: T, b: T, sort: string, dir: 1 | -1) => number
    wrapperClass?: string
  }>(),
  {
    defaultSort: 'name',
    defaultDirection: 'asc',
    busy: false,
    single: false,
  },
)

const emit = defineEmits<{ close: []; confirm: [ids: string[]] }>()

const tableRef = useTemplateRef<{
  selected: Set<string>
  setSelected: (ids: Iterable<string>) => void
  clearSelection: () => void
}>('tableRef')

function filterValid(ids: readonly string[] | undefined): string[] {
  if (!ids?.length) return []
  const valid = new Set(props.items.map(props.getId))
  return ids.filter((id) => valid.has(id))
}

const initialValidSelected = computed(() => filterValid(props.initialSelected))

const pinnedIds = computed(() =>
  props.mode === 'select' ? new Set(initialValidSelected.value) : new Set<string>(),
)

function sortWithSelectedFirst(a: T, b: T, sort: string, dir: 1 | -1): number {
  return comparePinnedFirst(a, b, pinnedIds.value, props.getId, () => props.sortBy(a, b, sort, dir))
}

watch(
  () => [props.initialSelected, props.items] as const,
  () => {
    if (props.mode === 'select' && tableRef.value) {
      tableRef.value.setSelected(filterValid(props.initialSelected))
    }
  },
)

const selectedCount = computed(
  () => tableRef.value?.selected.size ?? initialValidSelected.value.length,
)

function clearSelected() {
  tableRef.value?.clearSelection()
}

function submit() {
  if (props.busy) return
  const selected = tableRef.value?.selected ?? new Set<string>()
  if (props.mode === 'add' && !selected.size) return
  const ordered = props.items.filter((item) => selected.has(props.getId(item))).map(props.getId)
  emit('confirm', ordered)
}
</script>

<template>
  <Modal :title="title" wide :dismissible="!busy" @close="emit('close')">
    <div class="store-picker-dialog">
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
        :sort-by="sortWithSelectedFirst"
        :default-sort="defaultSort"
        :default-direction="defaultDirection"
        :initial-selected="initialValidSelected"
        :wrapper-class="wrapperClass"
        :single="single"
        :disabled="busy"
        dense
      >
        <template #row="{ item }">
          <slot name="row" :item="item" />
        </template>
      </ClientDataTable>

      <div class="store-picker-footer">
        <button
          v-if="mode === 'select' && clearLabel"
          type="button"
          class="store-picker-clear"
          :disabled="busy || !selectedCount"
          @click="clearSelected"
        >
          {{ clearLabel }}
        </button>
        <div class="modal-actions store-picker-actions">
          <button type="button" :disabled="busy" @click="emit('close')">
            {{ t.cancel }}
          </button>
          <button
            v-if="mode === 'add'"
            type="button"
            class="primary"
            :disabled="busy || !selectedCount"
            @click="submit"
          >
            <Icon name="plus" :size="18" />
            {{ t.storePickAddAction(selectedCount) }}
          </button>
          <button v-else type="button" class="primary" :disabled="busy" @click="submit">
            {{ t.storeApply }}
          </button>
        </div>
      </div>
    </div>
  </Modal>
</template>

<style scoped>
.store-picker-footer {
  display: flex;
  justify-content: space-between;
  align-items: center;
  gap: var(--s3);
  flex-wrap: wrap;
}
.store-picker-clear {
  flex-shrink: 0;
}
.store-picker-actions {
  margin-left: auto;
}
</style>
