<script setup lang="ts">
import { computed, ref } from 'vue'
import { matchesSearch, type SearchQuery } from '../api/searchNorm.ts'
import type { Product } from '../api/types.ts'
import { formatCountry } from '../i18n/format.ts'
import { t } from '../i18n/index.ts'
import ConfirmDialog from '../components/ConfirmDialog.vue'
import StoreEntityIcon from '../components/StoreEntityIcon.vue'
import type { TableColumn } from '../components/table.ts'
import { useStoreAdminContext } from './storeAdminContext.ts'
import StoreEntityPickerDialog from './StoreEntityPickerDialog.vue'
import { formatAliasesPreview } from './storeAdminHelpers.ts'

interface ProductPickerRow {
  product: Product
  countryLabel: string
  bundlesCount: number
  searchTerms: string[]
}

const props = defineProps<{
  selectedProductId: string
  hasConflictingFields: boolean
  busy?: boolean
}>()
const emit = defineEmits<{ close: []; confirm: [productId: string] }>()

const store = useStoreAdminContext()
const owner = computed(() => store.selectedRepo.value?.owner ?? '')
const repo = computed(() => store.selectedRepo.value?.repo ?? '')
const pendingConfirmId = ref<string | null>(null)

const rows = computed<ProductPickerRow[]>(() =>
  store.products.value.map((product) => {
    const countryLabel = product.country ? formatCountry(product.country) : ''
    const bundlesCount = (store.bundlesByProductId.value.get(product.id) ?? []).length
    return {
      product,
      countryLabel,
      bundlesCount,
      searchTerms: [
        product.name,
        product.id,
        product.country,
        countryLabel,
        ...(product.aliases ?? []),
      ],
    }
  }),
)

const columns = computed<TableColumn[]>(() => [
  { key: 'name', label: t.value.storeColProduct, class: 'picker-bp-name' },
  { key: 'country', label: t.value.storeColCountry, class: 'picker-bp-country' },
  { key: 'bundles', label: t.value.storeColBundles, class: 'picker-bp-bundles' },
])

function filterProduct(row: ProductPickerRow, q: SearchQuery): boolean {
  return matchesSearch(row.searchTerms, q)
}

function sortProduct(
  a: ProductPickerRow,
  b: ProductPickerRow,
  sortKey: string,
  dir: 1 | -1,
): number {
  let cmp = 0
  if (sortKey === 'country') cmp = a.countryLabel.localeCompare(b.countryLabel)
  else if (sortKey === 'bundles') cmp = a.bundlesCount - b.bundlesCount
  else cmp = a.product.name.localeCompare(b.product.name)
  return (cmp || a.product.id.localeCompare(b.product.id)) * dir
}

function handleConfirm(ids: string[]) {
  const nextId = ids[0] ?? ''
  if (!props.selectedProductId && nextId && props.hasConflictingFields) {
    pendingConfirmId.value = nextId
    return
  }
  emit('confirm', nextId)
}

function confirmOverwrite() {
  const nextId = pendingConfirmId.value
  if (nextId === null) return
  pendingConfirmId.value = null
  emit('confirm', nextId)
}
</script>

<template>
  <StoreEntityPickerDialog
    :title="t.storePickBundleProductTitle"
    :items="rows"
    :get-id="(row) => row.product.id"
    :get-row-label="(row) => row.product.name"
    :columns="columns"
    page-size-key="storePickProducts"
    :search-label="t.storeProductsSearch"
    :empty-text="t.storePickBundleProductEmpty"
    mode="select"
    single
    :initial-selected="selectedProductId ? [selectedProductId] : []"
    :clear-label="t.storePickBundleProductClear"
    :busy="busy"
    :filter="filterProduct"
    :sort-by="sortProduct"
    wrapper-class="picker-bundle-product-wrap"
    @close="emit('close')"
    @confirm="handleConfirm"
  >
    <template #row="{ item: row }">
      <td class="app-cell picker-bp-name">
        <div class="app-summary">
          <StoreEntityIcon :owner="owner" :repo="repo" :icon="row.product.icon" size="sm" />
          <div class="store-admin-row-text">
            <strong>{{ row.product.name }}</strong>
            <span v-if="row.product.aliases?.length" class="app-meta">
              {{ formatAliasesPreview(row.product.aliases) }}
            </span>
            <span class="mobile-only app-meta">
              {{
                [row.countryLabel, `${t.storeColBundles}: ${row.bundlesCount}`]
                  .filter(Boolean)
                  .join('; ')
              }}
            </span>
          </div>
        </div>
      </td>
      <td class="detail-cell picker-bp-country">
        <span v-if="row.countryLabel" class="badge">{{ row.countryLabel }}</span>
        <span v-else class="muted">{{ t.noValue }}</span>
      </td>
      <td class="detail-cell picker-bp-bundles">{{ row.bundlesCount }}</td>
    </template>
  </StoreEntityPickerDialog>

  <ConfirmDialog
    v-if="pendingConfirmId !== null"
    :title="t.storeBundleProductOverwriteTitle"
    :action="t.storeBundleProductOverwriteConfirm"
    :busy="busy"
    @close="pendingConfirmId = null"
    @confirm="confirmOverwrite"
  >
    <p>{{ t.storeBundleProductOverwriteText }}</p>
  </ConfirmDialog>
</template>

<style scoped>
:deep(.picker-bundle-product-wrap th.picker-bp-country) {
  width: 24%;
}
:deep(.picker-bundle-product-wrap th.picker-bp-bundles) {
  width: 16%;
}
@media (max-width: 600px) {
  .picker-bp-country,
  .picker-bp-bundles {
    display: none;
  }
}
</style>
