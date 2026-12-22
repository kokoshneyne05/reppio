<script lang="ts">
interface DialogEntry {
  entry: string
  onPop: () => void
}

// Only the top dialog owns Escape, Tab and back navigation.
const dialogs: DialogEntry[] = []
// Tracks history entries pushed by mounted modals so batch unmounts unwind cleanly.
const pushedEntries: string[] = []
const focusable =
  'button:not(:disabled),input:not(:disabled),select:not(:disabled),textarea:not(:disabled),a[href],[tabindex="0"]'
const sheetMargin = 24
let bodyOverflow = ''
let orphanedHistoryEntry: string | null = null
let pendingModalBacks = 0
let popstateTarget: EventTarget | null = null

export function waitModalClose(): Promise<void> {
  if (typeof window === 'undefined' || !history.state?.modal) return Promise.resolve()
  return new Promise((resolve) => {
    let done = false
    const finish = () => {
      if (done) return
      done = true
      clearTimeout(timer)
      window.removeEventListener('popstate', finish)
      resolve()
    }
    const timer = setTimeout(finish, 300)
    window.addEventListener('popstate', finish, { once: true })
  })
}

const hasDialog = (entry: string) => dialogs.some((item) => item.entry === entry)

function maybeDetachPopstateListener() {
  if (popstateTarget && !dialogs.length && pendingModalBacks === 0) {
    popstateTarget.removeEventListener('popstate', handlePopstate as EventListener)
    popstateTarget = null
  }
}

function handlePopstate(event: PopStateEvent) {
  if (pendingModalBacks > 0) {
    pendingModalBacks -= 1
    const top = dialogs.at(-1)
    if (!top) {
      maybeDetachPopstateListener()
      return
    }
    event.stopImmediatePropagation()
    if (history.state?.modal !== top.entry && typeof history.replaceState === 'function') {
      history.replaceState({ ...history.state, modal: top.entry }, '')
    }
    return
  }
  const top = dialogs.at(-1)
  if (!top) {
    maybeDetachPopstateListener()
    return
  }
  top.onPop()
}

function ensurePopstateListener() {
  if (typeof window === 'undefined' || popstateTarget === window) return
  if (popstateTarget) {
    popstateTarget.removeEventListener('popstate', handlePopstate as EventListener)
  }
  // One shared listener guarantees unmount suppression runs before any parent dialog's onPop.
  window.addEventListener('popstate', handlePopstate as EventListener)
  popstateTarget = window
}

function trimPushedEntriesTo(targetEntry: unknown) {
  while (
    pushedEntries.length > 0 &&
    pushedEntries.at(-1) !== targetEntry &&
    !hasDialog(pushedEntries.at(-1)!)
  ) {
    pushedEntries.pop()
  }
}
</script>
<script setup lang="ts">
import { onMounted, onBeforeUnmount, ref, useId } from 'vue'
import { useEventListener } from '@vueuse/core'
import Icon from './Icon.vue'
import { t } from '../i18n/index.ts'
import { computeKeyboardInset, isTextInput } from '../platform/keyboard.ts'

const props = withDefaults(
  defineProps<{ title: string; sheet?: boolean; wide?: boolean; dismissible?: boolean }>(),
  { dismissible: true },
)
const emit = defineEmits<{ close: [] }>()
const root = ref<HTMLElement>()
const entry = useId()
// A sheet follows the visual viewport, so the on-screen keyboard cannot cover it.
const frame = ref<{ top: number; height: number }>()
let prior: Element | null = null

const isTop = () => dialogs.at(-1)?.entry === entry

function close() {
  if (props.dismissible) emit('close')
}

function fitViewport() {
  if (typeof window === 'undefined') return
  const viewport = window.visualViewport
  const layoutHeight = window.innerHeight ?? 0
  const height = viewport?.height ?? layoutHeight
  const active = typeof document !== 'undefined' ? document.activeElement : null
  const keyboardOpen =
    Boolean(viewport) &&
    computeKeyboardInset(layoutHeight, height, isTextInput(active), viewport?.scale ?? 1) > 0
  if (!props.sheet && !keyboardOpen) {
    frame.value = undefined
    return
  }
  frame.value = {
    top: viewport?.offsetTop ?? 0,
    height,
  }
}

function keepFocus(event: KeyboardEvent) {
  const dialog = root.value
  if (!dialog) return
  const items = [...dialog.querySelectorAll<HTMLElement>(focusable)].filter(
    (item) => item.getClientRects().length > 0,
  )
  const active = document.activeElement
  const edge = event.shiftKey ? items[0] : items.at(-1)
  if (items.length && dialog.contains(active) && active !== dialog && active !== edge) return
  event.preventDefault()
  ;((event.shiftKey ? items.at(-1) : items[0]) ?? dialog).focus()
}

function key(event: KeyboardEvent) {
  if (!isTop() || event.defaultPrevented) return
  if (event.key === 'Tab') keepFocus(event)
  else if (event.key === 'Escape') {
    event.preventDefault()
    close()
  }
}

// The dialog is a history step: "back" closes it, or stays put while it cannot close.
function pop() {
  if (!isTop() || history.state?.modal === entry) return
  if (props.dismissible) emit('close')
  else history.pushState({ ...history.state, modal: entry }, '')
}

useEventListener(document, 'keydown', key)
useEventListener(window.visualViewport, ['resize', 'scroll'], fitViewport)
useEventListener(window, 'resize', fitViewport)

onMounted(() => {
  ensurePopstateListener()
  if (!dialogs.length) {
    bodyOverflow = document.body.style.overflow
    document.body.style.overflow = 'hidden'
  }
  dialogs.push({ entry, onPop: pop })
  prior = document.activeElement
  const nextState = { ...history.state, modal: entry }
  if (
    orphanedHistoryEntry !== null &&
    history.state?.modal === orphanedHistoryEntry &&
    typeof history.replaceState === 'function'
  ) {
    const replaced = orphanedHistoryEntry
    orphanedHistoryEntry = null
    if (pushedEntries.at(-1) === replaced) {
      pushedEntries[pushedEntries.length - 1] = entry
    } else {
      pushedEntries.push(entry)
    }
    history.replaceState(nextState, '')
  } else {
    orphanedHistoryEntry = null
    pushedEntries.push(entry)
    history.pushState(nextState, '')
  }
  root.value?.focus()
  fitViewport()
})
onBeforeUnmount(() => {
  const wasTop = isTop()
  const idx = dialogs.findIndex((item) => item.entry === entry)
  if (idx !== -1) dialogs.splice(idx, 1)
  if (!dialogs.length) document.body.style.overflow = bodyOverflow
  if (wasTop && prior instanceof HTMLElement && prior.isConnected)
    prior.focus({ preventScroll: true })
  if (history.state?.modal === entry) {
    orphanedHistoryEntry = entry
    queueMicrotask(() => {
      if (orphanedHistoryEntry === entry) {
        orphanedHistoryEntry = null
        if (history.state?.modal === entry) {
          let steps = 0
          while (pushedEntries.length > 0 && !hasDialog(pushedEntries.at(-1)!)) {
            pushedEntries.pop()
            steps += 1
          }
          if (steps === 0) steps = 1
          ensurePopstateListener()
          if (steps <= 1 || typeof history.go !== 'function') {
            pendingModalBacks += steps
            for (let i = 0; i < steps; i += 1) history.back()
          } else {
            pendingModalBacks += 1
            history.go(-steps)
          }
        }
      }
      maybeDetachPopstateListener()
    })
  } else {
    trimPushedEntriesTo(history.state?.modal)
    maybeDetachPopstateListener()
  }
})
</script>
<template>
  <Teleport to="body">
    <div
      class="overlay"
      :class="{ 'sheet-overlay': sheet, 'wide-overlay': wide }"
      :style="frame && { top: frame.top + 'px', height: frame.height + 'px', bottom: 'auto' }"
      @click.self="close"
    >
      <section
        ref="root"
        class="modal"
        :class="{ 'sheet-modal': sheet, 'wide-modal': wide }"
        :style="frame && { maxHeight: frame.height - sheetMargin + 'px' }"
        role="dialog"
        aria-modal="true"
        :aria-label="title"
        tabindex="-1"
      >
        <header class="modal-header">
          <h2>{{ title }}</h2>
          <button
            class="icon-button"
            :disabled="!dismissible"
            :aria-label="t.close"
            @click.stop="close"
          >
            <Icon name="close" />
          </button>
        </header>
        <div class="modal-body" data-scrollbar><slot /></div>
      </section>
    </div>
  </Teleport>
</template>

<style>
.overlay {
  position: fixed;
  inset: 0;
  background: var(--overlay);
  display: flex;
  align-items: center;
  justify-content: center;
  padding: var(--s5);
  z-index: 10;
}
.modal {
  display: flex;
  flex-direction: column;
  width: 100%;
  max-width: var(--narrow);
  border: 1px solid var(--subtle-line);
  border-radius: var(--r3);
  background: var(--surface);
  box-shadow: var(--shadow);
  max-height: 90vh;
  max-height: 90dvh;
  overflow: hidden;
  outline: none;
}
.wide-overlay {
  padding: var(--s5) var(--s8);
}
.wide-modal {
  max-width: calc(var(--max) - 2 * var(--s8));
}
.modal-header {
  display: flex;
  align-items: center;
  justify-content: space-between;
  flex-shrink: 0;
  gap: var(--s4);
  padding: var(--s4) var(--s5);
  border-bottom: 1px solid var(--subtle-line);
}
.modal-header h2 {
  font-size: var(--lg);
}
.modal-body {
  flex: 1 1 auto;
  min-height: 0;
  overflow: auto;
  padding: var(--s5);
}
.modal-body p {
  margin-top: 0;
  font-size: var(--sm);
}
.sheet-overlay {
  align-items: flex-end;
  padding: var(--s3);
}
.sheet-modal .modal-body {
  display: flex;
  flex-direction: column;
}
.sheet-modal .choice-results {
  height: 50dvh;
  max-height: 50dvh;
}
@media (max-width: 820px) {
  .wide-overlay {
    padding: var(--s5);
  }
}
@media (max-width: 600px) {
  .overlay {
    padding: var(--s3);
  }
  .modal-header,
  .modal-body {
    padding: var(--s3) var(--s4);
  }
}
</style>
