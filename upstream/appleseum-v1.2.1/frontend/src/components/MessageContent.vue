<script setup lang="ts">
import { t, errorText } from '../i18n/index.ts'
import ErrorText from './ErrorText.vue'

defineProps<{
  code?: string
  message?: string
  busy?: boolean
  details?: readonly { name: string; code: string }[]
}>()
defineEmits<{ close: [] }>()
</script>

<template>
  <div class="message" role="alert">
    <p v-if="code"><ErrorText :code="code" /></p>
    <p v-if="message">{{ message }}</p>
    <ul v-if="details?.length">
      <li v-for="(item, index) in details" :key="index">
        {{ item.name }}: {{ errorText(item.code) }}
      </li>
    </ul>
  </div>
  <div class="modal-actions">
    <slot name="actions" />
    <button class="primary" :disabled="busy" @click="$emit('close')">{{ t.gotIt }}</button>
  </div>
</template>

<style scoped>
.message {
  font-size: var(--sm);
  overflow-wrap: anywhere;
}
</style>
