import type { Color, FlowCardAnchorInput, ReadingCard } from './state.ts'

type Blocks = readonly { blockId: string; text: string }[]

export type NoteTarget = {
  anchor: FlowCardAnchorInput
  cardId?: string
  /** UTF-16 offset within the first block, including repeated identical phrases. */
  startOffset?: number
}

export type NoteDraft = NoteTarget & { text: string; color: Color }

function samePassage(a: FlowCardAnchorInput, b: FlowCardAnchorInput) {
  return a.docId === b.docId && a.chapterHref === b.chapterHref &&
    a.startBlockId === b.startBlockId && (a.endBlockId || a.startBlockId) === (b.endBlockId || b.startBlockId) &&
    a.quote.exact === b.quote.exact && (a.quote.prefix ?? '') === (b.quote.prefix ?? '') &&
    (a.quote.suffix ?? '') === (b.quote.suffix ?? '')
}

function sameTarget(a: NoteTarget, b: NoteTarget) {
  return a.cardId === b.cardId && (a.cardId !== undefined || a.startOffset === b.startOffset) &&
    samePassage(a.anchor, b.anchor)
}

// Each pane owns only its unsaved edits. The first entry is the most recent edit.
// Restoring an editor or associating a new highlight must not change this order.
export class NoteDrafts {
  private readonly entries: NoteDraft[] = []
  private readonly pending = new Set<NoteTarget>()

  find(target: NoteTarget) {
    return this.entries.find(draft => sameTarget(draft, target))
  }

  edit(target: NoteTarget, text: string, color: Color) {
    const old = this.find(target)
    if (old) this.discard(old)
    const draft = { ...target, text, color }
    this.entries.unshift(draft)
    return draft
  }

  discard(draft: NoteDraft) {
    // A delayed save can only discard the exact revision submitted.
    const index = this.entries.indexOf(draft)
    if (index !== -1) this.entries.splice(index, 1)
  }

  saving(target: NoteTarget) {
    for (const pending of this.pending) if (sameTarget(target, pending)) return true
    return false
  }

  async write(target: NoteTarget, operation: 'save-note' | 'mark' | 'remove', persist: () => Promise<unknown>) {
    if (this.saving(target)) return false
    const revision = this.find(target)
    this.pending.add(target)
    try {
      await persist()
      if (operation === 'save-note' && revision) this.discard(revision)
      return true
    } finally {
      this.pending.delete(target)
    }
  }

  chapter(docId: string, href: string) {
    return this.entries.filter(({ anchor }) => anchor.docId === docId && anchor.chapterHref === href)
  }

  // A reader can highlight the passage while its unsaved note is collapsed.
  resolve(draft: NoteDraft, cards: readonly ReadingCard[], blocks: Blocks) {
    const spannedBlockIds = locateDraft(draft, blocks)
    if (!spannedBlockIds) return
    const matchedCard = matchingNoteCard(draft, cards, blocks)
    if (draft.cardId && !matchedCard) return
    if (matchedCard && !draft.cardId && !this.saving(draft)) draft.cardId = matchedCard.id
    return { anchor: draft.anchor, startOffset: draft.startOffset, spannedBlockIds, matchedCard }
  }
}

// Keep an uncertain draft available for copying, never reattach it by proximity.
export function locateDraft(draft: NoteTarget, blocks: Blocks) {
  const { startBlockId, endBlockId, quote } = draft.anchor
  const first = blocks.findIndex(b => b.blockId === startBlockId)
  const last = endBlockId ? blocks.findIndex(b => b.blockId === endBlockId) : first
  if (first < 0 || last < first || !quote.exact) return
  const span = blocks.slice(first, last + 1)
  const text = span.map(b => b.text).join('\n\n')
  const { prefix = '', exact, suffix = '' } = quote
  const excerpt = prefix + exact + suffix
  const offset = draft.startOffset
  if (offset === undefined) {
    const at = text.indexOf(excerpt)
    if (at < 0 || text.lastIndexOf(excerpt) !== at) return
  } else if (offset < prefix.length || !text.startsWith(excerpt, offset - prefix.length)) return
  return span.map(b => b.blockId)
}

// Only the original, single-passage local card is editable from an inline note.
// A card ID can outlive its anchor, and a paragraph can contain a phrase twice.
export function matchingNoteCard(target: NoteTarget, cards: readonly ReadingCard[], blocks: Blocks) {
  const { anchor, cardId } = target
  return cards.find(card => {
    if ((cardId && card.id !== cardId) || card.sourceOrigin !== 'local' || card.anchors.length !== 1) return false
    const saved = card.anchors[0]
    if (saved.kind !== 'flow' || !samePassage(saved, anchor)) return false
    return Boolean(locateDraft({ anchor: saved }, blocks))
  })
}
