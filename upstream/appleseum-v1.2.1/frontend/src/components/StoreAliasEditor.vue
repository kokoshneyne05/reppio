<script setup lang="ts">
import { useId } from 'vue'
import { mergeAliases, parseAliases } from '../api/storeDomain.ts'
import { t } from '../i18n/index.ts'
import Icon from './Icon.vue'

const props = defineProps<{
  aliases: string[]
  draft: string
  label: string
  placeholder: string
  buttonLabel: string
  disabled?: boolean
}>()

const emit = defineEmits<{
  'update:aliases': [value: string[]]
  'update:draft': [value: string]
}>()

const inputId = useId()

function addAliases() {
  if (props.disabled || !parseAliases(props.draft).length) return
  const next = mergeAliases(props.aliases, props.draft)
  emit('update:aliases', next)
  emit('update:draft', '')
}

function removeAlias(alias: string) {
  if (props.disabled) return
  emit(
    'update:aliases',
    props.aliases.filter((item) => item !== alias),
  )
}
</script>

<template>
  <div class="alias-editor">
    <label :for="inputId" class="alias-editor-label">{{ label }}</label>
    <div v-if="aliases.length" class="alias-chips">
      <span v-for="alias in aliases" :key="alias" class="alias-chip">
        <span>{{ alias }}</span>
        <button
          type="button"
          class="chip-close"
          :aria-label="`${t.remove}: ${alias}`"
          :disabled="disabled"
          @click="removeAlias(alias)"
        >
          <Icon name="close" :size="14" />
        </button>
      </span>
    </div>
    <div class="alias-input-row">
      <input
        :id="inputId"
        :value="draft"
        type="text"
        :placeholder="placeholder"
        :aria-label="label"
        :disabled="disabled"
        @input="emit('update:draft', ($event.target as HTMLInputElement).value)"
        @keydown.enter.prevent="addAliases"
      />
      <button type="button" :disabled="disabled || !parseAliases(draft).length" @click="addAliases">
        <Icon name="plus" :size="16" />
        {{ buttonLabel }}
      </button>
    </div>
  </div>
</template>

<style scoped>
.alias-editor {
  display: flex;
  flex-direction: column;
  gap: var(--s1);
  border-top: 1px solid var(--subtle-line);
  padding-top: var(--s2);
}
.alias-editor-label {
  margin: 0;
  font-size: var(--sm);
  font-weight: var(--medium);
  color: var(--text);
}
.alias-chips {
  display: flex;
  flex-wrap: wrap;
  gap: var(--s1);
}
.alias-chip {
  display: inline-flex;
  align-items: center;
  gap: var(--s1);
  padding: 2px var(--s2);
  border-radius: var(--pill);
  background: var(--surface);
  border: 1px solid var(--subtle-line);
  font-size: var(--xs);
}
.chip-close {
  min-height: 20px;
  padding: 2px;
  border-color: transparent;
  background: transparent;
}
.alias-input-row {
  display: flex;
  gap: var(--s2);
  align-items: center;
}
.alias-input-row input {
  flex: 1 1 auto;
  min-width: 0;
  margin-top: 0;
  height: var(--control);
  padding: var(--s2) var(--s3);
  border-radius: var(--r2);
}
@media (max-width: 600px) {
  .alias-input-row {
    flex-direction: column;
    align-items: stretch;
  }
}
</style>
