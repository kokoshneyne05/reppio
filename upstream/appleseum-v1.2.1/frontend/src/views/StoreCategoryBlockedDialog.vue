<script setup lang="ts">
import { computed } from 'vue'
import { matchesSearch, type SearchQuery } from '../api/searchNorm.ts'
import { formatCountry } from '../i18n/format.ts'
import { t } from '../i18n/index.ts'
import ClientDataTable from '../components/ClientDataTable.vue'
import Modal from '../components/Modal.vue'
import StoreEntityIcon from '../components/StoreEntityIcon.vue'
import type { TableColumn } from '../components/table.ts'
import { useStoreAdminContext } from './storeAdminContext.ts'
import './storeAdmin.css'

interface BlockingProductRow {
  id: string
  name: string
  icon: string
  countryLabel: string
  searchTerms: string[]
}

const props = defineProps<{
  productIds: string[]
  mode: 'delete' | 'detach'
}>()
const emit = defineEmits<{ close: [] }>()

const store = useStoreAdminContext()
const owner = computed(() => store.selectedRepo.value?.owner ?? '')
const repo = computed(() => store.selectedRepo.value?.repo ?? '')

const rows = computed<BlockingProductRow[]>(() =>
  props.productIds.map((id) => {
    const product = store.productById.value.get(id)
    const name = product?.name || id
    const country = product?.country ?? ''
    const countryLabel = country ? formatCountry(country) : ''
    return {
      id,
      name,
      icon: product?.icon ?? '',
      countryLabel,
      searchTerms: [id, name, country, countryLabel, ...(product?.aliases ?? [])],
    }
  }),
)

const columns = computed<TableColumn[]>(() => [
  { key: 'name', label: t.value.storeColProduct, class: 'blocked-product-name' },
  { key: 'country', label: t.value.storeColCountry, class: 'blocked-product-country' },
])

function filterRow(row: BlockingProductRow, q: SearchQuery): boolean {
  return matchesSearch(row.searchTerms, q)
}

function sortRow(
  a: BlockingProductRow,
  b: BlockingProductRow,
  sortKey: string,
  dir: 1 | -1,
): number {
  const cmp =
    sortKey === 'country'
      ? a.countryLabel.localeCompare(b.countryLabel)
      : a.name.localeCompare(b.name)
  return (cmp || a.id.localeCompare(b.id)) * dir
}
</script>

<template>
  <Modal :title="t.storeCategoryBlockedTitle" wide @close="emit('close')">
    <div class="store-blocked-body">
      <p class="store-blocked-text">
        {{
          mode === 'delete' ? t.storeCategoryBlockedDeleteText : t.storeCategoryBlockedDetachText
        }}
      </p>
      <ClientDataTable
        :items="rows"
        :get-id="(row) => row.id"
        :get-row-label="(row) => row.name"
        :columns="columns"
        page-size-key="storeCategoryBlocked"
        :search-label="t.storeProductsSearch"
        :empty-text="t.storeCategoryBlockedEmpty"
        :selectable="false"
        :filter="filterRow"
        :sort-by="sortRow"
        wrapper-class="blocked-products-wrap"
        dense
      >
        <template #row="{ item: row }">
          <td class="app-cell blocked-product-name">
            <div class="app-summary">
              <StoreEntityIcon :owner="owner" :repo="repo" :icon="row.icon" size="sm" />
              <div class="store-admin-row-text">
                <strong>{{ row.name }}</strong>
                <span class="app-meta mono">{{ row.id }}</span>
                <span v-if="row.countryLabel" class="mobile-only app-meta">
                  {{ row.countryLabel }}
                </span>
              </div>
            </div>
          </td>
          <td class="detail-cell blocked-product-country">
            <span v-if="row.countryLabel" class="badge">{{ row.countryLabel }}</span>
            <span v-else class="muted">{{ t.noValue }}</span>
          </td>
        </template>
      </ClientDataTable>
      <div class="modal-actions">
        <button type="button" class="primary" @click="emit('close')">
          {{ t.gotIt }}
        </button>
      </div>
    </div>
  </Modal>
</template>

<style scoped>
.store-blocked-body {
  display: flex;
  flex-direction: column;
  gap: var(--s3);
}
.store-blocked-text {
  margin: 0;
  color: var(--text);
}
:deep(.blocked-products-wrap th.blocked-product-country) {
  width: 24%;
}
@media (max-width: 600px) {
  .blocked-product-country {
    display: none;
  }
}
</style>
