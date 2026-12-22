<script setup lang="ts">
import { computed, nextTick, useTemplateRef, watch } from 'vue'
import { t } from '../i18n/index.ts'
import MenuButton from './MenuButton.vue'
import SortOptions from './SortOptions.vue'
import type { TableColumn } from './table.ts'

const props = withDefaults(
  defineProps<{
    columns: readonly TableColumn[]
    sort: string
    direction: string
    error: string
    busy: boolean
    searching: boolean
    rows: number
    selected: number
    selectable?: boolean
  }>(),
  { selectable: true },
)
defineEmits<{ sort: [key: string]; selectAll: []; clear: [] }>()

const hasSortableColumns = computed(() => props.columns.some((column) => column.sortable !== false))

const message = useTemplateRef<HTMLElement>('message')
watch(
  () => props.error,
  async (error) => {
    if (!error) return
    await nextTick()
    message.value?.scrollIntoView({ block: 'nearest' })
  },
)
</script>

<template>
  <div class="menu-actions">
    <p v-if="error" ref="message" class="error" role="alert">{{ error }}</p>
    <div v-if="$slots.default" class="menu-section menu-section-actions">
      <slot />
    </div>
    <div v-if="selectable" class="menu-section menu-section-selection">
      <MenuButton icon="selectAll" :disabled="busy || !rows" @click="$emit('selectAll')">
        {{ searching ? t.found : t.all }}
      </MenuButton>
      <MenuButton icon="deselectAll" :disabled="busy || !selected" @click="$emit('clear')">
        {{ t.clear }}
      </MenuButton>
    </div>
    <div v-if="hasSortableColumns" class="menu-section menu-section-sort">
      <SortOptions
        :columns="columns"
        :sort="sort"
        :direction="direction"
        @change="$emit('sort', $event)"
      />
    </div>
  </div>
</template>

<style scoped>
.menu-section {
  display: flex;
  flex-direction: column;
  gap: var(--s3);
}
.menu-section-selection,
.menu-section-sort {
  display: none;
}
@media (max-width: 600px) {
  .menu-section-selection,
  .menu-section-sort {
    display: flex;
  }
  .menu-section-actions + .menu-section-selection,
  .menu-section + .menu-section-sort {
    border-top: 1px solid var(--subtle-line);
    padding-top: var(--s3);
  }
}
</style>
