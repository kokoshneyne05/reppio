<script setup lang="ts" generic="T extends string">
import Icon from './Icon.vue'

const model = defineModel<T>({ required: true })
defineProps<{
  label: string
  options: readonly {
    value: T
    label: string
    icon?: string
    count?: string
    accent?: boolean
  }[]
  full?: boolean
  wrap?: boolean
  disabled?: boolean
}>()
</script>

<template>
  <div class="segmented-control" :class="{ full, wrap }" role="group" :aria-label="label">
    <button
      v-for="option in options"
      :key="option.value"
      type="button"
      :class="{ accent: option.accent }"
      :disabled="disabled"
      :aria-pressed="model === option.value"
      @click="model = option.value"
    >
      <Icon v-if="option.icon" :name="option.icon" :size="18" />
      {{ option.label }}
      <span v-if="option.count !== undefined">({{ option.count }})</span>
    </button>
  </div>
</template>

<style scoped>
.segmented-control {
  display: grid;
  grid-auto-flow: column;
  grid-auto-columns: 1fr;
  width: max-content;
  gap: var(--s1);
  padding: var(--s1);
  border-radius: var(--r2);
  background: var(--navigation-bg);
  max-width: 100%;
  font-size: var(--tab-font-size);
}
.segmented-control.full {
  width: 100%;
}
.segmented-control.wrap {
  display: flex;
  flex-wrap: wrap;
  justify-content: center;
  width: auto;
}
.segmented-control.full.wrap {
  width: 100%;
}
.segmented-control.wrap > button {
  flex: 0 1 auto;
  min-width: max-content;
}
.segmented-control.full.wrap > button {
  flex: 1 1 auto;
}
.segmented-control > button {
  min-height: var(--s8);
  padding: var(--s1) var(--s4);
  min-width: 0;
  border-color: transparent;
  background: transparent;
}
.segmented-control > button[aria-pressed='true'] {
  background: var(--segment-active);
  color: var(--on-segment-active);
}
.segmented-control > button.accent {
  color: var(--store-accent);
  font-weight: var(--medium);
}
.segmented-control > button.accent[aria-pressed='true'] {
  background: var(--store-accent-bg);
  border-color: var(--store-accent);
  color: var(--store-accent);
}
@media (max-width: 600px) {
  .segmented-control {
    grid-auto-columns: auto;
    width: auto;
  }
  .segmented-control.full {
    width: 100%;
  }
  .segmented-control.wrap {
    width: 100%;
  }
  .segmented-control.wrap > button {
    flex: 1 1 auto;
    padding: var(--s1) var(--s3);
  }
}
</style>
