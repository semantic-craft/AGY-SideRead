import { call } from './api.ts'
import { icon, swatches } from './icons.ts'
import { NoteDrafts, draftKey, fitsDraft, locateDraft, matchingNoteCard, serializeDraft } from './note-drafts.ts'
import type { DraftRecord, NoteDraft, NoteTarget } from './note-drafts.ts'
import { isColor, safeColor } from './state.ts'
import type { Color, FlowCardAnchorInput, ReadingCard } from './state.ts'

export type SelectedAnchorDraft = {
  anchor: FlowCardAnchorInput
  spannedBlockIds: string[]
  matchedCard?: ReadingCard
  startOffset?: number
}

type SelectionAction = (anchor: FlowCardAnchorInput, note?: string) => Promise<void>
export type InlineNoteActions = {
  docId: string
  chapterHref: string
  canAttach: boolean
  canMessage: boolean
  saveHighlightCard: (draft: SelectedAnchorDraft, color: Color, note?: string, pin?: boolean) => Promise<ReadingCard>
  removeCard: (id: string) => Promise<void>
  attachSelection: SelectionAction
  askSelection: SelectionAction
  copySelection: SelectionAction
  copyUnlocated: (anchor: FlowCardAnchorInput, note: string) => Promise<void>
  onError: (error: unknown) => void
}

// This optional tool isn't in api.ts's shared Tools map yet.
type DraftRequest = { op: 'list'; docId: string; offset?: number } |
  ({ op: 'upsert' } & DraftRecord) | { op: 'delete'; docId: string; draftKey: string }
type DraftResult = { ok: boolean; drafts?: DraftRecord[]; nextOffset?: number }
const callDrafts = call as unknown as (name: 'note_drafts', args: DraftRequest, signal?: AbortSignal) => Promise<DraftResult>
let unavailable = false

async function request(args: DraftRequest, signal?: AbortSignal) {
  if (unavailable) return
  try {
    return await callDrafts('note_drafts', args, signal)
  } catch (error) {
    if (/unknown tool|tool .*not found|no such tool|unsupported tool/i.test(String(error))) {
      unavailable = true
      deferred.clear()
      origins.clear()
    }
  }
}

const loadedDocs = new Set<string>()
// Before a complete scan we know the edited target, but not which row it owns.
const deferred = new Map<string, { draft: NoteDraft; op: 'upsert' | 'delete'; updatedAt: number }>()
type Blocks = readonly { blockId: string; text: string }[]
// A later scan may run in another chapter, or without a mounted editor.
const origins = new Map<string, Map<string, { blocks: Blocks; cards: readonly ReadingCard[] }>>()
// Keep the entire offset scan in the same queue as writes so rows cannot move between pages.
let io = Promise.resolve()
async function load(docId: string, signal?: AbortSignal) {
  if (signal?.aborted || unavailable || loadedDocs.has(docId)) return
  const rows: DraftRecord[] = []
  let offset = 0
  for (;;) {
    const page = await request({ op: 'list', docId, ...(offset && { offset }) }, signal)
    if (signal?.aborted || !Array.isArray(page?.drafts)) return
    rows.push(...page.drafts)
    if (!page.nextOffset) break
    if (!Number.isSafeInteger(page.nextOffset) || page.nextOffset <= offset) return
    offset = page.nextOffset
  }
  loadedDocs.add(docId)
  const changes = [...deferred].filter(([, change]) => change.draft.anchor.docId === docId)
  const deleted = changes.flatMap(([, change]) => change.op === 'delete' ? [change.draft] : [])
  const chapters = origins.get(docId)
  origins.delete(docId)
  drafts.hydrate(docId, rows, deleted, draft => {
    const origin = chapters?.get(draft.anchor.chapterHref)
    if (origin && locateDraft(draft, origin.blocks)) return matchingNoteCard(draft, origin.cards, origin.blocks)
  })
  for (const [key, { draft, op, updatedAt }] of changes) {
    deferred.delete(key)
    if (op === 'upsert') upsert(docId, draft, updatedAt)
  }
}

// A pane has one editor.
let pending: { draft: NoteDraft; timer: number; send: () => void } | undefined
function flush() {
  pending?.send()
}

function upsert(docId: string, draft: NoteDraft, updatedAt: number) {
  io = io.then(async () => {
    const key = drafts.keyFor(draft)
    if (!key) return
    const { chapterHref } = draft.anchor
    const payloadJson = serializeDraft(draft)
    if (fitsDraft(payloadJson)) await request({ op: 'upsert', docId, draftKey: key, chapterHref, updatedAt, payloadJson })
  })
}

const drafts: NoteDrafts = new NoteDrafts((op, draft, key) => {
  const { docId } = draft.anchor
  if (!docId || unavailable) return
  if (pending) {
    if (drafts.keyFor(pending.draft)) flush()
    else clearTimeout(pending.timer)
    pending = undefined
  }
  const updatedAt = Date.now()
  const send = () => {
    if (pending) clearTimeout(pending.timer)
    pending = undefined
    if (unavailable) return
    if (!loadedDocs.has(docId)) {
      deferred.set(draftKey(draft), { op, draft, updatedAt })
      // Retry behind the initial scan, independent of the chapter's abort signal.
      io = io.then(() => load(docId))
    } else if (op === 'upsert') upsert(docId, draft, updatedAt)
    else io = io.then(async () => { await request({ op, docId, draftKey: key }) })
  }
  if (op === 'delete') send()
  else pending = { draft, send, timer: setTimeout(send, 400) }
})

function targetFor({ anchor, matchedCard, startOffset }: SelectedAnchorDraft): NoteTarget {
  return { anchor, cardId: matchedCard?.id, startOffset }
}

export function mountInlineNotes(
  prose: HTMLElement, viewport: HTMLElement, actions: InlineNoteActions, signal: AbortSignal,
) {
  let blocks: Blocks = []
  let elements: ReadonlyMap<string, HTMLElement> = new Map()
  let cards: readonly ReadingCard[] = []
  let editor: { el: HTMLElement; target: NoteTarget; restore: (draft: NoteDraft) => void } | undefined
  const indicators: HTMLElement[] = []
  let canResume = true

  function clearIndicators() {
    for (const el of indicators) el.remove()
    indicators.length = 0
  }

  function close() {
    flush()
    editor?.el.remove()
    editor = undefined
  }

  globalThis.window?.addEventListener('pagehide', flush, { signal })
  if (!loadedDocs.has(actions.docId)) {
    io = io.then(() => load(actions.docId, signal))
    void io.then(() => {
      if (loadedDocs.has(actions.docId) && !signal.aborted && blocks.length) sync(blocks, elements, cards)
    })
  }
  signal.addEventListener('abort', () => {
    close()
    clearIndicators()
  }, { once: true })

  function unlocated(draft: NoteDraft) {
    const el = document.createElement('details')
    el.className = 'note-card note-unlocated'
    el.innerHTML = `<summary>未定位草稿 · <span></span></summary>
      <blockquote></blockquote><div class="draft-text"></div>
      <div class="note-action-group">
        <button type="button" class="tb-btn" data-discard>放弃草稿</button>
        <button type="button" class="tb-btn is-primary" data-copy-note>复制原文和感想</button>
      </div>`
    el.querySelector('summary span')!.textContent = draft.text.trim() || draft.anchor.quote.exact
    el.querySelector('blockquote')!.textContent = draft.anchor.quote.exact
    el.querySelector('.draft-text')!.textContent = draft.text
    const copy = el.querySelector<HTMLButtonElement>('[data-copy-note]')!
    copy.onclick = async () => {
      try {
        await actions.copyUnlocated(draft.anchor, draft.text)
        copy.textContent = '已复制'
      } catch (error) {
        if (!signal.aborted) actions.onError(error)
      }
    }
    el.querySelector<HTMLButtonElement>('[data-discard]')!.onclick = () => {
      drafts.discard(draft)
      render()
    }
    prose.prepend(el)
    indicators.push(el)
  }

  function render() {
    clearIndicators()
    for (const draft of drafts.chapter(actions.docId, actions.chapterHref)) {
      const { anchor } = draft
      // Keep an open selection's target stable if its highlight arrives later.
      const activeSelection = editor && !editor.target.cardId && drafts.find(editor.target) === draft
      const selection = drafts.resolve(draft, activeSelection ? [] : cards, blocks)
      if (drafts.find(draft) !== draft) continue // resolve may have merged duplicate entries
      if (selection && editor && drafts.find(editor.target) === draft) {
        editor.restore(draft)
        continue
      }
      const block = elements.get(anchor.startBlockId)
      if (!selection || !block) {
        unlocated(draft)
        continue
      }
      const saving = drafts.saving(draft)
      const marker = document.createElement('button')
      marker.type = 'button'
      marker.className = 'card-beacon draft-marker'
      marker.disabled = saving
      marker.textContent = saving ? '保存中' : '草稿'
      marker.title = '继续写边注 · ' + anchor.quote.exact.slice(0, 48)
      marker.setAttribute('aria-label', marker.title)
      marker.onclick = event => {
        event.preventDefault()
        event.stopPropagation()
        open(selection)
      }
      block.append(marker)
      indicators.push(marker)
    }
  }

  function sync(
    slices: typeof blocks, byId: typeof elements, currentCards: typeof cards,
  ) {
    blocks = slices
    elements = byId
    cards = currentCards
    if (editor?.target.cardId && !matchingNoteCard(editor.target, cards, blocks)) close()
    // Some chapters load their cards in multiple batches. Wait for the most recent
    // draft's card, without replacing an editor that the reader has already opened.
    if (canResume) {
      const latest = drafts.chapter(actions.docId, actions.chapterHref)[0]
      const selection = latest && !drafts.saving(latest) && drafts.resolve(latest, cards, blocks)
      if (selection) return open(selection, true)
    }
    render()
  }

  // Toolbar and editor writes must resolve the same passage against the latest cards.
  async function write(
    selection: SelectedAnchorDraft, operation: 'save-note' | 'mark' | 'remove',
    persist: (current: SelectedAnchorDraft) => Promise<unknown>,
  ) {
    const target = targetFor(selection)
    const result = await drafts.write(target, operation, () => {
      const matchedCard = matchingNoteCard(target, cards, blocks)
      if (target.cardId && !matchedCard) throw new Error('原卡片或选段已变化，请重新核对原文')
      return persist({ ...selection, matchedCard })
    })
    if (!result) throw new Error('这一处选段正在保存，请稍后再试')
  }

  async function mark(selection: SelectedAnchorDraft, persist: (current: SelectedAnchorDraft) => Promise<unknown>) {
    try {
      await write(selection, 'mark', persist)
    } finally {
      if (!signal.aborted) render()
    }
  }

  function open(selection: SelectedAnchorDraft, passive = false) {
    const { anchor, matchedCard: card } = selection
    const block = elements.get(anchor.startBlockId)
    if (!block) return
    const target = targetFor(selection)
    const previous = drafts.find(target)
    if (drafts.saving(target) || (previous && !locateDraft(previous, blocks))) return
    canResume = false
    if (!passive) getSelection()?.removeAllRanges()
    close()
    const el = document.createElement('div')
    el.className = 'note-card'
    let color = previous?.color ?? safeColor(card?.color)
    el.innerHTML = `<div class="note-card-head"><span>边注 · ${icon('note', 12)} <span data-note-block></span></span>
      <div class="swatches">${swatches(color)}
        <button type="button" class="tb-btn" data-promote-pin title="保存并钉住">${icon('pin', 12)}钉住</button>
        <button type="button" class="tb-btn" data-close aria-label="收起边注" title="收起边注">${icon('close', 13)}</button>
      </div></div>
      <textarea rows="2" class="note-body" aria-label="笔记内容" placeholder="写下笔记…"></textarea>
      <div class="note-actions"><div class="note-action-group">
        ${card ? `<button type="button" class="tb-btn" data-remove>${icon('trash', 12)}删除</button>` : ''}
        <button type="button" class="tb-btn" data-discard>放弃草稿</button>
        ${actions.canMessage ? `<button type="button" class="tb-btn" data-ask>${icon('chat', 12)}直接提问</button>` : ''}
      </div><div class="note-action-group">
        ${actions.canAttach ? `<button type="button" class="tb-btn is-active" data-attach>${icon('clip', 12)}附到对话</button>` : ''}
        <button type="button" class="tb-btn" data-copy-note title="复制原文、出处和感想">复制</button>
        <button type="button" class="tb-btn is-primary" data-save>保存笔记</button>
      </div></div>`
    const text = el.querySelector('textarea')!
    const discard = el.querySelector<HTMLButtonElement>('[data-discard]')!
    const label = el.querySelector<HTMLElement>('[data-note-block]')!
    const buttons = el.querySelectorAll('button')
    text.value = previous?.text ?? card?.bodyMarkdown ?? ''
    function status(dirty: boolean) {
      discard.hidden = !dirty
      label.textContent = dirty ? '未保存' : '笔记'
    }
    status(Boolean(previous))

    function selectColor(next: Color) {
      color = next
      for (const dot of el.querySelectorAll<HTMLButtonElement>('[data-color]')) {
        dot.classList.toggle('is-selected', dot.dataset.color === color)
        dot.setAttribute('aria-pressed', String(dot.dataset.color === color))
      }
    }
    let touched = Boolean(previous)
    editor = { el, target, restore(draft) {
      if (touched) return
      touched = true
      text.value = draft.text
      selectColor(draft.color)
      status(true)
    } }
    function edit() {
      touched = true
      const dirty = text.value !== (card?.bodyMarkdown ?? '') || color !== safeColor(card?.color)
      if (dirty) {
        const { docId, chapterHref } = anchor
        if (docId && !unavailable && !loadedDocs.has(docId)) {
          let chapters = origins.get(docId)
          if (!chapters) origins.set(docId, chapters = new Map())
          chapters.set(chapterHref, { blocks, cards })
        }
        drafts.edit(target, text.value, color)
      } else {
        const draft = drafts.find(target)
        if (draft) drafts.discard(draft)
      }
      status(dirty)
    }
    text.oninput = edit

    el.onclick = async event => {
      const button = event.target instanceof Element ? event.target.closest('button') : null
      if (!button || button.disabled) return
      const revision = drafts.find(target)
      if (button.hasAttribute('data-close') || button === discard) {
        if (button === discard && revision) drafts.discard(revision)
        close()
        render()
        return
      }
      if (isColor(button.dataset.color)) {
        selectColor(button.dataset.color)
        edit()
        return
      }
      const pin = button.hasAttribute('data-promote-pin')
      const save = pin || button.hasAttribute('data-save')
      const remove = button.hasAttribute('data-remove') && card
      for (const control of buttons) control.disabled = true
      text.readOnly = Boolean(save || remove)
      try {
        if (save || remove) {
          if (remove) await write(selection, 'remove', () => actions.removeCard(remove.id))
          else await write(selection, 'save-note', current => actions.saveHighlightCard(current, color, text.value, pin))
          if (editor?.el === el) close()
        } else if (button.hasAttribute('data-copy-note')) {
          await actions.copySelection(anchor, text.value)
          button.textContent = '已复制'
          window.setTimeout(() => { button.textContent = '复制' }, 900)
        } else if (button.hasAttribute('data-attach')) await actions.attachSelection(anchor, text.value)
        else if (button.hasAttribute('data-ask')) await actions.askSelection(anchor, text.value)
      } catch (error) {
        if (!signal.aborted) actions.onError(error)
      } finally {
        text.readOnly = false
        for (const control of buttons) control.disabled = false
        if ((save || remove) && !signal.aborted) render()
      }
    }
    const container = block.closest('.sr-table-wrap, pre') ?? block
    if (container.tagName === 'LI') container.append(el)
    else container.after(el)
    render()
    if (!passive) {
      text.focus({ preventScroll: true })
      if (el.getBoundingClientRect().bottom > viewport.getBoundingClientRect().bottom) {
        el.scrollIntoView({ block: 'nearest' })
      }
    }
  }

  return { open, sync, mark }
}
