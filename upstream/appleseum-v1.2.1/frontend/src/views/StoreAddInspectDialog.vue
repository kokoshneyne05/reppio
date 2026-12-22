<script setup lang="ts">
import { computed } from 'vue'
import Icon from '../components/Icon.vue'
import Modal from '../components/Modal.vue'
import type { BatchIpaItem } from '../composables/useStoreAddBatch.ts'
import { bytes, purchaseDate } from '../i18n/format.ts'
import { t } from '../i18n/index.ts'
import { batchItemStatusClass, batchItemStatusLabel } from './storeAdminHelpers.ts'

const props = defineProps<{
  item: BatchIpaItem
  errors: string[]
  controlsLocked: boolean
}>()

defineEmits<{
  close: []
  'toggle-allow-same-version': [key: string]
}>()

const title = computed(() => props.item.checkResult?.name || props.item.label)
</script>

<template>
  <Modal :title="title" wide @close="$emit('close')">
    <div class="inspect-dialog">
      <div class="check-header">
        <div>
          <strong>{{ title }}</strong>
          <div class="check-meta">
            <span v-if="item.checkResult?.bundleId">{{ item.checkResult.bundleId }}</span>
            <span v-if="item.checkResult?.version">
              v{{ item.checkResult.version }}
              <template
                v-if="item.checkResult.build && item.checkResult.build !== item.checkResult.version"
              >
                ({{ item.checkResult.build }})
              </template>
            </span>
            <span v-if="item.checkResult?.minOs">{{ t.storeMinOs(item.checkResult.minOs) }}</span>
            <span v-if="item.checkResult?.releasedAt">
              {{ t.releasedOn(purchaseDate(item.checkResult.releasedAt)) }}
            </span>
            <span>{{ bytes(item.size) }}</span>
          </div>
        </div>
        <span class="badge" :class="batchItemStatusClass(item)">
          {{ batchItemStatusLabel(item) }}
        </span>
      </div>

      <dl
        v-if="
          item.checkResult &&
          (item.checkResult.cdHash ||
            item.checkResult.appId ||
            item.checkResult.artistName ||
            item.checkResult.developerUrl)
        "
        class="check-details"
      >
        <div v-if="item.checkResult.appId">
          <dt>App ID</dt>
          <dd>{{ item.checkResult.appId }}</dd>
        </div>
        <div v-if="item.checkResult.artistName || item.checkResult.developerUrl">
          <dt>{{ t.detailsDeveloper }}</dt>
          <dd>
            <a
              v-if="item.checkResult.developerUrl"
              class="developer-link"
              :href="item.checkResult.developerUrl"
              target="_blank"
              rel="noopener noreferrer"
            >
              {{ item.checkResult.artistName || item.checkResult.developerUrl }}
            </a>
            <template v-else>{{ item.checkResult.artistName }}</template>
          </dd>
        </div>
        <div v-if="item.checkResult.cdHash">
          <dt>{{ t.storeBuildHash }}</dt>
          <dd class="mono">{{ item.checkResult.cdHash }}</dd>
        </div>
      </dl>

      <div v-if="errors.length" class="feedback-box danger-box">
        <strong>{{ t.storeCheckErrors }}</strong>
        <ul>
          <li v-for="msg in errors" :key="msg">{{ msg }}</li>
        </ul>
      </div>

      <div v-if="item.checkResult?.warnings.length" class="feedback-box warning-box">
        <strong>{{ t.storeCheckWarnings }}</strong>
        <ul>
          <li v-for="msg in item.checkResult.warnings" :key="msg">{{ msg }}</li>
        </ul>
      </div>

      <p v-if="item.checkResult?.needsRepack && item.status === 'valid'" class="muted note-line">
        {{ t.storeNeedsRepackNote }}
      </p>

      <label
        v-if="
          (item.hadServerVersionDuplicate ||
            item.checkResult?.duplicateKind === 'version' ||
            item.batchDuplicateKind === 'version') &&
          item.status !== 'added'
        "
        class="confirm-checkbox"
      >
        <button
          type="button"
          class="checkbox"
          :class="{ checked: item.allowSameVersion }"
          role="checkbox"
          :aria-checked="item.allowSameVersion"
          :disabled="controlsLocked || item.status === 'checking' || item.status === 'adding'"
          @click="$emit('toggle-allow-same-version', item.key)"
        >
          <Icon v-if="item.allowSameVersion" name="check" :size="16" />
        </button>
        <span>{{ t.storeAllowSameVersion }}</span>
      </label>

      <div class="modal-actions">
        <button type="button" @click="$emit('close')">{{ t.close }}</button>
      </div>
    </div>
  </Modal>
</template>

<style scoped>
.inspect-dialog {
  display: flex;
  flex-direction: column;
  gap: var(--s3);
}
.check-header {
  display: flex;
  justify-content: space-between;
  align-items: flex-start;
  gap: var(--s3);
}
.check-meta {
  display: flex;
  flex-wrap: wrap;
  gap: var(--s2);
  margin-top: var(--s1);
  color: var(--muted);
  font-size: var(--xs);
}
.check-details {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(180px, 1fr));
  gap: var(--s2);
  margin: 0;
  font-size: var(--xs);
}
.check-details dt {
  color: var(--muted);
}
.check-details dd {
  margin: 0;
  overflow-wrap: anywhere;
}
.mono {
  font-family: ui-monospace, monospace;
}
.status-ok {
  background: var(--success-bg);
  color: var(--success);
}
.status-bad {
  background: var(--danger-bg);
  color: var(--danger);
}
.warning {
  background: var(--warning-bg);
  color: var(--warning);
}
.feedback-box {
  border-radius: var(--r1);
  padding: var(--s3);
  font-size: var(--xs);
}
.feedback-box ul {
  margin: var(--s1) 0 0;
  padding-left: var(--s5);
}
.danger-box {
  background: var(--danger-bg);
  color: var(--danger);
}
.warning-box {
  background: var(--warning-bg);
  color: var(--warning);
}
.note-line {
  margin: 0;
  font-size: var(--xs);
}
.confirm-checkbox {
  display: flex;
  align-items: center;
  gap: var(--s2);
  font-size: var(--sm);
  cursor: pointer;
}
</style>
