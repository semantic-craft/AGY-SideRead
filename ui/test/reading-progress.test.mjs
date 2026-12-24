import assert from 'node:assert/strict'
import { test } from 'node:test'
import { openingJump, ReadingProgress } from '../src/reading-progress.ts'

function page(n, blockId = 'b1', offsetRatio = 0) {
  return { docId: 'pdf:book', chapterHref: 'page:' + n, spineIndex: n - 1, blockId, offsetRatio, percent: n * 25 }
}

test('a stale resume hint cannot undo the turn that finished while the tool was running', async () => {
  const commit = Promise.withResolvers()
  let stored = page(2, 'b4', 0.6)
  const writes = new ReadingProgress(stored, async progress => {
    await commit.promise
    stored = progress
  }, assert.fail)
  const first = page(1, 'b2', 0.3)
  writes.present(first)
  const early = { initialView: 'reader', resume: true, targetChapterHref: stored.chapterHref, targetBlockId: stored.blockId }
  const finished = writes.settled()
  commit.resolve()
  await finished
  assert.deepEqual(stored, first)
  const jump = openingJump(stored, early)
  assert.equal(jump.href ?? stored.chapterHref, 'page:1')
  assert.equal(jump.blockId, 'b2')
  assert.equal(jump.offsetRatio, 0.3)
})

test('an explicit chapter, fragment, block or citation takes priority over resume', () => {
  const progress = page(1, 'b1', 0.4)
  const jump = openingJump(progress, { targetChapterHref: 'page:2#part%201' })
  assert.equal(jump.href, 'page:2')
  assert.equal(jump.fragment, 'part 1')
  assert.equal(jump.blockId, undefined)
  assert.equal(jump.offsetRatio, undefined)
  const block = openingJump(progress, { targetBlockId: 'b4' })
  assert.equal(block.blockId, 'b4')
  assert.equal(block.offsetRatio, undefined)
  const exact = openingJump(progress, { targetChapterHref: 'page:1', targetBlockId: 'b1', reference: true })
  assert.equal(exact.passage, true)
  assert.equal(exact.pulse, true)
  assert.equal(exact.offsetRatio, undefined)
  assert.equal(openingJump(progress).offsetRatio, 0.4)
})

test('initial restore and reflow do not write, consecutive page turns and a final scroll stay ordered', async () => {
  const calls = []
  const gate = Promise.withResolvers()
  const writes = new ReadingProgress(page(1, 'b4', 0.7), async progress => {
    calls.push(progress)
    await gate.promise
  }, assert.fail)
  writes.present(page(1))
  writes.present(page(2))
  writes.present(page(2, 'b3'))
  writes.present(page(3))
  const last = page(3, 'b6', 0.25)
  writes.save(last)
  writes.save({ ...last })
  await Promise.resolve()
  assert.deepEqual(calls, [page(2)])
  gate.resolve()
  await writes.settled()
  assert.deepEqual(calls, [page(2), page(3), last])
})

test('a failed write can be retried and does not break later page turns', async () => {
  const errors = []
  const calls = []
  const writes = new ReadingProgress(page(1), async progress => {
    calls.push(progress)
    if (calls.length === 1) throw new Error('offline')
  }, error => errors.push(error.message))
  writes.present(page(2))
  await writes.settled()
  await writes.save(page(2))
  writes.present(page(3))
  await writes.settled()
  assert.deepEqual(calls, [page(2), page(2), page(3)])
  assert.deepEqual(errors, ['offline'])
})
