import { createResize, definePrimitive } from '@ui-sdk/core'
import type { ResizeBox, ResizeDraft } from '@ui-sdk/core'
import type { PinGeometry } from './state.ts'

export function bindPinGeometry(el: HTMLElement, layer: HTMLElement, commit: (patch: Partial<PinGeometry>) => void,
  preview: (active: boolean) => void) {
  let start: ResizeBox
  let bounds: DOMRect
  let handle: 'move' | 'se'
  function measure(next: typeof handle) {
    handle = next
    bounds = layer.getBoundingClientRect()
    const rect = el.getBoundingClientRect()
    start = {
      x: Math.round(rect.left - bounds.left),
      y: Math.round(rect.top - bounds.top),
      width: Math.round(rect.width),
      height: Math.round(rect.height),
    }
  }
  const instance = definePrimitive({
    name: 'pin-geometry',
    state: () => ({ draft: null as ResizeDraft | null }),
    live: ['draft'],
    slots: () => ({}),
    api: context => createResize(context, {
      draft: 'draft',
      boxes: () => ({ card: start }),
      min: () => ({ width: 220, height: 150 }),
      max: () => ({ width: 540, height: 500 }),
      bounds: () => ({ left: 6, top: 6, right: Math.floor(bounds.width) - 6, bottom: Math.floor(bounds.height) - 6 }),
      message: ({ box, handle }) => handle === 'move'
        ? `卡片位置，横向 ${box.x}，纵向 ${box.y}`
        : `卡片尺寸，宽 ${box.width}，高 ${box.height}`,
      onDraftChange(draft) {
        preview(Boolean(draft))
        const b = draft?.box ?? start
        Object.assign(el.style, { left: `${b.x}px`, top: `${b.y}px`, width: `${b.width}px`, height: `${b.height}px` })
      },
      set({ card }) {
        commit(handle === 'move'
          ? { xRatio: card.x / Math.max(1, bounds.width), yRatio: card.y / Math.max(1, bounds.height) }
          : { width: Math.round(card.width), height: Math.round(card.height) })
        return true
      },
    }),
  })({ id: 'pin-geometry' })

  for (const [selector, action] of [['.pin-card-head', 'move'], ['.pin-resize-handle', 'se']] as const) {
    const grip = el.querySelector<HTMLElement>(selector)!
    grip.onpointerdown = event => {
      if (event.button !== 0 || event.defaultPrevented || instance.get().draft) return
      if (event.target instanceof Element && event.target.closest('button, input, textarea')) return
      measure(action)
      grip.focus({ preventScroll: true })
      instance.api.pointerdown(event, 'card', action, grip)
      event.preventDefault()
    }
    grip.onkeydown = event => {
      if (event.target !== grip || event.defaultPrevented || event.isComposing || instance.get().draft) return
      measure(action)
      if (instance.api.keydown(event, 'card', action)) event.stopPropagation()
    }
  }
  return () => instance.destroy()
}
