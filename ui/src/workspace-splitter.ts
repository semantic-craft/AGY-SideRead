import { bindDrag, dragThreshold } from '@ui-sdk/core'

export function bindWorkspaceSplitter(
  bar: HTMLElement, workspace: HTMLElement, panel: HTMLElement, horizontalLayout: () => boolean, signal: AbortSignal,
) {
  let width = 360
  let height: number | undefined
  let stop: (() => void) | undefined

  function bounds() {
    const box = workspace.getBoundingClientRect()
    return horizontalLayout()
      ? { min: 280, max: Math.max(280, Math.min(520, Math.round(box.width - 320))), current: width }
      : { min: 160, max: Math.max(160, Math.round(box.height * 0.65)), current: height ?? Math.round(box.height * 0.42) }
  }

  function sync() {
    const wide = horizontalLayout()
    bar.setAttribute('aria-orientation', wide ? 'vertical' : 'horizontal')
    if (bar.hidden) return
    const { min, max, current } = bounds()
    workspace.style.setProperty('--sr-wb-width', width + 'px')
    if (height === undefined) workspace.style.removeProperty('--sr-wb-tray-h')
    else workspace.style.setProperty('--sr-wb-tray-h', height + 'px')
    bar.setAttribute('aria-valuemin', String(min))
    bar.setAttribute('aria-valuemax', String(max))
    bar.setAttribute('aria-valuenow', String(Math.min(max, Math.max(min, current))))
    bar.setAttribute('aria-valuetext', bar.getAttribute('aria-valuenow') + ' 像素')
  }

  function setSize(size: number) {
    const { min, max } = bounds()
    const value = Math.round(Math.max(min, Math.min(max, size)))
    if (horizontalLayout()) width = value
    else height = value
    sync()
  }

  bar.addEventListener('pointerdown', event => {
    if (event.button !== 0 || !event.isPrimary) return
    event.preventDefault()
    bar.focus({ preventScroll: true })
    stop?.()
    const wide = horizontalLayout()
    const box = panel.getBoundingClientRect()
    const initialWidth = width, initialHeight = height
    stop = bindDrag(bar, event, {
      threshold: dragThreshold,
      cancelOnEscape: true,
      onStart: () => { bar.classList.add('is-dragging') },
      onMove: ({ x, y }) => {
        if (wide === horizontalLayout()) setSize(wide ? box.width + event.clientX - x : box.height + event.clientY - y)
      },
      onEnd: (_, canceled) => {
        stop = undefined
        bar.classList.remove('is-dragging')
        if (canceled || wide !== horizontalLayout()) {
          width = initialWidth
          height = initialHeight
          sync()
        }
      },
    })
  }, { signal })
  bar.addEventListener('keydown', e => {
    if (e.isComposing || e.ctrlKey || e.metaKey || e.altKey) return
    const { min, max, current } = bounds()
    const wide = horizontalLayout()
    const value = e.key === 'Home' ? min : e.key === 'End' ? max
      : e.key === (wide ? 'ArrowLeft' : 'ArrowUp') ? current + 20
      : e.key === (wide ? 'ArrowRight' : 'ArrowDown') ? current - 20 : undefined
    if (value !== undefined) {
      e.preventDefault()
      setSize(value)
    }
  }, { signal })
  signal.addEventListener('abort', () => stop?.(), { once: true })
  return Object.assign(sync, { setSize })
}
