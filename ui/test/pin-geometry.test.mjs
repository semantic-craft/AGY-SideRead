import assert from 'node:assert/strict'
import { test } from 'node:test'
import { bindPinGeometry } from '../src/pin-geometry.ts'

function stubElement(rect, children = {}) {
  return {
    style: {},
    getBoundingClientRect: () => rect,
    focus() {},
    querySelector: selector => children[selector] ?? null,
  }
}

test('keyboard pin resize rounds fractional DPI dimensions and container bounds to integers for Go RPC', () => {
  const head = stubElement({ left: 0, top: 0, width: 292.375, height: 28 })
  const handle = stubElement({ left: 0, top: 0, width: 14, height: 14 })
  const cardEl = stubElement(
    { left: 500.25, top: 40.5, width: 292.375, height: 220.625, right: 792.625, bottom: 261.125 },
    { '.pin-card-head': head, '.pin-resize-handle': handle },
  )
  const layerEl = stubElement({ left: 0, top: 0, width: 801.5, height: 600.25, right: 801.5, bottom: 600.25 })
  const commits = []
  const unbind = bindPinGeometry(cardEl, layerEl, patch => commits.push(patch), () => {})
  try {
    handle.onkeydown({
      key: 'ArrowRight', target: handle, defaultPrevented: false, isComposing: false,
      shiftKey: false, altKey: false, ctrlKey: false, metaKey: false,
      preventDefault() {}, stopPropagation() {},
    })
    handle.onkeydown({
      key: 'ArrowDown', target: handle, defaultPrevented: false, isComposing: false,
      shiftKey: false, altKey: false, ctrlKey: false, metaKey: false,
      preventDefault() {}, stopPropagation() {},
    })
  } finally {
    unbind()
  }
  assert.equal(commits.length, 2)
  for (const patch of commits) {
    assert.equal(Number.isInteger(patch.width), true, `expected integer width, got ${patch.width}`)
    assert.equal(Number.isInteger(patch.height), true, `expected integer height, got ${patch.height}`)
  }
})
