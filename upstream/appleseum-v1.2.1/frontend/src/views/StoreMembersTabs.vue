<script setup lang="ts">
import { computed, ref } from 'vue'
import type { Bundle, Product } from '../api/types.ts'
import { t } from '../i18n/index.ts'
import SegmentedControl from '../components/SegmentedControl.vue'
import StoreMemberBundlesTable from './StoreMemberBundlesTable.vue'
import StoreMemberProductsTable from './StoreMemberProductsTable.vue'
import './storeAdmin.css'

const props = defineProps<{
  mode: 'category' | 'tag'
  attachedProducts: Product[]
  attachedBundles: Bundle[]
  addProductDisabled?: boolean
  addBundleDisabled?: boolean
  busy: boolean
}>()

const emit = defineEmits<{
  addProducts: []
  removeProducts: [ids: string[]]
  addBundles: []
  removeBundles: [ids: string[]]
}>()

const tab = ref<'products' | 'bundles'>(
  props.attachedProducts.length === 0 && props.attachedBundles.length > 0 ? 'bundles' : 'products',
)

const tabOptions = computed(() => [
  {
    value: 'products' as const,
    label: t.value.storeColProducts,
    count: t.value.itemCount(props.attachedProducts.length),
  },
  {
    value: 'bundles' as const,
    label: t.value.storeColBundles,
    count: t.value.itemCount(props.attachedBundles.length),
  },
])

const noProductsText = computed(() =>
  props.mode === 'category'
    ? t.value.storeCategoryNoProductMembers
    : t.value.storeTagNoProductMembers,
)
const noBundlesText = computed(() =>
  props.mode === 'category'
    ? t.value.storeCategoryNoBundleMembers
    : t.value.storeTagNoBundleMembers,
)
</script>

<template>
  <section class="members-section">
    <SegmentedControl
      v-model="tab"
      :label="t.storeColUsage"
      :options="tabOptions"
      wrap
      :disabled="busy"
    />

    <StoreMemberProductsTable
      v-if="tab === 'products'"
      :products="attachedProducts"
      :empty-text="noProductsText"
      :add-label="t.storePickProductsButton"
      :add-disabled="addProductDisabled"
      :busy="busy"
      @add="emit('addProducts')"
      @remove="emit('removeProducts', $event)"
    />

    <StoreMemberBundlesTable
      v-else
      :bundles="attachedBundles"
      show-product
      :empty-text="noBundlesText"
      :add-label="t.storePickAppsButton"
      :add-disabled="addBundleDisabled"
      :busy="busy"
      @add="emit('addBundles')"
      @remove="emit('removeBundles', $event)"
    />
  </section>
</template>
