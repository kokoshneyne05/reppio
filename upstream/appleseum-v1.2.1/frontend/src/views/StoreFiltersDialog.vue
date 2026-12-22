<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import {
  matchesSearchDoc,
  prepareSearchDoc,
  prepareSearchQuery,
  type SearchDoc,
} from '../api/searchNorm.ts'
import { tagColorClass } from '../api/tagColors.ts'
import type { StoreFacets, TagColor } from '../api/types.ts'
import {
  emptyStoreFilters,
  maxFilterValues,
  type StoreFilters,
} from '../composables/storeFilterStorage.ts'
import { useClientPagination } from '../composables/useClientPagination.ts'
import { usePageSizing } from '../composables/usePageSizing.ts'
import { ISO_COUNTRY_MAP } from '../i18n/countries.ts'
import { formatCountry } from '../i18n/format.ts'
import { allLocalizedValues, language, languages, localizedText, t } from '../i18n/index.ts'
import DataTable from '../components/DataTable.vue'
import Icon from '../components/Icon.vue'
import Modal from '../components/Modal.vue'
import SegmentedControl from '../components/SegmentedControl.vue'
import StoreFilterChips from '../components/StoreFilterChips.vue'
import TableRow from '../components/TableRow.vue'
import type { TableColumn } from '../components/table.ts'

type FilterTab = keyof StoreFilters

interface FilterRowItem {
  value: string
  label: string
  color?: TagColor
  doc: SearchDoc
}

const chipPreviewLimit = 5

const props = defineProps<{
  facets: StoreFacets
  initialFilters: StoreFilters
}>()
const emit = defineEmits<{ close: []; apply: [filters: StoreFilters] }>()

const draft = ref<StoreFilters>({
  countries: [...props.initialFilters.countries],
  categories: [...props.initialFilters.categories],
  tags: [...props.initialFilters.tags],
})

const activeTab = ref<FilterTab>('countries')
const searchQuery = ref('')

const countryItems = computed<FilterRowItem[]>(() => {
  const locale = languages[language.value].locale
  const countOf = (code: string) => props.facets.countryCounts?.[code.trim().toLowerCase()] ?? 0
  const codes = [...props.facets.countries].sort((a, b) => {
    const diff = countOf(b) - countOf(a)
    if (diff !== 0) return diff
    return formatCountry(a).localeCompare(formatCountry(b), locale)
  })
  const items: FilterRowItem[] = codes.map((code) => {
    const label = formatCountry(code)
    const entry = ISO_COUNTRY_MAP.get(code.trim().toLowerCase())
    const searchTerms = [label, code]
    if (entry) {
      searchTerms.push(entry.ru, entry.en)
      if (entry.keywords) searchTerms.push(entry.keywords)
    }
    return { value: code, label, doc: prepareSearchDoc(searchTerms) }
  })
  if (props.facets.hasNoCountry) {
    items.push({
      value: 'none',
      label: t.value.storeFilterCountryOther,
      doc: prepareSearchDoc([t.value.storeFilterCountryOther]),
    })
  }
  return items
})

const categoryItems = computed<FilterRowItem[]>(() => {
  const locale = languages[language.value].locale
  return [...props.facets.categories]
    .sort(
      (a, b) =>
        localizedText(a.name).localeCompare(localizedText(b.name), locale) ||
        a.id.localeCompare(b.id),
    )
    .map((cat) => ({
      value: cat.id,
      label: localizedText(cat.name),
      doc: prepareSearchDoc([...allLocalizedValues(cat.name), cat.id]),
    }))
})

const tagItems = computed<FilterRowItem[]>(() => {
  const locale = languages[language.value].locale
  return [...props.facets.tags]
    .sort(
      (a, b) =>
        (b.weight ?? 0) - (a.weight ?? 0) ||
        localizedText(a.name).localeCompare(localizedText(b.name), locale) ||
        a.id.localeCompare(b.id),
    )
    .map((tag) => ({
      value: tag.id,
      label: localizedText(tag.name),
      color: tag.color,
      doc: prepareSearchDoc([...allLocalizedValues(tag.name), tag.id]),
    }))
})

const itemsByTab = computed<Record<FilterTab, FilterRowItem[]>>(() => ({
  countries: countryItems.value,
  categories: categoryItems.value,
  tags: tagItems.value,
}))

const availableTabs = computed<FilterTab[]>(() =>
  (['countries', 'categories', 'tags'] as const).filter((tab) => itemsByTab.value[tab].length > 0),
)

const hasAnyFacets = computed(() => availableTabs.value.length > 0)

watch(
  availableTabs,
  (tabs) => {
    if (tabs.length && !tabs.includes(activeTab.value)) {
      activeTab.value = tabs[0]!
    }
  },
  { immediate: true },
)

const tabLabels = computed<Record<FilterTab, string>>(() => ({
  countries: t.value.storeFilterCountries,
  categories: t.value.storeFilterCategories,
  tags: t.value.storeFilterTags,
}))

const tabOptions = computed(() =>
  availableTabs.value.map((tab) => ({
    value: tab,
    label: tabLabels.value[tab],
    count: draft.value[tab].length ? t.value.itemCount(draft.value[tab].length) : undefined,
  })),
)

const activeItems = computed(() => itemsByTab.value[activeTab.value] ?? [])

const filteredItems = computed(() => {
  const q = prepareSearchQuery(searchQuery.value)
  if (!q.norm) return q.hasInput ? [] : activeItems.value
  return activeItems.value.filter((item) => matchesSearchDoc(item.doc, q))
})

const { limit, choosePageSize } = usePageSizing(() => 'storeFilters')
const pager = useClientPagination(() => filteredItems.value, {
  pageSize: limit,
  choosePageSize,
})

watch(activeTab, () => {
  searchQuery.value = ''
  pager.pageIndex.value = 0
})

watch(searchQuery, () => {
  pager.pageIndex.value = 0
})

const columns = computed<TableColumn[]>(() => [
  {
    key: 'name',
    label:
      activeTab.value === 'countries'
        ? t.value.storeFilterCountry
        : tabLabels.value[activeTab.value],
    class: 'sflt-col-name',
    sortable: false,
  },
])

const activeSelectedSet = computed(() => new Set(draft.value[activeTab.value]))

function isSelected(value: string): boolean {
  return activeSelectedSet.value.has(value)
}

function toggleItem(value: string) {
  const group = activeTab.value
  const cur = draft.value[group]
  if (!cur.includes(value) && cur.length >= maxFilterValues) return
  draft.value = {
    ...draft.value,
    [group]: cur.includes(value) ? cur.filter((v) => v !== value) : [...cur, value],
  }
}

const allFilteredSelected = computed(
  () =>
    filteredItems.value.length > 0 &&
    activeSelectedSet.value.size === filteredItems.value.length &&
    filteredItems.value.every((item) => activeSelectedSet.value.has(item.value)),
)

const someFilteredSelected = computed(
  () => activeSelectedSet.value.size > 0 && !allFilteredSelected.value,
)

const unselectedVisibleCount = computed(
  () => filteredItems.value.filter((item) => !activeSelectedSet.value.has(item.value)).length,
)

function toggleAll() {
  const group = activeTab.value
  if (activeSelectedSet.value.size > 0) {
    draft.value = {
      ...draft.value,
      [group]: [],
    }
    return
  }
  const next: string[] = []
  for (const item of filteredItems.value) {
    if (next.length >= maxFilterValues) break
    next.push(item.value)
  }
  draft.value = { ...draft.value, [group]: next }
}

function removeDraftChip(group: FilterTab, value: string) {
  draft.value = {
    ...draft.value,
    [group]: draft.value[group].filter((v) => v !== value),
  }
}

const hasAnySelected = computed(
  () =>
    draft.value.countries.length > 0 ||
    draft.value.categories.length > 0 ||
    draft.value.tags.length > 0,
)

function resetDraft() {
  draft.value = emptyStoreFilters()
}

function apply() {
  emit('apply', {
    countries: [...draft.value.countries],
    categories: [...draft.value.categories],
    tags: [...draft.value.tags],
  })
}
</script>

<template>
  <Modal :title="t.storeFilters" @close="emit('close')">
    <div class="store-filters-dialog">
      <p v-if="!hasAnyFacets" class="muted store-filters-empty">{{ t.storeFilterEmpty }}</p>
      <template v-else>
        <SegmentedControl
          v-if="tabOptions.length > 1"
          v-model="activeTab"
          :label="t.storeFilters"
          :options="tabOptions"
          full
          wrap
        />

        <StoreFilterChips
          :filters="draft"
          :facets="facets"
          :preview-limit="chipPreviewLimit"
          compact
          @remove="removeDraftChip"
        />

        <label class="search store-filter-search">
          <Icon name="search" :size="18" />
          <input
            v-model="searchQuery"
            type="search"
            maxlength="200"
            :aria-label="t.searchPlaceholder"
            :placeholder="t.searchPlaceholder"
          />
        </label>

        <DataTable
          :columns="columns"
          dense
          scrollable
          :aria-label="tabLabels[activeTab]"
          :selection="{
            checked: allFilteredSelected,
            partial: someFilteredSelected,
            disabled:
              activeSelectedSet.size === 0 &&
              (!filteredItems.length || unselectedVisibleCount > maxFilterValues),
          }"
          :pagination="{ ...pager.pagination(false), pending: '' }"
          :empty="!filteredItems.length"
          :empty-text="t.emptySearch"
          @toggle-all="toggleAll"
          @page-size="pager.choosePageSize"
          @navigate="pager.navigate"
        >
          <TableRow
            v-for="item in pager.pagedItems.value"
            :key="item.value"
            selection
            selectable
            :selected="isSelected(item.value)"
            :disabled="!isSelected(item.value) && draft[activeTab].length >= maxFilterValues"
            :label="item.label"
            @toggle="toggleItem(item.value)"
          >
            <td class="app-cell sflt-col-name">
              <span
                v-if="activeTab === 'tags'"
                class="badge store-tag-badge"
                :class="tagColorClass(item.color)"
              >
                {{ item.label }}
              </span>
              <span v-else class="store-filter-row-label">{{ item.label }}</span>
            </td>
          </TableRow>
        </DataTable>

        <div class="modal-actions store-filters-actions">
          <button
            type="button"
            class="store-filter-reset-btn"
            :disabled="!hasAnySelected"
            @click="resetDraft"
          >
            {{ t.storeFilterReset }}
          </button>
          <button type="button" @click="emit('close')">{{ t.cancel }}</button>
          <button type="button" class="primary" @click="apply">{{ t.storeFilterApply }}</button>
        </div>
      </template>
    </div>
  </Modal>
</template>

<style>
@media (min-width: 601px) {
  .modal:has(.store-filters-dialog) {
    max-width: 540px;
  }
}
</style>

<style scoped>
.store-filters-dialog {
  display: flex;
  flex-direction: column;
  gap: var(--s3);
  min-width: 0;
}
.store-filters-empty {
  margin: 0;
}
.store-filter-search {
  width: 100%;
}
.store-filters-dialog :deep(th.sflt-col-name) {
  width: auto;
}
.store-filters-dialog :deep(td) {
  vertical-align: middle;
}
.store-filter-row-label {
  display: block;
  overflow-wrap: anywhere;
}
.store-filters-actions {
  margin-top: 0;
}
.store-filter-reset-btn {
  margin-right: auto;
}
@media (max-width: 600px) {
  .store-filters-dialog {
    gap: var(--s2);
  }
  .store-filters-dialog :deep(tbody tr) {
    grid-template-columns: 32px minmax(0, 1fr);
    column-gap: var(--s2);
    min-height: 44px;
    padding: var(--s2) var(--s3);
  }
  .store-filters-dialog :deep(td.sflt-col-name) {
    grid-column: 2;
    grid-row: 1;
  }
  .store-filters-dialog :deep(.pagination) {
    gap: var(--s2);
  }
  .store-filter-reset-btn {
    margin-right: 0;
  }
}
</style>
