import assert from 'node:assert/strict'
import { test } from 'node:test'
import { pinWrites } from '../src/pin-writes.ts'
import { defaultPinGeometry } from '../src/state.ts'

const card = {
  id: 'first', docId: 'book', sourceOrigin: 'local', role: 'synthesis',
  anchors: [], bodyMarkdown: 'original', pin: defaultPinGeometry,
}
function setup(save) {
  const cards = new Map([[card.id, card]])
  const errors = []
  const writes = pinWrites(cards, save, () => {}, error => errors.push(error))
  return { writes, errors, current: () => cards.get(card.id) }
}

test('moving an edited pin saves the draft, serializes overlapping writes and waits for the latest edit', async () => {
  const inputs = []
  const gate = Promise.withResolvers()
  const { writes, current } = setup(async input => {
    inputs.push(input)
    await gate.promise
    const saved = { ...card, ...input }
    writes.receive(saved)
    return saved
  })
  const pin = { ...card.pin, xRatio: 0.3 }
  writes.update(card, { bodyMarkdown: 'first draft' }, true)
  writes.update(card, { pin })
  assert.equal(inputs[0].bodyMarkdown, 'first draft')
  writes.update(card, { title: 'edited', bodyMarkdown: 'latest draft' }, true)
  writes.receive({ ...card, groupId: 'updated' })
  assert.equal(current().groupId, 'updated')
  assert.equal(current().bodyMarkdown, 'latest draft')
  assert.deepEqual(current().pin, pin)
  const done = writes.flush()
  assert.equal(inputs.length, 1)
  gate.resolve()
  await done
  assert.equal(inputs.length, 2)
  assert.equal(inputs[1].bodyMarkdown, 'latest draft')
  assert.equal(inputs[1].title, 'edited')
  assert.deepEqual(inputs[1].pin, pin)
  assert.equal(current().bodyMarkdown, 'latest draft')
})

test('strict sync surfaces a background failure before retrying the same draft', async () => {
  let calls = 0
  const { writes, errors, current } = setup(async input => {
    if (!calls++) throw new Error('offline')
    return { ...card, ...input }
  })
  writes.update(card, { title: 'pending' }, true)
  await writes.flush(false)
  assert.equal(errors.length, 1)
  await assert.rejects(writes.flush(), /offline/)
  assert.equal(calls, 1)
  writes.receive(card)
  assert.equal(current().title, 'pending')
  await writes.flush()
  assert.equal(calls, 2)
  assert.equal(current().title, 'pending')
})

test('a failed strict flush can retry immediately and readonly pins never write', async () => {
  let calls = 0
  const { writes } = setup(async input => {
    if (!calls++) throw new Error('retry')
    return { ...card, ...input }
  })
  writes.update(card, { bodyMarkdown: 'draft' }, true)
  await assert.rejects(writes.flush(), /retry/)
  await writes.flush()
  writes.update({ ...card, sourceOrigin: 'zotero-readonly' }, { pin: card.pin })
  await writes.flush()
  assert.equal(calls, 2)
})
