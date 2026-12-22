<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { apiErrorCode } from '../api/errors.ts'
import { api } from '../api/http.ts'
import type { DrmKeySummary } from '../api/types.ts'
import { useAlive } from '../composables/lifetime.ts'
import { useAction } from '../composables/useAction.ts'
import { errorText, t, useErrorMessage } from '../i18n/index.ts'
import Icon from '../components/Icon.vue'
import Modal from '../components/Modal.vue'
import SegmentedControl from '../components/SegmentedControl.vue'

const props = defineProps<{ accountHint?: string; title?: string }>()
const emit = defineEmits<{ acquired: [key: DrmKeySummary]; close: [] }>()

const alive = useAlive()
const tab = ref<'login' | 'import'>('login')
const email = ref('')
const password = ref('')
const code = ref('')
const twoFactor = ref(false)
const passwordVisible = ref(false)

const importLabel = ref('')
const importData = ref('')
const fileInput = ref<HTMLInputElement>()

const { code: errorCode } = useErrorMessage()
const { busy, run } = useAction(errorCode)

watch(tab, () => {
  errorCode.value = ''
})

const tabs = computed(() => [
  { value: 'login' as const, label: t.value.oneTimeDrmTabLogin },
  { value: 'import' as const, label: t.value.oneTimeDrmTabImport },
])

const canSubmitLogin = computed(() => {
  if (!email.value.trim() || !password.value) return false
  if (twoFactor.value && code.value.trim().length !== 6) return false
  return true
})

async function submitLogin() {
  if (!canSubmitLogin.value || busy.value) return
  passwordVisible.value = false
  await run(async () => {
    try {
      const key = await api.post<DrmKeySummary>('/drm-keys/one-time-login', {
        email: email.value.trim(),
        password: password.value,
        code: twoFactor.value ? code.value.trim() : '',
      })
      if (!alive()) return
      password.value = ''
      code.value = ''
      twoFactor.value = false
      emit('acquired', key)
    } catch (e) {
      if (alive() && apiErrorCode(e) === 'two_factor_required') {
        twoFactor.value = true
      }
      throw e
    }
  })
}

function resetTwoFactor() {
  twoFactor.value = false
  code.value = ''
  errorCode.value = ''
}

const maxDrmKeyFileBytes = 262_144

async function onPickFile(event: Event) {
  const input = event.target as HTMLInputElement
  const file = input.files?.[0]
  input.value = ''
  if (!file) return
  if (file.size > maxDrmKeyFileBytes) {
    errorCode.value = 'invalid_drm_key'
    return
  }
  try {
    const text = await file.text()
    if (!alive()) return
    importData.value = text
    errorCode.value = ''
  } catch {
    if (alive()) errorCode.value = 'invalid_drm_key'
  }
}

function submitImport() {
  if (!importData.value.trim() || busy.value) return
  return run(async () => {
    const key = await api.post<DrmKeySummary>('/drm-keys/import', {
      data: importData.value.trim(),
      label: importLabel.value.trim(),
    })
    if (!alive()) return
    emit('acquired', key)
  })
}
</script>

<template>
  <Modal :dismissible="!busy" :title="title || t.oneTimeDrmTitle" @close="emit('close')">
    <div class="one-time-drm">
      <div v-if="accountHint" class="drm-hint-banner" role="status">
        {{ t.oneTimeDrmAccountHint(accountHint) }}
      </div>

      <SegmentedControl
        v-model="tab"
        full
        :disabled="busy"
        :label="t.oneTimeDrmTitle"
        :options="tabs"
      />

      <form v-if="tab === 'login'" class="drm-modal-form" @submit.prevent="submitLogin">
        <p class="muted">{{ t.oneTimeDrmLoginHint }}</p>
        <label class="drm-field">
          <span>
            {{ t.loginIdentifier }}
            <span class="required">*</span>
          </span>
          <input
            v-model="email"
            type="text"
            autocomplete="username"
            autocapitalize="none"
            spellcheck="false"
            maxlength="320"
            :disabled="busy || twoFactor"
            required
          />
        </label>
        <label v-if="!twoFactor" class="drm-field">
          <span>
            {{ t.password }}
            <span class="required">*</span>
          </span>
          <span class="password-field">
            <button
              class="icon-button text-button password-toggle"
              type="button"
              :aria-label="passwordVisible ? t.hidePassword : t.showPassword"
              :title="passwordVisible ? t.hidePassword : t.showPassword"
              @mousedown.prevent
              @click="passwordVisible = !passwordVisible"
            >
              <Icon :name="passwordVisible ? 'eyeOff' : 'eye'" />
            </button>
            <input
              v-model="password"
              :type="passwordVisible ? 'text' : 'password'"
              autocomplete="current-password"
              autocapitalize="none"
              spellcheck="false"
              maxlength="1024"
              :disabled="busy"
              required
            />
          </span>
        </label>
        <label v-if="twoFactor" class="drm-field">
          <span>
            {{ t.code }}
            <span class="required">*</span>
          </span>
          <input
            v-model="code"
            inputmode="numeric"
            autocomplete="one-time-code"
            maxlength="6"
            :disabled="busy"
            @input="code = code.replace(/\D/g, '')"
          />
          <small class="muted">{{ t.twoFactor }}</small>
        </label>
        <div v-if="errorCode && errorCode !== 'two_factor_required'" class="drm-error" role="alert">
          {{ errorText(errorCode) }}
        </div>
        <div class="drm-modal-actions">
          <button v-if="twoFactor" type="button" :disabled="busy" @click="resetTwoFactor">
            {{ t.retryLogin }}
          </button>
          <button type="button" :disabled="busy" @click="emit('close')">{{ t.cancel }}</button>
          <button type="submit" class="primary" :disabled="busy || !canSubmitLogin">
            <span v-if="busy" class="spinner"></span>
            {{ twoFactor ? t.oneTimeDrmVerify : t.oneTimeDrmFetch }}
          </button>
        </div>
      </form>

      <form v-else class="drm-modal-form" @submit.prevent="submitImport">
        <p class="muted">{{ t.drmKeyringImportHint }}</p>
        <label class="drm-field">
          <span>{{ t.drmKeyringImportLabel }}</span>
          <input v-model="importLabel" type="text" :disabled="busy" />
        </label>
        <label class="drm-field">
          <span>{{ t.drmKeyringImportData }}</span>
          <textarea v-model="importData" rows="4" :disabled="busy" required></textarea>
        </label>
        <input
          ref="fileInput"
          type="file"
          hidden
          accept=".json,application/json"
          @change="onPickFile"
        />
        <div v-if="errorCode" class="drm-error" role="alert">
          {{ errorText(errorCode) }}
        </div>
        <div class="drm-modal-actions">
          <button type="button" :disabled="busy" @click="fileInput?.click()">
            {{ t.drmKeyringChooseFile }}
          </button>
          <button type="button" :disabled="busy" @click="emit('close')">{{ t.cancel }}</button>
          <button type="submit" class="primary" :disabled="busy || !importData.trim()">
            <span v-if="busy" class="spinner"></span>
            {{ t.oneTimeDrmAddConfirm }}
          </button>
        </div>
      </form>
    </div>
  </Modal>
</template>

<style scoped>
.one-time-drm {
  display: flex;
  flex-direction: column;
  gap: var(--s3);
}
.drm-hint-banner {
  padding: var(--s2) var(--s3);
  border-radius: var(--r2);
  background: var(--selected);
  color: var(--accent);
  font-size: var(--xs);
  overflow-wrap: anywhere;
}
.drm-modal-form {
  display: flex;
  flex-direction: column;
  gap: var(--s3);
  margin-top: 0;
}
.drm-modal-form p {
  margin: 0;
}
.drm-field {
  display: flex;
  flex-direction: column;
  gap: var(--s2);
  margin: 0;
  font-size: var(--sm);
}
.drm-field input,
.drm-field textarea,
.drm-field .password-field,
.drm-field small {
  margin-top: 0;
}
.drm-field textarea {
  font-family: ui-monospace, SFMono-Regular, Menlo, Consolas, monospace;
}
@media (hover: hover) and (pointer: fine) {
  .drm-field textarea {
    font-size: var(--xs);
  }
}
.drm-modal-actions {
  display: flex;
  flex-wrap: nowrap;
  gap: var(--s2);
}
.drm-modal-actions > button {
  flex: 1 1 auto;
  padding: var(--s2) var(--s3);
  font-size: var(--sm);
}
@media (max-width: 420px) {
  .drm-modal-actions {
    flex-wrap: wrap;
  }
}
.drm-error {
  color: var(--danger);
  font-size: var(--sm);
}
</style>
