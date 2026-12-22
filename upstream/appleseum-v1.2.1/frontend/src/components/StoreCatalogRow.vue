<script setup lang="ts">
import { computed } from 'vue'
import type { StoreCatalogItem } from '../api/types.ts'
import { bytes, formatVersion, purchaseDate } from '../i18n/format.ts'
import { t } from '../i18n/index.ts'
import AppCell from './AppCell.vue'
import Icon from './Icon.vue'
import StoreTagList from './StoreTagList.vue'
import TableRow from './TableRow.vue'

const props = defineProps<{
  row: StoreCatalogItem
  marked: boolean
  busy: boolean
  showPublished?: boolean
}>()
defineEmits<{ toggle: []; activate: [] }>()

const version = computed(() => formatVersion(props.row.version, props.row.minimumOs, ''))
const moreVersions = computed(() =>
  props.row.versionCount > 1 ? t.value.andMore(props.row.versionCount - 1) : '',
)
const releaseDate = computed(() => (props.row.releasedAt ? purchaseDate(props.row.releasedAt) : ''))
const publishedDate = computed(() =>
  props.row.publishedAt ? purchaseDate(props.row.publishedAt) : '',
)
</script>

<template>
  <TableRow
    selection
    selectable
    activatable
    :selected="marked"
    :disabled="busy"
    :label="row.name"
    @toggle="$emit('toggle')"
    @activate="$emit('activate')"
  >
    <AppCell :app="row">
      <StoreTagList
        v-if="(row.tags?.length ?? 0) || row.inLibrary"
        :tags="row.tags"
        class="row-tag-list"
      >
        <template #after>
          <span
            v-if="row.inLibrary"
            class="badge downloaded-badge"
            :title="t.downloaded"
            :aria-label="t.downloaded"
          >
            <Icon name="download" :size="14" />
            {{ t.downloaded }}
          </span>
        </template>
      </StoreTagList>
      <div class="store-mobile-details">
        <div class="version-stack">
          <div class="version-main">
            <span class="version-primary">{{ releaseDate || version || t.noValue }}</span>
            <span v-if="moreVersions" class="version-more">{{ moreVersions }}</span>
          </div>
          <div v-if="releaseDate && version" class="version-sub">{{ version }}</div>
        </div>
        <span class="store-mobile-size">{{ row.size > 0 ? bytes(row.size) : t.noValue }}</span>
      </div>
      <div v-if="showPublished" class="store-mobile-published">
        {{ t.storePublished }}: {{ publishedDate || t.noValue }}
      </div>
    </AppCell>
    <td class="detail-cell version-cell">
      <div class="version-stack">
        <div class="version-main">
          <span class="version-primary">{{ releaseDate || version || t.noValue }}</span>
          <span v-if="moreVersions" class="version-more">{{ moreVersions }}</span>
        </div>
        <div v-if="releaseDate && version" class="version-sub">{{ version }}</div>
      </div>
    </td>
    <td class="detail-cell size-cell">
      {{ row.size > 0 ? bytes(row.size) : t.noValue }}
    </td>
    <td v-if="showPublished" class="detail-cell published-cell">
      {{ publishedDate || t.noValue }}
    </td>
  </TableRow>
</template>

<style scoped>
.row-tag-list {
  margin-top: var(--s1);
}
.version-stack {
  display: grid;
  gap: 2px;
}
.version-main {
  display: flex;
  flex-wrap: wrap;
  align-items: baseline;
  column-gap: var(--s1);
  overflow-wrap: anywhere;
}
.version-primary {
  color: var(--text);
  font-weight: var(--medium);
  font-size: var(--xs);
  font-variant-numeric: tabular-nums;
}
.version-more {
  color: var(--muted);
  font-size: var(--xs);
  font-weight: var(--normal);
}
.version-sub {
  font-size: var(--xs);
  color: var(--muted);
}
.store-mobile-details {
  display: none;
}
.store-mobile-published {
  display: none;
}
.published-cell {
  white-space: nowrap;
  font-variant-numeric: tabular-nums;
}
.store-mobile-size {
  font-size: var(--xs);
  color: var(--muted);
  white-space: nowrap;
  font-variant-numeric: tabular-nums;
  flex-shrink: 0;
}
@media (max-width: 600px) {
  .store-mobile-details {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: var(--s2);
    margin-top: var(--s1);
  }
  .store-mobile-published {
    display: block;
    margin-top: 2px;
    font-size: var(--xs);
    color: var(--muted);
    font-variant-numeric: tabular-nums;
  }
  .version-stack {
    gap: 1px;
  }
}
</style>
