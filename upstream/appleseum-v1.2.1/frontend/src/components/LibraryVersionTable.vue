<script setup lang="ts">
import { computed, useId } from 'vue'
import type { LibraryVersion } from '../api/types.ts'
import { useClientPagination } from '../composables/useClientPagination.ts'
import { usePageSizing } from '../composables/usePageSizing.ts'
import { bytes, formatVersion, purchaseDate } from '../i18n/format.ts'
import { t } from '../i18n/index.ts'
import DataTable from './DataTable.vue'
import AppArtwork from './AppArtwork.vue'
import TableRow from './TableRow.vue'
import type { TableColumn } from './table.ts'

const props = defineProps<{
  versions: LibraryVersion[]
  mode: 'single' | 'multi'
  selected: string[]
  isProduct?: boolean
  requireManage?: boolean
  busy?: boolean
}>()

const emit = defineEmits<{ toggle: [version: LibraryVersion] }>()

const radioName = 'library-version-' + useId()
const { limit, choosePageSize: setPageSize } = usePageSizing(() => 'versions')
const {
  pagedItems: pagedVersions,
  choosePageSize,
  navigate,
  pagination,
} = useClientPagination(() => props.versions, {
  pageSize: limit,
  choosePageSize: setPageSize,
})

const newestId = computed(() => props.versions[0]?.id ?? '')

const columns = computed<TableColumn[]>(() => [
  { key: 'version', label: t.value.version },
  { key: 'size', label: t.value.detailsSize },
])

function versionLabel(v: LibraryVersion) {
  return formatVersion(v.version, v.minimumOs)
}

function versionTitle(v: LibraryVersion) {
  return v.releasedAt ? purchaseDate(v.releasedAt) : versionLabel(v)
}

function desktopSub(v: LibraryVersion) {
  return [props.isProduct ? v.name : '', v.releasedAt ? versionLabel(v) : '']
    .filter(Boolean)
    .join('; ')
}

function isSelected(v: LibraryVersion) {
  return props.selected.includes(v.id)
}

function isDisabled(v: LibraryVersion) {
  return Boolean(props.busy || (props.requireManage && !v.canManage))
}

function mobileMeta(v: LibraryVersion) {
  return [props.isProduct ? v.name : '', v.releasedAt ? versionLabel(v) : '', bytes(v.size)]
    .filter(Boolean)
    .join('; ')
}
</script>

<template>
  <div class="library-version-table-host">
    <DataTable
      :columns="columns"
      class="library-version-table"
      :aria-label="mode === 'single' ? t.chooseVersion : t.chooseVersions"
      dense
      scrollable
      wrapper-class="library-version-table-wrap"
      :empty="!versions.length"
      :empty-text="t.noValue"
      :pagination="pagination(busy)"
      @page-size="choosePageSize"
      @navigate="navigate"
    >
      <TableRow
        v-for="v in pagedVersions"
        :key="v.id"
        :selected="isSelected(v)"
        :selectable="!isDisabled(v)"
        :disabled="isDisabled(v)"
        @toggle="emit('toggle', v)"
      >
        <td>
          <label class="library-version-option" :class="{ disabled: isDisabled(v) }">
            <input
              v-if="mode === 'single'"
              type="radio"
              :name="radioName"
              :checked="isSelected(v)"
              :disabled="isDisabled(v)"
              @change="emit('toggle', v)"
            />
            <input
              v-else
              type="checkbox"
              :checked="isSelected(v)"
              :disabled="isDisabled(v)"
              @change="emit('toggle', v)"
            />
            <AppArtwork v-if="isProduct" :src="v.icon" class="library-ver-icon" />
            <span class="library-version-copy">
              <span class="library-version-head">
                <span class="tabular">{{ versionTitle(v) }}</span>
                <span v-if="v.id === newestId && versions.length > 1" class="badge latest-badge">
                  {{ t.newestDownloaded }}
                </span>
                <span v-if="requireManage && !v.canManage" class="badge warning">
                  {{ t.readOnlyVersion }}
                </span>
              </span>
              <small v-if="desktopSub(v)" class="desktop-only tabular">
                {{ desktopSub(v) }}
              </small>
              <small v-if="mobileMeta(v)" class="mobile-only tabular">{{ mobileMeta(v) }}</small>
            </span>
          </label>
        </td>
        <td class="library-version-size tabular">{{ bytes(v.size) }}</td>
      </TableRow>
    </DataTable>
  </div>
</template>

<style scoped>
.library-version-table-host {
  min-width: 0;
}
.library-version-table-host :deep(.library-version-table-wrap) {
  overflow: auto;
  max-height: min(55vh, 360px);
}
.library-version-table-host :deep(.library-version-table) {
  width: 100%;
  table-layout: fixed;
}
.library-version-table-host :deep(.library-version-table th:first-child) {
  width: auto;
}
.library-version-table-host :deep(.library-version-table th:nth-child(2)) {
  width: 6.5rem;
  text-align: right;
  white-space: nowrap;
}
.library-version-table-host :deep(.library-version-table td) {
  vertical-align: middle;
}
.library-version-table-host :deep(.page-size) {
  flex-wrap: wrap;
}
.library-version-option {
  display: flex;
  align-items: center;
  gap: var(--s2);
  min-height: 0;
  cursor: pointer;
  font-size: var(--sm);
}
.library-version-option.disabled {
  cursor: default;
  opacity: 0.7;
}
.library-version-option input[type='radio'],
.library-version-option input[type='checkbox'] {
  width: 18px;
  height: 18px;
  min-height: 18px;
  margin: 0;
  padding: 0;
  flex-shrink: 0;
  accent-color: var(--accent);
}
.library-version-option input[type='radio'] {
  border-radius: 50%;
}
.library-ver-icon {
  width: 24px;
  height: 24px;
  border-radius: 6px;
  flex-shrink: 0;
}
.library-ver-icon :deep(svg) {
  width: 15px;
  height: 15px;
}
.library-version-copy {
  display: grid;
  gap: 2px;
  min-width: 0;
}
.library-version-head {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 2px var(--s2);
  font-weight: var(--medium);
  line-height: 1.3;
}
.library-version-head .badge {
  padding: 1px 6px;
  line-height: 1.35;
}
.library-version-option small {
  display: block;
  font-size: var(--xs);
  color: var(--muted);
}
@media (min-width: 601px) {
  .library-version-option small.mobile-only {
    display: none;
  }
}
.library-version-size {
  text-align: right;
  font-size: var(--xs);
  color: var(--muted);
  white-space: nowrap;
}
@media (max-width: 600px) {
  .library-version-table-host :deep(.library-version-table tbody tr) {
    grid-template-columns: minmax(0, 1fr);
    padding: var(--s2) var(--s3);
  }
  .library-version-table-host :deep(.library-version-size) {
    display: none;
  }
  .library-version-option {
    min-height: 0;
  }
  .library-version-option small.desktop-only {
    display: none;
  }
  .library-version-option small.mobile-only {
    display: block;
  }
}
</style>
