<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { matchesSearch, type SearchQuery } from '../api/searchNorm.ts'
import {
  bundleHasOwnFields,
  bundleMissingFields,
  sameStringSet,
  sortTagsByWeight,
} from '../api/storeDomain.ts'
import { compareIsoTimestamps, compareVersionStrings } from '../api/storeSort.ts'
import type { Bundle, Tag } from '../api/types.ts'
import { formatCountry, formatVersionBuild, purchaseDate } from '../i18n/format.ts'
import { allLocalizedValues, localizedText, t } from '../i18n/index.ts'
import { type StoreEntityStatus, storeEntityStatusRank } from '../composables/useStoreAdmin.ts'
import StoreEntityIcon from '../components/StoreEntityIcon.vue'
import StoreTagList from '../components/StoreTagList.vue'
import type { TableColumn } from '../components/table.ts'
import { useStoreAdminContext } from './storeAdminContext.ts'
import { storeEntityStatusClass, storeEntityStatusLabel } from './storeAdminHelpers.ts'
import StoreAppVersionsDialog from './StoreAppVersionsDialog.vue'
import StoreBundleProductPickerDialog from './StoreBundleProductPickerDialog.vue'
import StoreCrudSection from './StoreCrudSection.vue'
import StoreTagPickerDialog from './StoreTagPickerDialog.vue'

interface BundleRow {
  bundle: Bundle
  productName: string
  productAriaLabel: string
  tags: Tag[]
  tagsSortKey: string
  tagsAriaLabel: string
  latestVersion: string
  latestReleasedAt: string
  missingCategory: boolean
  missingCountry: boolean
  status: StoreEntityStatus
  statusLabel: string
  mobileSummary: string
  searchTerms: string[]
}

defineEmits<{ addIpa: [] }>()

const store = useStoreAdminContext()
const owner = computed(() => store.selectedRepo.value?.owner ?? '')
const repo = computed(() => store.selectedRepo.value?.repo ?? '')

const versionsBundleId = ref('')
const tagPickerBundleId = ref('')
const productPickerBundleId = ref('')

const columns = computed<TableColumn[]>(() => [
  { key: 'name', label: t.value.storeColBundle, class: 'apps-col-app' },
  { key: 'product', label: t.value.storeColProduct, class: 'apps-col-product' },
  { key: 'tags', label: t.value.storeColTags, class: 'apps-col-tags' },
  { key: 'versions', label: t.value.storeColVersion, class: 'apps-col-versions' },
  { key: 'status', label: t.value.storeColStatus, class: 'apps-col-status' },
])

const rows = computed<BundleRow[]>(() =>
  store.bundles.value.map((bundle) => {
    const prodName = bundle.productId
      ? (store.productById.value.get(bundle.productId)?.name ?? '')
      : ''
    const attachedCats = (bundle.categories ?? [])
      .map((cid) => store.categoryById.value.get(cid))
      .filter((c): c is NonNullable<typeof c> => Boolean(c))
    const attachedTags = sortTagsByWeight(
      (bundle.tags ?? [])
        .map((tid) => store.tagById.value.get(tid))
        .filter((tg): tg is Tag => Boolean(tg)),
      (tag) => localizedText(tag.name),
    )
    const latest = bundle.versions[0]
    const latestVersion = latest
      ? formatVersionBuild(latest.version, latest.build)
      : t.value.noValue
    const latestReleasedAt = latest?.releasedAt ?? ''
    const missing = bundleMissingFields(bundle)
    const status = store.entityStatus('bundle', bundle.id)
    const statusLabel = storeEntityStatusLabel(status)
    const versionPart =
      bundle.versions.length > 1
        ? `${latestVersion} (${t.value.andMore(bundle.versions.length - 1)})`
        : latestVersion
    const mobileSummary = [
      latestReleasedAt ? purchaseDate(latestReleasedAt) : '',
      versionPart,
      statusLabel,
    ]
      .filter(Boolean)
      .join('; ')
    return {
      bundle,
      productName: prodName,
      productAriaLabel: `${t.value.storeColProduct}: ${prodName || t.value.storeBundleProductNone}`,
      tags: attachedTags,
      tagsSortKey: attachedTags.map((tg) => localizedText(tg.name)).join(', '),
      tagsAriaLabel: `${t.value.storeColTags}: ${
        attachedTags.length
          ? attachedTags.map((tg) => localizedText(tg.name)).join(', ')
          : t.value.storeTagEmptyCell
      }`,
      latestVersion,
      latestReleasedAt,
      missingCategory: missing.category,
      missingCountry: missing.country,
      status,
      statusLabel,
      mobileSummary,
      searchTerms: [
        bundle.name,
        bundle.id,
        bundle.developerName,
        bundle.appStoreId ? String(bundle.appStoreId) : '',
        prodName,
        statusLabel,
        missing.category ? t.value.storeBundleMissingCategory : '',
        missing.country ? t.value.storeBundleMissingCountry : '',
        bundle.country ?? '',
        bundle.country ? formatCountry(bundle.country) : '',
        latestReleasedAt ? purchaseDate(latestReleasedAt) : '',
        ...(bundle.aliases ?? []),
        ...attachedCats.flatMap((cat) => [...allLocalizedValues(cat.name), cat.id]),
        ...attachedTags.flatMap((tag) => [...allLocalizedValues(tag.name), ...(tag.aliases ?? [])]),
      ],
    }
  }),
)

const emptyText = computed(() => {
  const ov = store.overview.value
  if (ov?.syncedAt) return t.value.storeEmptyApps
  return `${t.value.storeEmptyApps} ${ov?.hasToken ? t.value.storeSyncHint : t.value.storeNeedTokenHint}`
})

const versionsBundle = computed(() =>
  versionsBundleId.value ? (store.bundleById.value.get(versionsBundleId.value) ?? null) : null,
)
const tagPickerBundle = computed(() =>
  tagPickerBundleId.value ? (store.bundleById.value.get(tagPickerBundleId.value) ?? null) : null,
)
const productPickerBundle = computed(() =>
  productPickerBundleId.value
    ? (store.bundleById.value.get(productPickerBundleId.value) ?? null)
    : null,
)

watch(
  () => store.bundleById.value,
  (valid) => {
    if (versionsBundleId.value && !valid.has(versionsBundleId.value)) versionsBundleId.value = ''
    if (tagPickerBundleId.value && !valid.has(tagPickerBundleId.value)) tagPickerBundleId.value = ''
    if (productPickerBundleId.value && !valid.has(productPickerBundleId.value)) {
      productPickerBundleId.value = ''
    }
  },
)

function filterRow(row: BundleRow, q: SearchQuery): boolean {
  return matchesSearch(row.searchTerms, q)
}

function sortRow(a: BundleRow, b: BundleRow, sortKey: string, dir: 1 | -1): number {
  if (sortKey === 'versions') {
    return (
      compareIsoTimestamps(a.latestReleasedAt, b.latestReleasedAt, dir) ||
      compareVersionStrings(a.latestVersion, b.latestVersion) * dir ||
      a.bundle.id.localeCompare(b.bundle.id) * dir
    )
  }
  if (sortKey === 'status') {
    return (
      (storeEntityStatusRank(a.status) - storeEntityStatusRank(b.status)) * dir ||
      a.bundle.name.localeCompare(b.bundle.name) ||
      a.bundle.id.localeCompare(b.bundle.id)
    )
  }
  let cmp = 0
  if (sortKey === 'product') cmp = a.productName.localeCompare(b.productName)
  else if (sortKey === 'tags') cmp = a.tagsSortKey.localeCompare(b.tagsSortKey)
  else cmp = a.bundle.name.localeCompare(b.bundle.name)
  return (cmp || a.bundle.id.localeCompare(b.bundle.id)) * dir
}

function canPickTags(bundle: Bundle): boolean {
  return store.tags.value.length > 0 || (bundle.tags?.length ?? 0) > 0
}

function canPickProduct(bundle: Bundle): boolean {
  return store.products.value.length > 0 || Boolean(bundle.productId)
}

async function applyProduct(nextProductId: string) {
  const bundle = productPickerBundle.value
  productPickerBundleId.value = ''
  if (!bundle || store.busy.value) return
  if ((bundle.productId ?? '') === nextProductId) return
  await store.updateBundle(bundle.id, {
    productId: nextProductId,
    name: bundle.name,
    country: nextProductId ? '' : (bundle.country ?? ''),
    categories: nextProductId ? [] : [...(bundle.categories ?? [])],
    tags: [...(bundle.tags ?? [])],
    aliases: nextProductId ? [] : [...(bundle.aliases ?? [])],
    description: bundle.description ?? {},
  })
}

async function applyTags(nextTagIds: string[]) {
  const bundle = tagPickerBundle.value
  tagPickerBundleId.value = ''
  if (!bundle || store.busy.value) return
  if (sameStringSet(bundle.tags ?? [], nextTagIds)) return
  const hasProduct = Boolean(bundle.productId)
  await store.updateBundle(bundle.id, {
    productId: bundle.productId ?? '',
    name: bundle.name,
    country: hasProduct ? '' : (bundle.country ?? ''),
    categories: hasProduct ? [] : [...(bundle.categories ?? [])],
    tags: nextTagIds,
    aliases: hasProduct ? [] : [...(bundle.aliases ?? [])],
    description: bundle.description ?? {},
  })
}
</script>

<template>
  <StoreCrudSection
    panel-class="store-apps-panel"
    :items="rows"
    :get-id="(row) => row.bundle.id"
    :get-row-label="(row) => row.bundle.name"
    :columns="columns"
    page-size-key="storeApps"
    :search-label="t.storeBundlesSearch"
    :empty-text="emptyText"
    :filter="filterRow"
    :sort-by="sortRow"
    :busy="store.busy.value"
    :create-label="t.storeAddIpaButton"
    :delete-label="t.storeDeleteBundle"
    :delete-title="(count) => t.storeDeleteBundlesConfirmTitle(count)"
    :delete-one="async (id) => Boolean(await store.deleteBundle(id))"
    @create="$emit('addIpa')"
    @edit="versionsBundleId = $event"
  >
    <template #row="{ item: row }">
      <td class="app-cell apps-col-app">
        <div class="app-summary">
          <StoreEntityIcon :owner="owner" :repo="repo" :icon="row.bundle.icon" size="md" />
          <div class="apps-title-stack">
            <strong>{{ row.bundle.name }}</strong>
            <span class="app-meta mono">{{ row.bundle.id }}</span>
            <div v-if="row.missingCategory || row.missingCountry" class="apps-missing-badges">
              <span v-if="row.missingCategory" class="badge warning">
                {{ t.storeBundleMissingCategory }}
              </span>
              <span v-if="row.missingCountry" class="badge warning">
                {{ t.storeBundleMissingCountry }}
              </span>
            </div>
            <span class="mobile-only app-meta">{{ row.mobileSummary }}</span>
            <div class="mobile-only apps-mobile-badges">
              <button
                type="button"
                class="apps-tags-button"
                :disabled="store.busy.value || !canPickProduct(row.bundle)"
                :aria-label="row.productAriaLabel"
                @click.stop="productPickerBundleId = row.bundle.id"
              >
                <span v-if="row.productName" class="badge">{{ row.productName }}</span>
                <span v-else class="badge muted">{{ t.storeColProduct }}: {{ t.noValue }}</span>
              </button>
              <button
                type="button"
                class="apps-tags-button"
                :disabled="store.busy.value || !canPickTags(row.bundle)"
                :aria-label="row.tagsAriaLabel"
                @click.stop="tagPickerBundleId = row.bundle.id"
              >
                <StoreTagList v-if="row.tags.length" :tags="row.tags" />
                <span v-else class="badge">{{ t.storeTagEmptyCell }}</span>
              </button>
            </div>
          </div>
        </div>
      </td>
      <td class="detail-cell apps-col-product">
        <button
          type="button"
          class="apps-tags-button"
          :disabled="store.busy.value || !canPickProduct(row.bundle)"
          :aria-label="row.productAriaLabel"
          @click.stop="productPickerBundleId = row.bundle.id"
        >
          <span v-if="row.productName" class="apps-product-cell-text">{{ row.productName }}</span>
          <span v-else class="muted">{{ t.noValue }}</span>
        </button>
      </td>
      <td class="detail-cell apps-col-tags">
        <button
          type="button"
          class="apps-tags-button"
          :disabled="store.busy.value || !canPickTags(row.bundle)"
          :aria-label="row.tagsAriaLabel"
          @click.stop="tagPickerBundleId = row.bundle.id"
        >
          <StoreTagList v-if="row.tags.length" :tags="row.tags" />
          <span v-else class="badge">{{ t.storeTagEmptyCell }}</span>
        </button>
      </td>
      <td class="detail-cell apps-col-versions">
        <div class="version-stack">
          <div class="versions-cell">
            <span class="version-primary">
              {{ row.latestReleasedAt ? purchaseDate(row.latestReleasedAt) : row.latestVersion }}
            </span>
            <span v-if="row.bundle.versions.length > 1" class="badge">
              {{ t.andMore(row.bundle.versions.length - 1) }}
            </span>
          </div>
          <span v-if="row.latestReleasedAt" class="app-meta">
            {{ row.latestVersion }}
          </span>
        </div>
      </td>
      <td class="detail-cell apps-col-status">
        <span class="badge store-status-badge" :class="storeEntityStatusClass(row.status)">
          {{ row.statusLabel }}
        </span>
      </td>
    </template>

    <template #dialogs>
      <StoreAppVersionsDialog
        v-if="versionsBundle"
        :bundle="versionsBundle"
        @close="versionsBundleId = ''"
      />
      <StoreBundleProductPickerDialog
        v-if="productPickerBundle"
        :selected-product-id="productPickerBundle.productId ?? ''"
        :has-conflicting-fields="bundleHasOwnFields(productPickerBundle)"
        :busy="store.busy.value"
        @close="productPickerBundleId = ''"
        @confirm="applyProduct"
      />
      <StoreTagPickerDialog
        v-if="tagPickerBundle"
        :selected-ids="tagPickerBundle.tags ?? []"
        @close="tagPickerBundleId = ''"
        @confirm="applyTags"
      />
    </template>

    <template #delete-confirm="{ ids }">
      <p>
        {{
          t.storeDeleteBundlesConfirmText(
            ids.reduce(
              (sum, id) =>
                sum +
                (store.bundleById.value
                  .get(id)
                  ?.versions.filter((v) => store.draftPathSet.value.has(v.file.path)).length ?? 0),
              0,
            ),
            ids.reduce(
              (sum, id) =>
                sum +
                (store.bundleById.value
                  .get(id)
                  ?.versions.filter((v) => !store.draftPathSet.value.has(v.file.path)).length ?? 0),
              0,
            ),
          )
        }}
      </p>
      <p v-for="id in ids" :key="id">
        <strong>{{ store.bundleById.value.get(id)?.name ?? id }}</strong>
        <span class="mono">({{ id }})</span>
        — {{ t.itemCount(store.bundleById.value.get(id)?.versions.length ?? 0) }}
      </p>
    </template>
  </StoreCrudSection>
</template>

<style scoped>
.store-apps-panel :deep(th:nth-child(2)) {
  width: auto;
}
.store-apps-panel :deep(th.apps-col-product) {
  width: 18%;
}
.store-apps-panel :deep(th.apps-col-tags) {
  width: 18%;
}
.store-apps-panel :deep(th.apps-col-versions) {
  width: 16%;
}
.store-apps-panel :deep(th.apps-col-status) {
  width: 124px;
}
.apps-col-status .badge {
  white-space: nowrap;
}
.apps-title-stack {
  display: flex;
  flex-direction: column;
  min-width: 0;
  gap: 2px;
}
.apps-missing-badges {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: var(--s1);
  margin-top: 2px;
}
.versions-cell {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: var(--s2);
}
.version-primary {
  color: var(--text);
  font-weight: var(--medium);
  font-size: var(--xs);
  font-variant-numeric: tabular-nums;
}
.version-stack {
  display: flex;
  flex-direction: column;
  gap: 2px;
}
.apps-tags-button {
  min-height: 28px;
  padding: 2px var(--s1);
  border: 1px solid transparent;
  border-radius: var(--r1);
  background: transparent;
  max-width: 100%;
  display: inline-flex;
  align-items: center;
  text-align: left;
  color: var(--text);
}
.apps-product-cell-text {
  overflow: hidden;
  text-overflow: ellipsis;
}
.apps-tags-button:not(:disabled) {
  cursor: pointer;
}
.apps-tags-button:not(:disabled):hover {
  border-color: var(--accent);
}
@media (max-width: 600px) {
  .apps-col-product,
  .apps-col-tags,
  .apps-col-versions,
  .apps-col-status {
    display: none;
  }
  .mobile-only.apps-mobile-badges {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--s1);
    margin-top: var(--s1);
  }
}
</style>
