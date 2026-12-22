<script setup lang="ts">
import { computed } from 'vue'
import { tagColorClass } from '../api/tagColors.ts'
import type { StoreTag } from '../api/types.ts'
import { localizedText, t } from '../i18n/index.ts'

const props = defineProps<{
  tags?: readonly StoreTag[] | null
  limit?: number
  moreDisabled?: boolean
}>()
defineEmits<{ more: [] }>()

const visibleTags = computed(() => {
  const list = props.tags ?? []
  return props.limit !== undefined ? list.slice(0, props.limit) : list
})
const extraCount = computed(() => {
  if (props.limit === undefined) return 0
  return Math.max(0, (props.tags?.length ?? 0) - props.limit)
})
</script>

<template>
  <div class="store-tag-list">
    <span
      v-for="tag in visibleTags"
      :key="tag.id"
      class="badge store-tag-badge"
      :class="tagColorClass(tag.color)"
    >
      {{ localizedText(tag.name) }}
    </span>
    <button
      v-if="extraCount > 0"
      type="button"
      class="details-more-link"
      :disabled="moreDisabled"
      @click.stop="$emit('more')"
    >
      {{ t.andMore(extraCount) }}
    </button>
    <slot name="after" />
  </div>
</template>
