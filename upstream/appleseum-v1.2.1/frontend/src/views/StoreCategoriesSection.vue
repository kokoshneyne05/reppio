<script setup lang="ts">
import { computed, ref } from 'vue'
import { apiErrorItems } from '../api/errors.ts'
import { matchesSearch, type SearchQuery } from '../api/searchNorm.ts'
import type { Category } from '../api/types.ts'
import { allLocalizedValues, localizedText, t } from '../i18n/index.ts'
import { type StoreEntityStatus, storeEntityStatusRank } from '../composables/useStoreAdmin.ts'
import type { TableColumn } from '../components/table.ts'
import { useStoreAdminContext } from './storeAdminContext.ts'
import {
  formatAliasesPreview,
  storeEntityStatusClass,
  storeEntityStatusLabel,
} from './storeAdminHelpers.ts'
import StoreCategoryBlockedDialog from './StoreCategoryBlockedDialog.vue'
import StoreCategoryEditDialog from './StoreCategoryEditDialog.vue'
import StoreCrudSection from './StoreCrudSection.vue'

interface CategoryRow {
  cat: Category
  name: string
  usage: number
  status: StoreEntityStatus
  statusLabel: string
  searchTerms: string[]
}

const store = useStoreAdminContext()

const editorOpen = ref(false)
const editingId = ref<string | null>(null)
const blockedProductIds = ref<string[] | null>(null)

const rows = computed<CategoryRow[]>(() =>
  store.categories.value.map((cat) => {
    const status = store.entityStatus('category', cat.id)
    const statusLabel = storeEntityStatusLabel(status)
    return {
      cat,
      name: localizedText(cat.name),
      usage:
        (store.productsByCategoryId.value.get(cat.id)?.length ?? 0) +
        (store.bundlesByCategoryId.value.get(cat.id)?.length ?? 0),
      status,
      statusLabel,
      searchTerms: [...allLocalizedValues(cat.name), cat.id, statusLabel, ...(cat.aliases ?? [])],
    }
  }),
)

const columns = computed<TableColumn[]>(() => [
  { key: 'name', label: t.value.storeColCategory, class: 'cat-col-name' },
  { key: 'id', label: t.value.storeColCategoryId, class: 'cat-col-id' },
  { key: 'usage', label: t.value.storeColUsage, class: 'cat-col-usage' },
  { key: 'aliases', label: t.value.storeColAliases, class: 'cat-col-aliases' },
  { key: 'status', label: t.value.storeColStatus, class: 'cat-col-status' },
])

const editingCategory = computed(() =>
  editingId.value ? (store.categoryById.value.get(editingId.value) ?? null) : null,
)

function filterRow(row: CategoryRow, q: SearchQuery): boolean {
  return matchesSearch(row.searchTerms, q)
}

function sortRow(a: CategoryRow, b: CategoryRow, sortKey: string, dir: 1 | -1): number {
  if (sortKey === 'status') {
    return (
      (storeEntityStatusRank(a.status) - storeEntityStatusRank(b.status)) * dir ||
      a.name.localeCompare(b.name) ||
      a.cat.id.localeCompare(b.cat.id)
    )
  }
  let cmp = 0
  if (sortKey === 'id') cmp = a.cat.id.localeCompare(b.cat.id)
  else if (sortKey === 'usage') cmp = a.usage - b.usage
  else if (sortKey === 'aliases') cmp = (a.cat.aliases?.length ?? 0) - (b.cat.aliases?.length ?? 0)
  else cmp = a.name.localeCompare(b.name)
  return (cmp || a.cat.id.localeCompare(b.cat.id)) * dir
}

async function deleteOneCategory(id: string): Promise<boolean> {
  return Boolean(
    await store.deleteCategory(id, {
      onError(err, code) {
        if (code === 'store_category_required_by_products') {
          blockedProductIds.value = apiErrorItems(err)
          return true
        }
      },
    }),
  )
}

function openCreate() {
  editingId.value = null
  editorOpen.value = true
}

function openEdit(id: string) {
  editingId.value = id
  editorOpen.value = true
}
</script>

<template>
  <StoreCrudSection
    panel-class="store-categories-panel"
    :items="rows"
    :get-id="(row) => row.cat.id"
    :get-row-label="(row) => row.name"
    :columns="columns"
    page-size-key="storeCategories"
    :search-label="t.storeCategoriesSearch"
    :empty-text="t.storeEmptyCategories"
    :filter="filterRow"
    :sort-by="sortRow"
    :busy="store.busy.value"
    :create-label="t.storeCreateCategoryButton"
    :delete-label="t.storeDeleteCategory"
    :delete-title="(count) => t.storeDeleteCategoriesConfirmTitle(count)"
    :delete-one="deleteOneCategory"
    @create="openCreate"
    @edit="openEdit"
  >
    <template #row="{ item: row }">
      <td class="app-cell cat-col-name">
        <div class="store-admin-row-text">
          <strong>{{ row.name }}</strong>
          <span class="mobile-only app-meta mono">
            {{ row.cat.id }}; {{ t.itemCount(row.usage) }}; {{ row.statusLabel }}
          </span>
          <span v-if="row.cat.aliases?.length" class="mobile-only app-meta">
            {{ formatAliasesPreview(row.cat.aliases) }}
          </span>
        </div>
      </td>
      <td class="detail-cell mono cat-col-id">{{ row.cat.id }}</td>
      <td class="detail-cell tabular cat-col-usage">{{ t.itemCount(row.usage) }}</td>
      <td class="detail-cell cat-col-aliases">{{ formatAliasesPreview(row.cat.aliases) }}</td>
      <td class="detail-cell cat-col-status">
        <span class="badge store-status-badge" :class="storeEntityStatusClass(row.status)">
          {{ row.statusLabel }}
        </span>
      </td>
    </template>

    <template #dialogs>
      <StoreCategoryEditDialog
        v-if="editorOpen"
        :category="editingCategory"
        @close="editorOpen = false"
      />
    </template>

    <template #delete-confirm="{ ids }">
      <p>{{ t.storeDeleteCategoriesConfirmText }}</p>
      <p v-for="id in ids" :key="id">
        <strong>{{ localizedText(store.categoryById.value.get(id)?.name) || id }}</strong>
        (
        <code class="mono">{{ id }}</code>
        )
      </p>
    </template>
  </StoreCrudSection>
  <StoreCategoryBlockedDialog
    v-if="blockedProductIds"
    :product-ids="blockedProductIds"
    mode="delete"
    @close="blockedProductIds = null"
  />
</template>

<style scoped>
.store-categories-panel :deep(th:nth-child(2)) {
  width: auto;
}
.store-categories-panel :deep(th.cat-col-id) {
  width: 20%;
}
.store-categories-panel :deep(th.cat-col-usage) {
  width: 14%;
}
.store-categories-panel :deep(th.cat-col-aliases) {
  width: 24%;
}
.store-categories-panel :deep(th.cat-col-status) {
  width: 124px;
}
@media (max-width: 600px) {
  .cat-col-id,
  .cat-col-usage,
  .cat-col-aliases,
  .cat-col-status {
    display: none;
  }
}
</style>
