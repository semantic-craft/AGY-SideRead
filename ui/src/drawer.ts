import { call, escapeHTML as html, reportError } from './api.ts'
import { bookTitle, flattenTOC } from './state.ts'
import { formatHighlightsMarkdown } from './highlights.ts'
import { icon } from './icons.ts'
import type { Book, Chapter, Jump, SavedHighlight, SearchMatch, SearchScope, TOCNode } from './state.ts'

export type DrawerTab = 'toc' | 'search' | 'highlights'

function pathTo(nodes: TOCNode[], predicate: (node: TOCNode) => boolean): TOCNode[] {
  for (const node of nodes) {
    if (predicate(node)) return [node]
    const rest = pathTo(node.children ?? [], predicate)
    if (rest.length) return [node, ...rest]
  }
  return []
}

function snippet(text: string, query: string) {
  const terms = query.trim().split(/\s+/).filter(Boolean).sort((a, b) => b.length - a.length)
  if (!terms.length) return html(text)
  const pattern = new RegExp(terms.map(term => term.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')).join('|'), 'giu')
  let offset = 0
  let result = ''
  for (const match of text.matchAll(pattern)) {
    result += html(text.slice(offset, match.index)) + `<span class="hit-mark">${html(match[0])}</span>`
    offset = match.index + match[0].length
  }
  return result + html(text.slice(offset))
}

function chapterLabel(href: string) {
  return (href.split('/').at(-1) ?? href).replace(/\.(?:x?html?|md)$/i, '')
}

type DrawerOptions = {
  book: Book
  toc: TOCNode[]
  chapter: Chapter
  fragment?: string
  highlightCount: number
  jump: (jump: Jump) => void
  remove: (id: string) => Promise<void>
  copy: (text: string, button: HTMLButtonElement) => Promise<void>
  attach?: (text: string, label: string) => Promise<void>
  onClose: () => void
}

export function openDrawer(view: HTMLElement, options: DrawerOptions, initial: DrawerTab, initialQuery = '') {
  const opener = document.activeElement instanceof HTMLElement ? document.activeElement : undefined
  const dialog = document.createElement('dialog')
  dialog.className = 'drawer'
  dialog.setAttribute('aria-label', '阅读导航')
  const lifetime = new AbortController()
  const nodes = flattenTOC(options.toc)
  const hrefMatches = (node: TOCNode) => node.href === options.chapter.chapterHref
  const activePath = (options.fragment && pathTo(options.toc, node => hrefMatches(node) && node.fragment === options.fragment)) ||
    []
  const branch = activePath.length ? activePath : pathTo(options.toc, node => hrefMatches(node) && !node.fragment)
  const activeBranch = branch.length ? branch : pathTo(options.toc, hrefMatches)
  const current = activeBranch.at(-1)
  const expanded = new Set(activeBranch.filter(node => node.children?.length).map(node => node.id))

  let tab = initial
  let query = initialQuery
  let scope: SearchScope = 'book'
  let tocFilter = ''
  let request: AbortController | undefined
  let timer: number
  let highlightCount = options.highlightCount

  dialog.innerHTML = `<div class="drawer-sheet"><header class="drawer-head"><div class="tab-bar" role="tablist" aria-label="阅读导航">
    <button class="tab-btn" type="button" role="tab" data-tab="toc">目录 <span class="tab-badge">${nodes.length}</span></button>
    <button class="tab-btn" type="button" role="tab" data-tab="search">搜索</button>
    <button class="tab-btn" type="button" role="tab" data-tab="highlights">高亮 <span class="tab-badge" data-highlight-count>${highlightCount}</span></button>
  </div><button type="button" class="icon-btn" data-close aria-label="关闭抽屉">${icon('close', 15)}</button></header>
  <div class="drawer-panel" role="tabpanel"></div></div>`
  const panel = dialog.querySelector<HTMLElement>('.drawer-panel')!
  const countBadge = dialog.querySelector<HTMLElement>('[data-highlight-count]')!
  view.append(dialog)
  dialog.showModal()

  function close() {
    if (lifetime.signal.aborted) return
    lifetime.abort()
    cancelRequest()
    dialog.close()
    dialog.remove()
    opener?.focus({ preventScroll: true })
    options.onClose()
  }

  function cancelRequest() {
    clearTimeout(timer)
    request?.abort()
    request = undefined
  }

  function jump(target: Jump) {
    close()
    options.jump(target)
  }

  function renderTOC() {
    panel.innerHTML = `<div class="drawer-filter"><div class="filter-input-box">${icon('search', 13)}
      <input type="search" aria-label="筛选章节标题" placeholder="筛选章节标题"></div>
      <div class="scope-row"><span>${html([bookTitle(options.book), options.book.authors].filter(Boolean).join(' · '))}</span></div>
      </div><div class="drawer-list"></div>
      <footer class="drawer-foot"><span>${options.chapter.spineCount} 章 · ${nodes.length} 个目录锚点</span>
        <button type="button" class="drawer-foot-action"${current ? '' : ' disabled'}>定位当前节</button></footer>`
    const input = panel.querySelector('input')!
    const list = panel.querySelector<HTMLElement>('.drawer-list')!
    input.value = tocFilter
    const render = () => {
      const term = tocFilter.trim().toLowerCase()
      function items(tree: TOCNode[], depth: number, showAll = false): string {
        return tree.map(node => {
          const matched = showAll || node.title.toLowerCase().includes(term)
          const children = items(node.children ?? [], depth + 1, showAll || Boolean(term && matched))
          if (term && !matched && !children) return ''
          const open = expanded.has(node.id) || Boolean(term && children)
          return `<div class="toc-item lvl-${Math.min(3, depth + 1)}${current === node ? ' is-current' : ''}" style="--toc-depth:${Math.min(5, depth)}">
            ${node.children?.length ? `<button type="button" class="chev-fold" data-fold="${html(node.id)}" aria-expanded="${open}" aria-label="${open ? '折叠' : '展开'} ${html(node.title)}">${icon(open ? 'down' : 'right', 12)}</button>` : depth === 0 ? `<span class="chev-fold">${icon('right', 12)}</span>` : ''}
            <button type="button" class="toc-label" data-node="${html(node.id)}" title="${html(node.title)}"${current === node ? ' aria-current="location"' : ''}>${html(node.title)}</button>
            <span class="toc-anchor">${html(node.fragment ? '#' + node.fragment : chapterLabel(node.href))}</span>
          </div>${open ? children : ''}`
        }).join('')
      }
      list.innerHTML = items(options.toc, 0) || '<div class="empty-state">没有符合条件的目录项</div>'
    }
    input.oninput = () => { tocFilter = input.value; render() }
    function locate() {
      tocFilter = ''
      input.value = ''
      activeBranch.forEach(node => expanded.add(node.id))
      render()
      list.querySelector<HTMLElement>('.is-current')?.scrollIntoView({ block: 'nearest' })
    }
    panel.querySelector<HTMLButtonElement>('.drawer-foot-action')!.onclick = locate
    list.onclick = event => {
      const action = (event.target as Element).closest('button')
      const id = action?.dataset.fold ?? action?.dataset.node
      const node = nodes.find(item => item.id === id)
      if (!action || !node) return
      if (action.hasAttribute('data-fold')) {
        if (expanded.has(node.id)) expanded.delete(node.id)
        else expanded.add(node.id)
        render()
        list.querySelector<HTMLButtonElement>(`[data-fold="${CSS.escape(node.id)}"]`)?.focus({ preventScroll: true })
      } else jump({ href: node.href, fragment: node.fragment })
    }
    render()
    if (!tocFilter) list.querySelector('.is-current')?.scrollIntoView({ block: 'nearest' })
    input.focus({ preventScroll: true })
  }

  function renderSearch() {
    panel.innerHTML = `<div class="drawer-filter">
      <div class="filter-input-box search-filter">${icon('search', 13)}<input type="search" aria-label="搜索正文" placeholder="搜索正文">
        <button type="button" class="filter-clear" aria-label="清除搜索">${icon('close', 13)}</button></div>
      <div class="scope-row"><div class="tab-bar">
        <button type="button" class="tab-btn" data-scope="book">全书</button>
        <button type="button" class="tab-btn" data-scope="chapter">本章</button>
      </div><span aria-live="polite" data-search-status></span></div>
      </div><div class="drawer-list search-list"></div>
      <footer class="drawer-foot" hidden><span data-index-status></span><span>点击结果跳转</span></footer>`
    const input = panel.querySelector('input')!
    const status = panel.querySelector<HTMLElement>('[data-search-status]')!
    const list = panel.querySelector<HTMLElement>('.drawer-list')!
    const foot = panel.querySelector<HTMLElement>('.drawer-foot')!
    let matches: SearchMatch[] = []
    input.value = query

    async function search() {
      const text = query.trim()
      if (!text) return
      const controller = new AbortController()
      request = controller
      status.textContent = '正在搜索…'
      try {
        const data = await call('search_book', {
          docId: options.book.docId, query: text, scope,
          ...(scope === 'chapter' ? { chapterHref: options.chapter.chapterHref } : {}),
        }, controller.signal)
        matches = data.matches
        foot.querySelector('[data-index-status]')!.textContent = data.indexed ? '全书索引已就绪' : '章节索引'
        foot.hidden = !matches.length
        status.textContent = data.truncated ? '100+ 处（前 100）' : `${matches.length} 处`
        list.innerHTML = matches.map((match, index) => `<button type="button" class="hit-card" data-result="${index}">
          <span class="hit-meta"><span class="hit-ch">${html(match.chapterTitle)}</span><span class="tag is-mono">${html(chapterLabel(match.chapterHref))} · ${html(match.blockId)}</span></span>
          <span class="hit-snippet">${snippet(match.snippet, text)}</span></button>`).join('') ||
          '<div class="empty-state">没有搜到匹配的正文</div>'
      } catch (error) {
        if (controller.signal.aborted) return
        reportError(error)
        status.textContent = ''
        list.innerHTML = '<div class="empty-state">搜索失败，请重试</div>'
      }
    }

    function refresh(debounce = false) {
      cancelRequest()
      list.replaceChildren()
      foot.hidden = true
      status.textContent = ''
      for (const button of panel.querySelectorAll<HTMLButtonElement>('[data-scope]')) {
        const selected = button.dataset.scope === scope
        button.classList.toggle('is-active', selected)
        button.setAttribute('aria-pressed', String(selected))
      }
      if (debounce) timer = window.setTimeout(() => void search(), 220)
      else void search()
    }
    input.oninput = () => { query = input.value; refresh(true) }
    input.onkeydown = event => { if (event.key === 'Enter' && !event.isComposing) refresh() }
    panel.querySelector<HTMLButtonElement>('.filter-clear')!.onclick = () => {
      query = input.value = ''
      refresh()
      input.focus()
    }
    panel.querySelectorAll<HTMLButtonElement>('[data-scope]').forEach(button => {
      button.onclick = () => { scope = button.dataset.scope as SearchScope; refresh() }
    })
    list.onclick = event => {
      const button = (event.target as Element).closest<HTMLButtonElement>('[data-result]')
      const match = button && matches[Number(button.dataset.result)]
      if (match) jump({ href: match.chapterHref, blockId: match.blockId, pulse: true })
    }
    refresh()
    input.focus({ preventScroll: true })
  }

  function renderHighlights() {
    panel.innerHTML = `<div class="drawer-list search-list"><div class="empty-state">正在载入高亮…</div></div>
      <footer class="drawer-foot" hidden><span data-export-count></span><div class="drawer-foot-actions">
        <button type="button" class="icon-btn" data-export-copy>复制全部 MD</button>
        ${options.attach ? '<button type="button" class="icon-btn is-subtle" data-export-attach>附全部到对话</button>' : ''}
      </div></footer>`
    const list = panel.querySelector<HTMLElement>('.drawer-list')!
    const foot = panel.querySelector<HTMLElement>('.drawer-foot')!
    const count = foot.querySelector('[data-export-count]')!
    const copy = foot.querySelector<HTMLButtonElement>('[data-export-copy]')!
    const attach = foot.querySelector<HTMLButtonElement>('[data-export-attach]')
    const controller = new AbortController()
    request = controller
    let values: SavedHighlight[] = []
    function render() {
      highlightCount = values.length
      countBadge.textContent = String(highlightCount)
      count.textContent = `共 ${highlightCount} 条`
      foot.hidden = highlightCount === 0
      list.innerHTML = values.map(value => `<div class="highlight-row">
        <button type="button" class="hit-card" data-jump-hl="${html(value.id)}">
          <span class="hit-meta"><span class="hit-ch"><span class="swatch-dot" style="background:var(--sr-dot-${value.color})"></span>${html(nodes.find(node => node.href === value.chapterHref)?.title ?? chapterLabel(value.chapterHref))}</span>
          <span class="tag is-mono">${html(chapterLabel(value.chapterHref))} · ${html(value.blockId)}</span></span>
          <span class="hit-snippet">${html(Array.from(value.quote.exact).slice(0, 150).join(''))}${Array.from(value.quote.exact).length > 150 ? '…' : ''}</span>
          ${value.note ? `<span class="highlight-note">${html(value.note)}</span>` : ''}
        </button><button type="button" class="icon-btn" data-delete-hl="${html(value.id)}" aria-label="删除高亮">${icon('trash', 14)}</button>
      </div>`).join('') || '<div class="empty-state">这本书还没有高亮</div>'
    }
    async function load() {
      const signal = controller.signal
      while (!signal.aborted) {
        const data = await call('list_highlights', { docId: options.book.docId, offset: values.length }, signal)
        if (signal.aborted) return
        values.push(...data.highlights)
        if (!data.hasMore) break
      }
      render()
    }
    void load().catch(error => {
      if (controller.signal.aborted) return
      reportError(error)
      list.innerHTML = '<div class="empty-state">无法载入高亮</div>'
    })
    const markdown = () => formatHighlightsMarkdown(options.book, options.toc, values)
    copy.onclick = () => void options.copy(markdown(), copy).catch(reportError)
    const attachMarkdown = options.attach
    if (attach && attachMarkdown) attach.onclick = () => {
      attach.disabled = true
      const label = `${bookTitle(options.book)} 全部笔记 (${values.length} 条)`
      void attachMarkdown(markdown(), label).then(close, error => {
        reportError(error)
        attach.disabled = false
      })
    }
    list.onclick = event => {
      const button = (event.target as Element).closest('button')
      const value = values.find(entry => entry.id === (button?.dataset.jumpHl ?? button?.dataset.deleteHl))
      if (!value || !button) return
      if (button.dataset.jumpHl) jump({ href: value.chapterHref, blockId: value.blockId, pulse: true })
      else {
        button.disabled = true
        void options.remove(value.id).then(() => {
          values = values.filter(entry => entry.id !== value.id)
          if (!controller.signal.aborted) render()
        }, error => {
          reportError(error)
          button.disabled = false
        })
      }
    }
  }

  function select(next: DrawerTab) {
    cancelRequest()
    tab = next
    for (const button of dialog.querySelectorAll<HTMLButtonElement>('[data-tab]')) {
      const selected = button.dataset.tab === tab
      button.classList.toggle('is-active', selected)
      button.setAttribute('aria-selected', String(selected))
      button.tabIndex = selected ? 0 : -1
    }
    if (tab === 'toc') renderTOC()
    if (tab === 'search') renderSearch()
    if (tab === 'highlights') {
      renderHighlights()
      dialog.querySelector<HTMLButtonElement>('[data-tab="highlights"]')!.focus()
    }
  }

  dialog.addEventListener('cancel', event => { event.preventDefault(); close() })
  dialog.onclick = event => {
    if (event.target === dialog || (event.target as Element).closest('[data-close]')) close()
    const button = (event.target as Element).closest<HTMLButtonElement>('[data-tab]')
    if (button && button.dataset.tab !== tab) select(button.dataset.tab as DrawerTab)
  }
  dialog.querySelector('.tab-bar')!.addEventListener('keydown', event => {
    const key = (event as KeyboardEvent).key
    if (key !== 'ArrowLeft' && key !== 'ArrowRight') return
    const tabs: DrawerTab[] = ['toc', 'search', 'highlights']
    event.preventDefault()
    select(tabs[(tabs.indexOf(tab) + (key === 'ArrowRight' ? 1 : 2)) % tabs.length])
  })
  select(tab)
  return close
}
