<script setup lang="ts">
import Icon from './Icon.vue'

const doubleTapMs = 350
const doubleTapDistancePx = 24

const props = defineProps<{
  selection?: boolean
  selectable?: boolean
  activatable?: boolean
  selected?: boolean
  disabled?: boolean
  label?: string
}>()
const emit = defineEmits<{ toggle: []; activate: [] }>()

let lastTapAt = 0
let lastTapX = 0
let lastTapY = 0

function onRowClick(event: MouseEvent) {
  if (props.disabled) return
  if ((event.target as Element | null)?.closest('button, a, input, label')) return
  if (props.selectable) emit('toggle')
  if (!props.activatable) return
  const now = performance.now()
  if (
    now - lastTapAt <= doubleTapMs &&
    Math.hypot(event.clientX - lastTapX, event.clientY - lastTapY) <= doubleTapDistancePx
  ) {
    lastTapAt = 0
    window.getSelection()?.removeAllRanges()
    emit('activate')
    return
  }
  lastTapAt = now
  lastTapX = event.clientX
  lastTapY = event.clientY
}
</script>

<template>
  <tr :class="{ selected, selectable: selectable || activatable }" @click="onRowClick">
    <td v-if="selection" class="check-col">
      <button
        v-if="selectable"
        class="checkbox"
        role="checkbox"
        :aria-label="label"
        :aria-checked="!!selected"
        :class="{ checked: selected }"
        :disabled="disabled"
        @click.stop="$emit('toggle')"
      >
        <Icon v-if="selected" name="check" :size="14" />
      </button>
    </td>
    <slot />
  </tr>
</template>
