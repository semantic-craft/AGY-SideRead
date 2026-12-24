import '@ui-sdk/web/toolbar'

// Retain the native buttons, their labels and the reader's delegated actions.
export function wrapToolbarButtons(root: HTMLElement) {
  for (const button of root.querySelectorAll('button')) {
    const item = document.createElement('ui-toolbar-button')
    button.replaceWith(item)
    item.append(button)
  }
}
