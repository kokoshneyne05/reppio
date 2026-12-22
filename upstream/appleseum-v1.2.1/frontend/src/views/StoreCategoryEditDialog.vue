<script setup lang="ts">
import { computed, ref, useId, watch } from 'vue'
import { apiErrorItems } from '../api/errors.ts'
import { mergeAliases, sameStringList, sameStringSet } from '../api/storeDomain.ts'
import type { Bundle, Category, Product } from '../api/types.ts'
import { localizedText, sameLocalizedText, t } from '../i18n/index.ts'
import ConfirmDialog from '../components/ConfirmDialog.vue'
import Icon from '../components/Icon.vue'
import Modal from '../components/Modal.vue'
import StoreAliasEditor from '../components/StoreAliasEditor.vue'
import { useStoreAdminContext } from './storeAdminContext.ts'
import { buildLocalizedName, splitLocalizedName } from './storeAdminHelpers.ts'
import StoreAppPickerDialog from './StoreAppPickerDialog.vue'
import StoreCategoryBlockedDialog from './StoreCategoryBlockedDialog.vue'
import StoreMembersTabs from './StoreMembersTabs.vue'
import StoreProductPickerDialog from './StoreProductPickerDialog.vue'

const slugPattern = /^[a-z0-9-]+$/

const props = defineProps<{ category: Category | null }>()
const emit = defineEmits<{ close: [] }>()

const store = useStoreAdminContext()
const busy = computed(() => store.busy.value)
const attachedProducts = computed(() =>
  props.category ? (store.productsByCategoryId.value.get(props.category.id) ?? []) : [],
)
const attachedBundles = computed(() =>
  props.category ? (store.bundlesByCategoryId.value.get(props.category.id) ?? []) : [],
)

const formId = useId()
const slug = ref('')
const nameEn = ref('')
const nameRu = ref('')
const extraLangs = ref<Record<string, string>>({})
const aliases = ref<string[]>([])
const aliasDraft = ref('')
const selectedProducts = ref<string[]>([])
const selectedBundles = ref<string[]>([])
const productPickerOpen = ref(false)
const bundlePickerOpen = ref(false)
const deleteConfirmOpen = ref(false)
const blockedModal = ref<{ productIds: string[]; mode: 'delete' | 'detach' } | null>(null)

const isEdit = computed(() => props.category !== null)

watch(
  () => props.category,
  (next, prev) => {
    if (prev && !next) {
      if (!deleteConfirmOpen.value) emit('close')
      return
    }
    if (next) {
      slug.value = next.id
      const { en, ru, extra } = splitLocalizedName(next.name)
      nameEn.value = en
      nameRu.value = ru
      extraLangs.value = extra
      aliases.value = [...(next.aliases ?? [])]
      selectedProducts.value = (store.productsByCategoryId.value.get(next.id) ?? []).map(
        (p) => p.id,
      )
      selectedBundles.value = (store.bundlesByCategoryId.value.get(next.id) ?? []).map((b) => b.id)
    } else {
      slug.value = ''
      nameEn.value = ''
      nameRu.value = ''
      extraLangs.value = {}
      aliases.value = []
      selectedProducts.value = []
      selectedBundles.value = []
    }
    aliasDraft.value = ''
    blockedModal.value = null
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
  return store.bundles.value.filter((b) => !chosen.has(b.id) && !b.productId)
})

const normalizedSlug = computed(() => slug.value.trim().toLowerCase())
const slugValid = computed(() =>
  Boolean(normalizedSlug.value && slugPattern.test(normalizedSlug.value)),
)
const builtName = computed(() => buildLocalizedName(nameEn.value, nameRu.value, extraLangs.value))
const mergedAliases = computed(() => mergeAliases(aliases.value, aliasDraft.value))

const hasChanges = computed(() => {
  if (!props.category) return true
  const cat = props.category
  return (
    normalizedSlug.value !== cat.id ||
    !sameLocalizedText(builtName.value, cat.name) ||
    !sameStringList(mergedAliases.value, cat.aliases ?? []) ||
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
  Boolean(
    !busy.value &&
    slugValid.value &&
    (nameEn.value.trim() || nameRu.value.trim()) &&
    hasChanges.value,
  ),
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
    await store.saveCategory(
      {
        prevId: props.category?.id ?? '',
        id: normalizedSlug.value,
        name: builtName.value,
        aliases: [...mergedAliases.value],
        products: [...selectedProducts.value],
        bundles: [...selectedBundles.value],
      },
      {
        onError(err, code) {
          if (code === 'store_category_required_by_products') {
            blockedModal.value = { productIds: apiErrorItems(err), mode: 'detach' }
            return true
          }
        },
      },
    )
  ) {
    emit('close')
  }
}

async function confirmDelete() {
  if (!props.category || busy.value) return
  if (
    await store.deleteCategory(props.category.id, {
      onError(err, code) {
        if (code === 'store_category_required_by_products') {
          deleteConfirmOpen.value = false
          blockedModal.value = { productIds: apiErrorItems(err), mode: 'delete' }
          return true
        }
      },
    })
  ) {
    deleteConfirmOpen.value = false
    emit('close')
  }
}
</script>

<template>
  <Modal
    :title="
      category ? t.storeEditCategoryTitle(localizedText(category.name)) : t.storeCreateCategoryTitle
    "
    wide
    :dismissible="!busy"
    @close="$emit('close')"
  >
    <div class="store-admin-dialog">
      <div v-if="isEdit && category" class="store-admin-dialog-header">
        <span class="muted">
          {{ t.storeColUsage }}:
          {{ t.itemCount(selectedProducts.length + selectedBundles.length) }}
        </span>
        <button type="button" class="danger" :disabled="busy" @click="deleteConfirmOpen = true">
          <Icon name="trash" :size="18" />
          {{ t.storeDeleteCategory }}
        </button>
      </div>

      <section class="store-admin-meta-card">
        <div class="store-admin-names-grid">
          <div class="store-admin-field">
            <label :for="formId + '-name-ru'">{{ t.storeNameRuLabel }}</label>
            <input
              :id="formId + '-name-ru'"
              v-model="nameRu"
              type="text"
              :placeholder="t.storeCategoryNameRuPlaceholder"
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
              :placeholder="t.storeCategoryNameEnPlaceholder"
              :disabled="busy"
              @keydown.enter.prevent="submit"
            />
          </div>
        </div>

        <div class="store-admin-field">
          <label :for="formId + '-slug'">{{ t.storeCategoryIdLabel }}</label>
          <input
            :id="formId + '-slug'"
            v-model="slug"
            type="text"
            class="mono"
            :placeholder="t.storeCategoryIdPlaceholder"
            :disabled="busy"
            @keydown.enter.prevent="submit"
          />
          <span class="store-admin-field-hint" :class="{ invalid: slug.trim() && !slugValid }">
            {{ t.storeCategoryIdHint }}
          </span>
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
        :key="category?.id ?? 'new'"
        mode="category"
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
          {{ isEdit ? t.storeSave : t.storeCreateCategoryButton }}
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
      v-if="deleteConfirmOpen && category"
      :title="t.storeDeleteCategoriesConfirmTitle(1)"
      :action="t.storeDeleteCategory"
      tone="danger"
      icon="trash"
      :busy="busy"
      @close="deleteConfirmOpen = false"
      @confirm="confirmDelete"
    >
      <p>{{ t.storeDeleteCategoriesConfirmText }}</p>
      <p>
        <strong>{{ localizedText(category.name) || category.id }}</strong>
        (
        <code class="mono">{{ category.id }}</code>
        )
      </p>
    </ConfirmDialog>

    <StoreCategoryBlockedDialog
      v-if="blockedModal"
      :product-ids="blockedModal.productIds"
      :mode="blockedModal.mode"
      @close="blockedModal = null"
    />
  </Modal>
</template>

<style scoped>
.store-admin-field-hint {
  color: var(--muted);
}
.store-admin-field-hint.invalid {
  color: var(--danger);
}
</style>
