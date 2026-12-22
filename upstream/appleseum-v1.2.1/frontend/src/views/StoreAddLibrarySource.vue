<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref, watch } from 'vue'
import { apiErrorCode, isAbort } from '../api/errors.ts'
import { nextSortDirection } from '../api/pagination.ts'
import { listReadyLibraryItems } from '../api/storeAdmin.ts'
import { compareIsoTimestamps, compareVersionStrings } from '../api/storeSort.ts'
import type { LibraryItem } from '../api/types.ts'
import AppCell from '../components/AppCell.vue'
import DataTable from '../components/DataTable.vue'
import Icon from '../components/Icon.vue'
import ListMenu from '../components/ListMenu.vue'
import MenuButton from '../components/MenuButton.vue'
import Modal from '../components/Modal.vue'
import TableRow from '../components/TableRow.vue'
import TableToolbar from '../components/TableToolbar.vue'
import type { TableColumn } from '../components/table.ts'
import { useClientPagination } from '../composables/useClientPagination.ts'
import { usePageSizing } from '../composables/usePageSizing.ts'
import { bytes, date, purchaseDate } from '../i18n/format.ts'
import { errorText, t } from '../i18n/index.ts'

const libraryDebounceMs = 300

defineProps<{
  controlsLocked: boolean
  hasLibraryItem: (id: string) => boolean
}>()
const emit = defineEmits<{ toggle: [item: LibraryItem] }>()

const libraryQuery = ref('')
const libraryItems = ref<LibraryItem[]>([])
const loadingLibrary = ref(false)
const libraryError = ref('')
const librarySort = ref('createdAt')
const libraryDirection = ref<'asc' | 'desc'>('desc')
const libraryMenu = ref(false)
const { limit: libraryLimit, choosePageSize: chooseLibraryPageSize } = usePageSizing(
  () => 'storeAddLibrary',
)

const libraryColumns = computed<TableColumn[]>(() => [
  { key: '_pick', label: '', sortable: false, class: 'check-col' },
  { key: 'name', label: t.value.storeLibraryColApp, class: 'lib-col-app' },
  { key: 'version', label: t.value.storeColVersion, class: 'lib-col-version' },
  { key: 'size', label: t.value.storeColSize, class: 'lib-col-size' },
  { key: 'createdAt', label: t.value.date, class: 'lib-col-added' },
])
const librarySortColumns = computed(() => libraryColumns.value.slice(1))

const sortedLibrary = computed(() => {
  const dir = libraryDirection.value === 'asc' ? 1 : -1
  return [...libraryItems.value].sort((a, b) => {
    if (librarySort.value === 'version') {
      return (
        compareIsoTimestamps(a.releasedAt, b.releasedAt, dir) ||
        compareVersionStrings(a.version, b.version) * dir ||
        a.id.localeCompare(b.id) * dir
      )
    }
    if (librarySort.value === 'createdAt') {
      return compareIsoTimestamps(a.createdAt, b.createdAt, dir) || a.id.localeCompare(b.id) * dir
    }
    let cmp = 0
    if (librarySort.value === 'size') cmp = a.size - b.size
    else cmp = a.name.localeCompare(b.name)
    return (cmp || a.id.localeCompare(b.id)) * dir
  })
})

const pager = useClientPagination(() => sortedLibrary.value, {
  pageSize: libraryLimit,
  choosePageSize: chooseLibraryPageSize,
})

let libraryRequestId = 0
let libraryController: AbortController | null = null
let debounceTimer: ReturnType<typeof setTimeout> | null = null

function clearDebounce() {
  if (debounceTimer !== null) {
    clearTimeout(debounceTimer)
    debounceTimer = null
  }
}

async function loadLibrary() {
  clearDebounce()
  libraryController?.abort()
  const controller = new AbortController()
  libraryController = controller
  const current = ++libraryRequestId
  loadingLibrary.value = true
  libraryError.value = ''
  try {
    const items = await listReadyLibraryItems(libraryQuery.value, controller.signal)
    if (current !== libraryRequestId) return
    libraryItems.value = items
  } catch (error) {
    if (current !== libraryRequestId || isAbort(error)) return
    libraryError.value = apiErrorCode(error)
  } finally {
    if (libraryController === controller) libraryController = null
    if (current === libraryRequestId) loadingLibrary.value = false
  }
}

watch([libraryQuery, librarySort, libraryDirection], () => {
  pager.pageIndex.value = 0
})

watch(libraryQuery, () => {
  clearDebounce()
  debounceTimer = setTimeout(() => {
    debounceTimer = null
    void loadLibrary()
  }, libraryDebounceMs)
})

onMounted(() => {
  void loadLibrary()
})

onUnmounted(() => {
  clearDebounce()
  libraryController?.abort()
  libraryController = null
})

function changeLibrarySort(key: string) {
  libraryDirection.value = nextSortDirection(librarySort.value, libraryDirection.value, key)
  librarySort.value = key
  pager.pageIndex.value = 0
}
</script>

<template>
  <div class="source-pane">
    <DataTable
      :columns="libraryColumns"
      :sort="librarySort"
      :direction="libraryDirection"
      dense
      scrollable
      page-size-mode="fixed"
      :loading="loadingLibrary && !libraryItems.length"
      :pagination="pager.pagination(controlsLocked)"
      :empty="!loadingLibrary && !sortedLibrary.length"
      :empty-text="libraryQuery.trim() ? t.emptySearch : t.storeLibraryEmpty"
      @sort="changeLibrarySort"
      @page-size="pager.choosePageSize"
      @navigate="pager.navigate"
    >
      <template #toolbar>
        <TableToolbar
          v-model:query="libraryQuery"
          :search-label="t.storeLibrarySearchPlaceholder"
          menu
          mobile-menu
          @menu="libraryMenu = true"
        >
          <button
            type="button"
            class="desktop-only icon-button"
            :disabled="loadingLibrary || controlsLocked"
            :aria-label="t.refresh"
            :title="t.refresh"
            @click="loadLibrary"
          >
            <Icon name="refresh" :size="18" />
          </button>
        </TableToolbar>
      </template>

      <TableRow
        v-for="item in pager.pagedItems.value"
        :key="item.id"
        selection
        selectable
        :selected="hasLibraryItem(item.id)"
        :disabled="controlsLocked"
        :label="item.name"
        @toggle="emit('toggle', item)"
      >
        <AppCell :app="item" class="lib-col-app">
          <div class="lib-title-stack">
            <span class="app-meta">App ID: {{ item.appId }}</span>
            <span class="mobile-only app-meta">
              {{
                [
                  item.releasedAt ? purchaseDate(item.releasedAt) : '',
                  item.version,
                  bytes(item.size),
                  item.createdAt ? date(item.createdAt) : '',
                ]
                  .filter(Boolean)
                  .join('; ')
              }}
            </span>
          </div>
        </AppCell>
        <td class="detail-cell lib-col-version">
          <div class="version-stack">
            <span class="version-primary">
              {{ item.releasedAt ? purchaseDate(item.releasedAt) : item.version }}
            </span>
            <span v-if="item.releasedAt" class="app-meta">{{ item.version }}</span>
          </div>
        </td>
        <td class="detail-cell lib-col-size">{{ bytes(item.size) }}</td>
        <td class="detail-cell tabular lib-col-added">{{ date(item.createdAt) }}</td>
      </TableRow>
    </DataTable>

    <div v-if="libraryError" class="notice" role="alert">
      {{ errorText(libraryError) }}
    </div>

    <Modal v-if="libraryMenu" :title="t.more" @close="libraryMenu = false">
      <ListMenu
        :columns="librarySortColumns"
        :sort="librarySort"
        :direction="libraryDirection"
        error=""
        :busy="loadingLibrary || controlsLocked"
        :searching="!!libraryQuery.trim()"
        :rows="sortedLibrary.length"
        :selected="0"
        :selectable="false"
        @sort="changeLibrarySort"
      >
        <MenuButton
          icon="refresh"
          class="mobile-only"
          :disabled="loadingLibrary || controlsLocked"
          @click="((libraryMenu = false), loadLibrary())"
        >
          {{ t.refresh }}
        </MenuButton>
      </ListMenu>
    </Modal>
  </div>
</template>

<style scoped>
.source-pane {
  display: flex;
  flex-direction: column;
  gap: var(--s3);
}
.source-pane :deep(th:nth-child(2)) {
  width: auto;
}
.source-pane :deep(th.lib-col-version) {
  width: 22%;
}
.source-pane :deep(th.lib-col-size) {
  width: 14%;
}
.source-pane :deep(th.lib-col-added) {
  width: 22%;
}
.source-pane :deep(td) {
  vertical-align: middle;
}
.lib-title-stack,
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
@media (max-width: 600px) {
  .lib-col-version,
  .lib-col-size,
  .lib-col-added {
    display: none;
  }
}
</style>
