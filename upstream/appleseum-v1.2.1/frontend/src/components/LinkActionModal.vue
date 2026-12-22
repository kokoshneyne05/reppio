<script setup lang="ts">
import { computed, ref } from 'vue'
import { useTimeoutFn } from '@vueuse/core'
import { useAlive } from '../composables/lifetime.ts'
import { t } from '../i18n/index.ts'
import { copyText } from '../platform/browser.ts'
import { ios } from '../platform/device.ts'
import { renderQrSvgDataUrl } from '../platform/qr.ts'
import Icon from './Icon.vue'
import MessageContent from './MessageContent.vue'
import Modal from './Modal.vue'

const copiedNoticeMs = 5_000

const props = defineProps<{ url: string; label?: string }>()
const emit = defineEmits<{ close: [] }>()
const alive = useAlive()
const copying = ref(false)
const copyError = ref('')
const { isPending: copied, start: showCopied } = useTimeoutFn(() => {}, copiedNoticeMs, {
  immediate: false,
})

const canShowQr = !ios(navigator.userAgent, navigator.maxTouchPoints)
const qrSrc = computed(() => (canShowQr ? renderQrSvgDataUrl(props.url) : ''))
const isHttpUrl = computed(() => /^https?:\/\//i.test(props.url.trim()))
const title = computed(() =>
  props.label && props.label !== props.url ? props.label : t.value.linkActionTitle,
)

async function copy() {
  if (copying.value) return
  copying.value = true
  copyError.value = ''
  try {
    await copyText(props.url)
    if (alive()) showCopied()
  } catch {
    if (alive()) copyError.value = 'copy_failed'
  } finally {
    copying.value = false
  }
}
</script>
<template>
  <Modal :title="title" @close="emit('close')">
    <MessageContent v-if="copyError" :code="copyError" @close="emit('close')" />
    <template v-else>
      <div class="link-url-box">
        <code class="link-url mono">{{ url }}</code>
      </div>
      <template v-if="qrSrc">
        <p class="link-qr-hint">{{ t.linkQrHint }}</p>
        <div class="link-qr-box">
          <img class="link-qr-image" :src="qrSrc" :alt="t.linkQrAlt" width="200" height="200" />
        </div>
      </template>
      <div class="link-actions">
        <a
          class="button wide"
          :href="url"
          :target="isHttpUrl ? '_blank' : undefined"
          :rel="isHttpUrl ? 'noopener noreferrer' : undefined"
        >
          <Icon name="external" :size="18" />
          {{ t.linkOpen }}
        </a>
        <button
          type="button"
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
    </template>
  </Modal>
</template>
<style scoped>
.link-url-box {
  padding: var(--s2) var(--s3);
  border-radius: var(--r2);
  background: var(--soft);
  border: 1px solid var(--subtle-line);
  margin-bottom: var(--s3);
  max-height: 140px;
  overflow: auto;
}
.link-url {
  display: block;
  font-size: var(--xs);
  overflow-wrap: anywhere;
  user-select: all;
}
.link-qr-hint {
  margin: 0 0 var(--s2);
  font-size: var(--sm);
  color: var(--muted);
}
.link-qr-box {
  width: 216px;
  height: 216px;
  margin: 0 auto var(--s3);
  padding: var(--s2);
  border-radius: var(--r2);
  background: #ffffff;
  border: 1px solid var(--subtle-line);
  display: flex;
  align-items: center;
  justify-content: center;
}
.link-qr-image {
  display: block;
  width: 200px;
  height: 200px;
}
.link-actions {
  display: flex;
  flex-wrap: wrap;
  gap: var(--s2);
}
</style>
