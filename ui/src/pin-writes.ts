import { cardToUpsertInput } from './state.ts'
import type { ReadingCard, UpsertCardInput } from './state.ts'

type Patch = Partial<Pick<ReadingCard, 'title' | 'bodyMarkdown' | 'pin' | 'color' | 'anchors'>>
type Pending = {
  patch: Patch
  timer?: ReturnType<typeof setTimeout>
  saving?: Promise<void>
  failure?: { error: unknown }
}

// A card upsert sends the entire card. Overlay only dirty fields on fresh server data,
// so a delayed acknowledgement cannot undo a later edit or movement.
export function pinWrites(cards: Map<string, ReadingCard>, save: (input: UpsertCardInput) => Promise<ReadingCard>,
  refresh: () => void, report: (error: unknown) => void) {
  const pending = new Map<string, Pending>()
  function receive(card: ReadingCard) {
    const entry = pending.get(card.id)
    const updated = entry && card.sourceOrigin === 'local' ? { ...card, ...entry.patch } : card
    cards.set(card.id, updated)
    return updated
  }
  function discard(id: string) {
    clearTimeout(pending.get(id)?.timer)
    pending.delete(id)
  }
  async function write(id: string, entry: Pending) {
    while (pending.get(id) === entry) {
      clearTimeout(entry.timer)
      const card = cards.get(id)
      if (!card || card.sourceOrigin !== 'local') throw new Error('卡片不可写，未能保存草稿')
      const sent = entry.patch
      const saved = await save(cardToUpsertInput({ ...card, ...sent }))
      if (pending.get(id) !== entry) return
      if (sent === entry.patch) pending.delete(id)
      receive(saved)
      refresh()
    }
  }
  async function flushOne(id: string, strict = true): Promise<void> {
    const entry = pending.get(id)
    if (!entry) return
    clearTimeout(entry.timer)
    if (entry.failure) {
      const { error } = entry.failure
      entry.failure = undefined
      if (strict) throw error
    }
    if (!entry.saving) {
      entry.saving = write(id, entry).catch(error => {
        entry.failure = { error }
        throw error
      }).finally(() => { entry.saving = undefined })
    }
    try {
      await entry.saving
    } catch (error) {
      if (strict) entry.failure = undefined
      throw error
    }
  }
  function update(card: ReadingCard, patch: Patch, debounce = false) {
    if (card.sourceOrigin !== 'local') return
    const id = card.id
    const entry: Pending = pending.get(id) ?? { patch: {} }
    entry.patch = { ...entry.patch, ...patch }
    pending.set(id, entry)
    receive(cards.get(id) ?? card)
    clearTimeout(entry.timer)
    const run = () => { void flushOne(id, false).catch(report) }
    if (!entry.saving) {
      if (debounce) entry.timer = setTimeout(run, 450)
      else run()
    }
  }
  async function flush(strict = true) {
    const results = await Promise.allSettled([...pending.keys()].map(id => flushOne(id, strict)))
    for (const result of results) if (result.status === 'rejected') {
      if (strict) throw result.reason
      report(result.reason)
    }
  }
  return { receive, update, flushOne, flush, discard, dispose() { for (const id of pending.keys()) discard(id) } }
}
