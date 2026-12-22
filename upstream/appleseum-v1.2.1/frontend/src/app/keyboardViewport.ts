import { useEventListener } from '@vueuse/core'
import { computeKeyboardInset, isTextInput, scrollDeltaToReveal } from '../platform/keyboard.ts'

export { computeKeyboardInset, isTextInput, scrollDeltaToReveal }

function findScrollContainer(element: HTMLElement): HTMLElement | null {
  for (let cur = element.parentElement; cur; cur = cur.parentElement) {
    const overflowY = getComputedStyle(cur).overflowY
    if (!/(auto|scroll)/.test(overflowY)) continue
    if (
      cur.scrollHeight > cur.clientHeight + 1 ||
      cur.id === 'app' ||
      cur.classList.contains('modal-body')
    ) {
      return cur
    }
  }
  return null
}

// Keep focused text inputs scrolled above the virtual keyboard without shifting desktop layout.
export function installKeyboardViewport(): () => void {
  let lastInset = -1
  let rafId = 0
  let timerId = 0

  function setInset(px: number) {
    if (px === lastInset) return
    lastInset = px
    document.documentElement.style.setProperty('--keyboard-inset', px > 0 ? `${px}px` : '0px')
  }

  function revealActive(active: HTMLElement) {
    cancelAnimationFrame(rafId)
    rafId = requestAnimationFrame(() => {
      rafId = 0
      if (document.activeElement !== active || !active.isConnected) return
      const container = findScrollContainer(active)
      if (!container) return
      const vv = window.visualViewport
      const vvTop = vv?.offsetTop ?? 0
      const vvBottom = vvTop + (vv?.height ?? window.innerHeight)
      const cRect = container.getBoundingClientRect()
      const visibleTop = Math.max(cRect.top, vvTop)
      const visibleBottom = Math.min(cRect.bottom, vvBottom)
      const fRect = active.getBoundingClientRect()
      const delta = scrollDeltaToReveal(fRect.top, fRect.bottom, visibleTop, visibleBottom)
      if (Math.abs(delta) >= 2) container.scrollTop += delta
    })
  }

  function syncAndReveal(reveal: boolean) {
    const active = document.activeElement
    const focused = isTextInput(active)
    const vv = window.visualViewport
    const vvHeight = vv?.height ?? window.innerHeight
    const inset = computeKeyboardInset(window.innerHeight, vvHeight, focused, vv?.scale ?? 1)
    setInset(inset)
    if (reveal && focused && inset > 0) revealActive(active)
  }

  const stops = [
    useEventListener(window.visualViewport, 'resize', () => syncAndReveal(true)),
    useEventListener(window.visualViewport, 'scroll', () => syncAndReveal(false)),
    useEventListener(document, 'focusin', (event) => {
      if (!isTextInput(event.target)) return
      syncAndReveal(true)
      clearTimeout(timerId)
      timerId = window.setTimeout(() => syncAndReveal(true), 320)
    }),
    useEventListener(document, 'focusout', () => {
      clearTimeout(timerId)
      timerId = window.setTimeout(() => syncAndReveal(false), 60)
    }),
  ]

  return () => {
    for (const stop of stops) stop()
    cancelAnimationFrame(rafId)
    clearTimeout(timerId)
    document.documentElement.style.removeProperty('--keyboard-inset')
  }
}
