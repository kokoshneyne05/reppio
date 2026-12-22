<script setup lang="ts">
import { computed } from 'vue'
import { matchesSearch, type SearchQuery } from '../api/searchNorm.ts'
import type { Bundle } from '../api/types.ts'
import { formatCountry } from '../i18n/format.ts'
import { t } from '../i18n/index.ts'
import StoreEntityIcon from '../components/StoreEntityIcon.vue'
import type { TableColumn } from '../components/table.ts'
import { useStoreAdminContext } from './storeAdminContext.ts'
import StoreMemberTable from './StoreMemberTable.vue'

const props = defineProps<{
  bundles: Bundle[]
  showProduct?: boolean
  emptyText: string
  addLabel: string
  addDisabled?: boolean
  busy?: boolean
}>()
const emit = defineEmits<{ add: []; remove: [bundleIds: string[]] }>()

const store = useStoreAdminContext()
const owner = computed(() => store.selectedRepo.value?.owner ?? '')
const repo = computed(() => store.selectedRepo.value?.repo ?? '')
const showProductCol = computed(() => props.showProduct !== false)

const columns = computed<TableColumn[]>(() => [
  { key: 'name', label: t.value.storeColBundle, class: 'member-bundle-col-name' },
  ...(showProductCol.value
    ? [{ key: 'product', label: t.value.storeColProduct, class: 'member-col-product' }]
    : []),
  { key: 'versions', label: t.value.storeColVersions, class: 'member-col-versions' },
])

function productName(bundle: Bundle): string {
  return bundle.productId ? (store.productById.value.get(bundle.productId)?.name ?? '') : ''
}

function filterBundle(bundle: Bundle, q: SearchQuery): boolean {
  return matchesSearch(
    [
      bundle.name,
      bundle.id,
      showProductCol.value ? productName(bundle) : '',
      bundle.country ? formatCountry(bundle.country) : '',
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
  <StoreMemberTable
    :items="bundles"
    :get-id="(b) => b.id"
    :get-row-label="(b) => b.name || b.id"
    :columns="columns"
    page-size-key="storeMemberBundles"
    :search-label="t.storeBundlesSearch"
    :empty-text="emptyText"
    :add-label="addLabel"
    :add-disabled="addDisabled"
    :busy="busy ?? store.busy.value"
    :filter="filterBundle"
    :sort-by="sortBundle"
    wrapper-class="has-bundle-cols"
    @add="emit('add')"
    @remove="emit('remove', $event)"
  >
    <template #row="{ item: bundle }">
      <td class="app-cell member-bundle-col-name">
        <div class="app-summary">
          <StoreEntityIcon :owner="owner" :repo="repo" :icon="bundle.icon" size="sm" />
          <div class="store-admin-row-text">
            <strong>{{ bundle.name }}</strong>
            <span class="app-meta mono">{{ bundle.id }}</span>
            <span class="mobile-only app-meta">
              {{
                [
                  showProductCol ? productName(bundle) : '',
                  t.storeVersionsCount(bundle.versions.length),
                ]
                  .filter(Boolean)
                  .join('; ')
              }}
            </span>
          </div>
        </div>
      </td>
      <td v-if="showProductCol" class="detail-cell member-col-product">
        <span v-if="productName(bundle)">{{ productName(bundle) }}</span>
        <span v-else class="muted">{{ t.noValue }}</span>
      </td>
      <td class="detail-cell tabular member-col-versions">
        {{ t.storeVersionsCount(bundle.versions.length) }}
      </td>
    </template>
  </StoreMemberTable>
</template>
