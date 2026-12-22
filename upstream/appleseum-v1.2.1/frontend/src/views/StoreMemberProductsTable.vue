<script setup lang="ts">
import { computed } from 'vue'
import { matchesSearch, type SearchQuery } from '../api/searchNorm.ts'
import type { Product } from '../api/types.ts'
import { formatCountry } from '../i18n/format.ts'
import { t } from '../i18n/index.ts'
import StoreEntityIcon from '../components/StoreEntityIcon.vue'
import type { TableColumn } from '../components/table.ts'
import { useStoreAdminContext } from './storeAdminContext.ts'
import StoreMemberTable from './StoreMemberTable.vue'

defineProps<{
  products: Product[]
  emptyText: string
  addLabel: string
  addDisabled?: boolean
  busy?: boolean
}>()
const emit = defineEmits<{ add: []; remove: [productIds: string[]] }>()

const store = useStoreAdminContext()
const owner = computed(() => store.selectedRepo.value?.owner ?? '')
const repo = computed(() => store.selectedRepo.value?.repo ?? '')

const columns = computed<TableColumn[]>(() => [
  { key: 'name', label: t.value.storeColProduct, class: 'member-product-col-name' },
  { key: 'country', label: t.value.storeColCountry, class: 'member-product-col-country' },
])

function filterProduct(product: Product, q: SearchQuery): boolean {
  return matchesSearch(
    [
      product.name,
      product.id,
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
  <StoreMemberTable
    :items="products"
    :get-id="(p) => p.id"
    :get-row-label="(p) => p.name"
    :columns="columns"
    page-size-key="storeMemberProducts"
    :search-label="t.storeProductsSearch"
    :empty-text="emptyText"
    :add-label="addLabel"
    :add-disabled="addDisabled"
    :busy="busy ?? store.busy.value"
    :filter="filterProduct"
    :sort-by="sortProduct"
    wrapper-class="member-products-wrap"
    @add="emit('add')"
    @remove="emit('remove', $event)"
  >
    <template #row="{ item: product }">
      <td class="app-cell member-product-col-name">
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
      <td class="detail-cell member-product-col-country">
        <span v-if="product.country" class="badge">{{ formatCountry(product.country) }}</span>
        <span v-else class="muted">{{ t.noValue }}</span>
      </td>
    </template>
  </StoreMemberTable>
</template>

<style scoped>
:deep(.member-products-wrap th.member-product-col-country) {
  width: 22%;
}
@media (max-width: 600px) {
  .member-product-col-country {
    display: none;
  }
}
</style>
