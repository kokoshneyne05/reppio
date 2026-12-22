<script setup lang="ts">
import { computed } from 'vue'
import { matchesSearch, type SearchQuery } from '../api/searchNorm.ts'
import type { Product } from '../api/types.ts'
import { formatCountry } from '../i18n/format.ts'
import { t } from '../i18n/index.ts'
import StoreEntityIcon from '../components/StoreEntityIcon.vue'
import type { TableColumn } from '../components/table.ts'
import { useStoreAdminContext } from './storeAdminContext.ts'
import StoreEntityPickerDialog from './StoreEntityPickerDialog.vue'

defineProps<{ products: Product[]; busy?: boolean }>()
const emit = defineEmits<{ close: []; confirm: [productIds: string[]] }>()

const store = useStoreAdminContext()
const owner = computed(() => store.selectedRepo.value?.owner ?? '')
const repo = computed(() => store.selectedRepo.value?.repo ?? '')

const columns = computed<TableColumn[]>(() => [
  { key: 'name', label: t.value.storeColProduct, class: 'picker-product-name' },
  { key: 'country', label: t.value.storeColCountry, class: 'picker-product-country' },
])

function filterProduct(product: Product, q: SearchQuery): boolean {
  return matchesSearch(
    [
      product.name,
      product.id,
      product.country,
      product.country ? formatCountry(product.country) : '',
      ...(product.aliases ?? []),
    ],
    q,
  )
}

function sortProduct(a: Product, b: Product, sortKey: string, dir: 1 | -1): number {
  let cmp = 0
  if (sortKey === 'country') {
    cmp = (a.country ? formatCountry(a.country) : '').localeCompare(
      b.country ? formatCountry(b.country) : '',
    )
  } else {
    cmp = a.name.localeCompare(b.name)
  }
  return (cmp || a.id.localeCompare(b.id)) * dir
}
</script>

<template>
  <StoreEntityPickerDialog
    :title="t.storePickProductsTitle"
    :items="products"
    :get-id="(p) => p.id"
    :get-row-label="(p) => p.name"
    :columns="columns"
    page-size-key="storePickProducts"
    :search-label="t.storeProductsSearch"
    :empty-text="t.storePickProductsEmpty"
    mode="add"
    :busy="busy ?? store.busy.value"
    :filter="filterProduct"
    :sort-by="sortProduct"
    wrapper-class="picker-products-wrap"
    @close="emit('close')"
    @confirm="emit('confirm', $event)"
  >
    <template #row="{ item: product }">
      <td class="app-cell picker-product-name">
        <div class="app-summary">
          <StoreEntityIcon :owner="owner" :repo="repo" :icon="product.icon" size="sm" />
          <div class="store-admin-row-text">
            <strong>{{ product.name }}</strong>
            <span v-if="product.country" class="mobile-only app-meta">
              {{ formatCountry(product.country) }}
            </span>
          </div>
        </div>
      </td>
      <td class="detail-cell picker-product-country">
        <span v-if="product.country" class="badge">{{ formatCountry(product.country) }}</span>
        <span v-else class="muted">{{ t.noValue }}</span>
      </td>
    </template>
  </StoreEntityPickerDialog>
</template>

<style scoped>
:deep(.picker-products-wrap th.picker-product-country) {
  width: 22%;
}
@media (max-width: 600px) {
  .picker-product-country {
    display: none;
  }
}
</style>
