<script setup lang="ts">
import { computed } from 'vue'
import { useClientPagination } from '../composables/useClientPagination.ts'
import { t } from '../i18n/index.ts'
import AppArtwork from './AppArtwork.vue'
import DataTable from './DataTable.vue'
import TableRow from './TableRow.vue'
import type { IssueRow, TableColumn } from './table.ts'

const props = defineProps<{
  heading: string
  rows: readonly IssueRow[]
  tableClass?: string
  unbindLabel?: string
  unbinding?: boolean
  busy?: boolean
}>()

defineEmits<{ unbind: [] }>()

const { pagedItems, choosePageSize, navigate, pagination } = useClientPagination(() => props.rows, {
  defaultSize: 5,
})

const columns = computed<TableColumn[]>(() => [
  { key: 'name', label: t.value.name, class: 'issue-col-app' },
  { key: 'reason', label: t.value.shareIssueReason, class: 'issue-col-reason' },
])
</script>

<template>
  <div class="issue-list">
    <div class="issue-list-head">
      <strong>{{ heading }}</strong>
      <button
        v-if="unbindLabel"
        type="button"
        class="primary"
        :disabled="busy"
        @click="$emit('unbind')"
      >
        <span v-if="unbinding" class="spinner"></span>
        {{ unbindLabel }}
      </button>
    </div>

    <DataTable
      :columns="columns"
      :class="tableClass"
      :aria-label="heading"
      dense
      :pagination="pagination(busy)"
      @page-size="choosePageSize"
      @navigate="navigate"
    >
      <TableRow v-for="row in pagedItems" :key="row.id">
        <td class="issue-app-name">
          <div class="issue-app-cell">
            <AppArtwork :src="row.icon" class="issue-app-icon" />
            <span>{{ row.name }}</span>
          </div>
        </td>
        <td class="issue-reason" :class="'tone-' + row.tone">{{ row.reason }}</td>
      </TableRow>
    </DataTable>
  </div>
</template>

<style scoped>
.issue-list {
  display: flex;
  flex-direction: column;
  gap: var(--s2);
}
.issue-list-head {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  justify-content: space-between;
  gap: var(--s2);
  font-size: var(--sm);
}
.issue-list :deep(th.issue-col-app) {
  width: 36%;
}
.issue-list :deep(th.issue-col-reason) {
  width: 64%;
}
.issue-list :deep(td) {
  vertical-align: middle;
}
.issue-app-name {
  font-weight: var(--medium);
}
.issue-app-cell {
  display: flex;
  align-items: center;
  gap: var(--s2);
  min-width: 0;
}
.issue-app-cell span {
  min-width: 0;
  overflow-wrap: anywhere;
}
.issue-app-cell .issue-app-icon {
  width: var(--s6);
  height: var(--s6);
  border-radius: 6px;
}
.issue-app-cell .issue-app-icon :deep(svg) {
  width: 14px;
  height: 14px;
}
.issue-reason {
  font-size: var(--xs);
}
.tone-danger {
  color: var(--danger);
}
.tone-warning {
  color: var(--warning);
}
@media (max-width: 600px) {
  .issue-list :deep(tbody tr) {
    grid-template-columns: minmax(0, 1fr);
    gap: var(--s1);
    padding: var(--s2) var(--s3);
  }
  .issue-list :deep(td.issue-reason) {
    padding-left: calc(var(--s6) + var(--s2));
  }
}
</style>
