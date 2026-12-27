import type { Book } from './state.ts'

export const referencePrefix = 'https://sideread.invalid/read/'

// One instance per host iframe. Keep only navigation metadata here. The
// reading position is flushed by the reader before another book is mounted.
export function bookTabs(view: HTMLElement, select: (docId: string) => void, resolve: (url: string) => void,
                         advertise: (patterns: string[]) => void) {
  const nav = document.createElement('nav')
  nav.className = 'book-tabs'
  nav.setAttribute('aria-label', '本对话打开的书')
  nav.hidden = true
  view.before(nav)
  const books = new Map<string, { title: string; pattern: string }>()
  let active = ''
  function render() {
    nav.replaceChildren()
    nav.hidden = !books.size || (Boolean(active) && books.size === 1)
    for (const [id, { title }] of books) {
      const wrapper = document.createElement('div')
      const tab = document.createElement('button')
      tab.textContent = tab.title = title
      tab.setAttribute('aria-current', String(active === id))
      tab.onclick = () => { if (id !== active) select(id) }
      wrapper.append(tab)
      if (active !== id) {
        const close = document.createElement('button')
        close.setAttribute('aria-label', '关闭 ' + title)
        close.textContent = '×'
        close.onclick = () => { books.delete(id); render() }
        wrapper.append(close)
      }
      nav.append(wrapper)
    }
    nav.querySelector('[aria-current=true]')?.scrollIntoView({ block: 'nearest', inline: 'nearest' })
    document.title = books.get(active)?.title || 'SideRead'
    advertise([...books.values()].map(b => b.pattern))
  }
  return {
    open(book: Book, pattern?: string) {
      if (!pattern) return
      active = book.docId
      books.set(active, { title: book.title, pattern })
      render()
    },
    shelf() {
      active = ''
      render()
      // Paste a reference on the shelf even if the host did not route a link.
      const input = view.querySelector<HTMLInputElement>('input[data-query]')
      if (input) input.placeholder = '搜索书名、作者或粘贴 SideRead 引文链接'
      input?.addEventListener('paste', e => {
        const link = e.clipboardData?.getData('text/plain').trim()
        if (link?.startsWith(referencePrefix)) {
          e.preventDefault()
          resolve(link)
        }
      })
    },
  }
}
