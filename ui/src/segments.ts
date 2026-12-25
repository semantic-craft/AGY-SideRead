import '@ui-sdk/web/segmented-control'

// Keep the native buttons and their delegated clicks. Arrow navigation changes
// the SDK value without clicking, so forward just that path after it commits.
export function renderSegments(root: HTMLElement, markup: string) {
  const focusedGroup = root.isConnected && root.querySelector('.seg-group:focus-within')?.getAttribute('aria-label')
  root.innerHTML = markup
  for (const group of root.querySelectorAll<HTMLElement>('.seg-group')) {
    const control = document.createElement('ui-segmented-control')
    for (const { name, value } of group.attributes) {
      if (name !== 'role') control.setAttribute(name, value)
    }
    const buttons = Array.from(group.querySelectorAll<HTMLButtonElement>(':scope > .seg-btn'))
    const selected = buttons.findIndex(button => button.classList.contains('is-active'))
    if (selected >= 0) control.setAttribute('default-value', String(selected))
    buttons.forEach((button, index) => {
      const item = document.createElement('ui-segmented-control-item')
      item.setAttribute('as-child', '')
      item.setAttribute('value', String(index))
      if (button.disabled) item.setAttribute('disabled', '')
      button.removeAttribute('aria-pressed')
      item.append(button)
      control.append(item)
    })
    control.addEventListener('valuechange', ({ detail }) => {
      if (detail.reason === 'item-press' || detail.value === null) return
      const target = buttons[Number(detail.value)]
      queueMicrotask(() => {
        if (target?.isConnected) target.click()
      })
    })
    group.replaceWith(control)
    if (focusedGroup && focusedGroup === control.getAttribute('aria-label')) {
      buttons[selected]?.focus({ preventScroll: true })
    }
  }
}
