import '@ui-sdk/web/segmented-control'
import '@ui-sdk/web/tabs'
import { call, canMessage, escapeHTML as html, reportError, sendQuestion } from './api.ts'
import { icon } from './icons.ts'
import { TEST_IDS } from './selectors.ts'
import { bookTitle, buildDiscoverPrompt, buildExternalImportPrompt, isShelfFilter, percent, state } from './state.ts'
import type { Book, BookInput, Bootstrap, Collection, RecommendationItem, ShelfFilter } from './state.ts'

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

function libraryFormatTag(item: RecommendationItem): string {
  const kind = item.bookKind ?? (item.docId?.startsWith('pdf:') ? 'pdf' : item.docId?.startsWith('md:') ? 'markdown' : undefined)
  switch (kind) {
    case 'pdf': return '<span class="tag is-pdf">PDF</span>'
    case 'markdown': return '<span class="tag is-accent">MD</span>'
    case 'epub': return '<span class="tag">EPUB</span>'
    default: return '<span class="tag">Zotero</span>'
  }
}

function recommendationCard(item: RecommendationItem): string {
  const badgeTag = item.badge ? `<span class="tag is-accent">${html(item.badge)}</span>` : ''
  if (item.kind === 'library') {
    const meta = [item.authors, item.year].filter(Boolean).join(' · ')
    const unavailTag = item.docId ? '' : '<span class="tag is-muted">暂缺本地可读附件</span>'
    const body = `<span class="rec-card-main">
      <span class="rec-tags">${libraryFormatTag(item)}${badgeTag}${unavailTag}</span>
      <span class="rec-title">${html(item.title)}</span>
      ${meta ? `<span class="rec-meta">${html(meta)}</span>` : ''}
      <span class="rec-reason">${html(item.reason)}</span>
    </span>`
    if (item.docId) {
      return `<button type="button" class="rec-card is-library is-clickable" data-book="${html(item.docId)}" title="${html(item.title)}">${body}</button>`
    }
    return `<div class="rec-card is-library is-unavailable" title="${html(item.title)}">${body}</div>`
  }

  const sourceLabel = !item.source ? '站外' : item.source.toLowerCase() === 'exa' ? 'Exa' : item.source
  const meta = [item.authors, item.year, item.doi ? `DOI: ${item.doi}` : ''].filter(Boolean).join(' · ')
  const action = canMessage()
    ? `<button type="button" class="icon-btn is-subtle rec-import-btn" data-import-rec="${html(item.id)}">${icon('plus', 12)}下载并导入</button>`
    : ''
  return `<div class="rec-card is-external" title="${html(item.url ?? item.doi ?? item.title)}">
    <span class="rec-card-main">
      <span class="rec-tags"><span class="tag is-external">${html(sourceLabel)}</span>${badgeTag}</span>
      <span class="rec-title">${html(item.title)}</span>
      ${meta ? `<span class="rec-meta">${html(meta)}</span>` : ''}
      <span class="rec-reason">${html(item.reason)}</span>
    </span>
    ${action}
  </div>`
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
  let recommendations = boot.recommendations
  let recTab: 'library' | 'external' = 'library'
  let recExpanded = false
  let items: Book[] = []
  let total = 0
  let query = initialQuery
  let filter: ShelfFilter = 'all'
  let collectionKey = ''
  let loaded = false
  let pending = false
  let listAbort: AbortController | undefined
  let timer: number

  view.dataset.testid = TEST_IDS.shelfRoot
  view.innerHTML = `
    <header class="top-rail"><div class="rail-left">${icon('book', 16)}
      <span class="rail-title shelf-title">SideRead</span><span class="tag is-mono" data-epubs></span>
    </div><div class="rail-right">
      <button type="button" class="icon-btn is-subtle" data-discover${canMessage() ? '' : ' hidden disabled'}>${icon('sparkles', 13)}发现相关文献</button>
      <button type="button" class="icon-btn is-subtle" data-md-toggle data-testid="${TEST_IDS.shelfLocalToggle}" aria-expanded="false">${icon('file', 13)}打开本地文件</button>
    </div></header>
    <div class="md-strip" hidden><div class="search-box"><input type="text" data-testid="${TEST_IDS.shelfLocalInput}" placeholder="本地 .pdf、.md 或 .markdown 路径" aria-label="本地文件路径" spellcheck="false"></div>
      <button type="button" class="icon-btn is-accent" data-md-open data-testid="${TEST_IDS.shelfLocalOpen}">打开</button></div>
    <div class="shelf-search-wrap">
      <div class="search-box">${icon('search')}<input data-query data-testid="${TEST_IDS.shelfSearch}" type="search" placeholder="搜索书名、作者或本地路径" aria-label="搜索书库"></div>
      <div class="chip-row"></div>
    </div>
    <main class="pane-body"><div class="shelf-content"><section class="rec-section" data-recommendations hidden></section><section data-resume hidden></section>
      <section><div class="section-head"><span class="section-label">Zotero 书库与本地文献</span><span class="rail-meta" data-total></span></div>
        <div class="book-list" data-testid="${TEST_IDS.shelfBookList}" aria-live="polite"></div><button type="button" class="icon-btn is-subtle load-more" hidden>加载更多</button></section>
    </div></main>
    <footer class="status-foot"><span title="${html(boot.zoteroError ?? '')}">${boot.zoteroAvailable ? '只读快照 · Zotero' : 'Zotero 不可用 · 仍可打开本地 PDF 与 Markdown'}</span></footer>`

  const search = view.querySelector<HTMLInputElement>('[data-query]')!
  const list = view.querySelector<HTMLElement>('.book-list')!
  const more = view.querySelector<HTMLButtonElement>('.load-more')!
  const chips = view.querySelector<HTMLElement>('.chip-row')!
  const recSlot = view.querySelector<HTMLElement>('[data-recommendations]')!
  const resumeSlot = view.querySelector<HTMLElement>('[data-resume]')!
  search.value = query

  function renderRecommendations() {
    const recItems = recommendations?.items ?? []
    if (!recommendations || recItems.length === 0) {
      recSlot.hidden = true
      recSlot.innerHTML = ''
      return
    }
    recSlot.hidden = false
    const libItems = recItems.filter(item => item.kind === 'library')
    const extItems = recItems.filter(item => item.kind === 'external')
    if (recTab === 'library' && libItems.length === 0) recTab = 'external'
    if (recTab === 'external' && extItems.length === 0) recTab = 'library'
    const refreshBtn = canMessage()
      ? '<button type="button" class="icon-btn is-subtle rec-head-btn" data-discover-refresh>重新推荐</button>'
      : ''
    function panel(items: RecommendationItem[], expanded: boolean) {
      const visible = expanded ? items : items.slice(0, 3)
      const toggle = items.length > 3
        ? `<button type="button" class="icon-btn is-subtle rec-toggle-btn" data-rec-toggle aria-expanded="${expanded}">${expanded ? '收起推荐' : `展开其余 ${items.length - visible.length} 条`}</button>`
        : ''
      return `<div class="rec-list">${visible.map(recommendationCard).join('')}</div>${toggle}`
    }
    const tabsHTML = libItems.length > 0 && extItems.length > 0
      ? `<ui-tabs default-value="${recTab}">
          <ui-tabs-list class="rec-tabs" aria-label="推荐来源">
            <ui-tabs-tab value="library"><button type="button" class="chip" data-rec-tab="library">书库可直读 <span class="chip-count">${libItems.length}</span></button></ui-tabs-tab>
            <ui-tabs-tab value="external"><button type="button" class="chip" data-rec-tab="external">站外补充 <span class="chip-count">${extItems.length}</span></button></ui-tabs-tab>
          </ui-tabs-list>
          <ui-tabs-panel keep-mounted value="library"></ui-tabs-panel>
          <ui-tabs-panel keep-mounted value="external"></ui-tabs-panel>
        </ui-tabs>`
      : '<div data-rec-panel></div>'
    recSlot.innerHTML = `<div class="section-head rec-head">
        <span class="section-label rec-label" title="项目推荐 · ${html(recommendations.projectLabel)}">项目推荐 · ${html(recommendations.projectLabel)}</span>
        <div class="rec-actions">${refreshBtn}<button type="button" class="icon-btn is-subtle rec-head-btn" data-clear-recs>清空</button></div>
      </div>
      ${recommendations.summary ? `<p class="rec-summary">${html(recommendations.summary)}</p>` : ''}
      ${tabsHTML}`
    const tabs = recSlot.querySelector('ui-tabs')
    function renderPanel() {
      const target = recSlot.querySelector<HTMLElement>(tabs ? `ui-tabs-panel[value="${recTab}"]` : '[data-rec-panel]')!
      target.innerHTML = panel(recTab === 'library' ? libItems : extItems, recExpanded)
      const toggle = target.querySelector<HTMLButtonElement>('[data-rec-toggle]')
      if (toggle) toggle.onclick = () => {
        recExpanded = !recExpanded
        renderPanel()
        target.querySelector<HTMLButtonElement>('[data-rec-toggle]')?.focus({ preventScroll: true })
      }
      for (const button of recSlot.querySelectorAll<HTMLElement>('[data-rec-tab]')) {
        button.classList.toggle('is-active', button.dataset.recTab === recTab)
      }
    }
    tabs?.addEventListener('valuechange', ({ detail: { value } }) => {
      if (value !== 'library' && value !== 'external') return
      tabs.querySelector(`ui-tabs-panel[value="${recTab}"]`)?.replaceChildren()
      recTab = value
      recExpanded = false
      renderPanel()
    })
    renderPanel()
  }

  function renderChips() {
    const allCount = state.epubCount === undefined && state.pdfCount === undefined && state.markdownCount === undefined
      ? undefined
      : (state.epubCount ?? 0) + (state.pdfCount ?? 0) + (state.markdownCount ?? 0)
    view.querySelector('[data-epubs]')!.textContent = allCount === undefined ? '文献库' : `${allCount} 册`
    const focused = chips.querySelector(':focus')
    const selected = collectionKey ? `collection:${collectionKey}` : filter
    const chip = (label: string, key: string, count?: number, value = key) =>
      `<ui-segmented-control-item as-child value="${html(value)}"><button type="button" class="chip${value === selected ? ' is-active' : ''}" data-chip="${html(key)}">${html(label)}${count === undefined ? '' : ` <span class="chip-count">${count}</span>`}</button></ui-segmented-control-item>`
    const hasChip = !collectionKey || featured.some(collection => collection.key === collectionKey)
    chips.innerHTML = `<ui-segmented-control style="display:contents" aria-label="书库筛选"${hasChip ? ` default-value="${html(selected)}"` : ''}>` +
      chip('全部', 'all', allCount) +
      chip('最近阅读', 'recent', recent.length) +
      chip('EPUB', 'epub', state.epubCount) +
      chip('PDF', 'pdf', state.pdfCount) +
      chip('本地 MD', 'markdown', state.markdownCount) +
      featured.map(collection => chip(collection.name, collection.key, collection.epubCount, `collection:${collection.key}`)).join('') +
      '</ui-segmented-control>' +
      (collections.length > 2 || collections.some(c => c.children?.length)
        ? `<select class="chip collection-select" aria-label="更多 Zotero 集合"><option value="">更多集合</option>${collectionOptions(collections)}</select>` : '')
    const select = chips.querySelector('select')
    if (select) select.value = collectionKey
    const control = chips.querySelector('ui-segmented-control')!
    control.addEventListener('valuechange', ({ detail: { value } }) => {
      if (!value) return
      filter = isShelfFilter(value) ? value : 'all'
      collectionKey = value.startsWith('collection:') ? value.slice('collection:'.length) : ''
      if (select) select.value = collectionKey
      for (const item of control.querySelectorAll('ui-segmented-control-item')) {
        item.querySelector('button')!.classList.toggle('is-active', item.getAttribute('value') === value)
      }
      refilter()
    })
    if (focused instanceof HTMLSelectElement) select?.focus()
    else if (focused) control.querySelector<HTMLButtonElement>('button.is-active, button[tabindex="0"]')?.focus({ preventScroll: true })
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
  chips.onchange = event => {
    if (!(event.target instanceof HTMLSelectElement)) return
    filter = 'all'
    collectionKey = event.target.value
    renderChips()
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
  async function sendPromptWithFeedback(button: HTMLButtonElement, promptText: string, iconHTML: string) {
    if (button.disabled || lifetime.aborted) return
    const original = button.innerHTML
    button.disabled = true
    button.innerHTML = `${iconHTML}发送中…`
    try {
      await sendQuestion(promptText)
      if (lifetime.aborted) return
      button.innerHTML = `${iconHTML}已发送`
      const resetTimer = window.setTimeout(() => {
        if (!lifetime.aborted && button.isConnected) {
          button.innerHTML = original
          button.disabled = false
        }
      }, 1500)
      lifetime.addEventListener('abort', () => clearTimeout(resetTimer), { once: true })
    } catch (error) {
      if (!lifetime.aborted) {
        if (button.isConnected) {
          button.innerHTML = original
          button.disabled = false
        }
        reportError(error)
      }
    }
  }

  async function clearRecommendations(button: HTMLButtonElement) {
    if (button.disabled || lifetime.aborted) return
    button.disabled = true
    try {
      await call('clear_recommendations', {}, lifetime)
      if (lifetime.aborted) return
      recommendations = undefined
      boot.recommendations = undefined
      if (state.boot) state.boot.recommendations = undefined
      renderRecommendations()
    } catch (error) {
      if (!lifetime.aborted) {
        if (button.isConnected) button.disabled = false
        reportError(error)
      }
    }
  }

  view.onclick = event => {
    const button = event.target instanceof Element ? event.target.closest<HTMLButtonElement>('button') : null
    if (!button) return
    if (button.dataset.book) void open({ docId: button.dataset.book })
    else if (button.hasAttribute('data-retry')) void load()
    else if (button.hasAttribute('data-discover') || button.hasAttribute('data-discover-refresh')) {
      void sendPromptWithFeedback(button, buildDiscoverPrompt(), icon('sparkles', 13))
    } else if (button.hasAttribute('data-clear-recs')) {
      void clearRecommendations(button)
    } else if (button.dataset.importRec) {
      const targetItem = recommendations?.items.find(item => item.id === button.dataset.importRec)
      if (targetItem) void sendPromptWithFeedback(button, buildExternalImportPrompt(targetItem), icon('plus', 12))
    }
  }

  renderChips()
  renderRecommendations()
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
