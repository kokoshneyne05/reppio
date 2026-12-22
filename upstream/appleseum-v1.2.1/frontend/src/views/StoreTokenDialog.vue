<script setup lang="ts">
import { computed, ref, useId } from 'vue'
import type { StoreTokenCheckResult, StoreTokenSource } from '../api/types.ts'
import Icon from '../components/Icon.vue'
import Modal from '../components/Modal.vue'
import { errorText, t } from '../i18n/index.ts'

const props = defineProps<{
  owner: string
  repo: string
  hasToken: boolean
  tokenSource: StoreTokenSource
  tokenCheck: StoreTokenCheckResult | null
  busy: boolean
  errorCode: string
  save: (token: string) => Promise<StoreTokenCheckResult | null>
}>()
const emit = defineEmits<{
  close: []
  check: []
  remove: []
}>()

const inputId = useId()
const token = ref('')
const revealed = ref(false)
const saving = ref(false)
const sourceLabel = computed(() => {
  if (props.tokenSource === 'db') return t.value.storeTokenSourceSaved
  if (props.tokenSource === 'env') return t.value.storeTokenSourceEnv
  return t.value.storeTokenSourceNone
})

async function submit() {
  const value = token.value.trim()
  if (!value || props.busy || saving.value) return
  saving.value = true
  try {
    const res = await props.save(value)
    if (res?.ok && res.canWrite) token.value = ''
  } finally {
    saving.value = false
  }
}
</script>

<template>
  <Modal :title="t.storeTokenTitle" :dismissible="!busy && !saving" @close="$emit('close')">
    <div class="token-dialog">
      <div class="token-card">
        <div class="token-card-meta">
          <code class="token-repo">{{ owner }}/{{ repo }}</code>
          <div class="token-status-row">
            <span class="badge" :class="{ 'status-ok': hasToken }">
              {{ sourceLabel }}
            </span>
            <span
              v-if="tokenCheck"
              class="badge"
              :class="{
                'status-ok': tokenCheck.ok && tokenCheck.canWrite,
                warning: tokenCheck.ok && !tokenCheck.canWrite,
                'status-bad': !tokenCheck.ok,
              }"
            >
              {{
                tokenCheck.ok && tokenCheck.canWrite
                  ? t.storeTokenValid(tokenCheck.login)
                  : tokenCheck.ok
                    ? t.storeTokenReadOnly(tokenCheck.login)
                    : tokenCheck.error || t.storeTokenInvalid
              }}
            </span>
          </div>
        </div>
        <div v-if="hasToken" class="token-card-actions">
          <button type="button" :disabled="busy" @click="$emit('check')">
            <Icon name="shieldCheck" :size="18" />
            {{ t.storeTokenVerify }}
          </button>
          <button
            v-if="tokenSource === 'db'"
            type="button"
            class="danger"
            :disabled="busy"
            @click="$emit('remove')"
          >
            <Icon name="trash" :size="18" />
            {{ t.storeTokenDelete }}
          </button>
        </div>
      </div>

      <p class="muted">{{ t.storeTokenHint }}</p>

      <div v-if="errorCode" class="notice" role="alert">
        {{ errorText(errorCode) }}
      </div>

      <form class="token-form" @submit.prevent="submit">
        <label :for="inputId">{{ t.storeTokenInputLabel }}</label>
        <div class="token-input-row">
          <input
            :id="inputId"
            v-model="token"
            :type="revealed ? 'text' : 'password'"
            :placeholder="t.storeTokenInputPlaceholder"
            autocomplete="off"
            spellcheck="false"
            :disabled="busy"
          />
          <button
            type="button"
            class="icon-button"
            :aria-label="revealed ? t.storeTokenHide : t.storeTokenShow"
            :title="revealed ? t.storeTokenHide : t.storeTokenShow"
            @click="revealed = !revealed"
          >
            <Icon :name="revealed ? 'eyeOff' : 'eye'" :size="18" />
          </button>
        </div>
        <div class="modal-actions token-modal-actions">
          <button type="button" :disabled="busy" @click="$emit('close')">
            {{ t.close }}
          </button>
          <button type="submit" class="primary" :disabled="busy || saving || !token.trim()">
            <span v-if="saving" class="spinner"></span>
            <Icon v-else name="key" :size="18" />
            {{ t.storeTokenSave }}
          </button>
        </div>
      </form>
    </div>
  </Modal>
</template>

<style scoped>
.token-dialog {
  display: flex;
  flex-direction: column;
  gap: var(--s4);
}
.token-dialog p {
  margin: 0;
  font-size: var(--sm);
}
.token-card {
  display: flex;
  flex-direction: column;
  align-items: stretch;
  gap: var(--s3);
  padding: var(--s3);
  border-radius: var(--r2);
  border: 1px solid var(--subtle-line);
  background: var(--soft);
}
.token-card-meta {
  display: flex;
  flex-direction: column;
  gap: var(--s2);
  min-width: 0;
}
.token-repo {
  font-family: ui-monospace, monospace;
  font-size: var(--xs);
  color: var(--muted);
  overflow-wrap: anywhere;
}
.token-status-row {
  display: flex;
  flex-wrap: wrap;
  gap: var(--s2);
}
.token-card-actions {
  display: flex;
  flex-wrap: wrap;
  gap: var(--s2);
  width: 100%;
}
.token-card-actions > button {
  flex: 1 1 0;
}
.token-modal-actions {
  width: 100%;
}
.token-modal-actions > button {
  flex: 1 1 auto;
}
.status-ok {
  background: var(--success-bg);
  color: var(--success);
}
.status-bad {
  background: var(--danger-bg);
  color: var(--danger);
}
.token-form {
  margin-top: 0;
}
.token-form label {
  margin-bottom: var(--s2);
}
.token-input-row {
  display: flex;
  gap: var(--s2);
  align-items: center;
}
.token-input-row input {
  flex: 1;
  margin-top: 0;
  height: var(--control);
  padding: var(--s2) var(--s3);
  border-radius: var(--r2);
  font-family: ui-monospace, monospace;
}
</style>
