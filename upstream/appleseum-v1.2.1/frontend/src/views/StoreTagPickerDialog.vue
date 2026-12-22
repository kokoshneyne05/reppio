<script setup lang="ts">
import { computed } from 'vue'
import { matchesSearch, type SearchQuery } from '../api/searchNorm.ts'
import { sortTagsByWeight } from '../api/storeDomain.ts'
import { tagColorClass } from '../api/tagColors.ts'
import type { Tag } from '../api/types.ts'
import { allLocalizedValues, localizedText, t } from '../i18n/index.ts'
import type { TableColumn } from '../components/table.ts'
import { useStoreAdminContext } from './storeAdminContext.ts'
import StoreEntityPickerDialog from './StoreEntityPickerDialog.vue'
import { formatAliasesPreview, formatNamesPreview } from './storeAdminHelpers.ts'

interface TagPickerRow {
  tag: Tag
  appsPreview: string
  memberCount: number
  searchTerms: string[]
}

defineProps<{ selectedIds: string[] }>()
const emit = defineEmits<{ close: []; confirm: [tagIds: string[]] }>()

const store = useStoreAdminContext()

const rows = computed<TagPickerRow[]>(() =>
  store.tags.value.map((tag) => {
    const prods = store.productsByTagId.value.get(tag.id) ?? []
    const buns = store.bundlesByTagId.value.get(tag.id) ?? []
    const memberLabels = [...prods.map((p) => p.name), ...buns.map((b) => b.name || b.id)]
    return {
      tag,
      appsPreview: formatNamesPreview(memberLabels),
      memberCount: memberLabels.length,
      searchTerms: [
        ...allLocalizedValues(tag.name),
        ...(tag.aliases ?? []),
        ...prods.flatMap((p) => [p.name, ...(p.aliases ?? [])]),
        ...buns.flatMap((b) => [b.id, b.name, ...(b.aliases ?? [])]),
      ],
    }
  }),
)

const columns = computed<TableColumn[]>(() => [
  { key: 'name', label: t.value.storeColTagName, class: 'picker-tag-name' },
  { key: 'weight', label: t.value.storeColTagWeight, class: 'picker-tag-weight' },
  { key: 'apps', label: t.value.storeColUsage, class: 'picker-tag-apps' },
  {
    key: 'aliases',
    label: t.value.storeColAliases,
    sortable: false,
    class: 'picker-tag-aliases',
  },
])

function filterTag(row: TagPickerRow, q: SearchQuery): boolean {
  return matchesSearch(row.searchTerms, q)
}

function sortTag(a: TagPickerRow, b: TagPickerRow, sortKey: string, dir: 1 | -1): number {
  let cmp = 0
  if (sortKey === 'weight') cmp = (a.tag.weight ?? 0) - (b.tag.weight ?? 0)
  else if (sortKey === 'apps') cmp = a.memberCount - b.memberCount
  else cmp = localizedText(a.tag.name).localeCompare(localizedText(b.tag.name))
  return cmp !== 0 ? cmp * dir : localizedText(a.tag.name).localeCompare(localizedText(b.tag.name))
}

function confirmOrdered(ids: string[]) {
  const picked = new Set(ids)
  const ordered = sortTagsByWeight(
    store.tags.value.filter((tag) => picked.has(tag.id)),
    (tag) => localizedText(tag.name),
  ).map((tag) => tag.id)
  emit('confirm', ordered)
}
</script>

<template>
  <StoreEntityPickerDialog
    :title="t.storePickTagTitle"
    :items="rows"
    :get-id="(row) => row.tag.id"
    :get-row-label="(row) => localizedText(row.tag.name)"
    :columns="columns"
    page-size-key="storePickTags"
    :search-label="t.storeTagsSearch"
    :empty-text="t.storePickTagEmpty"
    mode="select"
    :initial-selected="selectedIds"
    :clear-label="t.storePickTagClear"
    default-sort="weight"
    default-direction="desc"
    :filter="filterTag"
    :sort-by="sortTag"
    wrapper-class="picker-tags-wrap"
    @close="emit('close')"
    @confirm="confirmOrdered"
  >
    <template #row="{ item: row }">
      <td class="app-cell picker-tag-name">
        <div class="store-admin-row-text">
          <span class="badge store-tag-badge" :class="tagColorClass(row.tag.color)">
            {{ localizedText(row.tag.name) }}
          </span>
          <span class="mobile-only app-meta">
            {{ row.tag.weight ?? 0 }} · {{ t.itemCount(row.memberCount) }}
          </span>
        </div>
      </td>
      <td class="detail-cell tabular picker-tag-weight">{{ row.tag.weight ?? 0 }}</td>
      <td class="detail-cell picker-tag-apps">{{ row.appsPreview }}</td>
      <td class="detail-cell picker-tag-aliases">{{ formatAliasesPreview(row.tag.aliases) }}</td>
    </template>
  </StoreEntityPickerDialog>
</template>

<style scoped>
:deep(.picker-tags-wrap th.picker-tag-weight) {
  width: 10%;
}
:deep(.picker-tags-wrap th.picker-tag-apps) {
  width: 38%;
}
:deep(.picker-tags-wrap th.picker-tag-aliases) {
  width: 22%;
}
.picker-tag-apps,
.picker-tag-aliases {
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}
@media (max-width: 600px) {
  .picker-tag-weight,
  .picker-tag-apps,
  .picker-tag-aliases {
    display: none;
  }
}
</style>
