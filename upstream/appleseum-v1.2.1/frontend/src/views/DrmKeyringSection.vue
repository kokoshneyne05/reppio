<script setup lang="ts">
import { useTimeoutFn } from '@vueuse/core'
import { computed, onMounted, ref, watch } from 'vue'
import { apiErrorCode } from '../api/errors.ts'
import { api } from '../api/http.ts'
import { nextSortDirection } from '../api/pagination.ts'
import { matchesSearch, prepareSearchQuery } from '../api/searchNorm.ts'
import type { DrmKeyExport, DrmKeyList, DrmKeySource, DrmKeySummary, State } from '../api/types.ts'
import { useAlive, useLatest } from '../composables/lifetime.ts'
import { useAction } from '../composables/useAction.ts'
import { useClientPagination } from '../composables/useClientPagination.ts'
import { usePageSizing } from '../composables/usePageSizing.ts'
import { date } from '../i18n/format.ts'
import { t, useErrorMessage } from '../i18n/index.ts'
import { copyText, downloadFile } from '../platform/browser.ts'
import ConfirmDialog from '../components/ConfirmDialog.vue'
import DataTable from '../components/DataTable.vue'
import Icon from '../components/Icon.vue'
import ListMenu from '../components/ListMenu.vue'
import MenuButton from '../components/MenuButton.vue'
import Modal from '../components/Modal.vue'
import TableRow from '../components/TableRow.vue'
import TableToolbar from '../components/TableToolbar.vue'
import type { TableColumn } from '../components/table.ts'
import OneTimeDrmDialog from './OneTimeDrmDialog.vue'

const copyConfirmMs = 2_000

const props = defineProps<{ state: State }>()
const alive = useAlive()
const latest = useLatest()
const items = ref<DrmKeySummary[]>([])
const loading = ref(false)
const query = ref('')
const sort = ref('updatedAt')
const direction = ref<'asc' | 'desc'>('desc')
const selected = ref(new Set<string>())
const menu = ref(false)
const dialog = ref<'add' | 'export' | 'delete' | null>(null)
const deleteTargets = ref<DrmKeySummary[]>([])
const exported = ref<DrmKeyExport | null>(null)
const { limit, choosePageSize } = usePageSizing(() => 'drmKeys')
const { code: errorCode, message: error } = useErrorMessage()
const { busy, run } = useAction(errorCode)
const {
  isPending: copied,
  start: showCopied,
  stop: hideCopied,
} = useTimeoutFn(() => {}, copyConfirmMs, { immediate: false })

const columns = computed<TableColumn[]>(() => [
  { key: 'account', label: t.value.drmKeyringAccount, class: 'drm-account' },
  { key: 'dsid', label: t.value.drmKeyringDsid, class: 'drm-dsid' },
  { key: 'keyIds', label: t.value.drmKeyringKeyIds, class: 'drm-keyids' },
  { key: 'source', label: t.value.drmKeyringSource, class: 'drm-source' },
  { key: 'updatedAt', label: t.value.drmKeyringUpdatedAt, class: 'drm-updated' },
])

function sourceText(source: DrmKeySource) {
  switch (source) {
    case 'imported':
      return t.value.drmKeyringSourceImported
    case 'one_time':
      return t.value.drmKeyringSourceOneTime
    default:
      return t.value.drmKeyringSourceAuto
  }
}

const filtered = computed(() => {
  const q = prepareSearchQuery(query.value)
  if (!q.norm) return items.value
  return items.value.filter((item) =>
    matchesSearch(
      [
        item.label,
        item.dsid,
        item.userHex,
        '0x' + item.userHex,
        ...item.keyIds,
        sourceText(item.source),
      ],
      q,
    ),
  )
})

function compareDsid(a: string, b: string): number {
  try {
    const left = BigInt(a)
    const right = BigInt(b)
    return left < right ? -1 : left > right ? 1 : 0
  } catch {
    return a.localeCompare(b)
  }
}

function compareKeys(a: DrmKeySummary, b: DrmKeySummary): number {
  const dir = direction.value === 'asc' ? 1 : -1
  let cmp = 0
  switch (sort.value) {
    case 'account':
      cmp = (a.label || a.dsid).localeCompare(b.label || b.dsid)
      break
    case 'dsid':
      cmp = compareDsid(a.dsid, b.dsid)
      break
    case 'keyIds':
      cmp = (a.keyIds[0] ?? 0) - (b.keyIds[0] ?? 0)
      break
    case 'source':
      cmp = sourceText(a.source).localeCompare(sourceText(b.source))
      break
    default:
      cmp = a.updatedAt.localeCompare(b.updatedAt)
      break
  }
  return (cmp || compareDsid(a.dsid, b.dsid)) * dir
}

const sorted = computed(() => [...filtered.value].sort(compareKeys))
const pager = useClientPagination(() => sorted.value, {
  pageSize: limit,
  choosePageSize,
})

const allFilteredSelected = computed(
  () =>
    filtered.value.length > 0 &&
    selected.value.size === filtered.value.length &&
    filtered.value.every((item) => selected.value.has(item.dsid)),
)
const someFilteredSelected = computed(() => selected.value.size > 0 && !allFilteredSelected.value)
const selectedItems = computed(() => items.value.filter((item) => selected.value.has(item.dsid)))

watch(query, () => {
  pager.pageIndex.value = 0
})

watch(items, (list) => {
  const valid = new Set(list.map((item) => item.dsid))
  const next = new Set([...selected.value].filter((id) => valid.has(id)))
  if (next.size !== selected.value.size) selected.value = next
})

function changeSort(key: string) {
  errorCode.value = ''
  direction.value = nextSortDirection(sort.value, direction.value, key)
  sort.value = key
  pager.pageIndex.value = 0
}

function toggle(dsid: string) {
  if (busy.value) return
  const next = new Set(selected.value)
  if (next.has(dsid)) next.delete(dsid)
  else next.add(dsid)
  selected.value = next
}

function selectAll() {
  selected.value = new Set(filtered.value.map((item) => item.dsid))
  menu.value = false
}

function clearSelection() {
  selected.value = new Set()
  menu.value = false
}

function toggleAll() {
  if (busy.value) return
  if (selected.value.size > 0) clearSelection()
  else selectAll()
}

async function load() {
  const current = latest.start()
  loading.value = true
  try {
    const res = await api.get<DrmKeyList>('/drm-keys')
    if (!current()) return
    items.value = res.items
  } catch (e) {
    if (current()) errorCode.value = apiErrorCode(e)
  } finally {
    if (current()) loading.value = false
  }
}

function openAdd() {
  errorCode.value = ''
  menu.value = false
  dialog.value = 'add'
}

function onKeyAdded() {
  dialog.value = null
  void load()
}

function openExport(item: DrmKeySummary) {
  if (busy.value) return
  menu.value = false
  exported.value = null
  hideCopied()
  errorCode.value = ''
  dialog.value = 'export'
  void run(async () => {
    const result = await api.post<DrmKeyExport>('/drm-keys/' + item.dsid + '/export')
    if (!alive()) return
    exported.value = result
  })
}

function exportSelected() {
  if (selectedItems.value.length !== 1) return
  openExport(selectedItems.value[0])
}

async function copyToken() {
  if (!exported.value) return
  try {
    await copyText(exported.value.token)
    errorCode.value = ''
    showCopied()
  } catch {
    errorCode.value = 'copy_failed'
  }
}

function downloadJson() {
  if (!exported.value) return
  downloadFile(
    new Blob([exported.value.json], { type: 'application/json' }),
    exported.value.filename,
  )
}

function askDeleteSelected() {
  if (!selectedItems.value.length) return
  menu.value = false
  deleteTargets.value = [...selectedItems.value]
  errorCode.value = ''
  dialog.value = 'delete'
}

function confirmDelete() {
  if (!deleteTargets.value.length) return
  const targets = [...deleteTargets.value]
  return run(async () => {
    let removedCount = 0
    try {
      for (const target of targets) {
        await api.delete('/drm-keys/' + target.dsid)
        removedCount++
      }
    } finally {
      if (removedCount > 0 && alive()) {
        await load()
        if (alive()) {
          const remaining = new Set(items.value.map((item) => item.dsid))
          deleteTargets.value = deleteTargets.value.filter((item) => remaining.has(item.dsid))
        }
      }
    }
    if (!alive()) return
    selected.value = new Set()
    dialog.value = null
    deleteTargets.value = []
  })
}

function closeDialog() {
  if (busy.value) return
  dialog.value = null
  menu.value = false
  exported.value = null
  hideCopied()
  deleteTargets.value = []
  errorCode.value = ''
}

watch(
  () => props.state.account?.id,
  () => {
    void load()
  },
)

onMounted(() => {
  void load()
})
</script>

<template>
  <section class="panel drm-panel" :aria-label="t.drmKeyringTitle">
    <div class="drm-heading">
      <h2>{{ t.drmKeyringTitle }}</h2>
      <p class="muted">{{ t.drmKeyringDescription }}</p>
    </div>

    <p v-if="errorCode && !dialog" class="notice" role="alert">{{ error }}</p>

    <DataTable
      class="drm-table"
      :columns="columns"
      :sort="sort"
      :direction="direction"
      :selection="{
        checked: allFilteredSelected,
        partial: someFilteredSelected,
        disabled: busy || (!filtered.length && !selected.size),
      }"
      :pagination="pager.pagination(loading || busy)"
      :loading="loading && !items.length"
      :empty="!loading && !filtered.length"
      :empty-text="prepareSearchQuery(query).norm ? t.emptySearch : t.drmKeyringEmpty"
      @sort="changeSort"
      @toggle-all="toggleAll"
      @page-size="pager.choosePageSize"
      @navigate="pager.navigate"
    >
      <template #toolbar>
        <TableToolbar
          v-model:query="query"
          :search-label="t.drmKeyringSearch"
          menu
          mobile-menu
          @menu="menu = true"
        >
          <button
            type="button"
            class="primary"
            :disabled="busy"
            :aria-label="t.drmKeyringAdd"
            :title="t.drmKeyringAdd"
            @click="openAdd"
          >
            <Icon name="plus" :size="18" />
            <span>{{ t.drmKeyringAdd }}</span>
          </button>
          <button
            type="button"
            class="desktop-only"
            :disabled="busy || selected.size !== 1"
            :aria-label="t.drmKeyringExport"
            :title="t.drmKeyringExport"
            @click="exportSelected"
          >
            <Icon name="copy" :size="18" />
            <span>{{ t.drmKeyringExport }}</span>
          </button>
          <button
            type="button"
            class="danger"
            :disabled="busy || !selected.size"
            :aria-label="t.remove"
            :title="t.remove"
            @click="askDeleteSelected"
          >
            <Icon name="trash" :size="18" />
            <span>{{ t.remove }}</span>
            <span v-if="selected.size">{{ t.countInParens(selected.size) }}</span>
          </button>
        </TableToolbar>
      </template>

      <TableRow
        v-for="item in pager.pagedItems.value"
        :key="item.dsid"
        selection
        selectable
        activatable
        :selected="selected.has(item.dsid)"
        :disabled="busy"
        :label="item.label || item.dsid"
        @toggle="toggle(item.dsid)"
        @activate="openExport(item)"
      >
        <td class="app-cell drm-account-cell">
          <div class="drm-account-summary">
            <div class="drm-item-title">
              <strong>{{ item.label || item.dsid }}</strong>
              <span v-if="item.current" class="drm-badge">{{ t.drmKeyringCurrentAccount }}</span>
            </div>
            <span class="mobile-only app-meta mono">
              {{ t.drmKeyringDsid }}: {{ item.dsid }} (0x{{ item.userHex }})
            </span>
            <span class="mobile-only app-meta">
              {{ t.drmKeyringKeyIds }}: {{ item.keyIds.join(', ') }}; {{ sourceText(item.source) }}
            </span>
          </div>
        </td>
        <td class="detail-cell drm-dsid">
          <div class="drm-dsid-stack">
            <span class="mono">{{ item.dsid }}</span>
            <span class="mono drm-dsid-hex">0x{{ item.userHex }}</span>
          </div>
        </td>
        <td class="detail-cell mono drm-keyids">{{ item.keyIds.join(', ') }}</td>
        <td class="detail-cell drm-source">{{ sourceText(item.source) }}</td>
        <td class="detail-cell drm-updated">{{ date(item.updatedAt) }}</td>
      </TableRow>
    </DataTable>

    <Modal v-if="menu" :title="t.more" @close="closeDialog">
      <ListMenu
        :columns="columns"
        :sort="sort"
        :direction="direction"
        :error="error"
        :busy="busy"
        :searching="Boolean(prepareSearchQuery(query).norm)"
        :rows="filtered.length"
        :selected="selected.size"
        @sort="changeSort"
        @select-all="selectAll"
        @clear="clearSelection"
      >
        <MenuButton
          icon="copy"
          class="mobile-only"
          :disabled="busy || selected.size !== 1"
          @click="exportSelected"
        >
          {{ t.drmKeyringExport }}
        </MenuButton>
      </ListMenu>
    </Modal>

    <OneTimeDrmDialog
      v-if="dialog === 'add'"
      :title="t.drmKeyringAddTitle"
      @acquired="onKeyAdded"
      @close="closeDialog"
    />

    <Modal
      v-if="dialog === 'export'"
      :dismissible="!busy"
      :title="t.drmKeyringExportTitle"
      @close="closeDialog"
    >
      <div class="drm-modal-export">
        <p class="muted">{{ t.drmKeyringExportHint }}</p>
        <p v-if="busy && !exported" class="muted" role="status">
          <span class="spinner"></span>
          {{ t.settingsLoading }}
        </p>
        <div v-else-if="exported" class="drm-export-box">
          <div class="drm-modal-actions">
            <button type="button" class="primary" @click="copyToken">
              <Icon :name="copied ? 'check' : 'copy'" :size="16" />
              {{ copied ? t.drmKeyringCopied : t.drmKeyringCopy }}
            </button>
            <button type="button" @click="downloadJson">
              <Icon name="download" :size="16" />
              {{ t.drmKeyringDownloadFile }}
            </button>
          </div>
        </div>
        <div v-if="errorCode" class="drm-error" role="alert">
          {{ error }}
        </div>
      </div>
    </Modal>

    <ConfirmDialog
      v-if="dialog === 'delete' && deleteTargets.length"
      :busy="busy"
      :error="errorCode"
      :title="t.drmKeyringDeleteSelectedTitle(deleteTargets.length)"
      :action="t.remove"
      @close="closeDialog"
      @confirm="confirmDelete"
    >
      <p>{{ t.drmKeyringDeleteConfirmText }}</p>
      <p v-for="item in deleteTargets" :key="item.dsid" class="mono">
        {{ item.label || item.dsid }} ({{ item.dsid }})
      </p>
    </ConfirmDialog>
  </section>
</template>

<style scoped>
.drm-panel {
  margin-top: var(--s4);
}
.drm-heading {
  margin-bottom: var(--s3);
}
.drm-heading h2 {
  margin: 0;
}
.drm-heading p {
  margin: var(--s1) 0 0;
  font-size: var(--sm);
}
.drm-panel :deep(th.drm-dsid) {
  width: 18%;
}
.drm-panel :deep(th.drm-keyids) {
  width: 12%;
}
.drm-panel :deep(th.drm-source) {
  width: 22%;
}
.drm-panel :deep(th.drm-updated) {
  width: 15%;
}
.drm-dsid-stack {
  display: flex;
  flex-direction: column;
  gap: 2px;
  min-width: 0;
}
.drm-dsid-hex {
  font-size: var(--xs);
  color: var(--muted);
}
.drm-source {
  overflow-wrap: break-word;
}
.drm-account-summary {
  display: flex;
  flex-direction: column;
  gap: 2px;
  min-width: 0;
}
.drm-item-title {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: var(--s2);
  overflow-wrap: anywhere;
}
.drm-badge {
  display: inline-block;
  padding: 2px var(--s2);
  border-radius: var(--r1);
  background: var(--success-bg);
  color: var(--success);
  font-size: var(--xs);
  font-weight: var(--bold);
}
.drm-modal-export {
  display: flex;
  flex-direction: column;
  gap: var(--s3);
  margin-top: 0;
}
.drm-modal-export p {
  margin: 0;
}
.drm-modal-actions {
  display: flex;
  flex-wrap: wrap;
  gap: var(--s2);
}
.drm-modal-actions > button {
  flex: 1 1 auto;
}
.drm-error {
  color: var(--danger);
  font-size: var(--sm);
}
.mono {
  font-family: ui-monospace, SFMono-Regular, Menlo, Consolas, monospace;
  overflow-wrap: anywhere;
}
@media (max-width: 600px) {
  .drm-dsid,
  .drm-keyids,
  .drm-source,
  .drm-updated {
    display: none;
  }
}
</style>
