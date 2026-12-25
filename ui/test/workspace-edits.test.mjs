import assert from 'node:assert/strict'
import { test } from 'node:test'
import { defaultPinGeometry } from '../src/state.ts'
import { workspaceHistory } from '../src/workspace-edits.ts'
import { orderCardGroups } from '../src/workbench.ts'

function makeCard(id, overrides = {}) {
  return {
    id,
    docId: 'doc:a',
    title: `Title ${id}`,
    bodyMarkdown: `Body ${id}`,
    color: 'amber',
    role: 'excerpt',
    sourceOrigin: 'local',
    anchors: [{
      id: `anc-${id}`,
      docId: 'doc:a',
      chapterHref: 'ch1',
      kind: 'flow',
      startBlockId: 'b1',
      endBlockId: 'b1',
      quote: { exact: `quote ${id}` },
      pageIndex: 0,
    }],
    pin: { ...defaultPinGeometry, pinned: false },
    sortOrder: 0,
    createdAt: 100,
    updatedAt: 100,
    ...overrides,
  }
}

function createMemoryBoard(docId, initialCards, initialGroups = []) {
  const state = {
    docId,
    cards: initialCards.map(c => structuredClone(c)),
    groups: initialGroups.map(g => structuredClone(g)),
  }
  const save = async batch => {
    const byId = new Map(state.cards.map(c => [c.id, c]))
    const touched = []
    const deleted = []
    for (const change of batch.changes) {
      if (!change.after) {
        byId.delete(change.id)
        deleted.push(change.id)
      } else {
        const next = structuredClone({ ...change.after, updatedAt: change.after.updatedAt + 1 })
        byId.set(change.id, next)
        touched.push(next)
      }
    }
    state.cards = [...byId.values()]
    if (batch.afterGroups) state.groups = structuredClone(batch.afterGroups)
    return { cards: touched, deleted }
  }
  return { state, save }
}

test('undoing a move into a newly created first group preserves manual text edits and normalized group sortOrder', async () => {
  const history = workspaceHistory()
  const { state, save } = createMemoryBoard('doc:a', [
    makeCard('c1', { sortOrder: 0 }),
    makeCard('c2', { sortOrder: 10 }),
    makeCard('c3', { sortOrder: 20 }),
  ])

  await history.execute(state, { action: 'move', cardIds: ['c1', 'c2'], newGroup: '制度背景' }, save)
  assert.equal(history.depth('doc:a'), 1)
  assert.equal(state.groups.length, 1)
  assert.equal(state.groups[0].title, '制度背景')
  assert.equal(state.groups[0].sortOrder, 0)

  // Simulate workbench normalizing group sortOrders (i * 10) and user editing c1's title/body manually.
  state.groups = orderCardGroups(state.groups).map((g, i) => ({ ...g, sortOrder: i * 10 }))
  state.cards = state.cards.map(c => c.id === 'c1' ? { ...c, title: '人工保留标题', bodyMarkdown: '人工保留正文' } : c)

  await history.execute(state, { action: 'undo' }, save)
  assert.equal(history.depth('doc:a'), 0)
  assert.equal(state.groups.length, 0)
  const byId = new Map(state.cards.map(c => [c.id, c]))
  assert.equal(byId.get('c1').title, '人工保留标题')
  assert.equal(byId.get('c1').bodyMarkdown, '人工保留正文')
  assert.equal(byId.get('c1').groupId, undefined)
  assert.equal(byId.get('c1').sortOrder, 0)
  assert.equal(byId.get('c2').groupId, undefined)
  assert.equal(byId.get('c2').sortOrder, 10)
})

test('manual card rearrangement after an agent move triggers conflict instead of overwriting', async () => {
  const history = workspaceHistory()
  const { state, save } = createMemoryBoard('doc:a', [
    makeCard('c1', { sortOrder: 0 }),
    makeCard('c2', { sortOrder: 10 }),
  ])
  await history.execute(state, { action: 'move', cardIds: ['c1'], newGroup: '新组' }, save)
  state.cards = state.cards.map(c => c.id === 'c1' ? { ...c, groupId: undefined, sortOrder: 20 } : c)
  await assert.rejects(
    history.execute(state, { action: 'undo' }, save),
    /已再次修改/,
  )
  assert.equal(history.depth('doc:a'), 1)
})

test('delete undo restores full anchor metadata, rejects Zotero readonly cards, and isolates history per book', async () => {
  const history = workspaceHistory()
  const { state: bookA, save: saveA } = createMemoryBoard('doc:a', [
    makeCard('local-1', { sortOrder: 0 }),
    makeCard('zot-1', { sourceOrigin: 'zotero-readonly', sortOrder: 10 }),
  ])
  const { state: bookB, save: saveB } = createMemoryBoard('doc:b', [
    makeCard('b-1', { docId: 'doc:b', sortOrder: 0 }),
  ])

  await assert.rejects(
    history.execute(bookA, { action: 'delete', cardId: 'zot-1' }, saveA),
    /只读/,
  )

  await history.execute(bookA, { action: 'delete', cardId: 'local-1' }, saveA)
  assert.equal(bookA.cards.some(c => c.id === 'local-1'), false)
  assert.equal(history.depth('doc:a'), 1)
  assert.equal(history.depth('doc:b'), 0)
  await assert.rejects(history.execute(bookB, { action: 'undo' }, saveB), /没有可撤销/)

  await history.execute(bookA, { action: 'undo' }, saveA)
  const restored = bookA.cards.find(c => c.id === 'local-1')
  assert.ok(restored)
  assert.equal(restored.anchors.length, 1)
  assert.equal(restored.anchors[0].quote.exact, 'quote local-1')

  await history.execute(bookB, { action: 'create', title: 'B note' }, saveB)
  assert.equal(history.depth('doc:b'), 1)
  history.clear()
  assert.equal(history.depth('doc:b'), 0)
})
