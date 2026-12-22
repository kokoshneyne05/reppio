<script setup lang="ts">
import { computed, ref } from 'vue'
import { matchesSearch, type SearchQuery } from '../api/searchNorm.ts'
import { sortTagsByWeight } from '../api/storeDomain.ts'
import type { Bundle, Product, Tag } from '../api/types.ts'
import { formatCountry } from '../i18n/format.ts'
import { allLocalizedValues, localizedText, t } from '../i18n/index.ts'
import { type StoreEntityStatus, storeEntityStatusRank } from '../composables/useStoreAdmin.ts'
import StoreEntityIcon from '../components/StoreEntityIcon.vue'
import StoreTagList from '../components/StoreTagList.vue'
import type { TableColumn } from '../components/table.ts'
import { useStoreAdminContext } from './storeAdminContext.ts'
import {
  formatNamesPreview,
  storeEntityStatusClass,
  storeEntityStatusLabel,
} from './storeAdminHelpers.ts'
import StoreCrudSection from './StoreCrudSection.vue'
import StoreProductEditDialog from './StoreProductEditDialog.vue'

interface ProductRow {
  product: Product
  bundles: Bundle[]
  bundlesPreview: string
  tags: Tag[]
  tagsSortKey: string
  countryLabel: string
  categories: string[]
  status: StoreEntityStatus
  statusLabel: string
  searchTerms: string[]
}

const store = useStoreAdminContext()
const owner = computed(() => store.selectedRepo.value?.owner ?? '')
const repo = computed(() => store.selectedRepo.value?.repo ?? '')

const editorOpen = ref(false)
const editingId = ref<string | null>(null)

const rows = computed<ProductRow[]>(() =>
  store.products.value.map((product) => {
    const bundles = store.bundlesByProductId.value.get(product.id) ?? []
    const bundlesPreview = formatNamesPreview(bundles.map((b) => b.name || b.id))
    const tags = sortTagsByWeight(
      (product.tags ?? [])
        .map((id) => store.tagById.value.get(id))
        .filter((item): item is Tag => Boolean(item)),
      (tag) => localizedText(tag.name),
    )
    const cats = (product.categories ?? [])
      .map((id) => store.categoryById.value.get(id))
      .filter((c): c is NonNullable<typeof c> => Boolean(c))
    const catLabels = cats.map((c) => localizedText(c.name))
    const cleanCountry = (product.country ?? '').trim().toLowerCase()
    const countryLabel = cleanCountry ? formatCountry(cleanCountry) : ''
    const status = store.entityStatus('product', product.id)
    const statusLabel = storeEntityStatusLabel(status)
    return {
      product,
      bundles,
      bundlesPreview,
      tags,
      tagsSortKey: tags.map((tag) => localizedText(tag.name)).join(', '),
      countryLabel,
      categories: catLabels,
      status,
      statusLabel,
      searchTerms: [
        product.id,
        product.name,
        statusLabel,
        ...(product.aliases ?? []),
        cleanCountry,
        countryLabel,
        ...cats.flatMap((c) => [...allLocalizedValues(c.name), ...(c.aliases ?? [])]),
        ...tags.flatMap((tag) => [...allLocalizedValues(tag.name), ...(tag.aliases ?? [])]),
        ...bundles.flatMap((b) => [b.name, b.id, ...(b.aliases ?? [])]),
      ],
    }
  }),
)

const columns = computed<TableColumn[]>(() => [
  { key: 'name', label: t.value.storeColProduct, class: 'prod-col-name' },
  { key: 'country', label: t.value.storeColCountry, class: 'prod-col-country' },
  { key: 'tags', label: t.value.storeColTags, class: 'prod-col-tags' },
  { key: 'bundles', label: t.value.storeColBundles, class: 'prod-col-bundles' },
  { key: 'status', label: t.value.storeColStatus, class: 'prod-col-status' },
])

const editingProduct = computed(() =>
  editingId.value ? (store.productById.value.get(editingId.value) ?? null) : null,
)

function filterRow(row: ProductRow, q: SearchQuery): boolean {
  return matchesSearch(row.searchTerms, q)
}

function sortRow(a: ProductRow, b: ProductRow, sortKey: string, dir: 1 | -1): number {
  if (sortKey === 'status') {
    return (
      (storeEntityStatusRank(a.status) - storeEntityStatusRank(b.status)) * dir ||
      a.product.name.localeCompare(b.product.name) ||
      a.product.id.localeCompare(b.product.id)
    )
  }
  let cmp = 0
  if (sortKey === 'country') cmp = a.countryLabel.localeCompare(b.countryLabel)
  else if (sortKey === 'tags') cmp = a.tagsSortKey.localeCompare(b.tagsSortKey)
  else if (sortKey === 'bundles') cmp = a.bundles.length - b.bundles.length
  else cmp = a.product.name.localeCompare(b.product.name)
  return (cmp || a.product.id.localeCompare(b.product.id)) * dir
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
    panel-class="store-products-panel"
    :items="rows"
    :get-id="(row) => row.product.id"
    :get-row-label="(row) => row.product.name"
    :columns="columns"
    page-size-key="storeProducts"
    :search-label="t.storeProductsSearch"
    :empty-text="t.storeEmptyProducts"
    :filter="filterRow"
    :sort-by="sortRow"
    :busy="store.busy.value"
    :create-label="t.storeCreateProductButton"
    :delete-label="t.storeDeleteProduct"
    :delete-title="(count) => t.storeDeleteProductsConfirmTitle(count)"
    :delete-one="async (id) => Boolean(await store.deleteProduct(id))"
    @create="openCreate"
    @edit="openEdit"
  >
    <template #row="{ item: row }">
      <td class="app-cell prod-col-name">
        <div class="app-summary">
          <StoreEntityIcon :owner="owner" :repo="repo" :icon="row.product.icon" size="md" />
          <div class="store-admin-row-text">
            <strong>{{ row.product.name }}</strong>
            <span v-if="row.categories.length" class="app-meta">
              {{ row.categories.join(', ') }}
            </span>
            <span class="mobile-only app-meta">
              {{
                [row.countryLabel, row.bundlesPreview, row.statusLabel].filter(Boolean).join('; ')
              }}
            </span>
            <div v-if="row.tags.length" class="mobile-only prod-mobile-tags">
              <StoreTagList :tags="row.tags" />
            </div>
          </div>
        </div>
      </td>
      <td class="detail-cell prod-col-country">
        <span v-if="row.countryLabel">{{ row.countryLabel }}</span>
        <span v-else class="muted">{{ t.noValue }}</span>
      </td>
      <td class="detail-cell prod-col-tags">
        <StoreTagList v-if="row.tags.length" :tags="row.tags" />
        <span v-else class="muted">{{ t.storeTagEmptyCell }}</span>
      </td>
      <td class="detail-cell prod-col-bundles">{{ row.bundlesPreview }}</td>
      <td class="detail-cell prod-col-status">
        <span class="badge store-status-badge" :class="storeEntityStatusClass(row.status)">
          {{ row.statusLabel }}
        </span>
      </td>
    </template>

    <template #dialogs>
      <StoreProductEditDialog
        v-if="editorOpen"
        :product="editingProduct"
        @close="editorOpen = false"
      />
    </template>

    <template #delete-confirm="{ ids }">
      <p>{{ t.storeDeleteProductsConfirmText }}</p>
      <p v-for="id in ids" :key="id">
        <strong>{{ store.productById.value.get(id)?.name ?? id }}</strong>
      </p>
    </template>
  </StoreCrudSection>
</template>

<style scoped>
.store-products-panel :deep(th:nth-child(2)) {
  width: auto;
}
.store-products-panel :deep(th.prod-col-country) {
  width: 16%;
}
.store-products-panel :deep(th.prod-col-tags) {
  width: 24%;
}
.store-products-panel :deep(th.prod-col-bundles) {
  width: 22%;
}
.store-products-panel :deep(th.prod-col-status) {
  width: 124px;
}
.prod-mobile-tags {
  margin-top: var(--s1);
}
@media (max-width: 600px) {
  .prod-col-country,
  .prod-col-tags,
  .prod-col-bundles,
  .prod-col-status {
    display: none;
  }
}
</style>
