import { test } from 'node:test'
import assert from 'node:assert/strict'
import { listKey, workbenchOrder } from '../src/workbench-order.ts'

function boardFixture(t) {
  const moves = []
  const board = workbenchOrder({
    moveCard: (id, to, before) => moves.push({ id, to, before }),
    moveGroups: ids => moves.push(ids),
    groupLabel: id => id,
    cardLabel: id => id,
  })
  t.after(() => board.destroy())
  board.api.sync(['g', 'h'], { [listKey('g')]: ['a', 'b'], [listKey('h')]: ['c'], [listKey('')]: [] })
  return { board, moves, cards: board.api.cards }
}

test('SDK transfer cancels a pending cross-group move without saving, then commits one new drop', t => {
  const { board, moves, cards } = boardFixture(t)
  assert.ok(cards.grab('a'))
  assert.ok(cards.moveTo(listKey('h'), 0))
  assert.deepEqual(cards.lists(board.get())[listKey('h')], ['a', 'c'])
  cards.cancel()
  cards.drop()
  assert.deepEqual(cards.lists(board.get())[listKey('g')], ['a', 'b'])
  assert.deepEqual(moves, [])
  assert.ok(cards.grab('b'))
  cards.moveTo(listKey('h'), 0)
  cards.drop()
  assert.deepEqual(moves, [{ id: 'b', to: 'h', before: 'c' }])
})

test('SDK steps respect visible editable lists, their bounds and explicit ungrouping', t => {
  const { board, cards, moves } = boardFixture(t)
  assert.equal(board.api.stepCard('a', -1), false)
  assert.equal(board.api.stepCard('b', 1), false)
  assert.equal(board.api.stepGroup('g', -1), false)
  assert.equal(board.api.stepCard('zotero-ann:1', 1), false)
  assert.equal(cards.move('a', listKey('missing'), 0), false)
  assert.equal(cards.move('zotero-ann:1', listKey('h'), 0), false)
  assert.equal(board.api.stepGroup('h', -1), true)
  assert.equal(board.api.stepCard('b', -1), true)
  assert.equal(cards.move('c', listKey(''), 0), true)
  assert.deepEqual(moves, [
    ['h', 'g'],
    { id: 'b', to: 'g', before: 'a' },
    { id: 'c', to: '', before: undefined },
  ])
})

test('workbench distinguishes explicit footnotes from the combined excerpt filter', async () => {
  const { matchesWorkbenchFilter, isWorkbenchRoleFilter } = await import('../src/workbench.ts')
  const footnote = { role: 'footnote-pin', color: 'rose' }
  assert.ok(isWorkbenchRoleFilter('footnote-pin'))
  assert.ok(matchesWorkbenchFilter(footnote, 'excerpt', 'all'))
  assert.ok(matchesWorkbenchFilter(footnote, 'footnote-pin', 'rose'))
  assert.equal(matchesWorkbenchFilter(footnote, 'footnote-pin', 'amber'), false)
  assert.equal(matchesWorkbenchFilter({ role: 'excerpt' }, 'footnote-pin', 'all'), false)
})
