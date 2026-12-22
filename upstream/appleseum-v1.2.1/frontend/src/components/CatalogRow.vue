<script setup lang="ts">
import type { CatalogItem } from '../api/types.ts'
import { bytes, purchaseDate } from '../i18n/format.ts'
import { t } from '../i18n/index.ts'
import AppCell from './AppCell.vue'
import Icon from './Icon.vue'
import TableRow from './TableRow.vue'

defineProps<{ row: CatalogItem; marked: boolean; busy: boolean; showSize: boolean }>()
defineEmits<{ toggle: []; activate: [] }>()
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
      <span class="app-meta app-id">
        ID: {{ row.id }}
        <span v-if="row.purchasedAt" class="mobile-only">
          ; {{ purchaseDate(row.purchasedAt) }}
        </span>
      </span>
    </AppCell>
    <td class="status-cell">
      <div class="available-badges">
        <span class="badge" :class="{ warning: row.delisted }">
          {{ row.delisted ? t.delisted : t.listed }}
        </span>
        <span
          v-if="row.inLibrary"
          class="badge downloaded-badge"
          :title="t.downloaded"
          :aria-label="t.downloaded"
        >
          <Icon name="download" :size="14" />
          {{ t.downloaded }}
        </span>
      </div>
    </td>
    <td v-if="showSize" class="detail-cell size-cell">
      <span v-if="row.size != null">{{ bytes(row.size) }}</span>
      <span v-else :title="row.delisted ? t.delistedSizeUnknown : t.unknownSize">
        {{ t.noValue }}
      </span>
    </td>
    <td class="detail-cell purchased-cell">
      {{ purchaseDate(row.purchasedAt) }}
    </td>
  </TableRow>
</template>

<style>
.app-id {
  display: block;
  font-variant-numeric: tabular-nums;
  user-select: text;
}
</style>
