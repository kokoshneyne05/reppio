<script setup lang="ts">
import { errorText, t } from '../i18n/index.ts'

defineProps<{
  code: string
}>()
</script>

<template>
  <template v-if="code === 'store_unsupported_version'">
    {{ t.storeUnsupportedVersionBefore }}
    <a
      class="details-meta-link"
      :href="t.storeUnsupportedVersionUrl"
      target="_blank"
      rel="noopener noreferrer"
    >
      {{ t.storeUnsupportedVersionLink }}
    </a>
    {{ t.storeUnsupportedVersionAfter }}
  </template>
  <template v-else>{{ errorText(code) }}</template>
</template>
