const nonTextInputTypes = new Set([
  'button',
  'checkbox',
  'color',
  'file',
  'hidden',
  'image',
  'radio',
  'range',
  'reset',
  'submit',
])
const keyboardThresholdPx = 100
const revealMarginPx = 16
const pinchZoomEpsilon = 1.05

export function isTextInput(target: EventTarget | null): target is HTMLElement {
  if (!target || typeof target !== 'object') return false
  const el = target as {
    tagName?: unknown
    type?: unknown
    disabled?: unknown
    readOnly?: unknown
    isContentEditable?: unknown
  }
  if (el.disabled || el.readOnly) return false
  if (el.isContentEditable) return true
  const tag = typeof el.tagName === 'string' ? el.tagName.toUpperCase() : ''
  if (tag === 'TEXTAREA') return true
  if (tag !== 'INPUT') return false
  const type = typeof el.type === 'string' ? el.type.toLowerCase() : 'text'
  return !nonTextInputTypes.has(type)
}

export function computeKeyboardInset(
  layoutHeight: number,
  viewportHeight: number,
  hasFocusedInput: boolean,
  scale = 1,
): number {
  if (!hasFocusedInput || scale > pinchZoomEpsilon) return 0
  const diff = layoutHeight - viewportHeight
  return diff > keyboardThresholdPx ? Math.round(diff) : 0
}

export function scrollDeltaToReveal(
  fieldTop: number,
  fieldBottom: number,
  visibleTop: number,
  visibleBottom: number,
  margin = revealMarginPx,
): number {
  const safeTop = visibleTop + margin
  const safeBottom = visibleBottom - margin
  if (safeBottom <= safeTop) return Math.round(fieldTop - visibleTop - 8)
  if (fieldBottom > safeBottom) {
    return Math.round(Math.min(fieldBottom - safeBottom, Math.max(0, fieldTop - safeTop)))
  }
  if (fieldTop < safeTop) return Math.round(fieldTop - safeTop)
  return 0
}
