<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import type { StoreAppVersions, StoreTag } from '../api/types.ts'
import { adminDraftStoreId } from '../composables/storeSourceStorage.ts'
import { useClientPagination } from '../composables/useClientPagination.ts'
import { usePageSizing } from '../composables/usePageSizing.ts'
import { useStoreVersions } from '../composables/useStoreVersions.ts'
import { bytes, decimal, formatCountry, formatVersionBuild, purchaseDate } from '../i18n/format.ts'
import { allLocalizedValues, localizedText, t } from '../i18n/index.ts'
import AppArtwork from '../components/AppArtwork.vue'
import DataTable from '../components/DataTable.vue'
import DetailsListModal, { type DetailsListItem } from '../components/DetailsListModal.vue'
import Icon from '../components/Icon.vue'
import MessageContent from '../components/MessageContent.vue'
import Modal from '../components/Modal.vue'
import ModalAppHeader from '../components/ModalAppHeader.vue'
import StoreTagList from '../components/StoreTagList.vue'
import TableRow from '../components/TableRow.vue'
import type { TableColumn } from '../components/table.ts'

const props = defineProps<{
  storeId: string
  itemId: string
  name?: string
  icon?: string
}>()
const emit = defineEmits<{ close: [] }>()

const { limit, choosePageSize } = usePageSizing(() => 'storeDetailsVersions')
const {
  loading,
  errorCode: loadError,
  compatibilityTitles,
  decorate,
  fetchVersions,
} = useStoreVersions()

const app = ref<StoreAppVersions | null>(null)

const versions = computed(() => decorate(app.value?.versions))

const isProduct = computed(() => Boolean(app.value?.productId))

const metaItemCount = computed(() => {
  const a = app.value
  if (!a) return 0
  let count = 1 // source
  if (!isProduct.value) {
    count += 2 // bundleId + developer
    if (a.appId) count += 1
  }
  if (a.country) count += 1
  if (a.categories.length) count += 1
  if (a.tags.length) count += 1
  if ((a.downloads ?? 0) > 0) count += 1
  return count
})

const metaColumns = computed(() => {
  const n = metaItemCount.value
  if (n <= 4) return Math.max(1, n)
  if (n <= 6) return 3
  return 4
})

const metaPreviewLimit = 2

const visibleCategories = computed(() => (app.value?.categories ?? []).slice(0, metaPreviewLimit))
const extraCategoriesCount = computed(() =>
  Math.max(0, (app.value?.categories.length ?? 0) - metaPreviewLimit),
)
const listModal = ref<{ title: string; items: DetailsListItem[]; asTags: boolean } | null>(null)

function openCategoriesModal() {
  if (!app.value) return
  listModal.value = {
    title: t.value.detailsCategories,
    asTags: false,
    items: app.value.categories.map((cat) => ({
      id: cat.id,
      label: localizedText(cat.name),
      searchTerms: [...allLocalizedValues(cat.name), cat.id],
    })),
  }
}

function openTagsModal(tags: readonly StoreTag[]) {
  listModal.value = {
    title: t.value.detailsTags,
    asTags: true,
    items: tags.map((tag) => ({
      id: tag.id,
      label: localizedText(tag.name),
      color: tag.color,
      searchTerms: [...allLocalizedValues(tag.name), tag.id],
    })),
  }
}

const pager = useClientPagination(() => versions.value, {
  pageSize: limit,
  choosePageSize,
})

const columns = computed<TableColumn[]>(() => [
  { key: 'version', label: t.value.version, class: 'sdet-col-version', sortable: false },
  { key: 'minimumOs', label: t.value.minimumOs, class: 'sdet-col-os', sortable: false },
  { key: 'size', label: t.value.size, class: 'sdet-col-size', sortable: false },
])

async function loadDetails() {
  app.value = null
  const appsResult = await fetchVersions(props.storeId, [props.itemId])
  if (!appsResult) return
  const item =
    appsResult.find((entry) => entry.id === props.itemId || entry.bundleId === props.itemId) ??
    appsResult[0]
  if (!item) {
    loadError.value = 'not_found'
    return
  }
  app.value = item
}

watch(
  () => [props.storeId, props.itemId],
  () => {
    listModal.value = null
    pager.pageIndex.value = 0
    void loadDetails()
  },
  { immediate: true },
)
</script>

<template>
  <Modal wide :title="t.appDetails" @close="emit('close')">
    <p v-if="loading && !app" class="muted" role="status">{{ t.detailsLoading }}</p>
    <MessageContent v-else-if="loadError" :code="loadError" @close="emit('close')" />
    <div v-else-if="app" class="store-app-details" :aria-busy="loading">
      <ModalAppHeader :name="app.name || name || app.bundleId" :icon="app.icon || icon" />
      <dl class="store-details-meta-grid" :style="{ '--meta-cols': metaColumns }">
        <template v-if="!isProduct">
          <div class="store-details-meta-item">
            <dt>{{ t.detailsBundleId }}</dt>
            <dd class="mono">{{ app.bundleId }}</dd>
          </div>
          <div class="store-details-meta-item">
            <dt>{{ t.detailsDeveloper }}</dt>
            <dd>
              <a
                v-if="app.developerUrl"
                class="details-meta-link"
                :href="app.developerUrl"
                target="_blank"
                rel="noopener noreferrer"
              >
                {{ app.artistName || app.developerUrl }}
              </a>
              <template v-else>{{ app.artistName || t.noValue }}</template>
            </dd>
          </div>
          <div v-if="app.appId" class="store-details-meta-item">
            <dt>{{ t.detailsAppId }}</dt>
            <dd class="mono tabular">{{ app.appId }}</dd>
          </div>
        </template>
        <div class="store-details-meta-item">
          <dt>{{ t.detailsSource }}</dt>
          <dd :title="storeId">
            <span class="store-details-source-main">{{ t.detailsSourceStore }}</span>
            <span class="store-details-source-sub">
              {{ storeId === adminDraftStoreId ? t.storeDraftSource : storeId }}
            </span>
          </dd>
        </div>
        <div v-if="app.country" class="store-details-meta-item">
          <dt>{{ t.detailsCountry }}</dt>
          <dd>{{ formatCountry(app.country) }}</dd>
        </div>
        <div v-if="app.categories.length" class="store-details-meta-item">
          <dt>{{ t.detailsCategories }}</dt>
          <dd>
            <span>{{ visibleCategories.map((c) => localizedText(c.name)).join(', ') }}</span>
            <template v-if="extraCategoriesCount > 0">
              {{ ' ' }}
              <button type="button" class="details-more-link" @click="openCategoriesModal">
                {{ t.andMore(extraCategoriesCount) }}
              </button>
            </template>
          </dd>
        </div>
        <div v-if="app.tags.length" class="store-details-meta-item">
          <dt>{{ t.detailsTags }}</dt>
          <dd>
            <StoreTagList
              :tags="app.tags"
              :limit="metaPreviewLimit"
              @more="openTagsModal(app.tags)"
            />
          </dd>
        </div>
        <div v-if="(app.downloads ?? 0) > 0" class="store-details-meta-item">
          <dt>{{ t.detailsDownloads }}</dt>
          <dd class="tabular">{{ t.detailsDownloadsValue(decimal(app.downloads!)) }}</dd>
        </div>
      </dl>

      <section class="store-details-versions" :aria-label="t.detailsIndexVersions">
        <h3 class="store-details-heading">{{ t.detailsIndexVersions }}</h3>
        <DataTable
          :columns="columns"
          class="store-details-table"
          :aria-label="t.detailsIndexVersions"
          :empty="!versions.length"
          :empty-text="t.noValue"
          scrollable
          :pagination="{ ...pager.pagination(loading), pending: '' }"
          @page-size="pager.choosePageSize"
          @navigate="pager.navigate"
        >
          <TableRow
            v-for="ver in pager.pagedItems.value"
            :key="ver.bundleId + ':' + ver.cdHash"
            :label="ver.version"
          >
            <td class="app-cell sdet-col-version">
              <div class="store-details-version-wrap">
                <AppArtwork v-if="isProduct" :src="ver.icon" class="app-icon-mini ver-icon" />
                <div class="store-details-version-copy">
                  <div class="store-details-version-title">
                    <strong>
                      {{
                        ver.releasedAt
                          ? purchaseDate(ver.releasedAt)
                          : formatVersionBuild(ver.version, ver.build)
                      }}
                    </strong>
                    <span v-if="ver.latest" class="badge latest-badge">{{ t.latestRelease }}</span>
                    <span v-if="ver.inLibrary" class="badge downloaded-badge">
                      <Icon name="download" :size="14" />
                      {{ t.downloaded }}
                    </span>
                    <StoreTagList
                      v-if="isProduct && (ver.tags?.length ?? 0) > 0"
                      :tags="ver.tags"
                      :limit="metaPreviewLimit"
                      @more="openTagsModal(ver.tags ?? [])"
                    />
                  </div>
                  <div v-if="isProduct || ver.releasedAt" class="store-details-ver-bundle app-meta">
                    <span v-if="isProduct" class="store-details-sep-item">
                      {{ ver.bundleName || ver.bundleId }}
                    </span>
                    <span v-if="ver.releasedAt" class="store-details-sep-item tabular">
                      {{ formatVersionBuild(ver.version, ver.build) }}
                    </span>
                    <span
                      v-if="
                        isProduct &&
                        ver.bundleName &&
                        ver.bundleId &&
                        ver.bundleName !== ver.bundleId
                      "
                      class="store-details-sep-item mono"
                    >
                      {{ ver.bundleId }}
                    </span>
                    <span
                      v-if="isProduct && (ver.developerName || ver.developerUrl)"
                      class="store-details-sep-item"
                    >
                      <a
                        v-if="ver.developerUrl"
                        class="details-meta-link"
                        :href="ver.developerUrl"
                        target="_blank"
                        rel="noopener noreferrer"
                      >
                        {{ ver.developerName || ver.developerUrl }}
                      </a>
                      <template v-else>{{ ver.developerName }}</template>
                    </span>
                  </div>
                  <div class="store-details-mobile-facts app-meta">
                    <span v-if="ver.minimumOs" class="store-details-mobile-os">
                      <span class="store-details-mobile-os-label">{{ t.minimumOs }}:</span>
                      <span
                        class="store-details-os"
                        :class="'os-' + ver.compatibility"
                        :title="compatibilityTitles[ver.compatibility]"
                      >
                        {{ ver.minimumOs }}+
                        <Icon
                          v-if="ver.compatibility !== 'unknown'"
                          :name="ver.compatibility === 'compatible' ? 'check' : 'close'"
                          :size="14"
                        />
                      </span>
                    </span>
                    <span class="store-details-mobile-size tabular">
                      {{ ver.size > 0 ? bytes(ver.size) : t.noValue }}
                    </span>
                  </div>
                </div>
              </div>
            </td>
            <td class="detail-cell sdet-col-os">
              <span
                class="store-details-os"
                :class="'os-' + ver.compatibility"
                :title="compatibilityTitles[ver.compatibility]"
              >
                {{ ver.minimumOs ? ver.minimumOs + '+' : t.noValue }}
                <Icon
                  v-if="ver.compatibility !== 'unknown'"
                  :name="ver.compatibility === 'compatible' ? 'check' : 'close'"
                  :size="14"
                />
              </span>
            </td>
            <td class="detail-cell sdet-col-size">
              {{ ver.size > 0 ? bytes(ver.size) : t.noValue }}
            </td>
          </TableRow>
        </DataTable>
      </section>
    </div>
    <DetailsListModal
      v-if="listModal"
      :title="listModal.title"
      :items="listModal.items"
      :as-tags="listModal.asTags"
      @close="listModal = null"
    />
  </Modal>
</template>

<style scoped>
.store-app-details {
  display: flex;
  flex-direction: column;
  gap: var(--s4);
  font-size: var(--sm);
}
.store-details-meta-grid {
  display: grid;
  grid-template-columns: repeat(var(--meta-cols, 3), minmax(0, 1fr));
  align-items: start;
  gap: var(--s3) var(--s4);
  margin: 0;
  padding: var(--s3) var(--s4);
  background: var(--soft);
  border: 1px solid var(--subtle-line);
  border-radius: var(--r2);
}
.store-details-meta-item {
  min-width: 0;
}
.store-details-meta-item dt {
  font-size: var(--xs);
  color: var(--muted);
  white-space: nowrap;
}
.store-details-meta-item dd {
  margin: 2px 0 0;
  font-size: var(--sm);
  font-weight: var(--medium);
  user-select: text;
  overflow-wrap: anywhere;
}
.store-details-source-main {
  display: block;
}
.store-details-source-sub {
  display: block;
  margin-top: 2px;
  font-size: var(--xs);
  font-weight: var(--normal);
  color: var(--muted);
}
.store-details-versions {
  display: grid;
  gap: var(--s2);
  min-width: 0;
}
.store-details-heading {
  margin: 0;
  font-size: var(--sm);
  color: var(--muted);
  font-weight: var(--medium);
}
.store-details-version-wrap {
  display: flex;
  align-items: flex-start;
  gap: var(--s2);
  min-width: 0;
}
.ver-icon {
  margin-top: 1px;
}
.store-details-version-copy {
  display: grid;
  flex: 1;
  gap: 2px;
  min-width: 0;
}
.store-details-version-title {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: var(--s1) var(--s2);
}
.store-details-version-title strong {
  display: inline;
  -webkit-line-clamp: unset;
  overflow: visible;
  font-variant-numeric: tabular-nums;
  overflow-wrap: anywhere;
}
.store-details-version-title .badge {
  white-space: nowrap;
  flex-shrink: 0;
}
.store-details-version-title .details-more-link {
  font-size: var(--xs);
}
.store-details-ver-bundle {
  display: flex;
  flex-wrap: wrap;
  align-items: baseline;
  column-gap: 0.35em;
  row-gap: 2px;
  overflow-wrap: anywhere;
}
.store-details-sep-item:not(:last-child)::after {
  content: ';';
}
.store-details-os {
  display: inline-flex;
  align-items: center;
  gap: var(--s1);
  white-space: nowrap;
}
.store-details-mobile-facts {
  display: none;
}
.store-details-mobile-os {
  display: inline-flex;
  align-items: center;
  gap: var(--s1);
}
.store-details-mobile-os-label {
  color: var(--muted);
}
.store-details-mobile-size {
  white-space: nowrap;
}
.store-details-mobile-os + .store-details-mobile-size {
  margin-left: auto;
}
.os-compatible {
  color: var(--success);
}
.os-incompatible {
  color: var(--danger);
}
.store-details-versions :deep(.table-wrap) {
  overflow-x: auto;
}
.store-details-versions :deep(table.store-details-table) {
  min-width: 440px;
}
.store-details-versions :deep(th.sdet-col-version) {
  width: auto;
}
.store-details-versions :deep(th.sdet-col-os) {
  width: 128px;
  white-space: nowrap;
}
.store-details-versions :deep(th.sdet-col-size) {
  width: 96px;
  white-space: nowrap;
}
.store-details-versions :deep(td.sdet-col-os),
.store-details-versions :deep(td.sdet-col-size) {
  white-space: nowrap;
}
@media (max-width: 820px) {
  .store-details-meta-grid {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }
}
@media (max-width: 600px) {
  .store-details-meta-grid {
    grid-template-columns: minmax(0, 1fr);
    gap: var(--s2);
  }
  .store-details-meta-item dt {
    white-space: normal;
  }
  .store-details-versions :deep(.table-wrap) {
    overflow-x: hidden;
  }
  .store-details-versions :deep(table.store-details-table) {
    min-width: 0;
  }
  .store-details-versions :deep(tbody tr) {
    grid-template-columns: minmax(0, 1fr);
    padding: var(--s3);
  }
  .store-details-versions :deep(td.sdet-col-version) {
    grid-column: 1 / -1;
  }
  .store-details-versions :deep(.sdet-col-os),
  .store-details-versions :deep(.sdet-col-size) {
    display: none;
  }
  .store-details-mobile-facts {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--s1) var(--s2);
    margin-top: var(--s1);
  }
}
</style>
