<script setup lang="ts">
import { computed } from 'vue'
import { storeIconUrl } from '../api/storeAdmin.ts'
import Icon from './Icon.vue'

const props = withDefaults(
  defineProps<{
    owner?: string
    repo?: string
    icon?: string
    src?: string
    size?: 'xs' | 'sm' | 'md' | 'lg'
  }>(),
  {
    owner: '',
    repo: '',
    icon: '',
    src: '',
    size: 'md',
  },
)

const resolvedSrc = computed(() => {
  if (props.src) return props.src
  if (props.icon && props.owner && props.repo)
    return storeIconUrl(props.owner, props.repo, props.icon)
  return ''
})

const px = computed(() =>
  props.size === 'xs' ? 22 : props.size === 'sm' ? 32 : props.size === 'lg' ? 48 : 40,
)
const iconPx = computed(() =>
  props.size === 'xs' ? 12 : props.size === 'sm' ? 16 : props.size === 'lg' ? 24 : 20,
)
</script>

<template>
  <img
    v-if="resolvedSrc"
    :src="resolvedSrc"
    alt=""
    :width="px"
    :height="px"
    class="entity-icon"
    :class="`entity-icon-${size}`"
  />
  <div v-else class="entity-icon-placeholder" :class="`entity-icon-${size}`">
    <Icon name="app" :size="iconPx" />
  </div>
</template>

<style scoped>
.entity-icon,
.entity-icon-placeholder {
  border-radius: var(--r2);
  flex-shrink: 0;
}
.entity-icon {
  object-fit: cover;
}
.entity-icon-placeholder {
  background: var(--soft);
  color: var(--muted);
  display: grid;
  place-items: center;
}
.entity-icon-xs {
  width: 22px;
  height: 22px;
  border-radius: var(--r1);
}
.entity-icon-sm {
  width: 32px;
  height: 32px;
  border-radius: var(--r1);
}
.entity-icon-md {
  width: 40px;
  height: 40px;
}
.entity-icon-lg {
  width: 48px;
  height: 48px;
}
</style>
