<script lang="ts">
import type { TagColor } from '../api/types.ts'

export interface DetailsListItem {
  id: string
  label: string
  color?: TagColor
  searchTerms: string[]
}
</script>

<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { matchesSearchDoc, prepareSearchDoc, prepareSearchQuery } from '../api/searchNorm.ts'
import { tagColorClass } from '../api/tagColors.ts'
import { useClientPagination } from '../composables/useClientPagination.ts'
import { usePageSizing } from '../composables/usePageSizing.ts'
import type { PageSizeResource } from '../composables/pageSizeStorage.ts'
import { t } from '../i18n/index.ts'
import DataTable from './DataTable.vue'
import Icon from './Icon.vue'
import Modal from './Modal.vue'
import TableRow from './TableRow.vue'
import type { TableColumn } from './table.ts'

const props = withDefaults(
  defineProps<{
    title: string
    items: readonly DetailsListItem[]
    asTags?: boolean
    pageSizeKey?: PageSizeResource
  }>(),
  {
    asTags: false,
    pageSizeKey: 'detailsList',
  },
)
const emit = defineEmits<{ close: [] }>()

const search = ref('')
const { limit, choosePageSize } = usePageSizing(() => props.pageSizeKey)

const indexedItems = computed(() =>
  props.items.map((item) => ({
    ...item,
    doc: prepareSearchDoc(item.searchTerms),
  })),
)

const filteredItems = computed(() => {
  const q = prepareSearchQuery(search.value)
  if (!q.norm) return q.hasInput ? [] : indexedItems.value
  return indexedItems.value.filter((item) => matchesSearchDoc(item.doc, q))
})

const pager = useClientPagination(() => filteredItems.value, {
  pageSize: limit,
  choosePageSize,
})

watch([() => props.title, search], () => {
  pager.pageIndex.value = 0
})

const columns = computed<TableColumn[]>(() => [
  { key: 'name', label: props.title, class: 'details-list-col-name', sortable: false },
])
</script>

<template>
  <Modal :title="title" @close="emit('close')">
    <div class="details-list-modal">
      <label class="search details-list-search">
        <Icon name="search" :size="18" />
        <input
          v-model="search"
          type="search"
          maxlength="200"
          :aria-label="t.searchPlaceholder"
          :placeholder="t.searchPlaceholder"
        />
      </label>
      <DataTable
        :columns="columns"
        dense
        scrollable
        :aria-label="title"
        :pagination="{ ...pager.pagination(false), pending: '' }"
        :empty="!filteredItems.length"
        :empty-text="t.emptySearch"
        @page-size="pager.choosePageSize"
        @navigate="pager.navigate"
      >
        <TableRow v-for="item in pager.pagedItems.value" :key="item.id">
          <td class="app-cell details-list-col-name">
            <span v-if="asTags" class="badge store-tag-badge" :class="tagColorClass(item.color)">
              {{ item.label }}
            </span>
            <span v-else class="details-list-row-label">{{ item.label }}</span>
          </td>
        </TableRow>
      </DataTable>
    </div>
  </Modal>
</template>

<style scoped>
.details-list-modal {
  display: grid;
  gap: var(--s3);
}
.details-list-search {
  width: 100%;
}
.details-list-modal :deep(th.details-list-col-name) {
  width: auto;
}
.details-list-row-label {
  display: block;
  overflow-wrap: anywhere;
}
</style>
