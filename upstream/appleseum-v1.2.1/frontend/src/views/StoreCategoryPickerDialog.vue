<script setup lang="ts">
import { computed } from 'vue'
import { matchesSearch, type SearchQuery } from '../api/searchNorm.ts'
import type { Category } from '../api/types.ts'
import { allLocalizedValues, localizedText, t } from '../i18n/index.ts'
import type { TableColumn } from '../components/table.ts'
import { useStoreAdminContext } from './storeAdminContext.ts'
import StoreEntityPickerDialog from './StoreEntityPickerDialog.vue'
import { formatAliasesPreview } from './storeAdminHelpers.ts'

defineProps<{ selectedIds: string[] }>()
const emit = defineEmits<{ close: []; confirm: [categoryIds: string[]] }>()

const store = useStoreAdminContext()

const columns = computed<TableColumn[]>(() => [
  { key: 'name', label: t.value.storeColCategory, class: 'picker-cat-name' },
  { key: 'id', label: t.value.storeColCategoryId, class: 'picker-cat-id' },
  { key: 'usage', label: t.value.storeColUsage, class: 'picker-cat-usage' },
  {
    key: 'aliases',
    label: t.value.storeColAliases,
    sortable: false,
    class: 'picker-cat-aliases',
  },
])

function usageCount(id: string): number {
  return (
    (store.productsByCategoryId.value.get(id)?.length ?? 0) +
    (store.bundlesByCategoryId.value.get(id)?.length ?? 0)
  )
}

function filterCategory(cat: Category, q: SearchQuery): boolean {
  return matchesSearch([...allLocalizedValues(cat.name), cat.id, ...(cat.aliases ?? [])], q)
}

function sortCategory(a: Category, b: Category, sortKey: string, dir: 1 | -1): number {
  let cmp = 0
  if (sortKey === 'id') cmp = a.id.localeCompare(b.id)
  else if (sortKey === 'usage') cmp = usageCount(a.id) - usageCount(b.id)
  else cmp = localizedText(a.name).localeCompare(localizedText(b.name))
  return (cmp || a.id.localeCompare(b.id)) * dir
}
</script>

<template>
  <StoreEntityPickerDialog
    :title="t.storePickCategoriesTitle"
    :items="store.categories.value"
    :get-id="(c) => c.id"
    :get-row-label="(c) => localizedText(c.name)"
    :columns="columns"
    page-size-key="storePickCategories"
    :search-label="t.storeCategoriesSearch"
    :empty-text="t.storePickCategoriesEmpty"
    mode="select"
    :initial-selected="selectedIds"
    :clear-label="t.storePickCategoriesClear"
    :filter="filterCategory"
    :sort-by="sortCategory"
    wrapper-class="picker-categories-wrap"
    @close="emit('close')"
    @confirm="emit('confirm', $event)"
  >
    <template #row="{ item: cat }">
      <td class="app-cell picker-cat-name">
        <div class="store-admin-row-text">
          <strong>{{ localizedText(cat.name) }}</strong>
          <span class="mobile-only app-meta mono">
            {{ cat.id }}; {{ t.itemCount(usageCount(cat.id)) }}
          </span>
        </div>
      </td>
      <td class="detail-cell mono picker-cat-id">{{ cat.id }}</td>
      <td class="detail-cell tabular picker-cat-usage">{{ t.itemCount(usageCount(cat.id)) }}</td>
      <td class="detail-cell picker-cat-aliases">{{ formatAliasesPreview(cat.aliases) }}</td>
    </template>
  </StoreEntityPickerDialog>
</template>

<style scoped>
:deep(.picker-categories-wrap th.picker-cat-id) {
  width: 24%;
}
:deep(.picker-categories-wrap th.picker-cat-usage) {
  width: 14%;
}
:deep(.picker-categories-wrap th.picker-cat-aliases) {
  width: 24%;
}
@media (max-width: 600px) {
  .picker-cat-id,
  .picker-cat-usage,
  .picker-cat-aliases {
    display: none;
  }
}
</style>
