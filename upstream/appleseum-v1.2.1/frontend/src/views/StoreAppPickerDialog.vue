<script setup lang="ts">
import { computed } from 'vue'
import { matchesSearch, type SearchQuery } from '../api/searchNorm.ts'
import type { Bundle } from '../api/types.ts'
import { t } from '../i18n/index.ts'
import StoreEntityIcon from '../components/StoreEntityIcon.vue'
import type { TableColumn } from '../components/table.ts'
import { useStoreAdminContext } from './storeAdminContext.ts'
import StoreEntityPickerDialog from './StoreEntityPickerDialog.vue'

defineProps<{ bundles: Bundle[]; busy?: boolean }>()
const emit = defineEmits<{ close: []; confirm: [bundleIds: string[]] }>()

const store = useStoreAdminContext()
const owner = computed(() => store.selectedRepo.value?.owner ?? '')
const repo = computed(() => store.selectedRepo.value?.repo ?? '')

const columns = computed<TableColumn[]>(() => [
  { key: 'name', label: t.value.storeColBundle, class: 'picker-app' },
  { key: 'product', label: t.value.storeColProduct, class: 'picker-product' },
  { key: 'versions', label: t.value.storeColVersions, class: 'picker-versions' },
])

function productName(bundle: Bundle): string {
  return bundle.productId ? (store.productById.value.get(bundle.productId)?.name ?? '') : ''
}

function filterBundle(bundle: Bundle, q: SearchQuery): boolean {
  return matchesSearch(
    [
      bundle.name,
      bundle.id,
      bundle.developerName,
      bundle.appStoreId || '',
      productName(bundle),
      ...(bundle.aliases ?? []),
    ],
    q,
  )
}

function sortBundle(a: Bundle, b: Bundle, sortKey: string, dir: 1 | -1): number {
  let cmp = 0
  if (sortKey === 'product') cmp = productName(a).localeCompare(productName(b))
  else if (sortKey === 'versions') cmp = a.versions.length - b.versions.length
  else cmp = a.name.localeCompare(b.name)
  return (cmp || a.id.localeCompare(b.id)) * dir
}
</script>

<template>
  <StoreEntityPickerDialog
    :title="t.storePickAppsTitle"
    :items="bundles"
    :get-id="(b) => b.id"
    :get-row-label="(b) => b.name"
    :columns="columns"
    page-size-key="storePickApps"
    :search-label="t.storeBundlesSearch"
    :empty-text="t.storePickAppsEmpty"
    mode="add"
    :busy="busy ?? store.busy.value"
    :filter="filterBundle"
    :sort-by="sortBundle"
    wrapper-class="picker-apps-wrap"
    @close="emit('close')"
    @confirm="emit('confirm', $event)"
  >
    <template #row="{ item: bundle }">
      <td class="app-cell picker-app">
        <div class="app-summary">
          <StoreEntityIcon :owner="owner" :repo="repo" :icon="bundle.icon" size="sm" />
          <div class="store-admin-row-text">
            <strong>{{ bundle.name }}</strong>
            <span class="app-meta mono">{{ bundle.id }}</span>
            <span class="mobile-only app-meta">
              {{
                [productName(bundle), t.storeVersionsCount(bundle.versions.length)]
                  .filter(Boolean)
                  .join('; ')
              }}
            </span>
          </div>
        </div>
      </td>
      <td class="detail-cell picker-product">
        <span v-if="productName(bundle)">{{ productName(bundle) }}</span>
        <span v-else class="muted">{{ t.noValue }}</span>
      </td>
      <td class="detail-cell picker-versions">
        {{ t.storeVersionsCount(bundle.versions.length) }}
      </td>
    </template>
  </StoreEntityPickerDialog>
</template>

<style scoped>
:deep(.picker-apps-wrap th.picker-product) {
  width: 30%;
}
:deep(.picker-apps-wrap th.picker-versions) {
  width: 14%;
}
@media (max-width: 600px) {
  .picker-product,
  .picker-versions {
    display: none;
  }
}
</style>
