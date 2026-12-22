<script setup lang="ts">
import { computed, ref } from 'vue'
import { apiErrorCode } from '../api/errors.ts'
import { api } from '../api/http.ts'
import type {
  Account,
  DrmKeySummary,
  Selection,
  Share,
  SharePreflight,
  SharePreflightItem,
} from '../api/types.ts'
import { useAlive } from '../composables/lifetime.ts'
import { unbindPackages } from '../composables/unbind.ts'
import { shareSignatureReason, shareSignatureTone } from '../composables/useCodeSignFormat.ts'
import {
  buildShareTargets,
  defaultShareTargetValue,
  otherAccountOption,
  shareTargetSelectOptions,
} from '../composables/useDrmTargets.ts'
import { errorText, t, useErrorMessage } from '../i18n/index.ts'
import ChoiceSelect from '../components/ChoiceSelect.vue'
import Modal from '../components/Modal.vue'
import PreflightIssueList from '../components/PreflightIssueList.vue'
import type { IssueRow } from '../components/table.ts'
import OneTimeDrmDialog from './OneTimeDrmDialog.vue'

const props = defineProps<{
  selection: Selection
  initialPreflight: SharePreflight
  currentAccount?: Account | null
}>()
const emit = defineEmits<{ started: [share: Share]; updated: []; close: [] }>()

const alive = useAlive()
const preflight = ref<SharePreflight>(props.initialPreflight)
const targetValue = ref(
  defaultShareTargetValue(
    buildShareTargets(props.initialPreflight, props.currentAccount),
    props.initialPreflight.keys,
  ),
)
const showAcquireKey = ref(false)
const acquireHint = ref('')

const { code: errorCode } = useErrorMessage()
const busyAction = ref<'unbind' | 'share' | 'acquire' | null>(null)
const busy = computed(() => busyAction.value !== null)

async function runAction(kind: 'unbind' | 'share' | 'acquire', fn: () => Promise<void>) {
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

const candidates = computed(() => buildShareTargets(preflight.value, props.currentAccount))
const keyOptions = computed(() => shareTargetSelectOptions(candidates.value))

function onSelectTarget(value: string) {
  if (value === otherAccountOption) {
    openAcquire('')
    return
  }
  targetValue.value = value
}

const selectedTarget = computed(
  () => candidates.value.find((c) => c.value === targetValue.value) ?? null,
)
const selectedKey = computed(() =>
  selectedTarget.value?.dsid
    ? (preflight.value.keys.find((k) => k.dsid === selectedTarget.value!.dsid) ?? null)
    : null,
)
const targetUserHex = computed(() => selectedTarget.value?.userHex ?? '')

const portableItems = computed(() =>
  preflight.value.items.filter((item) => item.fairPlay === 'portable'),
)
const boundItems = computed(() => preflight.value.items.filter((item) => item.fairPlay === 'bound'))
const hasTargetSelector = computed(
  () => portableItems.value.length > 0 || boundItems.value.length > 0,
)
const portableNeedsKey = computed(() => portableItems.value.length > 0 && !selectedKey.value)
function isForeignBound(item: SharePreflightItem): boolean {
  return (
    item.fairPlay === 'bound' &&
    !(targetUserHex.value !== '' && item.sinfUserHex.toLowerCase() === targetUserHex.value)
  )
}

const unbindableForeignItems = computed(() =>
  boundItems.value.filter((item) => isForeignBound(item) && item.canUnbind && item.canManage),
)

const readyCount = computed(
  () =>
    preflight.value.items.filter((item) => {
      if (item.signature !== 'ok') return false
      if (item.fairPlay === 'open') return true
      if (item.fairPlay === 'portable') return !portableNeedsKey.value
      return item.fairPlay === 'bound' && !isForeignBound(item)
    }).length,
)

const hasInstallBlockers = computed(() =>
  preflight.value.items.some(
    (item) =>
      item.signature === 'invalid' || item.fairPlay === 'missing_license' || isForeignBound(item),
  ),
)

const issueRows = computed<IssueRow[]>(() => {
  const rows: IssueRow[] = []
  for (const item of preflight.value.items) {
    const reasons: string[] = []
    let tone: 'danger' | 'warning' = 'warning'
    if (item.signature !== 'ok') {
      reasons.push(shareSignatureReason(item, t.value))
      tone = shareSignatureTone(item)
    }
    if (item.fairPlay === 'missing_license') {
      reasons.push(t.value.shareIssueMissingLicense)
      tone = 'danger'
    } else if (isForeignBound(item)) {
      const account = item.accountHint || (item.sinfUserHex ? '0x' + item.sinfUserHex : '')
      if (item.canUnbind && item.canManage) {
        reasons.push(t.value.shareIssueForeignCanUnbind(account))
      } else if (!item.canManage) {
        reasons.push(t.value.exportIssueBoundReadOnly(account))
      } else {
        reasons.push(t.value.shareIssueForeignNeedKey(account))
      }
    }
    if (reasons.length > 0) {
      const displayName =
        item.productId && item.bundleName && item.bundleName !== item.name
          ? `${item.name} (${item.bundleName})`
          : item.name
      rows.push({
        id: item.id,
        name: displayName,
        icon: item.icon,
        tone,
        reason: reasons.join('; '),
      })
    }
  }
  return rows
})

const hasProblems = computed(() => issueRows.value.length > 0)

async function reloadPreflight() {
  const updated = await api.post<SharePreflight>('/shares/preflight', props.selection)
  if (!alive()) return
  preflight.value = updated
  const nextCandidates = buildShareTargets(updated, props.currentAccount)
  if (!nextCandidates.some((c) => c.value === targetValue.value)) {
    targetValue.value = defaultShareTargetValue(nextCandidates, updated.keys)
  }
}

function openAcquire(hint = '') {
  acquireHint.value = hint
  showAcquireKey.value = true
}

function onKeyAcquired(key: DrmKeySummary) {
  showAcquireKey.value = false
  return runAction('acquire', async () => {
    await reloadPreflight()
    if (!alive()) return
    const unlockIds = preflight.value.items
      .filter((item) => item.fairPlay === 'bound' && item.canUnbind && item.canManage)
      .map((item) => item.id)
    if (unlockIds.length > 0) {
      const unbound = await unbindPackages(unlockIds, true)
      if (!alive()) return
      if (unbound > 0) {
        emit('updated')
        await reloadPreflight()
        if (!alive()) return
      }
    }
    if (preflight.value.keys.some((k) => k.dsid === key.dsid)) {
      targetValue.value = `key:${key.dsid}`
    }
  })
}

function unbindForeign() {
  if (!unbindableForeignItems.value.length || busy.value) return
  const targetIds = unbindableForeignItems.value.map((item) => item.id)
  return runAction('unbind', async () => {
    let unbound = 0
    try {
      for (const id of targetIds) {
        unbound += await unbindPackages([id])
      }
    } finally {
      if (unbound > 0 && alive()) {
        await reloadPreflight()
        if (alive()) emit('updated')
      }
    }
  })
}

function confirmShare() {
  if (portableNeedsKey.value || busy.value) return
  return runAction('share', async () => {
    const started = await api.post<Share>('/shares', {
      ids: props.selection.ids,
      filter: props.selection.filter,
      targetDsid: selectedTarget.value?.dsid ?? '',
    })
    if (!alive()) return
    emit('started', started)
  })
}
</script>

<template>
  <Modal :dismissible="!busy" :title="t.sharePrepareTitle" @close="emit('close')">
    <div class="share-prepare">
      <label v-if="hasTargetSelector" class="prepare-field">
        <span>{{ t.shareTargetKey }}</span>
        <ChoiceSelect
          :model-value="targetValue"
          :label="t.shareTargetKey"
          :options="keyOptions"
          :summary="selectedTarget ? undefined : t.shareTargetNone"
          :disabled="busy || keyOptions.length === 0"
          @update:model-value="onSelectTarget"
        />
        <small class="prepare-field-hint">{{ t.shareTargetHint }}</small>
      </label>

      <div v-if="portableNeedsKey" class="prepare-card prepare-danger">
        <p>{{ selectedTarget ? t.sharePortableNeedKeyForSelected : t.sharePortableNeedKey }}</p>
        <div class="prepare-inline-actions">
          <button
            type="button"
            class="primary"
            :disabled="busy"
            @click="openAcquire(selectedTarget?.hint ?? '')"
          >
            {{ t.shareGetDrmKey }}
          </button>
        </div>
      </div>

      <div v-else-if="readyCount > 0" class="prepare-card prepare-success">
        <p>
          {{
            issueRows.length === 0
              ? t.shareReady(readyCount)
              : t.shareReadyPartial(readyCount, readyCount + issueRows.length)
          }}
        </p>
      </div>

      <PreflightIssueList
        v-if="issueRows.length > 0"
        class="prepare-issues-block"
        table-class="prepare-table"
        :heading="
          hasInstallBlockers
            ? t.shareIssuesHeading(issueRows.length)
            : t.shareWarningsHeading(issueRows.length)
        "
        :rows="issueRows"
        :unbind-label="
          unbindableForeignItems.length > 0
            ? t.shareUnbindAll(unbindableForeignItems.length)
            : undefined
        "
        :unbinding="busyAction === 'unbind'"
        :busy="busy"
        @unbind="unbindForeign"
      />

      <p v-if="errorCode" class="prepare-error" role="alert">{{ errorText(errorCode) }}</p>

      <div class="modal-actions">
        <button type="button" :disabled="busy" @click="emit('close')">{{ t.cancel }}</button>
        <button
          type="button"
          class="primary"
          :disabled="busy || portableNeedsKey"
          @click="confirmShare"
        >
          <span v-if="busyAction === 'share'" class="spinner"></span>
          {{ hasProblems ? t.shareAnyway : t.share }}
        </button>
      </div>
    </div>

    <OneTimeDrmDialog
      v-if="showAcquireKey"
      :account-hint="acquireHint || undefined"
      @acquired="onKeyAcquired"
      @close="showAcquireKey = false"
    />
  </Modal>
</template>

<style scoped>
.share-prepare {
  display: flex;
  flex-direction: column;
  gap: var(--s3);
}
.prepare-field {
  display: flex;
  flex-direction: column;
  gap: var(--s1);
  min-width: 0;
  font-size: var(--sm);
}
.prepare-field-hint {
  color: var(--muted);
  font-size: var(--xs);
  line-height: 1.45;
}
.prepare-card {
  border-radius: var(--r2);
  padding: var(--s3);
  font-size: var(--sm);
}
.prepare-card p {
  margin: 0;
  color: inherit;
  font-weight: var(--medium);
}
.prepare-success {
  background: var(--success-bg);
  color: var(--success);
}
.prepare-danger {
  background: var(--danger-bg);
  color: var(--danger);
}
.prepare-inline-actions {
  margin-top: var(--s2);
  display: flex;
  flex-wrap: wrap;
  gap: var(--s2);
}
.prepare-issues-block:not(:first-child) {
  margin-top: var(--s1);
  padding-top: var(--s3);
  border-top: 1px solid var(--subtle-line);
}
.prepare-error {
  color: var(--danger);
  font-size: var(--sm);
  margin: 0;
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
