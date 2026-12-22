<script setup lang="ts">
import { computed, useTemplateRef } from 'vue'
import { matchesSearch, type SearchQuery } from '../api/searchNorm.ts'
import { sortTagsByWeight } from '../api/storeDomain.ts'
import { compareIsoTimestamps, compareVersionStrings } from '../api/storeSort.ts'
import type { Tag } from '../api/types.ts'
import { bytes, formatCountry, formatVersionBuild, purchaseDate } from '../i18n/format.ts'
import { localizedText, t } from '../i18n/index.ts'
import type { BatchIpaItem } from '../composables/useStoreAddBatch.ts'
import ClientDataTable from '../components/ClientDataTable.vue'
import Icon from '../components/Icon.vue'
import MenuButton from '../components/MenuButton.vue'
import StoreTagList from '../components/StoreTagList.vue'
import type { TableColumn } from '../components/table.ts'
import { useStoreAdminContext } from './storeAdminContext.ts'
import {
  batchItemStatusClass,
  batchItemStatusLabel,
  hasBatchItemWarnings,
} from './storeAdminHelpers.ts'

const props = defineProps<{
  items: BatchIpaItem[]
  validCount: number
  pendingCount: number
  errorCount: number
  controlsLocked: boolean
}>()

const emit = defineEmits<{
  'remove-items': [keys: string[]]
  'clear-all': []
  inspect: [key: string]
  'pick-tags': [key: string]
  'pick-meta': [key: string]
}>()

const store = useStoreAdminContext()
const tableRef = useTemplateRef<{
  selected: Set<string>
  clearSelection: () => void
  closeMenu: () => void
}>('tableRef')

const batchColumns = computed<TableColumn[]>(() => [
  { key: 'file', label: t.value.storeBatchColFile, class: 'batch-col-file' },
  { key: 'version', label: t.value.storeColVersion, class: 'batch-col-version' },
  { key: 'tags', label: t.value.storeColTags, class: 'batch-col-tags' },
  { key: 'size', label: t.value.storeColSize, class: 'batch-col-size' },
  { key: 'status', label: t.value.storeBatchColStatus, class: 'batch-col-status' },
])

const indexByKey = computed(() => {
  const map = new Map<string, number>()
  props.items.forEach((item, idx) => map.set(item.key, idx))
  return map
})

const hasNonActiveItems = computed(() => props.items.some((item) => item.status !== 'adding'))

function itemTitle(item: BatchIpaItem): string {
  return item.checkResult?.name || item.label
}

function itemVersionLabel(item: BatchIpaItem): string {
  const res = item.checkResult
  if (res?.version) return formatVersionBuild(res.version, res.build)
  return item.libraryItem?.version || t.value.noValue
}

function itemReleasedAt(item: BatchIpaItem): string {
  return item.checkResult?.releasedAt || item.libraryItem?.releasedAt || ''
}

function itemTags(item: BatchIpaItem): Tag[] {
  const out: Tag[] = []
  for (const tid of item.tagIds) {
    const tag = store.tagById.value.get(tid)
    if (tag) out.push(tag)
  }
  return sortTagsByWeight(out, (tag) => localizedText(tag.name))
}

function effectiveTagsLabel(item: BatchIpaItem): string {
  const list = itemTags(item)
  return list.length
    ? list.map((tag) => localizedText(tag.name)).join(', ')
    : t.value.storeTagEmptyCell
}

function categoryLabels(item: BatchIpaItem): string[] {
  return item.categoryIds
    .map((id) => {
      const cat = store.categoryById.value.get(id)
      return cat ? localizedText(cat.name) : id
    })
    .filter(Boolean)
}

function isItemInspectable(item: BatchIpaItem): boolean {
  return (
    item.status === 'invalid' ||
    item.status === 'add_failed' ||
    item.status === 'duplicate_version' ||
    (item.status === 'valid' && hasBatchItemWarnings(item))
  )
}

function filterBatch(item: BatchIpaItem, q: SearchQuery): boolean {
  const productName = item.productId
    ? (store.productById.value.get(item.productId)?.name ?? '')
    : ''
  const countryLabel = item.country ? formatCountry(item.country) : ''
  return matchesSearch(
    [
      item.label,
      item.checkResult?.name,
      item.checkResult?.bundleId,
      item.checkResult?.version,
      productName,
      item.country,
      countryLabel,
      ...categoryLabels(item),
      effectiveTagsLabel(item),
      batchItemStatusLabel(item, true),
    ],
    q,
  )
}

function sortBatch(a: BatchIpaItem, b: BatchIpaItem, sortKey: string, dir: 1 | -1): number {
  if (sortKey === 'added') {
    return ((indexByKey.value.get(a.key) ?? 0) - (indexByKey.value.get(b.key) ?? 0)) * dir
  }
  if (sortKey === 'version') {
    return (
      compareIsoTimestamps(itemReleasedAt(a), itemReleasedAt(b), dir) ||
      compareVersionStrings(itemVersionLabel(a), itemVersionLabel(b)) * dir ||
      a.key.localeCompare(b.key) * dir
    )
  }
  let cmp = 0
  if (sortKey === 'tags') cmp = effectiveTagsLabel(a).localeCompare(effectiveTagsLabel(b))
  else if (sortKey === 'size') cmp = a.size - b.size
  else if (sortKey === 'status') {
    cmp = batchItemStatusLabel(a, true).localeCompare(batchItemStatusLabel(b, true))
  } else cmp = itemTitle(a).localeCompare(itemTitle(b))
  return (cmp || a.key.localeCompare(b.key)) * dir
}

function removableFrom(selected: Set<string>): BatchIpaItem[] {
  return props.items.filter(
    (item) => selected.has(item.key) && item.status !== 'checking' && item.status !== 'adding',
  )
}

function removeSelectedBatch(selected: Set<string>) {
  const keys = removableFrom(selected).map((item) => item.key)
  if (!keys.length) return
  emit('remove-items', keys)
  tableRef.value?.clearSelection()
  tableRef.value?.closeMenu()
}

function clearAllBatch() {
  if (props.controlsLocked || !hasNonActiveItems.value) return
  emit('clear-all')
  tableRef.value?.clearSelection()
  tableRef.value?.closeMenu()
}

function isItemBusy(item: BatchIpaItem): boolean {
  return (
    item.status === 'queued' ||
    item.status === 'checking' ||
    item.status === 'adding' ||
    item.status === 'added'
  )
}

function canPickTags(item: BatchIpaItem): boolean {
  return !props.controlsLocked && !isItemBusy(item) && store.tags.value.length > 0
}

function canEditMeta(item: BatchIpaItem): boolean {
  return !props.controlsLocked && !isItemBusy(item)
}

function itemMetaSummary(item: BatchIpaItem): string {
  const parts: string[] = []
  if (item.productId) {
    parts.push(store.productById.value.get(item.productId)?.name ?? item.productId)
    return parts.join('; ')
  }
  if (item.country) parts.push(formatCountry(item.country))
  const cats = categoryLabels(item)
  if (cats.length) parts.push(cats.join(', '))
  return parts.join('; ')
}
</script>

<template>
  <section class="batch-queue">
    <div class="batch-queue-header">
      <span class="muted batch-summary">
        {{ t.storeBatchSummary(validCount, pendingCount, errorCount) }}
      </span>
    </div>

    <ClientDataTable
      ref="tableRef"
      :items="items"
      :get-id="(item) => item.key"
      :get-row-label="itemTitle"
      :columns="batchColumns"
      page-size-key="storeAddBatch"
      :search-label="t.storeBatchSearch"
      :empty-text="t.storeBatchEmpty"
      :empty-search-text="t.emptySearch"
      :filter="filterBatch"
      :sort-by="sortBatch"
      default-sort="added"
      default-direction="asc"
      dense
      scrollable
      :disabled="controlsLocked"
    >
      <template #toolbar="{ selected }">
        <button
          type="button"
          class="desktop-only danger"
          :disabled="controlsLocked || !removableFrom(selected).length"
          @click="removeSelectedBatch(selected)"
        >
          <Icon name="trash" :size="18" />
          <span>{{ t.storeBatchRemove(removableFrom(selected).length) }}</span>
        </button>
        <button
          type="button"
          class="desktop-only"
          :disabled="controlsLocked || !hasNonActiveItems"
          @click="clearAllBatch"
        >
          <span>{{ t.storeBatchClear }}</span>
        </button>
      </template>

      <template #row="{ item }">
        <td class="app-cell batch-col-file">
          <div class="batch-file-stack">
            <strong>{{ itemTitle(item) }}</strong>
            <span v-if="item.checkResult?.bundleId" class="app-meta mono">
              {{ item.checkResult.bundleId }}
            </span>
            <span
              v-else-if="item.checkResult?.name && item.label !== item.checkResult.name"
              class="app-meta"
            >
              {{ item.label }}
            </span>
            <button
              type="button"
              class="batch-tags-button"
              :disabled="!canEditMeta(item)"
              @click.stop="emit('pick-meta', item.key)"
            >
              <span v-if="itemMetaSummary(item)" class="app-meta">
                {{ itemMetaSummary(item) }}
              </span>
              <span v-else class="app-meta">{{ t.storeEditBundle }}</span>
            </button>
            <span class="mobile-only app-meta">
              {{
                [
                  itemReleasedAt(item) ? purchaseDate(itemReleasedAt(item)) : '',
                  itemVersionLabel(item),
                  bytes(item.size),
                ]
                  .filter(Boolean)
                  .join('; ')
              }}
            </span>
            <div class="mobile-only batch-mobile-badges">
              <button
                v-if="isItemInspectable(item)"
                type="button"
                class="badge batch-status-badge batch-status-button"
                :class="batchItemStatusClass(item)"
                @click.stop="emit('inspect', item.key)"
              >
                <Icon
                  :name="
                    item.status === 'invalid' || item.status === 'add_failed'
                      ? 'xCircle'
                      : 'alertTriangle'
                  "
                  :size="14"
                />
                <span>{{ batchItemStatusLabel(item, true) }}</span>
              </button>
              <span v-else class="badge batch-status-badge" :class="batchItemStatusClass(item)">
                <span
                  v-if="item.status === 'checking' || item.status === 'adding'"
                  class="spinner mini-spinner"
                ></span>
                <span>{{ batchItemStatusLabel(item, true) }}</span>
              </span>
              <button
                type="button"
                class="batch-tags-button"
                :disabled="!canPickTags(item)"
                @click.stop="emit('pick-tags', item.key)"
              >
                <StoreTagList v-if="itemTags(item).length" :tags="itemTags(item)" />
                <span v-else class="badge">{{ t.storeTagEmptyCell }}</span>
              </button>
            </div>
          </div>
        </td>
        <td class="detail-cell batch-col-version">
          <div class="version-stack">
            <span class="version-primary">
              {{
                itemReleasedAt(item) ? purchaseDate(itemReleasedAt(item)) : itemVersionLabel(item)
              }}
            </span>
            <span v-if="itemReleasedAt(item)" class="app-meta">
              {{ itemVersionLabel(item) }}
            </span>
          </div>
        </td>
        <td class="detail-cell batch-col-tags">
          <button
            type="button"
            class="batch-tags-button"
            :disabled="!canPickTags(item)"
            @click.stop="emit('pick-tags', item.key)"
          >
            <StoreTagList v-if="itemTags(item).length" :tags="itemTags(item)" />
            <span v-else class="badge">{{ t.storeTagEmptyCell }}</span>
          </button>
        </td>
        <td class="detail-cell batch-col-size">{{ bytes(item.size) }}</td>
        <td class="detail-cell batch-col-status">
          <button
            v-if="isItemInspectable(item)"
            type="button"
            class="badge batch-status-badge batch-status-button"
            :class="batchItemStatusClass(item)"
            @click.stop="emit('inspect', item.key)"
          >
            <Icon
              :name="
                item.status === 'invalid' || item.status === 'add_failed'
                  ? 'xCircle'
                  : 'alertTriangle'
              "
              :size="14"
            />
            <span>{{ batchItemStatusLabel(item, true) }}</span>
          </button>
          <span v-else class="badge batch-status-badge" :class="batchItemStatusClass(item)">
            <span
              v-if="item.status === 'checking' || item.status === 'adding'"
              class="spinner mini-spinner"
            ></span>
            <span>{{ batchItemStatusLabel(item, true) }}</span>
          </span>
        </td>
      </template>

      <template #menu="{ selected }">
        <MenuButton
          icon="trash"
          class="danger mobile-only"
          :disabled="controlsLocked || !removableFrom(selected).length"
          @click="removeSelectedBatch(selected)"
        >
          {{ t.storeBatchRemove(removableFrom(selected).length) }}
        </MenuButton>
        <MenuButton
          icon="close"
          class="mobile-only"
          :disabled="controlsLocked || !hasNonActiveItems"
          @click="clearAllBatch"
        >
          {{ t.storeBatchClear }}
        </MenuButton>
      </template>
    </ClientDataTable>
  </section>
</template>

<style scoped>
.batch-queue {
  display: flex;
  flex-direction: column;
  gap: var(--s3);
}
.batch-queue-header {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: var(--s2);
  flex-wrap: wrap;
}
.batch-summary {
  font-size: var(--xs);
}
.batch-queue :deep(td) {
  vertical-align: middle;
}
.batch-queue :deep(th:nth-child(2)) {
  width: auto;
}
.batch-queue :deep(th.batch-col-version) {
  width: 19%;
}
.batch-queue :deep(th.batch-col-tags) {
  width: 17%;
}
.batch-queue :deep(th.batch-col-size) {
  width: 12%;
}
.batch-queue :deep(th.batch-col-status) {
  width: 18%;
}
.batch-file-stack,
.version-stack {
  display: flex;
  flex-direction: column;
  align-items: flex-start;
  text-align: left;
  min-width: 0;
  gap: 2px;
}
.version-primary {
  color: var(--text);
  font-weight: var(--medium);
  font-size: var(--xs);
  font-variant-numeric: tabular-nums;
}
.batch-status-badge {
  display: inline-flex;
  align-items: center;
  gap: var(--s1);
}
.batch-status-button {
  border: 1px solid currentColor;
  min-height: 28px;
  padding: var(--s1) var(--s2);
  font-size: var(--xs);
  font-weight: var(--medium);
  cursor: pointer;
}
.batch-status-button.status-bad:not(:disabled):hover {
  background: var(--danger-bg);
  text-decoration: underline;
}
.batch-status-button.warning:not(:disabled):hover {
  background: var(--warning-bg);
  text-decoration: underline;
}
.batch-tags-button {
  min-height: 28px;
  padding: 2px var(--s1);
  border: 1px solid transparent;
  border-radius: var(--r1);
  background: transparent;
  max-width: 100%;
  display: inline-flex;
  align-items: center;
  text-align: left;
}
.batch-tags-button:not(:disabled) {
  cursor: pointer;
}
.batch-tags-button:not(:disabled):hover {
  border-color: var(--accent);
}
.warning {
  background: var(--warning-bg);
  color: var(--warning);
}
.mini-spinner {
  width: 12px;
  height: 12px;
}
@media (max-width: 600px) {
  .batch-col-version,
  .batch-col-tags,
  .batch-col-size,
  .batch-col-status {
    display: none;
  }
  .mobile-only.batch-mobile-badges {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--s1);
    margin-top: var(--s1);
  }
}
</style>
