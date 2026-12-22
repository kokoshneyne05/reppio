import assert from 'node:assert/strict'
import test from 'node:test'
import {
  computeKeyboardInset,
  isTextInput,
  scrollDeltaToReveal,
} from '../src/app/keyboardViewport.ts'

test('computeKeyboardInset ignores unfocused states, zoom, and minor viewport chrome changes', () => {
  assert.equal(computeKeyboardInset(844, 504, false), 0)
  assert.equal(computeKeyboardInset(844, 504, true, 1.5), 0)
  assert.equal(computeKeyboardInset(844, 760, true), 0)
  assert.equal(computeKeyboardInset(844, 744, true), 0)
  assert.equal(computeKeyboardInset(844, 504, true), 340)
})

test('scrollDeltaToReveal keeps focused fields inside the visible viewport bounds', () => {
  // Already fully visible with margin.
  assert.equal(scrollDeltaToReveal(100, 144, 0, 480), 0)
  // Covered by keyboard at bottom.
  assert.equal(scrollDeltaToReveal(450, 494, 0, 480), 30)
  // Tall textarea keeps its top visible rather than jumping off the top edge.
  assert.equal(scrollDeltaToReveal(20, 600, 0, 480), 4)
  // Scrolled above the visible area.
  assert.equal(scrollDeltaToReveal(-10, 34, 0, 480), -26)
  // Tiny viewport fallback aligns field top near visible top.
  assert.equal(scrollDeltaToReveal(120, 164, 100, 120), 12)
})

test('isTextInput identifies editable fields and rejects buttons or readonly controls', () => {
  assert.equal(isTextInput(null), false)
  assert.equal(isTextInput({ tagName: 'DIV' } as unknown as EventTarget), false)
  assert.equal(isTextInput({ tagName: 'INPUT', type: 'checkbox' } as unknown as EventTarget), false)
  assert.equal(isTextInput({ tagName: 'INPUT', type: 'radio' } as unknown as EventTarget), false)
  assert.equal(isTextInput({ tagName: 'INPUT', type: 'button' } as unknown as EventTarget), false)
  assert.equal(
    isTextInput({ tagName: 'INPUT', type: 'text', disabled: true } as unknown as EventTarget),
    false,
  )
  assert.equal(
    isTextInput({ tagName: 'INPUT', type: 'text', readOnly: true } as unknown as EventTarget),
    false,
  )
  assert.equal(isTextInput({ tagName: 'INPUT', type: 'text' } as unknown as EventTarget), true)
  assert.equal(isTextInput({ tagName: 'INPUT', type: 'email' } as unknown as EventTarget), true)
  assert.equal(isTextInput({ tagName: 'INPUT', type: 'password' } as unknown as EventTarget), true)
  assert.equal(isTextInput({ tagName: 'TEXTAREA' } as unknown as EventTarget), true)
  assert.equal(
    isTextInput({ tagName: 'DIV', isContentEditable: true } as unknown as EventTarget),
    true,
  )
})
