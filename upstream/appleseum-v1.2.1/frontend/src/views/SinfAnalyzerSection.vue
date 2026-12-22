<script setup lang="ts">
import { computed } from 'vue'
import type { SinfDetails } from '../api/types.ts'
import { t } from '../i18n/index.ts'
import Icon from '../components/Icon.vue'
import {
  formatRighField,
  isAllZeroHex,
  machoVerifyText,
  machoVerifyTone,
  shortSha,
  userStatus,
} from './sinfFormat.ts'

const open = defineModel<boolean>({ required: true })

const props = defineProps<{
  sinfs: SinfDetails[]
  manifestSinfPaths: string[]
  manifestReplicationCount: number
}>()

const cards = computed(() =>
  props.sinfs.map((sinf) => ({
    sinf,
    user: userStatus(sinf),
    ivivZero: isAllZeroHex(sinf.ivivHex),
    righRows: sinf.righ.map((field) => formatRighField(sinf, field)),
    macho: sinf.machoVerify
      ? { tone: machoVerifyTone(sinf.machoVerify), text: machoVerifyText(sinf.machoVerify) }
      : null,
  })),
)
</script>

<template>
  <section class="details-sinf-section">
    <button
      v-if="sinfs.length"
      type="button"
      class="sinf-spoiler-toggle"
      :aria-expanded="open"
      @click="open = !open"
    >
      <span class="sinf-spoiler-title">
        <Icon :name="open ? 'down' : 'next'" :size="16" />
        <span>{{ t.detailsSinfAnalyzer }}</span>
      </span>
      <span class="badge">{{ t.detailsSinfCountBadge(sinfs.length) }}</span>
    </button>
    <div v-else class="sinf-spoiler-empty">
      <span class="sinf-spoiler-title">{{ t.detailsSinfAnalyzer }}</span>
      <span class="badge">{{ t.detailsSinfCountBadge(0) }}</span>
    </div>

    <div v-if="open && cards.length" class="sinf-panel">
      <p v-if="manifestSinfPaths.length || manifestReplicationCount" class="sinf-manifest-note">
        {{ t.detailsSinfManifest(manifestSinfPaths.length, manifestReplicationCount) }}
      </p>
      <div
        v-for="{ sinf, user, ivivZero, righRows, macho } in cards"
        :key="sinf.path"
        class="sinf-card mono"
      >
        <div class="sinf-root">
          <strong class="tok-key">sinf</strong>
          <span class="tok-val">{{ sinf.path }} ({{ t.detailsBytes(sinf.size) }})</span>
        </div>
        <ul class="sinf-tree">
          <li class="sinf-row">
            <span class="sinf-tag tok-key">frma</span>
            <span class="sinf-val">
              <template v-if="sinf.format === 'game'">
                <span class="tok-val">{{ t.detailsSinfFrmaGame }}</span>
                <span class="tok-muted">({{ sinf.format }})</span>
              </template>
              <template v-else>
                <span class="tok-val">{{ sinf.format || t.noValue }}</span>
                <span class="sinf-desc">{{ t.detailsSinfTagFrma }}</span>
              </template>
            </span>
          </li>
          <li class="sinf-row">
            <span class="sinf-tag tok-key">schm</span>
            <span class="sinf-val">
              <template v-if="sinf.scheme === 'itun'">
                <span class="tok-ok">{{ t.detailsSinfSchmItun }}</span>
                <span class="tok-muted">({{ sinf.scheme }})</span>
              </template>
              <template v-else>
                <span class="tok-val">{{ sinf.scheme || t.noValue }}</span>
                <span class="sinf-desc">{{ t.detailsSinfTagSchm }}</span>
              </template>
            </span>
          </li>
          <li class="sinf-branch">
            <div class="sinf-row">
              <span class="sinf-tag tok-key">schi</span>
            </div>
            <ul class="sinf-subtree">
              <li class="sinf-row">
                <span class="sinf-tag tok-key">user</span>
                <span class="sinf-val">
                  <span :class="'tok-' + user.tone">0x{{ sinf.userHex }}</span>
                  <span class="sinf-chip" :class="'chip-' + user.tone">
                    {{ user.text }}
                  </span>
                </span>
              </li>
              <li class="sinf-row">
                <span class="sinf-tag tok-key">key</span>
                <span class="sinf-val">
                  <span class="tok-val">{{ sinf.keyId }}</span>
                  <span class="sinf-desc">{{ t.detailsSinfTagKey }}</span>
                  <span v-if="sinf.keyMatched" class="sinf-chip chip-ok">
                    {{ t.detailsSinfKeyInKeyring }}
                  </span>
                  <span v-else-if="sinf.userInKeyring" class="sinf-chip chip-warn">
                    {{ t.detailsSinfKeyMissingGen }}
                  </span>
                </span>
              </li>
              <li class="sinf-row">
                <span class="sinf-tag tok-key">iviv</span>
                <span class="sinf-val">
                  <span :class="ivivZero ? 'tok-warn' : 'tok-val'">
                    {{ sinf.ivivHex }}
                  </span>
                  <span class="sinf-desc">{{ t.detailsSinfTagIviv }}</span>
                  <span v-if="ivivZero" class="sinf-chip chip-muted">
                    {{ t.detailsSinfIvivZero }}
                  </span>
                </span>
              </li>
              <li class="sinf-row">
                <span class="sinf-tag tok-key">name</span>
                <span class="sinf-val">
                  <span v-if="sinf.name" class="tok-warn">{{ sinf.name }}</span>
                  <span v-else class="tok-ok">{{ t.noValue }}</span>
                  <span class="sinf-chip" :class="sinf.name ? 'chip-warn' : 'chip-ok'">
                    {{ sinf.name ? t.detailsSinfNameTrace : t.detailsSinfNameClean }}
                  </span>
                </span>
              </li>
              <li class="sinf-branch">
                <div class="sinf-row">
                  <span class="sinf-tag tok-key">righ</span>
                  <span class="sinf-val">
                    <span class="tok-muted">{{ t.detailsBytes(sinf.righ.length * 8) }}</span>
                    <span class="sinf-desc">{{ t.detailsSinfTagRigh }}</span>
                  </span>
                </div>
                <ul class="sinf-righ">
                  <li v-for="(row, idx) in righRows" :key="idx" class="sinf-righ-row">
                    <span class="sinf-righ-tag tok-key">{{ row.tag }}</span>
                    <span class="sinf-val">
                      <span class="tok-val">{{ row.primary }}</span>
                      <span v-if="row.secondary" class="tok-muted">({{ row.secondary }})</span>
                      <span v-if="row.label" class="sinf-desc">
                        {{ row.label }}
                      </span>
                      <span v-if="row.note" class="sinf-chip" :class="'chip-' + row.note.tone">
                        {{ row.note.text }}
                      </span>
                    </span>
                  </li>
                </ul>
              </li>
              <li class="sinf-row">
                <span class="sinf-tag tok-key">priv</span>
                <span class="sinf-val">
                  <span class="tok-val">{{ t.detailsBytes(sinf.privSize) }}</span>
                  <span class="sinf-desc">{{ t.detailsSinfTagPriv }}</span>
                  <span class="tok-muted" :title="sinf.privSha256">
                    sha256:{{ shortSha(sinf.privSha256) }}
                  </span>
                  <span
                    v-if="sinf.privVerified !== null"
                    class="sinf-chip"
                    :class="sinf.privVerified ? 'chip-ok' : 'chip-bad'"
                  >
                    {{ sinf.privVerified ? t.detailsSinfPrivVerified : t.detailsSinfPrivFailed }}
                  </span>
                  <span v-if="macho" class="sinf-chip" :class="'chip-' + macho.tone">
                    {{ macho.text }}
                  </span>
                </span>
              </li>
            </ul>
          </li>
          <li class="sinf-row">
            <span class="sinf-tag tok-key">sign</span>
            <span class="sinf-val">
              <span class="tok-val">{{ t.detailsBytes(sinf.signSize) }}</span>
              <span class="sinf-chip" :class="sinf.signZero ? 'chip-warn' : 'chip-ok'">
                {{ sinf.signZero ? t.detailsSinfSignZero : t.detailsSinfSignFilled }}
              </span>
              <span class="tok-muted" :title="sinf.signSha256">
                sha256:{{ shortSha(sinf.signSha256) }}
              </span>
            </span>
          </li>
        </ul>
      </div>
    </div>
  </section>
</template>

<style scoped>
.mono {
  font-family: ui-monospace, SFMono-Regular, Menlo, Consolas, monospace;
  overflow-wrap: anywhere;
}
.details-sinf-section {
  border-top: 1px solid var(--subtle-line);
  padding-top: var(--s3);
}
.sinf-spoiler-toggle {
  width: 100%;
  justify-content: space-between;
  background: var(--soft);
  border-color: var(--subtle-line);
  font-size: var(--sm);
  padding: var(--s2) var(--s3);
}
.sinf-spoiler-toggle:not(:disabled):hover {
  background: var(--selected);
}
.sinf-spoiler-empty {
  width: 100%;
  min-height: var(--control);
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: var(--s2);
  padding: var(--s2) var(--s3);
  border: 1px solid var(--subtle-line);
  border-radius: var(--r2);
  background: var(--soft);
  color: var(--muted);
  font-size: var(--sm);
  font-weight: var(--medium);
}
.sinf-spoiler-title {
  display: inline-flex;
  align-items: center;
  gap: var(--s2);
}
.sinf-panel {
  margin-top: var(--s3);
  display: flex;
  flex-direction: column;
  gap: var(--s2);
}
.sinf-manifest-note {
  margin: 0;
  font-size: var(--xs);
  color: var(--muted);
}
.sinf-card {
  border: 1px solid var(--subtle-line);
  border-radius: var(--r2);
  background: var(--soft);
  padding: var(--s3) var(--s4);
  font-size: var(--xs);
}
.sinf-root {
  display: flex;
  flex-wrap: wrap;
  align-items: baseline;
  gap: var(--s2);
  margin-bottom: var(--s2);
}
.sinf-tree,
.sinf-subtree,
.sinf-righ {
  list-style: none;
  margin: 0;
  padding-left: var(--s4);
  border-left: 1px solid var(--line);
}
.sinf-row,
.sinf-righ-row {
  display: grid;
  grid-template-columns: 4rem minmax(0, 1fr);
  align-items: baseline;
  gap: var(--s2);
  margin-top: var(--s1);
}
.sinf-righ-row {
  grid-template-columns: 6.2rem minmax(0, 1fr);
}
.sinf-branch {
  margin-top: var(--s1);
}
.sinf-tag,
.sinf-righ-tag {
  white-space: nowrap;
}
.sinf-val {
  display: flex;
  flex-wrap: wrap;
  align-items: baseline;
  gap: 2px var(--s2);
  min-width: 0;
}
.sinf-desc {
  font-family: -apple-system, BlinkMacSystemFont, 'Segoe UI', sans-serif;
  color: var(--muted);
}
.tok-key {
  color: var(--accent);
  font-weight: var(--bold);
}
.tok-val {
  color: var(--text);
}
.tok-ok {
  color: var(--success);
}
.tok-warn {
  color: var(--warning);
}
.tok-muted {
  color: var(--muted);
}
.sinf-chip {
  display: inline-block;
  padding: 1px var(--s2);
  border-radius: var(--r1);
  font-family: -apple-system, BlinkMacSystemFont, 'Segoe UI', sans-serif;
  font-weight: var(--medium);
}
.chip-ok {
  background: var(--success-bg);
  color: var(--success);
}
.chip-warn {
  background: var(--warning-bg);
  color: var(--warning);
}
.chip-bad {
  background: var(--danger-bg);
  color: var(--danger);
}
.chip-muted {
  background: var(--surface);
  color: var(--muted);
}
@media (max-width: 600px) {
  .sinf-card {
    padding: var(--s2) var(--s3);
  }
  .sinf-tree,
  .sinf-subtree,
  .sinf-righ {
    padding-left: var(--s2);
  }
  .sinf-row,
  .sinf-righ-row {
    grid-template-columns: minmax(0, 1fr);
    gap: 2px;
    margin-top: var(--s2);
  }
}
</style>
