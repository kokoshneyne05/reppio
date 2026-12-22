<script setup lang="ts">
import { computed, reactive, ref, watch } from 'vue'
import { matchesSearch, prepareSearchQuery } from '../api/searchNorm.ts'
import type { LibraryVersion, LibraryVersionGroup } from '../api/types.ts'
import { maxSelectionSize } from '../api/types.ts'
import AppArtwork from '../components/AppArtwork.vue'
import DataTable from '../components/DataTable.vue'
import Icon from '../components/Icon.vue'
import LibraryVersionModal from '../components/LibraryVersionModal.vue'
import LibraryVersionTable from '../components/LibraryVersionTable.vue'
import Modal from '../components/Modal.vue'
import ModalAppHeader from '../components/ModalAppHeader.vue'
import SegmentedControl from '../components/SegmentedControl.vue'
import TableRow from '../components/TableRow.vue'
import type { TableColumn } from '../components/table.ts'
import { useClientPagination } from '../composables/useClientPagination.ts'
import { usePageSizing } from '../composables/usePageSizing.ts'
import { formatVersion, purchaseDate } from '../i18n/format.ts'
import { errorText, t } from '../i18n/index.ts'

const props = defineProps<{
  mode: 'share' | 'export' | 'delete'
  groups: LibraryVersionGroup[]
  extraDeleteIds?: string[]
  busy: boolean
  busyTask?: string
  error?: string
}>()

const emit = defineEmits<{
  confirm: [ids: string[], stopShares?: boolean]
  change: []
  close: []
}>()

const multiGroups = computed(() => props.groups.filter((g) => g.versions.length > 1))
const singleGroups = computed(() => props.groups.filter((g) => g.versions.length === 1))
const isSingleShortcut = computed(
  () =>
    multiGroups.value.length === 1 &&
    singleGroups.value.length === 0 &&
    !(props.extraDeleteIds?.length ?? 0),
)

type Preset = 'latest' | 'all' | 'older'
type ActivePreset = Preset | ''
const choices = reactive<Record<string, string[]>>({})
const editingGroupId = ref<string | null>(null)
const search = ref('')
const { limit, choosePageSize: setPageSize } = usePageSizing(() => 'versions')

function defaultForGroup(group: LibraryVersionGroup, p: Preset): string[] {
  if (props.mode === 'share') return group.versions[0] ? [group.versions[0].id] : []
  if (props.mode === 'delete') {
    const manageable = group.versions.filter((v) => v.canManage)
    if (p === 'older') {
      const latestId = group.versions[0]?.id
      return manageable.filter((v) => v.id !== latestId).map((v) => v.id)
    }
    return manageable.map((v) => v.id)
  }
  if (p === 'all') return group.versions.map((v) => v.id)
  return group.versions[0] ? [group.versions[0].id] : []
}

function applyPreset(next: ActivePreset) {
  if (!next || props.busy) return
  for (const group of multiGroups.value) {
    choices[group.id] = defaultForGroup(group, next)
  }
  emit('change')
}

watch(
  () => [props.groups, props.mode] as const,
  () => {
    const initial: Preset = props.mode === 'delete' ? 'all' : 'latest'
    for (const key of Object.keys(choices)) delete choices[key]
    for (const group of props.groups) {
      choices[group.id] = defaultForGroup(group, initial)
    }
    editingGroupId.value = null
    search.value = ''
  },
  { immediate: true },
)

const presetOptions = computed<readonly { value: ActivePreset; label: string }[]>(() => {
  if (props.mode === 'export') {
    return [
      { value: 'latest', label: t.value.latestVersions },
      { value: 'all', label: t.value.allVersions },
    ]
  }
  if (props.mode === 'delete') {
    return [
      { value: 'all', label: t.value.allVersions },
      { value: 'older', label: t.value.olderVersionsOnly },
    ]
  }
  return []
})

function sameIds(a: readonly string[], b: readonly string[]) {
  if (a.length !== b.length) return false
  const set = new Set(b)
  return a.every((id) => set.has(id))
}

const activePreset = computed<ActivePreset>(() => {
  if (!presetOptions.value.length || !multiGroups.value.length) return ''
  for (const option of presetOptions.value) {
    if (
      option.value &&
      multiGroups.value.every((group) =>
        sameIds(choices[group.id] ?? [], defaultForGroup(group, option.value as Preset)),
      )
    ) {
      return option.value
    }
  }
  return ''
})

const filteredMultiGroups = computed(() => {
  const q = prepareSearchQuery(search.value)
  if (!q.norm) return q.hasInput ? [] : multiGroups.value
  return multiGroups.value.filter((g) => matchesSearch([g.name], q))
})

const {
  pageIndex,
  pagedItems: pagedMultiGroups,
  choosePageSize,
  navigate,
  pagination,
} = useClientPagination(() => filteredMultiGroups.value, {
  pageSize: limit,
  choosePageSize: setPageSize,
})

watch(search, () => {
  pageIndex.value = 0
})

const columns = computed<TableColumn[]>(() => [
  { key: 'name', label: t.value.name, class: 'picker-col-app' },
  { key: 'version', label: t.value.version, class: 'picker-col-version' },
])

function selectionSummary(group: LibraryVersionGroup) {
  const ids = choices[group.id] ?? []
  if (ids.length === 0) return t.value.noneSelected
  if (ids.length === 1) {
    const found = group.versions.find((v) => v.id === ids[0])
    if (found) {
      const ver = formatVersion(found.version, found.minimumOs)
      const head = found.releasedAt ? purchaseDate(found.releasedAt) : ver
      const extra = [group.productId ? found.name : '', found.releasedAt ? ver : '']
        .filter(Boolean)
        .join('; ')
      return extra ? `${head}, ${extra}` : head
    }
  }
  return t.value.versionsSelected(ids.length, group.versions.length)
}

function setGroupSelection(groupId: string, ids: string[]) {
  choices[groupId] = ids
  editingGroupId.value = null
  emit('change')
}

function toggleShortcutVersion(group: LibraryVersionGroup, v: LibraryVersion) {
  if (props.busy || (props.mode === 'delete' && !v.canManage)) return
  if (props.mode === 'share') {
    choices[group.id] = [v.id]
    emit('change')
    return
  }
  const current = new Set(choices[group.id] ?? [])
  if (!current.delete(v.id)) current.add(v.id)
  choices[group.id] = group.versions.filter((item) => current.has(item.id)).map((item) => item.id)
  emit('change')
}

const editingGroup = computed(
  () => multiGroups.value.find((g) => g.id === editingGroupId.value) ?? null,
)

const resolvedIds = computed(() => {
  const ids: string[] = []
  for (const group of props.groups) {
    ids.push(...(choices[group.id] ?? []))
  }
  if (props.mode === 'delete' && props.extraDeleteIds?.length) {
    ids.push(...props.extraDeleteIds)
  }
  return ids
})

const overLimit = computed(() => resolvedIds.value.length > maxSelectionSize)

const modalTitle = computed(() => {
  if (props.mode === 'delete' && props.error) return t.value.actionFailed
  if (props.mode === 'delete') return t.value.confirmDelete
  return isSingleShortcut.value && props.mode === 'share'
    ? t.value.chooseVersion
    : t.value.chooseVersions
})

const hintText = computed(() => {
  if (props.mode === 'share') return t.value.shareVersionHint
  if (props.mode === 'export') return t.value.exportVersionHint
  return t.value.deleteVersionHint
})

const actionLabel = computed(() => {
  const count = resolvedIds.value.length
  const base =
    props.mode === 'share'
      ? t.value.continueAction
      : props.mode === 'export'
        ? t.value.exportAction
        : t.value.remove
  return `${base} ${t.value.countInParens(count)}`
})

const showSharedDeleteError = computed(
  () =>
    props.mode === 'delete' && (props.error === 'shared_files' || props.busyTask === 'forceDelete'),
)
</script>

<template>
  <Modal :dismissible="!busy" :title="modalTitle" @close="emit('close')">
    <div class="version-picker-dialog">
      <template v-if="isSingleShortcut && multiGroups[0]">
        <ModalAppHeader :name="multiGroups[0].name" :icon="multiGroups[0].icon" />
        <p v-if="multiGroups[0].productId" class="muted mimicry-note mimicry-note-tight">
          {{ t.storeProductMimicryNote }}
        </p>
        <SegmentedControl
          v-if="presetOptions.length"
          class="picker-preset"
          :model-value="activePreset"
          :label="t.chooseVersions"
          :options="presetOptions"
          @update:model-value="applyPreset"
        />
        <p v-if="mode === 'delete'" class="picker-hint">{{ t.deleteText }}</p>
        <LibraryVersionTable
          :versions="multiGroups[0].versions"
          :mode="mode === 'share' ? 'single' : 'multi'"
          :selected="choices[multiGroups[0].id] ?? []"
          :is-product="Boolean(multiGroups[0].productId)"
          :require-manage="mode === 'delete'"
          :busy="busy"
          @toggle="toggleShortcutVersion(multiGroups[0], $event)"
        />
      </template>

      <template v-else>
        <p class="picker-hint">{{ hintText }}</p>
        <p v-if="mode === 'delete'" class="picker-hint">{{ t.deleteText }}</p>

        <div v-if="presetOptions.length || multiGroups.length > 5" class="picker-toolbar">
          <SegmentedControl
            v-if="presetOptions.length"
            class="picker-preset"
            :model-value="activePreset"
            :label="t.chooseVersions"
            :options="presetOptions"
            :disabled="busy"
            @update:model-value="applyPreset"
          />
          <div v-if="multiGroups.length > 5" class="search picker-search">
            <Icon name="search" :size="18" />
            <input
              v-model="search"
              type="search"
              :placeholder="t.searchPlaceholder"
              :disabled="busy"
            />
          </div>
        </div>

        <DataTable
          :columns="columns"
          class="picker-table"
          :aria-label="t.chooseVersions"
          dense
          :empty="!filteredMultiGroups.length"
          :empty-text="t.emptySearch"
          :pagination="pagination(busy)"
          @page-size="choosePageSize"
          @navigate="navigate"
        >
          <TableRow
            v-for="group in pagedMultiGroups"
            :key="group.id"
            selectable
            :disabled="busy"
            @toggle="!busy && (editingGroupId = group.id)"
          >
            <td class="picker-app-cell">
              <div class="picker-row-trigger">
                <AppArtwork :src="group.icon" class="picker-app-icon" />
                <span class="picker-app-label">{{ group.name }}</span>
              </div>
            </td>
            <td class="picker-version-cell">
              <button
                type="button"
                class="picker-version-trigger"
                :disabled="busy"
                @click.stop="editingGroupId = group.id"
              >
                <span class="picker-version-label tabular">{{ selectionSummary(group) }}</span>
                <Icon name="down" :size="16" />
              </button>
            </td>
          </TableRow>
        </DataTable>

        <p v-if="singleGroups.length" class="picker-single-note">
          {{ t.otherSingleVersionApps(singleGroups.length) }}
        </p>
        <p v-if="mode === 'delete' && extraDeleteIds?.length" class="picker-single-note">
          {{ t.otherNonReadyItems(extraDeleteIds.length) }}
        </p>
      </template>

      <p v-if="overLimit" class="error" role="alert">{{ errorText('selection_too_large') }}</p>
      <p v-else-if="error" class="error" role="alert">
        {{ errorText(showSharedDeleteError ? 'shared_files' : error) }}
      </p>

      <div class="modal-actions">
        <button type="button" :disabled="busy" @click="emit('close')">{{ t.cancel }}</button>
        <button
          v-if="showSharedDeleteError"
          type="button"
          class="danger"
          :disabled="busy || !resolvedIds.length || overLimit"
          :aria-busy="busyTask === 'forceDelete'"
          @click="emit('confirm', resolvedIds, true)"
        >
          <span v-if="busyTask === 'forceDelete'" class="spinner"></span>
          <Icon v-else name="stop" :size="18" />
          {{ t.stopSharesAndDelete }}
        </button>
        <button
          v-else
          type="button"
          :class="mode === 'delete' ? 'danger' : 'primary'"
          :disabled="busy || !resolvedIds.length || overLimit"
          :aria-busy="busy"
          @click="emit('confirm', resolvedIds, false)"
        >
          <span v-if="busy" class="spinner"></span>
          {{ actionLabel }}
        </button>
      </div>
    </div>

    <LibraryVersionModal
      v-if="editingGroup"
      :app-name="editingGroup.name"
      :app-icon="editingGroup.icon"
      :versions="editingGroup.versions"
      :mode="mode === 'share' ? 'single' : 'multi'"
      :selected="choices[editingGroup.id] ?? []"
      :is-product="Boolean(editingGroup.productId)"
      :require-manage="mode === 'delete'"
      :busy="busy"
      @select="(id) => setGroupSelection(editingGroup!.id, [id])"
      @confirm="(ids) => setGroupSelection(editingGroup!.id, ids)"
      @close="editingGroupId = null"
    />
  </Modal>
</template>

<style scoped>
.version-picker-dialog {
  display: grid;
  gap: var(--s3);
}
.mimicry-note-tight {
  margin-top: calc(-1 * var(--s1));
}
.version-picker-dialog > * {
  min-width: 0;
}
.picker-hint {
  margin: 0;
  font-size: var(--sm);
  color: var(--muted);
}
.picker-preset {
  justify-self: center;
}
.picker-toolbar {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  justify-content: center;
  gap: var(--s2) var(--s3);
}
.picker-search {
  flex: 1 1 100%;
  width: 100%;
  max-width: none;
}
.version-picker-dialog :deep(.picker-table) {
  width: 100%;
  table-layout: fixed;
}
.version-picker-dialog :deep(.picker-table th.picker-col-app) {
  width: 55%;
}
.version-picker-dialog :deep(.picker-table th.picker-col-version) {
  width: 45%;
}
.version-picker-dialog :deep(.picker-table td) {
  vertical-align: middle;
}
.picker-row-trigger {
  display: flex;
  align-items: center;
  gap: var(--s2);
  min-width: 0;
  overflow: hidden;
}
.picker-version-trigger {
  display: flex;
  align-items: center;
  gap: var(--s2);
  width: 100%;
  min-width: 0;
  min-height: 0;
  padding: 0;
  border: 0;
  background: transparent;
  font: inherit;
  text-align: left;
  justify-content: space-between;
  color: var(--accent);
  overflow: hidden;
}
.picker-version-label {
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.picker-version-trigger :deep(svg) {
  flex-shrink: 0;
}
.picker-version-trigger:hover {
  background: transparent;
}
.picker-app-icon {
  width: 28px;
  height: 28px;
  border-radius: 7px;
  flex-shrink: 0;
}
.picker-app-icon :deep(svg) {
  width: 16px;
  height: 16px;
}
.picker-app-label {
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.picker-single-note {
  margin: 0;
  font-size: var(--xs);
  color: var(--muted);
}
.tabular {
  font-variant-numeric: tabular-nums;
}
.modal-actions {
  margin-top: var(--s1);
}
@media (max-width: 600px) {
  .version-picker-dialog .picker-preset {
    justify-self: stretch;
    width: 100%;
    grid-auto-columns: 1fr;
    margin: 0;
  }
  .picker-toolbar {
    justify-content: center;
  }
  .picker-search {
    max-width: none;
    width: 100%;
  }
  .version-picker-dialog :deep(.picker-table tbody tr) {
    grid-template-columns: minmax(0, 1fr);
    gap: var(--s1);
    padding: var(--s2) var(--s3);
  }
  .version-picker-dialog :deep(.picker-table td.picker-version-cell) {
    padding-left: calc(28px + var(--s2));
  }
  .picker-version-trigger {
    width: auto;
    justify-content: flex-start;
    gap: var(--s1);
  }
  .modal-actions {
    margin-top: 0;
  }
}
</style>
