<script setup lang="ts">
import { useTimeoutFn } from '@vueuse/core'
import { computed, ref, useId } from 'vue'
import { copyText } from '../platform/browser.ts'
import { date } from '../i18n/format.ts'
import { errorText, t, useErrorMessage } from '../i18n/index.ts'
import { parseRepoSlug, useStoreAdmin } from '../composables/useStoreAdmin.ts'
import ChoiceSelect from '../components/ChoiceSelect.vue'
import ConfirmDialog from '../components/ConfirmDialog.vue'
import Icon from '../components/Icon.vue'
import MessageDialog from '../components/MessageDialog.vue'
import Modal from '../components/Modal.vue'
import SegmentedControl from '../components/SegmentedControl.vue'
import { provideStoreAdmin } from './storeAdminContext.ts'
import { formatStoreProgress } from './storeAdminHelpers.ts'
import StoreAddIpaDialog from './StoreAddIpaDialog.vue'
import StoreAppsSection from './StoreAppsSection.vue'
import StoreCategoriesSection from './StoreCategoriesSection.vue'
import StoreProductsSection from './StoreProductsSection.vue'
import StoreTagsSection from './StoreTagsSection.vue'
import StoreTokenDialog from './StoreTokenDialog.vue'

const copyConfirmMs = 2_000

const formId = useId()
const { code: errorCode } = useErrorMessage()
const store = useStoreAdmin(errorCode)
provideStoreAdmin(store)

const subTab = ref<'bundles' | 'products' | 'categories' | 'tags' | 'draft'>('bundles')
const addRepoOpen = ref(false)
const addRepoInput = ref('')
const addRepoInvalid = ref(false)
const removeRepoConfirm = ref(false)
const syncDiscardConfirm = ref(false)
const tokenDialogOpen = ref(false)
const addIpaOpen = ref(false)
const publishConfirm = ref(false)
const discardDraftConfirm = ref(false)

const { isPending: copiedNotes, start: showCopiedNotes } = useTimeoutFn(() => {}, copyConfirmMs, {
  immediate: false,
})

const repoOptions = computed(() =>
  store.stores.value.map((item) => ({
    value: item.id,
    label: item.id,
    detail: item.releaseId || undefined,
  })),
)

const sectionOptions = computed(() => [
  {
    value: 'bundles' as const,
    label: t.value.storeTabBundles,
    count: t.value.itemCount(store.bundles.value.length),
  },
  {
    value: 'products' as const,
    label: t.value.storeTabProducts,
    count: t.value.itemCount(store.products.value.length),
  },
  {
    value: 'categories' as const,
    label: t.value.storeTabCategories,
    count: t.value.itemCount(store.categories.value.length),
  },
  {
    value: 'tags' as const,
    label: t.value.storeTabTags,
    count: t.value.itemCount(store.tags.value.length),
  },
  {
    value: 'draft' as const,
    label: t.value.storeTabDraft,
  },
])

const tokenMetaValue = computed(() => {
  const source = store.overview.value?.tokenSource ?? 'none'
  if (source === 'db') return t.value.storeTokenMetaSaved
  if (source === 'env') return t.value.storeTokenMetaEnv
  return t.value.storeTokenMetaNone
})

const hasDiff = computed(() => {
  const diff = store.overview.value?.diff
  if (!diff) return false
  return Boolean(
    diff.added?.length ||
    diff.removed?.length ||
    diff.categoriesAdded?.length ||
    diff.categoriesUpdated?.length ||
    diff.categoriesRemoved?.length ||
    diff.productsAdded?.length ||
    diff.productsUpdated?.length ||
    diff.productsRemoved?.length ||
    diff.tagsAdded?.length ||
    diff.tagsUpdated?.length ||
    diff.tagsRemoved?.length ||
    diff.bundlesUpdated?.length,
  )
})

const canDiscardDraft = computed(() =>
  Boolean(store.overview.value?.hasLocalChanges || store.overview.value?.hasDraft),
)
const discardDraftNeedsToken = computed(() =>
  Boolean(store.overview.value?.hasDraft && !store.overview.value?.hasToken),
)

const activeDialog = computed(
  () =>
    addRepoOpen.value ||
    removeRepoConfirm.value ||
    syncDiscardConfirm.value ||
    discardDraftConfirm.value ||
    tokenDialogOpen.value ||
    addIpaOpen.value ||
    publishConfirm.value,
)

const pushProgressLabel = computed(() =>
  store.pushProgress.value ? formatStoreProgress(store.pushProgress.value) : '',
)

function selectSlug(slug: string) {
  if (slug && slug !== store.selectedSlug.value) void store.selectStore(slug)
}

function requestSync() {
  if (store.overview.value?.hasLocalChanges) {
    errorCode.value = ''
    syncDiscardConfirm.value = true
    return
  }
  void store.sync()
}

async function confirmSyncDiscard() {
  if (await store.sync()) {
    syncDiscardConfirm.value = false
  }
}

async function submitAddRepo() {
  const parsed = parseRepoSlug(addRepoInput.value)
  if (!parsed) {
    addRepoInvalid.value = true
    return
  }
  addRepoInvalid.value = false
  if (await store.addStore(parsed.owner, parsed.repo)) {
    addRepoOpen.value = false
    addRepoInput.value = ''
  }
}

async function confirmRemoveRepo() {
  const repo = store.selectedRepo.value
  if (!repo) return
  if (await store.removeStore(repo.owner, repo.repo)) {
    removeRepoConfirm.value = false
  }
}

async function confirmPublish() {
  if (await store.publish()) {
    publishConfirm.value = false
  }
}

async function confirmDiscardDraft() {
  if (await store.discardDraft()) {
    discardDraftConfirm.value = false
  }
}

async function copyNotes() {
  const notes = store.overview.value?.releaseNotes ?? ''
  if (!notes) return
  try {
    await copyText(notes)
    showCopiedNotes()
  } catch {
    errorCode.value = 'copy_failed'
  }
}

await store.loadStores()
</script>

<template>
  <main class="workspace store-admin-panel">
    <MessageDialog v-if="errorCode && !activeDialog" :code="errorCode" @close="errorCode = ''" />

    <section class="panel store-header-panel">
      <div class="store-title-row">
        <div class="store-heading">
          <h2>{{ t.storeTitle }}</h2>
        </div>
        <div class="repo-controls">
          <div class="repo-select">
            <ChoiceSelect
              :id="formId + '-repo'"
              :model-value="store.selectedSlug.value"
              :label="t.storeRepoLabel"
              :options="repoOptions"
              :summary="store.selectedSlug.value"
              :width="320"
              :disabled="store.busy.value || !repoOptions.length"
              @update:model-value="selectSlug"
            />
          </div>
          <button
            type="button"
            class="repo-add-button"
            :disabled="store.busy.value"
            @click="((errorCode = ''), (addRepoInvalid = false), (addRepoOpen = true))"
          >
            <Icon name="plus" :size="18" />
            {{ t.storeAddRepo }}
          </button>
          <button
            v-if="store.selectedRepo.value"
            type="button"
            class="icon-button danger"
            :aria-label="t.storeRemoveRepo"
            :title="t.storeRemoveRepo"
            :disabled="store.busy.value"
            @click="((errorCode = ''), (removeRepoConfirm = true))"
          >
            <Icon name="trash" :size="18" />
          </button>
        </div>
      </div>

      <div v-if="store.selectedRepo.value" class="store-meta-toolbar">
        <dl class="store-meta-grid">
          <div class="store-meta-item">
            <dt>{{ t.storeLatestLabel }}</dt>
            <dd :class="{ muted: !store.overview.value?.latestTag }">
              <a
                v-if="store.overview.value?.latestTag && store.overview.value?.latestUrl"
                :href="store.overview.value.latestUrl"
                target="_blank"
                rel="noopener noreferrer"
                class="meta-link"
              >
                <span>{{ store.overview.value.latestTag }}</span>
                <Icon name="external" :size="14" />
              </a>
              <template v-else>
                {{ store.overview.value?.latestTag || t.storeNoReleaseYet }}
              </template>
            </dd>
          </div>
          <div class="store-meta-item">
            <dt>{{ t.storeDraftLabel }}</dt>
            <dd :class="store.overview.value?.draftReleaseId ? 'meta-warning' : 'muted'">
              <a
                v-if="
                  store.overview.value?.hasDraft &&
                  store.overview.value?.draftReleaseId &&
                  store.overview.value?.draftUrl
                "
                :href="store.overview.value.draftUrl"
                target="_blank"
                rel="noopener noreferrer"
                class="meta-link"
              >
                <span>{{ store.overview.value.draftReleaseId }}</span>
                <Icon name="external" :size="14" />
              </a>
              <template v-else>
                {{ store.overview.value?.draftReleaseId || t.storeNoDraftYet }}
              </template>
            </dd>
          </div>
          <div class="store-meta-item">
            <dt>{{ t.storeSyncedAtLabel }}</dt>
            <dd :class="{ muted: !store.overview.value?.syncedAt }">
              {{
                store.overview.value?.syncedAt
                  ? date(store.overview.value.syncedAt)
                  : t.storeNotSyncedYet
              }}
            </dd>
          </div>
          <div class="store-meta-item">
            <dt>{{ t.storeTokenLabel }}</dt>
            <dd
              class="meta-inline"
              :class="store.overview.value?.hasToken ? 'meta-ok' : 'meta-warning'"
            >
              <Icon
                :name="store.overview.value?.hasToken ? 'checkCircle' : 'alertTriangle'"
                :size="16"
              />
              <span>{{ tokenMetaValue }}</span>
            </dd>
          </div>
        </dl>
        <div
          v-if="store.overview.value?.hasLocalChanges"
          class="local-changes-banner"
          role="status"
        >
          <span class="local-changes-text">
            <Icon name="alertTriangle" :size="16" />
            <span>{{ t.storeLocalChangesBadge(store.overview.value.pendingUploads) }}</span>
          </span>
          <button
            type="button"
            class="danger banner-action"
            :disabled="store.busy.value || discardDraftNeedsToken"
            :title="discardDraftNeedsToken ? t.storeNeedTokenHint : undefined"
            @click="((errorCode = ''), (discardDraftConfirm = true))"
          >
            <Icon name="trash" :size="16" />
            {{ t.storeDiscardDraftButton }}
          </button>
        </div>
        <div class="store-actions">
          <button
            type="button"
            :class="{ pending: store.syncing.value }"
            :disabled="store.busy.value || !store.overview.value?.hasToken"
            :title="!store.overview.value?.hasToken ? t.storeNeedTokenHint : undefined"
            @click="requestSync"
          >
            <Icon name="refresh" :size="18" />
            {{ store.syncing.value ? t.storeSyncing : t.storeSync }}
          </button>
          <button
            type="button"
            :class="{ primary: !store.overview.value?.hasToken }"
            :disabled="store.busy.value"
            @click="((errorCode = ''), (tokenDialogOpen = true))"
          >
            <Icon name="key" :size="18" />
            {{ t.storeTokenButton }}
          </button>
          <button
            type="button"
            :class="{
              primary:
                Boolean(store.overview.value?.hasToken) &&
                Boolean(store.overview.value?.hasLocalChanges),
              pending: store.pushing.value,
            }"
            :disabled="
              store.busy.value ||
              !store.overview.value?.hasToken ||
              !store.overview.value?.hasLocalChanges
            "
            :title="
              store.overview.value?.hasLocalChanges && !store.overview.value?.hasToken
                ? t.storeNeedTokenHint
                : undefined
            "
            @click="((errorCode = ''), void store.pushDraft())"
          >
            <Icon name="upload" :size="18" />
            {{ store.pushing.value ? t.storePushingDraft : t.storePushDraftButton }}
          </button>
          <button
            type="button"
            class="sharing-button"
            :disabled="
              store.busy.value ||
              !store.overview.value?.hasToken ||
              !store.overview.value?.hasDraft ||
              Boolean(store.overview.value?.hasLocalChanges)
            "
            :title="
              !store.overview.value?.hasToken
                ? t.storeNeedTokenHint
                : store.overview.value?.hasLocalChanges
                  ? t.storePublishNeedPushHint
                  : undefined
            "
            @click="((errorCode = ''), (publishConfirm = true))"
          >
            <Icon name="checkCircle" :size="18" />
            {{ t.storePublishButton }}
          </button>
        </div>
      </div>

      <div v-if="store.pushProgress.value" class="push-progress-banner" role="status">
        <p class="push-progress-row">
          <span class="spinner"></span>
          <span>{{ pushProgressLabel }}</span>
        </p>
        <div
          v-if="store.pushProgress.value.percent !== undefined"
          class="progress-bar"
          role="progressbar"
          :aria-label="pushProgressLabel"
          :aria-valuenow="store.pushProgress.value.percent"
          aria-valuemin="0"
          aria-valuemax="100"
        >
          <div
            class="progress-fill"
            :style="{ width: `${store.pushProgress.value.percent}%` }"
          ></div>
        </div>
      </div>

      <div v-if="store.publishedResult.value" class="published-banner" role="status">
        <span>{{ t.storePublishedBanner(store.publishedResult.value.releaseId) }}</span>
        <a
          v-if="store.publishedResult.value.url"
          :href="store.publishedResult.value.url"
          target="_blank"
          rel="noopener noreferrer"
          class="button"
        >
          <Icon name="external" :size="18" />
          {{ t.storeOpenRelease }}
        </a>
      </div>
    </section>

    <template v-if="store.selectedRepo.value">
      <div class="section-switch">
        <SegmentedControl v-model="subTab" :label="t.sections" :options="sectionOptions" wrap />
      </div>

      <p v-if="store.loadingOverview.value && !store.overview.value" role="status">
        <span class="spinner"></span>
        {{ t.loading }}
      </p>

      <StoreAppsSection
        v-else-if="subTab === 'bundles'"
        @add-ipa="((errorCode = ''), (addIpaOpen = true))"
      />

      <StoreProductsSection v-else-if="subTab === 'products'" />

      <StoreCategoriesSection v-else-if="subTab === 'categories'" />

      <StoreTagsSection v-else-if="subTab === 'tags'" />

      <section v-else class="panel draft-panel">
        <div class="notes-header">
          <h3>{{ t.storeReleaseNotesTitle }}</h3>
          <div class="notes-actions">
            <button
              type="button"
              :disabled="!store.overview.value?.releaseNotes"
              @click="copyNotes"
            >
              <Icon :name="copiedNotes ? 'check' : 'copy'" :size="18" />
              {{ copiedNotes ? t.storeCopied : t.storeCopyReleaseNotes }}
            </button>
            <button
              v-if="canDiscardDraft"
              type="button"
              class="danger"
              :disabled="store.busy.value || discardDraftNeedsToken"
              :title="discardDraftNeedsToken ? t.storeNeedTokenHint : undefined"
              @click="((errorCode = ''), (discardDraftConfirm = true))"
            >
              <Icon name="trash" :size="18" />
              {{ t.storeDiscardDraftButton }}
            </button>
          </div>
        </div>
        <div v-if="!hasDiff" class="muted">{{ t.storeDraftNoChanges }}</div>
        <div v-else-if="store.overview.value?.diff" class="draft-diff-summary">
          <span v-if="store.overview.value.diff.added?.length" class="badge">
            {{ t.storeDraftStatVersionsAdded(store.overview.value.diff.added.length) }}
          </span>
          <span v-if="store.overview.value.diff.removed?.length" class="badge">
            {{ t.storeDraftStatVersionsRemoved(store.overview.value.diff.removed.length) }}
          </span>
          <span
            v-if="
              store.overview.value.diff.productsAdded?.length ||
              store.overview.value.diff.productsUpdated?.length ||
              store.overview.value.diff.productsRemoved?.length
            "
            class="badge"
          >
            {{
              t.storeDraftStatProducts(
                store.overview.value.diff.productsAdded?.length ?? 0,
                store.overview.value.diff.productsUpdated?.length ?? 0,
                store.overview.value.diff.productsRemoved?.length ?? 0,
              )
            }}
          </span>
          <span
            v-if="
              store.overview.value.diff.categoriesAdded?.length ||
              store.overview.value.diff.categoriesUpdated?.length ||
              store.overview.value.diff.categoriesRemoved?.length
            "
            class="badge"
          >
            {{
              t.storeDraftStatCategories(
                store.overview.value.diff.categoriesAdded?.length ?? 0,
                store.overview.value.diff.categoriesUpdated?.length ?? 0,
                store.overview.value.diff.categoriesRemoved?.length ?? 0,
              )
            }}
          </span>
          <span
            v-if="
              store.overview.value.diff.tagsAdded?.length ||
              store.overview.value.diff.tagsUpdated?.length ||
              store.overview.value.diff.tagsRemoved?.length
            "
            class="badge"
          >
            {{
              t.storeDraftStatTags(
                store.overview.value.diff.tagsAdded?.length ?? 0,
                store.overview.value.diff.tagsUpdated?.length ?? 0,
                store.overview.value.diff.tagsRemoved?.length ?? 0,
              )
            }}
          </span>
          <span v-if="store.overview.value.diff.bundlesUpdated?.length" class="badge">
            {{ t.storeDraftStatBundles(store.overview.value.diff.bundlesUpdated.length) }}
          </span>
        </div>
        <pre class="release-notes" data-scrollbar>{{
          store.overview.value?.releaseNotes || t.noValue
        }}</pre>
      </section>
    </template>

    <Modal
      v-if="addRepoOpen"
      :title="t.storeAddRepo"
      :dismissible="!store.busy.value"
      @close="((errorCode = ''), (addRepoOpen = false))"
    >
      <form class="add-repo-form" @submit.prevent="submitAddRepo">
        <label :for="formId + '-slug'">{{ t.storeRepoLabel }}</label>
        <input
          :id="formId + '-slug'"
          v-model="addRepoInput"
          type="text"
          :placeholder="t.storeAddRepoPlaceholder"
          :disabled="store.busy.value"
          @input="((addRepoInvalid = false), (errorCode = ''))"
        />
        <div v-if="addRepoInvalid || errorCode" class="notice" role="alert">
          {{ addRepoInvalid ? t.storeAddRepoInvalid : errorText(errorCode) }}
        </div>
        <div class="modal-actions">
          <button
            type="button"
            :disabled="store.busy.value"
            @click="((errorCode = ''), (addRepoOpen = false))"
          >
            {{ t.cancel }}
          </button>
          <button
            type="submit"
            class="primary"
            :disabled="store.busy.value || !addRepoInput.trim()"
          >
            {{ t.storeAddRepo }}
          </button>
        </div>
      </form>
    </Modal>

    <ConfirmDialog
      v-if="removeRepoConfirm && store.selectedRepo.value"
      :title="t.storeRemoveRepoConfirmTitle"
      :action="t.storeRemoveRepo"
      tone="danger"
      icon="trash"
      :busy="store.busy.value"
      :error="errorCode"
      @close="((removeRepoConfirm = false), (errorCode = ''))"
      @confirm="confirmRemoveRepo"
    >
      <p>{{ t.storeRemoveRepoConfirmText(store.selectedSlug.value) }}</p>
    </ConfirmDialog>

    <StoreTokenDialog
      v-if="tokenDialogOpen && store.selectedRepo.value"
      :owner="store.selectedRepo.value.owner"
      :repo="store.selectedRepo.value.repo"
      :has-token="Boolean(store.overview.value?.hasToken)"
      :token-source="store.overview.value?.tokenSource ?? 'none'"
      :token-check="store.tokenCheck.value"
      :busy="store.busy.value"
      :error-code="errorCode"
      :save="store.saveToken"
      @close="((tokenDialogOpen = false), (errorCode = ''))"
      @check="store.verifyToken"
      @remove="store.removeToken"
    />

    <StoreAddIpaDialog
      v-if="addIpaOpen && store.selectedRepo.value"
      @close="((addIpaOpen = false), (errorCode = ''))"
    />

    <ConfirmDialog
      v-if="publishConfirm && store.selectedRepo.value"
      :title="t.storePublishConfirmTitle"
      :action="t.storePublishAction"
      tone="sharing-button"
      icon="upload"
      :busy="store.busy.value"
      :error="errorCode"
      @close="((publishConfirm = false), (errorCode = ''))"
      @confirm="confirmPublish"
    >
      <p>
        {{
          t.storePublishConfirmText(
            store.selectedSlug.value,
            store.overview.value?.draftReleaseId ?? '',
          )
        }}
      </p>
    </ConfirmDialog>

    <ConfirmDialog
      v-if="syncDiscardConfirm && store.selectedRepo.value"
      :title="t.storeSyncDiscardConfirmTitle"
      :action="t.storeSyncDiscardAction"
      tone="danger"
      icon="refresh"
      :busy="store.busy.value"
      :error="errorCode"
      @close="((syncDiscardConfirm = false), (errorCode = ''))"
      @confirm="confirmSyncDiscard"
    >
      <p>{{ t.storeSyncDiscardConfirmText(store.overview.value?.pendingUploads ?? 0) }}</p>
    </ConfirmDialog>

    <ConfirmDialog
      v-if="discardDraftConfirm && store.selectedRepo.value"
      :title="t.storeDiscardDraftConfirmTitle"
      :action="t.storeDiscardDraftAction"
      tone="danger"
      icon="trash"
      :busy="store.busy.value"
      :error="errorCode"
      @close="((discardDraftConfirm = false), (errorCode = ''))"
      @confirm="confirmDiscardDraft"
    >
      <p>
        {{
          store.overview.value?.hasDraft
            ? t.storeDiscardDraftConfirmRemoteText(
                store.overview.value.draftReleaseId,
                store.overview.value.pendingUploads ?? 0,
              )
            : t.storeDiscardDraftConfirmLocalText(store.overview.value?.pendingUploads ?? 0)
        }}
      </p>
    </ConfirmDialog>
  </main>
</template>

<style scoped>
.store-admin-panel {
  display: flex;
  flex-direction: column;
  gap: var(--s4);
}
.store-admin-panel .panel {
  padding: var(--s4);
}
.store-title-row {
  display: flex;
  justify-content: space-between;
  align-items: center;
  gap: var(--s4);
  flex-wrap: wrap;
}
.store-heading {
  flex: 1 1 260px;
  min-width: 0;
}
.repo-controls {
  display: flex;
  align-items: center;
  gap: var(--s2);
  flex-wrap: wrap;
  flex-shrink: 0;
  max-width: 100%;
}
.repo-select {
  min-width: 220px;
}
.repo-select :deep(.choice-label > span) {
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}
.repo-add-button {
  flex-shrink: 0;
}
.store-meta-toolbar {
  display: flex;
  flex-direction: column;
  gap: var(--s3);
  margin-top: var(--s4);
  padding-top: var(--s3);
  border-top: 1px solid var(--subtle-line);
}
.store-meta-grid {
  display: grid;
  grid-template-columns: repeat(4, minmax(0, 1fr));
  gap: var(--s3) var(--s4);
  margin: 0;
}
.store-meta-item {
  min-width: 0;
}
.store-meta-grid dt {
  font-size: var(--xs);
  color: var(--muted);
}
.store-meta-grid dd {
  margin: var(--s1) 0 0;
  font-size: var(--sm);
  font-weight: var(--medium);
  font-variant-numeric: tabular-nums;
  overflow-wrap: anywhere;
}
.meta-inline {
  display: inline-flex;
  align-items: center;
  gap: var(--s1);
}
.meta-link {
  display: inline-flex;
  align-items: center;
  gap: var(--s1);
  color: inherit;
  text-decoration: none;
}
.meta-link:hover {
  text-decoration: underline;
}
.meta-ok {
  color: var(--success);
}
.meta-warning {
  color: var(--warning);
}
.local-changes-banner {
  display: flex;
  justify-content: space-between;
  align-items: center;
  flex-wrap: wrap;
  gap: var(--s2) var(--s3);
  padding: var(--s2) var(--s3);
  border-radius: var(--r2);
  background: var(--warning-bg);
  color: var(--warning);
  font-size: var(--sm);
}
.local-changes-text {
  display: inline-flex;
  align-items: center;
  gap: var(--s2);
  min-width: 0;
}
.banner-action {
  min-height: 0;
  padding: var(--s1) var(--s3);
  font-size: var(--xs);
}
@media (max-width: 820px) {
  .store-meta-grid {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }
}
@media (max-width: 480px) {
  .store-meta-grid {
    grid-template-columns: minmax(0, 1fr);
  }
}
.store-actions {
  display: grid;
  grid-template-columns: repeat(4, minmax(0, 1fr));
  gap: var(--s2) var(--s4);
}
.store-actions button {
  width: 100%;
  min-width: 0;
  padding: var(--s2) var(--s3);
  overflow: hidden;
  text-overflow: ellipsis;
}
@media (max-width: 1060px) {
  .store-actions {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }
}
@media (max-width: 540px) {
  .store-actions {
    grid-template-columns: minmax(0, 1fr);
  }
}
.published-banner {
  margin-top: var(--s3);
  padding: var(--s3) var(--s4);
  border-radius: var(--r2);
  background: var(--success-bg);
  color: var(--success);
  display: flex;
  justify-content: space-between;
  align-items: center;
  gap: var(--s3);
  flex-wrap: wrap;
}
.push-progress-banner {
  margin-top: var(--s3);
  padding: var(--s3) var(--s4);
  border-radius: var(--r2);
  border: 1px solid var(--subtle-line);
  background: var(--soft);
  display: flex;
  flex-direction: column;
  gap: var(--s2);
}
.push-progress-row {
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
  background: var(--line);
  overflow: hidden;
}
.progress-fill {
  height: 100%;
  border-radius: var(--pill);
  background: var(--primary);
  transition: width var(--ease);
}
.section-switch {
  display: flex;
  justify-content: center;
  min-width: 0;
}
.draft-panel {
  display: flex;
  flex-direction: column;
  gap: var(--s4);
}
.draft-panel h3 {
  margin: 0;
  font-size: var(--md);
}
.draft-diff-summary {
  display: flex;
  flex-wrap: wrap;
  gap: var(--s2);
}
.notes-header {
  display: flex;
  justify-content: space-between;
  align-items: center;
  gap: var(--s3);
  flex-wrap: wrap;
}
.notes-actions {
  display: flex;
  align-items: center;
  gap: var(--s2);
  flex-wrap: wrap;
}
.release-notes {
  margin: 0;
  padding: var(--s3);
  border-radius: var(--r2);
  background: var(--soft);
  font-family: ui-monospace, monospace;
  font-size: var(--xs);
  white-space: pre-wrap;
  overflow-x: auto;
}
.add-repo-form {
  margin-top: 0;
}
@media (max-width: 980px) {
  .repo-controls {
    width: 100%;
  }
  .repo-select {
    flex: 1 1 260px;
    min-width: 0;
  }
}
@media (max-width: 660px) {
  .repo-select {
    flex: 1 1 100%;
  }
  .repo-add-button {
    flex: 1 1 auto;
  }
}
</style>
