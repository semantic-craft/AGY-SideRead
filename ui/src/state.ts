export type Appearance = 'light' | 'dark'
export type Prefs = {
  fontFamily: 'serif' | 'sans'
  fontSize: number
  lineHeight: number
  themeMode: 'host' | Appearance
}
export type Book = {
  docId: string
  kind: 'epub' | 'markdown'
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
export type Chapter = {
  docId: string
  chapterHref: string
  spineIndex: number
  spineCount: number
  title: string
  html: string
  prevHref?: string
  nextHref?: string
  highlights: SavedHighlight[]
  highlightsTruncated?: boolean
}
export type BookOpening = {
  book: Book
  toc: TOCNode[]
  spineCount: number
  progress: Progress
  highlightsCount: number
  initialChapter: Chapter
}
export type OpenTarget = {
  initialView: 'reader' | 'shelf'
  targetDocId?: string
  targetChapterHref?: string
  targetBlockId?: string
  targetQuery?: string
}
export type Bootstrap = {
  prefs: Prefs
  collections: Collection[]
  recent: Book[]
  activeDocId?: string
  zoteroAvailable: boolean
  zoteroError?: string
}
export type ShelfFilter = 'all' | 'recent' | 'markdown'
export type BookListInput = { query?: string; collectionKey?: string; filter?: ShelfFilter; limit?: number; offset?: number }
export type BookInput = { docId: string; markdownPath?: never } | { markdownPath: string; docId?: never }
export type SearchScope = 'book' | 'chapter'
export type SearchMatch = { chapterHref: string; chapterTitle: string; blockId: string; snippet: string }
export type SearchResult = { matches: SearchMatch[]; indexed: boolean; truncated?: boolean }
export type ContextInput = {
  docId: string
  mode: 'selection' | 'chapter'
  chapterHref: string
  blockId?: string
  quote?: string
  note?: string
}
export type Jump = { href?: string; fragment?: string; blockId?: string; offsetRatio?: number; pulse?: boolean }
export type JumpOrigin = { href: string; blockId: string; offsetRatio: number }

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
  markdownCount: undefined as number | undefined,
}

export const bookTitle = (book: Book) => book.kind === 'epub'
  ? book.title.replace(/<\/?(?:p|i|em|b|strong|sup|sub|span)\b[^>]*>/gi, '').trim() || book.title
  : book.title

export const percent = (value: number) => Math.round(Math.min(100, Math.max(0, value)))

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
