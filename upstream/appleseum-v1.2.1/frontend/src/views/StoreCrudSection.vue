<script setup lang="ts" generic="T">
import { useTemplateRef } from 'vue'
import type { SearchQuery } from '../api/searchNorm.ts'
import type { PageSizeResource } from '../composables/pageSizeStorage.ts'
import { useSequentialDelete } from '../composables/useSequentialDelete.ts'
import { t } from '../i18n/index.ts'
import ClientDataTable from '../components/ClientDataTable.vue'
import ConfirmDialog from '../components/ConfirmDialog.vue'
import Icon from '../components/Icon.vue'
import MenuButton from '../components/MenuButton.vue'
import type { TableColumn } from '../components/table.ts'

const props = withDefaults(
  defineProps<{
    panelClass?: string
    items: readonly T[]
    getId: (item: T) => string
    getRowLabel: (item: T) => string
    columns: readonly TableColumn[]
    pageSizeKey: PageSizeResource
    searchLabel: string
    emptyText: string
    filter: (item: T, q: SearchQuery) => boolean
    sortBy: (a: T, b: T, sort: string, dir: 1 | -1) => number
    defaultSort?: string
    defaultDirection?: 'asc' | 'desc'
    busy: boolean
    createLabel: string
    createDisabled?: boolean
    editLabel?: string
    deleteLabel: string
    deleteTitle: (count: number) => string
    deleteOne: (id: string) => Promise<boolean>
    showEdit?: boolean
  }>(),
  {
    defaultSort: 'name',
    defaultDirection: 'asc',
    createDisabled: false,
    showEdit: true,
  },
)

const emit = defineEmits<{
  create: []
  edit: [id: string]
}>()

const tableRef = useTemplateRef<{
  selected: Set<string>
  clearSelection: () => void
  closeMenu: () => void
}>('tableRef')

const del = useSequentialDelete()

function editSelected(selected: Set<string>) {
  const [first] = selected
  if (!first || selected.size !== 1 || props.busy) return
  tableRef.value?.closeMenu()
  emit('edit', first)
}

function handleCreate() {
  tableRef.value?.closeMenu()
  emit('create')
}

async function confirmDelete() {
  await del.confirmDelete(props.deleteOne, () => {
    tableRef.value?.clearSelection()
  })
}
</script>

<template>
  <section class="panel" :class="panelClass">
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
      :default-sort="defaultSort"
      :default-direction="defaultDirection"
      persist-sort
      :disabled="busy"
      activatable
      @activate="emit('edit', getId($event))"
    >
      <template #toolbar="{ selected }">
        <button
          type="button"
          class="primary"
          :disabled="busy || createDisabled"
          :aria-label="createLabel"
          :title="createLabel"
          @click="handleCreate"
        >
          <Icon name="plus" :size="18" />
          <span>{{ createLabel }}</span>
        </button>
        <button
          v-if="showEdit"
          type="button"
          class="desktop-only"
          :disabled="busy || selected.size !== 1"
          :aria-label="editLabel ?? t.storeEdit"
          :title="editLabel ?? t.storeEdit"
          @click="editSelected(selected)"
        >
          <Icon name="edit" :size="18" />
          <span>{{ editLabel ?? t.storeEdit }}</span>
        </button>
        <button
          type="button"
          class="danger"
          :disabled="busy || !selected.size"
          :aria-label="deleteLabel"
          :title="deleteLabel"
          @click="del.requestDelete(selected)"
        >
          <Icon name="trash" :size="18" />
          <span>{{ deleteLabel }}</span>
          <span v-if="selected.size">{{ t.countInParens(selected.size) }}</span>
        </button>
      </template>

      <template #row="{ item }">
        <slot name="row" :item="item" />
      </template>

      <template #menu="{ selected }">
        <MenuButton
          v-if="showEdit"
          icon="edit"
          class="mobile-only"
          :disabled="busy || selected.size !== 1"
          @click="editSelected(selected)"
        >
          {{ editLabel ?? t.storeEdit }}
        </MenuButton>
        <slot name="menu-extra" :selected="selected" :close-menu="() => tableRef?.closeMenu()" />
      </template>
    </ClientDataTable>

    <slot name="dialogs" />

    <ConfirmDialog
      v-if="del.confirmOpen.value"
      :title="deleteTitle(del.pendingIds.value.length)"
      :action="deleteLabel"
      tone="danger"
      icon="trash"
      :busy="busy"
      @close="del.closeConfirm"
      @confirm="confirmDelete"
    >
      <slot name="delete-confirm" :ids="del.pendingIds.value" />
    </ConfirmDialog>
  </section>
</template>
