<script setup lang="ts">
import { computed, defineAsyncComponent, reactive, ref, toRef, watch } from 'vue'
import { RouterLink, useRouter } from 'vue-router'
import { api } from '../api/http.ts'
import { fetchState } from '../api/state.ts'
import type { CatalogItem, DownloadRequest, DownloadVersion, State } from '../api/types.ts'
import { useActive, useAlive } from '../composables/lifetime.ts'
import type { CatalogSection } from '../composables/catalogSectionStorage.ts'
import { useReadError } from '../composables/useAction.ts'
import { useCatalog } from '../composables/useCatalog.ts'
import { useListScreen } from '../composables/useListScreen.ts'
import { percent } from '../i18n/format.ts'
import { errorText, t, useErrorMessage } from '../i18n/index.ts'
import CatalogRow from '../components/CatalogRow.vue'
import ConfirmationContent from '../components/ConfirmationContent.vue'
import Icon from '../components/Icon.vue'
import ListMenu from '../components/ListMenu.vue'
import MenuButton from '../components/MenuButton.vue'
import MessageDialog from '../components/MessageDialog.vue'
import Modal, { waitModalClose } from '../components/Modal.vue'
import SegmentedControl from '../components/SegmentedControl.vue'
import ToggleSwitch from '../components/ToggleSwitch.vue'
import AppTable from './AppTable.vue'
import StoreCatalogView from './StoreCatalogView.vue'
import { appColumns } from './columns.ts'
import { loadDownloadDialog, warm } from './lazy.ts'

const DownloadDialog = defineAsyncComponent(loadDownloadDialog)
const props = defineProps<{ state: State; systemNotice?: boolean }>()
const section = defineModel<CatalogSection>('section', { required: true })
const emit = defineEmits<{ expired: []; state: [value: State]; downloads: [] }>()
const router = useRouter()
const alive = useAlive()
const workspaceActive = useActive()
const serviceMode = computed(() => props.state.mode.service)
const showingStore = computed(() => serviceMode.value || section.value === 'store')
const storeMounted = ref(showingStore.value)
watch(showingStore, (on) => {
  if (on) storeMounted.value = true
})
const showingAppStore = computed(() => !showingStore.value)
const signedIn = computed(() => Boolean(props.state.account))
const appStoreMounted = ref(showingAppStore.value && signedIn.value)
watch(
  () => showingAppStore.value && signedIn.value,
  (on) => {
    if (on) appStoreMounted.value = true
  },
)
const sections = computed(() => [
  {
    value: 'store' as const,
    label: t.value.sourceAppleseumStore,
    icon: 'library',
    accent: true,
  },
  { value: 'appstore' as const, label: t.value.sourceAppStore, icon: 'app' },
])
const { code: errorCode, message: error } = useErrorMessage()
const list = reactive(
  useCatalog({
    state: toRef(props, 'state'),
    error: useReadError(errorCode),
    active: computed(() => workspaceActive.value && showingAppStore.value && signedIn.value),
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
} = useListScreen<CatalogItem, 'clearCatalog'>(list, errorCode, () => emit('expired'))

// Apple omits sizes of delisted apps, so the column appears only when it has values.
const showSize = computed(() => !list.delisted && list.rows.some((row) => row.size != null))
const columns = computed(() =>
  appColumns(
    showSize.value ? ['name', 'status', 'size', 'purchasedAt'] : ['name', 'status', 'purchasedAt'],
    list.canSort,
  ),
)
const dialogTitle = computed(() =>
  dialog.value === 'clearCatalog'
    ? errorCode.value
      ? t.value.actionFailed
      : t.value.clearAvailableCache
    : t.value.more,
)

const refreshPending = ref(false)
const refreshing = computed(() => refreshPending.value || props.state.catalog.status === 'loading')
const refreshPercent = computed(() => percent(props.state.catalog.progress ?? 0))
const refreshLabel = computed(() =>
  refreshing.value ? t.value.refreshing(refreshPercent.value) : t.value.refresh,
)
const waiting = computed(() => refreshing.value && !list.rows.length)

async function refresh() {
  if (refreshing.value || busy.value) return
  refreshPending.value = true
  await run(async () => {
    await api.post('/catalog/refresh')
    const next = await fetchState()
    if (!alive()) return
    emit('state', next)
    refreshPending.value = false
    list.clearPages()
    await list.load(true)
  }, 'refresh')
  refreshPending.value = false
}

function clearCatalog() {
  if (refreshing.value || !props.state.catalog.cached) return closeDialog()
  return run(async () => {
    await api.delete('/catalog')
    list.reset()
    const next = await fetchState()
    if (!alive()) return
    emit('state', next)
    closeDialog()
  }, 'clearCatalog')
}

const downloading = ref<{
  ids: string[]
  names: Record<string, string>
  icons: Record<string, string>
} | null>(null)

function download() {
  if (!chosen()) return
  return run(async () => {
    await list.updateSelectedDownloads()
    const ids = [...list.marked]
    if (!alive() || !chosen(ids.length)) return
    downloading.value = {
      ids,
      names: Object.fromEntries(list.rows.map((row) => [row.id, row.name])),
      icons: Object.fromEntries(list.rows.map((row) => [row.id, row.icon])),
    }
  }, 'download')
}

function downloadRow(row: CatalogItem) {
  if (busy.value) return
  list.setSelection([row.id])
  void download()
}

function startDownloads(versions: DownloadVersion[]) {
  return run(async () => {
    await api.post('/downloads', {
      selection: { ids: downloading.value?.ids ?? [], filter: null },
      versions,
    } satisfies DownloadRequest)
    if (!alive()) return
    // Modal restores its history entry on unmount; finish that before routing.
    const closed = waitModalClose()
    downloading.value = null
    list.setSelection([])
    list.clearPages()
    emit('downloads')
    await closed
    if (alive()) await router.push({ name: 'library' })
  }, 'download')
}
</script>
<template>
  <main class="workspace">
    <section class="list-section" :aria-label="t.available">
      <SegmentedControl
        v-if="!serviceMode"
        v-model="section"
        class="catalog-sections"
        :label="t.availableSections"
        :options="sections"
      />
      <StoreCatalogView
        v-if="storeMounted"
        v-show="showingStore"
        :active="workspaceActive && showingStore"
        :state="state"
        :system-notice="systemNotice"
        @downloads="emit('downloads')"
      />
      <div v-if="showingAppStore && !signedIn" class="panel appstore-signin-panel">
        <div class="section-icon">
          <Icon name="lock" :size="24" />
        </div>
        <h2>{{ t.appStoreSignInTitle }}</h2>
        <ul class="appstore-signin-list">
          <li>
            {{ t.appStoreSignInBefore }}
            <RouterLink class="appstore-signin-link" :to="{ name: 'login' }">
              {{ t.appStoreSignInLink }}
            </RouterLink>
            {{ t.appStoreSignInAfter }}
          </li>
          <li>
            {{ t.appStoreSignInAlt }}
            <button type="button" class="appstore-signin-link" @click="section = 'store'">
              {{ t.sourceAppleseumStore }}
            </button>
          </li>
        </ul>
      </div>
      <AppTable
        v-if="appStoreMounted"
        v-show="showingAppStore && signedIn"
        v-model:query="list.query"
        :list="list"
        :columns="columns"
        :label="t.available"
        :busy="busy"
        :waiting="waiting"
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
            @pointerenter="list.marked.size && warm(loadDownloadDialog)"
            @focus="list.marked.size && warm(loadDownloadDialog)"
          >
            <Icon name="download" :size="18" />
            <span>{{ t.download }}</span>
            <span v-if="list.marked.size">{{ t.countInParens(list.marked.size) }}</span>
          </button>
          <button
            class="refresh-button"
            :class="{ pending: refreshing, refreshing }"
            :disabled="refreshing || busy"
            :aria-busy="refreshing"
            :aria-label="refreshLabel"
            :title="refreshLabel"
            @click="refresh"
          >
            <Icon name="refresh" :size="18" />
            <span>{{ refreshLabel }}</span>
            <span v-if="refreshing" class="refresh-mobile-progress">({{ refreshPercent }})</span>
          </button>
        </template>
        <template #before>
          <p v-if="list.backgroundError && !systemNotice && !errorCode" class="notice" role="alert">
            {{ errorText(list.backgroundError) }}
          </p>
        </template>
        <template #empty>
          <strong>{{ list.query ? t.emptySearch : t.empty }}</strong>
          <p>{{ list.query ? t.emptySearch : t.availableEmpty }}</p>
          <button
            v-if="!list.query && !refreshing"
            class="primary"
            :disabled="busy"
            @click="refresh"
          >
            <Icon name="refresh" :size="18" />
            {{ t.refresh }}
          </button>
        </template>
        <CatalogRow
          v-for="row in list.rows"
          :key="row.id"
          :row="row"
          :marked="list.marked.has(row.id)"
          :busy="busy"
          :show-size="showSize"
          @toggle="toggle(row)"
          @activate="downloadRow(row)"
        />
      </AppTable>
    </section>
    <MessageDialog
      v-if="!dialog && !downloading && (errorCode || notice)"
      :code="errorCode"
      :message="notice"
      @close="errorCode = notice = ''"
    />
    <Modal v-if="dialog" :dismissible="!busy" :title="dialogTitle" @close="closeDialog">
      <ConfirmationContent
        v-if="dialog === 'clearCatalog'"
        :action="t.clearData"
        :busy="busy"
        :error="errorCode"
        @close="closeDialog"
        @confirm="clearCatalog"
      >
        <p>{{ t.clearAvailableCacheConfirm }}</p>
      </ConfirmationContent>
      <ListMenu
        v-else
        :columns="columns"
        :sort="list.sort"
        :direction="list.direction"
        :error="error"
        :busy="busy"
        :searching="!!list.query"
        :rows="list.rows.length"
        :selected="list.marked.size"
        @sort="list.changeSort"
        @select-all="selectAll"
        @clear="clearSelection"
      >
        <ToggleSwitch v-model="list.delisted" :label="t.delistedOnly" />
        <MenuButton
          icon="trash"
          :disabled="busy || refreshing || !state.catalog.cached"
          @click="openDialog('clearCatalog')"
        >
          {{ t.clearAvailableCache }}
        </MenuButton>
      </ListMenu>
    </Modal>
    <DownloadDialog
      v-if="downloading"
      :ids="downloading.ids"
      :names="downloading.names"
      :icons="downloading.icons"
      :busy="busy"
      :error="error"
      @close="((downloading = null), (errorCode = ''))"
      @confirm="startDownloads"
      @expired="emit('expired')"
    />
  </main>
</template>

<style>
.catalog-sections {
  margin: 0 auto var(--s3);
}
.appstore-signin-panel {
  max-width: var(--narrow);
  margin: var(--s6) auto 0;
}
.appstore-signin-list {
  display: grid;
  gap: var(--s2);
  margin: var(--s3) 0 0;
  padding-left: var(--s5);
  color: var(--muted);
  line-height: 1.6;
}
.appstore-signin-link {
  color: var(--accent);
  font-weight: var(--medium);
  text-decoration: underline;
  text-underline-offset: 2px;
  cursor: pointer;
}
button.appstore-signin-link {
  display: inline;
  padding: 0;
  min-height: 0;
  border: 0;
  border-radius: 0;
  background: transparent;
  font: inherit;
  line-height: inherit;
  vertical-align: baseline;
}
button.appstore-signin-link:hover {
  background: transparent;
}
.refresh-mobile-progress {
  display: none;
}
@media (max-width: 600px) {
  .toolbar .actions > .refresh-button.refreshing {
    width: var(--s16);
    flex-direction: column;
    padding: var(--s1);
    gap: 0;
  }
  .toolbar .actions > .refresh-button > .refresh-mobile-progress {
    display: block;
    font-size: var(--xs);
    line-height: 1;
    font-variant-numeric: tabular-nums;
  }
  .panel.appstore-signin-panel {
    margin-top: var(--s2);
    padding: var(--s4);
  }
  .appstore-signin-panel .section-icon {
    margin-bottom: var(--s3);
  }
}
</style>
