import { bookTitle, colors, flattenTOC } from './state.ts'
import type { Book, Color, HighlightInput, SavedHighlight, TextQuote, TOCNode } from './state.ts'
import { icon } from './icons.ts'

export function formatHighlightsMarkdown(book: Book, toc: TOCNode[], highlights: SavedHighlight[]): string {
  const lines = [`# 《${bookTitle(book)}》高亮与笔记（${highlights.length} 条）`, '']
  if (book.authors) lines.push(`- 作者：${book.authors}`)
  if (book.kind === 'epub') {
    const key = book.parentItemKey || book.attachmentKey
    if (key) lines.push(`- Zotero itemKey: \`${key}\``)
  } else if (book.filePath) {
    const ticks = '`'.repeat(1 + Math.max(0, ...(book.filePath.match(/`+/g) ?? []).map(run => run.length)))
    const path = ticks.length > 1 ? ` ${book.filePath} ` : book.filePath
    lines.push(`- 文件：${ticks}${path}${ticks}`)
  }

  const chapters = new Map<string, string>()
  for (const node of flattenTOC(toc)) {
    if (!chapters.has(node.href)) chapters.set(node.href, node.title)
  }
  const groups = new Map<string, SavedHighlight[]>()
  for (const value of highlights) {
    const group = groups.get(value.chapterHref) ?? []
    group.push(value)
    groups.set(value.chapterHref, group)
    if (!chapters.has(value.chapterHref)) chapters.set(value.chapterHref, value.chapterHref)
  }
  const blockNumber = (id: string) => /^b\d+$/.test(id) ? Number(id.slice(1)) : Infinity
  for (const [href, title] of chapters) {
    const group = groups.get(href)
    if (!group) continue
    lines.push('', `## ${title}`)
    group.sort((a, b) => blockNumber(a.blockId) - blockNumber(b.blockId) || a.createdAt - b.createdAt)
    for (const value of group) {
      lines.push('', `- [\`${value.blockId}\`]`, ...value.quote.exact.split(/\r\n?|\n/).map(line => `  > ${line}`))
      if (value.note?.trim()) lines.push(`  - 笔记：${value.note.trim().replace(/\r\n?|\n/g, '\n    ')}`)
    }
  }
  return lines.join('\n') + '\n'
}

export function textQuote(text: string, start: number, end: number): TextQuote {
  return {
    exact: text.slice(start, end),
    prefix: Array.from(text.slice(0, start)).slice(-32).join(''),
    suffix: Array.from(text.slice(end)).slice(0, 32).join(''),
  }
}

export function findQuote(text: string, { exact, prefix = '', suffix = '' }: TextQuote): number {
  if (!exact) return -1
  let best = -1
  let bestScore = -1
  for (let start = text.indexOf(exact); start !== -1; start = text.indexOf(exact, start + 1)) {
    let before = 0
    while (before < prefix.length && start > before && text[start - 1 - before] === prefix[prefix.length - 1 - before]) before++
    let after = 0
    while (after < suffix.length && text[start + exact.length + after] === suffix[after]) after++
    const score = before + after
    if (score > bestScore) best = start
    else if (score === bestScore) best = -1
    bestScore = Math.max(bestScore, score)
  }
  return best
}

function blockText(block: HTMLElement) {
  const walker = document.createTreeWalker(block, NodeFilter.SHOW_TEXT)
  const nodes: Text[] = []
  let text = ''
  for (let node = walker.nextNode() as Text | null; node; node = walker.nextNode() as Text | null) {
    if (!node.length || node.parentElement?.closest('.note-card')) continue
    nodes.push(node)
    text += node.data
  }
  return { nodes, text }
}

function quoteRange(block: HTMLElement, quote: TextQuote): Range | undefined {
  const { nodes, text } = blockText(block)
  const start = findQuote(text, quote)
  if (start < 0) return
  const end = start + quote.exact.length
  let offset = 0
  let range: Range | undefined
  for (const node of nodes) {
    const next = offset + node.length
    if (!range && start < next) {
      range = new Range()
      range.setStart(node, start - offset)
    }
    if (range && end <= next) {
      range.setEnd(node, end - offset)
      return range
    }
    offset = next
  }
}

export function blockAt(prose: HTMLElement, id: string) {
  return prose.querySelector<HTMLElement>(`[data-block-id="${CSS.escape(id)}"]`)
}

function blockFor(node: Node) {
  return (node instanceof Element ? node : node.parentElement)?.closest<HTMLElement>('[data-block-id]')
}

const colorLabels = { amber: '琥珀', sage: '浅绿', sky: '天蓝', rose: '玫瑰' }
const swatches = (current?: Color) => colors.map(color =>
  `<button type="button" class="swatch-dot${color === current ? ' is-selected' : ''}" data-color="${color}" aria-label="${colorLabels[color]}" aria-pressed="${color === current}" style="background:var(--sr-dot-${color})"></button>`,
).join('')

type SelectionActions = {
  docId: string
  chapterHref: string
  canAttach: boolean
  canMessage: boolean
  save: (value: HighlightInput) => Promise<SavedHighlight>
  remove: (id: string) => Promise<void>
  attach: (value: HighlightInput) => Promise<void>
  ask: (value: HighlightInput) => Promise<void>
  copy: (value: HighlightInput) => Promise<void>
  onError: (error: unknown) => void
}

export function mountHighlights(
  prose: HTMLElement, viewport: HTMLElement, view: HTMLElement, saved: SavedHighlight[], actions: SelectionActions, signal: AbortSignal,
) {
  let current = saved
  let ranges: { value: SavedHighlight; range: Range }[] = []
  let toolbar: HTMLElement | undefined
  let note: HTMLElement | undefined
  let noteId: string | undefined
  let selectionTimer: number

  function clearToolbar() {
    toolbar?.remove()
    toolbar = undefined
  }

  function clearNote() {
    note?.remove()
    note = undefined
    noteId = undefined
  }

  function draw(highlights: SavedHighlight[]) {
    current = highlights
    if (noteId && !current.some(value => value.id === noteId)) clearNote()
    ranges = []
    for (const value of current) {
      const block = blockAt(prose, value.blockId)
      const range = block && quoteRange(block, value.quote)
      if (range) ranges.push({ value, range })
    }
    if (typeof CSS !== 'undefined' && 'highlights' in CSS && typeof Highlight !== 'undefined') {
      for (const color of colors) {
        const set = new Highlight()
        for (const { value, range } of ranges) if (value.color === color) set.add(range)
        CSS.highlights.set(`sr-hl-${color}`, set)
      }
    }
  }

  function showNote(value: HighlightInput) {
    clearToolbar()
    getSelection()?.removeAllRanges()
    const block = blockAt(prose, value.blockId)
    if (!block) return
    clearNote()
    const card = document.createElement('div')
    card.className = 'note-card'
    card.innerHTML = `<div class="note-card-head"><span>边注 · ${icon('note', 12)} <span data-note-block></span></span>
      <div class="swatches">${swatches(value.color)}
        <button type="button" class="tb-btn" data-close aria-label="关闭笔记">${icon('close', 13)}</button>
      </div></div>
      <textarea rows="2" class="note-body" aria-label="笔记内容" placeholder="写下笔记…"></textarea>
      <div class="note-actions"><div class="note-action-group">
        ${value.id ? `<button type="button" class="tb-btn" data-remove>${icon('trash', 12)}删除</button>` : ''}
        ${actions.canMessage ? `<button type="button" class="tb-btn" data-ask>${icon('chat', 12)}直接提问</button>` : ''}
      </div><div class="note-action-group">
        ${actions.canAttach ? `<button type="button" class="tb-btn is-active" data-attach>${icon('clip', 12)}附到对话</button>` : ''}
        <button type="button" class="tb-btn is-primary" data-save>保存笔记</button>
      </div></div>`
    const text = card.querySelector('textarea')!
    text.value = value.note ?? ''
    card.querySelector('[data-note-block]')!.textContent = value.blockId
    const container = block.closest('.sr-table-wrap, pre') ?? block
    if (container.tagName === 'LI') container.append(card)
    else container.after(card)
    note = card
    noteId = value.id
    const buttons = [...card.querySelectorAll('button')]
    let color = value.color
    const draft = () => ({ ...value, color, note: text.value })
    async function run(task: () => Promise<unknown>, close = false) {
      for (const button of buttons) button.disabled = true
      try {
        await task()
        if (close && note === card) clearNote()
      } catch (error) {
        if (!signal.aborted) actions.onError(error)
      } finally {
        for (const button of buttons) button.disabled = false
      }
    }
    card.onclick = event => {
      const button = (event.target as Element).closest('button')
      if (!button) return
      if (button.hasAttribute('data-close')) clearNote()
      if (button.hasAttribute('data-save')) void run(() => actions.save(draft()), true)
      if (button.hasAttribute('data-remove') && value.id) void run(() => actions.remove(value.id!), true)
      if (button.hasAttribute('data-attach')) void run(() => actions.attach(draft()))
      if (button.hasAttribute('data-ask')) void run(() => actions.ask(draft()))
      if (button.dataset.color) {
        color = button.dataset.color as Color
        for (const swatch of card.querySelectorAll('button[data-color]')) {
          swatch.classList.toggle('is-selected', swatch === button)
          swatch.setAttribute('aria-pressed', String(swatch === button))
        }
        if (value.id) void run(() => actions.save({ ...value, color }))
      }
    }
    text.focus({ preventScroll: true })
    if (card.getBoundingClientRect().bottom > viewport.getBoundingClientRect().bottom) card.scrollIntoView({ block: 'nearest' })
  }

  function showSelection() {
    clearToolbar()
    const selection = getSelection()
    if (!selection?.rangeCount || selection.isCollapsed) return
    const range = selection.getRangeAt(0)
    const block = blockFor(range.startContainer)
    if (!block || !prose.contains(block) || blockFor(range.endContainer) !== block ||
        (range.commonAncestorContainer instanceof Element ? range.commonAncestorContainer : range.commonAncestorContainer.parentElement)?.closest('.note-card')) return
    const { text } = blockText(block)
    const preceding = new Range()
    preceding.selectNodeContents(block)
    preceding.setEnd(range.startContainer, range.startOffset)
    const start = preceding.toString().length
    const quote = textQuote(text, start, start + range.toString().length)
    if (!quote.exact.trim()) return
    const value: HighlightInput = {
      docId: actions.docId, chapterHref: actions.chapterHref, blockId: block.dataset.blockId!, quote, color: 'amber',
    }
    const existing = current.find(item => item.blockId === value.blockId && item.quote.exact === quote.exact &&
      item.quote.prefix === quote.prefix && item.quote.suffix === quote.suffix)
    const draft = existing ?? value
    const menu = document.createElement('div')
    menu.className = 'sel-toolbar'
    menu.setAttribute('role', 'toolbar')
    menu.setAttribute('aria-label', '划词高亮与附到对话')
    menu.innerHTML = `<div class="swatches">${swatches(existing?.color)}</div><span class="tb-sep"></span>
      <button type="button" class="tb-btn" data-note>${icon('note', 12)}笔记</button>
      ${actions.canAttach ? `<button type="button" class="tb-btn is-primary" data-attach>${icon('clip', 12)}附到对话</button>` : ''}
      <button type="button" class="tb-btn" data-copy>${icon('copy', 12)}复制</button>`
    menu.onmousedown = event => event.preventDefault()
    menu.onkeydown = event => { if (event.key === 'Escape') clearToolbar() }
    menu.onclick = event => {
      const button = (event.target as Element).closest('button')
      if (!button || button.disabled) return
      if (button.hasAttribute('data-note')) {
        showNote(draft)
        return
      }
      const task = button.dataset.color
        ? () => actions.save({ ...draft, color: button.dataset.color as Color })
        : button.hasAttribute('data-attach') ? () => actions.attach(draft) : () => actions.copy(draft)
      menu.querySelectorAll('button').forEach(control => { control.disabled = true })
      void task().then(() => {
        if (toolbar === menu) {
          selection.removeAllRanges()
          clearToolbar()
        }
      }, error => {
        if (!signal.aborted) actions.onError(error)
        menu.querySelectorAll('button').forEach(control => { control.disabled = false })
      })
    }

    const selectionRect = range.getBoundingClientRect()
    const pane = view.getBoundingClientRect()
    if (selectionRect.bottom < viewport.getBoundingClientRect().top || selectionRect.top > viewport.getBoundingClientRect().bottom) return
    toolbar = menu
    view.append(menu)
    const left = selectionRect.left + (selectionRect.width - menu.offsetWidth) / 2 - pane.left
    const above = selectionRect.top - menu.offsetHeight - 6
    const candidate = above >= viewport.getBoundingClientRect().top ? above : selectionRect.bottom + 6
    const origin = menu.offsetParent?.getBoundingClientRect() ?? pane
    menu.style.left = `${Math.max(6, Math.min(pane.width - menu.offsetWidth - 6, left)) + pane.left - origin.left}px`
    menu.style.top = `${Math.max(viewport.getBoundingClientRect().top, Math.min(candidate, pane.bottom - menu.offsetHeight - 6)) - origin.top}px`
  }

  function scheduleSelection() {
    clearTimeout(selectionTimer)
    selectionTimer = window.setTimeout(showSelection, 60)
  }
  prose.addEventListener('mouseup', scheduleSelection, { signal })
  prose.addEventListener('keyup', scheduleSelection, { signal })
  prose.addEventListener('touchend', scheduleSelection, { signal, passive: true })
  document.addEventListener('selectionchange', () => {
    if (getSelection()?.isCollapsed) clearToolbar()
  }, { signal })
  prose.addEventListener('click', event => {
    if (!getSelection()?.isCollapsed || (event.target as Element).closest('a, .note-card')) return
    const hit = ranges.find(({ range }) => Array.from(range.getClientRects()).some(rect =>
      event.clientX >= rect.left && event.clientX <= rect.right && event.clientY >= rect.top && event.clientY <= rect.bottom))
    if (hit) showNote(hit.value)
  }, { signal })
  viewport.addEventListener('scroll', clearToolbar, { passive: true, signal })
  signal.addEventListener('abort', () => {
    clearTimeout(selectionTimer)
    clearToolbar()
    clearNote()
    if (typeof CSS !== 'undefined' && 'highlights' in CSS) {
      for (const color of colors) CSS.highlights.delete(`sr-hl-${color}`)
    }
  }, { once: true })
  draw(saved)
  return { draw, dismissSelection: clearToolbar }
}
