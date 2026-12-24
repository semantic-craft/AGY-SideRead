import { call, escapeHTML as html, reportError } from './api.ts'
import { icon } from './icons.ts'
import { passageJump, pageLabel, sourceLabel } from './passages.ts'
import type { PassageSession } from './passages.ts'
import { TEST_IDS } from './selectors.ts'
import { chapterLabel, isSearchScope } from './state.ts'
import type { Book, Chapter, Jump, PassageMatch, SearchMatch } from './state.ts'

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

function passageCard(match: PassageMatch, index: number, selected?: number) {
  const channels = [match.channels.includes('keyword') && '关键词', match.channels.includes('vector') && '语义'].filter(Boolean)
  return `<button type="button" class="hit-card passage-hit${index === selected ? ' is-selected' : ''}" data-passage="${index}" aria-current="${index === selected}">
    <span class="hit-meta"><span>${html(pageLabel(match))}</span><span>${channels.join(' + ')}</span></span>
    <span class="hit-snippet">${html(match.snippet)}</span>
    <span class="passage-source">${html(sourceLabel(match))}</span></button>`
}

export function mountSearch(
  panel: HTMLElement, book: Book, chapter: Chapter, session: PassageSession, enabled: boolean,
  jump: (target: Jump) => void, signal: AbortSignal,
) {
  const docId = book.docId
  panel.innerHTML = `<div class="drawer-filter">
    <div class="filter-input-box search-filter">${icon('search', 13)}<input type="search" data-testid="${TEST_IDS.drawerSearchInput}" aria-label="搜索正文">
      <button type="button" class="filter-clear" aria-label="清除搜索">${icon('close', 13)}</button></div>
    <div class="scope-row"><div class="tab-bar">
      ${enabled ? `<button type="button" class="tab-btn" data-scope="passages">${session.external ? '混合检索' : '原文与出处'}</button>` : ''}
      <button type="button" class="tab-btn" data-scope="book">${enabled ? '全书查词' : '全书'}</button>
      <button type="button" class="tab-btn" data-scope="chapter">${book.kind === 'pdf' ? '本页' : '本章'}</button>
    </div><button type="button" class="tb-btn is-primary" data-submit-passages hidden>查原文</button></div>
    <div class="passage-status" aria-live="polite" data-search-status></div>
    </div><div class="drawer-list search-list"></div>
    <footer class="drawer-foot" hidden><span data-index-status></span>
      <button type="button" class="drawer-foot-action" data-more-passages hidden>加载更多</button>
    </footer>`
  const input = panel.querySelector('input')!
  const status = panel.querySelector<HTMLElement>('[data-search-status]')!
  const list = panel.querySelector<HTMLElement>('.drawer-list')!
  const foot = panel.querySelector<HTMLElement>('.drawer-foot')!
  const coverage = foot.querySelector<HTMLElement>('[data-index-status]')!
  const more = panel.querySelector<HTMLButtonElement>('[data-more-passages]')!
  const submit = panel.querySelector<HTMLButtonElement>('[data-submit-passages]')!
  let request: AbortController | undefined
  let timer: number
  let matches: SearchMatch[] = []
  input.value = session.query
  function cancel() {
    clearTimeout(timer)
    request?.abort()
    request = undefined
  }
  signal.addEventListener('abort', () => {
    if (session.result && session.scope === 'passages') session.scrollTop = list.scrollTop
    cancel()
  }, { once: true })

  function renderPassages() {
    const data = session.result!
    const { matches, nextOffset, total, indexedPages, totalPages, truncated } = data
    const label = data.mode === 'hybrid' ? '关键词 + 语义' : '仅关键词'
    status.textContent = [label, `已显示 ${matches.length} 条`, data.reason].filter(Boolean).join(' · ')
    coverage.textContent = [indexedPages ? `已索引 ${indexedPages} / ${totalPages} 页` : `本地查词 · 共 ${totalPages} 页`, `已查 ${nextOffset} / ${total} 条候选`, truncated && '候选已截断'].filter(Boolean).join(' · ')
    foot.hidden = false
    more.hidden = nextOffset >= total
    list.innerHTML = matches.map((match, index) => passageCard(match, index, session.selected)).join('') ||
      `<div class="empty-state">${more.hidden ? '没有找到可核对的原文' : '这批候选未能定位，可继续加载'}</div>`
    list.scrollTop = session.scrollTop
  }

  async function search(append = false) {
    const query = session.query.trim()
    const scope = session.scope
    if (!query || request) return
    if (scope === 'passages' && Array.from(query).length > 512) {
      status.textContent = '问题最多 512 字，请缩短后重试'
      return
    }
    const controller = new AbortController()
    request = controller
    submit.disabled = more.disabled = true
    status.textContent = append ? '正在加载更多原文…' : '正在搜索…'
    try {
      if (scope === 'passages') {
        const previous = append ? session.result : undefined
        const offset = previous?.nextOffset ?? 0
        const data = await call('passages', { docId, query, offset, limit: 20, ...(previous ? { ranking: previous.ranking } : {}) }, controller.signal)
        controller.signal.throwIfAborted()
        if (previous && (data.ranking !== previous.ranking || data.mode !== previous.mode || data.total !== previous.total || data.nextOffset <= offset)) {
          status.textContent = '结果有变动，请重新查原文'
          more.hidden = true
          return
        }
        session.scrollTop = append ? list.scrollTop : 0
        if (!append) session.selected = undefined
        session.result = previous ? { ...data, matches: [...previous.matches, ...data.matches] } : data
        renderPassages()
        return
      }
      const data = await call('search_book', {
        docId, query, scope, ...(scope === 'chapter' ? { chapterHref: chapter.chapterHref } : {}),
      }, controller.signal)
      controller.signal.throwIfAborted()
      matches = data.matches
      coverage.textContent = data.indexed ? '全书索引已就绪' : '局部索引'
      foot.hidden = false
      status.textContent = data.truncated ? '100+ 处（前 100）' : `${matches.length} 处`
      list.innerHTML = matches.map((match, index) => `<button type="button" class="hit-card" data-result="${index}">
        <span class="hit-meta"><span class="hit-ch">${html(match.chapterTitle)}</span><span class="tag is-mono">${html(chapterLabel(match.chapterHref))} · ${html(match.blockId)}</span></span>
        <span class="hit-snippet">${snippet(match.snippet, query)}</span></button>`).join('') ||
        '<div class="empty-state">没有搜到匹配的正文</div>'
    } catch (error) {
      if (controller.signal.aborted) return
      reportError(error)
      status.textContent = '搜索失败，请重试'
    } finally {
      if (request === controller) {
        request = undefined
        submit.disabled = more.disabled = false
      }
    }
  }

  function render(debounce = false) {
    cancel()
    list.replaceChildren()
    foot.hidden = more.hidden = true
    const passages = session.scope === 'passages'
    submit.hidden = !passages
    submit.disabled = !session.query.trim()
    more.disabled = false
    input.placeholder = passages && session.external ? '输入问题，查找书中原文' : '搜索正文'
    status.textContent = !passages ? '' : session.external
      ? '提交后，问题和版本标识将交给你配置的检索程序，可能联网。'
      : '输入原文关键词，在本地查找段落和出处。'
    for (const button of panel.querySelectorAll<HTMLButtonElement>('[data-scope]')) {
      const selected = button.dataset.scope === session.scope
      button.classList.toggle('is-active', selected)
      button.setAttribute('aria-pressed', String(selected))
    }
    if (passages) {
      if (session.result) renderPassages()
      return
    }
    if (debounce) timer = window.setTimeout(() => void search(), 220)
    else void search()
  }

  function edit() {
    session.query = input.value
    session.result = session.selected = undefined
    session.scrollTop = 0
    render(true)
  }
  input.oninput = edit
  input.onkeydown = event => {
    if (event.key === 'Enter' && !event.isComposing) {
      clearTimeout(timer)
      void search()
    }
  }
  submit.onclick = () => void search()
  more.onclick = () => void search(true)
  panel.querySelector<HTMLButtonElement>('.filter-clear')!.onclick = () => {
    input.value = ''
    edit()
    input.focus()
  }
  panel.querySelectorAll<HTMLButtonElement>('[data-scope]').forEach(button => {
    button.onclick = () => {
      const scope = button.dataset.scope
      if (isSearchScope(scope) || (scope === 'passages' && enabled)) {
        if (session.result && session.scope === 'passages') session.scrollTop = list.scrollTop
        session.scope = scope
        render()
        input.focus({ preventScroll: true })
      }
    }
  })
  list.onclick = event => {
    const button = event.target instanceof Element ? event.target.closest('button') : null
    if (!button) return
    if (button.dataset.passage !== undefined) {
      const index = Number(button.dataset.passage)
      const match = session.result?.matches[index]
      if (!match) return
      session.selected = index
      jump(passageJump(match))
      return
    }
    const match = matches[Number(button.dataset.result)]
    if (match) {
      const exact = match.snippet.replace(/^…+|…+$/g, '').trim() || session.query.trim()
      jump({ href: match.chapterHref, blockId: match.blockId, quote: exact ? { exact } : undefined, pulse: true })
    }
  }
  render()
  input.focus({ preventScroll: true })
}
