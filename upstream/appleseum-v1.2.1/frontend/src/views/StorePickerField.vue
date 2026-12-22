<script setup lang="ts">
import { tagColorClass } from '../api/tagColors.ts'
import type { LocalizedText, TagColor } from '../api/types.ts'
import { localizedText, t } from '../i18n/index.ts'
import Icon from '../components/Icon.vue'
import StoreEntityIcon from '../components/StoreEntityIcon.vue'
import './storeAdmin.css'

withDefaults(
  defineProps<{
    label: string
    kind: 'categories' | 'tags' | 'product'
    items?: readonly { id: string; name: LocalizedText; color?: TagColor }[]
    product?: { id: string; name: string; icon: string } | null
    owner?: string
    repo?: string
    required?: boolean
    disabled?: boolean
    max?: number
  }>(),
  {
    items: () => [],
    product: null,
    owner: '',
    repo: '',
    required: false,
    disabled: false,
    max: 3,
  },
)
defineEmits<{ open: [] }>()
</script>

<template>
  <div class="store-admin-field">
    <span class="store-admin-field-label picker-field-label">
      {{ label }}
      <span v-if="required" class="store-required-mark" aria-hidden="true">*</span>
    </span>
    <button type="button" class="meta-picker-trigger" :disabled="disabled" @click="$emit('open')">
      <template v-if="kind === 'product'">
        <span v-if="product" class="meta-product-value">
          <StoreEntityIcon
            v-if="owner && repo"
            :owner="owner"
            :repo="repo"
            :icon="product.icon"
            size="xs"
          />
          <span>{{ product.name || product.id }}</span>
        </span>
        <span v-else class="muted meta-empty-text">{{ t.storeBundleProductNone }}</span>
      </template>
      <template v-else>
        <span v-if="items.length" :class="kind === 'tags' ? 'store-tag-list' : 'meta-chips-wrap'">
          <span
            v-for="item in items.slice(0, max)"
            :key="item.id"
            class="badge"
            :class="kind === 'tags' ? ['store-tag-badge', tagColorClass(item.color)] : undefined"
          >
            {{ localizedText(item.name) }}
          </span>
          <span v-if="items.length > max" class="muted meta-more-text">
            {{ t.andMore(items.length - max) }}
          </span>
        </span>
        <span v-else class="muted meta-empty-text">{{ t.storeTagEmptyCell }}</span>
      </template>
      <Icon name="edit" :size="14" class="meta-picker-icon" />
    </button>
  </div>
</template>

<style scoped>
.picker-field-label {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  font-size: var(--sm);
  font-weight: var(--medium);
  color: var(--text);
}
.meta-product-value {
  display: inline-flex;
  align-items: center;
  gap: var(--s2);
  min-width: 0;
  font-size: var(--sm);
}
.meta-picker-trigger {
  display: flex;
  flex: 1;
  align-items: center;
  justify-content: space-between;
  gap: var(--s2);
  width: 100%;
  min-height: var(--control);
  padding: var(--s2) var(--s3);
  border: 1px solid var(--line);
  border-radius: var(--r2);
  background: var(--surface);
  text-align: left;
  cursor: pointer;
}
.meta-picker-trigger:not(:disabled):hover {
  border-color: var(--accent);
}
.meta-chips-wrap {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: var(--s1);
}
.meta-picker-trigger .store-tag-list {
  align-items: center;
}
.meta-more-text {
  font-size: var(--xs);
}
.meta-empty-text {
  font-size: var(--sm);
}
.meta-picker-icon {
  flex-shrink: 0;
  color: var(--muted);
}
</style>
