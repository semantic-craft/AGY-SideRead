import assert from 'node:assert/strict'
import { test } from 'node:test'
import { NoteDrafts, locateDraft, matchingNoteCard } from '../src/note-drafts.ts'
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
