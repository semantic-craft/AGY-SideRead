import assert from 'node:assert/strict'
import { test } from 'node:test'
import * as highlights from '../src/highlights.ts'
import * as state from '../src/state.ts'
import * as footnotes from '../src/footnotes.ts'

const { findQuote, textQuote } = highlights

test('whole-book Markdown follows TOC and block order and preserves quotes and notes', () => {
  const book = { kind: 'epub', docId: 'zotero:ATTACH', title: '<i>Book</i>', authors: 'Author',
    parentItemKey: 'PARENT', attachmentKey: 'ATTACH', progressPct: 0, hasProgress: false }
  const toc = [
    { id: 'first', href: 'one.xhtml', title: 'First', level: 1, children: [
      { id: 'nested', href: 'two.xhtml', title: 'Second', level: 2 },
    ] },
    { id: 'repeat', href: 'two.xhtml', title: 'Repeated heading', level: 1 },
  ]
  const highlight = (chapterHref, blockId, exact, createdAt, note) => ({
    id: exact, docId: book.docId, chapterHref, blockId, quote: { exact }, color: 'amber', createdAt, updatedAt: createdAt, note,
  })
  const values = [
    highlight('unknown-b.xhtml', 'b0', 'Missing B', 1),
    highlight('two.xhtml', 'b10', 'Ten', 2),
    highlight('unknown-a.xhtml', 'b0', 'Missing A', 3),
    highlight('two.xhtml', 'old', 'Later', 8),
    highlight('one.xhtml', 'b1', 'First quote', 4),
    highlight('two.xhtml', 'b2', 'Line one\n\nLine two', 5, 'My note\nMore'),
    highlight('two.xhtml', 'legacy', 'Earlier', 6),
  ]
  assert.deepEqual(highlights.formatHighlightsMarkdown(book, toc, values).trimEnd().split('\n'), [
    '# 《Book》高亮与笔记（7 条）', '', '- 作者：Author', '- Zotero itemKey: `PARENT`', '',
    '## First', '', '- [`b1`]', '  > First quote', '',
    '## Second', '', '- [`b2`]', '  > Line one', '  > ', '  > Line two', '  - 笔记：My note', '    More', '',
    '- [`b10`]', '  > Ten', '', '- [`legacy`]', '  > Earlier', '', '- [`old`]', '  > Later', '',
    '## unknown-b.xhtml', '', '- [`b0`]', '  > Missing B', '',
    '## unknown-a.xhtml', '', '- [`b0`]', '  > Missing A',
  ])
  const markdown = { kind: 'markdown', docId: 'md:test', title: 'Local', filePath: '/tmp/local.md', progressPct: 0, hasProgress: false }
  assert.equal(highlights.formatHighlightsMarkdown(markdown, [], []).trimEnd(),
    '# 《Local》高亮与笔记（0 条）\n\n- 文件：`/tmp/local.md`')
})

test('jump history skips the same destination block and identical top, retaining 20 origins', () => {
  const history = []
  const origin = { href: 'one.xhtml', blockId: 'b1', offsetRatio: 0.5 }
  state.recordJump(history, origin, { href: 'one.xhtml', blockId: 'b1' })
  assert.deepEqual(history, [])
  state.recordJump(history, origin, { href: 'two.xhtml', blockId: 'b1' })
  state.recordJump(history, { ...origin }, { href: 'one.xhtml', blockId: 'b2' })
  state.recordJump(history, { ...origin, offsetRatio: 0.8 }, {})
  assert.deepEqual(history, [origin, { ...origin, offsetRatio: 0.8 }])
  for (let index = 0; index < 23; index++) {
    state.recordJump(history, { ...origin, blockId: `b${index}` }, { href: 'two.xhtml' })
  }
  assert.equal(history.length, 20)
  assert.equal(history[0].blockId, 'b3')
  assert.deepEqual(history.pop(), { ...origin, blockId: 'b22' })
})

test('preview text preserves paragraphs, removes back arrows and clips Unicode cleanly', () => {
  assert.equal(footnotes.cleanPreviewText(' [16] \n\n First    paragraph ↩︎\n\n↑\n\n A→B stays.  '),
    '[16]\n\nFirst paragraph\n\nA→B stays.')
  assert.equal(footnotes.cleanPreviewText('↑\n\n↩'), '')
  assert.equal(footnotes.cleanPreviewText('字'.repeat(1398) + '🌿🌲🌳'), '字'.repeat(1398) + '🌿…')
  assert.equal(footnotes.cleanPreviewText('x'.repeat(1390) + ' first remainder'), 'x'.repeat(1390) + ' first…')
})

test('quotes capture Unicode context and disambiguate repeated text', () => {
  const text = '🌿'.repeat(40) + '重复句。这里再读重复句。' + '书'.repeat(40)
  const start = text.lastIndexOf('重复句')
  const quote = textQuote(text, start, start + 3)
  assert.equal([...quote.prefix].length, 32)
  assert.equal([...quote.suffix].length, 32)
  assert.equal(findQuote(text, quote), start)
  assert.equal(findQuote(text, { exact: '重复句', prefix: '', suffix: '' }), -1)
  assert.equal(findQuote(text, { ...quote, exact: '改写' }), -1)
  assert.equal(findQuote('起始词尾', textQuote('起始词尾', 0, 2)), 0)
})

test('tool queue keeps two slots, aborts stale images and starts waiting calls', async () => {
  const queue = new state.ToolQueue()
  const stale = new AbortController()
  let active = 0
  let peak = 0
  const started = []
  const call = (name, signal, background = false) => queue.run(() => new Promise((resolve, reject) => {
    started.push(name)
    peak = Math.max(peak, ++active)
    const timer = setTimeout(() => { active--; resolve(name) }, 15)
    signal?.addEventListener('abort', () => {
      clearTimeout(timer)
      active--
      reject(signal.reason)
    }, { once: true })
  }), signal, background)
  const settled = Promise.allSettled([
    call('old-running', stale.signal, true), call('chapter'),
    call('old-queued', stale.signal, true), call('fresh-asset', undefined, true),
    call('navigation'),
  ])
  await Promise.resolve()
  stale.abort()
  assert.deepEqual((await settled).map(result => result.status), [
    'rejected', 'fulfilled', 'rejected', 'fulfilled', 'fulfilled',
  ])
  assert.equal(peak, 2)
  assert.deepEqual(started, ['old-running', 'chapter', 'navigation', 'fresh-asset'])
})

test('a new open can clear the old path error and its banner content', async () => {
  const banner = {
    hidden: true,
    children: [],
    replaceChildren(...children) { this.children = children },
  }
  globalThis.matchMedia = () => ({ matches: false })
  globalThis.document = {
    querySelector: selector => selector === '.error-banner' ? banner : null,
    createElement: () => ({ setAttribute() {} }),
  }
  try {
    const { clearError, reportError } = await import('../src/api.ts')
    reportError(new Error('Markdown path not found'))
    assert.equal(banner.hidden, false)
    assert.equal(banner.children[0].textContent, 'Markdown path not found')
    clearError()
    assert.equal(banner.hidden, true)
    assert.deepEqual(banner.children, [])
  } finally {
    delete globalThis.document
    delete globalThis.matchMedia
  }
})

test('progress flush guard rejects aborted, restoring, and zero-height viewports', () => {
  assert.equal(state.shouldFlushProgress({ aborted: true, restoring: false, viewportHeight: 600 }), false)
  assert.equal(state.shouldFlushProgress({ aborted: false, restoring: true, viewportHeight: 600 }), false)
  assert.equal(state.shouldFlushProgress({ aborted: false, restoring: false, viewportHeight: 0 }), false)
  assert.equal(state.shouldFlushProgress({ aborted: false, restoring: false, viewportHeight: -1 }), false)
  assert.equal(state.shouldFlushProgress({ aborted: false, restoring: false, viewportHeight: 600 }), true)
})

test('saved progress restore detection only holds on initial matching chapter/block without fragment', () => {
  const saved = { docId: 'zotero:K', chapterHref: 'ch011.xhtml', spineIndex: 11, blockId: 'b48', offsetRatio: 0.4, percent: 86.6, updatedAt: 1700000000 }
  assert.equal(state.isRestoringSavedProgress(true, saved, 'ch011.xhtml', { blockId: 'b48', offsetRatio: 0.4 }), true)
  assert.equal(state.isRestoringSavedProgress(true, saved, 'ch011.xhtml', {}), true)
  assert.equal(state.isRestoringSavedProgress(false, saved, 'ch011.xhtml', { blockId: 'b48' }), false)
  assert.equal(state.isRestoringSavedProgress(true, saved, 'ch012.xhtml', { blockId: 'b48' }), false)
  assert.equal(state.isRestoringSavedProgress(true, saved, 'ch011.xhtml', { blockId: 'b0' }), false)
  assert.equal(state.isRestoringSavedProgress(true, saved, 'ch011.xhtml', { blockId: 'b48', fragment: 'fn1' }), false)
  assert.equal(state.isRestoringSavedProgress(true, { ...saved, updatedAt: 0 }, 'ch011.xhtml', { blockId: 'b48' }), false)
  assert.equal(state.isRestoringSavedProgress(true, { ...saved, updatedAt: undefined }, 'ch011.xhtml', { blockId: 'b48' }), false)
})

test('copyFallback mounts inside open modal dialog, restores focus, falls back to body, and cleans up on failure', async () => {
  class FakeHTMLElement {
    focusCalls = []
    focus(options) { this.focusCalls.push(options) }
  }
  const makeContainer = () => {
    const appended = []
    const removed = []
    return {
      appended,
      removed,
      append(node) {
        appended.push(node)
        node.remove = () => { removed.push(node) }
      },
    }
  }
  const createField = events => ({
    value: '',
    style: { cssText: '' },
    selected: false,
    select() { this.selected = true; events.push('select') },
    remove() {},
  })

  globalThis.matchMedia = () => ({ matches: false })
  globalThis.HTMLElement = FakeHTMLElement
  try {
    const { copyFallback } = await import('../src/reader.ts')

    const dialog = makeContainer()
    const body = makeContainer()
    const trigger = new FakeHTMLElement()
    const events = []
    let created
    globalThis.document = {
      body,
      activeElement: trigger,
      querySelector: selector => selector === 'dialog[open]' ? dialog : null,
      createElement(tag) {
        assert.equal(tag, 'textarea')
        created = createField(events)
        return created
      },
      execCommand(command) {
        events.push(`exec:${command}`)
        return true
      },
    }
    copyFallback('quoted text')
    assert.deepEqual(dialog.appended, [created])
    assert.deepEqual(dialog.removed, [created])
    assert.deepEqual(body.appended, [])
    assert.equal(created.value, 'quoted text')
    assert.equal(created.selected, true)
    assert.deepEqual(events, ['select', 'exec:copy'])
    assert.deepEqual(trigger.focusCalls, [{ preventScroll: true }])

    const fallbackBody = makeContainer()
    const pageTrigger = new FakeHTMLElement()
    const fallbackEvents = []
    let fallbackField
    globalThis.document = {
      body: fallbackBody,
      activeElement: pageTrigger,
      querySelector: () => null,
      createElement() {
        fallbackField = createField(fallbackEvents)
        return fallbackField
      },
      execCommand(command) {
        fallbackEvents.push(`exec:${command}`)
        return true
      },
    }
    copyFallback('body copy')
    assert.deepEqual(fallbackBody.appended, [fallbackField])
    assert.deepEqual(fallbackBody.removed, [fallbackField])
    assert.deepEqual(fallbackEvents, ['select', 'exec:copy'])
    assert.deepEqual(pageTrigger.focusCalls, [{ preventScroll: true }])

    const failDialog = makeContainer()
    const failTrigger = new FakeHTMLElement()
    let failField
    globalThis.document = {
      body: makeContainer(),
      activeElement: failTrigger,
      querySelector: selector => selector === 'dialog[open]' ? failDialog : null,
      createElement() {
        failField = createField([])
        return failField
      },
      execCommand: () => false,
    }
    assert.throws(() => copyFallback('blocked'), /无法写入剪贴板/)
    assert.deepEqual(failDialog.appended, [failField])
    assert.deepEqual(failDialog.removed, [failField])
    assert.deepEqual(failTrigger.focusCalls, [{ preventScroll: true }])
  } finally {
    delete globalThis.document
    delete globalThis.HTMLElement
    delete globalThis.matchMedia
  }
})
