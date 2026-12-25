import '@ui-sdk/web/toolbar'

// Retain the native buttons, their labels and the reader's delegated actions.
export function wrapToolbarButtons(root: HTMLElement) {
  for (const button of root.querySelectorAll('button')) {
    const item = document.createElement('ui-toolbar-button')
    if (button.disabled) {
      item.setAttribute('disabled', '')
      item.setAttribute('focusable-when-disabled', 'false')
    }
    button.replaceWith(item)
    item.append(button)
  }
}
