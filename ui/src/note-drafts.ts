import { z } from 'zod'
import { colors } from './state.ts'
import type { Color, FlowCardAnchorInput, ReadingCard } from './state.ts'

type Blocks = readonly { blockId: string; text: string }[]

export type NoteTarget = {
  anchor: FlowCardAnchorInput
  cardId?: string
  /** UTF-16 offset within the first block, including repeated identical phrases. */
  startOffset?: number
}

export type NoteDraft = NoteTarget & { text: string; color: Color }

export type DraftRecord = {
  docId: string; chapterHref: string; draftKey: string; payloadJson: string; updatedAt: number
}

// Mirror sameTarget, including its defaults, independently of property order.
export function draftKey({ anchor, cardId, startOffset }: NoteTarget): string {
  const { docId, chapterHref, startBlockId, endBlockId, quote } = anchor
  return JSON.stringify([docId, chapterHref, startBlockId, endBlockId || startBlockId,
    quote.exact, quote.prefix ?? '', quote.suffix ?? '', cardId, cardId === undefined ? startOffset : null])
}

const id = z.string().min(1)
const optionalText = z.string().optional()
const draftSchema = z.object({
  anchor: z.object({
    kind: z.literal('flow'), docId: id, chapterHref: id, startBlockId: id, endBlockId: optionalText,
    quote: z.object({ exact: id, prefix: optionalText, suffix: optionalText }),
    id: optionalText, pageIndex: z.int().nonnegative().optional(), pageLabel: optionalText, cropAssetHref: optionalText,
  }),
  cardId: id.optional(), startOffset: z.int().nonnegative().optional(), text: z.string(), color: z.enum(colors),
})

export function serializeDraft(draft: NoteDraft): string {
  return JSON.stringify(draft)
}

// Match the store's 32 KiB UTF-8 limit.
export function fitsDraft(payload: string) {
  return payload.length <= 32768 && new TextEncoder().encode(payload).length <= 32768
}

export function parseDraft(payloadJson: string): NoteDraft | undefined {
  if (!fitsDraft(payloadJson)) return
  try {
    return draftSchema.safeParse(JSON.parse(payloadJson)).data
  } catch {
    return undefined
  }
}

type Change = (op: 'upsert' | 'delete', draft: NoteDraft, key: string) => void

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
  // Binding changes the target, never the key of the original row.
  private readonly entries: { draft: NoteDraft; key: string }[] = []
  private readonly pending = new Set<NoteTarget>()
  private readonly change?: Change

  constructor(change?: Change) {
    this.change = change
  }

  // A bound draft can still own its original passage row after its card disappears.
  private freeKey(target: NoteTarget) {
    const base = draftKey(target)
    let key = base
    for (let i = 1; this.entries.some(entry => entry.key === key); i++) key = base + '#' + i
    return key
  }

  keyFor(revision: NoteDraft) {
    return this.entries.find(entry => entry.draft === revision)?.key
  }

  hydrate(docId: string, records: readonly DraftRecord[], deleted: readonly NoteTarget[] = [],
    matchCard?: (draft: NoteDraft) => ReadingCard | undefined) {
    // SQLite returns newest first. Local edits always precede a late list response.
    const unmatched = new Set(this.entries.filter(({ draft }) => draft.anchor.docId === docId))
    for (const row of records) {
      if (row?.docId !== docId || typeof row.payloadJson !== 'string') continue
      const draft = parseDraft(row.payloadJson)
      const key = row.draftKey
      if (typeof key !== 'string') continue
      const base = key.replace(/#\d+$/, '')
      if (!draft || draft.anchor.docId !== docId || draft.anchor.chapterHref !== row.chapterHref ||
        (base !== draftKey(draft) && base !== draftKey({ ...draft, cardId: undefined }))) continue
      // A passage key can hold a bound card. Only the payload identifies its owner.
      const card = !draft.cardId && matchCard?.(draft)
      const matches = (target: NoteTarget) => sameTarget(target, draft) ||
        (card && sameTarget(target, { ...draft, cardId: card.id }))
      if (deleted.some(matches)) {
        this.change?.('delete', draft, key)
        continue
      }
      const local = this.entries.find(entry => matches(entry.draft) || (!draft.cardId && entry.key === key))
      if (!local) {
        this.entries.push({ draft, key })
      } else if (unmatched.delete(local)) {
        local.key = key
        local.draft.startOffset = draft.startOffset
      } else if (local.key !== key) {
        // The newest row already owns this target. Remove stale retry copies.
        this.change?.('delete', draft, key)
      }
    }
    for (const entry of unmatched) {
      if (this.entries.some(other => other !== entry && other.key === entry.key)) entry.key = this.freeKey(entry.draft)
    }
  }

  find(target: NoteTarget) {
    return this.entries.find(({ draft }) => sameTarget(draft, target))?.draft
  }

  edit(target: NoteTarget, text: string, color: Color) {
    const index = this.entries.findIndex(({ draft }) => sameTarget(draft, target))
    const old = index < 0 ? undefined : this.entries.splice(index, 1)[0]
    const key = old?.key ?? this.freeKey(target)
    const draft = { ...(old?.draft ?? target), text, color }
    this.entries.unshift({ draft, key })
    this.change?.('upsert', draft, key)
    return draft
  }

  discard(draft: NoteDraft) {
    // A delayed save can only discard the exact revision submitted.
    const index = this.entries.findIndex(entry => entry.draft === draft)
    if (index === -1) return
    const [entry] = this.entries.splice(index, 1)
    this.change?.('delete', draft, entry.key)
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
    return this.entries.map(entry => entry.draft).filter(({ anchor }) => anchor.docId === docId && anchor.chapterHref === href)
  }

  // A reader can highlight the passage while its unsaved note is collapsed.
  resolve(draft: NoteDraft, cards: readonly ReadingCard[], blocks: Blocks) {
    const spannedBlockIds = locateDraft(draft, blocks)
    if (!spannedBlockIds) return
    const matchedCard = matchingNoteCard(draft, cards, blocks)
    if (draft.cardId && !matchedCard) return
    if (matchedCard && !draft.cardId && !this.saving(draft)) {
      const existing = this.find({ anchor: draft.anchor, cardId: matchedCard.id })
      draft.cardId = matchedCard.id
      if (existing) {
        // find returns the most recent revision of the now shared target.
        if (this.find(draft) === existing) return this.discard(draft)
        this.discard(existing)
      }
    }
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
