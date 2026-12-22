<script setup lang="ts">
import { computed, reactive, ref } from 'vue'
import { apiErrorCode } from '../api/errors.ts'
import { api } from '../api/http.ts'
import { minSearchLength, type Share, type State } from '../api/types.ts'
import { useAlive } from '../composables/lifetime.ts'
import { useShares } from '../composables/useShares.ts'
import { date } from '../i18n/format.ts'
import { t, errorText, useErrorMessage } from '../i18n/index.ts'
import AppArtwork from '../components/AppArtwork.vue'
import ConfirmDialog from '../components/ConfirmDialog.vue'
import DataTable from '../components/DataTable.vue'
import Icon from '../components/Icon.vue'
import ListMenu from '../components/ListMenu.vue'
import MenuButton from '../components/MenuButton.vue'
import MessageDialog from '../components/MessageDialog.vue'
import Modal from '../components/Modal.vue'
import TableRow from '../components/TableRow.vue'
import TableToolbar from '../components/TableToolbar.vue'

const props = defineProps<{ state: State; active: boolean; systemNotice?: boolean }>()
const emit = defineEmits<{ view: [share: Share]; changed: []; stopped: [ids: string[]] }>()
const alive = useAlive()
const { code: errorCode, message: error } = useErrorMessage()
const shares = reactive(
  useShares(
    props,
    { changed: () => emit('changed'), stopped: (ids) => emit('stopped', ids) },
    errorCode,
  ),
)
const viewing = ref(false)
const canViewSelected = computed(() => shares.selected.size === 1)
const columns = computed(() => [
  { key: 'name', label: t.value.name, class: 'share-app' },
  ...(props.state.mode.service
    ? [{ key: 'owner', label: t.value.shareOwner, class: 'share-owner' }]
    : []),
  { key: 'createdAt', label: t.value.shareStarted, class: 'share-created' },
  ...(shares.compact ? [{ key: 'actions', label: '', class: 'share-view', sortable: false }] : []),
])

async function viewSelected() {
  if (!canViewSelected.value || viewing.value || shares.stopping) return
  const [id] = [...shares.selected]
  if (!id) return
  shares.menu = false
  const row = shares.rows.find((item) => item.id === id)
  if (row) {
    emit('view', row)
    return
  }
  viewing.value = true
  errorCode.value = ''
  try {
    const current = await api.get<Share>('/shares/' + id)
    if (!alive()) return
    emit('view', current)
  } catch (e) {
    if (alive()) errorCode.value = apiErrorCode(e)
  } finally {
    if (alive()) viewing.value = false
  }
}

function closeDialog() {
  shares.menu = false
  shares.confirming = null
  errorCode.value = ''
}

defineExpose({ refresh: shares.refresh })
</script>

<template>
  <section class="shares-section" :aria-label="t.activeShares">
    <DataTable
      :columns="columns"
      :page-size-mode="shares.automatic ? 'height' : 'fixed'"
      class="shares-table"
      :aria-label="t.activeShares"
      :aria-busy="shares.loading || shares.selecting"
      :compact="shares.compact"
      :sort="shares.sort"
      :direction="shares.direction"
      :selection="{
        checked: shares.allSelected,
        partial: shares.someSelected,
        disabled:
          shares.stopping ||
          shares.selecting ||
          (!shares.page?.total && !shares.allSelected && !shares.someSelected),
      }"
      :loading="shares.loading"
      :empty="!!shares.page && !shares.rows.length"
      :empty-text="shares.query ? t.emptySearch : t.noShares"
      :pagination="{
        size: shares.limit,
        total: shares.page?.total ?? state.shareCount,
        first: shares.canFirst,
        previous: shares.visiblePage?.previous,
        next: shares.visiblePage?.next,
        disabled: shares.loading,
      }"
      @sort="shares.changeSort"
      @toggle-all="shares.toggleAll"
      @page-size="shares.choosePageSize"
      @fit-page-size="shares.fitPageSize"
      @auto-page-size="shares.autoPageSize"
      @navigate="shares.navigate"
    >
      <template #toolbar>
        <TableToolbar
          v-model:query="shares.query"
          :min-search-length="minSearchLength"
          :search-label="t.searchShares"
          menu
          mobile-menu
          @menu="shares.menu = true"
        >
          <button
            class="desktop-only"
            :aria-label="t.viewShare"
            :title="t.viewShare"
            :disabled="shares.stopping || viewing || !canViewSelected"
            @click="viewSelected"
          >
            <Icon name="eye" :size="18" />
            <span>{{ t.details }}</span>
          </button>
          <button
            class="sharing-button"
            :aria-label="t.stop"
            :disabled="shares.stopping || !shares.selected.size"
            @click="shares.confirming = [...shares.selected]"
          >
            <Icon name="stop" :size="18" />
            <span>{{ t.stop }}</span>
            <span v-if="shares.selected.size">{{ t.countInParens(shares.selected.size) }}</span>
          </button>
        </TableToolbar>
      </template>
      <template #before>
        <p v-if="shares.backgroundError && !systemNotice && !errorCode" class="notice" role="alert">
          {{ errorText(shares.backgroundError) }}
        </p>
      </template>
      <TableRow
        v-for="row in shares.rows"
        :key="row.id"
        :selection="!shares.compact"
        :selectable="!shares.compact"
        activatable
        :selected="!shares.compact && shares.selected.has(row.id)"
        :disabled="shares.stopping"
        :label="row.name"
        @toggle="shares.toggle(row.id)"
        @activate="emit('view', row)"
      >
        <td class="app-cell">
          <div class="app-summary">
            <AppArtwork :src="row.icon" />
            <div class="share-info">
              <strong>{{ row.name }}</strong>
              <span
                v-if="
                  row.count === 1 &&
                  row.items?.[0]?.productId &&
                  row.items[0].bundleName &&
                  row.items[0].bundleName !== row.name
                "
                class="app-meta"
              >
                {{ row.items[0].bundleName }}
              </span>
              <span v-if="row.count > 1" class="muted">{{ t.andMore(row.count - 1) }}</span>
              <span v-if="row.targetAccount" class="app-meta share-target-meta">
                {{ row.targetAccount }}
              </span>
              <span v-if="state.mode.service" class="mobile-only app-meta">{{ row.owner }}</span>
              <span class="mobile-only app-meta">{{ date(row.createdAt) }}</span>
            </div>
          </div>
        </td>
        <td v-if="state.mode.service" class="share-owner">{{ row.owner }}</td>
        <td class="share-created" :title="shares.compact ? t.shareStarted : undefined">
          {{ date(row.createdAt) }}
        </td>
        <td v-if="shares.compact" class="share-view">
          <div class="share-buttons">
            <button
              class="icon-button"
              :aria-label="t.viewShare + ' — ' + row.name"
              :title="t.viewShare"
              @click.stop="emit('view', row)"
            >
              <Icon name="eye" :size="18" />
            </button>
            <button
              class="icon-button sharing-button"
              :disabled="shares.stopping"
              :aria-label="t.stop + ' — ' + row.name"
              :title="t.stop"
              @click.stop="shares.confirming = [row.id]"
            >
              <Icon name="stop" :size="18" />
            </button>
          </div>
        </td>
      </TableRow>
    </DataTable>
    <MessageDialog
      v-if="active && errorCode && !shares.menu && !shares.confirming"
      :code="errorCode"
      @close="errorCode = ''"
    />
    <Modal v-if="shares.menu" :title="t.more" @close="closeDialog">
      <ListMenu
        :columns="columns"
        :sort="shares.sort"
        :direction="shares.direction"
        :error="error"
        :busy="shares.stopping || shares.selecting"
        :searching="!!shares.query"
        :rows="shares.page?.total ?? 0"
        :selected="shares.selected.size"
        @sort="shares.changeSort"
        @select-all="shares.selectAll"
        @clear="shares.clearSelection"
      >
        <MenuButton
          icon="eye"
          class="mobile-only"
          :disabled="shares.stopping || viewing || !canViewSelected"
          @click="viewSelected"
        >
          {{ t.details }}
        </MenuButton>
      </ListMenu>
    </Modal>
    <ConfirmDialog
      v-if="shares.confirming"
      :title="shares.confirming.length === 1 ? t.confirmStopShare : t.confirmStopShares"
      :action="t.stop"
      :busy="shares.stopping"
      :error="errorCode"
      tone="sharing-button"
      icon="stop"
      @close="closeDialog"
      @confirm="shares.stop"
    >
      <p>{{ t.stopShareText }}</p>
      <p v-if="shares.confirming.length > 1">
        {{ t.stop }}: {{ t.itemCount(shares.confirming.length) }}
      </p>
    </ConfirmDialog>
  </section>
</template>

<style>
.shares-section {
  min-width: 0;
}
.shares-section .share-app {
  width: auto;
}
.shares-section .share-owner {
  width: 22%;
  overflow-wrap: anywhere;
}
.shares-section .share-created {
  width: 12rem;
}
.shares-section .share-view {
  width: calc(var(--control) + 2 * var(--s3));
}
.shares-section .share-buttons {
  display: flex;
  align-items: center;
  justify-content: flex-end;
  gap: var(--s2);
}
.shares-section .compact .share-view {
  width: calc(2 * var(--control) + var(--s2) + 2 * var(--s3));
}
.shares-section .share-info {
  display: flex;
  flex-direction: column;
  min-width: 0;
  overflow-wrap: anywhere;
}
@media (max-width: 600px) {
  .shares-section .share-owner,
  .shares-section .share-created {
    display: none;
  }
  .shares-section .shares-table table:not(.compact) .app-cell {
    grid-column: 2 / -1;
    grid-row: 1;
  }
  .shares-section .shares-table table.compact .app-cell {
    grid-column: 2;
    grid-row: 1;
  }
  .shares-section .share-view {
    grid-column: 3;
    grid-row: 1;
  }
  .shares-section .compact .share-view {
    width: auto;
  }
  .shares-section .actions button > span {
    display: none;
  }
}
</style>
