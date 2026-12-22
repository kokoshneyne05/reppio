<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import Icon from './Icon.vue'
import { t } from '../i18n/index.ts'
import { maxPageSize } from '../api/types.ts'

const presets = [5, 10, 20, 50, 100]
const props = withDefaults(
  defineProps<{ modelValue: number; automatic?: boolean; autofocus?: boolean; max?: number }>(),
  { automatic: undefined, max: undefined },
)
const emit = defineEmits<{
  'update:modelValue': [value: number]
  choose: [value: number]
  automatic: []
}>()
const root = ref<HTMLElement>()
const stepper = ref<HTMLElement>()
const maxLimit = computed(() => props.max ?? maxPageSize)
const values = computed(() => [...new Set([...presets, props.modelValue])].sort((a, b) => a - b))
const draft = ref(String(props.modelValue))
const draftDirty = ref(false)
const maxDigits = computed(() => String(maxLimit.value).length)

watch(
  () => props.modelValue,
  (value) => {
    if (!draftDirty.value) draft.value = String(value)
  },
)

async function focusSelected(options?: FocusOptions) {
  await nextTick()
  root.value?.querySelector<HTMLElement>('[aria-selected="true"]')?.focus(options)
}

function parsedDraft() {
  if (!draft.value) return null
  return Math.max(1, Math.min(maxLimit.value, Number(draft.value)))
}

function selectInput(event: FocusEvent) {
  ;(event.target as HTMLInputElement).select()
}

function onInput(event: Event) {
  const input = event.target as HTMLInputElement
  const digits = input.value.replace(/\D+/g, '').slice(0, maxDigits.value)
  if (input.value !== digits) input.value = digits
  draft.value = digits
  draftDirty.value = true
}

function commitDraft(closeAfter: boolean) {
  const parsed = parsedDraft()
  draftDirty.value = false
  if (parsed === null) {
    draft.value = String(props.modelValue)
    return
  }
  draft.value = String(parsed)
  if (closeAfter) emit('choose', parsed)
  else if (parsed !== props.modelValue) emit('update:modelValue', parsed)
}

function onInputKey(event: KeyboardEvent) {
  if (event.key === 'Enter') {
    event.preventDefault()
    event.stopPropagation()
    commitDraft(true)
  } else if (event.key === 'Escape') {
    draft.value = String(props.modelValue)
    draftDirty.value = false
  }
}

function onInputBlur(event: FocusEvent) {
  if (!draftDirty.value) {
    draft.value = String(props.modelValue)
    return
  }
  const next = event.relatedTarget
  if (
    next instanceof HTMLElement &&
    root.value?.contains(next) &&
    (next.getAttribute('role') === 'option' || Boolean(stepper.value?.contains(next)))
  )
    return
  commitDraft(false)
}

function step(delta: number) {
  const base = draftDirty.value ? (parsedDraft() ?? props.modelValue) : props.modelValue
  const value = Math.max(1, Math.min(maxLimit.value, base + delta))
  draft.value = String(value)
  draftDirty.value = false
  if (value !== props.modelValue) emit('update:modelValue', value)
}

function chooseAutomatic() {
  draftDirty.value = false
  draft.value = String(props.modelValue)
  emit('automatic')
}

function chooseValue(value: number) {
  draftDirty.value = false
  draft.value = String(value)
  emit('choose', value)
}

function key(event: KeyboardEvent) {
  if (event.target instanceof HTMLInputElement) return
  if (['ArrowLeft', '-', 'ArrowRight', '+'].includes(event.key)) {
    event.preventDefault()
    step(event.key === 'ArrowLeft' || event.key === '-' ? -1 : 1)
    // The stepped value becomes the selected option; keep the focus on it.
    if ((event.target as HTMLElement).getAttribute('role') === 'option') void focusSelected()
  } else if (event.key === 'ArrowDown' || event.key === 'ArrowUp') {
    event.preventDefault()
    const options = [...(root.value?.querySelectorAll<HTMLElement>('[role="option"]') ?? [])]
    const focused = options.indexOf(document.activeElement as HTMLElement)
    const next =
      focused < 0
        ? options.findIndex((option) => option.getAttribute('aria-selected') === 'true')
        : (focused + (event.key === 'ArrowDown' ? 1 : -1) + options.length) % options.length
    options[next]?.focus()
  }
}

onMounted(() => props.autofocus && focusSelected({ preventScroll: true }))
onBeforeUnmount(() => {
  if (draftDirty.value) commitDraft(false)
})
</script>
<template>
  <div ref="root" class="page-size-options" @keydown="key">
    <div ref="stepper" class="page-size-stepper">
      <button
        class="icon-button"
        :disabled="modelValue <= 1"
        :aria-label="t.fewerRows"
        @click="step(-1)"
      >
        <Icon name="minus" :size="18" />
      </button>
      <input
        class="page-size-input"
        type="text"
        inputmode="numeric"
        pattern="[0-9]*"
        enterkeyhint="done"
        autocomplete="off"
        :maxlength="maxDigits"
        :aria-label="t.pageSize"
        :value="draft"
        @focus="selectInput"
        @input="onInput"
        @keydown="onInputKey"
        @blur="onInputBlur"
      />
      <button
        class="icon-button"
        :disabled="modelValue >= maxLimit"
        :aria-label="t.moreRows"
        @click="step(1)"
      >
        <Icon name="plus" :size="18" />
      </button>
    </div>
    <div
      role="listbox"
      :aria-label="t.pageSize"
      class="page-size-values"
      :style="automatic !== undefined ? { '--page-size-options': 7 } : undefined"
    >
      <button
        v-if="automatic !== undefined"
        role="option"
        :aria-selected="automatic"
        :tabindex="automatic ? 0 : -1"
        @click="chooseAutomatic"
      >
        <span>{{ t.fitRows }}</span>
        <span v-if="automatic" class="page-size-dot" aria-hidden="true"></span>
      </button>
      <button
        v-for="value in values"
        :key="value"
        role="option"
        :aria-selected="!automatic && value === modelValue"
        :tabindex="!automatic && value === modelValue ? 0 : -1"
        @click="chooseValue(value)"
      >
        <span>{{ value }}</span>
        <span
          v-if="!automatic && value === modelValue"
          class="page-size-dot"
          aria-hidden="true"
        ></span>
      </button>
    </div>
  </div>
</template>

<style>
.page-size-options {
  --page-size-row: var(--control);
}
.page-size-stepper {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: var(--s2);
  padding-bottom: var(--s1);
  margin-bottom: var(--s1);
  border-bottom: 1px solid var(--subtle-line);
}
.page-size-stepper button {
  width: var(--page-size-row);
  min-height: var(--page-size-row);
  padding: var(--s1);
  border-color: transparent;
  background: transparent;
}
.page-size-stepper input {
  flex: 1 1 0;
  min-width: 0;
  max-width: 96px;
  min-height: var(--page-size-row);
  padding: var(--s1) var(--s2);
  text-align: center;
  font-weight: var(--bold);
  font-variant-numeric: tabular-nums;
  font-size: var(--md);
  color: var(--text);
  background: var(--soft);
  border: 1px solid var(--subtle-line);
  border-radius: var(--r1);
}
.page-size-stepper input:focus {
  border-color: var(--accent);
}
.page-size-values {
  display: flex;
  flex-direction: column;
}
.page-size-values button {
  min-height: var(--page-size-row);
  padding: var(--s1) var(--s3);
  font-size: var(--sm);
  border-radius: var(--r1);
  justify-content: space-between;
  width: 100%;
  border-color: transparent;
  background: transparent;
  font-weight: var(--normal);
  font-variant-numeric: tabular-nums;
}
.page-size-values button:focus-visible {
  outline-offset: -2px;
}
.page-size-dot {
  width: 6px;
  height: 6px;
  border-radius: var(--pill);
  background: var(--accent);
}
@media (max-width: 600px) {
  .page-size-stepper input {
    max-width: 120px;
  }
  .page-size-values {
    /* Reserve the custom value so stepping cannot move the sheet's controls. */
    min-height: calc(var(--page-size-options, 6) * var(--page-size-row));
  }
  .page-size-dot {
    width: var(--s2);
    height: var(--s2);
  }
}
</style>
