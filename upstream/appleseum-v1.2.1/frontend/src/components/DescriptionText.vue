<script setup lang="ts">
import { computed, ref } from 'vue'
import { parseDescriptionLinks } from '../api/descriptionLinks.ts'
import LinkActionModal from './LinkActionModal.vue'

const props = defineProps<{ text: string }>()
const activeLink = ref<{ label: string; url: string } | null>(null)
const segments = computed(() => parseDescriptionLinks(props.text))
</script>
<template>
  <div class="description-text">
    <template v-for="(seg, idx) in segments" :key="idx">
      <button
        v-if="seg.kind === 'link'"
        type="button"
        class="description-link"
        @click="activeLink = { label: seg.label, url: seg.url }"
      >
        {{ seg.label }}
      </button>
      <template v-else>{{ seg.text }}</template>
    </template>
  </div>
  <LinkActionModal
    v-if="activeLink"
    :url="activeLink.url"
    :label="activeLink.label"
    @close="activeLink = null"
  />
</template>
<style scoped>
.description-text {
  font-size: var(--sm);
  line-height: 1.4;
  white-space: pre-wrap;
  overflow-wrap: anywhere;
}
.description-link {
  display: inline;
  min-height: 0;
  height: auto;
  padding: 0;
  margin: 0;
  border: 0;
  border-radius: 0;
  background: none;
  color: var(--accent);
  font: inherit;
  line-height: inherit;
  vertical-align: baseline;
  white-space: normal;
  text-align: left;
  text-decoration: underline;
  text-underline-offset: 2px;
  cursor: pointer;
}
.description-link:hover {
  background: none;
  opacity: 0.85;
}
</style>
