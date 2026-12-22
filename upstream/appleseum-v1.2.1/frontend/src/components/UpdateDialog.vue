<script setup lang="ts">
import { computed } from 'vue'
import type { UpdateStatus } from '../api/types.ts'
import { updateGuideUrl } from '../composables/updateCheck.ts'
import { purchaseDate } from '../i18n/format.ts'
import { language, t } from '../i18n/index.ts'
import { withBase } from '../platform/basePath.ts'
import Icon from './Icon.vue'
import Modal from './Modal.vue'

defineProps<{ update: UpdateStatus }>()
const emit = defineEmits<{ close: []; later: [] }>()

const guideUrl = computed(() => updateGuideUrl(language.value))
</script>

<template>
  <Modal :title="t.updateAvailableTitle" @close="emit('close')">
    <div class="update-notice">
      <div class="update-body">
        <img class="update-logo" :src="withBase('/logo.svg')" alt="" width="44" height="44" />
        <div class="update-text">
          <p>{{ t.updateAvailableText(update.latestVersion, update.currentVersion) }}</p>
          <p v-if="update.publishedAt" class="muted">
            {{ t.updateReleasedAt(purchaseDate(update.publishedAt)) }}
          </p>
          <p class="muted">{{ t.updateRecommendation }}</p>
        </div>
      </div>
      <div class="modal-actions">
        <button type="button" @click="emit('later')">{{ t.updateLater }}</button>
        <a
          class="button primary"
          :href="guideUrl"
          target="_blank"
          rel="noopener noreferrer"
          @click="emit('close')"
        >
          <span>{{ t.updateGuide }}</span>
          <Icon name="external" :size="16" />
        </a>
      </div>
    </div>
  </Modal>
</template>

<style scoped>
.update-body {
  display: flex;
  align-items: flex-start;
  gap: var(--s4);
}
.update-logo {
  flex-shrink: 0;
  border-radius: var(--r2);
}
.update-text {
  display: flex;
  flex-direction: column;
  gap: var(--s2);
  min-width: 0;
}
.update-text p {
  margin: 0;
}
@media (max-width: 600px) {
  .modal-actions > a.button {
    flex: 1 1 auto;
  }
}
</style>
