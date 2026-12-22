<script setup lang="ts">
import { computed, ref } from 'vue'
import { apiErrorCode } from '../api/errors.ts'
import { api } from '../api/http.ts'
import type {
  DrmKeySummary,
  ExportMode,
  FileExport,
  Selection,
  SharePreflight,
  SharePreflightItem,
} from '../api/types.ts'
import ChoiceSelect from '../components/ChoiceSelect.vue'
import Modal from '../components/Modal.vue'
import PreflightIssueList from '../components/PreflightIssueList.vue'
import SegmentedControl from '../components/SegmentedControl.vue'
import type { IssueRow } from '../components/table.ts'
import { useAlive } from '../composables/lifetime.ts'
import { unbindPackages } from '../composables/unbind.ts'
import {
  defaultTargetDsid,
  drmTargetOptions,
  otherAccountOption,
} from '../composables/useDrmTargets.ts'
import { errorText, t, useErrorMessage } from '../i18n/index.ts'
import { downloadFile } from '../platform/browser.ts'
import OneTimeDrmDialog from './OneTimeDrmDialog.vue'

const props = defineProps<{
  selection: Selection
  initialPreflight: SharePreflight
  serviceMode?: boolean
}>()

const emit = defineEmits<{ updated: []; close: [] }>()

const alive = useAlive()
const preflight = ref<SharePreflight>(props.initialPreflight)
const mode = ref<ExportMode>('portable')
const targetDsid = ref(defaultTargetDsid(props.initialPreflight.keys))
const showAcquire = ref(false)
const { code: errorCode } = useErrorMessage()
const busyAction = ref<'export' | 'unbind' | 'acquire' | null>(null)
const busy = computed(() => busyAction.value !== null)

async function runAction(kind: 'export' | 'unbind' | 'acquire', fn: () => Promise<void>) {
  if (busyAction.value !== null) return
  busyAction.value = kind
  errorCode.value = ''
  try {
    await fn()
  } catch (e) {
    if (alive()) errorCode.value = apiErrorCode(e)
  } finally {
    if (alive()) busyAction.value = null
  }
}

const hasPortable = computed(() =>
  preflight.value.items.some((item) => item.fairPlay === 'portable'),
)
const showModeControls = computed(() => hasPortable.value && !props.serviceMode)

const exportModes = computed(() => [
  { value: 'portable' as const, label: t.value.exportModePortable },
  { value: 'account' as const, label: t.value.exportModeAccount },
])

const exportKeyOptions = computed(() => drmTargetOptions(preflight.value.keys, props.serviceMode))
const selectedKey = computed(
  () => preflight.value.keys.find((k) => k.dsid === targetDsid.value) ?? null,
)
const targetUserHex = computed(() => (selectedKey.value?.userHex ?? '').toLowerCase())

const boundItems = computed(() => preflight.value.items.filter((item) => item.fairPlay === 'bound'))
const unbindableBoundItems = computed(() =>
  boundItems.value.filter(
    (item) =>
      item.canUnbind &&
      item.canManage &&
      !(
        showModeControls.value &&
        mode.value === 'account' &&
        targetUserHex.value !== '' &&
        item.sinfUserHex.toLowerCase() === targetUserHex.value
      ),
  ),
)

function boundReason(item: SharePreflightItem) {
  const account = item.accountHint || (item.sinfUserHex ? '0x' + item.sinfUserHex : '')
  if (item.canUnbind && item.canManage) return t.value.exportIssueBoundCanUnbind(account)
  if (!item.canManage) return t.value.exportIssueBoundReadOnly(account)
  if (showModeControls.value && mode.value === 'account' && targetUserHex.value !== '') {
    return t.value.exportIssueBoundDifferentAccount(account)
  }
  return t.value.exportIssueBoundNeedKey(account)
}

const issueRows = computed<IssueRow[]>(() => {
  const rows: IssueRow[] = []
  for (const item of preflight.value.items) {
    if (item.fairPlay === 'missing_license') {
      rows.push({
        id: item.id,
        name: item.name,
        icon: item.icon,
        tone: 'danger',
        reason: t.value.shareIssueMissingLicense,
      })
      continue
    }
    if (item.fairPlay !== 'bound') continue
    if (
      showModeControls.value &&
      mode.value === 'account' &&
      targetUserHex.value !== '' &&
      item.sinfUserHex.toLowerCase() === targetUserHex.value
    ) {
      continue
    }
    rows.push({
      id: item.id,
      name: item.name,
      icon: item.icon,
      tone: 'warning',
      reason: boundReason(item),
    })
  }
  return rows
})

function onSelectTarget(value: string) {
  if (value === otherAccountOption) {
    if (!props.serviceMode) showAcquire.value = true
    return
  }
  targetDsid.value = value
}

async function reloadPreflight() {
  const updated = await api.post<SharePreflight>('/shares/preflight', props.selection)
  if (!alive()) return false
  preflight.value = updated
  return true
}

function confirmExport() {
  const effectiveMode: ExportMode = showModeControls.value ? mode.value : 'portable'
  if (effectiveMode === 'account' && !selectedKey.value) return
  return runAction('export', async () => {
    const { url } = await api.post<FileExport>('/library/export', {
      ids: props.selection.ids,
      filter: props.selection.filter,
      mode: effectiveMode,
      targetDsid: effectiveMode === 'account' ? targetDsid.value : '',
    })
    if (!alive()) return
    downloadFile(url)
    emit('close')
  })
}

function unbindBound() {
  if (!unbindableBoundItems.value.length) return
  const targetIds = unbindableBoundItems.value.map((item) => item.id)
  return runAction('unbind', async () => {
    let unbound = 0
    try {
      for (const id of targetIds) {
        unbound += await unbindPackages([id])
      }
    } finally {
      if (unbound > 0 && alive()) {
        emit('updated')
        await reloadPreflight()
      }
    }
  })
}

function onKeyAcquired(key: DrmKeySummary) {
  showAcquire.value = false
  return runAction('acquire', async () => {
    if (!(await reloadPreflight())) return
    const unlockIds = preflight.value.items
      .filter((item) => item.fairPlay === 'bound' && item.canUnbind && item.canManage)
      .map((item) => item.id)
    if (unlockIds.length > 0) {
      const unbound = await unbindPackages(unlockIds, true)
      if (!alive()) return
      if (unbound > 0) {
        emit('updated')
        if (!(await reloadPreflight())) return
      }
    }
    targetDsid.value =
      preflight.value.keys.find((k) => k.dsid === key.dsid)?.dsid ??
      defaultTargetDsid(preflight.value.keys)
  })
}
</script>

<template>
  <Modal
    :dismissible="!busy"
    :title="showModeControls ? t.exportModeTitle : t.exportPrepareTitle"
    @close="!busy && emit('close')"
  >
    <div class="export-choice">
      <template v-if="showModeControls">
        <SegmentedControl
          v-model="mode"
          full
          :disabled="busy"
          :label="t.exportModeTitle"
          :options="exportModes"
        />
        <p class="muted">
          {{ mode === 'portable' ? t.exportModePortableHint : t.exportModeAccountHint }}
        </p>
        <label v-if="mode === 'account' && preflight.keys.length > 0" class="export-key-field">
          <span>{{ t.shareTargetKey }}</span>
          <ChoiceSelect
            :model-value="targetDsid"
            :label="t.shareTargetKey"
            :options="exportKeyOptions"
            :disabled="busy"
            @update:model-value="onSelectTarget"
          />
        </label>
        <div v-else-if="mode === 'account'" class="export-need-key">
          <p>{{ t.exportNeedDrmKey }}</p>
          <button type="button" class="primary" :disabled="busy" @click="showAcquire = true">
            {{ t.exportGetDrmKey }}
          </button>
        </div>
      </template>

      <div v-if="!showModeControls && boundItems.length > 0" class="export-warning-card">
        <p>{{ t.exportBoundWarning }}</p>
      </div>
      <div v-else-if="!showModeControls && issueRows.length === 0" class="export-ready-card">
        <p>{{ t.exportReady }}</p>
      </div>

      <PreflightIssueList
        v-if="issueRows.length > 0"
        class="export-issues-block"
        table-class="export-table"
        :heading="t.exportIssuesHeading(issueRows.length)"
        :rows="issueRows"
        :unbind-label="
          unbindableBoundItems.length > 0
            ? t.shareUnbindAll(unbindableBoundItems.length)
            : undefined
        "
        :unbinding="busyAction === 'unbind'"
        :busy="busy"
        @unbind="unbindBound"
      />

      <p v-if="errorCode" class="export-error" role="alert">{{ errorText(errorCode) }}</p>

      <div class="modal-actions">
        <button type="button" :disabled="busy" @click="emit('close')">
          {{ t.cancel }}
        </button>
        <button
          type="button"
          class="primary"
          :disabled="busy || (showModeControls && mode === 'account' && !selectedKey)"
          @click="confirmExport"
        >
          <span v-if="busyAction === 'export'" class="spinner"></span>
          {{ issueRows.length > 0 ? t.exportConfirmAnyway : t.exportConfirm }}
        </button>
      </div>
    </div>
    <OneTimeDrmDialog
      v-if="!serviceMode && showAcquire"
      @acquired="onKeyAcquired"
      @close="showAcquire = false"
    />
  </Modal>
</template>

<style scoped>
.export-choice {
  display: flex;
  flex-direction: column;
  gap: var(--s3);
}
.export-choice p {
  margin: 0;
}
.export-key-field {
  display: flex;
  flex-direction: column;
  gap: var(--s1);
  font-size: var(--sm);
}
.export-need-key,
.export-warning-card,
.export-ready-card {
  border-radius: var(--r2);
  padding: var(--s3);
  display: flex;
  flex-direction: column;
  gap: var(--s2);
  font-size: var(--sm);
}
.export-need-key,
.export-warning-card {
  background: var(--warning-bg);
  color: var(--warning);
}
.export-ready-card {
  background: var(--success-bg);
  color: var(--success);
}
.export-warning-card p,
.export-ready-card p {
  color: inherit;
  font-weight: var(--medium);
}
.export-issues-block:not(:first-child) {
  margin-top: var(--s1);
  padding-top: var(--s3);
  border-top: 1px solid var(--subtle-line);
}
.export-error {
  color: var(--danger);
  font-size: var(--sm);
}
.modal-actions {
  margin-top: var(--s1);
}
@media (max-width: 600px) {
  .modal-actions {
    margin-top: 0;
  }
}
</style>
