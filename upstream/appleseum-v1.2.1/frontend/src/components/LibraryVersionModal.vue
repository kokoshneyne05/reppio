<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import type { LibraryVersion } from '../api/types.ts'
import { t } from '../i18n/index.ts'
import LibraryVersionTable from './LibraryVersionTable.vue'
import Modal from './Modal.vue'
import ModalAppHeader from './ModalAppHeader.vue'

const props = defineProps<{
  appName?: string
  appIcon?: string
  versions: LibraryVersion[]
  mode: 'single' | 'multi'
  selected: string[]
  isProduct?: boolean
  requireManage?: boolean
  busy?: boolean
}>()

const emit = defineEmits<{
  select: [id: string]
  confirm: [ids: string[]]
  close: []
}>()

const picked = ref(new Set<string>(props.selected))
watch(
  () => props.selected,
  (next) => {
    picked.value = new Set(next)
  },
)

const modalTitle = computed(() =>
  props.mode === 'multi' ? t.value.chooseVersions : t.value.chooseVersion,
)

function chooseSingle(v: LibraryVersion) {
  emit('select', v.id)
}

function toggleMulti(v: LibraryVersion) {
  const next = new Set(picked.value)
  if (!next.delete(v.id)) next.add(v.id)
  picked.value = next
}

const orderedSelected = computed(() =>
  props.versions
    .filter((v) => !(props.requireManage && !v.canManage) && picked.value.has(v.id))
    .map((v) => v.id),
)
</script>

<template>
  <Modal :title="modalTitle" :dismissible="!busy" @close="emit('close')">
    <div class="library-version-picker">
      <ModalAppHeader v-if="appName" :name="appName" :icon="appIcon" />
      <p v-if="isProduct" class="muted mimicry-note mimicry-note-tight">
        {{ t.storeProductMimicryNote }}
      </p>
      <LibraryVersionTable
        :versions="versions"
        :mode="mode"
        :selected="mode === 'single' ? selected : orderedSelected"
        :is-product="isProduct"
        :require-manage="requireManage"
        :busy="busy"
        @toggle="mode === 'single' ? chooseSingle($event) : toggleMulti($event)"
      />
      <div v-if="mode === 'multi'" class="modal-actions">
        <button type="button" :disabled="busy" @click="emit('close')">{{ t.cancel }}</button>
        <button
          type="button"
          class="primary"
          :disabled="busy"
          @click="emit('confirm', orderedSelected)"
        >
          {{ t.done }}
        </button>
      </div>
    </div>
  </Modal>
</template>

<style scoped>
.library-version-picker {
  display: grid;
  gap: var(--s3);
}
.mimicry-note-tight {
  margin-top: calc(-1 * var(--s1));
}
.modal-actions {
  margin-top: var(--s1);
}
@media (max-width: 600px) {
  .modal-actions {
    margin-top: 0;
  }
}
</style>
