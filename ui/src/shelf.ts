import { call, escapeHTML as html, reportError } from './api.ts'
import { icon } from './icons.ts'
import { bookTitle, isShelfFilter, percent, state } from './state.ts'
import type { Book, BookInput, Bootstrap, Collection, ShelfFilter } from './state.ts'

const pageSize = 24
const coverColors = [
  ['var(--sr-bg-secondary)', 'var(--sr-text)', '#b45309'],
  ['#38332c', '#f5eee3', '#a78b60'],
  ['#3d2e27', '#f6efe7', '#c2410c'],
  ['#2b3a34', '#eef2ec', '#65a30d'],
  ['var(--sr-bg-secondary)', 'var(--sr-text)', '#64748b'],
  ['var(--sr-bg-secondary)', 'var(--sr-text)', '#854d0e'],
]

export function parseLocalFileInput(rawPath: string): BookInput | undefined {
  const trimmed = rawPath.trim()
  if (/\.pdf$/i.test(trimmed)) return { pdfPath: trimmed }
  if (/\.(md|markdown)$/i.test(trimmed)) return { markdownPath: trimmed }
  return undefined
}

function cover(book: Book, large = false) {
  const hash = Array.from(book.docId).reduce((value, ch) => (31 * value + ch.codePointAt(0)!) >>> 0, 0)
  const words = bookTitle(book).match(/[\p{L}\p{N}]+/gu) ?? []
  const initials = words.length > 1 ? words.slice(0, 2).map(word => Array.from(word)[0]).join('') : Array.from(words[0] ?? 'SR').slice(0, 2).join('')
  const [bg, ink, spine] = book.kind === 'markdown'
    ? ['var(--sr-bg-secondary)', 'var(--sr-text)', '#0f766e']
    : book.kind === 'pdf'
      ? ['var(--sr-bg-secondary)', 'var(--sr-text)', '#1e40af']
      : coverColors[hash % coverColors.length]
  const mono = book.kind === 'markdown' ? 'MD' : html(initials.toUpperCase())
  const kindLabel = book.kind === 'markdown' ? 'LOCAL' : book.kind === 'pdf' ? 'PDF' : 'EPUB'
  const image = book.coverDataUri && /^data:image\//i.test(book.coverDataUri)
    ? `<img src="${html(book.coverDataUri)}" alt="" loading="lazy">` : ''
  return `<span class="${large ? 'cover-thumb' : 'cover-sm'}" style="background:${bg};color:${ink};--cover-spine:${spine}" aria-hidden="true">
    <span class="cover-mono">${mono}</span>
    <span class="cover-kind">${kindLabel}</span>${image}
  </span>`
}

function row(book: Book) {
  const kindTag = book.kind === 'markdown'
    ? '<span class="tag is-accent">本地 Markdown</span>'
    : book.kind === 'pdf'
      ? `<span class="tag is-pdf">${book.docId.startsWith('pdf:') ? '本地 PDF' : 'PDF'}</span>`
      : ''
  const extraTags = book.editionLabel
    ? `${book.attachmentKey ? `<span class="tag is-mono">${html(book.attachmentKey)}</span>` : ''}<span class="tag">${html(book.editionLabel)}</span>`
    : ''
  return `<button type="button" class="book-row" data-book="${html(book.docId)}" title="${html(bookTitle(book))}">
    ${cover(book)}
    <span class="book-meta">
      <span class="book-title">${html(bookTitle(book))}</span>
      <span class="book-author">${html(book.authors ?? book.filePath ?? '')}</span>
      ${kindTag || extraTags ? `<span class="book-tags">${kindTag}${extraTags}</span>` : ''}
    </span>
    <span class="book-pct">${book.hasProgress ? percent(book.progressPct) + '%' : '未读'}</span>
  </button>`
}

function collectionOptions(collections: Collection[], depth = 0): string {
  return collections.map(collection => `<option value="${html(collection.key)}">${'　'.repeat(depth)}${html(collection.name)} · ${collection.epubCount}</option>${collectionOptions(collection.children ?? [], depth + 1)}`).join('')
}

export function mountShelf(
  view: HTMLElement, boot: Bootstrap, open: (input: BookInput) => Promise<void>, lifetime: AbortSignal, initialQuery = '',
) {
  const collections = boot.collections ?? []
  const recent = boot.recent ?? []
  const featured = collections.slice(0, 2)
  let resume = recent[0]
  let items: Book[] = []
  let total = 0
  let query = initialQuery
  let filter: ShelfFilter = 'all'
  let collectionKey = ''
  let loaded = false
  let pending = false
  let listAbort: AbortController | undefined
  let timer: number

  view.innerHTML = `
    <header class="top-rail"><div class="rail-left">${icon('book', 16)}
      <span class="rail-title shelf-title">SideRead</span><span class="tag is-mono" data-epubs></span>
    </div><button type="button" class="icon-btn is-subtle" data-md-toggle aria-expanded="false">${icon('file', 13)}打开本地文件</button></header>
    <div class="md-strip" hidden><div class="search-box"><input type="text" placeholder="本地 .pdf、.md 或 .markdown 路径" aria-label="本地文件路径" spellcheck="false"></div>
      <button type="button" class="icon-btn is-accent" data-md-open>打开</button></div>
    <div class="shelf-search-wrap">
      <div class="search-box">${icon('search')}<input data-query type="search" placeholder="搜索书名、作者或本地路径" aria-label="搜索书库"></div>
      <div class="chip-row"></div>
    </div>
    <main class="pane-body"><div class="shelf-content"><section data-resume hidden></section>
      <section><div class="section-head"><span class="section-label">Zotero 书库与本地文献</span><span class="rail-meta" data-total></span></div>
        <div class="book-list" aria-live="polite"></div><button type="button" class="icon-btn is-subtle load-more" hidden>加载更多</button></section>
    </div></main>
    <footer class="status-foot"><span title="${html(boot.zoteroError ?? '')}">${boot.zoteroAvailable ? '只读快照 · Zotero' : 'Zotero 不可用 · 仍可打开本地 PDF 与 Markdown'}</span></footer>`

  const search = view.querySelector<HTMLInputElement>('[data-query]')!
  const list = view.querySelector<HTMLElement>('.book-list')!
  const more = view.querySelector<HTMLButtonElement>('.load-more')!
  const chips = view.querySelector<HTMLElement>('.chip-row')!
  const resumeSlot = view.querySelector<HTMLElement>('[data-resume]')!
  search.value = query

  function renderChips() {
    const allCount = state.epubCount === undefined && state.pdfCount === undefined && state.markdownCount === undefined
      ? undefined
      : (state.epubCount ?? 0) + (state.pdfCount ?? 0) + (state.markdownCount ?? 0)
    view.querySelector('[data-epubs]')!.textContent = allCount === undefined ? '文献库' : `${allCount} 册`
    const chip = (label: string, key: string, active: boolean, count?: number) =>
      `<button type="button" class="chip${active ? ' is-active' : ''}" data-chip="${html(key)}" aria-pressed="${active}">${html(label)}${count === undefined ? '' : ` <span class="chip-count">${count}</span>`}</button>`
    chips.innerHTML = chip('全部', 'all', filter === 'all' && !collectionKey, allCount) +
      chip('最近阅读', 'recent', filter === 'recent', recent.length) +
      chip('EPUB', 'epub', filter === 'epub', state.epubCount) +
      chip('PDF', 'pdf', filter === 'pdf', state.pdfCount) +
      chip('本地 MD', 'markdown', filter === 'markdown', state.markdownCount) +
      featured.map(collection => chip(collection.name, collection.key, collectionKey === collection.key, collection.epubCount)).join('') +
      (collections.length > 2 || collections.some(c => c.children?.length)
        ? `<select class="chip collection-select" aria-label="更多 Zotero 集合"><option value="">更多集合</option>${collectionOptions(collections)}</select>` : '')
    const select = chips.querySelector('select')
    if (select) select.value = collectionKey
  }

  function renderResume() {
    const matchesFilter = filter === 'all' || filter === 'recent' || resume?.kind === filter
    const visible = Boolean(resume) && matchesFilter &&
      (!collectionKey || resume.collectionKeys?.includes(collectionKey)) &&
      (!query.trim() || query.trim().toLowerCase().split(/\s+/).every(part =>
        [resume.title, resume.authors, resume.filePath, resume.editionLabel, resume.attachmentKey, resume.parentItemKey].join(' ').toLowerCase().includes(part)))
    resumeSlot.hidden = !visible
    if (!visible) return
    resume = items.find(book => book.docId === resume.docId && book.coverDataUri) ?? resume
    const value = percent(resume.progressPct)
    resumeSlot.innerHTML = `<div class="section-head"><span class="section-label">继续阅读</span><span class="rail-meta">自动同步进度</span></div>
      <div class="resume-card">${cover(resume, true)}<div class="resume-info">
        <span class="resume-title" title="${html(bookTitle(resume))}">${html(bookTitle(resume))}</span>
        <span class="resume-sub">${html(resume.authors ?? resume.filePath ?? '')}</span>
        <div class="resume-prog-row"><div class="mini-bar"><div class="mini-bar-fill" style="width:${value}%"></div></div><span class="rail-meta">${value}%</span></div>
      </div><button type="button" class="icon-btn is-accent" data-book="${html(resume.docId)}">继续</button></div>`
  }

  function renderItems() {
    list.innerHTML = items.map(row).join('') || `<div class="empty-state">${loaded ? '没有符合条件的书目' : '正在载入书库…'}</div>`
    view.querySelector('[data-total]')!.textContent = loaded ? `${total} 本` : ''
    more.hidden = items.length >= total
    renderResume()
  }

  function abortList() {
    clearTimeout(timer)
    listAbort?.abort()
    pending = false
  }

  async function load(append = false) {
    if (pending || lifetime.aborted) return
    pending = true
    more.disabled = true
    const controller = new AbortController()
    listAbort = controller
    const signal = AbortSignal.any([controller.signal, lifetime])
    try {
      const data = await call('list_books', { filter, collectionKey, query: query.trim(), limit: pageSize, offset: append ? items.length : 0 }, signal)
      items = append ? [...items, ...data.items] : data.items
      total = data.total
      loaded = true
      renderItems()
    } catch (error) {
      if (!signal.aborted) {
        reportError(error)
        if (!append) {
          list.innerHTML = '<button type="button" class="icon-btn is-subtle load-more" data-retry>重新载入</button>'
        }
      }
    } finally {
      if (listAbort === controller) {
        pending = false
        more.disabled = false
      }
    }
  }

  function refilter(debounce = false) {
    abortList()
    items = []
    total = 0
    loaded = false
    renderItems()
    if (debounce) timer = window.setTimeout(() => void load(), 220)
    else void load()
  }

  search.oninput = () => { query = search.value; refilter(true) }
  chips.onclick = event => {
    const target = event.target instanceof Element ? event.target.closest<HTMLButtonElement>('[data-chip]') : null
    if (!target) return
    const key = target.dataset.chip
    if (!key) return
    const nextFilter: ShelfFilter = isShelfFilter(key) ? key : 'all'
    const nextCollection = featured.some(collection => collection.key === key) ? key : ''
    if (nextFilter === filter && nextCollection === collectionKey) return
    filter = nextFilter
    collectionKey = nextCollection
    renderChips()
    chips.querySelector<HTMLButtonElement>('[aria-pressed="true"]')?.focus()
    refilter()
  }
  chips.onchange = event => {
    if (!(event.target instanceof HTMLSelectElement)) return
    filter = 'all'
    collectionKey = event.target.value
    renderChips()
    chips.querySelector('select')?.focus()
    refilter()
  }
  more.onclick = () => void load(true)
  const mdToggle = view.querySelector<HTMLButtonElement>('[data-md-toggle]')!
  const mdStrip = view.querySelector<HTMLElement>('.md-strip')!
  const path = mdStrip.querySelector('input')!
  const mdOpen = mdStrip.querySelector('button')!
  mdToggle.onclick = () => {
    mdStrip.hidden = !mdStrip.hidden
    mdToggle.setAttribute('aria-expanded', String(!mdStrip.hidden))
    if (!mdStrip.hidden) path.focus()
  }
  async function openLocalFile() {
    const parsed = parseLocalFileInput(path.value)
    if (!parsed) {
      reportError(new Error('请输入 .pdf、.md 或 .markdown 文件路径'))
      path.focus()
      return
    }
    if (mdOpen.disabled) return
    mdOpen.disabled = true
    try { await open(parsed) } finally { mdOpen.disabled = false }
  }
  mdOpen.onclick = () => void openLocalFile()
  path.onkeydown = event => {
    if (event.key === 'Enter' && !event.isComposing) void openLocalFile()
    if (event.key === 'Escape') { mdToggle.click(); mdToggle.focus() }
  }
  view.onclick = event => {
    const button = event.target instanceof Element ? event.target.closest<HTMLButtonElement>('button') : null
    if (button?.dataset.book) void open({ docId: button.dataset.book })
    if (button?.hasAttribute('data-retry')) void load()
  }

  renderChips()
  renderItems()
  void load()
  const epubTotal = call('list_books', { filter: 'epub', limit: 1 }, lifetime)
  const pdfTotal = call('list_books', { filter: 'pdf', limit: 1 }, lifetime)
  const markdownTotal = call('list_books', { filter: 'markdown', limit: 1 }, lifetime)
  void Promise.all([epubTotal, pdfTotal, markdownTotal]).then(([epubRes, pdfRes, mdRes]) => {
    if (lifetime.aborted) return
    state.epubCount = epubRes.total
    state.pdfCount = pdfRes.total
    state.markdownCount = mdRes.total
    renderChips()
  }, () => {})
  if ((resume?.kind === 'epub' || resume?.kind === 'pdf') && !resume.coverDataUri) {
    void call('list_books', { filter: 'recent', limit: 1 }, lifetime).then(result => {
      const book = result.items[0]
      if (!lifetime.aborted && book?.docId === resume.docId && book.coverDataUri && !resume.coverDataUri) {
        resume = book
        renderResume()
      }
    }, () => {})
  }
  lifetime.addEventListener('abort', abortList, { once: true })
}
