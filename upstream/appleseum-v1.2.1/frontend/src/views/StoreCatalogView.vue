<script setup lang="ts">
import { computed, defineAsyncComponent, reactive, ref, toRef } from 'vue'
import { useRouter } from 'vue-router'
import { api } from '../api/http.ts'
import type {
  State,
  StoreCatalogItem,
  StoreDownloadRequest,
  StoreDownloadVersion,
  StoreRefreshRequest,
} from '../api/types.ts'
import { useAlive } from '../composables/lifetime.ts'
import { type StoreFilters } from '../composables/storeFilterStorage.ts'
import { useReadError } from '../composables/useAction.ts'
import { useListScreen } from '../composables/useListScreen.ts'
import { useStoreCatalog } from '../composables/useStoreCatalog.ts'
import { t, useErrorMessage } from '../i18n/index.ts'
import ChoiceSelect from '../components/ChoiceSelect.vue'
import ErrorText from '../components/ErrorText.vue'
import Icon from '../components/Icon.vue'
import ListMenu from '../components/ListMenu.vue'
import MenuButton from '../components/MenuButton.vue'
import MessageDialog from '../components/MessageDialog.vue'
import Modal, { waitModalClose } from '../components/Modal.vue'
import StoreCatalogRow from '../components/StoreCatalogRow.vue'
import StoreFilterChips from '../components/StoreFilterChips.vue'
import ToggleSwitch from '../components/ToggleSwitch.vue'
import type { TableColumn } from '../components/table.ts'
import AppTable from './AppTable.vue'
import StoreFiltersDialog from './StoreFiltersDialog.vue'
import { loadStoreAppDetailsDialog, loadStoreDownloadDialog, warm } from './lazy.ts'

const StoreAppDetailsDialog = defineAsyncComponent(loadStoreAppDetailsDialog)
const StoreDownloadDialog = defineAsyncComponent(loadStoreDownloadDialog)
const props = defineProps<{ state: State; active: boolean; systemNotice?: boolean }>()
const emit = defineEmits<{ downloads: [] }>()

const router = useRouter()
const alive = useAlive()
const { code: errorCode, message: error } = useErrorMessage()

const list = reactive(
  useStoreCatalog({
    state: toRef(props, 'state'),
    error: useReadError(errorCode),
    active: toRef(props, 'active'),
  }),
)

const {
  notice,
  running: busyTask,
  busy,
  run,
  dialog,
  openDialog,
  closeDialog,
  toggle,
  selectAll,
  clearSelection,
  toggleAll,
  chosen,
} = useListScreen<StoreCatalogItem, 'source'>(list, errorCode, () => {})

const columns = computed<TableColumn[]>(() => [
  { key: 'name', label: t.value.name, sortable: list.canSort('name') },
  { key: 'releasedAt', label: t.value.version, sortable: list.canSort('releasedAt') },
  { key: 'size', label: t.value.size, sortable: list.canSort('size') },
  ...(list.showPublished
    ? [{ key: 'publishedAt', label: t.value.storePublished, sortable: list.canSort('publishedAt') }]
    : []),
])

const dialogTitle = computed(() => {
  if (dialog.value === 'source') return t.value.storeSourceMenu
  return t.value.more
})

const storeOptions = computed(() =>
  list.stores.length
    ? list.stores.map((item) => ({
        value: item.id,
        label: item.draft ? t.value.storeDraftSource : item.name || item.id,
        detail: item.draft ? item.releaseId || item.id : item.id,
      }))
    : [{ value: list.storeId, label: list.storeId }],
)

const filtersOpen = ref(false)

function openFiltersModal() {
  closeDialog()
  filtersOpen.value = true
}

function applyFilters(next: StoreFilters) {
  list.applyFilters(next)
  filtersOpen.value = false
}

function resetSearchAndFilters() {
  list.query = ''
  list.clearFilters()
}

const refreshPending = ref(false)
const refreshing = computed(() => refreshPending.value || Boolean(list.selectedStore?.syncing))
const refreshLabel = computed(() => (refreshing.value ? t.value.refreshingLabel : t.value.refresh))

async function refresh() {
  if (refreshing.value || busy.value) return
  refreshPending.value = true
  await run(async () => {
    await api.post('/store/refresh', {
      storeId: list.storeId,
    } satisfies StoreRefreshRequest)
    await list.loadStores(false)
    if (!alive()) return
    list.clearPages()
    await list.load(list.rows.length > 0)
  }, 'refresh')
  refreshPending.value = false
}

const downloading = ref<{
  storeId: string
  ids: string[]
  names: Record<string, string>
  icons: Record<string, string>
} | null>(null)

function download() {
  if (!chosen()) return
  const ids = [...list.marked]
  downloading.value = {
    storeId: list.storeId,
    ids,
    names: Object.fromEntries(list.rows.map((row) => [row.id, row.name])),
    icons: Object.fromEntries(list.rows.map((row) => [row.id, row.icon])),
  }
}

function downloadRow(row: StoreCatalogItem) {
  if (busy.value) return
  list.setSelection([row.id])
  download()
}

function startDownloads(versions: StoreDownloadVersion[]) {
  const current = downloading.value
  if (!current) return
  return run(async () => {
    await api.post('/store/downloads', {
      storeId: current.storeId,
      selection: { ids: current.ids, filter: null },
      versions,
    } satisfies StoreDownloadRequest)
    if (!alive()) return
    const closed = waitModalClose()
    downloading.value = null
    list.setSelection([])
    list.clearPages()
    emit('downloads')
    await closed
    if (alive()) await router.push({ name: 'library' })
  }, 'download')
}

const detailsTarget = ref<{
  storeId: string
  bundleId: string
  name?: string
  icon?: string
} | null>(null)
const canViewDetails = computed(() => list.marked.size === 1)

function openDetails() {
  if (!canViewDetails.value) return
  const [itemId] = list.marked
  if (!itemId) return
  const row = list.rows.find((item) => item.id === itemId)
  closeDialog()
  detailsTarget.value = {
    storeId: list.storeId,
    bundleId: itemId,
    name: row?.name,
    icon: row?.icon,
  }
}

const bannerError = computed(() => {
  if (errorCode.value) return ''
  return list.backgroundError || list.selectedStore?.error || ''
})
</script>

<template>
  <div>
    <AppTable
      v-model:query="list.query"
      :class="['store-catalog-table', { 'has-published': list.showPublished }]"
      :list="list"
      :columns="columns"
      :label="t.sourceAppleseumStore"
      :busy="busy"
      :waiting="refreshing && !list.rows.length"
      @toggle-all="toggleAll"
      @menu="openDialog('menu')"
    >
      <template #actions>
        <button
          class="primary"
          :class="{ pending: busyTask === 'download' }"
          :disabled="busy || !list.marked.size"
          :aria-busy="busyTask === 'download'"
          :aria-label="t.download"
          :title="t.download"
          @click="download"
          @pointerenter="list.marked.size && warm(loadStoreDownloadDialog)"
          @focus="list.marked.size && warm(loadStoreDownloadDialog)"
        >
          <Icon name="download" :size="18" />
          <span>{{ t.download }}</span>
          <span v-if="list.marked.size">{{ t.countInParens(list.marked.size) }}</span>
        </button>
        <button
          class="desktop-only"
          :disabled="busy || !canViewDetails"
          :aria-label="t.details"
          :title="t.details"
          @click="openDetails"
          @pointerenter="canViewDetails && warm(loadStoreAppDetailsDialog)"
          @focus="canViewDetails && warm(loadStoreAppDetailsDialog)"
        >
          <Icon name="eye" :size="18" />
          <span>{{ t.details }}</span>
        </button>
        <button
          class="refresh-button"
          :class="{ pending: refreshing }"
          :disabled="refreshing || busy"
          :aria-busy="refreshing"
          :aria-label="refreshLabel"
          :title="refreshLabel"
          @click="refresh"
        >
          <Icon name="refresh" :size="18" />
          <span>{{ refreshLabel }}</span>
        </button>
      </template>
      <template #before>
        <p v-if="bannerError && !systemNotice" class="notice" role="alert">
          <ErrorText :code="bannerError" />
        </p>
        <StoreFilterChips
          v-if="list.loaded"
          :filters="list.filters"
          :facets="list.facets"
          show-clear
          @remove="list.removeFilterChip"
          @clear="list.clearFilters"
        />
      </template>
      <template #empty>
        <strong>{{ list.query || list.activeFilterCount ? t.emptySearch : t.empty }}</strong>
        <p>
          {{
            list.query
              ? t.emptySearch
              : list.activeFilterCount
                ? t.storeEmptyFiltered
                : t.storeEmpty
          }}
        </p>
        <button
          v-if="list.activeFilterCount"
          class="primary"
          :disabled="busy"
          @click="resetSearchAndFilters"
        >
          {{ t.storeFilterReset }}
        </button>
        <button
          v-else-if="!list.query && !refreshing"
          class="primary"
          :disabled="busy"
          @click="refresh"
        >
          <Icon name="refresh" :size="18" />
          {{ t.refresh }}
        </button>
      </template>
      <StoreCatalogRow
        v-for="row in list.rows"
        :key="row.id"
        :row="row"
        :marked="list.marked.has(row.id)"
        :busy="busy"
        :show-published="list.showPublished"
        @toggle="toggle(row)"
        @activate="downloadRow(row)"
      />
    </AppTable>
    <MessageDialog
      v-if="!dialog && !filtersOpen && !downloading && !detailsTarget && (errorCode || notice)"
      :code="errorCode"
      :message="notice"
      @close="errorCode = notice = ''"
    />
    <StoreFiltersDialog
      v-if="filtersOpen"
      :facets="list.facets"
      :initial-filters="list.filters"
      @close="filtersOpen = false"
      @apply="applyFilters"
    />
    <Modal v-if="dialog" :dismissible="!busy" :title="dialogTitle" @close="closeDialog">
      <div v-if="dialog === 'source'" class="store-source-dialog">
        <ChoiceSelect
          v-model="list.storeId"
          :label="t.storeSourceLabel"
          :options="storeOptions"
          :disabled="busy || refreshing || storeOptions.length <= 1"
        />
      </div>
      <ListMenu
        v-else
        :columns="columns"
        :sort="list.sort"
        :direction="list.direction"
        :error="error"
        :busy="busy"
        :searching="Boolean(list.query || list.activeFilterCount)"
        :rows="list.rows.length"
        :selected="list.marked.size"
        @sort="list.changeSort"
        @select-all="selectAll"
        @clear="clearSelection"
      >
        <MenuButton
          icon="eye"
          class="mobile-only"
          :disabled="busy || !canViewDetails"
          @click="openDetails"
          @pointerenter="canViewDetails && warm(loadStoreAppDetailsDialog)"
          @focus="canViewDetails && warm(loadStoreAppDetailsDialog)"
        >
          {{ t.details }}
        </MenuButton>
        <MenuButton icon="filter" :disabled="busy" @click="openFiltersModal">
          {{ t.storeFiltersMenu(list.activeFilterCount) }}
        </MenuButton>
        <MenuButton icon="library" :disabled="busy" @click="openDialog('source')">
          {{ t.storeSourceMenu }}
        </MenuButton>
        <ToggleSwitch v-model="list.showPublished" :label="t.storeShowPublished" />
      </ListMenu>
    </Modal>
    <StoreAppDetailsDialog
      v-if="detailsTarget"
      :key="detailsTarget.storeId + ':' + detailsTarget.bundleId"
      :store-id="detailsTarget.storeId"
      :item-id="detailsTarget.bundleId"
      :name="detailsTarget.name"
      :icon="detailsTarget.icon"
      @close="detailsTarget = null"
    />
    <StoreDownloadDialog
      v-if="downloading"
      :store-id="downloading.storeId"
      :ids="downloading.ids"
      :names="downloading.names"
      :icons="downloading.icons"
      :busy="busy"
      :error-code="errorCode"
      @close="((downloading = null), (errorCode = ''))"
      @confirm="startDownloads"
    />
  </div>
</template>

<style>
.store-source-dialog {
  display: grid;
  gap: var(--s4);
}
.store-catalog-table th:nth-child(2) {
  width: auto;
}
.store-catalog-table th:nth-child(3) {
  width: 24%;
}
.store-catalog-table th:nth-child(4) {
  width: 14%;
}
.store-catalog-table.has-published th:nth-child(3) {
  width: 22%;
}
.store-catalog-table.has-published th:nth-child(4) {
  width: 12%;
}
.store-catalog-table.has-published th:nth-child(5) {
  width: 14%;
}
</style>
