<script setup lang="ts">
import { computed, reactive, ref, watch } from 'vue'
import { useTimeoutFn } from '@vueuse/core'
import type { InstallationStage, Share, ShareItem } from '../api/types.ts'
import { useAlive } from '../composables/lifetime.ts'
import { useClientPagination } from '../composables/useClientPagination.ts'
import { useInstallation } from '../composables/useInstallation.ts'
import { usePageSizing } from '../composables/usePageSizing.ts'
import { formatVersion, purchaseDate } from '../i18n/format.ts'
import { errorText, language, t } from '../i18n/index.ts'
import { copyText } from '../platform/browser.ts'
import { ios, iosSafari } from '../platform/device.ts'
import { installationLink, installationTrace } from '../platform/installation.ts'
import { renderQrSvgDataUrl } from '../platform/qr.ts'
import AppArtwork from '../components/AppArtwork.vue'
import DataTable from '../components/DataTable.vue'
import Icon from '../components/Icon.vue'
import Modal from '../components/Modal.vue'
import MessageContent from '../components/MessageContent.vue'
import TableRow from '../components/TableRow.vue'
import type { TableColumn } from '../components/table.ts'

const copiedNoticeMs = 5_000

const props = defineProps<{ share: Share; publicMode: boolean; error?: string }>()
const emit = defineEmits<{ close: []; ended: [] }>()
const alive = useAlive()
const copying = ref(false)
const failure = ref('')
const installation = reactive(
  useInstallation(
    () => props.share.id,
    () => emit('ended'),
  ),
)
// iOS does not request apps it already has; the server reports them as skipped.
function completed(skipped: number) {
  if (skipped === 0) return t.value.installComplete
  if (skipped >= props.share.count) return t.value.installNothingRequested
  return t.value.installSkipped(skipped)
}

const installationMessage = computed(() => {
  const problem = installation.error || installation.warning
  if (problem) return errorText(problem)
  const transferring = t.value.installTransferring(installation.progress?.percent ?? 0)
  const messages: Record<InstallationStage, string> = {
    waiting: t.value.installConfirm,
    manifest: t.value.installManifest,
    waitingIpa: t.value.installWaitingIpa,
    transferring,
    interrupted: transferring,
    failed: '',
    complete: completed(installation.progress?.skipped ?? 0),
  }
  return messages[installation.stage]
})
const installationTone = computed(() => {
  if (installation.error === 'installation_manifest_failed') return 'danger'
  if (installation.error || installation.warning) return 'warning'
  if (installation.stage === 'complete')
    return installation.progress?.skipped ? 'warning' : 'success'
  return 'info'
})
function fail(code: string) {
  if (!code || failure.value) return
  failure.value = code
  installation.stop()
}

watch(
  () => props.error,
  (code) => {
    if (code) fail(code)
  },
  { immediate: true },
)

const canInstall = iosSafari(navigator.userAgent, navigator.maxTouchPoints)
const canShowQr = !ios(navigator.userAgent, navigator.maxTouchPoints)
const shareItems = computed<ShareItem[]>(() => props.share.items ?? [])
const hasMimicry = computed(() => shareItems.value.some((item) => Boolean(item.productId)))
const { limit: shareListLimit, choosePageSize: chooseShareListPageSize } = usePageSizing(
  () => 'versions',
)
const shareListPager = useClientPagination(() => shareItems.value, {
  pageSize: shareListLimit,
  choosePageSize: chooseShareListPageSize,
})
const shareListColumns = computed<TableColumn[]>(() => [
  {
    key: 'name',
    label: t.value.shareMimicryListTitle,
    class: 'share-list-col-name',
    sortable: false,
  },
])
watch(
  () => props.share.id,
  () => {
    shareListPager.pageIndex.value = 0
  },
)
function shareRowIcon(item: ShareItem): string {
  return item.productId ? item.bundleIcon : item.icon
}
function shareRowMimic(item: ShareItem): string {
  return item.productId && item.bundleName && item.bundleName !== item.name ? item.bundleName : ''
}
function shareRowMeta(item: ShareItem): string {
  const ver = formatVersion(item.version, item.minimumOs, '')
  return [item.releasedAt ? purchaseDate(item.releasedAt) : '', ver].filter(Boolean).join('; ')
}
const linkTrace = installationTrace()
const qrState = ref<'ready' | 'unavailable'>('unavailable')
const qrSrc = ref('')
let qrObserved = false

function syncQr() {
  if (!canShowQr || failure.value || !props.share.qrUrl) {
    qrSrc.value = ''
    qrState.value = 'unavailable'
    return
  }
  qrSrc.value = renderQrSvgDataUrl(installationLink(props.share.qrUrl, linkTrace, language.value))
  qrState.value = qrSrc.value ? 'ready' : 'unavailable'
  if (qrState.value === 'ready' && !qrObserved) {
    qrObserved = true
    installation.observe(props.share.url, linkTrace)
  }
}

syncQr()
watch([() => props.share.qrUrl, failure, language], syncQr)

const { isPending: copied, start: showCopied } = useTimeoutFn(() => {}, copiedNoticeMs, {
  immediate: false,
})

function install(event: MouseEvent) {
  // Set the native link synchronously: iOS must receive the handoff during
  // the user's activation, without waiting for Vue's DOM update or the API.
  const link = event.currentTarget as HTMLAnchorElement
  link.href = installation.start(props.share.url, language.value)
}

async function copy() {
  if (copying.value) return
  copying.value = true
  try {
    await copyText(installationLink(props.share.url, linkTrace, language.value))
    if (alive()) {
      showCopied()
      installation.observe(props.share.url, linkTrace)
    }
  } catch {
    if (alive()) fail('copy_failed')
  } finally {
    copying.value = false
  }
}
</script>
<template>
  <Modal :title="failure ? t.actionFailed : t.shareTitle" @close="emit('close')">
    <MessageContent v-if="failure" :code="failure" @close="emit('close')" />
    <template v-else>
      <div v-if="share.targetAccount" class="share-target-banner">
        <span class="share-target-label">{{ t.shareTargetKey }}</span>
        <strong class="share-target-value mono">{{ share.targetAccount }}</strong>
      </div>
      <div v-if="installation.visible" class="install-feedback">
        <p
          class="installation-status"
          :class="`installation-status-${installationTone}`"
          :role="installation.error || installation.warning ? 'alert' : 'status'"
          aria-atomic="true"
        >
          {{ installationMessage }}
        </p>
        <p class="muted">{{ t.installHomeScreen }}</p>
      </div>
      <template v-if="canInstall">
        <p v-if="!installation.visible">{{ t.shareText }}</p>
        <p>{{ t.shareFallback }}</p>
      </template>
      <template v-else>
        <template v-if="qrState !== 'unavailable'">
          <p>{{ t.shareQrIntro(publicMode) }}</p>
          <div class="share-qr-box">
            <img
              v-if="qrSrc"
              class="share-qr-image"
              :src="qrSrc"
              :alt="t.shareQrAlt"
              width="200"
              height="200"
            />
          </div>
          <p>{{ t.shareQrCopyAlternative }}</p>
        </template>
        <template v-else>
          <p>{{ t.shareSafariRequired(publicMode) }}</p>
          <p>{{ t.shareCopyAlternative }}</p>
        </template>
      </template>
      <div class="share-actions">
        <a
          v-if="canInstall"
          class="button wide"
          :href="share.url"
          target="_blank"
          rel="noopener noreferrer"
          @click="install"
        >
          <Icon name="download" :size="18" />
          {{ t.install }}
        </a>
        <button
          class="wide"
          :disabled="copying"
          :aria-busy="copying"
          :class="{ pending: copying }"
          @click="copy"
        >
          <Icon :name="copied ? 'check' : 'copy'" :size="18" />
          <span aria-live="polite">{{ copied ? t.copied : t.copy }}</span>
        </button>
      </div>
      <div v-if="shareItems.length > 0" class="share-apps-section">
        <div class="share-apps-table-host">
          <DataTable
            :columns="shareListColumns"
            dense
            scrollable
            wrapper-class="share-apps-table-wrap"
            :aria-label="t.shareMimicryListTitle"
            :empty="!shareItems.length"
            :empty-text="t.noValue"
            :pagination="
              shareItems.length > 1
                ? { ...shareListPager.pagination(false), pending: '' }
                : undefined
            "
            @page-size="shareListPager.choosePageSize"
            @navigate="shareListPager.navigate"
          >
            <TableRow
              v-for="item in shareListPager.pagedItems.value"
              :key="item.id"
              :label="item.name"
            >
              <td class="share-list-col-name">
                <div class="share-bundle-row">
                  <AppArtwork :src="shareRowIcon(item)" class="share-bundle-icon" />
                  <div class="share-bundle-info">
                    <div class="share-row-title">
                      <strong>{{ item.name }}</strong>
                      <span v-if="shareRowMimic(item)" class="share-row-mimic">
                        → {{ shareRowMimic(item) }}
                      </span>
                    </div>
                    <small v-if="shareRowMeta(item)" class="muted tabular">
                      {{ shareRowMeta(item) }}
                    </small>
                  </div>
                </div>
              </td>
            </TableRow>
          </DataTable>
        </div>
        <p v-if="hasMimicry" class="muted share-product-note">{{ t.storeProductMimicryNote }}</p>
      </div>
    </template>
  </Modal>
</template>

<style scoped>
.share-target-banner {
  display: flex;
  flex-direction: column;
  gap: 1px;
  padding: 6px 10px;
  margin-bottom: var(--s3);
  border-radius: var(--r2);
  background: color-mix(in srgb, var(--selected) 45%, transparent);
  border: 1px solid color-mix(in srgb, var(--accent) 40%, transparent);
}
.share-target-label {
  font-size: 11px;
  color: var(--accent);
}
.share-target-value {
  font-size: var(--xs);
  font-weight: var(--medium);
  color: var(--text);
  overflow-wrap: anywhere;
}
.share-bundle-row {
  display: flex;
  align-items: center;
  gap: var(--s2);
}
.share-bundle-icon {
  width: 24px;
  height: 24px;
  border-radius: 6px;
  flex-shrink: 0;
}
.share-bundle-icon :deep(svg) {
  width: 15px;
  height: 15px;
}
.share-bundle-info {
  display: grid;
  gap: 2px;
  min-width: 0;
  font-size: var(--sm);
}
.share-row-title {
  display: flex;
  flex-wrap: wrap;
  align-items: baseline;
  column-gap: var(--s1);
}
.share-bundle-info strong {
  font-weight: var(--medium);
  font-variant-numeric: tabular-nums;
  overflow-wrap: anywhere;
}
.share-row-mimic {
  font-size: var(--xs);
  color: var(--muted);
  font-weight: var(--normal);
  overflow-wrap: anywhere;
}
.share-product-note {
  margin: 0;
  font-size: var(--xs);
  line-height: 1.45;
}
.share-apps-section {
  display: grid;
  gap: var(--s2);
  margin-top: var(--s3);
  min-width: 0;
}
.share-apps-table-host {
  min-width: 0;
}
.share-apps-table-host :deep(.share-apps-table-wrap) {
  overflow: auto;
  max-height: min(40vh, 260px);
}
.share-apps-table-host :deep(th.share-list-col-name) {
  width: auto;
}
.share-apps-table-host :deep(.page-size) {
  flex-wrap: wrap;
}
.share-qr-box {
  width: 216px;
  height: 216px;
  margin: var(--s3) auto;
  padding: var(--s2);
  border-radius: var(--r2);
  background: #ffffff;
  border: 1px solid var(--subtle-line);
  display: flex;
  align-items: center;
  justify-content: center;
}
.share-qr-image {
  display: block;
  width: 200px;
  height: 200px;
}
.installation-status {
  border-radius: var(--r2);
  padding: var(--s3) var(--s4);
  margin-bottom: var(--s4);
  overflow-wrap: anywhere;
}
.installation-status-info {
  color: var(--accent);
  background: var(--selected);
}
.installation-status-success {
  color: var(--success);
  background: var(--success-bg);
}
.installation-status-warning {
  color: var(--warning);
  background: var(--warning-bg);
}
.installation-status-danger {
  color: var(--danger);
  background: var(--danger-bg);
}
@media (max-width: 600px) {
  .share-apps-table-host :deep(tbody tr) {
    grid-template-columns: minmax(0, 1fr);
    padding: var(--s2) var(--s3);
  }
}
</style>
