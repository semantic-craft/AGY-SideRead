import assert from 'node:assert/strict'
import { test } from 'node:test'
import { setImmediate as settle } from 'node:timers/promises'
import { app } from '../src/api.ts'
import { mountInlineNotes } from '../src/inline-notes.ts'
import { NoteDrafts, draftKey, locateDraft, matchingNoteCard, parseDraft, serializeDraft } from '../src/note-drafts.ts'
import { passageSession } from '../src/passages.ts'
import { buildCrossBlockQuote, textQuote } from '../src/highlights.ts'

function target(docId = 'pdf:1', chapterHref = 'page:1', start = 0, line = '选择也是判断') {
  return {
    anchor: { docId, chapterHref, kind: 'flow', startBlockId: 'b1', quote: textQuote(line, start, start + 2) },
    startOffset: start,
  }
}

test('the 13th PDF evicts the first search but never the inline note in that pane', () => {
  const notes = new NoteDrafts()
  const first = passageSession('pdf:1')
  first.query = '选择'
  const a = notes.edit(target(), '我的想法', 'sage')
  for (let i = 2; i <= 13; i++) passageSession('pdf:' + i)
  assert.equal(passageSession('pdf:1').query, '')
  assert.deepEqual(notes.chapter('pdf:1', 'page:1'), [a])
  assert.equal(new NoteDrafts().find(target()), undefined)
})

test('drafts follow the passage, independently of format, page, editor focus and other books', () => {
  const notes = new NoteDrafts()
  for (const id of ['pdf:1', 'zotero:EPUB', 'md:1']) {
    const first = notes.edit(target(id), id, 'sage')
    const second = notes.edit(target(id, 'page:1', 2), '另一处', 'sky')
    notes.edit(target(id, 'page:2'), '另一页', 'rose')
    assert.deepEqual(notes.chapter(id, 'page:1'), [second, first])
    assert.equal(notes.find(target(id)), first)
    assert.deepEqual(notes.chapter(id, 'page:1'), [second, first])
    const revised = notes.edit(target(id), '继续写', 'rose')
    assert.deepEqual(notes.chapter(id, 'page:1'), [revised, second])
    notes.discard(revised)
    assert.deepEqual(notes.chapter(id, 'page:1'), [second])
    assert.equal(notes.find(target(id, 'page:2')).text, '另一页')
  }
})

test('a delayed save can only clear the exact revision submitted', () => {
  const notes = new NoteDrafts()
  const edited = { ...target(), cardId: 'card-1' }
  const old = notes.edit(edited, '保存时的内容', 'sage')
  const fresh = notes.edit(edited, '后续输入', 'sky')
  notes.discard(old)
  assert.equal(notes.find(edited), fresh)
  assert.equal(notes.find({ ...target(), cardId: 'other' }), undefined)
  notes.discard(fresh)
  assert.deepEqual(notes.chapter('pdf:1', 'page:1'), [])
})

test('identical words even with identical surrounding context retain distinct offsets', () => {
  const notes = new NoteDrafts()
  const line = '字'.repeat(120)
  const one = target('md:1', 'document.md', 44, line)
  const two = target('md:1', 'document.md', 60, line)
  assert.deepEqual(one.anchor.quote, two.anchor.quote)
  const a = notes.edit(one, 'first', 'rose')
  const b = notes.edit(two, 'second', 'sky')
  assert.equal(notes.find(one), a)
  assert.equal(notes.find(two), b)
  assert.deepEqual(locateDraft(a, [{ blockId: 'b1', text: line }]), ['b1'])
  assert.equal(locateDraft({ ...a, startOffset: undefined }, [{ blockId: 'b1', text: line }]), undefined)
})

test('cross-block drafts require the original range, not a similar paragraph or fragments', () => {
  const source = ['引文🙂从这里', '并不省略中间', '到这里结束'].map((text, i) => ({ blockId: 'b' + (i + 1), text }))
  const a = target()
  a.startOffset = 2
  a.anchor.endBlockId = 'b3'
  a.anchor.quote = buildCrossBlockQuote(source, 2, 3)
  const draft = new NoteDrafts().edit(a, '感想', 'amber')
  assert.deepEqual(locateDraft(draft, source), ['b1', 'b2', 'b3'])
  assert.equal(locateDraft(draft, [source[0], source[2]]), undefined)
  assert.equal(locateDraft(draft, [source[0], { ...source[1], text: '替换中间' }, source[2]]), undefined)
  assert.equal(locateDraft(draft, source.map(b => ({ ...b, blockId: 'moved-' + b.blockId }))), undefined)
  assert.equal(locateDraft(draft, []), undefined)
  assert.equal(draft.text, '感想')
})

function savedCard(target, id = 'saved') {
  return { id, sourceOrigin: 'local', anchors: [target.anchor] }
}

test('only the passage being saved is busy, and repeated submits cannot create duplicate cards', async () => {
  const notes = new NoteDrafts()
  const other = target('pdf:1', 'page:1', 2)
  const a = notes.edit(target(), 'A', 'amber')
  const b = notes.edit(other, 'B', 'rose')
  const gate = Promise.withResolvers()
  const pending = notes.write(a, 'save-note', () => gate.promise)
  assert.equal(notes.saving(target()), true)
  assert.equal(notes.saving(other), false)
  assert.equal(await notes.write(target(), 'save-note', () => assert.fail('duplicate submit')), false)
  assert.equal(notes.find(other), b)
  gate.resolve()
  assert.equal(await pending, true)
  assert.equal(notes.saving(target()), false)
  assert.deepEqual(notes.chapter('pdf:1', 'page:1'), [b])
})

test('save errors keep the exact draft and allow retry', async () => {
  const notes = new NoteDrafts()
  const draft = notes.edit(target(), 'keep', 'sage')
  await assert.rejects(notes.write(target(), 'save-note', () => Promise.reject(new Error('save failed'))), /save failed/)
  assert.equal(notes.find(target()), draft)
  assert.equal(notes.saving(target()), false)
  await notes.write(target(), 'save-note', async () => savedCard(draft))
  assert.equal(notes.find(target()), undefined)
})

test('a later highlight binds only to the selected occurrence and never reorders the drafts', () => {
  const line = '甲选择乙选择'
  const blocks = [{ blockId: 'b1', text: line }]
  const a = target('md:1', 'document.md', 1, line)
  const b = target('md:1', 'document.md', 4, line)
  const card = savedCard(a)
  const notes = new NoteDrafts()
  const first = notes.edit(a, '第一处', 'sky')
  const second = notes.edit(b, '第二处', 'rose')
  assert.equal(matchingNoteCard(a, [card], blocks), card)
  assert.equal(matchingNoteCard(b, [card], blocks), undefined)
  assert.equal(notes.resolve(first, [card], blocks).matchedCard, card)
  assert.equal(notes.resolve(second, [card], blocks).matchedCard, undefined)
  assert.equal(notes.find({ ...a, cardId: card.id }), first)
  notes.hydrate('md:1', [record({ ...a, text: 'older', color: 'sky' })])
  assert.deepEqual(notes.chapter('md:1', 'document.md'), [second, first])
  assert.equal(notes.find(b), second)
})

test('a missing, read-only or re-anchored card leaves an edit unlocated until its actual card is available', () => {
  const blocks = [{ blockId: 'b1', text: '选择也是判断' }]
  const notes = new NoteDrafts()
  const card = savedCard(target())
  const a = notes.edit({ ...target(), cardId: card.id }, 'unpublished', 'sky')
  for (const cards of [[], [savedCard(target('pdf:1', 'page:1', 2))], [savedCard(target(), 'new')],
    [{ ...card, sourceOrigin: 'zotero-readonly' }], [{ ...card, anchors: [...card.anchors, target().anchor] }]]) {
    assert.equal(notes.resolve(a, cards, blocks), undefined)
    assert.equal(notes.find(a), a)
  }
  assert.equal(notes.resolve(a, [card], blocks).matchedCard, card)
  assert.equal(a.text, 'unpublished')
})

test('a highlight and a note cannot race on the same passage in either order', async () => {
  for (const first of ['mark', 'save-note']) {
    const notes = new NoteDrafts()
    const draft = notes.edit(target(), '我的文字', 'sky')
    const gate = Promise.withResolvers()
    const pending = notes.write(target(), first, () => gate.promise)
    const other = first === 'mark' ? 'save-note' : 'mark'
    assert.equal(await notes.write(target(), other, () => assert.fail('overlapping write')), false)
    gate.resolve()
    assert.equal(await pending, true)
    assert.equal(notes.find(target()), first === 'mark' ? draft : undefined)
  }
})

function record(draft) {
  const { docId, chapterHref } = draft.anchor
  return { docId, chapterHref, draftKey: draftKey(draft), payloadJson: JSON.stringify(draft), updatedAt: 42 }
}

test('keys normalize single blocks and distinguish repeated selections, books and cards', () => {
  const a = target()
  const key = draftKey(a)
  const anchor = { ...a.anchor, endBlockId: 'b1', quote: { ...a.anchor.quote, prefix: '' } }
  assert.equal(draftKey({ anchor, startOffset: 0, text: 'edited' }), key)
  for (const b of [target('other'), { anchor }, { anchor, startOffset: 1 }, { ...a, cardId: 'c' },
    { ...a, anchor: { ...anchor, endBlockId: 'b2' } }]) assert.notEqual(draftKey(b), key)
  assert.equal(draftKey({ ...a, cardId: 'c' }), draftKey({ anchor, cardId: 'c' }))
})

test('draft JSON round trips including PDF metadata and rejects malformed anchors and colors', () => {
  const draft = { ...target(), cardId: 'card', text: '🙂\n<hello>', color: 'sky' }
  Object.assign(draft.anchor, { pageIndex: 0, pageLabel: 'i', endBlockId: 'b2' })
  assert.deepEqual(parseDraft(serializeDraft(draft)), draft)
  assert.equal(parseDraft(JSON.stringify({ ...draft, text: '字'.repeat(11000) })), undefined)
  for (const raw of ['{', 'null', ...[{ startOffset: -1 }, { text: 7 }, { color: 'url(x)' },
    { anchor: { ...draft.anchor, quote: { exact: [] } } }, { anchor: { ...draft.anchor, kind: 'pdf-rect' } },
  ].map(patch => JSON.stringify({ ...draft, ...patch }))]) assert.equal(parseDraft(raw), undefined)
})

test('hydration keeps local revisions first, rejects mismatched rows and never echoes writes', () => {
  const notes = new NoteDrafts(() => assert.fail('unexpected write'))
  const draft = { ...target(), text: 'disk', color: 'sky' }
  const row = record(draft)
  notes.hydrate('pdf:1', [null, { ...row, payloadJson: '{' }, { ...row, draftKey: 'wrong' },
    { ...row, chapterHref: 'chapter' }, { ...row, docId: 'other' }, record({ ...draft, ...target('other') })])
  assert.equal(notes.find(target()), undefined)
  assert.equal(notes.find(target('other')), undefined)
  notes.hydrate('pdf:1', [row, row])
  assert.deepEqual(notes.chapter('pdf:1', 'page:1'), [draft])
  const local = new NoteDrafts()
  const current = local.edit(target(), 'typing', 'rose')
  const second = { ...draft, ...target('pdf:1', 'page:1', 2) }
  local.hydrate('pdf:1', [row, record(second)])
  assert.deepEqual(local.chapter('pdf:1', 'page:1'), [current, second])
  assert.equal(local.find(target()), current)
})

test('only discard and a successful save of the current revision delete persisted edits', async () => {
  const events = []
  const notes = new NoteDrafts((op, draft) => events.push([op, draft.text]))
  const first = notes.edit(target(), 'first', 'sage')
  const pending = Promise.withResolvers()
  const saving = notes.write(first, 'save-note', () => pending.promise)
  const next = notes.edit(target(), 'next', 'sky')
  pending.resolve()
  await saving
  await assert.rejects(notes.write(next, 'save-note', async () => { throw Error('offline') }), /offline/)
  assert.deepEqual(events, [['upsert', 'first'], ['upsert', 'next']])
  await notes.write(next, 'save-note', async () => savedCard(next))
  notes.discard(notes.edit(target(), 'last', 'rose'))
  assert.deepEqual(events.slice(2), [['delete', 'next'], ['upsert', 'last'], ['delete', 'last']])
})

function paneFixture(t, a, cards = [], onUnlocated = () => assert.fail('unexpected unlocated draft')) {
  const textarea = {}
  const discard = {}
  let editor
  globalThis.Element = class {
    dataset = {}
    closest() { return this }
    hasAttribute(name) { return name === 'data-save' }
  }
  globalThis.window = new EventTarget()
  globalThis.document = { createElement: () => ({
    querySelector: s => s === 'textarea' ? textarea : s === '[data-discard]' ? discard : {},
    querySelectorAll: () => [], remove() {}, setAttribute() {},
  }) }
  t.after(() => { delete globalThis.document; delete globalThis.window; delete globalThis.Element })
  function mount(current = a, highlights = cards) {
    delete textarea.value
    const controller = new AbortController()
    const actions = { ...current.anchor, saveHighlightCard: async () => highlights[0] }
    const notes = mountInlineNotes({ prepend: () => onUnlocated(discard.onclick) }, {}, actions, controller.signal)
    const block = { closest() {}, after(el) { editor = el }, append() {} }
    notes.sync([{ blockId: 'b1', text: '选择也是判断' }], new Map([['b1', block]]), highlights)
    t.after(() => controller.abort())
    return {
      abort: () => controller.abort(), save: () => editor.onclick({ target: new Element() }),
      open: () => notes.open(highlights.length ? { anchor: current.anchor, matchedCard: highlights[0] } : current, true),
    }
  }
  function input(value) {
    textarea.value = value
    textarea.oninput()
  }
  return { mount, textarea, input }
}

test('mount loads paged drafts once, debounces input and orders deletes after flushed edits', async t => {
  const calls = []
  const slowWrite = Promise.withResolvers()
  const a = target('mount')
  const draft = { ...a, text: 'restored', color: 'amber' }
  t.mock.method(app, 'callServerTool', async ({ name, arguments: args }) => {
    calls.push({ name, ...args })
    if (args.op === 'upsert' && JSON.parse(args.payloadJson).text === 'last') await slowWrite.promise
    const page = args.offset ? { drafts: [record(draft)] } : { drafts: [], nextOffset: 1 }
    return { content: [], structuredContent: { ok: true, ...page } }
  })
  const { mount, textarea, input } = paneFixture(t, a)
  const pane = mount()
  await settle()
  assert.equal(textarea.value, 'restored')
  assert.deepEqual(calls.map(c => [c.name, c.op, c.docId, c.offset]), [
    ['sideread_app_note_drafts', 'list', 'mount', undefined], ['sideread_app_note_drafts', 'list', 'mount', 1],
  ])
  t.mock.timers.enable({ apis: ['setTimeout'] })
  for (const value of ['one', 'two']) {
    input(value)
    t.mock.timers.tick(200)
  }
  await settle()
  assert.equal(calls.length, 2)
  t.mock.timers.tick(200)
  await settle()
  assert.equal(JSON.parse(calls[2].payloadJson).text, 'two')
  input('hidden')
  window.dispatchEvent(new Event('pagehide'))
  await settle()
  assert.equal(JSON.parse(calls[3].payloadJson).text, 'hidden')
  input('last')
  pane.abort()
  await settle()
  assert.equal(JSON.parse(calls[4].payloadJson).text, 'last')
  const again = mount()
  input('')
  again.abort()
  t.mock.timers.tick(500)
  await settle()
  assert.equal(calls.length, 5)
  slowWrite.resolve()
  await settle()
  assert.deepEqual(calls.slice(2).map(c => c.op), ['upsert', 'upsert', 'upsert', 'delete'])
  for (const call of calls.slice(2)) assert.equal(call.draftKey, record(draft).draftKey)
})

function draftStore(t, rows, before = async () => {}, pageSize = 100) {
  const writes = []
  t.mock.method(app, 'callServerTool', async ({ name, arguments: args }) => {
    const offset = args.offset ?? 0
    const book = rows.filter(row => row.docId === args.docId)
    const drafts = book.slice(offset, offset + pageSize)
    const nextOffset = offset + pageSize < book.length ? offset + pageSize : undefined
    await before(args.op)
    if (args.op !== 'list') {
      writes.push([name, args.op, args.docId, args.draftKey])
      const index = rows.findIndex(row => row.draftKey === args.draftKey)
      if (index >= 0) rows.splice(index, 1)
      if (args.op === 'upsert') {
        rows.push(args)
        rows.sort((a, b) => b.updatedAt - a.updatedAt)
        rows.splice(100)
      }
    }
    return { content: [], structuredContent: { ok: true, drafts, nextOffset } }
  })
  return writes
}

for (const late of [false, true]) {
  test(`discarding a ${late ? 'late' : 'restored'} unlocated draft keeps the new selection on its passage`, async t => {
    const a = target(t.name)
    const draft = { ...a, text: 'old', color: 'sky', cardId: 'missing' }
    const rows = [{ ...record(draft), draftKey: draftKey(a) }]
    const list = Promise.withResolvers()
    draftStore(t, rows, op => op === 'list' && list.promise)
    let discardOld
    const { mount, input } = paneFixture(t, a, [], discard => { discardOld = discard })
    const pane = mount()
    if (!late) list.resolve()
    await settle()
    pane.open()
    input('new')
    if (late) list.resolve()
    await settle()
    discardOld()
    pane.abort()
    await settle()
    const restored = new NoteDrafts()
    restored.hydrate(t.name, rows)
    assert.equal(rows.length, 1)
    assert.equal(restored.find(a)?.text, 'new')
  })
}

for (const mode of ['switch books', 'retry list', 'clear and unmount', 'clear']) {
  test(`${mode} during list preserves the old card's row`, async t => {
    const a = target(t.name)
    const old = { ...a, cardId: 'missing', text: 'old', color: 'sky' }
    const row = { ...record(old), draftKey: draftKey(a) }
    const rows = [row]
    const list = Promise.withResolvers()
    let first = true
    const writes = draftStore(t, rows, op => {
      if (op === 'list' && first) {
        first = false
        return list.promise
      }
    })
    const { mount, input } = paneFixture(t, a, [], () => {})
    const pane = mount()
    await settle()
    pane.open()
    input('new')
    const clear = mode.startsWith('clear')
    if (clear) input('')
    if (mode === 'retry list') {
      list.reject(Error('offline'))
      await settle()
      window.dispatchEvent(new Event('pagehide'))
    } else {
      if (mode !== 'clear') pane.abort()
      if (mode === 'switch books') mount(target('other book'), [])
      list.resolve()
    }
    await settle()
    assert.deepEqual(writes, clear ? [] : [['sideread_app_note_drafts', 'upsert', t.name, draftKey(a) + '#1']])
    const fresh = new NoteDrafts()
    fresh.hydrate(t.name, rows)
    assert.deepEqual(fresh.find(old), old)
    assert.equal(fresh.find(a)?.text, clear ? undefined : 'new')
  })
}

for (const action of ['clear', 'save', 'edit']) {
  test(`${action} on a highlight before switching chapters uses the original passage row`, async t => {
    const a = target(t.name)
    const card = savedCard(a)
    const row = record({ ...a, text: 'disk', color: 'sky' })
    const others = Array.from({ length: 99 }, (_, i) =>
      record({ ...target(t.name, 'other:' + i), text: String(i), color: 'amber' }))
    const rows = [row, ...others]
    const list = Promise.withResolvers()
    const writes = draftStore(t, rows, op => op === 'list' && list.promise)
    const { mount, input } = paneFixture(t, a, [card])
    const pane = mount()
    await settle()
    pane.open()
    input('new')
    if (action === 'clear') input('')
    if (action === 'save') await pane.save()
    pane.abort()
    mount(target(t.name, 'page:2'), [])
    list.resolve()
    await settle()
    const editing = action === 'edit'
    assert.deepEqual(writes, [['sideread_app_note_drafts', editing ? 'upsert' : 'delete', t.name, row.draftKey]])
    assert.deepEqual(rows.slice(editing ? 1 : 0), others)
    const fresh = new NoteDrafts()
    fresh.hydrate(t.name, rows)
    assert.deepEqual(fresh.chapter(t.name, a.anchor.chapterHref),
      editing ? [{ ...a, cardId: card.id, text: 'new', color: 'amber' }] : [])
  })
}

for (const bound of [false, true]) {
  for (const mode of ['queued', 'failed', 'remounted']) {
    test(`late ${bound ? 'bound' : 'passage'} draft at capacity: ${mode} upsert`, async t => {
      const a = target(t.name)
      const card = savedCard(a)
      const draft = { ...a, text: 'disk', color: 'sky' }
      const row = record(draft)
      if (bound) row.payloadJson = serializeDraft({ ...draft, cardId: card.id })
      const others = Array.from({ length: 99 }, (_, i) =>
        record({ ...target(t.name, 'page:' + (i + 2)), text: String(i), color: 'amber' }))
      const rows = [row, ...others]
      const list = Promise.withResolvers()
      draftStore(t, rows, op => {
        if (op === 'list') return list.promise
        if (mode === 'failed' && op === 'upsert') throw Error('offline')
      })
      const { mount, input } = paneFixture(t, a, [card])
      const pane = mount()
      await settle()
      pane.open()
      input('new')
      if (mode === 'queued') window.dispatchEvent(new Event('pagehide'))
      if (mode === 'remounted') pane.abort()
      list.resolve()
      await settle()
      if (mode !== 'remounted') pane.abort()
      const again = mode === 'remounted' ? mount() : undefined
      await settle()
      assert.equal(rows[0].draftKey, row.draftKey)
      assert.deepEqual(rows.slice(1), others)
      const restored = new NoteDrafts()
      restored.hydrate(t.name, rows)
      assert.equal(restored.chapter(t.name, a.anchor.chapterHref)[0]?.text, mode === 'failed' ? 'disk' : 'new')
      if (again) {
        await again.save()
        await settle()
        const fresh = new NoteDrafts()
        fresh.hydrate(t.name, rows)
        assert.deepEqual(fresh.chapter(t.name, a.anchor.chapterHref), [])
        assert.deepEqual(rows, others)
      }
    })
  }
}

for (const [action, highlight, bound = false] of [
  ['restore', false], ['restore', true], ['clear', true], ['clear', false],
  ['save', true], ['edit', true], ['edit', true, true],
]) {
  test(`late ${bound ? 'bound' : 'passage'} draft: ${action} on ${highlight ? 'highlight' : 'selection'}`, async t => {
    const a = target(t.name)
    const card = savedCard(a)
    const draft = { ...a, text: 'disk', color: 'sky' }
    const row = record(draft)
    if (bound) row.payloadJson = serializeDraft({ ...draft, cardId: card.id })
    const rows = [row]
    const list = Promise.withResolvers()
    draftStore(t, rows, op => op === 'list' && list.promise)
    const { mount, textarea, input } = paneFixture(t, a, highlight ? [card] : [])
    const pane = mount()
    await settle()
    pane.open()
    if (action !== 'restore') input('newer')
    if (action === 'clear') input('')
    if (action === 'save') await pane.save()
    list.resolve()
    await settle()
    if (action === 'restore') return assert.equal(textarea.value, 'disk')
    const editing = action === 'edit'
    if (editing) assert.equal(textarea.value, 'newer')
    pane.abort()
    await settle()
    mount()
    assert.equal(textarea.value, editing ? 'newer' : undefined)
    if (editing) {
      assert.deepEqual(rows.map(r => r.draftKey), [row.draftKey])
      assert.deepEqual(parseDraft(rows[0].payloadJson), { ...draft, cardId: card.id, text: 'newer', color: 'amber' })
      input('')
      await settle()
    }
    assert.equal(rows.length, 0)
  })
}

test('discard after retry removes both the newer card row and its stale bound passage row', async t => {
  const a = target(t.name)
  const card = savedCard(a)
  const draft = { ...a, cardId: card.id, text: 'old', color: 'amber' }
  const rows = [record({ ...draft, text: 'new' }), { ...record(draft), draftKey: draftKey(a) }]
  draftStore(t, rows)
  const { mount, textarea, input } = paneFixture(t, a, [card])
  mount()
  await settle()
  assert.equal(textarea.value, 'new')
  assert.deepEqual(rows.map(row => row.draftKey), [draftKey(draft)])
  input('')
  await settle()
  const fresh = new NoteDrafts()
  fresh.hydrate(t.name, rows)
  assert.equal(fresh.find(draft), undefined)
})

test('deleting the first row while paging does not skip the next draft', async t => {
  const a = target('paging')
  const rows = [a, target('paging', 'page:1', 2)].map((p, i) => record({ ...p, text: String(i), color: 'sky' }))
  const list = Promise.withResolvers()
  draftStore(t, rows, op => op === 'list' && list.promise, 1)
  const { mount, input, textarea } = paneFixture(t, a)
  const pane = mount()
  await settle()
  pane.open()
  input('typing')
  input('')
  await settle()
  list.resolve()
  await settle()
  pane.abort()
  mount()
  assert.equal(textarea.value, '1')
})

test('remount during a slow delete never restores a discarded draft', async t => {
  const a = target('discard')
  const rows = [record({ ...a, text: 'discarded', color: 'sky' })]
  const list = Promise.withResolvers()
  const deletion = Promise.withResolvers()
  draftStore(t, rows, op => op === 'list' ? list.promise : deletion.promise)
  const { mount, textarea, input } = paneFixture(t, a)
  const pane = mount()
  await settle()
  pane.open()
  input('typing')
  input('')
  pane.abort()
  const again = mount()
  list.resolve()
  await settle()
  const during = textarea.value
  deletion.resolve()
  await settle()
  again.abort()
  mount()
  assert.equal(rows.length, 0)
  assert.deepEqual([during, textarea.value], [undefined, undefined])
})

test('binding a highlight at capacity preserves all 100 keys, edit times and their order', async t => {
  const a = target('full', 'page:10')
  const rows = Array.from({ length: 100 }, (_, i) => ({
    ...record({ ...target('full', 'page:' + (100 - i)), text: String(100 - i), color: 'amber' }), updatedAt: 100 - i,
  }))
  const original = rows.slice()
  draftStore(t, rows)
  const { mount, textarea, input } = paneFixture(t, a, [savedCard(a)])
  mount()
  await settle()
  assert.equal(textarea.value, '10')
  assert.equal(rows.length, 100)
  assert.deepEqual(rows, original)
  input('edited')
  window.dispatchEvent(new Event('pagehide'))
  await settle()
  assert.equal(rows[0].draftKey, draftKey(a))
  assert.equal(JSON.parse(rows[0].payloadJson).text, 'edited')
  const fresh = new NoteDrafts()
  fresh.hydrate('full', rows)
  const [edited] = fresh.chapter('full', 'page:10')
  const blocks = [{ blockId: 'b1', text: '选择也是判断' }]
  assert.equal(fresh.resolve(edited, [savedCard(a, 'replacement')], blocks), undefined)
  assert.equal(fresh.resolve(edited, [savedCard(a)], blocks).matchedCard.id, 'saved')
  input('')
  await settle()
  assert.deepEqual(rows, original.filter(row => row.draftKey !== draftKey(a)))
})

test('an aborted load retries on remount and an unknown tool disables further requests', async t => {
  const calls = []
  t.mock.method(app, 'callServerTool', async ({ arguments: args }) => {
    calls.push(args.docId)
    return { isError: true, content: [{ type: 'text', text: 'Unknown tool: sideread_app_note_drafts' }] }
  })
  globalThis.window = new EventTarget()
  t.after(() => { delete globalThis.window })
  for (const [i, docId] of ['cancel', 'cancel', 'other'].entries()) {
    const controller = new AbortController()
    mountInlineNotes({}, {}, { docId }, controller.signal)
    if (i > 0) await settle()
    controller.abort()
    await settle()
  }
  assert.deepEqual(calls, ['cancel'])
})
