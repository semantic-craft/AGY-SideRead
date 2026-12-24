export type Appearance = 'light' | 'dark'
export type Prefs = {
  fontFamily: 'serif' | 'sans'
  fontSize: number
  lineHeight: number
  themeMode: 'host' | Appearance
}
export type BookKind = 'epub' | 'markdown' | 'pdf'
export type Book = {
  docId: string
  kind: BookKind
  title: string
  authors?: string
  attachmentKey?: string
  parentItemKey?: string
  editionLabel?: string
  language?: string
  collectionKeys?: string[]
  filePath?: string
  coverDataUri?: string
  hasProgress: boolean
  progressPct: number
  lastOpenedAt?: number
}
export type Collection = { key: string; name: string; epubCount: number; children?: Collection[] }
export type TOCNode = { id: string; title: string; href: string; fragment?: string; level: number; children?: TOCNode[] }
export type Progress = {
  docId: string
  chapterHref: string
  spineIndex: number
  blockId: string
  offsetRatio: number
  percent: number
  updatedAt?: number
}
export type TextQuote = { exact: string; prefix?: string; suffix?: string }
export const colors = ['amber', 'sage', 'sky', 'rose'] as const
export type Color = typeof colors[number]
export type HighlightColor = Color

export function isColor(value: string | undefined): value is Color {
  return value === 'amber' || value === 'sage' || value === 'sky' || value === 'rose'
}

export function safeColor(color: unknown): HighlightColor {
  return typeof color === 'string' && isColor(color) ? color : 'amber'
}

export type HighlightInput = {
  id?: string
  docId: string
  itemKey?: string
  chapterHref: string
  blockId: string
  quote: TextQuote
  color: Color
  note?: string
}
export type SavedHighlight = HighlightInput & { id: string; createdAt: number; updatedAt: number }

export type PDFRect = [number, number, number, number]
export type PDFTextLine = { text: string; rect: PDFRect; ends?: number[] }
export type PDFTextBlock = {
  blockId: string
  text: string
  rect: PDFRect
  lines?: PDFTextLine[]
}
export type PDFPageLayout = {
  pageIndex: number
  pageLabel: string
  widthPt: number
  heightPt: number
  assetHref: string
  blocks: PDFTextBlock[]
}

export type FlowCardAnchor = {
  id: string
  docId: string
  chapterHref: string
  kind: 'flow'
  startBlockId: string
  endBlockId?: string
  quote: TextQuote
  pageIndex: number
  pageLabel?: string
  cropAssetHref?: string
}
export type PDFRectCardAnchor = {
  id: string
  docId: string
  chapterHref: string
  kind: 'pdf-rect'
  startBlockId?: string
  endBlockId?: string
  quote: TextQuote
  pageIndex: number
  pageLabel?: string
  rects?: PDFRect[]
  cropAssetHref?: string
}
export type CardAnchor = FlowCardAnchor | PDFRectCardAnchor

export type FlowCardAnchorInput = {
  id?: string
  docId?: string
  chapterHref: string
  kind: 'flow'
  startBlockId: string
  endBlockId?: string
  quote: TextQuote
  pageIndex?: number
  pageLabel?: string
  cropAssetHref?: string
}
export type PDFRectCardAnchorInput = {
  id?: string
  docId?: string
  chapterHref: string
  kind: 'pdf-rect'
  startBlockId?: string
  endBlockId?: string
  quote?: TextQuote
  pageIndex: number
  pageLabel?: string
  rects: PDFRect[]
  cropAssetHref?: string
}
export type CardAnchorInput = FlowCardAnchorInput | PDFRectCardAnchorInput

export type PinGeometry = {
  pinned: boolean
  minimized: boolean
  globalPin: boolean
  xRatio: number
  yRatio: number
  width: number
  height: number
}

export const cardRoles = ['highlight', 'excerpt', 'synthesis', 'footnote-pin'] as const
export type CardRole = typeof cardRoles[number]

export function isCardRole(value: string | undefined): value is CardRole {
  return value === 'highlight' || value === 'excerpt' || value === 'synthesis' || value === 'footnote-pin'
}

const defaultRoleLabels: Record<CardRole, string> = {
  highlight: '高亮',
  excerpt: '摘录',
  synthesis: '写作卡',
  'footnote-pin': '脚注',
}

export function safeRoleLabel(role: unknown, labels: Record<CardRole, string> = defaultRoleLabels): string {
  return typeof role === 'string' && isCardRole(role) ? labels[role] : '卡片'
}

export type CardSourceOrigin = 'local' | 'zotero-readonly'

export type ReadingCard = {
  id: string
  docId: string
  itemKey?: string
  boardId?: string
  groupId?: string
  sortOrder: number
  role: CardRole
  color: Color
  title?: string
  bodyMarkdown?: string
  anchors: CardAnchor[]
  sourceOrigin: CardSourceOrigin
  pin: PinGeometry
  createdAt: number
  updatedAt: number
}

export type UpsertCardInput = {
  id?: string
  docId: string
  itemKey?: string
  boardId?: string
  groupId?: string
  sortOrder?: number
  role: CardRole
  color: Color
  title?: string
  bodyMarkdown?: string
  anchors?: CardAnchorInput[]
  pin?: Partial<PinGeometry>
}

export type ListCardsInput = {
  docId?: string
  chapterHref?: string
  boardId?: string
  includeGlobalPinned?: boolean
  limit?: number
  offset?: number
}

export type CollapseRange = {
  id: string
  chapterHref: string
  fromBlockId: string
  toBlockId: string
  hiddenBlockCount: number
}

export type CollapseRangeInput = {
  id?: string
  chapterHref: string
  fromBlockId: string
  toBlockId: string
  hiddenBlockCount?: number
}

export const dogEarSlots = [1, 2, 3] as const
export type DogEarSlotNumber = typeof dogEarSlots[number]

export type DogEarSlot = {
  slot: number
  label?: string
  chapterHref: string
  blockId?: string
  offsetRatio: number
  folds?: CollapseRange[]
}

export type CardGroup = {
  id: string
  title: string
  color: Color
  sortOrder: number
  collapsed: boolean
}

export type PDFMode = 'page' | 'flow' | 'reflow' | 'split'

export type DocReaderState = {
  docId: string
  pdfMode: PDFMode
  contextWindow: number
  highlightSqueeze: boolean
  folds: CollapseRange[]
  dogEars: DogEarSlot[]
  groups: CardGroup[]
  updatedAt?: number
}

export type SaveReaderStateInput = {
  docId: string
  pdfMode?: PDFMode
  contextWindow?: number
  highlightSqueeze?: boolean
  folds?: CollapseRangeInput[]
  dogEars?: DogEarSlot[]
  groups?: CardGroup[]
  updatedAt?: number
}

export type Chapter = {
  docId: string
  chapterHref: string
  spineIndex: number
  spineCount: number
  title: string
  html: string
  prevHref?: string
  nextHref?: string
  pdfPage?: PDFPageLayout
  highlights: SavedHighlight[]
  highlightsTruncated?: boolean
  cards?: ReadingCard[]
  cardsTruncated?: boolean
}
export type BookOpening = {
  book: Book
  toc: TOCNode[]
  spineCount: number
  progress: Progress
  readerState: DocReaderState
  highlightsCount: number
  cardsCount: number
  initialChapter: Chapter
}
export type OpenTarget = {
  initialView: 'reader' | 'shelf'
  targetDocId?: string
  targetChapterHref?: string
  targetBlockId?: string
  targetQuote?: string
  targetQuery?: string
}
export type RecommendationKind = 'library' | 'external'
export type RecommendationItem = {
  id: string
  kind: RecommendationKind
  title: string
  authors?: string
  year?: string
  reason: string
  badge?: string
  zoteroKey?: string
  docId?: string
  bookKind?: BookKind
  doi?: string
  url?: string
  source?: string
}
export type RecommendationSet = {
  projectLabel: string
  summary?: string
  items: RecommendationItem[]
  updatedAt?: number
}
export type Bootstrap = {
  passages?: boolean
  prefs: Prefs
  collections: Collection[]
  recent: Book[]
  activeDocId?: string
  recommendations?: RecommendationSet
  zoteroAvailable: boolean
  zoteroError?: string
}
export type ShelfFilter = 'all' | 'recent' | 'epub' | 'pdf' | 'markdown'
export function isShelfFilter(value: string | undefined): value is ShelfFilter {
  return value === 'all' || value === 'recent' || value === 'epub' || value === 'pdf' || value === 'markdown'
}
export type BookListInput = { query?: string; collectionKey?: string; filter?: ShelfFilter; limit?: number; offset?: number }
export type BookInput =
  | { docId: string; markdownPath?: never; pdfPath?: never }
  | { markdownPath: string; docId?: never; pdfPath?: never }
  | { pdfPath: string; docId?: never; markdownPath?: never }
export function chapterLabel(href: string) {
  return (href.split('/').at(-1) ?? href).replace(/\.(?:x?html?|md)$/i, '')
}

export type SearchScope = 'book' | 'chapter'
export function isSearchScope(value: string | undefined): value is SearchScope {
  return value === 'book' || value === 'chapter'
}
export type Citation = { author?: string; article?: string; printedPage?: string; page: number }
export type PassageMatch = Citation & {
  chapterHref: string
  blockId: string
  snippet: string
  channels: string[]
}
export type PassageResult = {
  ranking: string
  nextOffset: number
  matches: PassageMatch[]
  mode: 'hybrid' | 'keyword'
  reason?: string
  indexedPages: number
  totalPages: number
  truncated: boolean
  total: number
}
export type SearchMatch = { chapterHref: string; chapterTitle: string; blockId: string; snippet: string }
export type SearchResult = { matches: SearchMatch[]; indexed: boolean; truncated?: boolean }
export type ContextInput =
  | {
      docId: string
      mode: 'selection' | 'chapter'
      chapterHref: string
      blockId?: string
      quote?: string
      note?: string
    }
  | {
      docId: string
      mode: 'cards'
      cardIds?: string[]
      note?: string
    }
export type Jump = { passage?: boolean; href?: string; fragment?: string; blockId?: string; endBlockId?: string; quote?: TextQuote; offsetRatio?: number; pulse?: boolean }
export type JumpOrigin = { href: string; blockId: string; offsetRatio: number }

export const defaultPinGeometry: PinGeometry = {
  pinned: true,
  minimized: false,
  globalPin: false,
  xRatio: 0.52,
  yRatio: 0.12,
  width: 292,
  height: 220,
}

export function defaultReaderState(docId: string): DocReaderState {
  return {
    docId,
    pdfMode: 'page',
    contextWindow: 2,
    highlightSqueeze: false,
    folds: [],
    dogEars: [],
    groups: [],
  }
}

export function toAnchorInput(anchor: CardAnchor, preserveId = true): CardAnchorInput {
  if (anchor.kind === 'flow') {
    return {
      ...(preserveId && anchor.id ? { id: anchor.id } : {}),
      docId: anchor.docId,
      chapterHref: anchor.chapterHref,
      kind: 'flow',
      startBlockId: anchor.startBlockId,
      endBlockId: anchor.endBlockId ?? anchor.startBlockId,
      quote: { ...anchor.quote },
      pageIndex: anchor.pageIndex,
      pageLabel: anchor.pageLabel,
      cropAssetHref: anchor.cropAssetHref,
    }
  }
  const fallbackRect: PDFRect = [0.08, 0.08, 0.3, 0.14]
  return {
    ...(preserveId && anchor.id ? { id: anchor.id } : {}),
    docId: anchor.docId,
    chapterHref: anchor.chapterHref,
    kind: 'pdf-rect',
    startBlockId: anchor.startBlockId,
    endBlockId: anchor.endBlockId,
    quote: { ...anchor.quote },
    pageIndex: Math.max(0, anchor.pageIndex),
    pageLabel: anchor.pageLabel,
    rects: anchor.rects && anchor.rects.length > 0 ? anchor.rects : [fallbackRect],
    cropAssetHref: anchor.cropAssetHref,
  }
}

export function cardToUpsertInput(card: ReadingCard, patch: Partial<UpsertCardInput> = {}): UpsertCardInput {
  return {
    id: card.id,
    docId: card.docId,
    itemKey: card.itemKey,
    boardId: card.boardId,
    groupId: card.groupId,
    sortOrder: card.sortOrder,
    role: card.role,
    color: card.color,
    title: card.title,
    bodyMarkdown: card.bodyMarkdown,
    anchors: card.anchors.map(anchor => toAnchorInput(anchor)),
    pin: { ...card.pin },
    ...patch,
  }
}

export function legacyHighlightToCard(hl: SavedHighlight): ReadingCard {
  return {
    id: hl.id,
    docId: hl.docId,
    itemKey: hl.itemKey,
    boardId: hl.docId,
    sortOrder: 0,
    role: 'highlight',
    color: hl.color,
    bodyMarkdown: hl.note,
    sourceOrigin: 'local',
    anchors: [{
      id: `${hl.id}:0`,
      docId: hl.docId,
      chapterHref: hl.chapterHref,
      kind: 'flow',
      startBlockId: hl.blockId,
      endBlockId: hl.blockId,
      quote: { ...hl.quote },
      pageIndex: 0,
    }],
    pin: { pinned: false, minimized: false, globalPin: false, xRatio: 0.52, yRatio: 0.12, width: 292, height: 220 },
    createdAt: hl.createdAt,
    updatedAt: hl.updatedAt,
  }
}

export function mergeChapterCards(cards: readonly ReadingCard[] | undefined, highlights: readonly SavedHighlight[] | undefined): ReadingCard[] {
  const merged = [...(cards ?? [])]
  const seen = new Set(merged.map(card => card.id))
  for (const hl of highlights ?? []) {
    if (!seen.has(hl.id)) {
      seen.add(hl.id)
      merged.push(legacyHighlightToCard(hl))
    }
  }
  return merged
}

export function blocksBetween(blockIds: readonly string[], startId: string, endId: string): string[] {
  if (!startId) return []
  const resolvedEnd = endId || startId
  const i = blockIds.indexOf(startId)
  const j = blockIds.indexOf(resolvedEnd)
  if (i < 0 || j < 0) return []
  const lo = Math.min(i, j)
  const hi = Math.max(i, j)
  return blockIds.slice(lo, hi + 1)
}

export type FoldGap = {
  kind: 'manual' | 'squeeze'
  fromBlockId: string
  toBlockId: string
  blockIds: string[]
  count: number
  foldIds: string[]
}

export type BlockVisibility = {
  visibleBlockIds: Set<string>
  hiddenBlockIds: Set<string>
  gaps: FoldGap[]
}

export function computeVisibleBlocks(
  blockIds: readonly string[],
  folds: readonly CollapseRange[],
  squeeze: boolean,
  contextWindow: number,
  anchoredBlockIds: Iterable<string>,
  tempExpandedBlockIds?: Iterable<string>,
  revealedBlockIds?: ReadonlySet<string>,
): BlockVisibility {
  const n = blockIds.length
  const indexById = new Map<string, number>()
  for (let idx = 0; idx < n; idx++) indexById.set(blockIds[idx], idx)

  const manualFoldsByIndex: Set<string>[] = Array.from({ length: n }, () => new Set<string>())
  for (const fold of folds) {
    const startIdx = indexById.get(fold.fromBlockId)
    const endIdx = indexById.get(fold.toBlockId || fold.fromBlockId)
    if (startIdx === undefined || endIdx === undefined) continue
    const lo = Math.min(startIdx, endIdx)
    const hi = Math.max(startIdx, endIdx)
    for (let idx = lo; idx <= hi; idx++) {
      manualFoldsByIndex[idx].add(fold.id)
    }
  }

  const keptBySqueeze = new Array<boolean>(n).fill(!squeeze)
  if (squeeze) {
    const win = Math.max(0, Math.floor(contextWindow))
    for (const id of anchoredBlockIds) {
      const center = indexById.get(id)
      if (center === undefined) continue
      const lo = Math.max(0, center - win)
      const hi = Math.min(n - 1, center + win)
      for (let idx = lo; idx <= hi; idx++) keptBySqueeze[idx] = true
    }
    if (tempExpandedBlockIds) {
      for (const id of tempExpandedBlockIds) {
        const idx = indexById.get(id)
        if (idx !== undefined) keptBySqueeze[idx] = true
      }
    }
  }

  revealedBlockIds?.forEach(id => {
    const idx = indexById.get(id)
    if (idx === undefined) return
    manualFoldsByIndex[idx].clear()
    keptBySqueeze[idx] = true
  })
  const visibleBlockIds = new Set<string>()
  const hiddenBlockIds = new Set<string>()
  const gaps: FoldGap[] = []

  let cursor = 0
  while (cursor < n) {
    const manualSet = manualFoldsByIndex[cursor]
    if (manualSet.size > 0) {
      const start = cursor
      const foldIdSet = new Set<string>(manualSet)
      cursor++
      while (cursor < n && manualFoldsByIndex[cursor].size > 0) {
        for (const fid of manualFoldsByIndex[cursor]) foldIdSet.add(fid)
        cursor++
      }
      const run = blockIds.slice(start, cursor)
      for (const id of run) hiddenBlockIds.add(id)
      gaps.push({
        kind: 'manual',
        fromBlockId: run[0],
        toBlockId: run[run.length - 1],
        blockIds: run,
        count: run.length,
        foldIds: Array.from(foldIdSet),
      })
      continue
    }

    if (!keptBySqueeze[cursor]) {
      const start = cursor
      cursor++
      while (cursor < n && manualFoldsByIndex[cursor].size === 0 && !keptBySqueeze[cursor]) {
        cursor++
      }
      const run = blockIds.slice(start, cursor)
      for (const id of run) hiddenBlockIds.add(id)
      gaps.push({
        kind: 'squeeze',
        fromBlockId: run[0],
        toBlockId: run[run.length - 1],
        blockIds: run,
        count: run.length,
        foldIds: [],
      })
      continue
    }

    visibleBlockIds.add(blockIds[cursor])
    cursor++
  }

  return { visibleBlockIds, hiddenBlockIds, gaps }
}

export function foldsBetweenAnchors(
  blockIds: readonly string[],
  anchors: readonly CardAnchor[],
  chapterHref: string,
  docId?: string,
): CollapseRange[] {
  const indexById = new Map<string, number>()
  for (let idx = 0; idx < blockIds.length; idx++) indexById.set(blockIds[idx], idx)

  const spans: [number, number][] = []
  for (const anchor of anchors) {
    if ((docId && anchor.docId && anchor.docId !== docId) || anchor.chapterHref !== chapterHref || !anchor.startBlockId) continue
    const s = indexById.get(anchor.startBlockId)
    const e = indexById.get(anchor.endBlockId || anchor.startBlockId)
    if (s === undefined || e === undefined) continue
    spans.push([Math.min(s, e), Math.max(s, e)])
  }
  if (spans.length < 2) return []

  spans.sort((a, b) => a[0] - b[0] || a[1] - b[1])
  const merged: [number, number][] = [spans[0]]
  for (let i = 1; i < spans.length; i++) {
    const prev = merged[merged.length - 1]
    const cur = spans[i]
    if (cur[0] <= prev[1] + 1) {
      prev[1] = Math.max(prev[1], cur[1])
    } else {
      merged.push([cur[0], cur[1]])
    }
  }
  if (merged.length < 2) return []

  const folds: CollapseRange[] = []
  for (let i = 0; i < merged.length - 1; i++) {
    const gapStart = merged[i][1] + 1
    const gapEnd = merged[i + 1][0] - 1
    if (gapStart <= gapEnd) {
      const fromBlockId = blockIds[gapStart]
      const toBlockId = blockIds[gapEnd]
      folds.push({
        id: `fold-${chapterHref}-${fromBlockId}-${toBlockId}`,
        chapterHref,
        fromBlockId,
        toBlockId,
        hiddenBlockCount: gapEnd - gapStart + 1,
      })
    }
  }
  return folds
}

export function getDogEar(dogEars: readonly DogEarSlot[], slot: number): DogEarSlot | undefined {
  return dogEars.find(entry => entry.slot === slot)
}

export function upsertDogEar(dogEars: readonly DogEarSlot[], entry: DogEarSlot): DogEarSlot[] {
  const cloned: DogEarSlot = {
    ...entry,
    offsetRatio: Math.max(0, Math.min(1, entry.offsetRatio)),
    folds: entry.folds ? entry.folds.map(fold => ({ ...fold })) : [],
  }
  return [...dogEars.filter(item => item.slot !== entry.slot), cloned].sort((a, b) => a.slot - b.slot)
}

export function removeDogEar(dogEars: readonly DogEarSlot[], slot: number): DogEarSlot[] {
  return dogEars.filter(item => item.slot !== slot)
}

export function recordJump(history: JumpOrigin[], origin: JumpOrigin, target: Jump) {
  if ((target.href ?? origin.href) === origin.href && target.blockId === origin.blockId) return
  const last = history.at(-1)
  if (last?.href === origin.href && last.blockId === origin.blockId && last.offsetRatio === origin.offsetRatio) return
  history.push(origin)
  if (history.length > 20) history.shift()
}

export function flattenTOC(nodes: TOCNode[]): TOCNode[] {
  return nodes.flatMap(node => [node, ...flattenTOC(node.children ?? [])])
}

export function shouldFlushProgress(state: { aborted: boolean; restoring: boolean; viewportHeight: number }): boolean {
  return !state.aborted && !state.restoring && state.viewportHeight > 0
}

export function isRestoringSavedProgress(initialRender: boolean, progress: Progress, chapterHref: string, target: Jump): boolean {
  return initialRender && (progress.updatedAt ?? 0) > 0 &&
    progress.chapterHref === chapterHref &&
    (!target.blockId || target.blockId === progress.blockId) && !target.fragment
}

export const defaults: Prefs = { fontFamily: 'serif', fontSize: 15, lineHeight: 1.82, themeMode: 'host' }

export const state = {
  prefs: { ...defaults },
  boot: undefined as Bootstrap | undefined,
  epubCount: undefined as number | undefined,
  pdfCount: undefined as number | undefined,
  markdownCount: undefined as number | undefined,
}

export const bookTitle = (book: Book) => book.kind === 'epub'
  ? book.title.replace(/<\/?(?:p|i|em|b|strong|sup|sub|span)\b[^>]*>/gi, '').trim() || book.title
  : book.title

export const percent = (value: number) => Math.round(Math.min(100, Math.max(0, value)))

export function buildDiscoverPrompt(): string {
  return [
    '请按 `sideread-recommend` 流程为当前工作区发现相关文献：',
    '1. 先阅读当前项目核心文档（如 PROJECT.md、AGENTS.md、docs/argument-state.md、README.md 或活动草稿标题）提炼主题与中英检索词；',
    '2. 检索本地书库：以内置 `sideread_list_library` 为保底直读本地 Zotero 与近期文档；若当前环境已安装 `zsemantic` / `zfulltext`（如有 `with-secrets` 则经其运行，否则直调），优先做混合语义与全文检索，再以 `sideread_list_library` 补齐索引后新入库条目；',
    '3. 补充站外学术文献：若当前环境挂载 `search-router` 可优先调用，否则自然降级为宿主网络搜索或 arXiv / Crossref / OpenAlex 等开放学术检索，不因缺少外部工具报错；',
    '4. 调用 `sideread_set_recommendations` 将结果固定到 SideRead 书架顶部，并用 `open_sideread` 打开排名第一的本地匹配文献；',
    '5. 站外文献仅作推荐展示，未经我明确确认前严禁自动下载或入库（确认后优先开放获取/arXiv 直链 PDF，若环境可用再按来源选用 `browser-scholar` / `zlib` 及 `zotero-cli`）。',
  ].join('\n')
}

export function buildExternalImportPrompt(item: RecommendationItem): string {
  const details = [
    `题名：${item.title}`,
    item.authors ? `作者：${item.authors}` : '',
    item.year ? `年份：${item.year}` : '',
    item.doi ? `DOI：${item.doi}` : '',
    item.url ? `链接：${item.url}` : '',
  ].filter(Boolean).join('\n')
  return `请确认并获取以下站外文献：\n${details}\n\n请优先通过开放获取直链或 arXiv 获取 PDF；若当前环境可用，再按来源择优调用 \`browser-scholar\`（期刊/SSRN）或 \`zlib\`（出版专著）。若环境装有 \`zotero-cli\`，先查重再导入 Zotero 并挂载附件，验证后用 \`open_sideread\` 打开；若无 \`zotero-cli\`，则下载到本地临时或指定目录后直接用 \`open_sideread\` 打开本地 PDF，并提示我可手动拖入 Zotero。`
}

export function escapeHTML(text: string): string {
  return text.replace(/[&<>"']/g, character => {
    switch (character) {
      case '&': return '&amp;'
      case '<': return '&lt;'
      case '>': return '&gt;'
      case '"': return '&quot;'
      default: return '&#39;'
    }
  })
}

type WaitingCall = { start: () => void; background: boolean }

export class ToolQueue {
  private active = 0
  private waiting: WaitingCall[] = []

  run<T>(call: () => Promise<T>, signal?: AbortSignal, background = false): Promise<T> {
    return new Promise((resolve, reject) => {
      if (signal?.aborted) {
        reject(signal.reason)
        return
      }
      const cancel = () => {
        this.waiting = this.waiting.filter(item => item !== task)
        reject(signal?.reason)
      }
      const task: WaitingCall = {
        background,
        start: () => {
          signal?.removeEventListener('abort', cancel)
          this.active++
          void Promise.resolve().then(() => {
            signal?.throwIfAborted()
            return call()
          }).then(resolve, reject).finally(() => {
            this.active--
            this.drain()
          })
        },
      }
      signal?.addEventListener('abort', cancel, { once: true })
      this.waiting.push(task)
      this.drain()
    })
  }

  private drain() {
    while (this.active < 2 && this.waiting.length) {
      const foreground = this.waiting.findIndex(task => !task.background)
      this.waiting.splice(Math.max(0, foreground), 1)[0].start()
    }
  }
}
