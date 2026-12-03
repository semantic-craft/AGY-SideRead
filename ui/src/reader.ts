import { call, canAttach, canMessage, canOpenLinks, escapeHTML as html, openLink, reportError, savePrefs, sendQuestion, updateContext } from './api.ts'
import { openDrawer } from './drawer.ts'
import type { DrawerTab } from './drawer.ts'
import { anchorAt, extractPreview } from './footnotes.ts'
import { blockAt, mountHighlights } from './highlights.ts'
import { icon } from './icons.ts'
import { bookTitle, flattenTOC, percent, recordJump, state } from './state.ts'
import type { BookOpening, Chapter, ContextInput, HighlightInput, Jump, JumpOrigin, Prefs, Progress } from './state.ts'

const ratio = (value: number) => Math.max(0, Math.min(1, value))
const navButton = (action: string, label: string, glyph: Parameters<typeof icon>[0]) =>
  `<button type="button" class="icon-btn" data-${action} title="${label}" aria-label="${label}">${icon(glyph, 15)}</button>`

function copyFallback(text: string) {
  const field = document.createElement('textarea')
  field.value = text
  field.style.cssText = 'position:fixed;top:0;left:0;opacity:0;pointer-events:none'
  const container = document.querySelector('dialog[open]') ?? document.body
  container.append(field)
  const focus = document.activeElement instanceof HTMLElement ? document.activeElement : undefined
  try {
    field.select()
    if (!document.execCommand('copy')) throw new Error('当前窗口无法写入剪贴板')
  } finally {
    field.remove()
    focus?.focus({ preventScroll: true })
  }
}

async function copyText(text: string) {
  try {
    if (!navigator.clipboard) throw new Error()
    await navigator.clipboard.writeText(text)
  } catch {
    copyFallback(text)
  }
}

async function copyFeedback(text: string, button: HTMLButtonElement) {
  button.disabled = true
  const label = button.textContent
  try {
    await copyText(text)
    button.textContent = '已复制'
    await new Promise(resolve => window.setTimeout(resolve, 900))
  } finally {
    button.textContent = label
    button.disabled = false
  }
}

export function mountReader(view: HTMLElement, opening: BookOpening, firstChapter: Chapter, initialJump: Jump, back: () => void, lifetime: AbortSignal) {
  let { book, toc } = opening
  let title = bookTitle(book)
  let tocNodes = flattenTOC(toc ?? [])
  let chapter = firstChapter
  const jumpHistory: JumpOrigin[] = []
  const previewCache = new Map<string, { root: HTMLElement; title: string }>()
  let previewRequest: AbortController | undefined
  let previewLink: HTMLAnchorElement | undefined
  let highlightCount = opening.highlightsCount
  let chapterLifetime: AbortController | undefined
  let assets: AbortController | undefined
  let transition: AbortController | undefined
  let closeDrawer: (() => void) | undefined
  let progressTimer: number
  let lastSavedKey = ''
  let progressWrites = Promise.resolve()
  let mutations = Promise.resolve()
  let loadingHighlights = Promise.resolve()
  let contextWrites = Promise.resolve()
  let contextLabel = ''
  let highlights: ReturnType<typeof mountHighlights> | undefined
  let blockPositions: HTMLElement[] = []
  let chapterFragment: string | undefined
  let pendingRestore: Jump | undefined
  let restoringProgrammatically = false
  let initialRender = true

  view.onclick = null
  view.innerHTML = `<header class="top-rail"><div class="rail-left">
      ${navButton('back', '返回书架', 'back')}<span class="rail-title" title="${html(title)}">${html(title)}</span>
    </div><div class="rail-right">
      ${navButton('toc', '目录', 'list')}${navButton('search', '搜索', 'search')}${navButton('typo', '排版设置', 'type')}
      ${book.kind === 'markdown' ? navButton('refresh', '刷新本地 Markdown', 'refresh') : ''}
      ${canAttach() ? `<button type="button" class="icon-btn is-subtle" data-attach-chapter>${icon('clip', 13)}附本章</button>` : ''}
    </div></header>
    <div class="typo-dock" hidden></div>
    <main class="pane-body reader-scroll"><article class="prose"></article></main>
    <div class="preview-dock"></div>
    <div class="context-bar" hidden><div class="context-bar-label">${icon('clip', 13)}<span></span></div>
      <button type="button" class="context-bar-clear">清除</button></div>
    <div class="progress-track"><div class="progress-fill"></div></div>
    <footer class="bottom-rail">
      <button type="button" class="nav-btn" data-prev>${icon('left', 13)}上一章</button>
      <button type="button" class="nav-btn is-jump-back" data-jump-back hidden>${icon('back', 12)}返回原处</button>
      <span class="rail-meta" data-progress></span>
      <button type="button" class="nav-btn" data-next>下一章${icon('right', 13)}</button>
    </footer>`

  const viewport = view.querySelector<HTMLElement>('.reader-scroll')!
  const prose = view.querySelector<HTMLElement>('.prose')!
  const dock = view.querySelector<HTMLElement>('.typo-dock')!
  const typo = view.querySelector<HTMLButtonElement>('[data-typo]')!
  const prev = view.querySelector<HTMLButtonElement>('[data-prev]')!
  const next = view.querySelector<HTMLButtonElement>('[data-next]')!
  const jumpBack = view.querySelector<HTMLButtonElement>('[data-jump-back]')!
  const refreshButton = view.querySelector<HTMLButtonElement>('[data-refresh]')
  const railTitle = view.querySelector<HTMLElement>('.rail-title')!
  const previewDock = view.querySelector<HTMLElement>('.preview-dock')!
  const bar = view.querySelector<HTMLElement>('.context-bar')!
  const clear = bar.querySelector<HTMLButtonElement>('button')!

  function typography(focus?: string) {
    const { fontFamily, fontSize, lineHeight, themeMode } = state.prefs
    const segment = (key: string, label: string, active: boolean, name = label) =>
      `<button type="button" class="seg-btn${active ? ' is-active' : ''}" data-pref="${key}" aria-label="${name}" aria-pressed="${active}">${label}</button>`
    const step = (key: string, label: string, title: string, disabled: boolean) =>
      `<button type="button" class="stepper-ctl" data-pref="${key}" aria-label="${title}"${disabled ? ' disabled' : ''}>${label}</button>`
    dock.innerHTML = `<div class="typo-row"><div class="seg-group" role="group" aria-label="字体">
      ${segment('serif', '衬线', fontFamily === 'serif')}${segment('sans', '无衬线', fontFamily === 'sans')}</div>
      <div class="stepper">${step('sizeDown', 'A−', '减小字号', fontSize <= 13)}<output>${fontSize}px</output>${step('sizeUp', 'A+', '增大字号', fontSize >= 20)}</div>
      <div class="stepper">${step('lineDown', '−', '减小行高', lineHeight <= 1.5)}<output>${lineHeight.toFixed(2)}</output>${step('lineUp', '+', '增大行高', lineHeight >= 2)}</div>
      </div><div class="typo-row"><span class="rail-meta">主题模式</span><div class="seg-group" role="group" aria-label="主题模式">
      ${segment('host', '跟随宿主', themeMode === 'host')}${segment('light', icon('sun', 12), themeMode === 'light', '浅色')}
      ${segment('dark', icon('moon', 12), themeMode === 'dark', '深色')}</div></div>`
    if (focus) {
      const button = dock.querySelector<HTMLButtonElement>(`[data-pref="${focus}"]`)
      if (button?.disabled) typo.focus()
      else button?.focus()
    }
  }

  function snapshot(): Progress {
    const { top, bottom } = viewport.getBoundingClientRect()
    let block: HTMLElement | undefined
    let rect: DOMRect | undefined
    for (const candidate of blockPositions) {
      const candidateRect = candidate.getBoundingClientRect()
      if (candidateRect.height > 0 && candidateRect.bottom > top + 1 && candidateRect.top < bottom) {
        block = candidate
        rect = candidateRect
        break
      }
    }
    const room = viewport.scrollHeight - viewport.clientHeight
    const fraction = room > 1 ? ratio(viewport.scrollTop / room) : 1
    return {
      docId: book.docId, chapterHref: chapter.chapterHref, spineIndex: chapter.spineIndex,
      blockId: block?.dataset.blockId ?? '',
      offsetRatio: rect ? ratio((top - rect.top) / rect.height) : 0,
      percent: ratio((chapter.spineIndex + fraction) / Math.max(1, chapter.spineCount)) * 100,
    }
  }

  function paintProgress(progress: Progress) {
    const value = percent(progress.percent)
    view.querySelector<HTMLElement>('.progress-fill')!.style.width = `${value}%`
    view.querySelector('[data-progress]')!.textContent = `${chapter.spineIndex + 1} / ${chapter.spineCount} 章 · ${value}%`
  }

  function flush() {
    clearTimeout(progressTimer)
    if (lifetime.aborted || restoringProgrammatically || viewport.clientHeight <= 0) return progressWrites
    const progress = snapshot()
    paintProgress(progress)
    const key = JSON.stringify(progress)
    if (key !== lastSavedKey) {
      lastSavedKey = key
      progressWrites = progressWrites.then(() => call('save_progress', progress)).then(() => {}, error => {
        if (lastSavedKey === key) lastSavedKey = ''
        reportError(error)
      })
    }
    return progressWrites
  }

  function restore(target: Jump, fallbackScrollTop = 0) {
    const node = (target.fragment && anchorAt(prose, target.fragment)) ||
      (target.blockId && blockAt(prose, target.blockId))
    restoringProgrammatically = true
    try {
      if (!node) {
        viewport.scrollTop = Math.min(fallbackScrollTop, Math.max(0, viewport.scrollHeight - viewport.clientHeight))
        return
      }
      if (viewport.clientHeight <= 0) return
      const targetTop = viewport.scrollTop + (node.getBoundingClientRect().top - viewport.getBoundingClientRect().top) +
        ratio(target.offsetRatio ?? 0) * node.getBoundingClientRect().height
      viewport.scrollTop = Math.max(0, targetTop)
      if (target.pulse) {
        node.classList.remove('block-pulse')
        void node.offsetWidth
        node.classList.add('block-pulse')
        node.addEventListener('animationend', () => node.classList.remove('block-pulse'), { once: true })
      }
    } finally {
      window.setTimeout(() => { restoringProgrammatically = false }, 80)
    }
  }

  function scheduleRestore(target: Jump, fallbackScrollTop?: number) {
    restore(target, fallbackScrollTop)
    paintProgress(snapshot())
    if (!target.blockId && !target.fragment) return
    requestAnimationFrame(() => {
      if (lifetime.aborted || !pendingRestore) return
      restore({ ...pendingRestore, pulse: false })
      paintProgress(snapshot())
      requestAnimationFrame(() => {
        if (lifetime.aborted || !pendingRestore) return
        restore({ ...pendingRestore, pulse: false })
        paintProgress(snapshot())
      })
    })
  }

  function hydrate() {
    assets?.abort()
    const controller = new AbortController()
    assets = controller
    const images = Array.from(prose.querySelectorAll<HTMLImageElement>('img[data-sr-asset]:not([src])'))
    const pending = new Map<string, Promise<{ dataUri: string }>>()
    let reported = false
    const load = (image: HTMLImageElement) => {
      const assetHref = image.dataset.srAsset!
      const request = pending.get(assetHref) ?? call('get_asset', { docId: book.docId, assetHref }, controller.signal)
      pending.set(assetHref, request)
      void request.then(({ dataUri }) => {
        if (controller.signal.aborted || !/^data:image\//i.test(dataUri)) return
        image.addEventListener('load', () => {
          if (controller.signal.aborted) return
          if (pendingRestore) restore({ ...pendingRestore, pulse: false })
          paintProgress(snapshot())
        }, { once: true, signal: controller.signal })
        image.src = dataUri
        delete image.dataset.srAsset
        image.classList.remove('sr-deferred-img')
      }, error => {
        if (!controller.signal.aborted && !reported) {
          reported = true
          reportError(error)
        }
      })
    }
    if (typeof IntersectionObserver === 'undefined') {
      images.forEach(load)
      return
    }
    const observer = new IntersectionObserver(entries => {
      for (const entry of entries) {
        if (!entry.isIntersecting) continue
        observer.unobserve(entry.target)
        load(entry.target as HTMLImageElement)
      }
    }, { root: viewport, rootMargin: '420px 0px' })
    images.forEach(image => observer.observe(image))
    controller.signal.addEventListener('abort', () => observer.disconnect(), { once: true })
  }

  function mutate<T>(change: () => Promise<T>): Promise<T> {
    const task = mutations.then(() => loadingHighlights).then(change)
    mutations = task.then(() => {}, () => {})
    return task
  }

  function remove(id: string) {
    return mutate(async () => {
      await call('delete_highlight', { id })
      highlightCount = Math.max(0, highlightCount - 1)
      chapter.highlights = chapter.highlights.filter(value => value.id !== id)
      if (!lifetime.aborted) highlights?.draw(chapter.highlights)
    })
  }

  function writeContext(build: () => Promise<{ markdownText: string; pillLabel: string } | undefined>) {
    const task = contextWrites.then(async () => {
      const built = await build()
      await updateContext(built?.markdownText)
      contextLabel = built?.pillLabel ?? ''
      if (!lifetime.aborted) {
        bar.hidden = !contextLabel
        bar.querySelector('span')!.textContent = contextLabel ? `已附到对话 · ${contextLabel}` : ''
      }
    })
    contextWrites = task.then(() => {}, () => {})
    return task
  }

  function setContext(input?: ContextInput) {
    return writeContext(async () => input ? call('build_context', input) : undefined)
  }

  function attachMarkdown(markdownText: string, pillLabel: string) {
    return writeContext(async () => ({ markdownText, pillLabel }))
  }

  function selectionContext(value: HighlightInput): ContextInput {
    return {
      docId: value.docId, chapterHref: value.chapterHref, mode: 'selection', blockId: value.blockId,
      quote: value.quote.exact, note: value.note,
    }
  }

  async function loadHighlights(rendered: Chapter, signal: AbortSignal) {
    while (!signal.aborted) {
      const data = await call('list_highlights', {
        docId: book.docId, chapterHref: rendered.chapterHref, offset: rendered.highlights.length,
      }, signal)
      if (signal.aborted) return
      rendered.highlights.push(...data.highlights)
      if (!data.hasMore) break
    }
    if (!signal.aborted) highlights?.draw(rendered.highlights)
  }

  function render(target: Jump, fallbackScrollTop?: number) {
    dismissPreview()
    chapterLifetime?.abort()
    chapterLifetime = new AbortController()
    const signal = chapterLifetime.signal
    const rendered = chapter
    rendered.highlights ??= []
    chapterFragment = target.fragment
    const attachment = book.attachmentKey ?? book.parentItemKey
    const source = book.kind === 'markdown' ? book.filePath ?? '本地 Markdown' : attachment ? `Zotero · ${attachment}` : 'Zotero'
    prose.innerHTML = `<div class="ch-kicker">
      ${book.kind === 'markdown' ? '<span class="tag is-accent">Markdown</span>' : `<span>第 ${chapter.spineIndex + 1} / ${chapter.spineCount} 章</span><span>·</span>`}
      <span class="chapter-source${book.kind === 'markdown' ? ' is-markdown' : ''}" title="${html(source)}">${html(source)}</span></div>${chapter.html}`
    if (!prose.querySelector('h1')) {
      const heading = document.createElement('h1')
      heading.textContent = chapter.title
      prose.querySelector('.ch-kicker')!.after(heading)
    }
    blockPositions = Array.from(prose.querySelectorAll<HTMLElement>('[data-block-id]'))
    if (!canOpenLinks()) {
      for (const link of prose.querySelectorAll('a[href^="http"]')) {
        link.removeAttribute('href')
        link.setAttribute('aria-disabled', 'true')
        link.setAttribute('tabindex', '-1')
      }
    }
    prev.disabled = !chapter.prevHref
    next.disabled = !chapter.nextHref
    highlights = mountHighlights(prose, viewport, view, chapter.highlights, {
      docId: book.docId, chapterHref: chapter.chapterHref, canAttach: canAttach(), canMessage: canMessage(),
      save: value => mutate(async () => {
        const input: HighlightInput = {
          id: value.id, docId: value.docId, itemKey: value.itemKey, chapterHref: value.chapterHref,
          blockId: value.blockId, quote: value.quote, color: value.color, note: value.note,
        }
        const { highlight } = await call('upsert_highlight', input)
        if (!rendered.highlights.some(item => item.id === highlight.id)) highlightCount++
        rendered.highlights = [...rendered.highlights.filter(item => item.id !== highlight.id), highlight]
        if (!signal.aborted) highlights?.draw(rendered.highlights)
        return highlight
      }),
      remove,
      attach: value => setContext(selectionContext(value)),
      ask: async value => {
        const { markdownText } = await call('build_context', selectionContext(value))
        signal.throwIfAborted()
        await sendQuestion(`请帮我解读这段引文。\n\n${markdownText}`)
      },
      copy: value => {
        const caption = [title, book.authors, chapter.title].filter(Boolean).join(' · ')
        return copyText(`${value.quote.exact}\n\n—— ${caption} · ${value.blockId}`)
      },
      onError: reportError,
    }, signal)
    if (rendered.highlightsTruncated) {
      loadingHighlights = loadHighlights(rendered, signal).catch(error => {
        if (!signal.aborted) reportError(error)
      })
    }
    const hasBlock = target.blockId && (fallbackScrollTop === undefined || blockAt(prose, target.blockId))
    pendingRestore = hasBlock || target.fragment ? target : undefined
    scheduleRestore(target, fallbackScrollTop)
    hydrate()
    clearTimeout(progressTimer)
    const isRestoringSaved = initialRender && (opening.progress.updatedAt ?? 0) > 0 &&
      opening.progress.chapterHref === chapter.chapterHref &&
      (!target.blockId || target.blockId === opening.progress.blockId) && !target.fragment
    initialRender = false
    if (!isRestoringSaved) {
      progressTimer = window.setTimeout(() => void flush(), 400)
    }
  }

  function abortNavigation() {
    dismissPreview()
    closeDrawer?.()
    transition?.abort()
    assets?.abort()
  }

  function rememberJump(target: Jump) {
    const current = snapshot()
    let blockId = target.blockId
    if ((target.href ?? current.chapterHref) === current.chapterHref && target.fragment) {
      const anchor = anchorAt(prose, target.fragment)
      blockId = anchor?.closest<HTMLElement>('[data-block-id]')?.dataset.blockId ??
        anchor?.querySelector<HTMLElement>('[data-block-id]')?.dataset.blockId ?? blockId
    }
    recordJump(jumpHistory, { href: current.chapterHref, blockId: current.blockId, offsetRatio: current.offsetRatio }, { ...target, blockId })
  }

  function commitJump(target: Jump, entry?: JumpOrigin) {
    if (entry) jumpHistory.pop()
    else rememberJump(target)
    jumpBack.hidden = jumpHistory.length === 0
  }

  async function go(target: Jump, entry?: JumpOrigin) {
    if (refreshButton?.disabled) return
    dismissPreview()
    const controller = new AbortController()
    transition?.abort()
    transition = controller
    highlights?.dismissSelection()
    void flush()
    await mutations
    if (controller.signal.aborted || lifetime.aborted) return
    if (target.href && target.href !== chapter.chapterHref) {
      assets?.abort()
      try {
        const loaded = await call('get_chapter', { docId: book.docId, chapterHref: target.href }, controller.signal)
        await mutations
        if (controller.signal.aborted || lifetime.aborted) return
        commitJump(target, entry)
        chapter = loaded
        render(target)
      } catch (error) {
        if (!controller.signal.aborted && !lifetime.aborted) {
          reportError(error)
          hydrate()
        }
      }
      return
    }
    commitJump(target, entry)
    if (assets?.signal.aborted) hydrate()
    chapterFragment = target.fragment
    pendingRestore = target.blockId || target.fragment ? target : undefined
    restore(target)
    paintProgress(snapshot())
    clearTimeout(progressTimer)
    progressTimer = window.setTimeout(() => void flush(), 400)
  }

  function activeFragment() {
    const top = viewport.getBoundingClientRect().top
    const fragments = new Set(tocNodes.filter(node => node.href === chapter.chapterHref).map(node => node.fragment))
    const anchors = Array.from(prose.querySelectorAll<HTMLElement>('[data-anchor]'))
    const active = anchors.filter(anchor => fragments.has(anchor.dataset.anchor) && anchor.getBoundingClientRect().top <= top + 8).at(-1)
    return active?.dataset.anchor ?? chapterFragment
  }

  function drawer(tab: DrawerTab, query = '') {
    if (refreshButton?.disabled) return
    dismissPreview()
    closeDrawer?.()
    highlights?.dismissSelection()
    closeDrawer = openDrawer(view, {
      book, toc: toc ?? [], chapter, fragment: activeFragment(), highlightCount,
      jump: target => void go(target), remove, copy: copyFeedback, attach: canAttach() ? attachMarkdown : undefined,
      onClose: () => { closeDrawer = undefined },
    }, tab, query)
  }

  function dismissPreview(returnFocus = false) {
    if (returnFocus && previewDock.contains(document.activeElement)) previewLink?.focus({ preventScroll: true })
    previewRequest?.abort()
    previewRequest = undefined
    previewLink = undefined
    previewDock.replaceChildren()
  }

  async function showPreview(link: HTMLAnchorElement, href: string, fragment?: string) {
    const same = link === previewLink
    dismissPreview()
    if (same) return
    transition?.abort()
    if (assets?.signal.aborted) hydrate()
    highlights?.dismissSelection()
    previewLink = link
    const controller = new AbortController()
    previewRequest = controller
    const target = { href, fragment, pulse: true }
    try {
      let root = prose
      let label = fragment ? `#${fragment}` : chapter.title
      if (fragment && href !== chapter.chapterHref) {
        let cached = previewCache.get(href)
        if (!cached) {
          const loaded = await call('get_chapter', { docId: book.docId, chapterHref: href }, controller.signal)
          if (controller.signal.aborted || lifetime.aborted) return
          cached = { root: new DOMParser().parseFromString(loaded.html, 'text/html').body, title: loaded.title }
        }
        previewCache.delete(href)
        previewCache.set(href, cached)
        if (previewCache.size > 4) previewCache.delete(previewCache.keys().next().value!)
        root = cached.root
        label = cached.title || label
      }
      const anchor = fragment && anchorAt(root, fragment)
      const preview = anchor && extractPreview(anchor)
      if (!preview || !preview.text) {
        void go(target)
        return
      }
      const { text, blockId } = preview
      const kind = link.dataset.srNoteref === '1' ? '脚注预览' : '引用预览'
      const card = document.createElement('section')
      card.className = 'preview-card'
      card.setAttribute('aria-label', kind)
      card.innerHTML = `<header class="preview-head"><strong>${kind}</strong>
        <span title="${html(label)}">${html(label)}</span>
        <button type="button" class="icon-btn" data-close aria-label="关闭预览">${icon('close', 14)}</button></header>
        <div class="preview-body" tabindex="0"></div><footer class="preview-actions">
        <button type="button" class="icon-btn is-subtle" data-preview-jump>跳到原处</button>
        ${canAttach() ? '<button type="button" class="icon-btn" data-preview-attach>附到对话</button>' : ''}
        <button type="button" class="icon-btn" data-preview-copy>复制</button></footer>`
      const body = card.querySelector('.preview-body')!
      for (const part of text.split('\n\n')) {
        const p = document.createElement('p')
        p.textContent = part
        body.append(p)
      }
      card.querySelector<HTMLButtonElement>('[data-close]')!.onclick = () => dismissPreview(true)
      card.querySelector<HTMLButtonElement>('[data-preview-jump]')!.onclick = () => void go({ ...target, blockId })
      const attach = card.querySelector<HTMLButtonElement>('[data-preview-attach]')
      if (attach) attach.onclick = () => {
        void setContext({ docId: book.docId, chapterHref: href, mode: 'selection', blockId, quote: text }).catch(reportError)
      }
      const copy = card.querySelector<HTMLButtonElement>('[data-preview-copy]')!
      copy.onclick = () => void copyFeedback(text, copy).catch(reportError)
      previewDock.append(card)
    } catch {
      if (!controller.signal.aborted && !lifetime.aborted) void go(target)
    }
  }

  async function refresh(button: HTMLButtonElement) {
    const prevSnap = snapshot()
    const prevScrollTop = viewport.scrollTop
    const controller = new AbortController()
    transition?.abort()
    transition = controller
    button.disabled = true
    viewport.inert = true
    dismissPreview()
    highlights?.dismissSelection()
    closeDrawer?.()
    try {
      await Promise.all([flush(), mutations])
      if (controller.signal.aborted) return
      const refreshed = await call('open_book', { docId: book.docId }, controller.signal)
      if (controller.signal.aborted || lifetime.aborted) return
      book = refreshed.book
      toc = refreshed.toc
      title = bookTitle(book)
      tocNodes = flattenTOC(toc ?? [])
      railTitle.textContent = railTitle.title = title
      const recent = state.boot?.recent?.find(item => item.docId === book.docId)
      if (recent) recent.title = book.title
      highlightCount = refreshed.highlightsCount
      chapter = refreshed.initialChapter
      previewCache.clear()
      jumpHistory.length = 0
      jumpBack.hidden = true
      render({ blockId: prevSnap.blockId, offsetRatio: prevSnap.offsetRatio }, prevScrollTop)
    } catch (error) {
      if (!controller.signal.aborted) reportError(error)
    } finally {
      viewport.inert = false
      button.disabled = false
    }
  }

  const openTypo = () => {
    highlights?.dismissSelection()
    dock.hidden = !dock.hidden
    typo.classList.toggle('is-active', !dock.hidden)
    typo.setAttribute('aria-expanded', String(!dock.hidden))
    if (!dock.hidden) typography()
  }
  typo.setAttribute('aria-expanded', 'false')
  typo.onclick = openTypo
  dock.onclick = event => {
    const key = (event.target as Element).closest<HTMLButtonElement>('[data-pref]')?.dataset.pref
    if (!key) return
    const prefs: Prefs = { ...state.prefs }
    switch (key) {
      case 'serif': case 'sans': prefs.fontFamily = key; break
      case 'host': case 'light': case 'dark': prefs.themeMode = key; break
      case 'sizeDown': prefs.fontSize = Math.max(13, prefs.fontSize - 1); break
      case 'sizeUp': prefs.fontSize = Math.min(20, prefs.fontSize + 1); break
      case 'lineDown': prefs.lineHeight = Math.max(1.5, Number((prefs.lineHeight - 0.08).toFixed(2))); break
      case 'lineUp': prefs.lineHeight = Math.min(2, Number((prefs.lineHeight + 0.08).toFixed(2))); break
    }
    savePrefs(prefs)
    typography(key)
  }

  view.querySelector<HTMLButtonElement>('[data-back]')!.onclick = back
  view.querySelector<HTMLButtonElement>('[data-toc]')!.onclick = () => drawer('toc')
  view.querySelector<HTMLButtonElement>('[data-search]')!.onclick = () => drawer('search')
  const attachChapter = view.querySelector<HTMLButtonElement>('[data-attach-chapter]')
  if (attachChapter) attachChapter.onclick = () => {
    const current = snapshot()
    void setContext({ docId: book.docId, chapterHref: chapter.chapterHref, mode: 'chapter', blockId: current.blockId }).catch(reportError)
  }
  clear.onclick = () => { void setContext().catch(reportError) }
  prev.onclick = () => { if (chapter.prevHref) void go({ href: chapter.prevHref }) }
  next.onclick = () => { if (chapter.nextHref) void go({ href: chapter.nextHref }) }
  jumpBack.onclick = () => {
    const entry = jumpHistory.at(-1)
    if (!entry || refreshButton?.disabled) return
    jumpBack.disabled = true
    void go({ ...entry, pulse: true }, entry).finally(() => { jumpBack.disabled = false })
  }
  if (refreshButton) refreshButton.onclick = () => void refresh(refreshButton)
  function followLink(event: MouseEvent) {
    const a = (event.target as Element).closest<HTMLAnchorElement>('a[href]')
    const href = a?.getAttribute('href')
    if (a) event.preventDefault()
    if (a?.dataset.srHref && (a.dataset.srNoteref === '1' || a.dataset.srFragment)) {
      void showPreview(a, a.dataset.srHref, a.dataset.srFragment)
    } else {
      dismissPreview()
      if (a?.dataset.srHref) void go({ href: a.dataset.srHref })
      else if (href && /^https?:\/\//i.test(href)) void openLink(href).catch(reportError)
    }
  }
  prose.onclick = followLink
  prose.onauxclick = event => { if (event.button === 1) followLink(event) }
  document.addEventListener('keydown', event => {
    if (event.key === 'Escape' && previewLink) dismissPreview(true)
  }, { signal: lifetime })
  viewport.addEventListener('scroll', () => {
    const progress = snapshot()
    paintProgress(progress)
    if (restoringProgrammatically) return
    clearTimeout(progressTimer)
    progressTimer = window.setTimeout(() => void flush(), 400)
  }, { passive: true, signal: lifetime })
  if (typeof ResizeObserver !== 'undefined') {
    const resizeObserver = new ResizeObserver(() => {
      if (lifetime.aborted || !pendingRestore || viewport.clientHeight <= 0) return
      restore({ ...pendingRestore, pulse: false })
      paintProgress(snapshot())
    })
    resizeObserver.observe(viewport)
    lifetime.addEventListener('abort', () => resizeObserver.disconnect(), { once: true })
  }
  for (const event of ['wheel', 'touchstart', 'pointerdown', 'keydown']) {
    viewport.addEventListener(event, () => { pendingRestore = undefined }, { passive: true, signal: lifetime })
  }
  document.addEventListener('visibilitychange', () => { if (document.hidden) void flush() }, { signal: lifetime })
  window.addEventListener('pagehide', () => void flush(), { signal: lifetime })
  lifetime.addEventListener('abort', () => {
    abortNavigation()
    chapterLifetime?.abort()
    clearTimeout(progressTimer)
  }, { once: true })

  render(initialJump)
  return {
    drawer,
    async finish() {
      abortNavigation()
      await Promise.all([flush(), mutations, contextWrites])
      if (contextLabel) await setContext().catch(reportError)
    },
    resume: hydrate,
    current: snapshot,
  }
}
