<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import type { StoreDownloadVersion, StoreVersionOption } from '../api/types.ts'
import { useClientPagination } from '../composables/useClientPagination.ts'
import { usePageSizing } from '../composables/usePageSizing.ts'
import { useStoreVersions } from '../composables/useStoreVersions.ts'
import { bytes, formatVersionBuild, purchaseDate } from '../i18n/format.ts'
import { t } from '../i18n/index.ts'
import AppArtwork from '../components/AppArtwork.vue'
import ChoiceSelect from '../components/ChoiceSelect.vue'
import DataTable from '../components/DataTable.vue'
import ErrorText from '../components/ErrorText.vue'
import Icon from '../components/Icon.vue'
import Modal from '../components/Modal.vue'
import ModalAppHeader from '../components/ModalAppHeader.vue'
import TableRow from '../components/TableRow.vue'
import './downloadPicker.css'

const props = defineProps<{
  storeId: string
  ids: string[]
  names: Record<string, string>
  icons?: Record<string, string>
  busy: boolean
  errorCode?: string
}>()
const emit = defineEmits<{ close: []; confirm: [versions: StoreDownloadVersion[]] }>()

const { limit, choosePageSize } = usePageSizing(() => 'storeDownloadVersions')
const {
  apps,
  loading,
  errorCode: loadErrorCode,
  compatibilityTitles,
  decorate,
  fetchVersions,
} = useStoreVersions()

const specific = ref(false)
const itemId = ref(props.ids[0] ?? '')
const choices = ref<Record<string, { bundleId: string; cdHash: string; label: string }>>({})

const activeApp = computed(
  () =>
    apps.value.find((app) => app.id === itemId.value || app.bundleId === itemId.value) ??
    apps.value[0] ??
    null,
)
const appOptions = computed(() =>
  (apps.value.length ? apps.value.map((app) => app.id || app.bundleId) : props.ids).map((id) => {
    const app = apps.value.find((item) => item.id === id || item.bundleId === id)
    return { value: id, label: app?.name || props.names[id] || id }
  }),
)
const activeVersions = computed(() => decorate(activeApp.value?.versions))
const latestPackage = computed(() => {
  if (props.ids.length !== 1 || !activeApp.value?.productId) return null
  return activeApp.value.versions[0] ?? null
})
const pager = useClientPagination(() => activeVersions.value, {
  pageSize: limit,
  choosePageSize,
})
const columns = computed(() => [
  { key: 'version', label: t.value.version },
  { key: 'minimumOs', label: t.value.minimumOs },
])

function versionLabel(ver: StoreVersionOption): string {
  return formatVersionBuild(ver.version, ver.build)
}

function versionTitle(item: StoreVersionOption): string {
  return item.releasedAt ? purchaseDate(item.releasedAt) : versionLabel(item)
}

function versionMeta(item: StoreVersionOption): string {
  const parts: string[] = []
  if (activeApp.value?.productId && (item.bundleName || item.bundleId)) {
    parts.push(item.bundleName || item.bundleId)
  }
  if (item.releasedAt) parts.push(versionLabel(item))
  return parts.join('; ')
}

function pickVersion(ver: StoreVersionOption) {
  if (ver.inLibrary || loading.value || props.busy) return
  const baseLabel = versionLabel(ver)
  const bundleLabel =
    activeApp.value?.productId && ver.bundleName ? `${ver.bundleName} ${baseLabel}` : baseLabel
  const label = ver.releasedAt ? `${purchaseDate(ver.releasedAt)}, ${bundleLabel}` : bundleLabel
  choices.value = {
    ...choices.value,
    [itemId.value]: {
      bundleId: ver.bundleId,
      cdHash: ver.cdHash,
      label,
    },
  }
}

function finish(): StoreDownloadVersion[] {
  if (!specific.value) return []
  return Object.entries(choices.value).map(([id, choice]) => ({
    itemId: id,
    bundleId: choice.bundleId,
    cdHash: choice.cdHash,
  }))
}

async function loadVersions() {
  if (!props.ids.length) return
  const result = await fetchVersions(props.storeId, props.ids)
  if (result && !result.some((app) => app.id === itemId.value || app.bundleId === itemId.value)) {
    itemId.value = result[0]?.id || result[0]?.bundleId || props.ids[0] || ''
  }
}

watch(
  () => [props.storeId, props.ids.join(',')],
  () => {
    apps.value = []
    choices.value = {}
    itemId.value = props.ids[0] ?? ''
    pager.pageIndex.value = 0
    if (specific.value || props.ids.length === 1) void loadVersions()
  },
  { immediate: true },
)

watch(specific, (on) => {
  if (on && !apps.value.length && !loading.value) {
    void loadVersions()
  }
})

watch(itemId, () => {
  pager.pageIndex.value = 0
})
</script>

<template>
  <Modal :title="t.download" :dismissible="!busy" @close="emit('close')">
    <div class="download-picker">
      <ModalAppHeader
        v-if="ids.length === 1 && (activeApp || names[itemId])"
        :name="activeApp?.name || names[itemId] || itemId"
        :icon="activeApp?.icon || icons?.[itemId]"
      />
      <p
        v-if="ids.length === 1 && activeApp?.productId"
        class="muted mimicry-note mimicry-note-tight"
      >
        {{ t.storeProductMimicryNote }}
      </p>
      <fieldset class="download-mode" :disabled="busy" :aria-label="t.downloadVersion">
        <label>
          <input v-model="specific" type="radio" :value="false" name="store-download-mode" />
          {{ t.latestVersion }}
        </label>
        <div v-if="!specific && latestPackage" class="store-latest-package">
          <AppArtwork :src="latestPackage.icon" class="app-icon-mini" />
          <div class="store-latest-package-info">
            <strong>{{ versionTitle(latestPackage) }}</strong>
            <small v-if="versionMeta(latestPackage)" class="muted">
              {{ versionMeta(latestPackage) }}
            </small>
          </div>
        </div>
        <label>
          <input v-model="specific" type="radio" :value="true" name="store-download-mode" />
          {{ t.specificVersion }}
        </label>
      </fieldset>
      <template v-if="specific">
        <ChoiceSelect
          v-if="ids.length > 1"
          v-model="itemId"
          :options="appOptions"
          :label="t.name"
          :disabled="busy || loading"
        />
        <p
          v-if="ids.length > 1 && activeApp?.productId"
          class="muted mimicry-note mimicry-note-tight"
        >
          {{ t.storeProductMimicryNote }}
        </p>
        <div class="version-selection">
          <span>
            {{ t.selectedVersion }}:
            <strong>{{ choices[itemId]?.label ?? t.versionNotSelected }}</strong>
          </span>
        </div>
        <p v-if="ids.length > 1" class="muted">{{ t.otherAppsLatest }}</p>
        <DataTable
          :columns="columns"
          class="version-table"
          :aria-label="t.specificVersion"
          :aria-busy="loading"
          :inert="busy"
          :loading="loading"
          :empty="!!loadErrorCode || !pager.pagedItems.value.length"
          :empty-text="t.noValue"
          wrapper-class="version-table-wrap"
          scrollable
          :pagination="{ ...pager.pagination(loading || busy), pending: '' }"
          @page-size="pager.choosePageSize"
          @navigate="pager.navigate"
        >
          <template #loading>
            <span class="version-loading">
              <span>
                <span class="spinner" aria-hidden="true"></span>
                {{ t.loadingVersions }}
              </span>
            </span>
          </template>
          <TableRow
            v-for="item in pager.pagedItems.value"
            :key="item.bundleId + ':' + item.cdHash"
            :selectable="!(item.inLibrary || loading || busy)"
            :selected="
              choices[itemId]?.bundleId === item.bundleId && choices[itemId]?.cdHash === item.cdHash
            "
            @toggle="pickVersion(item)"
          >
            <td>
              <label class="version-option">
                <input
                  type="radio"
                  :name="'store-version-' + itemId"
                  :checked="
                    choices[itemId]?.bundleId === item.bundleId &&
                    choices[itemId]?.cdHash === item.cdHash
                  "
                  :disabled="item.inLibrary || loading || busy"
                  @change="pickVersion(item)"
                />
                <AppArtwork
                  v-if="activeApp?.productId"
                  :src="item.icon"
                  class="store-package-mini-icon version-option-icon"
                />
                <span>
                  <span class="version-label">
                    <span class="store-version-primary">{{ versionTitle(item) }}</span>
                    <span v-if="item.latest" class="badge latest-badge">{{ t.latestRelease }}</span>
                    <span v-if="item.inLibrary" class="badge downloaded-badge">
                      {{ t.downloaded }}
                    </span>
                  </span>
                  <small v-if="versionMeta(item)">{{ versionMeta(item) }}</small>
                </span>
              </label>
            </td>
            <td class="version-os-cell">
              <span class="mobile-only version-os-label">{{ t.minimumOs }}:</span>
              <span
                class="minimum-os"
                :class="'os-' + item.compatibility"
                :title="compatibilityTitles[item.compatibility]"
              >
                {{ item.minimumOs ? item.minimumOs + '+' : t.noValue }}
                <Icon
                  v-if="item.compatibility !== 'unknown'"
                  :name="item.compatibility === 'compatible' ? 'check' : 'close'"
                  :size="14"
                />
              </span>
              <span v-if="item.size > 0" class="version-size">{{ bytes(item.size) }}</span>
            </td>
          </TableRow>
        </DataTable>
      </template>
      <div v-if="loadErrorCode" class="version-error" role="alert">
        <p><ErrorText :code="loadErrorCode" /></p>
        <button :disabled="loading || busy" @click="loadVersions">
          {{ t.retryVersions }}
        </button>
      </div>
      <p v-if="errorCode" class="error" role="alert"><ErrorText :code="errorCode" /></p>
      <div class="modal-actions">
        <button :disabled="busy" @click="emit('close')">{{ t.cancel }}</button>
        <button
          class="primary"
          :class="{ pending: busy }"
          :disabled="busy || (specific && !Object.keys(choices).length)"
          :aria-busy="busy"
          @click="emit('confirm', finish())"
        >
          <span v-if="busy" class="spinner"></span>
          <Icon v-else name="download" :size="18" />
          {{ t.download }}
        </button>
      </div>
    </div>
  </Modal>
</template>

<style scoped>
.store-latest-package {
  display: flex;
  align-items: center;
  gap: var(--s2);
  margin-left: var(--s5);
  padding: var(--s2) var(--s3);
  border-radius: var(--r2);
  background: var(--soft);
  border: 1px solid var(--subtle-line);
}
.store-latest-package-info {
  display: grid;
  gap: 2px;
  min-width: 0;
  font-size: var(--sm);
}
.store-latest-package-info strong {
  font-weight: var(--medium);
  font-variant-numeric: tabular-nums;
  overflow-wrap: anywhere;
}
.mimicry-note-tight {
  margin-top: calc(-1 * var(--s2));
}
.store-version-primary {
  font-weight: var(--medium);
  font-variant-numeric: tabular-nums;
}
</style>
