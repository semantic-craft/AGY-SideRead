import { bookTitle, colors, escapeHTML as html, flattenTOC, isColor, safeColor, safeRoleLabel } from './state.ts'
import type {
  Book, CardAnchor, Color, FlowCardAnchorInput, Jump, ReadingCard, SavedHighlight, TextQuote, TOCNode,
} from './state.ts'
import { icon } from './icons.ts'

export type BlockSlice = { blockId: string; text: string }
export type BlockCharSpan = { blockId: string; start: number; end: number }

export function formatHighlightsMarkdown(book: Book, toc: TOCNode[], highlights: SavedHighlight[]): string {
  const lines = [`# 《${bookTitle(book)}》高亮与笔记（${highlights.length} 条）`, '']
  if (book.authors) lines.push(`- 作者：${book.authors}`)
  if (book.kind === 'epub' || (book.kind === 'pdf' && book.docId.startsWith('zotero:'))) {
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

const roleLabels: Record<ReadingCard['role'], string> = {
  highlight: '高亮',
  excerpt: '摘录',
  synthesis: '写作综合',
  'footnote-pin': '脚注钉住',
}

export function formatCardsMarkdown(book: Book, toc: TOCNode[], cards: readonly ReadingCard[]): string {
  const lines = [`# 《${bookTitle(book)}》标注与卡片（${cards.length} 张）`, '']
  if (book.authors) lines.push(`- 作者：${book.authors}`)
  if (book.docId.startsWith('zotero:')) {
    const key = book.parentItemKey || book.attachmentKey
    if (key) lines.push(`- Zotero itemKey: \`${key}\``)
  } else if (book.filePath) {
    const ticks = '`'.repeat(1 + Math.max(0, ...(book.filePath.match(/`+/g) ?? []).map(run => run.length)))
    const path = ticks.length > 1 ? ` ${book.filePath} ` : book.filePath
    lines.push(`- 文件：${ticks}${path}${ticks}`)
  }

  const chapterTitles = new Map<string, string>()
  for (const node of flattenTOC(toc)) {
    if (!chapterTitles.has(node.href)) chapterTitles.set(node.href, node.title)
  }

  for (const card of cards) {
    const origin = card.sourceOrigin === 'zotero-readonly' ? ' · Zotero' : ''
    const heading = card.title?.trim() ? ` ${card.title.trim()}` : ''
    lines.push('', `- **[${safeRoleLabel(card.role, roleLabels)}${origin}]**${heading}`)
    for (const anchor of card.anchors) {
      const ch = chapterTitles.get(anchor.chapterHref) ?? anchor.chapterHref
      const locParts = [anchor.pageLabel ? `p.${anchor.pageLabel}` : ch]
      if (anchor.startBlockId) {
        locParts.push(anchor.endBlockId && anchor.endBlockId !== anchor.startBlockId
          ? `\`${anchor.startBlockId}\`-\`${anchor.endBlockId}\``
          : `\`${anchor.startBlockId}\``)
      }
      lines.push(`  - 来源：${locParts.join(' · ')}`)
      if (anchor.quote.exact.trim()) {
        for (const qLine of anchor.quote.exact.split(/\r\n?|\n/)) {
          lines.push(`    > ${qLine}`)
        }
      }
    }
    if (card.bodyMarkdown?.trim()) {
      lines.push(`  - 笔记：${card.bodyMarkdown.trim().replace(/\r\n?|\n/g, '\n    ')}`)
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

export function buildCrossBlockQuote(
  blocks: readonly BlockSlice[],
  startOffsetInFirst: number,
  endOffsetInLast: number,
): TextQuote {
  if (blocks.length === 0) return { exact: '' }
  if (blocks.length === 1) {
    return textQuote(blocks[0].text, startOffsetInFirst, endOffsetInLast)
  }
  const first = blocks[0]
  const last = blocks[blocks.length - 1]
  const middle = blocks.slice(1, -1).map(block => block.text)
  const exact = [
    first.text.slice(startOffsetInFirst),
    ...middle,
    last.text.slice(0, endOffsetInLast),
  ].join('\n\n')
  return {
    exact,
    prefix: Array.from(first.text.slice(0, startOffsetInFirst)).slice(-32).join(''),
    suffix: Array.from(last.text.slice(endOffsetInLast)).slice(0, 32).join(''),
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

export function resolveFlowQuoteSpan(
  blocks: readonly BlockSlice[],
  startBlockId: string,
  endBlockId: string | undefined,
  quote: TextQuote,
): BlockCharSpan[] | undefined {
  if (!quote.exact) return undefined
  const resolvedEndId = endBlockId || startBlockId
  const startIdx = blocks.findIndex(block => block.blockId === startBlockId)
  const endIdx = blocks.findIndex(block => block.blockId === resolvedEndId)
  if (startIdx >= 0 && endIdx >= 0) {
    const span = blocks.slice(Math.min(startIdx, endIdx), Math.max(startIdx, endIdx) + 1)
    const original = matchSpan(span, quote)
    if (original) return original
  }
  return matchSpan(blocks, quote, startIdx)
}

function matchSpan(span: readonly BlockSlice[], quote: TextQuote, near?: number): BlockCharSpan[] | undefined {
  for (const separator of ['\n\n', '\n', ' ']) {
    const joined = span.map(block => block.text).join(separator)
    let matchStart = findQuote(joined, quote)
    if (matchStart < 0 && near !== undefined && !quote.prefix && !quote.suffix) {
      // Break ties by starting block, keeping the first match at equal distance.
      let pos = joined.indexOf(quote.exact), offset = 0, distance = Infinity
      for (let i = 0; pos >= 0 && i < span.length; i++) {
        offset += span[i].text.length + separator.length
        if (pos >= offset) continue
        if (Math.abs(i - near) >= distance) break
        matchStart = pos
        distance = Math.abs(i - near)
        if (i >= near) break
        pos = joined.indexOf(quote.exact, offset)
      }
    }
    if (matchStart < 0) continue
    const matchEnd = matchStart + quote.exact.length
    const result: BlockCharSpan[] = []
    let cursor = 0
    for (const block of span) {
      const segStart = Math.max(0, matchStart - cursor)
      const segEnd = Math.min(block.text.length, matchEnd - cursor)
      if (segEnd > segStart) {
        result.push({ blockId: block.blockId, start: segStart, end: segEnd })
      }
      cursor += block.text.length + separator.length
    }
    if (result.length > 0) return result
  }

  if (near === undefined && span.length > 1 && quote.exact.includes('\n\n')) {
    const parts = quote.exact.split('\n\n')
    const firstPart = parts[0]
    const lastPart = parts[parts.length - 1]
    const firstBlock = span[0]
    const lastBlock = span[span.length - 1]
    if (firstPart && lastPart && firstBlock.text.endsWith(firstPart) && lastBlock.text.startsWith(lastPart)) {
      const middleTexts = new Set(parts.slice(1, -1))
      const result: BlockCharSpan[] = [
        { blockId: firstBlock.blockId, start: firstBlock.text.length - firstPart.length, end: firstBlock.text.length },
      ]
      for (const mid of span.slice(1, -1)) {
        if (mid.text && middleTexts.has(mid.text)) {
          result.push({ blockId: mid.blockId, start: 0, end: mid.text.length })
        }
      }
      result.push({ blockId: lastBlock.blockId, start: 0, end: lastPart.length })
      return result
    }
  }
  return undefined
}

export function anchorJump(anchor: CardAnchor): Jump {
  const target = { href: anchor.chapterHref, blockId: anchor.startBlockId, pulse: true }
  return anchor.kind === 'flow' ? { ...target, quote: anchor.quote, endBlockId: anchor.endBlockId } : target
}

export function resolveQuoteJump(blocks: readonly BlockSlice[], target: Jump): Jump {
  if (!target.quote?.exact) return target
  const span = resolveFlowQuoteSpan(blocks, target.blockId ?? '', target.endBlockId, target.quote)
  if (span) return { ...target, blockId: span[0].blockId }
  const needle = target.quote.exact.replace(/\s+/g, ' ').trim()
  if (!needle) return target
  const near = Math.max(0, blocks.findIndex(block => block.blockId === target.blockId))
  if (blocks[near]?.text.replace(/\s+/g, ' ').includes(needle)) {
    return { ...target, blockId: blocks[near].blockId }
  }
  let bestId: string | undefined
  let bestDist = Infinity
  for (let i = 0; i < blocks.length; i++) {
    if (blocks[i].text.replace(/\s+/g, ' ').includes(needle)) {
      const dist = Math.abs(i - near)
      if (dist < bestDist) {
        bestDist = dist
        bestId = blocks[i].blockId
      }
    }
  }
  return bestId ? { ...target, blockId: bestId } : target
}

export function blockText(block: HTMLElement) {
  const walker = document.createTreeWalker(block, NodeFilter.SHOW_TEXT)
  const nodes: Text[] = []
  let text = ''
  for (let node = walker.nextNode(); node; node = walker.nextNode()) {
    if (!(node instanceof Text) || !node.length) continue
    if (node.parentElement?.closest('.note-card, .card-beacon, .card-beacon-rail, .fold-bar')) continue
    nodes.push(node)
    text += node.data
  }
  return { nodes, text }
}

export function rangeInBlock(block: HTMLElement, start: number, end: number): Range | undefined {
  if (end <= start) return undefined
  const { nodes } = blockText(block)
  let offset = 0
  let range: Range | undefined
  for (const node of nodes) {
    const next = offset + node.length
    if (!range && start < next) {
      range = new Range()
      range.setStart(node, Math.max(0, start - offset))
    }
    if (range && end <= next) {
      range.setEnd(node, Math.max(0, end - offset))
      return range
    }
    offset = next
  }
  return undefined
}

function selectedSpanInBlock(block: HTMLElement, range: Range): { start: number; end: number; text: string } | undefined {
  if (!range.intersectsNode(block)) return undefined
  const { nodes, text } = blockText(block)
  if (!nodes.length) return undefined
  let offset = 0
  let selStart: number | undefined
  let selEnd = 0
  for (const node of nodes) {
    const nodeLen = node.length
    const cmpStart0 = range.comparePoint(node, 0)
    const cmpEndLen = range.comparePoint(node, nodeLen)
    if (cmpEndLen < 0 || cmpStart0 > 0) {
      offset += nodeLen
      continue
    }
    const localStart = node === range.startContainer ? range.startOffset : 0
    const localEnd = node === range.endContainer ? range.endOffset : nodeLen
    if (localEnd > localStart) {
      if (selStart === undefined) selStart = offset + localStart
      selEnd = offset + localEnd
    }
    offset += nodeLen
  }
  if (selStart === undefined || selEnd <= selStart) return undefined
  return { start: selStart, end: selEnd, text }
}

export function blockAt(prose: HTMLElement, id: string) {
  return prose.querySelector<HTMLElement>(`[data-block-id="${CSS.escape(id)}"]`)
}

const colorLabels: Record<Color, string> = { amber: '琥珀', sage: '浅绿', sky: '天蓝', rose: '玫瑰' }
export const swatches = (current?: Color) => colors.map(color =>
  `<button type="button" class="swatch-dot${color === current ? ' is-selected' : ''}" data-color="${color}" aria-label="${colorLabels[color]}" aria-pressed="${color === current}" style="background:var(--sr-dot-${color})"></button>`,
).join('')

export type SelectedAnchorDraft = {
  anchor: FlowCardAnchorInput
  spannedBlockIds: string[]
  matchedCard?: ReadingCard
}

export type NoteDraft = { anchor: FlowCardAnchorInput; text: string; color: Color; cardId?: string }

export type HighlightSurfaceActions = {
  drafts?: Map<string, NoteDraft>
  docId: string
  chapterHref: string
  pageIndex: number
  pageLabel?: string
  surfaceMode?: 'flow' | 'pdf-page'
  canAttach: boolean
  canMessage: boolean
  getActiveLinkTarget: () => ReadingCard | undefined
  getPendingFoldStart: () => string | undefined
  saveHighlightCard: (draft: SelectedAnchorDraft, color: Color, note?: string) => Promise<ReadingCard>
  updateCardColorOrNote: (card: ReadingCard, color: Color, note: string) => Promise<ReadingCard>
  pinExcerpt: (draft: SelectedAnchorDraft) => Promise<ReadingCard>
  linkToActiveCard: (anchor: FlowCardAnchorInput) => Promise<ReadingCard>
  foldSelection: (spannedBlockIds: string[]) => void
  removeCard: (id: string) => Promise<void>
  focusOrPromoteCard: (card: ReadingCard) => void
  attachSelection: (anchor: FlowCardAnchorInput, note?: string) => Promise<void>
  askSelection: (anchor: FlowCardAnchorInput, note?: string) => Promise<void>
  copySelection: (anchor: FlowCardAnchorInput, note?: string) => Promise<void>
  onError: (error: unknown) => void
}

function shouldShowBeacon(card: ReadingCard): boolean {
  return card.role !== 'highlight' ||
    Boolean(card.bodyMarkdown?.trim()) ||
    Boolean(card.title?.trim()) ||
    card.anchors.length > 1 ||
    card.sourceOrigin === 'zotero-readonly'
}

export function mountHighlights(
  prose: HTMLElement,
  viewport: HTMLElement,
  view: HTMLElement,
  initialCards: ReadingCard[],
  actions: HighlightSurfaceActions,
  signal: AbortSignal,
) {
  const locations = new Map<CardAnchor, CardAnchor>()
  let currentCards = initialCards
  let paintedRanges: { card: ReadingCard; anchor: CardAnchor; range: Range }[] = []
  let toolbar: HTMLElement | undefined
  let noteEl: HTMLElement | undefined
  let noteCardId: string | undefined
  let selectionTimer: number

  function clearToolbar() {
    toolbar?.remove()
    toolbar = undefined
  }

  function clearNote() {
    noteEl?.remove()
    noteEl = undefined
    noteCardId = undefined
  }

  function matchesSurface(card: ReadingCard, anchor: CardAnchor): boolean {
    return (anchor.docId || card.docId) === actions.docId && anchor.chapterHref === actions.chapterHref
  }

  function renderBeacons(beaconMap: Map<string, ReadingCard[]>) {
    for (const old of prose.querySelectorAll('.card-beacon-rail')) old.remove()
    for (const [blockId, cards] of beaconMap) {
      const block = blockAt(prose, blockId)
      if (!block || cards.length === 0) continue
      const rail = document.createElement('span')
      rail.className = 'card-beacon-rail'
      rail.contentEditable = 'false'
      const shown = cards.slice(0, 3)
      rail.innerHTML = shown.map(card => {
        const color = safeColor(card.color)
        const label = card.title?.trim() ||
          (card.anchors.length > 1 ? `${card.anchors.length} 处关联` : safeRoleLabel(card.role, roleLabels))
        const badgeText = card.anchors.length > 1 ? `${card.anchors.length}` : ''
        return `<button type="button" class="card-beacon is-${color}" data-beacon-card="${html(card.id)}" title="${html(label)}（点击查看卡片）" aria-label="打开卡片 ${html(label)}"><span class="card-beacon-dot" style="background:var(--sr-dot-${color})"></span>${badgeText ? `<span>${badgeText}</span>` : icon('pin', 10)}</button>`
      }).join('')
      rail.onclick = event => {
        const btn = event.target instanceof Element ? event.target.closest<HTMLButtonElement>('[data-beacon-card]') : null
        if (!btn) return
        event.preventDefault()
        event.stopPropagation()
        const targetCard = currentCards.find(item => item.id === btn.dataset.beaconCard)
        if (targetCard) actions.focusOrPromoteCard(targetCard)
      }
      block.append(rail)
    }
  }

  function draw(cards: ReadingCard[]) {
    locations.clear()
    currentCards = cards
    if (noteCardId && !currentCards.some(card => card.id === noteCardId)) clearNote()
    paintedRanges = []

    const blockEls = Array.from(prose.querySelectorAll<HTMLElement>('[data-block-id]'))
    const slices: BlockSlice[] = []
    const elById = new Map<string, HTMLElement>()
    for (const el of blockEls) {
      const id = el.dataset.blockId
      if (!id) continue
      elById.set(id, el)
      slices.push({ blockId: id, text: blockText(el).text })
    }

    const beaconMap = new Map<string, ReadingCard[]>()
    const addBeacon = (blockId: string, card: ReadingCard) => {
      if (!shouldShowBeacon(card)) return
      const existing = beaconMap.get(blockId) ?? []
      if (!existing.some(item => item.id === card.id)) {
        existing.push(card)
        beaconMap.set(blockId, existing)
      }
    }

    for (const card of currentCards) {
      for (const anchor of card.anchors) {
        if (!matchesSurface(card, anchor)) continue
        if (anchor.kind === 'flow') {
          const charSpans = resolveFlowQuoteSpan(slices, anchor.startBlockId, anchor.endBlockId, anchor.quote)
          if (charSpans?.length) {
            locations.set(anchor, { ...anchor, startBlockId: charSpans[0].blockId, endBlockId: charSpans.at(-1)!.blockId })
            addBeacon(charSpans[0].blockId, card)
            for (const seg of charSpans) {
              const blockEl = elById.get(seg.blockId)
              const domRange = blockEl && rangeInBlock(blockEl, seg.start, seg.end)
              if (domRange) paintedRanges.push({ card, anchor, range: domRange })
            }
          } else if (anchor.startBlockId && elById.has(anchor.startBlockId)) {
            addBeacon(anchor.startBlockId, card)
          }
        } else if (anchor.quote.exact.trim()) {
          let matchedBlockId: string | undefined
          for (const slice of slices) {
            const idx = findQuote(slice.text, anchor.quote)
            if (idx >= 0) {
              matchedBlockId = slice.blockId
              const blockEl = elById.get(slice.blockId)
              const domRange = blockEl && rangeInBlock(blockEl, idx, idx + anchor.quote.exact.length)
              if (domRange) paintedRanges.push({ card, anchor, range: domRange })
              break
            }
          }
          if (matchedBlockId) addBeacon(matchedBlockId, card)
          else if (slices[0]) addBeacon(slices[0].blockId, card)
        } else if (slices[0]) {
          addBeacon(slices[0].blockId, card)
        }
      }
    }

    if (actions.surfaceMode !== 'pdf-page') {
      renderBeacons(beaconMap)
    }

    if (typeof CSS !== 'undefined' && 'highlights' in CSS && typeof Highlight !== 'undefined') {
      for (const color of colors) {
        const set = new Highlight()
        for (const item of paintedRanges) {
          if (safeColor(item.card.color) === color) set.add(item.range)
        }
        CSS.highlights.set(`sr-hl-${color}`, set)
      }
    }
  }

  function showInlineNote(target: { card?: ReadingCard; draft?: SelectedAnchorDraft }, resumed?: NoteDraft) {
    clearToolbar()
    getSelection()?.removeAllRanges()
    const existingCard = target.card
    const saved = existingCard?.anchors.find(a => matchesSurface(existingCard, a))
    const primaryAnchor = saved ? locations.get(saved) ?? saved : target.draft?.anchor
    const blockId = primaryAnchor?.startBlockId
    if (!blockId) return
    const block = blockAt(prose, blockId)
    if (!block) return
    clearNote()

    let color: Color = resumed?.color ?? safeColor(existingCard?.color)
    const cardEl = document.createElement('div')
    cardEl.className = 'note-card'
    const endId = primaryAnchor?.endBlockId
    const spanLabel = endId && endId !== blockId ? `${blockId}-${endId}` : blockId
    cardEl.innerHTML = `<div class="note-card-head"><span>边注 · ${icon('note', 12)} <span data-note-block></span></span>
      <div class="swatches">${swatches(color)}
        <button type="button" class="tb-btn" data-promote-pin title="钉到顶层悬浮卡片">${icon('pin', 12)}钉住</button>
        <button type="button" class="tb-btn" data-close aria-label="关闭笔记">${icon('close', 13)}</button>
      </div></div>
      <textarea rows="2" class="note-body" aria-label="笔记内容" placeholder="写下笔记…"></textarea>
      <div class="note-actions"><div class="note-action-group">
        ${existingCard ? `<button type="button" class="tb-btn" data-remove>${icon('trash', 12)}删除</button>` : ''}
        ${actions.canMessage ? `<button type="button" class="tb-btn" data-ask>${icon('chat', 12)}直接提问</button>` : ''}
      </div><div class="note-action-group">
        ${actions.canAttach ? `<button type="button" class="tb-btn is-active" data-attach>${icon('clip', 12)}附到对话</button>` : ''}
        ${actions.drafts ? '<button type="button" class="tb-btn" data-copy-note title="复制原文、出处和感想">复制</button>' : ''}
        <button type="button" class="tb-btn is-primary" data-save>保存笔记</button>
      </div></div>`
    const text = cardEl.querySelector('textarea')!
    text.value = resumed?.text ?? existingCard?.bodyMarkdown ?? ''
    cardEl.querySelector('[data-note-block]')!.textContent = spanLabel
    const container = block.closest('.sr-table-wrap, pre') ?? block
    if (container.tagName === 'LI') container.append(cardEl)
    else container.after(cardEl)
    noteEl = cardEl
    noteCardId = existingCard?.id

    const buttons = [...cardEl.querySelectorAll('button')]
    let savedCard = existingCard

    async function run(task: () => Promise<unknown>, close = false) {
      for (const button of buttons) button.disabled = true
      try {
        await task()
        if (close && noteEl === cardEl) {
          actions.drafts?.delete(actions.chapterHref)
          clearNote()
        }
      } catch (error) {
        if (!signal.aborted) actions.onError(error)
      } finally {
        for (const button of buttons) button.disabled = false
      }
    }

    const persistCurrent = async () => {
      if (savedCard) {
        savedCard = await actions.updateCardColorOrNote(savedCard, color, text.value)
        noteCardId = savedCard.id
        return savedCard
      }
      if (!target.draft) throw new Error('缺少选区锚点')
      savedCard = await actions.saveHighlightCard(target.draft, color, text.value)
      noteCardId = savedCard.id
      return savedCard
    }

    const asFlowAnchor = (): FlowCardAnchorInput => {
      if (target.draft) return target.draft.anchor
      return {
        docId: actions.docId,
        chapterHref: actions.chapterHref,
        kind: 'flow',
        startBlockId: blockId,
        endBlockId: endId ?? blockId,
        quote: primaryAnchor?.quote ?? { exact: '' },
        pageIndex: actions.pageIndex,
        pageLabel: actions.pageLabel,
      }
    }

    if (actions.drafts) text.oninput = () => {
      actions.drafts!.set(actions.chapterHref, {
        anchor: asFlowAnchor(), text: text.value, color, cardId: savedCard?.id,
      })
    }
    cardEl.onclick = event => {
      const button = event.target instanceof Element ? event.target.closest('button') : null
      if (!button) return
      if (button.hasAttribute('data-close')) {
        actions.drafts?.delete(actions.chapterHref)
        clearNote()
      }
      if (button.hasAttribute('data-copy-note')) {
        void run(async () => {
          await actions.copySelection(asFlowAnchor(), text.value)
          button.textContent = '已复制'
          window.setTimeout(() => { button.textContent = '复制' }, 900)
        })
      }
      if (button.hasAttribute('data-save')) void run(persistCurrent, true)
      if (button.hasAttribute('data-promote-pin')) {
        void run(async () => {
          const card = await persistCurrent()
          actions.focusOrPromoteCard(card)
        }, true)
      }
      if (button.hasAttribute('data-remove') && savedCard) {
        const id = savedCard.id
        void run(() => actions.removeCard(id), true)
      }
      if (button.hasAttribute('data-attach')) {
        void run(() => actions.attachSelection(asFlowAnchor(), text.value))
      }
      if (button.hasAttribute('data-ask')) {
        void run(() => actions.askSelection(asFlowAnchor(), text.value))
      }
      if (isColor(button.dataset.color)) {
        const nextColor = button.dataset.color
        color = nextColor
        for (const swatch of cardEl.querySelectorAll('button[data-color]')) {
          swatch.classList.toggle('is-selected', swatch === button)
          swatch.setAttribute('aria-pressed', String(swatch === button))
        }
        if (savedCard) void run(() => persistCurrent())
      }
    }
    text.focus({ preventScroll: true })
    if (cardEl.getBoundingClientRect().bottom > viewport.getBoundingClientRect().bottom) {
      cardEl.scrollIntoView({ block: 'nearest' })
    }
  }

  function showSelection() {
    clearToolbar()
    const selection = getSelection()
    if (!selection?.rangeCount || selection.isCollapsed) return
    const range = selection.getRangeAt(0)
    const ancestorEl = range.commonAncestorContainer instanceof Element
      ? range.commonAncestorContainer
      : range.commonAncestorContainer.parentElement
    if (!ancestorEl || !prose.contains(ancestorEl) || ancestorEl.closest('.note-card, .fold-bar, .card-beacon-rail')) return

    const candidateBlocks = Array.from(prose.querySelectorAll<HTMLElement>('[data-block-id]'))
      .filter(el => !el.hidden && !(el.tagName === 'TABLE' && el.closest<HTMLElement>('.sr-table-wrap')?.hidden))

    const hitBlocks: { blockId: string; start: number; end: number; text: string }[] = []
    for (const block of candidateBlocks) {
      const id = block.dataset.blockId
      if (!id) continue
      const span = selectedSpanInBlock(block, range)
      if (span) hitBlocks.push({ blockId: id, ...span })
    }
    if (hitBlocks.length === 0) return

    const firstHit = hitBlocks[0]
    const lastHit = hitBlocks[hitBlocks.length - 1]
    const firstIdx = candidateBlocks.findIndex(el => el.dataset.blockId === firstHit.blockId)
    const lastIdx = candidateBlocks.findIndex(el => el.dataset.blockId === lastHit.blockId)
    if (firstIdx < 0 || lastIdx < 0) return
    const spannedEls = candidateBlocks.slice(firstIdx, lastIdx + 1)
    if (spannedEls.some(el => el.classList.contains('is-unmapped'))) return
    const spannedSlices: BlockSlice[] = spannedEls.map(el => ({
      blockId: el.dataset.blockId!,
      text: blockText(el).text,
    }))
    const quote = buildCrossBlockQuote(spannedSlices, firstHit.start, lastHit.end)
    if (!quote.exact.trim()) return

    const spannedBlockIds = spannedSlices.map(item => item.blockId)
    const startBlockId = spannedBlockIds[0]
    const endBlockId = spannedBlockIds[spannedBlockIds.length - 1]
    const anchor: FlowCardAnchorInput = {
      docId: actions.docId,
      chapterHref: actions.chapterHref,
      kind: 'flow',
      startBlockId,
      endBlockId,
      quote,
      pageIndex: actions.pageIndex,
      pageLabel: actions.pageLabel,
    }

    const matchedCard = currentCards.find(card =>
      card.sourceOrigin === 'local' &&
      card.anchors.length === 1 &&
      card.anchors[0].kind === 'flow' &&
      matchesSurface(card, card.anchors[0]) &&
      card.anchors[0].startBlockId === startBlockId &&
      (card.anchors[0].endBlockId ?? card.anchors[0].startBlockId) === endBlockId &&
      card.anchors[0].quote.exact === quote.exact,
    )

    const draft: SelectedAnchorDraft = { anchor, spannedBlockIds, matchedCard }
    const activeTarget = actions.getActiveLinkTarget()
    const pendingFold = actions.getPendingFoldStart()
    const foldLabel = spannedBlockIds.length >= 3
      ? `折叠 ${spannedBlockIds.length} 段`
      : pendingFold && pendingFold !== startBlockId
        ? '折叠至此'
        : '设为折叠起点'
    const linkTitle = activeTarget
      ? `将选区追加关联到卡片：${activeTarget.title?.trim() || safeRoleLabel(activeTarget.role, roleLabels)}`
      : '先在顶层钉住或选中一张可编辑卡片以追加关联'

    const isPdfPage = actions.surfaceMode === 'pdf-page'
    const menu = document.createElement('div')
    menu.className = 'sel-toolbar'
    menu.setAttribute('role', 'toolbar')
    menu.setAttribute('aria-label', '划词标注与主动阅读工具栏')
    menu.innerHTML = `<div class="swatches">${swatches(matchedCard ? safeColor(matchedCard.color) : undefined)}</div><span class="tb-sep"></span>
      <button type="button" class="tb-btn" data-pin-excerpt title="提取为顶层悬浮摘录卡">${icon('pin', 12)}Pin 提取</button>
      <button type="button" class="tb-btn${activeTarget ? ' is-active' : ''}" data-link-card title="${html(linkTitle)}"${activeTarget ? '' : ' disabled'}>${icon('link', 12)}+关联</button>
      ${isPdfPage ? '' : `<button type="button" class="tb-btn" data-fold-sel>${icon('fold', 12)}${html(foldLabel)}</button>`}
      <button type="button" class="tb-btn" data-note>${icon('note', 12)}笔记</button>
      ${actions.canAttach ? `<button type="button" class="tb-btn is-primary" data-attach>${icon('clip', 12)}附到对话</button>` : ''}
      <button type="button" class="tb-btn" data-copy>${icon('copy', 12)}复制</button>`
    menu.onmousedown = event => event.preventDefault()
    menu.onkeydown = event => { if (event.key === 'Escape') clearToolbar() }
    menu.onclick = event => {
      const button = event.target instanceof Element ? event.target.closest('button') : null
      if (!button || button.disabled) return
      if (button.hasAttribute('data-note') && !isPdfPage) {
        showInlineNote({ card: matchedCard, draft })
        return
      }
      if (button.hasAttribute('data-fold-sel')) {
        actions.foldSelection(spannedBlockIds)
        selection.removeAllRanges()
        clearToolbar()
        return
      }
      const color = button.dataset.color
      const task = isColor(color)
        ? () => actions.saveHighlightCard(draft, color)
        : button.hasAttribute('data-pin-excerpt') || (button.hasAttribute('data-note') && isPdfPage)
          ? () => actions.pinExcerpt(draft)
          : button.hasAttribute('data-link-card')
            ? () => actions.linkToActiveCard(anchor)
            : button.hasAttribute('data-attach')
              ? () => actions.attachSelection(anchor, matchedCard?.bodyMarkdown)
              : () => actions.copySelection(anchor, matchedCard?.bodyMarkdown)

      menu.querySelectorAll('button').forEach(control => { control.disabled = true })
      void task().then(() => {
        if (toolbar === menu) {
          selection.removeAllRanges()
          clearToolbar()
        }
      }, error => {
        if (!signal.aborted) actions.onError(error)
        menu.querySelectorAll('button').forEach(control => {
          if (control.hasAttribute('data-link-card') && !actions.getActiveLinkTarget()) return
          control.disabled = false
        })
      })
    }

    const selectionRect = range.getBoundingClientRect()
    const pane = view.getBoundingClientRect()
    const vpRect = viewport.getBoundingClientRect()
    if (selectionRect.bottom < vpRect.top || selectionRect.top > vpRect.bottom) return
    toolbar = menu
    view.append(menu)
    const left = selectionRect.left + (selectionRect.width - menu.offsetWidth) / 2 - pane.left
    const above = selectionRect.top - menu.offsetHeight - 6
    const candidate = above >= vpRect.top ? above : selectionRect.bottom + 6
    const origin = menu.offsetParent?.getBoundingClientRect() ?? pane
    menu.style.left = `${Math.max(6, Math.min(pane.width - menu.offsetWidth - 6, left)) + pane.left - origin.left}px`
    menu.style.top = `${Math.max(vpRect.top, Math.min(candidate, pane.bottom - menu.offsetHeight - 6)) - origin.top}px`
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
    if (!getSelection()?.isCollapsed) return
    const targetEl = event.target instanceof Element ? event.target : null
    if (targetEl?.closest('a, .note-card, .fold-bar, .card-beacon-rail')) return
    const hit = paintedRanges.find(({ range }) => Array.from(range.getClientRects()).some(rect =>
      event.clientX >= rect.left && event.clientX <= rect.right && event.clientY >= rect.top && event.clientY <= rect.bottom))
    if (!hit) return
    if (
      actions.surfaceMode === 'pdf-page' ||
      hit.card.pin.pinned ||
      hit.card.sourceOrigin === 'zotero-readonly' ||
      hit.card.role !== 'highlight' ||
      hit.card.anchors.length > 1
    ) {
      actions.focusOrPromoteCard(hit.card)
    } else {
      showInlineNote({ card: hit.card })
    }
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
  draw(initialCards)
  const resumed = actions.drafts?.get(actions.chapterHref)
  if (resumed && actions.surfaceMode !== 'pdf-page') {
    const { anchor, cardId } = resumed
    const card = currentCards.find(item => item.id === cardId)
    const blocks = Array.from(prose.querySelectorAll<HTMLElement>('[data-block-id]'), el => ({
      blockId: el.dataset.blockId!, text: blockText(el).text,
    }))
    const spans = resolveFlowQuoteSpan(blocks, anchor.startBlockId, anchor.endBlockId, anchor.quote)
    if ((!cardId || card) && spans?.[0].blockId === anchor.startBlockId) {
      showInlineNote({ card, draft: { anchor, spannedBlockIds: spans.map(span => span.blockId), matchedCard: card } }, resumed)
    }
  }
  return { draw, locations, dismissSelection: clearToolbar }
}
