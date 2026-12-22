<script setup lang="ts">
import { computed, nextTick, ref, watch } from 'vue'
import { apiErrorCode } from '../api/errors.ts'
import { api } from '../api/http.ts'
import type { DrmKeySummary, PackageDetails, ProfileSummary } from '../api/types.ts'
import { useAlive, useLatest } from '../composables/lifetime.ts'
import { adminDraftStoreId } from '../composables/storeSourceStorage.ts'
import { useAction } from '../composables/useAction.ts'
import {
  codeSignDetailsBadge,
  codeSignDetailsMetaParts,
  codeSignDetailsText,
  isCodeSignIntegrityBroken,
} from '../composables/useCodeSignFormat.ts'
import { bytes, date, formatCountry, formatVersion, purchaseDate } from '../i18n/format.ts'
import { allLocalizedValues, errorText, localizedText, t, useErrorMessage } from '../i18n/index.ts'
import AppArtwork from '../components/AppArtwork.vue'
import DescriptionText from '../components/DescriptionText.vue'
import DetailsListModal, { type DetailsListItem } from '../components/DetailsListModal.vue'
import Icon from '../components/Icon.vue'
import LibraryVersionModal from '../components/LibraryVersionModal.vue'
import MessageContent from '../components/MessageContent.vue'
import Modal from '../components/Modal.vue'
import ModalAppHeader from '../components/ModalAppHeader.vue'
import StoreTagList from '../components/StoreTagList.vue'
import OneTimeDrmDialog from './OneTimeDrmDialog.vue'
import SinfAnalyzerSection from './SinfAnalyzerSection.vue'
import { shouldRefreshCurrentAccountKeyForUnbind, type Tone } from './sinfFormat.ts'

const props = defineProps<{
  id: string
  name?: string
  icon?: string
  mine?: boolean
  signedIn?: boolean
  serviceMode?: boolean
}>()
const emit = defineEmits<{ updated: []; close: [] }>()

const alive = useAlive()
const latest = useLatest()
const activeId = ref(props.id)
const details = ref<PackageDetails | null>(null)
const loading = ref(false)
const loadError = ref('')
const showAcquireKey = ref(false)
const showVersionModal = ref(false)
const listModal = ref<{ title: string; items: DetailsListItem[]; asTags: boolean } | null>(null)
const sinfOpen = ref(false)
const refreshedCurrentKeyForId = ref('')
const editingName = ref(false)
const nameDraft = ref('')
const nameInputRef = ref<HTMLInputElement | null>(null)

const { code: actionErrorCode } = useErrorMessage()
const renameErrorCode = ref('')
const { busy: actionBusy, run: runAction } = useAction(actionErrorCode)

const detailsQuery = () => (props.mine ? '?mine=true' : '')

async function load(id: string, preserveActionError = false) {
  const current = latest.start()
  const previousId = details.value?.id
  loading.value = true
  loadError.value = ''
  if (!preserveActionError) actionErrorCode.value = ''
  try {
    let result = await api.get<PackageDetails>('/library/details/' + id + detailsQuery())
    if (!current() || activeId.value !== id) return
    if (
      result.canManage &&
      ((result.fairPlay.encrypted &&
        result.fairPlay.sinf !== 'absent' &&
        result.fairPlay.canUnbind) ||
        (result.fairPlay.sinf === 'absent' && result.fairPlay.metadata === 'account'))
    ) {
      try {
        const updated = await api.post<PackageDetails>('/library/unbind/' + id + detailsQuery())
        if (!current() || activeId.value !== id) return
        result = updated
        emit('updated')
      } catch (e) {
        if (!current() || activeId.value !== id) return
        actionErrorCode.value = apiErrorCode(e)
      }
    }
    details.value = result
    if (result.id !== previousId || !result.sinfs.length) sinfOpen.value = false
  } catch (e) {
    if (current() && activeId.value === id) loadError.value = apiErrorCode(e)
  } finally {
    if (current() && activeId.value === id) loading.value = false
  }
}

watch(
  () => props.id,
  (id) => {
    activeId.value = id
    refreshedCurrentKeyForId.value = ''
    showAcquireKey.value = false
    showVersionModal.value = false
    listModal.value = null
    editingName.value = false
    nameDraft.value = ''
    renameErrorCode.value = ''
    void load(id)
  },
  { immediate: true },
)

function openVersionModal() {
  if (!actionBusy.value && !loading.value) showVersionModal.value = true
}

function selectVersion(id: string) {
  showVersionModal.value = false
  showAcquireKey.value = false
  listModal.value = null
  editingName.value = false
  nameDraft.value = ''
  renameErrorCode.value = ''
  if (id === activeId.value) return
  activeId.value = id
  refreshedCurrentKeyForId.value = ''
  void load(id)
}

async function startRename() {
  if (!details.value?.canRename || actionBusy.value || loading.value) return
  renameErrorCode.value = ''
  nameDraft.value = details.value.customName || details.value.name
  editingName.value = true
  await nextTick()
  nameInputRef.value?.focus()
  nameInputRef.value?.select()
}

function cancelRename() {
  editingName.value = false
  nameDraft.value = ''
  renameErrorCode.value = ''
}

async function saveRename() {
  if (!details.value || actionBusy.value || loading.value) return
  const id = details.value.id
  const current = latest.start()
  renameErrorCode.value = ''
  await runAction(
    async () => {
      const updated = await api.put<PackageDetails>(
        '/library/details/' + id + '/name' + detailsQuery(),
        { name: nameDraft.value.trim() },
      )
      if (!current() || activeId.value !== id) return
      details.value = updated
      editingName.value = false
      emit('updated')
    },
    'rename',
    {
      onError: (_e, code) => {
        renameErrorCode.value = code
        return true
      },
    },
  )
}

async function unbindPackage() {
  if (!details.value || actionBusy.value || loading.value) return
  const id = details.value.id
  const current = latest.start()
  await runAction(async () => {
    const updated = await api.post<PackageDetails>('/library/unbind/' + id + detailsQuery())
    if (!current() || activeId.value !== id) return
    details.value = updated
    if (!updated.sinfs.length) sinfOpen.value = false
    emit('updated')
  })
}

async function waitForCurrentAccountDrmRefresh(
  id: string,
  current: () => boolean,
): Promise<ProfileSummary | null> {
  try {
    await api.post('/drm-keys/retry')
  } catch (e) {
    if (apiErrorCode(e) !== 'busy') throw e
  }
  const deadline = Date.now() + 120_000
  let summary = await api.get<ProfileSummary>('/profile')
  while (
    current() &&
    activeId.value === id &&
    summary.drm.status === 'pending' &&
    Date.now() < deadline
  ) {
    await new Promise((resolve) => setTimeout(resolve, 400))
    if (!current() || activeId.value !== id) return null
    summary = await api.get<ProfileSummary>('/profile')
  }
  if (!current() || activeId.value !== id) return null
  return summary
}

async function fetchCurrentAccountDrmKey() {
  if (!details.value || actionBusy.value || loading.value || props.serviceMode) return
  const id = details.value.id
  const current = latest.start()
  await runAction(async () => {
    const summary = await waitForCurrentAccountDrmRefresh(id, current)
    if (!summary) return
    if (summary.drm.status !== 'ready') {
      actionErrorCode.value = summary.drm.error || 'drm_unavailable'
      return
    }
    const updated = await api.get<PackageDetails>('/library/details/' + id + detailsQuery())
    if (!current() || activeId.value !== id) return
    details.value = updated
    emit('updated')
  })
}

async function refreshCurrentAccountKeyForUnbind() {
  if (!details.value || actionBusy.value || loading.value || props.serviceMode) return
  const id = details.value.id
  const current = latest.start()
  await runAction(async () => {
    const summary = await waitForCurrentAccountDrmRefresh(id, current)
    if (!summary) return
    refreshedCurrentKeyForId.value = id
    if (summary.drm.status !== 'ready') {
      actionErrorCode.value = summary.drm.error || 'drm_unavailable'
      return
    }
    let updated = await api.get<PackageDetails>('/library/details/' + id + detailsQuery())
    if (!current() || activeId.value !== id) return
    if (updated.canManage && updated.fairPlay.canUnbind) {
      updated = await api.post<PackageDetails>('/library/unbind/' + id + detailsQuery())
      if (!current() || activeId.value !== id) return
    }
    details.value = updated
    if (!updated.sinfs.length) sinfOpen.value = false
    emit('updated')
    if (!updated.fairPlay.canUnbind && updated.fairPlay.sinf !== 'absent') {
      showAcquireKey.value = true
    }
  })
}

async function onKeyAcquired(key: DrmKeySummary) {
  showAcquireKey.value = false
  if (!alive() || !details.value) return
  const id = details.value.id
  const matches = details.value.sinfs.some(
    (s) => s.userHex.toLowerCase() === key.userHex.toLowerCase(),
  )
  if (matches && details.value.canManage) {
    await unbindPackage()
    if (!alive()) return
    if (actionErrorCode.value && activeId.value === id) {
      await load(id, true)
    }
  } else {
    await load(id)
    if (alive() && activeId.value === id) emit('updated')
  }
}

const codeSignBroken = computed(() =>
  details.value ? isCodeSignIntegrityBroken(details.value.codeSign.integrity) : false,
)

const codeSignText = computed(() =>
  details.value ? codeSignDetailsText(details.value.codeSign, t.value) : '',
)

const codeSignMetaText = computed(() =>
  details.value
    ? codeSignDetailsMetaParts(details.value.codeSign, t.value, purchaseDate).join('; ')
    : '',
)

const codeSignBadge = computed<{ icon: string; tone: Tone }>(() =>
  details.value ? codeSignDetailsBadge(details.value.codeSign) : { icon: 'unlock', tone: 'muted' },
)

const sourceLabel = computed(() => {
  switch (details.value?.source) {
    case 'appstore':
      return t.value.detailsSourceAppStore
    case 'store':
      return t.value.detailsSourceStore
    case 'import':
      return t.value.detailsSourceImport
    default:
      return t.value.noValue
  }
})

const bindingText = computed(() => {
  const fp = details.value?.fairPlay
  if (!fp) return ''
  if (!fp.encrypted) return t.value.detailsBindingNone
  if (fp.sinf === 'absent' && fp.recipe === 'absent') return t.value.detailsBindingMissingLicense
  if (fp.sinf === 'absent' && fp.recipe === 'ready') {
    return fp.canBindCurrentAccount || fp.canBindAnyAccount
      ? t.value.detailsBindingUnboundCanBind
      : t.value.detailsBindingUnboundNeedKey
  }
  if (fp.recipe === 'ready') {
    return fp.canUnbind
      ? t.value.detailsBindingWithRecipeCanUnbind
      : t.value.detailsBindingWithRecipeNeedClean
  }
  if (fp.sinf === 'synthetic') return t.value.detailsBindingSynthetic
  return fp.canUnbind ? t.value.detailsBindingBoundCanUnbind : t.value.detailsBindingBoundPrompt
})

const bindingBadge = computed<{ icon: string; tone: Tone }>(() => {
  const d = details.value
  const fp = d?.fairPlay
  if (!fp || !d) return { icon: 'key', tone: 'muted' }
  if (!fp.encrypted) return { icon: 'checkCircle', tone: 'ok' }
  if (fp.sinf === 'absent' && fp.recipe === 'absent') return { icon: 'xCircle', tone: 'bad' }
  if (fp.sinf === 'absent' && fp.recipe === 'ready') {
    if (fp.portableVerify === 'mismatch') return { icon: 'xCircle', tone: 'bad' }
    return fp.canBindCurrentAccount || fp.canBindAnyAccount
      ? { icon: 'checkCircle', tone: 'ok' }
      : { icon: 'key', tone: 'warn' }
  }
  if (d.sinfs.length && d.sinfs.every((s) => s.userCurrent)) {
    return { icon: 'checkCircle', tone: 'ok' }
  }
  return { icon: 'key', tone: 'warn' }
})

const privacyText = computed(() => {
  switch (details.value?.fairPlay.privacy) {
    case 'clean':
      return t.value.detailsPrivacyClean
    case 'sinf_traces':
      return t.value.detailsPrivacySinfTraces
    case 'account_data':
      return t.value.detailsPrivacyAccountData
    default:
      return ''
  }
})

const privacyBadge = computed<{ icon: string; tone: Tone }>(() => {
  switch (details.value?.fairPlay.privacy) {
    case 'clean':
      return { icon: 'shieldCheck', tone: 'ok' }
    case 'account_data':
      return { icon: 'alertTriangle', tone: 'bad' }
    default:
      return { icon: 'alertTriangle', tone: 'warn' }
  }
})

const privacyMetaNote = computed(() => {
  const d = details.value
  if (!d || d.fairPlay.metadata !== 'account') return ''
  return d.sinfs.length > 0 ? t.value.detailsPrivacyMetaAndSinf : t.value.detailsPrivacyMetaOnly
})

const privacyHint = computed(() => {
  const d = details.value
  if (!d || d.fairPlay.privacy === 'clean') return ''
  if (!d.canManage) return t.value.detailsPrivacyHintOwnerOnly
  if (d.fairPlay.sinf !== 'absent') {
    return d.fairPlay.canUnbind
      ? t.value.detailsPrivacyHintUnbind
      : t.value.detailsPrivacyHintNeedKey
  }
  if (d.fairPlay.metadata === 'account') return t.value.detailsPrivacyHintRetryMeta
  return ''
})

const bindingDataNote = computed<{ icon: string; text: string } | null>(() => {
  const fp = details.value?.fairPlay
  if (!fp || fp.portableManifest === 'absent') return null
  if (fp.portableManifest === 'invalid') {
    return { icon: 'xCircle', text: t.value.detailsBindingDataInvalid }
  }
  if (fp.portableVerify === 'mismatch') {
    return { icon: 'xCircle', text: t.value.detailsBindingKeysMismatch }
  }
  return null
})

const versionText = computed(() => {
  const d = details.value
  if (!d) return ''
  return formatVersion(d.version, d.minimumOs, '')
})

const isProduct = computed(() => Boolean(details.value?.productId))

const descriptionText = computed(() => {
  const desc = details.value?.description
  return desc ? localizedText(desc).trim() : ''
})

const currentVersion = computed(
  () => details.value?.versions.find((v) => v.id === details.value?.id) ?? null,
)

const currentBundleIcon = computed(
  () => currentVersion.value?.icon || (!isProduct.value ? props.icon : '') || '',
)

const versionBarSubtitle = computed(() => {
  const d = details.value
  if (!d) return ''
  if (isProduct.value) {
    return [d.name, d.releasedAt ? versionText.value : ''].filter(Boolean).join('; ')
  }
  return d.releasedAt ? versionText.value : ''
})

const displayName = computed(() => details.value?.customName || details.value?.name || '')

const modalTitle = computed(() =>
  details.value ? t.value.appDetails : props.name || t.value.appDetails,
)

const metaPreviewLimit = 2

const visibleCategories = computed(() =>
  (details.value?.categories ?? []).slice(0, metaPreviewLimit),
)
const extraCategoriesCount = computed(() =>
  Math.max(0, (details.value?.categories?.length ?? 0) - metaPreviewLimit),
)

function openListModal(kind: 'categories' | 'tags' | 'bundleTags') {
  const d = details.value
  if (!d) return
  if (kind === 'categories') {
    listModal.value = {
      title: t.value.detailsCategories,
      asTags: false,
      items: (d.categories ?? []).map((cat) => ({
        id: cat.id,
        label: localizedText(cat.name),
        searchTerms: [...allLocalizedValues(cat.name), cat.id],
      })),
    }
    return
  }
  const src = (kind === 'bundleTags' ? d.bundleTags : d.tags) ?? []
  listModal.value = {
    title: t.value.detailsTags,
    asTags: true,
    items: src.map((tag) => ({
      id: tag.id,
      label: localizedText(tag.name),
      color: tag.color,
      searchTerms: [...allLocalizedValues(tag.name), tag.id],
    })),
  }
}

const canManageUnbind = computed(() => {
  const d = details.value
  return Boolean(d && d.canManage && d.fairPlay.encrypted && d.fairPlay.sinf !== 'absent')
})

const isReadyPortable = computed(() => {
  const d = details.value
  return Boolean(
    d &&
    d.fairPlay.encrypted &&
    d.fairPlay.sinf === 'absent' &&
    d.fairPlay.recipe === 'ready' &&
    d.fairPlay.portableVerify !== 'mismatch',
  )
})

const canAcquireUnbindKey = computed(() =>
  Boolean(canManageUnbind.value && !details.value?.fairPlay.canUnbind && !props.serviceMode),
)

const canRefreshCurrentUnbindKey = computed(() =>
  shouldRefreshCurrentAccountKeyForUnbind(
    details.value,
    Boolean(props.signedIn),
    Boolean(props.serviceMode),
    refreshedCurrentKeyForId.value,
  ),
)

const canFetchBindKey = computed(() =>
  Boolean(
    isReadyPortable.value &&
    props.signedIn &&
    !props.serviceMode &&
    !details.value?.fairPlay.canBindCurrentAccount,
  ),
)

const canAddBindKey = computed(() =>
  Boolean(
    isReadyPortable.value &&
    !props.signedIn &&
    !props.serviceMode &&
    !details.value?.fairPlay.canBindAnyAccount,
  ),
)
</script>

<template>
  <Modal wide :dismissible="!actionBusy" :title="modalTitle" @close="emit('close')">
    <p v-if="loading && !details" class="muted" role="status">{{ t.detailsLoading }}</p>
    <MessageContent v-else-if="loadError" :code="loadError" @close="emit('close')" />
    <div v-else-if="details" class="package-details" :aria-busy="loading">
      <template v-if="isProduct">
        <ModalAppHeader :name="details.productName || details.name" :icon="details.productIcon" />
        <p class="muted mimicry-note mimicry-note-tight">{{ t.storeProductMimicryNote }}</p>
      </template>
      <ModalAppHeader v-else :icon="currentBundleIcon">
        <form v-if="editingName" class="details-name-form" @submit.prevent="saveRename">
          <input
            ref="nameInputRef"
            v-model="nameDraft"
            type="text"
            maxlength="256"
            :placeholder="details.name"
            :aria-label="t.detailsRenameInput"
            :disabled="actionBusy"
            @keydown.esc.stop.prevent="cancelRename"
          />
          <button
            type="submit"
            class="icon-button"
            :disabled="actionBusy"
            :aria-label="t.detailsRenameSave"
            :title="t.detailsRenameSave"
          >
            <Icon name="check" :size="16" />
          </button>
          <button
            type="button"
            class="icon-button"
            :disabled="actionBusy"
            :aria-label="t.cancel"
            :title="t.cancel"
            @click="cancelRename"
          >
            <Icon name="close" :size="16" />
          </button>
        </form>
        <template v-else>
          <div class="details-app-title-row">
            <strong>{{ displayName }}</strong>
            <button
              v-if="details.canRename"
              type="button"
              class="icon-button details-rename-btn"
              :disabled="actionBusy || loading"
              :aria-label="t.detailsRenameApp"
              :title="t.detailsRenameApp"
              @click="startRename"
            >
              <Icon name="edit" :size="16" />
            </button>
          </div>
          <small
            v-if="details.customName && details.customName !== details.name"
            class="muted details-original-name"
          >
            {{ details.name }}
          </small>
        </template>
        <div v-if="renameErrorCode" class="tone-bad details-action-error" role="alert">
          {{ errorText(renameErrorCode) }}
        </div>
      </ModalAppHeader>

      <div class="details-version-bar">
        <span class="details-version-label">{{ t.detailsVersion }}</span>
        <div class="details-version-row">
          <div class="details-version-main">
            <AppArtwork
              v-if="isProduct"
              :src="currentBundleIcon"
              class="app-icon-mini bundle-icon"
            />
            <div class="details-bundle-copy">
              <div class="details-version-title">
                <strong>
                  {{
                    details.releasedAt ? purchaseDate(details.releasedAt) : versionText || t.noValue
                  }}
                </strong>
                <StoreTagList
                  v-if="isProduct && (details.bundleTags?.length ?? 0) > 0"
                  :tags="details.bundleTags"
                  :limit="metaPreviewLimit"
                  :more-disabled="loading"
                  @more="openListModal('bundleTags')"
                />
              </div>
              <small v-if="versionBarSubtitle" class="muted">{{ versionBarSubtitle }}</small>
            </div>
          </div>
          <button
            v-if="(details.versions?.length ?? 0) > 1"
            type="button"
            class="details-version-trigger tabular"
            :disabled="actionBusy || loading"
            @click="openVersionModal"
          >
            <span>{{ t.andMore(details.versions.length - 1) }}</span>
            <Icon name="down" :size="14" />
          </button>
        </div>
      </div>

      <div class="details-status-list">
        <div class="status-row">
          <div class="status-body">
            <span class="status-label">{{ t.detailsCodeSign }}</span>
            <div class="status-main" :class="'tone-' + codeSignBadge.tone">
              <Icon :name="codeSignBadge.icon" :size="18" />
              <span>{{ codeSignText }}</span>
            </div>
            <div v-if="codeSignMetaText" class="status-sub">
              {{ codeSignMetaText }}
            </div>
            <div v-if="codeSignBroken" class="status-sub">
              {{ t.detailsCodeSignBrokenHint }}
            </div>
          </div>
        </div>

        <div class="status-row">
          <div class="status-body">
            <span class="status-label">{{ t.detailsBinding }}</span>
            <div class="status-main" :class="'tone-' + bindingBadge.tone">
              <Icon :name="bindingBadge.icon" :size="18" />
              <span>{{ bindingText }}</span>
            </div>
            <div v-if="details.fairPlay.accountHint" class="status-sub mono">
              {{ t.detailsAccountHintPrefix }} {{ details.fairPlay.accountHint }}
            </div>
            <div v-if="bindingDataNote" class="status-sub status-inline-warn tone-bad">
              <Icon :name="bindingDataNote.icon" :size="14" />
              <span>{{ bindingDataNote.text }}</span>
            </div>
            <div v-if="actionErrorCode" class="tone-bad details-action-error" role="alert">
              {{ errorText(actionErrorCode) }}
            </div>
          </div>
          <div
            v-if="
              (canManageUnbind && details.fairPlay.canUnbind) ||
              canAcquireUnbindKey ||
              canFetchBindKey ||
              canAddBindKey
            "
            class="details-actions"
          >
            <button
              v-if="canManageUnbind && details.fairPlay.canUnbind"
              type="button"
              class="primary"
              :disabled="actionBusy || loading"
              @click="unbindPackage"
            >
              <span v-if="actionBusy" class="spinner"></span>
              {{ t.detailsUnbind }}
            </button>
            <button
              v-else-if="canAcquireUnbindKey"
              type="button"
              :disabled="actionBusy || loading"
              @click="
                canRefreshCurrentUnbindKey
                  ? refreshCurrentAccountKeyForUnbind()
                  : !loading && (showAcquireKey = true)
              "
            >
              <span v-if="actionBusy" class="spinner"></span>
              {{ t.detailsGetDrmKey }}
            </button>
            <button
              v-else-if="canFetchBindKey"
              type="button"
              :disabled="actionBusy || loading"
              @click="fetchCurrentAccountDrmKey"
            >
              <span v-if="actionBusy" class="spinner"></span>
              {{ t.detailsGetDrmKeyForBind }}
            </button>
            <button
              v-else-if="canAddBindKey"
              type="button"
              :disabled="actionBusy || loading"
              @click="!loading && (showAcquireKey = true)"
            >
              {{ t.detailsGetDrmKeyForBind }}
            </button>
          </div>
        </div>

        <div class="status-row">
          <div class="status-body">
            <span class="status-label">{{ t.detailsPrivacy }}</span>
            <div class="status-main" :class="'tone-' + privacyBadge.tone">
              <Icon :name="privacyBadge.icon" :size="18" />
              <span>{{ privacyText }}</span>
            </div>
            <div v-if="privacyMetaNote" class="status-sub">
              {{ privacyMetaNote }}
            </div>
            <div v-if="privacyHint" class="status-sub">
              {{ privacyHint }}
            </div>
          </div>
        </div>
      </div>

      <section
        v-if="descriptionText"
        class="details-description-card"
        aria-labelledby="details-description-title"
      >
        <h3 id="details-description-title" class="details-description-title">
          {{ t.detailsDescription }}
        </h3>
        <DescriptionText :text="descriptionText" />
      </section>

      <dl class="details-meta-grid">
        <div class="details-meta-item">
          <dt>{{ t.detailsBundleId }}</dt>
          <dd class="mono">{{ details.bundle || t.noValue }}</dd>
        </div>
        <div v-if="details.developer || details.developerUrl" class="details-meta-item">
          <dt>{{ t.detailsDeveloper }}</dt>
          <dd>
            <a
              v-if="details.developerUrl"
              class="details-meta-link"
              :href="details.developerUrl"
              target="_blank"
              rel="noopener noreferrer"
            >
              {{ details.developer || details.developerUrl }}
            </a>
            <template v-else>{{ details.developer }}</template>
          </dd>
        </div>
        <div class="details-meta-item">
          <dt>{{ t.detailsSource }}</dt>
          <dd v-if="details.source === 'store' && details.sourceStore" :title="details.sourceStore">
            <span class="details-source-main">{{ t.detailsSourceStore }}</span>
            <span class="details-source-sub">
              {{
                details.sourceStore === adminDraftStoreId ? t.storeDraftSource : details.sourceStore
              }}
            </span>
          </dd>
          <dd v-else :title="details.sourceStore || undefined">{{ sourceLabel }}</dd>
        </div>
        <div class="details-meta-item">
          <dt>{{ t.detailsSize }}</dt>
          <dd class="tabular">{{ bytes(details.size) }}</dd>
        </div>
        <div class="details-meta-item">
          <dt>{{ t.detailsAdded }}</dt>
          <dd class="tabular">{{ date(details.createdAt) }}</dd>
        </div>
        <div v-if="details.country" class="details-meta-item">
          <dt>{{ t.detailsCountry }}</dt>
          <dd>{{ formatCountry(details.country) }}</dd>
        </div>
        <div v-if="(details.categories?.length ?? 0) > 0" class="details-meta-item">
          <dt>{{ t.detailsCategories }}</dt>
          <dd>
            <span>{{ visibleCategories.map((c) => localizedText(c.name)).join(', ') }}</span>
            <template v-if="extraCategoriesCount > 0">
              {{ ' ' }}
              <button
                type="button"
                class="details-more-link"
                :disabled="loading"
                @click="openListModal('categories')"
              >
                {{ t.andMore(extraCategoriesCount) }}
              </button>
            </template>
          </dd>
        </div>
        <div v-if="(details.tags?.length ?? 0) > 0" class="details-meta-item">
          <dt>{{ t.detailsTags }}</dt>
          <dd>
            <StoreTagList
              :tags="details.tags"
              :limit="metaPreviewLimit"
              :more-disabled="loading"
              @more="openListModal('tags')"
            />
          </dd>
        </div>
      </dl>

      <SinfAnalyzerSection
        v-model="sinfOpen"
        :sinfs="details.sinfs"
        :manifest-sinf-paths="details.fairPlay.manifestSinfPaths"
        :manifest-replication-count="details.fairPlay.manifestReplicationCount"
      />
    </div>
    <LibraryVersionModal
      v-if="showVersionModal && details && details.versions?.length > 1"
      :app-name="details.productName || details.name"
      :app-icon="isProduct ? details.productIcon : currentBundleIcon"
      :versions="details.versions"
      mode="single"
      :selected="[details.id]"
      :is-product="isProduct"
      @select="selectVersion"
      @close="showVersionModal = false"
    />
    <DetailsListModal
      v-if="listModal"
      :title="listModal.title"
      :items="listModal.items"
      :as-tags="listModal.asTags"
      @close="listModal = null"
    />
    <OneTimeDrmDialog
      v-if="!serviceMode && showAcquireKey"
      :account-hint="details?.fairPlay.accountHint"
      @acquired="onKeyAcquired"
      @close="showAcquireKey = false"
    />
  </Modal>
</template>

<style scoped>
.package-details {
  display: flex;
  flex-direction: column;
  gap: var(--s3);
  font-size: var(--sm);
}
.mimicry-note-tight {
  margin-top: calc(-1 * var(--s1));
}
.details-app-title-row {
  display: flex;
  align-items: center;
  gap: var(--s1);
  flex-wrap: wrap;
  min-width: 0;
}
.details-app-title-row strong {
  font-size: var(--sm);
  overflow-wrap: anywhere;
}
.details-rename-btn {
  min-height: 28px;
  min-width: 28px;
  padding: 4px;
}
.details-name-form {
  display: flex;
  align-items: center;
  gap: var(--s1);
  margin-top: 0;
  min-width: 0;
}
.details-name-form input {
  flex: 1 1 auto;
  min-width: 0;
  height: var(--control);
  margin-top: 0;
  padding: var(--s2) var(--s3);
  border-radius: var(--r2);
}
.details-original-name {
  font-size: var(--xs);
  overflow-wrap: anywhere;
}
.details-version-bar {
  display: flex;
  flex-direction: column;
  gap: var(--s1);
  padding: 10px var(--s3);
  border-radius: var(--r2);
  background: var(--soft);
  border: 1px solid var(--subtle-line);
}
.details-version-label {
  font-size: var(--xs);
  color: var(--muted);
}
.details-version-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  flex-wrap: wrap;
  gap: var(--s2) var(--s3);
}
.details-version-main {
  display: flex;
  align-items: flex-start;
  gap: var(--s2);
  min-width: 0;
  flex: 1 1 auto;
}
.bundle-icon {
  margin-top: 2px;
}
.details-bundle-copy {
  display: grid;
  gap: 2px;
  min-width: 0;
  font-size: var(--sm);
}
.details-version-title {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: var(--s1) var(--s2);
}
.details-version-title .badge {
  white-space: nowrap;
  flex-shrink: 0;
}
.details-version-title .details-more-link {
  font-size: var(--xs);
}
.details-bundle-copy strong {
  font-weight: var(--medium);
  font-variant-numeric: tabular-nums;
  overflow-wrap: anywhere;
}
.details-meta-grid {
  display: grid;
  grid-template-columns: repeat(3, minmax(0, 1fr));
  align-items: start;
  gap: var(--s3) var(--s4);
  margin: 0;
  padding: 10px var(--s3);
  background: var(--soft);
  border: 1px solid var(--subtle-line);
  border-radius: var(--r2);
}
.details-description-card {
  display: flex;
  flex-direction: column;
  gap: 2px;
  padding: 10px var(--s3);
  background: var(--soft);
  border: 1px solid var(--subtle-line);
  border-radius: var(--r2);
}
.details-description-title {
  margin: 0;
  font-size: var(--xs);
  font-weight: var(--normal);
  color: var(--muted);
}
.details-source-main {
  display: block;
}
.details-source-sub {
  display: block;
  margin-top: 2px;
  font-size: var(--xs);
  font-weight: var(--normal);
  color: var(--muted);
}
.details-meta-item {
  min-width: 0;
}
.details-meta-item dt {
  font-size: var(--xs);
  color: var(--muted);
  white-space: nowrap;
}
.details-meta-item dd {
  margin: 2px 0 0;
  font-size: var(--sm);
  font-weight: var(--medium);
  overflow-wrap: anywhere;
}
.details-version-trigger {
  display: inline-flex;
  align-items: center;
  flex-shrink: 0;
  gap: var(--s1);
  min-height: 0;
  padding: var(--s1) var(--s2);
  margin: 0;
  border: 1px solid var(--subtle-line);
  border-radius: var(--r1);
  background: var(--surface);
  font-size: var(--xs);
  font-weight: var(--medium);
  color: var(--text);
}
.details-version-trigger:not(:disabled):hover {
  border-color: var(--accent);
}
.details-status-list {
  border: 1px solid var(--subtle-line);
  border-radius: var(--r2);
  background: var(--surface);
  overflow: hidden;
}
.status-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: var(--s3) var(--s4);
  padding: 10px var(--s3);
  min-width: 0;
}
.status-row + .status-row {
  border-top: 1px solid var(--subtle-line);
}
.status-body {
  flex: 1 1 auto;
  min-width: 0;
  display: flex;
  flex-direction: column;
  gap: var(--s1);
}
.status-label {
  font-size: var(--sm);
  color: var(--muted);
}
.status-main {
  display: flex;
  align-items: flex-start;
  gap: var(--s2);
  font-size: var(--sm);
  font-weight: var(--medium);
  overflow-wrap: anywhere;
}
.status-main > svg {
  margin-top: 2px;
}
.status-sub {
  font-size: var(--xs);
  color: var(--muted);
  overflow-wrap: anywhere;
}
.status-inline-warn {
  display: inline-flex;
  align-items: flex-start;
  gap: var(--s1);
}
.status-inline-warn > svg {
  margin-top: 2px;
}
.tone-ok {
  color: var(--success);
}
.tone-warn {
  color: var(--warning);
}
.tone-bad {
  color: var(--danger);
}
.tone-muted {
  color: var(--muted);
}
.details-actions {
  display: flex;
  flex-wrap: wrap;
  gap: var(--s2);
  flex-shrink: 0;
}
.details-action-error {
  font-size: var(--xs);
}
@media (max-width: 820px) {
  .details-meta-grid {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }
}
@media (max-width: 600px) {
  .details-version-bar,
  .details-meta-grid,
  .details-description-card,
  .status-row {
    padding: var(--s2) var(--s3);
  }
  .details-meta-grid {
    grid-template-columns: minmax(0, 1fr);
  }
  .details-meta-item dt {
    white-space: normal;
  }
  .status-row {
    flex-direction: column;
    align-items: stretch;
  }
  .details-actions > button {
    width: 100%;
  }
}
</style>
