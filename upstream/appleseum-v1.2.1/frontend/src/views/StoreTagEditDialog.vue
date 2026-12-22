<script setup lang="ts">
import { computed, ref, useId, watch } from 'vue'
import { mergeAliases, sameStringList, sameStringSet } from '../api/storeDomain.ts'
import { normalizeTagColor, storeTagColors, tagColorClass } from '../api/tagColors.ts'
import type { Bundle, Product, Tag, TagColor } from '../api/types.ts'
import { localizedText, sameLocalizedText, t } from '../i18n/index.ts'
import ConfirmDialog from '../components/ConfirmDialog.vue'
import Icon from '../components/Icon.vue'
import Modal from '../components/Modal.vue'
import StoreAliasEditor from '../components/StoreAliasEditor.vue'
import { useStoreAdminContext } from './storeAdminContext.ts'
import { buildLocalizedName, splitLocalizedName } from './storeAdminHelpers.ts'
import StoreAppPickerDialog from './StoreAppPickerDialog.vue'
import StoreMembersTabs from './StoreMembersTabs.vue'
import StoreProductPickerDialog from './StoreProductPickerDialog.vue'

const props = defineProps<{ tag: Tag | null }>()
const emit = defineEmits<{ close: [] }>()

const store = useStoreAdminContext()
const busy = computed(() => store.busy.value)
const attachedProducts = computed(() =>
  props.tag ? (store.productsByTagId.value.get(props.tag.id) ?? []) : [],
)
const attachedBundles = computed(() =>
  props.tag ? (store.bundlesByTagId.value.get(props.tag.id) ?? []) : [],
)

const formId = useId()
const nameEn = ref('')
const nameRu = ref('')
const extraLangs = ref<Record<string, string>>({})
const weight = ref<string | number>('0')
const selectedColor = ref<TagColor>('blue')
const aliases = ref<string[]>([])
const aliasDraft = ref('')
const selectedProducts = ref<string[]>([])
const selectedBundles = ref<string[]>([])
const productPickerOpen = ref(false)
const bundlePickerOpen = ref(false)
const deleteConfirmOpen = ref(false)

const isEdit = computed(() => props.tag !== null)

function parseWeight(raw: string | number): number {
  const num = typeof raw === 'number' ? raw : Number(raw)
  return Number.isFinite(num) ? Math.trunc(num) : 0
}

watch(
  () => props.tag,
  (next, prev) => {
    if (prev && !next) {
      if (!deleteConfirmOpen.value) emit('close')
      return
    }
    if (next) {
      const { en, ru, extra } = splitLocalizedName(next.name)
      nameEn.value = en
      nameRu.value = ru
      extraLangs.value = extra
      weight.value = String(next.weight ?? 0)
      selectedColor.value = normalizeTagColor(next.color)
      aliases.value = [...(next.aliases ?? [])]
      selectedProducts.value = (store.productsByTagId.value.get(next.id) ?? []).map((p) => p.id)
      selectedBundles.value = (store.bundlesByTagId.value.get(next.id) ?? []).map((b) => b.id)
    } else {
      nameEn.value = ''
      nameRu.value = ''
      extraLangs.value = {}
      weight.value = '0'
      selectedColor.value = 'blue'
      aliases.value = []
      selectedProducts.value = []
      selectedBundles.value = []
    }
    aliasDraft.value = ''
  },
  { immediate: true },
)

const resolvedProducts = computed(() =>
  selectedProducts.value
    .map((id) => store.productById.value.get(id))
    .filter((item): item is Product => Boolean(item)),
)

const resolvedBundles = computed(() =>
  selectedBundles.value
    .map((id) => store.bundleById.value.get(id))
    .filter((item): item is Bundle => Boolean(item)),
)

const productPickerCandidates = computed(() => {
  const chosen = new Set(selectedProducts.value)
  return store.products.value.filter((p) => !chosen.has(p.id))
})

const bundlePickerCandidates = computed(() => {
  const chosen = new Set(selectedBundles.value)
  return store.bundles.value.filter((b) => !chosen.has(b.id))
})

const builtName = computed(() => buildLocalizedName(nameEn.value, nameRu.value, extraLangs.value))
const previewLabel = computed(
  () => localizedText(builtName.value) || (props.tag ? localizedText(props.tag.name) : ''),
)
const mergedAliases = computed(() => mergeAliases(aliases.value, aliasDraft.value))

const hasChanges = computed(() => {
  if (!props.tag) return true
  const tag = props.tag
  return (
    !sameLocalizedText(builtName.value, tag.name) ||
    parseWeight(weight.value) !== (tag.weight ?? 0) ||
    selectedColor.value !== normalizeTagColor(tag.color) ||
    !sameStringList(mergedAliases.value, tag.aliases ?? []) ||
    !sameStringSet(
      selectedProducts.value,
      attachedProducts.value.map((p) => p.id),
    ) ||
    !sameStringSet(
      selectedBundles.value,
      attachedBundles.value.map((b) => b.id),
    )
  )
})

const canSave = computed(() =>
  Boolean(!busy.value && (nameEn.value.trim() || nameRu.value.trim()) && hasChanges.value),
)

function onPickedProducts(productIds: string[]) {
  productPickerOpen.value = false
  if (!productIds.length) return
  selectedProducts.value = [...new Set([...selectedProducts.value, ...productIds])]
}

function onPickedBundles(bundleIds: string[]) {
  bundlePickerOpen.value = false
  if (!bundleIds.length) return
  selectedBundles.value = [...new Set([...selectedBundles.value, ...bundleIds])]
}

function removeProductMembers(productIds: string[]) {
  const drop = new Set(productIds)
  selectedProducts.value = selectedProducts.value.filter((id) => !drop.has(id))
}

function removeBundleMembers(bundleIds: string[]) {
  const drop = new Set(bundleIds)
  selectedBundles.value = selectedBundles.value.filter((id) => !drop.has(id))
}

async function submit() {
  if (!canSave.value) return
  if (
    await store.saveTag({
      id: props.tag?.id ?? '',
      name: builtName.value,
      color: selectedColor.value,
      weight: parseWeight(weight.value),
      aliases: [...mergedAliases.value],
      products: [...selectedProducts.value],
      bundles: [...selectedBundles.value],
    })
  ) {
    emit('close')
  }
}

async function confirmDeleteTag() {
  if (!props.tag || busy.value) return
  if (await store.deleteTag(props.tag.id)) {
    deleteConfirmOpen.value = false
    emit('close')
  }
}
</script>

<template>
  <Modal
    :title="tag ? t.storeEditTagTitle(localizedText(tag.name)) : t.storeCreateTagTitle"
    wide
    :dismissible="!busy"
    @close="$emit('close')"
  >
    <div class="store-admin-dialog">
      <div v-if="isEdit && tag" class="store-admin-dialog-header">
        <div class="tag-head-preview">
          <span class="badge store-tag-badge" :class="tagColorClass(selectedColor)">
            {{ previewLabel || localizedText(tag.name) }}
          </span>
          <span class="muted">
            {{ t.storeColUsage }}:
            {{ t.itemCount(selectedProducts.length + selectedBundles.length) }}
          </span>
        </div>
        <button type="button" class="danger" :disabled="busy" @click="deleteConfirmOpen = true">
          <Icon name="trash" :size="18" />
          {{ t.storeDeleteTag }}
        </button>
      </div>

      <section class="store-admin-meta-card">
        <div class="tag-fields-grid">
          <div class="store-admin-field">
            <label :for="formId + '-name-ru'">{{ t.storeNameRuLabel }}</label>
            <input
              :id="formId + '-name-ru'"
              v-model="nameRu"
              type="text"
              :placeholder="t.storeTagNameRuPlaceholder"
              :disabled="busy"
              @keydown.enter.prevent="submit"
            />
          </div>
          <div class="store-admin-field">
            <label :for="formId + '-name-en'">{{ t.storeNameEnLabel }}</label>
            <input
              :id="formId + '-name-en'"
              v-model="nameEn"
              type="text"
              :placeholder="t.storeTagNameEnPlaceholder"
              :disabled="busy"
              @keydown.enter.prevent="submit"
            />
          </div>
          <div class="store-admin-field">
            <label :for="formId + '-weight'">{{ t.storeTagWeightLabel }}</label>
            <input
              :id="formId + '-weight'"
              v-model="weight"
              type="number"
              step="1"
              :disabled="busy"
              @keydown.enter.prevent="submit"
            />
          </div>
        </div>

        <div class="store-admin-field">
          <span :id="formId + '-color-label'" class="store-admin-field-label">
            {{ t.storeTagColorLabel }}
          </span>
          <div class="color-swatches" role="radiogroup" :aria-labelledby="formId + '-color-label'">
            <button
              v-for="color in storeTagColors"
              :key="color"
              type="button"
              role="radio"
              class="color-swatch"
              :class="[tagColorClass(color), { active: selectedColor === color }]"
              :aria-checked="selectedColor === color"
              :aria-label="t.storeTagColorNames[color]"
              :title="t.storeTagColorNames[color]"
              :disabled="busy"
              @click="selectedColor = color"
            >
              <Icon v-if="selectedColor === color" name="check" :size="16" />
            </button>
          </div>
        </div>

        <StoreAliasEditor
          v-model:aliases="aliases"
          v-model:draft="aliasDraft"
          :label="t.storeAliasesSection"
          :placeholder="t.storeAliasAddPlaceholder"
          :button-label="t.storeAliasAddButton"
          :disabled="busy"
        />
      </section>

      <StoreMembersTabs
        :key="tag?.id ?? 'new'"
        mode="tag"
        :attached-products="resolvedProducts"
        :attached-bundles="resolvedBundles"
        :add-product-disabled="!productPickerCandidates.length"
        :add-bundle-disabled="!bundlePickerCandidates.length"
        :busy="busy"
        @add-products="productPickerOpen = true"
        @remove-products="removeProductMembers"
        @add-bundles="bundlePickerOpen = true"
        @remove-bundles="removeBundleMembers"
      />

      <div class="modal-actions store-admin-dialog-actions">
        <button type="button" :disabled="busy" @click="$emit('close')">
          {{ t.cancel }}
        </button>
        <button type="button" class="primary" :disabled="!canSave" @click="submit">
          <Icon :name="isEdit ? 'check' : 'plus'" :size="18" />
          {{ isEdit ? t.storeSave : t.storeCreateTagButton }}
        </button>
      </div>
    </div>

    <StoreProductPickerDialog
      v-if="productPickerOpen"
      :products="productPickerCandidates"
      :busy="busy"
      @close="productPickerOpen = false"
      @confirm="onPickedProducts"
    />

    <StoreAppPickerDialog
      v-if="bundlePickerOpen"
      :bundles="bundlePickerCandidates"
      :busy="busy"
      @close="bundlePickerOpen = false"
      @confirm="onPickedBundles"
    />

    <ConfirmDialog
      v-if="deleteConfirmOpen && tag"
      :title="t.storeDeleteTagsConfirmTitle(1)"
      :action="t.storeDeleteTag"
      tone="danger"
      icon="trash"
      :busy="busy"
      @close="deleteConfirmOpen = false"
      @confirm="confirmDeleteTag"
    >
      <p>{{ t.storeDeleteTagsConfirmText }}</p>
      <p>
        <strong>{{ localizedText(tag.name) || tag.id }}</strong>
      </p>
    </ConfirmDialog>
  </Modal>
</template>

<style scoped>
.tag-head-preview {
  display: flex;
  align-items: center;
  gap: var(--s2);
  flex-wrap: wrap;
}
.tag-fields-grid {
  display: grid;
  grid-template-columns: minmax(0, 1fr) minmax(0, 1fr) 110px;
  align-items: end;
  gap: var(--s3);
}
.color-swatches {
  display: flex;
  flex-wrap: wrap;
  gap: var(--s2);
}
.color-swatch {
  --swatch-color: var(--tag-blue);
  width: 30px;
  min-width: 30px;
  height: 30px;
  min-height: 30px;
  padding: 0;
  border-radius: 50%;
  border: 2px solid transparent;
  background: var(--swatch-color);
  color: var(--on-primary);
  display: grid;
  place-items: center;
}
.color-swatch:not(:disabled):hover {
  background: var(--swatch-color);
  filter: brightness(0.92);
}
.color-swatch.active {
  border-color: var(--surface);
  box-shadow: 0 0 0 2px var(--text);
}
.color-swatch.tag-blue {
  --swatch-color: var(--tag-blue);
}
.color-swatch.tag-purple {
  --swatch-color: var(--tag-purple);
}
.color-swatch.tag-green {
  --swatch-color: var(--tag-green);
}
.color-swatch.tag-amber {
  --swatch-color: var(--tag-amber);
}
.color-swatch.tag-red {
  --swatch-color: var(--tag-red);
}
.color-swatch.tag-gray {
  --swatch-color: var(--tag-gray);
}
@media (max-width: 600px) {
  .tag-fields-grid {
    grid-template-columns: minmax(0, 1fr);
  }
}
</style>
