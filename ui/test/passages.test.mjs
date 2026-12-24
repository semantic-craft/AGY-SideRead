import assert from 'node:assert/strict'
import { test } from 'node:test'
import { discussionText, passageJump, passageSession, passageSpans } from '../src/passages.ts'
import { computeVisibleBlocks } from '../src/state.ts'

test('passage jumps follow the actual excerpt over reflowed text without guessing a duplicate', () => {
  const target = passageJump({ chapterHref: 'page:3', blockId: 'old', snippet: '…🙂挑选下一代…' })
  assert.equal(target.href, 'page:3')
  assert.equal(target.passage, true)
  const blocks = [
    { blockId: 'a', text: '访客🙂挑 选' },
    { blockId: 'b', text: '下\n一代。' },
  ]
  assert.deepEqual(passageSpans(blocks, target), [
    { blockId: 'a', start: 2, end: 7 },
    { blockId: 'b', start: 0, end: 4 },
  ])
  blocks.push({ blockId: 'c', text: '🙂挑选下一代' })
  assert.deepEqual(passageSpans(blocks, target), [])
  assert.deepEqual(passageSpans(blocks, { ...target, blockId: 'c' }), [{ blockId: 'c', start: 0, end: 7 }])
  assert.deepEqual(passageSpans(blocks, { ...target, blockId: 'c', quote: { exact: '不存在' } }), [])
  assert.deepEqual(passageSpans(blocks, { blockId: 'b' }), [{ blockId: 'b', start: 0, end: 5 }])
})

test('temporary passage disclosure preserves manual folds and highlight-only state', () => {
  const ids = ['a', 'b', 'c', 'd']
  const fold = Object.freeze({ id: 'manual', fromBlockId: 'a', toBlockId: 'c' })
  const visible = focus => [...computeVisibleBlocks(ids, [fold], true, 0, [], [], focus).visibleBlockIds]
  assert.deepEqual(visible(), [])
  assert.deepEqual(visible(new Set(['b', 'd'])), ['b', 'd'])
  assert.deepEqual(visible(), [])
})

test('question, candidates and scroll position are scoped to the 12 most recent books', () => {
  const one = passageSession('doc:one')
  one.query = '选择是否属于创造？'
  one.result = { matches: [], total: 22, nextOffset: 20 }
  one.scrollTop = 300
  const two = passageSession('doc:two')
  assert.equal(two.query, '')
  assert.equal(two.result, undefined)
  assert.equal(passageSession('doc:one'), one)
  for (let i = 3; i <= 12; i++) passageSession('doc:' + i)
  passageSession('doc:13')
  assert.equal(passageSession('doc:one'), one)
  assert.notEqual(passageSession('doc:two'), two)
})

test('copy preserves verbatim excerpts, paired attribution and author list, separating the note', async () => {
  const book = { docId: 'pdf:id', kind: 'pdf', title: '论文集', authors: '编者' }
  const anchors = [
    { chapterHref: 'page:3', quote: { exact: '一段\n原文。' } },
    { chapterHref: 'page:3', quote: { exact: '另一段。' } },
  ]
  let requests = 0
  const output = await discussionText(book, anchors, '我自己的感想', async (href, quotes) => {
    assert.deepEqual(quotes, anchors.map(a => a.quote.exact))
    requests++
    assert.equal(href, 'page:3')
    return { author: '甲、乙', article: '文章', page: 3, printedPage: '1' }
  })
  assert.equal(requests, 1)
  const label = '出处\n《论文集》 · 甲、乙 · 《文章》 · 书页 1 · PDF 3'
  assert.equal(output, ['原文\n一段\n原文。', label, '原文\n另一段。', label, '我的感想\n我自己的感想'].join('\n\n'))
})

test('missing credit or cross-book anchor never borrows the editor or invents a printed page', async () => {
  const book = { docId: 'pdf:id', kind: 'pdf', title: '本书', authors: '编者' }
  const anchors = [
    { chapterHref: 'page:12', quote: { exact: '这本书' } },
    { docId: 'pdf:other', chapterHref: 'page:56', quote: { exact: '另一本书' } },
  ]
  const output = await discussionText(book, anchors, '', async () => { throw new Error('no source') })
  assert.match(output, /作者待核 · 篇名待核 · 书页待核 · PDF 12/)
  assert.match(output, /另一本书\n\n出处\n跨书出处待核$/)
  assert.doesNotMatch(output, /编者|我的感想|56/)
  await assert.rejects(discussionText(book, anchors, '', async () => {
    throw new DOMException('Closed', 'AbortError')
  }), { name: 'AbortError' })
})
