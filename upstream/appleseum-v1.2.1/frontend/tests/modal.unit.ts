import { test } from 'node:test'
import assert from 'node:assert/strict'
import { nextTick, reactive, h, markRaw } from 'vue'
import { createTestRenderer, loadSetup } from './sfc.ts'

// Run the real dialog setup in Node, without a browser or a DOM dependency.
function setup(t: import('node:test').TestContext) {
  const cleanups: (() => void)[] = []
  const restores: (() => void)[] = []
  let counter = 0
  let active = true
  t.after(async () => {
    active = false
    for (const cleanup of cleanups.reverse()) cleanup()
    await Promise.resolve()
    await Promise.resolve()
    for (const restore of restores) restore()
  })
  class Element {
    constructor() {
      markRaw(this)
    }
    isConnected = true
    children: Element[] = []
    focused = false

    focus() {
      document.activeElement = this
      this.focused = true
    }

    getClientRects() {
      return [1]
    }

    contains(value: unknown) {
      return value === this || this.children.includes(value as Element)
    }

    querySelectorAll() {
      return this.children
    }
  }
  const document = Object.assign(new EventTarget(), {
    activeElement: null as Element | null,
    body: { style: { overflow: 'auto' } },
  })
  const window = new EventTarget()
  const stack: Record<string, unknown>[] = [{}]
  const stepHistory = (delta: number) => {
    queueMicrotask(() => {
      if (!active || delta >= 0) return
      const popCount = Math.min(-delta, stack.length - 1)
      for (let i = 0; i < popCount; i += 1) stack.pop()
      history.state = stack.at(-1)!
      window.dispatchEvent(new Event('popstate'))
    })
  }
  const history = {
    state: stack[0]!,

    pushState(value: Record<string, unknown>) {
      stack.push(value)
      this.state = value
    },

    replaceState(value: Record<string, unknown>) {
      stack[stack.length - 1] = value
      this.state = value
    },

    go(delta: number) {
      stepHistory(delta)
    },

    back() {
      stepHistory(-1)
    },
  }
  for (const [key, value] of Object.entries({ document, window, history, HTMLElement: Element })) {
    const previous = Object.getOwnPropertyDescriptor(globalThis, key)
    Object.defineProperty(globalThis, key, { configurable: true, value })
    restores.push(() =>
      previous
        ? Object.defineProperty(globalThis, key, previous)
        : Reflect.deleteProperty(globalThis, key),
    )
  }
  const renderer = createTestRenderer(() => new Element())
  const component = loadSetup('components/Modal.vue')

  function mount(dismissible = true) {
    const closes: number[] = []
    const props = reactive({ dismissible })
    const app = renderer.createApp({
      render: () => h(component, { title: 'Dialog', ...props, onClose: () => closes.push(1) }, {}),
    })
    app.config.idPrefix = String(++counter)
    const instance = app.mount(new Element())
    const state = instance.$.subTree.component!.setupState
    const root = new Element()
    state.root = root
    let mounted = true

    const unmount = () => {
      if (mounted) {
        mounted = false
        app.unmount()
      }
    }

    cleanups.push(unmount)
    return { unmount, props, state, root, closes }
  }

  return { mount, document, Element, history, window }
}

function key(value: string, shiftKey = false) {
  return Object.assign(new Event('keydown', { cancelable: true }), { key: value, shiftKey })
}

test('a rejected dismissal does not prevent closing later; Tab from the dialog root enters its controls', async (t) => {
  const { mount, document, Element } = setup(t)
  const dialog = mount(false)
  document.dispatchEvent(key('Escape'))
  assert.equal(dialog.closes.length, 0)
  dialog.state.close()
  assert.equal(dialog.closes.length, 0)
  dialog.props.dismissible = true
  await nextTick()
  document.dispatchEvent(key('Escape'))
  assert.equal(dialog.closes.length, 1)
  const first = new Element(),
    last = new Element()
  dialog.root.children = [first, last]
  dialog.root.focus()
  const tab = key('Tab')
  document.dispatchEvent(tab)
  assert.equal(tab.defaultPrevented, true)
  assert.equal(document.activeElement, first)
  first.focus()
  document.dispatchEvent(key('Tab', true))
  assert.equal(document.activeElement, last)
  await nextTick()
})

test('only the top dialog handles Escape and scroll locking survives nested dialogs', async (t) => {
  const { mount, document } = setup(t)
  const parent = mount(),
    child = mount()
  assert.equal(document.body.style.overflow, 'hidden')
  document.dispatchEvent(key('Escape'))
  assert.equal(parent.closes.length, 0)
  assert.equal(child.closes.length, 1)
  child.unmount()
  assert.equal(document.body.style.overflow, 'hidden')
  document.dispatchEvent(key('Escape'))
  assert.equal(parent.closes.length, 1)
  parent.unmount()
  assert.equal(document.body.style.overflow, 'auto')
  await Promise.resolve()
  await Promise.resolve()
})

test('replacing a modal reuses its history entry instead of closing the new modal', async (t) => {
  const { mount, history } = setup(t)
  const first = mount()
  const firstModalId = history.state.modal
  assert.ok(firstModalId)

  first.unmount()
  const second = mount()
  assert.notEqual(history.state.modal, firstModalId)

  await Promise.resolve()
  await Promise.resolve()
  assert.equal(second.closes.length, 0)

  second.unmount()
  await Promise.resolve()
  await Promise.resolve()
  assert.deepEqual(history.state, {})
})

test('an async replacement modal survives the previous modal’s delayed history.back', async (t) => {
  const { mount, history, window } = setup(t)
  const pendingBack: (() => void)[] = []
  const originalBack = history.back.bind(history)
  history.back = () => {
    pendingBack.push(originalBack)
  }

  const first = mount()
  const firstModalId = history.state.modal
  assert.ok(firstModalId)

  first.unmount()
  await Promise.resolve()
  assert.equal(pendingBack.length, 1)

  const second = mount()
  const secondModalId = history.state.modal
  assert.ok(secondModalId)
  assert.notEqual(secondModalId, firstModalId)

  pendingBack.shift()!()
  await Promise.resolve()
  assert.equal(second.closes.length, 0)
  assert.equal(history.state.modal, secondModalId)

  history.state = {}
  window.dispatchEvent(new Event('popstate'))
  assert.equal(second.closes.length, 1)
})

test('closing nested picker and confirmation modals together keeps the parent modal open', async (t) => {
  for (const unmountFirst of ['confirm', 'picker'] as const) {
    const { mount, history, window } = setup(t)
    const parent = mount()
    const parentModalId = history.state.modal
    const picker = mount()
    const confirm = mount()
    assert.ok(parentModalId)

    if (unmountFirst === 'confirm') {
      confirm.unmount()
      picker.unmount()
    } else {
      picker.unmount()
      confirm.unmount()
    }

    await Promise.resolve()
    await Promise.resolve()

    assert.equal(parent.closes.length, 0)
    assert.equal(history.state.modal, parentModalId)

    // The remaining parent modal still responds to a real browser Back navigation.
    history.back()
    await Promise.resolve()
    assert.equal(parent.closes.length, 1)
    assert.deepEqual(history.state, {})

    parent.unmount()
    await Promise.resolve()
    await Promise.resolve()
    void window
  }
})

test('batch modal unwind falls back to history.back when history.go is unavailable', async (t) => {
  const { mount, history } = setup(t)
  ;(history as { go?: unknown }).go = undefined

  const parent = mount()
  const parentModalId = history.state.modal
  const picker = mount()
  const confirm = mount()

  confirm.unmount()
  picker.unmount()

  await Promise.resolve()
  await Promise.resolve()

  assert.equal(parent.closes.length, 0)
  assert.equal(history.state.modal, parentModalId)

  parent.unmount()
  await Promise.resolve()
  await Promise.resolve()
  assert.deepEqual(history.state, {})
})
