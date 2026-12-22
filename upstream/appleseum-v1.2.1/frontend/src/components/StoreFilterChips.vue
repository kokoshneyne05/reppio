<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { tagColorClass } from '../api/tagColors.ts'
import type { StoreFacets, TagColor } from '../api/types.ts'
import type { StoreFilters } from '../composables/storeFilterStorage.ts'
import { formatCountry } from '../i18n/format.ts'
import { localizedText, t } from '../i18n/index.ts'
import Icon from './Icon.vue'

interface FilterChip {
  key: string
  group: keyof StoreFilters
  value: string
  label: string
  color?: TagColor
}

const props = withDefaults(
  defineProps<{
    filters: StoreFilters
    facets: StoreFacets
    previewLimit?: number
    showClear?: boolean
    compact?: boolean
    ariaLabel?: string
  }>(),
  {
    showClear: false,
    compact: false,
  },
)
const emit = defineEmits<{
  remove: [group: keyof StoreFilters, value: string]
  clear: []
}>()

const expanded = ref(false)

const chips = computed<FilterChip[]>(() => {
  const out: FilterChip[] = []
  for (const code of props.filters.countries) {
    out.push({
      key: 'c:' + code,
      group: 'countries',
      value: code,
      label: `${t.value.storeFilterCountry}: ${code === 'none' ? t.value.storeFilterCountryOther : formatCountry(code)}`,
    })
  }
  const catMap = new Map(props.facets.categories.map((c) => [c.id, localizedText(c.name)]))
  for (const cid of props.filters.categories) {
    out.push({
      key: 'cat:' + cid,
      group: 'categories',
      value: cid,
      label: catMap.get(cid) ?? cid,
    })
  }
  const tagMap = new Map(props.facets.tags.map((tag) => [tag.id, tag]))
  for (const tid of props.filters.tags) {
    const tag = tagMap.get(tid)
    out.push({
      key: 'tag:' + tid,
      group: 'tags',
      value: tid,
      label: tag ? localizedText(tag.name) : tid,
      color: tag?.color,
    })
  }
  return out
})

watch(
  () => chips.value.length,
  (count) => {
    if (!count) expanded.value = false
  },
)

const visibleChips = computed(() =>
  props.previewLimit === undefined || expanded.value
    ? chips.value
    : chips.value.slice(0, props.previewLimit),
)

const hiddenCount = computed(() =>
  props.previewLimit === undefined || expanded.value
    ? 0
    : Math.max(0, chips.value.length - props.previewLimit),
)
</script>

<template>
  <div
    v-if="chips.length"
    class="store-filter-chips"
    :class="{ compact }"
    :aria-label="ariaLabel ?? t.storeFilters"
  >
    <button
      v-for="chip in visibleChips"
      :key="chip.key"
      type="button"
      class="badge store-filter-chip"
      :class="chip.color ? ['store-tag-badge', tagColorClass(chip.color)] : undefined"
      @click="emit('remove', chip.group, chip.value)"
    >
      <span>{{ chip.label }}</span>
      <Icon name="close" :size="12" />
    </button>
    <button
      v-if="hiddenCount > 0"
      type="button"
      class="store-filter-more-btn"
      @click="expanded = true"
    >
      {{ t.andMore(hiddenCount) }}
    </button>
    <button v-if="showClear" type="button" class="store-filter-reset-inline" @click="emit('clear')">
      {{ t.storeFilterReset }}
    </button>
  </div>
</template>

<style scoped>
.store-filter-chips {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: var(--s2);
  margin: 0 0 var(--s3);
}
.store-filter-chips.compact {
  gap: var(--s1);
  margin: 0;
}
.store-filter-chip {
  display: inline-flex;
  align-items: center;
  gap: var(--s1);
  min-height: 0;
  padding: var(--s1) var(--s2);
  border: 0;
  border-radius: var(--r1);
  font-size: var(--xs);
  font-weight: var(--normal);
  line-height: inherit;
  cursor: pointer;
}
.store-filter-chip:not(.store-tag-badge):not(:disabled):hover {
  background: var(--soft);
}
.store-filter-chip.store-tag-badge:not(:disabled):hover {
  background: var(--tag-bg);
}
.store-filter-more-btn {
  min-height: 0;
  padding: 2px var(--s2);
  border: 0;
  border-radius: var(--r1);
  background: transparent;
  color: var(--accent);
  font-size: var(--xs);
  font-weight: var(--normal);
  cursor: pointer;
}
.store-filter-more-btn:not(:disabled):hover {
  background: var(--soft);
  text-decoration: underline;
}
.store-filter-reset-inline {
  background: none;
  border: 0;
  min-height: 0;
  padding: 2px var(--s2);
  color: var(--muted);
  font-size: var(--xs);
  font-weight: var(--normal);
  cursor: pointer;
}
.store-filter-reset-inline:not(:disabled):hover {
  background: transparent;
  color: var(--text);
  text-decoration: underline;
}
</style>
