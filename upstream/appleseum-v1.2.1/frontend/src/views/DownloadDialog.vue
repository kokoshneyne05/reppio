<script setup lang="ts">
import { computed, reactive } from 'vue'
import type { DownloadVersion } from '../api/types.ts'
import { useVersionPicker } from '../composables/useVersionPicker.ts'
import { purchaseDate } from '../i18n/format.ts'
import { t, errorText } from '../i18n/index.ts'
import type { OsCompatibility } from '../platform/device.ts'
import ChoiceSelect from '../components/ChoiceSelect.vue'
import DataTable from '../components/DataTable.vue'
import Icon from '../components/Icon.vue'
import Modal from '../components/Modal.vue'
import ModalAppHeader from '../components/ModalAppHeader.vue'
import TableRow from '../components/TableRow.vue'
import './downloadPicker.css'

const props = defineProps<{
  ids: string[]
  names: Record<string, string>
  icons?: Record<string, string>
  busy: boolean
  error: string
}>()
const emit = defineEmits<{ close: []; confirm: [versions: DownloadVersion[]]; expired: [] }>()
const picker = reactive(useVersionPicker(props.ids, props.names, () => emit('expired')))
const columns = computed(() => [
  { key: 'version', label: t.value.appVersion },
  { key: 'minimumOs', label: t.value.minimumOs },
])
const compatibilityTitles = computed<Record<OsCompatibility, string | undefined>>(() => ({
  compatible: t.value.osCompatible,
  incompatible: t.value.osIncompatible,
  unknown: undefined,
}))
const appOptions = computed(() =>
  props.ids.map((id) => ({ value: id, label: picker.names[id] || id })),
)
function versionMeta(item: { releasedAt?: string; latest?: boolean }): string {
  const released = item.releasedAt ? t.value.releasedOn(purchaseDate(item.releasedAt)) : ''
  if (!item.latest) return released
  if (!released) return t.value.latestRelease
  const latest = t.value.latestRelease
  return `${released}; ${latest.slice(0, 1).toLowerCase()}${latest.slice(1)}`
}
</script>

<template>
  <Modal :title="t.download" :dismissible="!busy" @close="emit('close')">
    <div class="download-picker">
      <ModalAppHeader
        v-if="ids.length === 1"
        :name="picker.names[picker.appId] || picker.appId"
        :icon="icons?.[picker.appId]"
      />
      <fieldset class="download-mode" :disabled="busy" :aria-label="t.downloadVersion">
        <label>
          <input
            v-model="picker.specific"
            type="radio"
            :value="false"
            name="download-version-mode"
          />
          {{ t.latestVersion }}
        </label>
        <label>
          <input
            v-model="picker.specific"
            type="radio"
            :value="true"
            name="download-version-mode"
          />
          {{ t.specificVersion }}
        </label>
      </fieldset>
      <template v-if="picker.specific">
        <ChoiceSelect
          v-if="ids.length > 1"
          v-model="picker.appId"
          :options="appOptions"
          :label="t.name"
          :disabled="busy"
        />
        <div class="version-selection">
          <span>
            {{ t.selectedVersion }}:
            <strong>{{ picker.choices[picker.appId]?.label ?? t.versionNotSelected }}</strong>
          </span>
        </div>
        <p v-if="ids.length > 1" class="muted">{{ t.otherAppsLatest }}</p>
        <DataTable
          :columns="columns"
          class="version-table"
          :aria-label="t.specificVersion"
          :aria-busy="picker.loading"
          :inert="busy"
          :loading="picker.loading"
          :empty="!!picker.errorCode || !picker.page || !picker.versions.length"
          :empty-text="t.noValue"
          wrapper-class="version-table-wrap"
          scrollable
          :pagination="{
            size: picker.limit,
            total: picker.page?.total,
            first: picker.canFirst,
            previous: picker.page?.previous,
            next: picker.page?.next,
            disabled: picker.loading || busy,
            pending: picker.navigating,
          }"
          @page-size="picker.choosePageSize"
          @navigate="picker.navigate"
        >
          <template #loading>
            <span class="version-loading">
              <span
                role="progressbar"
                :aria-label="t.loadingVersions"
                :aria-valuenow="picker.progress"
                :aria-valuemin="0"
                :aria-valuemax="100"
              >
                <span class="spinner" aria-hidden="true"></span>
                {{ t.loadingVersions }} {{ picker.progress }}%
              </span>
            </span>
          </template>
          <TableRow
            v-for="item in picker.versions"
            :key="item.id"
            :selectable="
              !(item.inLibrary || !!item.error || !item.version || picker.loading || busy)
            "
            :selected="picker.choices[picker.appId]?.id === item.id"
            @toggle="picker.choices[picker.appId] = { id: item.id, label: item.version }"
          >
            <td>
              <label class="version-option">
                <input
                  type="radio"
                  :name="'version-' + picker.appId"
                  :checked="picker.choices[picker.appId]?.id === item.id"
                  :disabled="
                    item.inLibrary || !!item.error || !item.version || picker.loading || busy
                  "
                  @change="picker.choices[picker.appId] = { id: item.id, label: item.version }"
                />
                <span>
                  <span class="version-label">
                    {{ item.error ? errorText(item.error) : item.version }}
                    <span v-if="item.inLibrary" class="badge downloaded-badge">
                      {{ t.downloaded }}
                    </span>
                  </span>
                  <small v-if="item.releasedAt || item.latest">{{ versionMeta(item) }}</small>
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
            </td>
          </TableRow>
        </DataTable>
        <div v-if="picker.errorCode" class="version-error" role="alert">
          <p>{{ errorText(picker.errorCode) }}</p>
          <button :disabled="picker.loading || busy" @click="picker.retry()">
            {{ t.retryVersions }}
          </button>
        </div>
      </template>
      <p v-if="error" class="error" role="alert">{{ error }}</p>
      <div class="modal-actions">
        <button :disabled="busy" @click="emit('close')">{{ t.cancel }}</button>
        <button
          class="primary"
          :disabled="busy || (picker.specific && !Object.keys(picker.choices).length)"
          :aria-busy="busy"
          @click="emit('confirm', picker.finish())"
        >
          <span v-if="busy" class="spinner"></span>
          <Icon v-else name="download" :size="18" />
          {{ t.download }}
        </button>
      </div>
    </div>
  </Modal>
</template>
