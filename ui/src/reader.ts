import { referencePrefix } from './books.ts'
import { bindLayer } from '@ui-sdk/core'
import { bindWorkspaceSplitter } from './workspace-splitter.ts'
import { wrapToolbarButtons } from './toolbar.ts'
import { renderSegments } from './segments.ts'
import { call, canAttach, canMessage, canOpenLinks, escapeHTML as html, openLink, reportError, savePrefs, sendQuestion, updateContext } from './api.ts'
import { openDrawer } from './drawer.ts'
import type { DrawerTab } from './drawer.ts'
import { anchorAt, extractPreview } from './footnotes.ts'
import { anchorJump, blockAt, blockText, mountHighlights, rangeInBlock, resolveQuoteJump } from './highlights.ts'
import type { SelectedAnchorDraft } from './inline-notes.ts'
import { icon } from './icons.ts'
import type { IconName } from './icons.ts'
import { confirmRemoval, selectControl } from './workspace.ts'
import type { History, WorkspaceCommand } from './workspace.ts'
import { effectivePDFMode, pdfZoomLevels, mountPDFPageStage } from './pdf-view.ts'
import type { PDFZoom } from './pdf-view.ts'
import { createPassageFocus, discussionText, passageSession } from './passages.ts'
import { mountPinLayer } from './pin-layer.ts'
import { ReadingProgress } from './reading-progress.ts'
import { TEST_IDS } from './selectors.ts'
import {
  blocksBetween, bookTitle, cardToUpsertInput, computeVisibleBlocks, defaultPinGeometry, defaultReaderState,
  dogEarSlots, flattenTOC, foldsBetweenAnchors, getDogEar, isRestoringSavedProgress, mergeChapterCards,
  percent, recordJump, removeDogEar, shouldFlushProgress, state, toAnchorInput, upsertDogEar,
} from './state.ts'
import type {
  BookOpening, CardGroup, Chapter, CollapseRange, Color, ContextInput, DocReaderState, FlowCardAnchorInput,
  Jump, JumpOrigin, OpenTarget, PDFRectCardAnchorInput, Prefs, Progress, ReadingCard, UpsertCardInput,
} from './state.ts'
import { mountWorkbench, orderCardGroups, orderWorkbenchCards } from './workbench.ts'

const ratio = (value: number) => Math.max(0, Math.min(1, value))
const navButton = (action: string, label: string, glyph: IconName, testId?: string) =>
  `<button type="button" class="icon-btn" data-${action}${testId ? ` data-testid="${testId}"` : ''} title="${label}" aria-label="${label}">${icon(glyph, 15)}</button>`

export function copyFallback(text: string) {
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
  const label = [...button.childNodes]
  try {
    await copyText(text)
    button.textContent = '已复制'
    await new Promise(resolve => window.setTimeout(resolve, 900))
  } finally {
    button.replaceChildren(...label)
    button.disabled = false
  }
}

function escapeRegExp(text: string): string {
  return text.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')
}

export function mountReader(
  view: HTMLElement,
  opening: BookOpening,
  firstChapter: Chapter,
  initialJump: Jump,
  back: () => void,
  lifetime: AbortSignal,
  openExternalTarget?: (target: OpenTarget) => void,
  resolveReference?: (url: string) => void,
) {
  let { book, toc } = opening
  let title = bookTitle(book)
  let tocNodes = flattenTOC(toc ?? [])
  let chapter = firstChapter
  let readerState: DocReaderState = opening.readerState ?? defaultReaderState(book.docId)
  readerState.folds ??= []
  readerState.dogEars ??= []
  readerState.groups = orderCardGroups(readerState.groups ?? [])
  if (typeof readerState.contextWindow !== 'number') readerState.contextWindow = 2

  const search = state.boot?.passages === true && book.kind === 'pdf' ? passageSession(book.docId, Boolean(state.boot.passageProvider && book.attachmentKey && book.parentItemKey)) : undefined
  const passage = createPassageFocus()
  const jumpHistory: JumpOrigin[] = []
  const previewCache = new Map<string, { root: HTMLElement; title: string }>()
  const tempExpandedSqueezeBlocks = new Set<string>()
  const allBookCardsById = new Map<string, ReadingCard>()
  const deletedCardIds = new Set<string>()
  let fullBookCardsLoaded = false

  let pendingFoldStart: { chapterHref: string; blockId: string } | undefined
  let releasePreview: (() => void) | undefined
  let releaseType: (() => void) | undefined
  let previewRequest: AbortController | undefined
  let previewLink: HTMLAnchorElement | undefined
  let cardsCount = opening.cardsCount ?? opening.highlightsCount
  let chapterCards: ReadingCard[] = mergeChapterCards(chapter.cards, chapter.highlights)
  for (const initialCard of chapterCards) {
    allBookCardsById.set(initialCard.id, initialCard)
  }

  let chapterLifetime: AbortController | undefined
  let assets: AbortController | undefined
  let transition: AbortController | undefined
  let closeDrawer: (() => void) | undefined
  let progressTimer: number
  let readerStateTimer: number
  let readerStateDirty = false
  const readingProgress = new ReadingProgress(opening.progress, position => call('save_progress', position), reportError)
  let readerStateWrites = Promise.resolve()
  let mutations = Promise.resolve()
  let loadingCards = Promise.resolve()
  let contextWrites = Promise.resolve()
  let contextLabel = ''
  let highlights: ReturnType<typeof mountHighlights> | undefined
  let pdfStage: ReturnType<typeof mountPDFPageStage> | undefined
  let pdfZoom: PDFZoom = 'fit'
  let pdfCropMode = false
  let blockPositions: HTMLElement[] = []
  let chapterFragment: string | undefined
  let pendingRestore: Jump | undefined
  let restoringProgrammatically = false
  let initialRender = true

  let findOpen = false
  let findQuery = ''
  let findHits: { blockId: string; range: Range }[] = []
  let findActiveIndex = 0

  const paneRoot = view.closest<HTMLElement>('.pane') ?? view
  let workbenchPref: 'auto' | 'open' | 'closed' = 'auto'
  let isWideContainer = (paneRoot.getBoundingClientRect().width || view.getBoundingClientRect().width) >= 860
  view.onclick = null
  view.dataset.testid = TEST_IDS.readerRoot
  view.innerHTML = `<header class="top-rail"><div class="rail-left">
      ${navButton('back', '返回书架', 'back', TEST_IDS.readerBack)}<span class="rail-title" title="${html(title)}">${html(title)}</span>
    </div><div class="rail-right">
      ${navButton('toc', '目录', 'list', TEST_IDS.readerTocBtn)}${navButton('search', '全书搜索', 'search', TEST_IDS.readerSearchBtn)}${navButton('typo', '排版设置', 'type', TEST_IDS.readerTypoBtn)}
      ${book.kind === 'markdown' ? navButton('refresh', '刷新本地 Markdown', 'refresh') : ''}
      ${canAttach() ? `<button type="button" class="icon-btn is-subtle" data-attach-chapter data-testid="${TEST_IDS.readerAttachBtn}">${icon('clip', 13)}附本章</button>` : ''}
    </div></header>
    <div class="reading-bar" role="toolbar" aria-label="主动阅读控制栏"></div>
    <div class="reader-workspace">
      <div class="reader-main-col">
        <div class="find-bar" hidden>
          <div class="find-input-wrap">${icon('search', 13)}
            <input type="search" class="find-input" placeholder="页内查找…" aria-label="页内查找" spellcheck="false">
          </div>
          <span class="find-count" data-find-count aria-live="polite"></span>
          <button type="button" class="icon-btn find-ctl" data-find-prev title="上一处 (Shift+Enter)" aria-label="上一处">${icon('up', 13)}</button>
          <button type="button" class="icon-btn find-ctl" data-find-next title="下一处 (Enter)" aria-label="下一处">${icon('down', 13)}</button>
          <button type="button" class="icon-btn find-ctl" data-find-close title="关闭页内查找 (Esc)" aria-label="关闭页内查找">${icon('close', 13)}</button>
        </div>
        <div class="typo-dock" hidden></div>
        <main class="pane-body reader-scroll"><article class="prose" data-testid="${TEST_IDS.readerProse}"></article></main>
        <div class="preview-dock"></div>
        <div class="context-bar" hidden><div class="context-bar-label">${icon('clip', 13)}<span></span></div>
          <button type="button" class="context-bar-clear">清除</button></div>
        <div class="progress-track"><div class="progress-fill"></div></div>
        <footer class="bottom-rail">
          <button type="button" class="nav-btn" data-prev data-testid="${TEST_IDS.readerPrevBtn}">${icon('left', 13)}${book.kind === 'pdf' ? '上一页' : '上一章'}</button>
          <div class="rail-center">
            <button type="button" class="nav-btn is-jump-back" data-jump-back hidden>${icon('back', 12)}返回原处</button>
            <div class="dog-ear-bar" role="group" aria-label="折角书签"></div>
            <span class="rail-meta progress-pct" data-progress></span>
          </div>
          <button type="button" class="nav-btn" data-next data-testid="${TEST_IDS.readerNextBtn}">${book.kind === 'pdf' ? '下一页' : '下一章'}${icon('right', 13)}</button>
        </footer>
      </div>
      <div class="workbench-splitter" role="separator" aria-label="调整编排台尺寸" tabindex="0" hidden></div>
      <aside class="workbench-pane" data-testid="${TEST_IDS.workbenchPane}" aria-label="卡片编排台" hidden></aside>
    </div>`

  const readingBar = view.querySelector<HTMLElement>('.reading-bar')!
  const workspaceEl = view.querySelector<HTMLElement>('.reader-workspace')!
  const mainColEl = view.querySelector<HTMLElement>('.reader-main-col')!
  const workbenchSplitter = view.querySelector<HTMLElement>('.workbench-splitter')!
  const workbenchHost = view.querySelector<HTMLElement>('.workbench-pane')!
  const findBar = view.querySelector<HTMLElement>('.find-bar')!
  const findInput = findBar.querySelector<HTMLInputElement>('.find-input')!
  const findCountEl = findBar.querySelector<HTMLElement>('[data-find-count]')!
  const viewport = view.querySelector<HTMLElement>('.reader-scroll')!
  const prose = view.querySelector<HTMLElement>('.prose')!
  const dock = view.querySelector<HTMLElement>('.typo-dock')!
  const typo = view.querySelector<HTMLButtonElement>('[data-typo]')!
  const prev = view.querySelector<HTMLButtonElement>('[data-prev]')!
  const next = view.querySelector<HTMLButtonElement>('[data-next]')!
  const jumpBack = view.querySelector<HTMLButtonElement>('[data-jump-back]')!
  const dogEarBar = view.querySelector<HTMLElement>('.dog-ear-bar')!
  const refreshButton = view.querySelector<HTMLButtonElement>('[data-refresh]')
  const railTitle = view.querySelector<HTMLElement>('.rail-title')!
  const previewDock = view.querySelector<HTMLElement>('.preview-dock')!
  const bar = view.querySelector<HTMLElement>('.context-bar')!
  const clear = bar.querySelector<HTMLButtonElement>('button')!

  function hasPDFPage(): boolean {
    return book.kind === 'pdf' && Boolean(chapter.pdfPage)
  }

  function isPdfPageMode(): boolean {
    return hasPDFPage() && effectivePDFMode(readerState.pdfMode) === 'page'
  }

  function activeContentRoot(): HTMLElement {
    return pdfStage ? pdfStage.textLayer : prose
  }

  function isWorkbenchOpen(): boolean {
    return workbenchPref === 'auto' ? isWideContainer : workbenchPref === 'open'
  }

  const syncSplitter = bindWorkspaceSplitter(workbenchSplitter, workspaceEl, workbenchHost, () => isWideContainer, lifetime)

  function syncWorkspaceLayout() {
    const open = isWorkbenchOpen()
    workbenchSplitter.hidden = !open
    workbenchHost.hidden = !open
    workspaceEl.classList.toggle('has-workbench', open)
    syncSplitter()
  }

  function recomputeBookCardCount(): number {
    let count = 0
    for (const card of allBookCardsById.values()) {
      if (card.docId === book.docId || card.anchors.some(a => a.docId === book.docId)) {
        count++
      }
    }
    return fullBookCardsLoaded ? count : Math.max(cardsCount, count)
  }

  function flushReaderState(): Promise<void> {
    window.clearTimeout(readerStateTimer)
    if (!readerStateDirty || lifetime.aborted) return readerStateWrites
    readerStateDirty = false
    const snapshotState: DocReaderState = {
      docId: book.docId,
      pdfMode: readerState.pdfMode || 'page',
      contextWindow: readerState.contextWindow,
      highlightSqueeze: readerState.highlightSqueeze,
      folds: readerState.folds.map(fold => ({ ...fold })),
      dogEars: readerState.dogEars.map(entry => ({
        ...entry,
        folds: entry.folds ? entry.folds.map(fold => ({ ...fold })) : [],
      })),
      groups: readerState.groups.map(group => ({ ...group })),
    }
    readerStateWrites = readerStateWrites.catch(() => {}).then(async () => {
      await call('save_reader_state', snapshotState)
    })
    void readerStateWrites.catch(error => {
      readerStateDirty = true
      if (!lifetime.aborted) reportError(error)
    })
    return readerStateWrites
  }

  function scheduleReaderStateSave() {
    readerStateDirty = true
    window.clearTimeout(readerStateTimer)
    readerStateTimer = window.setTimeout(() => { void flushReaderState() }, 280)
  }

  function mutate<T>(change: () => Promise<T>): Promise<T> {
    const task = mutations.then(() => loadingCards).then(change)
    mutations = task.then(() => {}, () => {})
    return task
  }

  function applyCardUpdateLocally(saved: ReadingCard) {
    deletedCardIds.delete(saved.id)
    const wasKnown = allBookCardsById.has(saved.id)
    allBookCardsById.set(saved.id, saved)
    if (!fullBookCardsLoaded && !wasKnown && saved.docId === book.docId) {
      cardsCount++
    } else {
      cardsCount = recomputeBookCardCount()
    }

    const belongsToChapter = saved.anchors.some(a =>
      a.chapterHref === chapter.chapterHref && (a.docId || saved.docId) === book.docId,
    )
    if (belongsToChapter) {
      const idx = chapterCards.findIndex(item => item.id === saved.id)
      if (idx >= 0) chapterCards[idx] = saved
      else chapterCards.push(saved)
    } else {
      chapterCards = chapterCards.filter(item => item.id !== saved.id)
    }
    chapter.cards = chapterCards
  }

  function refreshAllCardSurfaces() {
    if (lifetime.aborted) return
    const allCards = Array.from(allBookCardsById.values())
    workbench.setCards(allCards)
    highlights?.draw(chapterCards)
    pdfStage?.setCards(chapterCards)
    if (!isPdfPageMode() && readerState.highlightSqueeze) applyFolds()
    renderReadingBar()
  }

  async function saveCardMutation(input: UpsertCardInput): Promise<ReadingCard> {
    return mutate(async () => {
      const { card } = await call('upsert_card', input)
      applyCardUpdateLocally(card)
      pinLayer.upsertExternal(card)
      refreshAllCardSurfaces()
      return card
    })
  }

  async function saveCardsBatchMutation(inputs: UpsertCardInput[]): Promise<void> {
    if (inputs.length === 0) return
    return mutate(async () => {
      for (const input of inputs) {
        const { card } = await call('upsert_card', input)
        applyCardUpdateLocally(card)
        pinLayer.upsertExternal(card)
      }
      refreshAllCardSurfaces()
    })
  }

  function removeCardLocally(id: string) {
    allBookCardsById.delete(id)
    cardsCount = fullBookCardsLoaded ? recomputeBookCardCount() : Math.max(0, cardsCount - 1)
    chapterCards = chapterCards.filter(item => item.id !== id)
    chapter.cards = chapterCards
    chapter.highlights = chapter.highlights.filter(item => item.id !== id)
    pinLayer.removeExternal(id)
  }

  async function deleteCardMutation(id: string): Promise<void> {
    return mutate(async () => {
      deletedCardIds.add(id)
      try {
        await call('delete_card', { id })
      } catch (error) {
        deletedCardIds.delete(id)
        throw error
      }
      removeCardLocally(id)
      refreshAllCardSurfaces()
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

  function handleParallelView(card: ReadingCard, targetChapterHref: string, firstBlockId: string) {
    void (async () => {
      let switchedMode = false
      if (hasPDFPage() && effectivePDFMode(readerState.pdfMode) !== 'flow') {
        readerState.pdfMode = 'flow'
        pdfCropMode = false
        switchedMode = true
      }
      if (chapter.chapterHref !== targetChapterHref) {
        await go({ href: targetChapterHref, blockId: firstBlockId, pulse: true })
      } else if (switchedMode) {
        render({ blockId: firstBlockId, pulse: true })
      }
      if (lifetime.aborted || chapter.chapterHref !== targetChapterHref) return
      const blockIds = blockPositions.map(el => el.dataset.blockId!).filter(Boolean)
      const autoFolds = foldsBetweenAnchors(blockIds, card.anchors, targetChapterHref, book.docId)
      readerState.folds = [
        ...readerState.folds.filter(fold => fold.chapterHref !== targetChapterHref),
        ...autoFolds,
      ]
      applyFolds()
      renderReadingBar()
      scheduleReaderStateSave()
      restore({ blockId: firstBlockId, pulse: true })
    })()
  }

  function handleCrossBookJump(anchor: { docId?: string; chapterHref: string; startBlockId?: string }) {
    if (!openExternalTarget || !anchor.docId) return
    openExternalTarget({
      initialView: 'reader',
      targetDocId: anchor.docId,
      targetChapterHref: anchor.chapterHref,
      targetBlockId: anchor.startBlockId,
    })
  }

  const citation = (chapterHref: string, quotes: string[]) => call('citation', { docId: book.docId, chapterHref, quotes }, lifetime)
  const copyCard = search ? async (card: ReadingCard, button: HTMLButtonElement) => {
    button.disabled = true
    try {
      const text = await discussionText(book, card.anchors, card.bodyMarkdown, citation)
      lifetime.throwIfAborted()
      if (!text) throw new Error('这张卡片没有可复制的文字')
      await copyFeedback(text, button)
    } finally {
      button.disabled = false
    }
  } : undefined

  const pinLayer = mountPinLayer(mainColEl, Array.from(allBookCardsById.values()), {
    book,
    canAttach: canAttach(),
    canMessage: canMessage(),
    copyCard,
    saveCard: saveCardMutation,
    deleteCard: deleteCardMutation,
    attachCard: card => setContext({ docId: card.docId, mode: 'cards', cardIds: [card.id] }),
    askCard: async card => {
      const { markdownText } = await call('build_context', { docId: card.docId, mode: 'cards', cardIds: [card.id] })
      lifetime.throwIfAborted()
      await sendQuestion(`请结合这张阅读卡片帮我分析与展开。\n\n${markdownText}`)
    },
    onJump: target => {
      const card = pinLayer.activeEditableCard()
      const anchors = card?.anchors.filter(a => (a.docId || card.docId) === book.docId &&
        a.chapterHref === target.href && a.startBlockId === target.blockId)
      void go(anchors?.length === 1 ? anchorJump(anchors[0]) : target)
    },
    onCrossBookJump: handleCrossBookJump,
    onParallelView: handleParallelView,
    onPinStateChange: () => {
      if (!lifetime.aborted) workbench.refreshPinStates()
    },
    onError: reportError,
  }, lifetime)

  const workbench = mountWorkbench(
    workbenchHost,
    Array.from(allBookCardsById.values()),
    readerState.groups,
    {
      book,
      getTOC: () => toc ?? [],
      canAttach: canAttach(),
      isCardPinned: cardId => pinLayer.isCardPinned(cardId),
      onTogglePin: card => pinLayer.toggleCardPin(card),
      onSaveCard: saveCardMutation,
      onSaveCardsBatch: saveCardsBatchMutation,
      onBeforeReorder: () => pinLayer.flushStrict(),
      onDeleteCard: deleteCardMutation,
      onUpdateGroups: (nextGroups: CardGroup[]) => {
        readerState.groups = orderCardGroups(nextGroups)
        scheduleReaderStateSave()
      },
      onFlushGroups: () => flushReaderState(),
      onAttachOutline: cardIds => setContext({
        docId: book.docId,
        mode: 'cards',
        ...(cardIds ? { cardIds } : {}),
      }),
      onCopyText: copyFeedback,
      onJump: target => { void go(target) },
      onCrossBookJump: handleCrossBookJump,
      onParallelView: handleParallelView,
      onClose: () => {
        workbenchPref = 'closed'
        syncWorkspaceLayout()
        renderReadingBar()
        readingBar.querySelector<HTMLButtonElement>('[data-workbench-toggle]')?.focus({ preventScroll: true })
      },
      onError: reportError,
    },
    lifetime,
  )

  async function loadAllBookCards(signal: AbortSignal) {
    const loaded: ReadingCard[] = []
    let offset = 0
    while (!signal.aborted) {
      const res = await call('list_cards', {
        docId: book.docId,
        includeGlobalPinned: true,
        offset,
      }, signal)
      if (signal.aborted) return
      loaded.push(...res.cards)
      offset += res.cards.length
      if (!res.hasMore || res.cards.length === 0) break
    }
    const legacy = await call('list_highlights', { docId: book.docId, limit: 200 }, signal)
    if (signal.aborted) return
    const merged = mergeChapterCards(loaded, legacy.highlights)
    for (const card of merged) {
      if (deletedCardIds.has(card.id)) continue
      const existing = allBookCardsById.get(card.id)
      if (!existing || card.updatedAt > existing.updatedAt) {
        allBookCardsById.set(card.id, card)
      }
    }
    fullBookCardsLoaded = true
    cardsCount = recomputeBookCardCount()
    const allCards = Array.from(allBookCardsById.values())
    pinLayer.replaceCards(allCards)
    workbench.setCards(allCards)
    renderReadingBar()
  }

  loadingCards = loadAllBookCards(lifetime).catch(error => {
    if (!lifetime.aborted) reportError(error)
  })

  function renderReadingBar() {
    const active = readingBar.querySelector<HTMLButtonElement>('button:focus')
    const focusKey = active && ['workbench-toggle', 'squeeze-toggle', 'crop-toggle', 'find-toggle'].find(key =>
      active.hasAttribute('data-' + key))
    const pdfHasLayout = hasPDFPage()
    const pageMode = isPdfPageMode()
    const manualChapterFolds = readerState.folds.filter(fold => fold.chapterHref === chapter.chapterHref)
    const squeeze = readerState.highlightSqueeze
    const ctxWin = clampContextWin(readerState.contextWindow)
    const foldStartHere = pendingFoldStart?.chapterHref === chapter.chapterHref ? pendingFoldStart.blockId : undefined
    const wbOpen = isWorkbenchOpen()

    const pdfModeSegment = pdfHasLayout
      ? `<div class="seg-group pdf-mode-group" data-testid="${TEST_IDS.readerPdfMode}" role="group" aria-label="PDF 视图模式">
           <button type="button" class="seg-btn${pageMode ? ' is-active' : ''}" data-pdf-mode="page" title="${chapter.pdfPage?.blocks.some(b => b.lines?.some(line => line.ends?.length)) ? '原版页 · 按 PDF 字符坐标选文' : '原版页'}" aria-pressed="${pageMode}">原版页</button>
           <button type="button" class="seg-btn${!pageMode ? ' is-active' : ''}" data-pdf-mode="flow" aria-pressed="${!pageMode}">流式重排</button>
         </div>`
      : ''

    const modeTools = pageMode
      ? `<button type="button" class="seg-btn${pdfCropMode ? ' is-active' : ''}" data-crop-toggle aria-pressed="${pdfCropMode}" title="框选图表摘录（也可按住 Alt 拖拽框选）">${icon('crop', 12)}框选摘录</button>`
      : `<button type="button" class="seg-btn${squeeze ? ' is-active' : ''}" data-squeeze-toggle aria-pressed="${squeeze}" title="仅看含标注或卡片的正文段落">${icon('fold', 12)}仅看标注</button>
         <div class="seg-group ctx-win-group" role="group" aria-label="保留上下文段数">
           ${[0, 1, 2].map(win => `<button type="button" class="seg-btn${ctxWin === win ? ' is-active' : ''}" data-ctx-win="${win}" aria-pressed="${ctxWin === win}" title="标注前后保留 ${win} 段上下文">${win}段</button>`).join('')}
         </div>
         ${manualChapterFolds.length > 0 ? `<button type="button" class="tb-btn is-active" data-unfold-chapter title="展开本章全部手动折叠">${icon('unfold', 11)}展开 (${manualChapterFolds.length})</button>` : ''}
         ${foldStartHere ? `<span class="fold-anchor-pill">起点 ${html(foldStartHere)} · 点目标段折叠 <button type="button" class="fold-anchor-cancel" data-cancel-fold aria-label="取消折叠起点">×</button></span>` : ''}`

    renderSegments(readingBar, `<div class="reading-bar-left">
        ${pdfModeSegment}
        ${modeTools}
      </div>
      <div class="reading-bar-right">
        <button type="button" class="icon-btn is-subtle" data-new-synthesis data-testid="${TEST_IDS.readerNewSynthesis}" title="新建顶层写作综合卡">${icon('plus', 12)}写作卡</button>
        <button type="button" class="icon-btn${wbOpen ? ' is-active' : ''}" data-workbench-toggle data-testid="${TEST_IDS.readerWorkbenchToggle}" aria-expanded="${wbOpen}" title="展开或收起卡片编排台">${icon('layout', 13)}<span>编排台 (${cardsCount})</span></button>
        <button type="button" class="icon-btn${findOpen ? ' is-active' : ''}" data-find-toggle aria-pressed="${findOpen}" title="页内查找 (Cmd/Ctrl+F)" aria-label="页内查找">${icon('search', 13)}</button>
      </div>`)
    if (focusKey) readingBar.querySelector<HTMLButtonElement>(`[data-${focusKey}]`)?.focus({ preventScroll: true })
  }

  function clampContextWin(val: number): 0 | 1 | 2 {
    if (val <= 0) return 0
    if (val === 1) return 1
    return 2
  }

  function renderDogEars() {
    dogEarBar.innerHTML = dogEarSlots.map(slot => {
      const entry = getDogEar(readerState.dogEars, slot)
      if (!entry) {
        return `<button type="button" class="dog-ear-btn" data-dog-ear="${slot}" title="折角书签 ${slot}：点击记录当前位置与折叠状态" aria-label="记录折角书签 ${slot}">${icon('bookmark', 11)}${slot}</button>`
      }
      const tip = `折角书签 ${slot}：${entry.label || entry.chapterHref}（点击跳转并恢复折叠，Shift+点击清除）`
      return `<span class="dog-ear-slot is-occupied">
        <button type="button" class="dog-ear-btn is-occupied" data-dog-ear="${slot}" title="${html(tip)}" aria-label="跳转折角书签 ${slot}">${icon('bookmark', 11)}${slot}</button>
        <button type="button" class="dog-ear-clear" data-dog-ear-clear="${slot}" title="清除折角书签 ${slot}" aria-label="清除折角书签 ${slot}">×</button>
      </span>`
    }).join('')
  }

  function anchoredBlocksForCurrentChapter(blockIds: readonly string[]): Set<string> {
    const anchored = new Set<string>()
    for (const card of chapterCards) {
      for (const saved of card.anchors) {
        const anchor = highlights?.locations.get(saved) ?? saved
        if ((anchor.docId || card.docId) !== book.docId || anchor.chapterHref !== chapter.chapterHref) continue
        if (anchor.startBlockId) {
          for (const id of blocksBetween(blockIds, anchor.startBlockId, anchor.endBlockId || anchor.startBlockId)) {
            anchored.add(id)
          }
        } else if (anchor.quote.exact.trim()) {
          for (const blockEl of blockPositions) {
            const bid = blockEl.dataset.blockId
            if (bid && blockText(blockEl).text.includes(anchor.quote.exact.trim())) {
              anchored.add(bid)
            }
          }
        }
      }
    }
    return anchored
  }

  function blockVisualTarget(el: HTMLElement): HTMLElement {
    return el.tagName === 'TABLE' ? (el.closest<HTMLElement>('.sr-table-wrap') ?? el) : el
  }

  function applyFolds() {
    if (isPdfPageMode()) return
    for (const barEl of prose.querySelectorAll('.fold-bar')) barEl.remove()
    const blockIds = blockPositions.map(el => el.dataset.blockId!).filter(Boolean)
    const manualFolds = readerState.folds.filter(fold => fold.chapterHref === chapter.chapterHref)
    const anchoredIds = anchoredBlocksForCurrentChapter(blockIds)
    const visibility = computeVisibleBlocks(
      blockIds,
      manualFolds,
      readerState.highlightSqueeze,
      readerState.contextWindow,
      anchoredIds,
      tempExpandedSqueezeBlocks,
      passage.visible,
    )

    for (const el of blockPositions) {
      const id = el.dataset.blockId
      if (!id) continue
      const isHidden = visibility.hiddenBlockIds.has(id)
      const visual = blockVisualTarget(el)
      visual.hidden = isHidden
      el.classList.toggle('is-folded-block', isHidden)
      el.classList.toggle('is-fold-start', pendingFoldStart?.chapterHref === chapter.chapterHref && pendingFoldStart.blockId === id)
    }

    for (const gap of visibility.gaps) {
      const firstEl = blockAt(prose, gap.fromBlockId)
      if (!firstEl) continue
      const target = blockVisualTarget(firstEl)
      const foldBtn = document.createElement('button')
      foldBtn.type = 'button'
      foldBtn.className = `fold-bar is-${gap.kind}`
      const text = gap.kind === 'manual'
        ? `已折叠 ${gap.count} 段 · 点击展开`
        : `略去 ${gap.count} 段未标注正文 · 点击临时展开`
      foldBtn.innerHTML = `${icon('unfold', 12)}<span>${html(text)}</span>`
      foldBtn.onclick = event => {
        event.preventDefault()
        event.stopPropagation()
        if (gap.kind === 'manual') {
          const toRemove = new Set(gap.foldIds)
          readerState.folds = readerState.folds.filter(fold => !toRemove.has(fold.id))
          applyFolds()
          renderReadingBar()
          scheduleReaderStateSave()
        } else {
          for (const id of gap.blockIds) tempExpandedSqueezeBlocks.add(id)
          applyFolds()
        }
      }
      target.before(foldBtn)
    }
  }

  function ensureBlockVisible(blockId: string | undefined) {
    if (!blockId || isPdfPageMode()) return
    const el = blockAt(prose, blockId)
    if (!el) return
    const visual = blockVisualTarget(el)
    if (!visual.hidden) return
    const blockIds = blockPositions.map(item => item.dataset.blockId!).filter(Boolean)
    let unfoldedManual = false
    readerState.folds = readerState.folds.filter(fold => {
      if (fold.chapterHref !== chapter.chapterHref) return true
      const covered = blocksBetween(blockIds, fold.fromBlockId, fold.toBlockId)
      if (covered.includes(blockId)) {
        unfoldedManual = true
        return false
      }
      return true
    })
    tempExpandedSqueezeBlocks.add(blockId)
    applyFolds()
    if (unfoldedManual) {
      renderReadingBar()
      scheduleReaderStateSave()
    }
  }

  function handleFoldSelection(spannedBlockIds: string[]) {
    if (spannedBlockIds.length === 0 || isPdfPageMode()) return
    const blockIds = blockPositions.map(el => el.dataset.blockId!).filter(Boolean)
    if (spannedBlockIds.length >= 3) {
      const fromBlockId = spannedBlockIds[0]
      const toBlockId = spannedBlockIds[spannedBlockIds.length - 1]
      const newFold: CollapseRange = {
        id: `fold-${Date.now()}-${fromBlockId}-${toBlockId}`,
        chapterHref: chapter.chapterHref,
        fromBlockId,
        toBlockId,
        hiddenBlockCount: spannedBlockIds.length,
      }
      pendingFoldStart = undefined
      readerState.folds = [...readerState.folds, newFold]
      applyFolds()
      renderReadingBar()
      scheduleReaderStateSave()
      return
    }

    const clickedId = spannedBlockIds[0]
    if (pendingFoldStart?.chapterHref === chapter.chapterHref && pendingFoldStart.blockId !== clickedId) {
      const span = blocksBetween(blockIds, pendingFoldStart.blockId, clickedId)
      if (span.length > 0) {
        const newFold: CollapseRange = {
          id: `fold-${Date.now()}-${span[0]}-${span[span.length - 1]}`,
          chapterHref: chapter.chapterHref,
          fromBlockId: span[0],
          toBlockId: span[span.length - 1],
          hiddenBlockCount: span.length,
        }
        pendingFoldStart = undefined
        readerState.folds = [...readerState.folds, newFold]
        applyFolds()
        renderReadingBar()
        scheduleReaderStateSave()
        return
      }
    }

    pendingFoldStart = { chapterHref: chapter.chapterHref, blockId: clickedId }
    applyFolds()
    renderReadingBar()
  }

  function clearFindHighlights() {
    if (typeof CSS !== 'undefined' && 'highlights' in CSS) {
      CSS.highlights.delete('sr-search-hit')
      CSS.highlights.delete('sr-search-active')
    }
  }

  function paintFindHighlights(scrollToActive = false) {
    if (typeof CSS !== 'undefined' && 'highlights' in CSS && typeof Highlight !== 'undefined') {
      const allSet = new Highlight()
      const activeSet = new Highlight()
      findHits.forEach((hit, idx) => {
        if (idx === findActiveIndex) activeSet.add(hit.range)
        else allSet.add(hit.range)
      })
      CSS.highlights.set('sr-search-hit', allSet)
      CSS.highlights.set('sr-search-active', activeSet)
    }
    if (!findQuery.trim()) {
      findCountEl.textContent = ''
    } else {
      findCountEl.textContent = findHits.length ? `${findActiveIndex + 1} / ${findHits.length}` : '0 / 0'
    }
    if (scrollToActive && findHits[findActiveIndex]) {
      const active = findHits[findActiveIndex]
      ensureBlockVisible(active.blockId)
      const rect = active.range.getBoundingClientRect()
      const vpRect = viewport.getBoundingClientRect()
      if (rect.height > 0 && (rect.top < vpRect.top + 28 || rect.bottom > vpRect.bottom - 28)) {
        viewport.scrollTop = Math.max(0, viewport.scrollTop + (rect.top - vpRect.top) - vpRect.height * 0.28)
      }
    }
  }

  function runInPageFind(scrollToFirst = true) {
    findHits = []
    findActiveIndex = 0
    const needle = findQuery.trim()
    if (!needle) {
      clearFindHighlights()
      findCountEl.textContent = ''
      return
    }
    const pattern = new RegExp(escapeRegExp(needle), 'giu')
    for (const blockEl of blockPositions) {
      const blockId = blockEl.dataset.blockId
      if (!blockId) continue
      const { text } = blockText(blockEl)
      for (const match of text.matchAll(pattern)) {
        const start = match.index
        const end = start + match[0].length
        const domRange = rangeInBlock(blockEl, start, end)
        if (domRange) findHits.push({ blockId, range: domRange })
      }
    }
    paintFindHighlights(scrollToFirst)
  }

  function stepFind(delta: 1 | -1) {
    if (!findHits.length) {
      runInPageFind(true)
      return
    }
    findActiveIndex = (findActiveIndex + delta + findHits.length) % findHits.length
    paintFindHighlights(true)
  }

  function toggleFindBar(forceOpen?: boolean) {
    findOpen = forceOpen ?? !findOpen
    findBar.hidden = !findOpen
    renderReadingBar()
    if (findOpen) {
      findInput.focus({ preventScroll: true })
      findInput.select()
      if (findQuery.trim()) runInPageFind(true)
    } else {
      clearFindHighlights()
    }
  }

  function typography(focus?: string) {
    const { fontFamily, fontSize, lineHeight, themeMode } = state.prefs
    const segment = (key: string, label: string, active: boolean, name = label) =>
      `<button type="button" class="seg-btn${active ? ' is-active' : ''}" data-pref="${key}" aria-label="${name}" aria-pressed="${active}">${label}</button>`
    const step = (key: string, label: string, labelTitle: string, disabled: boolean) =>
      `<button type="button" class="stepper-ctl" data-pref="${key}" aria-label="${labelTitle}"${disabled ? ' disabled' : ''}>${label}</button>`
    renderSegments(dock, `<div class="typo-row"><div class="seg-group" role="group" aria-label="字体">
      ${segment('serif', '衬线', fontFamily === 'serif')}${segment('sans', '无衬线', fontFamily === 'sans')}</div>
      <div class="stepper">${step('sizeDown', 'A−', '减小字号', fontSize <= 13)}<output>${fontSize}px</output>${step('sizeUp', 'A+', '增大字号', fontSize >= 20)}</div>
      <div class="stepper">${step('lineDown', '−', '减小行高', lineHeight <= 1.5)}<output>${lineHeight.toFixed(2)}</output>${step('lineUp', '+', '增大行高', lineHeight >= 2)}</div>
      </div><div class="typo-row"><span class="rail-meta">主题模式</span><div class="seg-group" role="group" aria-label="主题模式">
      ${segment('host', '跟随宿主', themeMode === 'host')}${segment('light', icon('sun', 12), themeMode === 'light', '浅色')}
      ${segment('dark', icon('moon', 12), themeMode === 'dark', '深色')}</div></div>`)
    if (focus) {
      const button = dock.querySelector<HTMLButtonElement>(`[data-pref="${focus}"]`)
      if (button?.disabled) typo.focus()
      else button?.focus()
    }
  }

  function snapshot(): Progress {
    const { top, bottom } = viewport.getBoundingClientRect()
    const pageMode = isPdfPageMode()
    const visible: { block: HTMLElement; rect: DOMRect }[] = []
    let firstTop = Infinity
    let block: HTMLElement | undefined
    let rect: DOMRect | undefined
    for (const candidate of blockPositions) {
      if (blockVisualTarget(candidate).hidden) continue
      const candidateRect = candidate.getBoundingClientRect()
      if (candidateRect.height <= 0 || candidateRect.bottom <= top + (pageMode ? 4 : 1)) continue
      if (pageMode) {
        firstTop = Math.min(firstTop, Math.max(top, candidateRect.top))
        visible.push({ block: candidate, rect: candidateRect })
      } else if (candidateRect.top < bottom) {
        block = candidate
        rect = candidateRect
        break
      }
    }
    // Anchor the whole row to its highest visible point, even across columns.
    // Strictly smaller left edges preserve DOM order for coincident blocks.
    for (const item of visible) {
      if (item.rect.top <= firstTop + 6 && (!rect || item.rect.left < rect.left)) {
        block = item.block
        rect = item.rect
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
    const unit = book.kind === 'pdf' ? '页' : '章'
    view.querySelector<HTMLElement>('.progress-fill')!.style.width = `${value}%`
    view.querySelector('[data-progress]')!.textContent = `${chapter.spineIndex + 1}/${chapter.spineCount}${unit} · ${value}%`
  }

  function flush() {
    clearTimeout(progressTimer)
    if (!shouldFlushProgress({ aborted: lifetime.aborted, restoring: restoringProgrammatically, viewportHeight: viewport.clientHeight })) {
      return readingProgress.settled()
    }
    const progress = snapshot()
    paintProgress(progress)
    return readingProgress.save(progress)
  }

  function clearPassage() {
    if (!passage.visible.size) return
    passage.clear()
    if (pendingRestore?.passage) pendingRestore = undefined
    applyFolds()
  }

  function relocateJump(target: Jump): Jump {
    clearPassage()
    if (target.passage) {
      const blockId = passage.focus(blockPositions, target)
      if (!blockId) reportError(new Error('已打开对应页，未能唯一定位原文，请核对。'))
      else applyFolds()
      return { ...target, blockId }
    }
    if (!target.quote?.exact) return target
    const blocks = isPdfPageMode() && chapter.pdfPage
      ? chapter.pdfPage.blocks
      : blockPositions.map(el => ({
          blockId: el.dataset.blockId!, text: blockText(el).text,
        }))
    return resolveQuoteJump(blocks, target)
  }

  function restore(target: Jump, fallbackScrollTop = 0) {
    const root = activeContentRoot()
    const fragNode = target.fragment ? anchorAt(root, target.fragment) : undefined
    const fragBlockId = fragNode?.closest<HTMLElement>('[data-block-id]')?.dataset.blockId ??
      fragNode?.querySelector<HTMLElement>('[data-block-id]')?.dataset.blockId
    if (!target.passage) ensureBlockVisible(target.blockId ?? fragBlockId)
    const node = fragNode || (target.blockId ? blockAt(root, target.blockId) : undefined)
    restoringProgrammatically = true
    try {
      if (!node) {
        viewport.scrollTop = Math.min(fallbackScrollTop, Math.max(0, viewport.scrollHeight - viewport.clientHeight))
        return
      }
      if (viewport.clientHeight <= 0) return
      const line = target.passage ? passage.firstRange()?.getClientRects()[0] : undefined
      const top = line ? line.top - viewport.clientHeight * 0.22 : node.getBoundingClientRect().top
      const targetTop = viewport.scrollTop + (top - viewport.getBoundingClientRect().top) +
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
    const position = snapshot()
    paintProgress(position)
    // The chapter has rendered. Do not wait for a scroll event or the debounce timer.
    if (!lifetime.aborted && viewport.clientHeight > 0) readingProgress.present(position)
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
    if (isPdfPageMode()) return
    const controller = new AbortController()
    assets = controller
    const images = Array.from(prose.querySelectorAll<HTMLImageElement>('img[data-sr-asset]:not([src]), img[data-sr-raw-asset^="pdf:"][src]'))
    const pending = new Map<string, Promise<{ dataUri: string }>>()
    let reported = false
    const root = document.documentElement
    let dark = root.dataset.appearance === 'dark'
    const requestAsset = (assetHref: string) => {
      const request = call('get_asset', { docId: book.docId, assetHref }, controller.signal).catch(error => {
        // Older PDF renderers parse the theme suffix as part of the page or crop.
        if (!controller.signal.aborted && pending.get(assetHref) === request &&
          assetHref.startsWith('pdf:') && assetHref.endsWith('?theme=dark') && error instanceof Error &&
          /invalid PDF (page asset href|crop coordinate)/.test(error.message)) {
          return call('get_asset', { docId: book.docId, assetHref: assetHref.split('?')[0] }, controller.signal)
        }
        throw error
      })
      return request
    }
    const load = (image: HTMLImageElement) => {
      const raw = image.dataset.srRawAsset ??= image.dataset.srAsset!
      const pdf = raw.startsWith('pdf:')
      const assetHref = pdf ? raw.replace(/\?theme=.*$/, '') + (dark ? '?theme=dark' : '') : raw
      const request = pending.get(assetHref) ?? requestAsset(assetHref)
      pending.set(assetHref, request)
      const stale = () => controller.signal.aborted || pending.get(assetHref) !== request
      void request.then(({ dataUri }) => {
        if (stale() || !/^data:image\//i.test(dataUri)) return
        image.addEventListener('load', () => {
          if (stale()) return
          if (pendingRestore) restore({ ...pendingRestore, pulse: false })
          paintProgress(snapshot())
        }, { once: true, signal: controller.signal })
        image.src = dataUri
        delete image.dataset.srAsset
        image.classList.remove('sr-deferred-img')
      }, error => {
        if (!stale() && !reported) {
          reported = true
          reportError(error)
        }
      })
    }
    const appearance = new MutationObserver(() => {
      const nextDark = root.dataset.appearance === 'dark'
      if (dark === nextDark) return
      dark = nextDark
      for (const href of pending.keys()) {
        if (href.startsWith('pdf:')) pending.delete(href)
      }
      prose.querySelectorAll<HTMLImageElement>('img[data-sr-raw-asset^="pdf:"]').forEach(load)
    })
    appearance.observe(root, { attributeFilter: ['data-appearance'] })
    controller.signal.addEventListener('abort', () => appearance.disconnect(), { once: true })
    if (typeof IntersectionObserver === 'undefined') {
      images.forEach(load)
      return
    }
    const observer = new IntersectionObserver(entries => {
      for (const entry of entries) {
        if (!entry.isIntersecting) continue
        observer.unobserve(entry.target)
        if (entry.target instanceof HTMLImageElement) load(entry.target)
      }
    }, { root: viewport, rootMargin: '420px 0px' })
    images.forEach(image => observer.observe(image))
    controller.signal.addEventListener('abort', () => observer.disconnect(), { once: true })
  }

  function selectionContext(anchor: FlowCardAnchorInput, note?: string): ContextInput {
    return {
      docId: book.docId,
      chapterHref: anchor.chapterHref,
      mode: 'selection',
      blockId: anchor.startBlockId,
      quote: anchor.quote.exact,
      note,
    }
  }

  async function loadTruncatedChapterCards(rendered: Chapter, signal: AbortSignal) {
    let offset = rendered.cards?.length ?? 0
    while (!signal.aborted) {
      const data = await call('list_cards', {
        docId: book.docId,
        chapterHref: rendered.chapterHref,
        includeGlobalPinned: true,
        offset,
      }, signal)
      if (signal.aborted) return
      rendered.cards = [...(rendered.cards ?? []), ...data.cards]
      offset += data.cards.length
      if (!data.hasMore || data.cards.length === 0) break
    }
    if (!signal.aborted && chapter === rendered) {
      const merged = mergeChapterCards(rendered.cards, rendered.highlights)
        .filter(card => !deletedCardIds.has(card.id))
      for (const card of merged) {
        const existing = allBookCardsById.get(card.id)
        if (!existing || card.updatedAt > existing.updatedAt) {
          allBookCardsById.set(card.id, card)
        }
      }
      chapterCards = merged.map(card => allBookCardsById.get(card.id) ?? card)
      rendered.cards = chapterCards
      refreshAllCardSurfaces()
    }
  }

  function render(target: Jump & { landed?: boolean }, fallbackScrollTop?: number) {
    dismissPreview()
    chapterLifetime?.abort()
    passage.clear()
    pdfStage = undefined
    chapterLifetime = new AbortController()
    const signal = chapterLifetime.signal
    const rendered = chapter
    rendered.highlights ??= []
    const mergedChapterCards = mergeChapterCards(rendered.cards, rendered.highlights)
      .filter(card => !deletedCardIds.has(card.id))
    for (const card of mergedChapterCards) {
      const prevKnown = allBookCardsById.get(card.id)
      if (!prevKnown || card.updatedAt > prevKnown.updatedAt) {
        allBookCardsById.set(card.id, card)
      }
    }
    chapterCards = mergedChapterCards.map(card => allBookCardsById.get(card.id) ?? card)

    tempExpandedSqueezeBlocks.clear()
    if (pendingFoldStart && pendingFoldStart.chapterHref !== rendered.chapterHref) {
      pendingFoldStart = undefined
    }
    chapterFragment = target.fragment
    const attachment = book.attachmentKey ?? book.parentItemKey
    const source = book.kind === 'markdown'
      ? book.filePath ?? '本地 Markdown'
      : book.docId.startsWith('pdf:')
        ? book.filePath ?? '本地 PDF'
        : attachment
          ? `Zotero · ${attachment}`
          : 'Zotero'

    const pageMode = isPdfPageMode()
    if (pageMode && chapter.pdfPage) {
      prose.hidden = true
      prose.replaceChildren()
      pdfStage = mountPDFPageStage({
        viewport,
        book,
        chapter,
        pdfPage: chapter.pdfPage,
        initialCards: chapterCards,
        initialZoom: pdfZoom,
        initialCropMode: pdfCropMode,
        sourceLabel: source,
        getActiveLinkTarget: () => pinLayer.activeEditableCard(),
        onZoomChange: nextZoom => {
          pdfZoom = nextZoom
        },
        onCropModeChange: active => {
          pdfCropMode = active
          renderReadingBar()
        },
        onFocusCard: card => {
          pinLayer.promoteOrFocus(card)
          if (isWorkbenchOpen()) workbench.focusCard(card.id)
        },
        onPinCropCard: async (anchor: PDFRectCardAnchorInput) => {
          const pin = pinLayer.nextPinGeometry({
            pinned: true,
            minimized: false,
            globalPin: false,
            xRatio: 0.52,
            yRatio: 0.12,
            width: 300,
            height: 240,
          })
          const saved = await saveCardMutation({
            docId: book.docId,
            role: 'excerpt',
            color: 'amber',
            anchors: [anchor],
            pin,
          })
          pinLayer.upsertExternal(saved, { focusEditor: true, pulse: true })
        },
        onLinkCropToActive: async (anchor: PDFRectCardAnchorInput) => {
          const active = pinLayer.activeEditableCard()
          if (!active) throw new Error('请先在顶层钉住或激活一张可编辑卡片')
          const duplicate = active.anchors.some(existing =>
            existing.kind === 'pdf-rect' &&
            (existing.docId || active.docId) === (anchor.docId || book.docId) &&
            existing.chapterHref === anchor.chapterHref &&
            existing.cropAssetHref === anchor.cropAssetHref,
          )
          const nextAnchors = duplicate
            ? active.anchors.map(item => toAnchorInput(item))
            : [...active.anchors.map(item => toAnchorInput(item)), anchor]
          const saved = await saveCardMutation(cardToUpsertInput(active, { anchors: nextAnchors }))
          pinLayer.upsertExternal(saved, { pulse: true })
        },
        onSaveCropToWorkbench: async (anchor: PDFRectCardAnchorInput) => {
          const existingLocal = Array.from(allBookCardsById.values()).filter(c => c.sourceOrigin === 'local')
          const maxOrder = existingLocal.reduce((acc, c) => Math.max(acc, c.sortOrder), -10)
          const saved = await saveCardMutation({
            docId: book.docId,
            sortOrder: maxOrder + 10,
            role: 'excerpt',
            color: 'amber',
            anchors: [anchor],
            pin: { ...defaultPinGeometry, pinned: false, minimized: false, globalPin: false },
          })
          if (!isWorkbenchOpen()) {
            workbenchPref = 'open'
            syncWorkspaceLayout()
            renderReadingBar()
          }
          workbench.focusCard(saved.id)
        },
        onPageImageLoaded: () => {
          if (pendingRestore) restore({ ...pendingRestore, pulse: false })
          paintProgress(snapshot())
        },
        onError: reportError,
        signal,
      })
      blockPositions = pdfStage.blockElements()
    } else {
      prose.hidden = false
      const kickerBadge = book.kind === 'markdown'
        ? '<span class="tag is-accent">Markdown</span>'
        : book.kind === 'pdf'
          ? `<span class="tag is-pdf">PDF</span><span class="pdf-page-count">第 ${html(chapter.pdfPage?.pageLabel || String(chapter.spineIndex + 1))} / ${chapter.spineCount} 页</span><span>·</span>`
          : `<span>第 ${chapter.spineIndex + 1} / ${chapter.spineCount} 章</span><span>·</span>`
      prose.innerHTML = `<div class="ch-kicker">
        ${kickerBadge}
        <span class="chapter-source${book.kind !== 'epub' && !book.docId.startsWith('zotero:') ? ' is-markdown' : ''}" title="${html(source)}">${html(source)}</span></div>${chapter.html}`
      if (!prose.querySelector('h1')) {
        const heading = document.createElement('h1')
        heading.textContent = chapter.title
        prose.querySelector('.ch-kicker')!.after(heading)
      }
      blockPositions = Array.from(prose.querySelectorAll<HTMLElement>('[data-block-id]'))
      if (!canOpenLinks()) {
        for (const link of prose.querySelectorAll('a[href^="http"]')) {
          if (resolveReference && link.getAttribute('href')?.startsWith(referencePrefix)) continue
          link.removeAttribute('href')
          link.setAttribute('aria-disabled', 'true')
          link.setAttribute('tabindex', '-1')
        }
      }
    }

    prev.disabled = !chapter.prevHref
    next.disabled = !chapter.nextHref

    const currentPageIndex = chapter.pdfPage?.pageIndex ?? chapter.spineIndex
    const currentPageLabel = chapter.pdfPage?.pageLabel
    const contentRoot = activeContentRoot()

    highlights = mountHighlights(contentRoot, viewport, view, chapterCards, {
      docId: book.docId,
      chapterHref: chapter.chapterHref,
      pageIndex: currentPageIndex,
      pageLabel: currentPageLabel,
      surfaceMode: pageMode ? 'pdf-page' : 'flow',
      canAttach: canAttach(),
      canMessage: canMessage(),
      getActiveLinkTarget: () => pinLayer.activeEditableCard(),
      getPendingFoldStart: () => pendingFoldStart?.chapterHref === chapter.chapterHref ? pendingFoldStart.blockId : undefined,
      saveHighlightCard: async (draft: SelectedAnchorDraft, color: Color, note?: string, pin = false) => {
        const changes = {
          color,
          ...(note !== undefined ? { bodyMarkdown: note } : {}),
          ...(pin ? { pin: draft.matchedCard?.pin.pinned
            ? { ...draft.matchedCard.pin, minimized: false }
            : pinLayer.nextPinGeometry() } : {}),
        }
        const saved = await saveCardMutation(draft.matchedCard
          ? cardToUpsertInput(draft.matchedCard, changes)
          : { docId: book.docId, role: 'highlight', anchors: [draft.anchor], ...changes })
        if (pin && !signal.aborted) pinLayer.upsertExternal(saved, { focusEditor: true, pulse: true })
        return saved
      },
      pinExcerpt: async (draft: SelectedAnchorDraft) => {
        const pin = pinLayer.nextPinGeometry({
          pinned: true,
          minimized: false,
          globalPin: false,
          xRatio: 0.52,
          yRatio: 0.12,
          width: 292,
          height: 220,
        })
        const saved = draft.matchedCard
          ? await saveCardMutation(cardToUpsertInput(draft.matchedCard, {
              role: draft.matchedCard.role === 'highlight' ? 'excerpt' : draft.matchedCard.role,
              pin,
            }))
          : await saveCardMutation({
              docId: book.docId,
              role: 'excerpt',
              color: 'amber',
              anchors: [draft.anchor],
              pin,
            })
        pinLayer.upsertExternal(saved, { focusEditor: true, pulse: true })
        return saved
      },
      linkToActiveCard: async (anchor: FlowCardAnchorInput) => {
        const active = pinLayer.activeEditableCard()
        if (!active) throw new Error('请先在顶层选中一张可编辑卡片')
        const duplicate = active.anchors.some(existing =>
          existing.kind === 'flow' &&
          (existing.docId || active.docId) === (anchor.docId || book.docId) &&
          existing.chapterHref === anchor.chapterHref &&
          existing.startBlockId === anchor.startBlockId &&
          (existing.endBlockId ?? existing.startBlockId) === (anchor.endBlockId ?? anchor.startBlockId) &&
          existing.quote.exact === anchor.quote.exact,
        )
        const nextAnchors = duplicate
          ? active.anchors.map(item => toAnchorInput(item))
          : [...active.anchors.map(item => toAnchorInput(item)), anchor]
        const saved = await saveCardMutation(cardToUpsertInput(active, { anchors: nextAnchors }))
        pinLayer.upsertExternal(saved, { pulse: true })
        return saved
      },
      foldSelection: handleFoldSelection,
      removeCard: deleteCardMutation,
      focusOrPromoteCard: card => {
        pinLayer.promoteOrFocus(card)
        if (isWorkbenchOpen()) workbench.focusCard(card.id)
      },
      attachSelection: (anchor, note) => setContext(selectionContext(anchor, note)),
      askSelection: async (anchor, note) => {
        const { markdownText } = await call('build_context', selectionContext(anchor, note))
        signal.throwIfAborted()
        await sendQuestion(`请帮我解读这段引文。\n\n${markdownText}`)
      },
      copyUnlocated: (anchor, note) => copyText([
        '原文（未定位）', anchor.quote.exact, '《' + title + '》 · ' + anchor.chapterHref,
        '我的感想', note,
      ].join('\n\n')),
      copySelection: async (anchor, note) => {
        if (search) {
          const text = await discussionText(book, [anchor], note, citation)
          signal.throwIfAborted()
          return copyText(text)
        }
        const caption = [title, book.authors, chapter.title].filter(Boolean).join(' · ')
        const span = anchor.endBlockId && anchor.endBlockId !== anchor.startBlockId
          ? `${anchor.startBlockId}-${anchor.endBlockId}`
          : anchor.startBlockId
        const excerpt = [anchor.quote.exact, '-- ' + caption + ' · ' + span]
        if (note?.trim()) excerpt.push('我的感想\n' + note)
        return copyText(excerpt.join('\n\n'))
      },
      onError: reportError,
    }, signal)

    if (rendered.cardsTruncated) {
      const truncatedLoad = loadTruncatedChapterCards(rendered, signal).catch(error => {
        if (!signal.aborted) reportError(error)
      })
      loadingCards = Promise.all([loadingCards, truncatedLoad]).then(() => {})
    }

    if (!pageMode) applyFolds()
    syncWorkspaceLayout()
    renderReadingBar()
    renderDogEars()
    if (findOpen && findQuery.trim()) runInPageFind(false)

    target = relocateJump(target)
    const hasBlock = target.blockId && (fallbackScrollTop === undefined || blockAt(contentRoot, target.blockId))
    pendingRestore = hasBlock || target.fragment ? target : undefined
    scheduleRestore(target, fallbackScrollTop)
    if (target.landed && target.blockId) {
      const node = blockAt(contentRoot, target.blockId)
      if (node) {
        node.dataset.srLanded = '1'
        const clearMark = () => { delete node.dataset.srLanded }
        const timer = window.setTimeout(clearMark, 2000)
        signal.addEventListener('abort', () => {
          window.clearTimeout(timer)
          clearMark()
        }, { once: true })
      }
    }
    hydrate()
    clearTimeout(progressTimer)
    const isRestoringSaved = isRestoringSavedProgress(initialRender, opening.progress, chapter.chapterHref, target)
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
      const anchor = anchorAt(activeContentRoot(), target.fragment)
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
    target = relocateJump(target)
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
    if (isPdfPageMode()) return chapterFragment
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
    if (tab === 'search') clearPassage()
    closeDrawer = openDrawer(view, {
      book,
      search,
      copyCard,
      toc: toc ?? [],
      chapter,
      fragment: activeFragment(),
      cardsCount,
      jump: target => void go(target),
      removeCard: deleteCardMutation,
      pinCard: card => pinLayer.promoteOrFocus(card),
      copy: copyFeedback,
      attach: canAttach() ? attachMarkdown : undefined,
      onClose: () => { closeDrawer = undefined },
    }, tab, query)
  }

  function dismissPreview(returnFocus = false) {
    if (returnFocus && previewDock.contains(document.activeElement)) previewLink?.focus({ preventScroll: true })
    releasePreview?.()
    releasePreview = undefined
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
        <div class="preview-body" tabindex="0"></div><ui-toolbar class="preview-actions" aria-label="预览操作">
        <button type="button" class="icon-btn is-subtle" data-preview-pin title="将预览钉到顶层卡片层">${icon('pin', 12)}钉住</button>
        <button type="button" class="icon-btn is-subtle" data-preview-jump>跳到原处</button>
        ${canAttach() ? '<button type="button" class="icon-btn" data-preview-attach>附到对话</button>' : ''}
        <button type="button" class="icon-btn" data-preview-copy>复制</button></ui-toolbar>`
      const body = card.querySelector('.preview-body')!
      for (const part of text.split('\n\n')) {
        const p = document.createElement('p')
        p.textContent = part
        body.append(p)
      }
      card.querySelector<HTMLButtonElement>('[data-close]')!.onclick = () => dismissPreview(true)
      card.querySelector<HTMLButtonElement>('[data-preview-jump]')!.onclick = () => void go({ ...target, blockId })
      const pinBtn = card.querySelector<HTMLButtonElement>('[data-preview-pin]')!
      pinBtn.onclick = () => {
        pinBtn.disabled = true
        const pin = pinLayer.nextPinGeometry({
          pinned: true,
          minimized: false,
          globalPin: false,
          xRatio: 0.52,
          yRatio: 0.14,
          width: 292,
          height: 210,
        })
        const anchors: FlowCardAnchorInput[] = blockId
          ? [{
              docId: book.docId,
              chapterHref: href,
              kind: 'flow',
              startBlockId: blockId,
              endBlockId: blockId,
              quote: { exact: Array.from(text).slice(0, 240).join('') },
              pageIndex: 0,
            }]
          : []
        void saveCardMutation({
          docId: book.docId,
          role: 'footnote-pin',
          color: 'sky',
          title: `${kind} · ${label}`,
          bodyMarkdown: text,
          anchors,
          pin,
        }).then(saved => {
          dismissPreview()
          pinLayer.upsertExternal(saved, { focusEditor: true, pulse: true })
        }, error => {
          pinBtn.disabled = false
          reportError(error)
        })
      }
      const attach = card.querySelector<HTMLButtonElement>('[data-preview-attach]')
      if (attach) attach.onclick = () => {
        void setContext({ docId: book.docId, chapterHref: href, mode: 'selection', blockId, quote: text }).catch(reportError)
      }
      const copy = card.querySelector<HTMLButtonElement>('[data-preview-copy]')!
      copy.onclick = () => void copyFeedback(text, copy).catch(reportError)
      wrapToolbarButtons(card.querySelector('ui-toolbar')!)
      previewDock.append(card)
      releasePreview = bindLayer(card, {
        contains: node => link.contains(node),
        onDismiss: reason => dismissPreview(reason === 'escape-key'),
      })
      if (link === document.activeElement) card.querySelector<HTMLElement>('.preview-body')?.focus({ preventScroll: true })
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
      await Promise.all([flush(), flushReaderState(), pinLayer.flush(), workbench.flush(), mutations])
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
      readerState = refreshed.readerState ?? readerState
      readerState.groups = orderCardGroups(readerState.groups ?? [])
      workbench.setGroups(readerState.groups)
      cardsCount = refreshed.cardsCount ?? refreshed.highlightsCount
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
    releaseType?.()
    releaseType = undefined
    if (!dock.hidden) {
      typography()
      releaseType = bindLayer(dock, {
        contains: node => typo.contains(node),
        onDismiss: reason => {
          if (!dock.hidden) openTypo()
          if (reason === 'escape-key') typo.focus({ preventScroll: true })
        },
      })
      dock.querySelector<HTMLElement>('.seg-btn.is-active')?.focus({ preventScroll: true })
    }
  }
  typo.setAttribute('aria-expanded', 'false')
  typo.onclick = openTypo
  dock.onclick = event => {
    const key = event.target instanceof Element ? event.target.closest<HTMLButtonElement>('[data-pref]')?.dataset.pref : undefined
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

  readingBar.onclick = event => {
    const btn = event.target instanceof Element ? event.target.closest<HTMLButtonElement>('button') : null
    if (!btn || btn.disabled) return

    if (btn.dataset.pdfMode === 'page' || btn.dataset.pdfMode === 'flow') {
      const targetMode = btn.dataset.pdfMode
      if (effectivePDFMode(readerState.pdfMode) === targetMode) return
      const snap = snapshot()
      const snapEl = snap.blockId ? blockAt(activeContentRoot(), snap.blockId) : undefined
      const snapText = snapEl ? blockText(snapEl).text.replace(/\s+/g, ' ').trim() : ''
      const quote = snapText ? { exact: snapText.slice(0, 120) } : undefined
      readerState.pdfMode = targetMode
      pdfCropMode = false
      scheduleReaderStateSave()
      render({ blockId: snap.blockId, offsetRatio: snap.offsetRatio, quote, landed: true })
      return
    }
    if (btn.hasAttribute('data-crop-toggle')) {
      pdfCropMode = !pdfCropMode
      pdfStage?.setCropMode(pdfCropMode)
      renderReadingBar()
      return
    }
    if (btn.hasAttribute('data-squeeze-toggle')) {
      readerState.highlightSqueeze = !readerState.highlightSqueeze
      tempExpandedSqueezeBlocks.clear()
      applyFolds()
      renderReadingBar()
      scheduleReaderStateSave()
      return
    }
    if (btn.dataset.ctxWin !== undefined) {
      const nextWin = clampContextWin(Number(btn.dataset.ctxWin))
      if (readerState.contextWindow === nextWin && readerState.highlightSqueeze) return
      readerState.contextWindow = nextWin
      if (!readerState.highlightSqueeze) readerState.highlightSqueeze = true
      tempExpandedSqueezeBlocks.clear()
      applyFolds()
      renderReadingBar()
      scheduleReaderStateSave()
      return
    }
    if (btn.hasAttribute('data-unfold-chapter')) {
      readerState.folds = readerState.folds.filter(fold => fold.chapterHref !== chapter.chapterHref)
      applyFolds()
      renderReadingBar()
      scheduleReaderStateSave()
      return
    }
    if (btn.hasAttribute('data-cancel-fold')) {
      pendingFoldStart = undefined
      applyFolds()
      renderReadingBar()
      return
    }
    if (btn.hasAttribute('data-new-synthesis')) {
      btn.disabled = true
      const pin = pinLayer.nextPinGeometry({
        pinned: true,
        minimized: false,
        globalPin: false,
        xRatio: 0.54,
        yRatio: 0.10,
        width: 300,
        height: 230,
      })
      void saveCardMutation({
        docId: book.docId,
        role: 'synthesis',
        color: 'amber',
        title: '',
        bodyMarkdown: '',
        anchors: [],
        pin,
      }).then(created => {
        pinLayer.upsertExternal(created, { focusEditor: true, pulse: true })
      }, reportError).finally(() => {
        btn.disabled = false
      })
      return
    }
    if (btn.hasAttribute('data-workbench-toggle')) {
      workbenchPref = isWorkbenchOpen() ? 'closed' : 'open'
      syncWorkspaceLayout()
      renderReadingBar()
      return
    }
    if (btn.hasAttribute('data-find-toggle')) {
      toggleFindBar()
    }
  }

  findInput.addEventListener('input', () => {
    findQuery = findInput.value
    runInPageFind(true)
  })
  findInput.addEventListener('keydown', event => {
    if (event.key === 'Enter' && !event.isComposing) {
      event.preventDefault()
      stepFind(event.shiftKey ? -1 : 1)
    } else if (event.key === 'Escape') {
      event.preventDefault()
      toggleFindBar(false)
    }
  })
  findBar.onclick = event => {
    const btn = event.target instanceof Element ? event.target.closest<HTMLButtonElement>('button') : null
    if (!btn) return
    if (btn.hasAttribute('data-find-prev')) stepFind(-1)
    if (btn.hasAttribute('data-find-next')) stepFind(1)
    if (btn.hasAttribute('data-find-close')) toggleFindBar(false)
  }

  dogEarBar.onclick = event => {
    const clearBtn = event.target instanceof Element ? event.target.closest<HTMLButtonElement>('[data-dog-ear-clear]') : null
    if (clearBtn?.dataset.dogEarClear) {
      const slot = Number(clearBtn.dataset.dogEarClear)
      readerState.dogEars = removeDogEar(readerState.dogEars, slot)
      renderDogEars()
      scheduleReaderStateSave()
      return
    }
    const slotBtn = event.target instanceof Element ? event.target.closest<HTMLButtonElement>('[data-dog-ear]') : null
    if (!slotBtn?.dataset.dogEar) return
    const slot = Number(slotBtn.dataset.dogEar)
    const existing = getDogEar(readerState.dogEars, slot)
    if (existing && event.shiftKey) {
      readerState.dogEars = removeDogEar(readerState.dogEars, slot)
      renderDogEars()
      scheduleReaderStateSave()
      return
    }
    if (!existing) {
      const snap = snapshot()
      const label = `${chapter.title} · ${snap.blockId || '开头'}`
      readerState.dogEars = upsertDogEar(readerState.dogEars, {
        slot,
        label,
        chapterHref: snap.chapterHref,
        blockId: snap.blockId,
        offsetRatio: snap.offsetRatio,
        folds: readerState.folds.map(fold => ({ ...fold })),
      })
      renderDogEars()
      scheduleReaderStateSave()
      return
    }
    readerState.folds = (existing.folds ?? []).map(fold => ({ ...fold }))
    scheduleReaderStateSave()
    if (existing.chapterHref === chapter.chapterHref) {
      applyFolds()
      renderReadingBar()
    }
    void go({
      href: existing.chapterHref,
      blockId: existing.blockId,
      offsetRatio: existing.offsetRatio,
      pulse: true,
    })
  }

  dogEarBar.ondblclick = event => {
    const slotBtn = event.target instanceof Element ? event.target.closest<HTMLButtonElement>('[data-dog-ear]') : null
    if (!slotBtn?.dataset.dogEar) return
    const slot = Number(slotBtn.dataset.dogEar)
    if (!getDogEar(readerState.dogEars, slot)) return
    readerState.dogEars = removeDogEar(readerState.dogEars, slot)
    renderDogEars()
    scheduleReaderStateSave()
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
    const targetEl = event.target instanceof Element ? event.target : null
    if (!targetEl) return
    if (targetEl.closest('.fold-bar, .card-beacon-rail, .note-card')) return
    const a = targetEl.closest<HTMLAnchorElement>('a[href]')
    const href = a?.getAttribute('href')
    if (a) {
      event.preventDefault()
      if (a.dataset.srHref && (a.dataset.srNoteref === '1' || a.dataset.srFragment)) {
        void showPreview(a, a.dataset.srHref, a.dataset.srFragment)
      } else {
        dismissPreview()
        if (a.dataset.srHref) void go({ href: a.dataset.srHref })
        else if (resolveReference && href?.startsWith(referencePrefix)) resolveReference(href)
        else if (href && /^https?:\/\//i.test(href)) void openLink(href).catch(reportError)
      }
      return
    }
    if (pendingFoldStart?.chapterHref === chapter.chapterHref && getSelection()?.isCollapsed) {
      const clickedBlock = targetEl.closest<HTMLElement>('[data-block-id]')
      const clickedId = clickedBlock?.dataset.blockId
      if (clickedId && clickedId !== pendingFoldStart.blockId) {
        event.preventDefault()
        handleFoldSelection([clickedId])
      }
    }
  }
  prose.onclick = followLink
  prose.onauxclick = event => { if (event.button === 1) followLink(event) }

  document.addEventListener('keydown', event => {
    if (event.defaultPrevented || event.isComposing || document.querySelector('dialog[open]')) return
    if ((event.metaKey || event.ctrlKey) && event.key.toLowerCase() === 'f') {
      event.preventDefault()
      toggleFindBar(true)
      return
    }
    if (event.key === 'Escape') {
      if (releasePreview || releaseType || view.querySelector('.sel-toolbar')) return
      if (pdfStage?.cancelActiveInteraction()) {
        return
      }
      if (previewLink) {
        dismissPreview(true)
      } else if (pendingFoldStart) {
        pendingFoldStart = undefined
        applyFolds()
        renderReadingBar()
      } else if (findOpen) {
        toggleFindBar(false)
      }
    }
  }, { signal: lifetime })

  viewport.addEventListener('scroll', () => {
    const progress = snapshot()
    paintProgress(progress)
    if (restoringProgrammatically) return
    clearTimeout(progressTimer)
    progressTimer = window.setTimeout(() => void flush(), 400)
  }, { passive: true, signal: lifetime })

  if (typeof ResizeObserver !== 'undefined') {
    const paneObserver = new ResizeObserver(entries => {
      if (lifetime.aborted) return
      const width = entries[0]?.contentRect.width ?? paneRoot.getBoundingClientRect().width
      const nextWide = width >= 860
      if (nextWide !== isWideContainer) {
        isWideContainer = nextWide
        syncWorkspaceLayout()
        renderReadingBar()
      } else syncSplitter()
    })
    paneObserver.observe(paneRoot)
    lifetime.addEventListener('abort', () => paneObserver.disconnect(), { once: true })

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
  document.addEventListener('visibilitychange', () => {
    if (document.hidden) {
      void flush()
      void flushReaderState()
      void pinLayer.flush()
      void workbench.flush()
    }
  }, { signal: lifetime })
  window.addEventListener('pagehide', () => {
    void flush()
    void flushReaderState()
    void pinLayer.flush()
    void workbench.flush()
  }, { signal: lifetime })
  lifetime.addEventListener('abort', () => {
    releaseType?.()
    releasePreview?.()
    abortNavigation()
    chapterLifetime?.abort()
    passage.clear()
    clearFindHighlights()
    clearTimeout(progressTimer)
    window.clearTimeout(readerStateTimer)
  }, { once: true })

  function currentBoard() {
    return {
      docId: book.docId, groups: readerState.groups,
      cards: Array.from(allBookCardsById.values()).filter(c => c.docId === book.docId),
    }
  }

  function readWorkspace(offset = 0) {
    const { cards, groups } = currentBoard()
    return {
      href: chapter.chapterHref, drawer: view.querySelector<HTMLElementTagNameMap['ui-tabs']>('ui-tabs.drawer-sheet')?.value ?? 'closed',
      shownQuery: view.querySelector<HTMLInputElement>('[aria-label="搜索正文"]')?.value,
      pdf: hasPDFPage() ? { mode: effectivePDFMode(readerState.pdfMode), zoom: isPdfPageMode() ? pdfZoom : undefined } : undefined,
      workbench: { ...workbench.readFilter(), open: isWorkbenchOpen(),
        size: isWorkbenchOpen() ? Number(workbenchSplitter.getAttribute('aria-valuenow')) : undefined },
      cards: orderWorkbenchCards(cards).slice(offset, offset + 24).map(({ id, title, groupId, role, color, sortOrder, sourceOrigin, pin }) =>
        ({ id, title: title?.slice(0, 80), groupId, role, color, sortOrder, sourceOrigin, pinned: pin.pinned })),
      groups: groups.slice(offset, offset + 24).map(group => ({ ...group, title: group.title.slice(0, 80) })),
      nextOffset: Math.max(cards.length, groups.length) > offset + 24 ? offset + 24 : undefined,
    }
  }

  function ensureReader() {
    lifetime.throwIfAborted()
    if (view.getAttribute('aria-busy') === 'true' || refreshButton?.disabled || document.hidden) {
      throw new Error('阅读面板正在切换或不可见')
    }
    if (!fullBookCardsLoaded) throw new Error('卡片尚未完整载入')
  }

  async function execute(cmd: WorkspaceCommand, history: History) {
    await loadingCards
    ensureReader()
    if (cmd.action === 'snapshot') return readWorkspace(cmd.offset)
    if (cmd.action === 'drawer' || cmd.action === 'search') {
      const tab = cmd.action === 'search' ? 'search' : cmd.tab
      if (tab === 'closed') closeDrawer?.()
      else {
        if (!closeDrawer) drawer('toc')
        await selectControl('阅读导航', tab)
        if (cmd.action === 'search') {
          const field = view.querySelector<HTMLInputElement>('[aria-label="搜索正文"]')
          if (!field) throw new Error('未能打开搜索')
          field.value = cmd.query
          field.dispatchEvent(new Event('input', { bubbles: true }))
        }
      }
      const result = readWorkspace()
      if (result.drawer !== tab) throw new Error('抽屉状态未确认')
      return result
    }
    closeDrawer?.()
    if (cmd.action === 'workbench') {
      workbenchPref = cmd.open ? 'open' : 'closed'
      syncWorkspaceLayout()
      if (cmd.size && cmd.open) syncSplitter.setSize(cmd.size)
      if (cmd.role || cmd.color) workbench.setFilter(cmd.role ?? workbench.readFilter().role, cmd.color ?? 'all')
      renderReadingBar()
    } else if (cmd.action === 'navigate') {
      await go({ href: cmd.href, blockId: cmd.blockId, pulse: true })
      if (chapter.chapterHref !== cmd.href || (cmd.blockId && !blockAt(activeContentRoot(), cmd.blockId))) {
        throw new Error('目标章节或段落未定位')
      }
    } else if (cmd.action === 'pdf') {
      if (!hasPDFPage() || (cmd.zoom && cmd.mode !== 'page')) throw new Error('当前视图不支持该 PDF 操作')
      if (effectivePDFMode(readerState.pdfMode) !== cmd.mode) {
        await selectControl('PDF 视图模式', cmd.mode === 'page' ? '0' : '1')
      }
      if (cmd.zoom && cmd.zoom !== pdfZoom) await selectControl('PDF 页面缩放', String(pdfZoomLevels.indexOf(cmd.zoom)))
      if (effectivePDFMode(readerState.pdfMode) !== cmd.mode || (cmd.zoom && cmd.zoom !== pdfZoom)) {
        throw new Error('PDF 视图未确认')
      }
      await flushReaderState()
    } else {
      const focus = document.activeElement
      view.inert = true
      try {
        await workbench.flushStrict()
        await pinLayer.flushStrict()
        await flushReaderState()
        const saved = await mutate(async () => {
          ensureReader()
          return history.execute(currentBoard(), cmd, async batch => {
            if (cmd.action === 'dissolve') {
              await confirmRemoval(readerState.groups.find(group => group.id === cmd.groupId)!.title, lifetime, true)
            }
            for (const change of batch.changes) {
              if (change.after || !change.before) continue
              const { title, bodyMarkdown, anchors, id } = change.before
              const anchor = anchors[0]
              const where = anchor?.pageLabel ? '第 ' + anchor.pageLabel + ' 页' : anchor?.chapterHref
              const label = title || bodyMarkdown || anchor?.quote.exact || '未命名卡片'
              await confirmRemoval([label.slice(0, 120), where, '#' + id.slice(-8)].filter(Boolean).join(' · '), lifetime)
            }
            ensureReader()
            const result = await call('workspace_batch', batch)
            if (batch.afterGroups) {
              readerState.groups = orderCardGroups(batch.afterGroups)
              workbench.refreshGroups(readerState.groups)
            }
            for (const card of result.cards) {
              applyCardUpdateLocally(card)
              pinLayer.upsertExternal(card)
            }
            for (const id of result.deleted) {
              deletedCardIds.add(id)
              removeCardLocally(id)
            }
            refreshAllCardSurfaces()
            return result
          })
        })
        return { ...readWorkspace(), changed: saved.cards.map(c => c.id), deleted: saved.deleted }
      } finally {
        if (!lifetime.aborted && view.getAttribute('aria-busy') !== 'true') {
          view.inert = false
          if (focus instanceof HTMLElement && focus.isConnected) focus.focus({ preventScroll: true })
        }
      }
    }
    ensureReader()
    return readWorkspace()
  }

  render(initialJump)
  return {
    docId: book.docId, execute, drawer,
    async finish() {
      abortNavigation()
      await Promise.all([flush(), flushReaderState(), pinLayer.flush(), workbench.flush(), mutations, contextWrites])
      if (contextLabel) await setContext().catch(reportError)
    },
    resume: hydrate,
    current: snapshot,
  }
}
