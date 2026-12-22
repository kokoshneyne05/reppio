<script setup lang="ts">
import { computed, ref, useId, useTemplateRef, watch } from 'vue'
import type { Category } from '../api/types.ts'
import { countrySelectOptions } from '../i18n/countries.ts'
import { errorText, language, t } from '../i18n/index.ts'
import { useFileDrop } from '../composables/useFileDrop.ts'
import { useStoreAddBatch } from '../composables/useStoreAddBatch.ts'
import ChoiceSelect from '../components/ChoiceSelect.vue'
import Icon from '../components/Icon.vue'
import Modal from '../components/Modal.vue'
import SegmentedControl from '../components/SegmentedControl.vue'
import { useStoreAdminContext } from './storeAdminContext.ts'
import { formatStoreProgress } from './storeAdminHelpers.ts'
import StoreAddBatchTable from './StoreAddBatchTable.vue'
import StoreAddInspectDialog from './StoreAddInspectDialog.vue'
import StoreAddLibrarySource from './StoreAddLibrarySource.vue'
import StoreBundleProductPickerDialog from './StoreBundleProductPickerDialog.vue'
import StoreCategoryPickerDialog from './StoreCategoryPickerDialog.vue'
import StorePickerField from './StorePickerField.vue'
import StoreTagPickerDialog from './StoreTagPickerDialog.vue'
import './storeAdmin.css'

const emit = defineEmits<{ close: [] }>()

const store = useStoreAdminContext()
const owner = computed(() => store.selectedRepo.value?.owner ?? '')
const repo = computed(() => store.selectedRepo.value?.repo ?? '')
const busy = computed(() => store.busy.value)

const formId = useId()
const fileInput = useTemplateRef<HTMLInputElement>('fileInput')
const source = ref<'upload' | 'library'>('upload')
const inspectedKey = ref('')
const pickerTargetKey = ref('')
const metaTargetKey = ref('')
const metaCountryDraft = ref('')
const metaProductDraft = ref('')
const metaCategoriesDraft = ref<string[]>([])
const metaProductPickerOpen = ref(false)
const metaCatPickerOpen = ref(false)

const batch = useStoreAddBatch({
  owner: () => owner.value,
  repo: () => repo.value,
  bundles: () => store.bundles.value,
  onOverview: store.applyOverview,
})

const controlsLocked = computed(() => busy.value || batch.submitting.value)
const fileDrop = useFileDrop({
  enabled: () => source.value === 'upload',
  ready: () => !controlsLocked.value,
  drop: batch.enqueueFiles,
})

const sourceOptions = computed(() => [
  { value: 'upload' as const, label: t.value.storeSourceUpload, icon: 'upload' },
  { value: 'library' as const, label: t.value.storeSourceLibrary, icon: 'library' },
])

const inspectedItem = computed(() =>
  inspectedKey.value
    ? (batch.items.value.find((item) => item.key === inspectedKey.value) ?? null)
    : null,
)

const inspectedErrors = computed(() => {
  const item = inspectedItem.value
  if (!item) return []
  const list: string[] = []
  if (item.errorCode) list.push(errorText(item.errorCode))
  if (item.batchDuplicateKind === 'cd_hash') list.push(t.value.storeBatchDuplicateCdHash)
  if (item.batchDuplicateKind === 'version' && !item.allowSameVersion) {
    list.push(t.value.storeBatchDuplicateVersion)
  }
  for (const msg of item.checkResult?.errors ?? []) {
    if (!list.includes(msg)) list.push(msg)
  }
  return list
})

const pickerTargetItem = computed(() =>
  pickerTargetKey.value
    ? (batch.items.value.find((item) => item.key === pickerTargetKey.value) ?? null)
    : null,
)

const metaTargetItem = computed(() =>
  metaTargetKey.value
    ? (batch.items.value.find((item) => item.key === metaTargetKey.value) ?? null)
    : null,
)

const resolvedMetaCategories = computed(() =>
  metaCategoriesDraft.value
    .map((id) => store.categoryById.value.get(id))
    .filter((item): item is Category => Boolean(item)),
)

const selectedMetaProduct = computed(() =>
  metaProductDraft.value ? (store.productById.value.get(metaProductDraft.value) ?? null) : null,
)

const countryOptions = computed(() =>
  countrySelectOptions(
    language.value,
    t.value.storeCountryUnspecified,
    metaCountryDraft.value,
    store.countryUsageCounts.value,
  ),
)

const hasAddedItems = computed(() => batch.items.value.some((item) => item.status === 'added'))
const canSubmit = computed(
  () =>
    !busy.value && !batch.submitting.value && !batch.checking.value && batch.validCount.value > 0,
)

const activeProgressLabel = computed(() => {
  const active = batch.activeItem.value
  if (!active) return ''
  const text = active.progress ? formatStoreProgress(active.progress) : t.value.storeCheckLoading
  if (batch.submitting.value && batch.submitTotal.value > 1) {
    return t.value.storeBatchProgressFile(
      batch.submitIndex.value || 1,
      batch.submitTotal.value,
      `${active.label} (${text})`,
    )
  }
  return `${active.label}: ${text}`
})

watch(
  () => batch.items.value,
  (list) => {
    const keys = new Set(list.map((item) => item.key))
    if (inspectedKey.value && !keys.has(inspectedKey.value)) inspectedKey.value = ''
    if (pickerTargetKey.value && !keys.has(pickerTargetKey.value)) pickerTargetKey.value = ''
    if (metaTargetKey.value && !keys.has(metaTargetKey.value)) {
      metaTargetKey.value = ''
      metaProductPickerOpen.value = false
      metaCatPickerOpen.value = false
    }
  },
  { deep: false },
)

watch(source, () => {
  fileDrop.reset()
})

function onFilePicked() {
  const input = fileInput.value
  const files = [...(input?.files ?? [])]
  if (input) input.value = ''
  batch.enqueueFiles(files)
}

function onTagsSelected(tagIds: string[]) {
  if (pickerTargetKey.value) batch.setItemTags(pickerTargetKey.value, tagIds)
  pickerTargetKey.value = ''
}

function openMetaEditor(key: string) {
  const item = batch.items.value.find((entry) => entry.key === key)
  if (!item) return
  metaTargetKey.value = key
  metaProductDraft.value = item.productId
  metaCountryDraft.value = item.productId ? '' : (item.country ?? '').trim().toLowerCase()
  metaCategoriesDraft.value = item.productId ? [] : [...item.categoryIds]
  metaProductPickerOpen.value = false
  metaCatPickerOpen.value = false
}

function closeMetaEditor() {
  metaTargetKey.value = ''
  metaProductPickerOpen.value = false
  metaCatPickerOpen.value = false
}

function onMetaProductPicked(nextId: string) {
  metaProductDraft.value = nextId
  metaProductPickerOpen.value = false
  if (nextId) {
    metaCountryDraft.value = ''
    metaCategoriesDraft.value = []
  }
}

function saveMetaEditor() {
  if (!metaTargetKey.value) return
  const hasProd = Boolean(metaProductDraft.value)
  batch.setItemProduct(metaTargetKey.value, metaProductDraft.value)
  batch.setItemCountry(
    metaTargetKey.value,
    hasProd ? '' : metaCountryDraft.value.trim().toLowerCase(),
  )
  batch.setItemCategories(metaTargetKey.value, hasProd ? [] : metaCategoriesDraft.value)
  closeMetaEditor()
}

async function submit() {
  if (!canSubmit.value) return
  const res = await batch.submitAll()
  if (
    res.failedCount === 0 &&
    batch.errorCount.value === 0 &&
    batch.pendingCount.value === 0 &&
    res.addedCount > 0
  ) {
    emit('close')
  }
}
</script>

<template>
  <Modal
    :title="`${t.storeAddIpaTitle} — ${owner}/${repo}`"
    :wide="true"
    :dismissible="!controlsLocked"
    @close="$emit('close')"
  >
    <div class="store-admin-dialog">
      <SegmentedControl
        v-model="source"
        :label="t.storeAddIpaTitle"
        :options="sourceOptions"
        :disabled="controlsLocked"
        full
      />

      <div v-if="source === 'upload'" class="source-pane">
        <input
          ref="fileInput"
          type="file"
          multiple
          hidden
          accept=".ipa,application/octet-stream"
          @change="onFilePicked"
        />
        <div
          class="drop-box"
          :class="{ dragging: fileDrop.dragging.value, compact: batch.items.value.length > 0 }"
          v-on="fileDrop.handlers"
        >
          <Icon name="upload" :size="22" />
          <p class="muted drop-hint">{{ t.storeDropHint }}</p>
          <button type="button" :disabled="controlsLocked" @click="fileInput?.click()">
            <Icon name="import" :size="18" />
            {{ t.storePickFile }}
          </button>
        </div>
      </div>

      <StoreAddLibrarySource
        v-else
        :controls-locked="controlsLocked"
        :has-library-item="batch.hasLibraryItem"
        @toggle="batch.toggleLibraryItem"
      />

      <div v-if="batch.activeItem.value" class="progress-block" role="status">
        <p class="progress-row">
          <span class="spinner"></span>
          <span>{{ activeProgressLabel }}</span>
        </p>
        <div
          v-if="batch.activeItem.value.progress?.percent !== undefined"
          class="progress-bar"
          role="progressbar"
          :aria-label="activeProgressLabel"
          :aria-valuenow="batch.activeItem.value.progress.percent"
          aria-valuemin="0"
          aria-valuemax="100"
        >
          <div
            class="progress-fill"
            :style="{ width: `${batch.activeItem.value.progress.percent}%` }"
          ></div>
        </div>
      </div>

      <StoreAddBatchTable
        v-if="batch.items.value.length"
        :items="batch.items.value"
        :valid-count="batch.validCount.value"
        :pending-count="batch.pendingCount.value"
        :error-count="batch.errorCount.value"
        :controls-locked="controlsLocked"
        @remove-items="batch.removeItems"
        @clear-all="batch.clearNonActive"
        @inspect="(key) => (inspectedKey = key)"
        @pick-tags="(key) => (pickerTargetKey = key)"
        @pick-meta="openMetaEditor"
      />

      <div class="modal-actions store-admin-dialog-actions">
        <button type="button" :disabled="controlsLocked" @click="$emit('close')">
          {{ hasAddedItems ? t.close : t.cancel }}
        </button>
        <button type="button" class="primary" :disabled="!canSubmit" @click="submit">
          <span v-if="batch.submitting.value" class="spinner"></span>
          <Icon v-else name="plus" :size="18" />
          {{ t.storeSubmitAddIpaCount(batch.validCount.value) }}
        </button>
      </div>
    </div>

    <StoreTagPickerDialog
      v-if="pickerTargetItem"
      :selected-ids="pickerTargetItem.tagIds"
      @close="pickerTargetKey = ''"
      @confirm="onTagsSelected"
    />

    <Modal
      v-if="metaTargetItem"
      :title="t.storeEditBundleTitle(metaTargetItem.checkResult?.name || metaTargetItem.label)"
      :dismissible="!controlsLocked"
      @close="closeMetaEditor"
    >
      <form class="store-admin-dialog" @submit.prevent="saveMetaEditor">
        <StorePickerField
          :label="t.storeBundleProductLabel"
          kind="product"
          :product="selectedMetaProduct"
          :owner="owner"
          :repo="repo"
          :disabled="controlsLocked"
          @open="metaProductPickerOpen = true"
        />
        <p v-if="metaProductDraft" class="muted store-admin-field-hint">
          {{ t.storeBundleProductNote }}
        </p>
        <template v-else>
          <div class="store-admin-field">
            <label :for="formId + '-country'">{{ t.storeBundleCountryLabel }}</label>
            <ChoiceSelect
              :id="formId + '-country'"
              v-model="metaCountryDraft"
              :label="t.storeBundleCountryLabel"
              :options="countryOptions"
              clear-value=""
              :width="320"
              :disabled="controlsLocked"
            />
          </div>
          <StorePickerField
            :label="t.storeBundleCategoriesLabel"
            kind="categories"
            :items="resolvedMetaCategories"
            :disabled="
              controlsLocked || (!store.categories.value.length && !metaCategoriesDraft.length)
            "
            @open="metaCatPickerOpen = true"
          />
        </template>
        <div class="modal-actions store-admin-dialog-actions">
          <button type="button" :disabled="controlsLocked" @click="closeMetaEditor">
            {{ t.cancel }}
          </button>
          <button type="submit" class="primary" :disabled="controlsLocked">
            <Icon name="check" :size="18" />
            {{ t.storeSave }}
          </button>
        </div>
      </form>
    </Modal>

    <StoreBundleProductPickerDialog
      v-if="metaProductPickerOpen && metaTargetItem"
      :selected-product-id="metaProductDraft"
      :has-conflicting-fields="Boolean(metaCountryDraft || metaCategoriesDraft.length)"
      :busy="controlsLocked"
      @close="metaProductPickerOpen = false"
      @confirm="onMetaProductPicked"
    />

    <StoreCategoryPickerDialog
      v-if="metaCatPickerOpen && metaTargetItem"
      :selected-ids="metaCategoriesDraft"
      @close="metaCatPickerOpen = false"
      @confirm="(ids) => ((metaCategoriesDraft = ids), (metaCatPickerOpen = false))"
    />

    <StoreAddInspectDialog
      v-if="inspectedItem"
      :item="inspectedItem"
      :errors="inspectedErrors"
      :controls-locked="controlsLocked"
      @close="inspectedKey = ''"
      @toggle-allow-same-version="batch.toggleAllowSameVersion"
    />
  </Modal>
</template>

<style scoped>
.drop-box {
  border: 1px dashed var(--line);
  border-radius: var(--r2);
  padding: var(--s5);
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: var(--s3);
  text-align: center;
  background: var(--soft);
}
.drop-box.compact {
  padding: var(--s3) var(--s4);
  gap: var(--s2);
}
.drop-box.dragging {
  border-color: var(--accent);
  background: var(--selected);
}
.drop-box p {
  margin: 0;
  font-size: var(--sm);
  overflow-wrap: anywhere;
}
.drop-hint {
  display: none;
}
@media (hover: hover) and (pointer: fine) {
  .drop-hint {
    display: block;
  }
}
.progress-block {
  display: flex;
  flex-direction: column;
  gap: var(--s2);
}
.progress-row {
  display: flex;
  align-items: center;
  gap: var(--s2);
  margin: 0;
  font-size: var(--sm);
}
.progress-bar {
  width: 100%;
  height: 6px;
  border-radius: var(--pill);
  background: var(--soft);
  overflow: hidden;
}
.progress-fill {
  height: 100%;
  border-radius: var(--pill);
  background: var(--primary);
  transition: width var(--ease);
}
.store-admin-field :deep(.select-trigger) {
  width: 100%;
}
</style>
