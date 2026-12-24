import { blockText, rangeInBlock } from './highlights.ts'
import type { NoteDraft } from './highlights.ts'
import { bookTitle } from './state.ts'
import type { Book, Citation, Jump, PassageMatch, PassageResult, SearchScope, TextQuote } from './state.ts'

export type PassageSession = {
  external?: boolean
  drafts?: Map<string, NoteDraft>
  scope: SearchScope | 'passages'
  query: string
  result?: PassageResult
  selected?: number
  scrollTop: number
}

// One pane instance belongs to one host thread. Keep only recent searches, never persist queries.
const sessions = new Map<string, PassageSession>()

export function passageSession(docId: string, external = false): PassageSession {
  const session: PassageSession = sessions.get(docId) ?? { scope: 'passages', query: '', scrollTop: 0, drafts: new Map() }
  session.external = external
  sessions.delete(docId)
  sessions.set(docId, session)
  if (sessions.size > 12) sessions.delete(sessions.keys().next().value!)
  return session
}

export function pageLabel({ printedPage, page }: Citation) {
  return [printedPage ? `书页 ${printedPage}` : '书页待核', page > 0 ? `PDF ${page}` : 'PDF 页待核'].join(' · ')
}

export function sourceLabel({ author, article }: Citation) {
  return [author || '作者待核', article ? `《${article}》` : '篇名待核'].join(' · ')
}

type Excerpt = { chapterHref: string; docId?: string; quote: TextQuote }
export async function discussionText(
  book: Book,
  anchors: readonly Excerpt[],
  note: string | undefined,
  citation: (href: string, quotes: string[]) => Promise<Citation>,
) {
  const parts: string[] = []
  const byPage = new Map<string, Citation>()
  for (const anchor of anchors) {
    if (!anchor.quote.exact.trim()) continue
    const href = anchor.chapterHref
    let source = '跨书出处待核'
    if (!anchor.docId || anchor.docId === book.docId) {
      let info = byPage.get(href)
      if (!info) {
        try {
          const quotes = anchors.filter(a => a.chapterHref === href && (!a.docId || a.docId === book.docId))
            .map(a => a.quote.exact).filter(q => q.trim())
          info = await citation(href, quotes)
        } catch (error) {
          if (error instanceof Error && error.name === 'AbortError') throw error
          info = { page: Number(/^page:(\d+)$/.exec(href)?.[1]) || 0 }
        }
        byPage.set(href, info)
      }
      source = [`《${bookTitle(book)}》`, sourceLabel(info), pageLabel(info)].join(' · ')
    }
    parts.push(`原文\n${anchor.quote.exact}\n\n出处\n${source}`)
  }
  if (note?.trim()) parts.push(`我的感想\n${note}`)
  return parts.join('\n\n')
}

export function passageJump(match: PassageMatch): Jump {
  const exact = match.snippet.replace(/^…+|…+$/g, '').trim()
  return { href: match.chapterHref, blockId: match.blockId, quote: exact ? { exact } : undefined, pulse: true, passage: true }
}

// Text in the PDF layer can contain different wrapping from the index.
// Preserve native UTF-16 offsets for DOM Ranges and decline ambiguous matches.
export function passageSpans(blocks: readonly { blockId: string; text: string }[], target: Jump) {
  const needle = target.quote?.exact.replace(/\s/g, '')
  if (!needle) {
    const block = blocks.find(item => item.blockId === target.blockId)
    return block ? [{ blockId: block.blockId, start: 0, end: block.text.length }] : []
  }
  let text = ''
  const offsets: { blockId: string; index: number }[] = []
  for (const block of blocks) {
    for (let index = 0; index < block.text.length; index++) {
      if (/\s/.test(block.text[index])) continue
      text += block.text[index]
      offsets.push({ blockId: block.blockId, index })
    }
  }
  const starts: number[] = []
  for (let pos = text.indexOf(needle); pos >= 0; pos = text.indexOf(needle, pos + 1)) starts.push(pos)
  const candidates = starts.length === 1 ? starts : starts.filter(index => offsets[index].blockId === target.blockId)
  if (candidates.length !== 1) return []
  const spans: { blockId: string; start: number; end: number }[] = []
  for (const { blockId, index } of offsets.slice(candidates[0], candidates[0] + needle.length)) {
    const last = spans.at(-1)
    if (last?.blockId === blockId) last.end = index + 1
    else spans.push({ blockId, start: index, end: index + 1 })
  }
  return spans
}

// A temporary excerpt may span several folded blocks. It is never a saved card or fold edit.
export function createPassageFocus() {
  const visible = new Set<string>()
  let ranges: Range[] = []
  let timer: number
  function clear() {
    window.clearTimeout(timer)
    if (ranges.length && CSS.highlights) CSS.highlights.delete('sr-passage')
    visible.clear()
    ranges = []
  }
  function focus(elements: readonly HTMLElement[], target: Jump) {
    clear()
    const blocks = elements.map(el => ({ blockId: el.dataset.blockId!, text: blockText(el).text }))
    const spans = passageSpans(blocks, target)
    for (const span of spans) {
      const el = elements.find(item => item.dataset.blockId === span.blockId)
      if (!el) continue
      visible.add(span.blockId)
      const range = rangeInBlock(el, span.start, span.end)
      if (range) ranges.push(range)
    }
    if (ranges.length && CSS.highlights && typeof Highlight !== 'undefined') {
      CSS.highlights.set('sr-passage', new Highlight(...ranges))
      timer = window.setTimeout(() => CSS.highlights.delete('sr-passage'), 4500)
    }
    return spans[0]?.blockId
  }
  return { visible, focus, clear, firstRange: () => ranges[0] }
}
