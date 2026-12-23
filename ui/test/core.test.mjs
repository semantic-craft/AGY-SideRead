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

test('blocksBetween resolves forward, backward, single, and unknown block ranges', () => {
  const ids = ['b0', 'b1', 'b2', 'b3', 'b4']
  assert.deepEqual(state.blocksBetween(ids, 'b1', 'b3'), ['b1', 'b2', 'b3'])
  assert.deepEqual(state.blocksBetween(ids, 'b3', 'b1'), ['b1', 'b2', 'b3'])
  assert.deepEqual(state.blocksBetween(ids, 'b2', 'b2'), ['b2'])
  assert.deepEqual(state.blocksBetween(ids, 'b2', ''), ['b2'])
  assert.deepEqual(state.blocksBetween(ids, 'b9', 'b2'), [])
  assert.deepEqual(state.blocksBetween(ids, '', 'b2'), [])
})

test('cross-block quotes capture multi-block exact text and disambiguate repeated spans', () => {
  const blocks = [
    { blockId: 'b0', text: '导言前缀文字：关键命题在此首次出现。' },
    { blockId: 'b1', text: '中间桥梁段落完整保留。' },
    { blockId: 'b2', text: '结尾印证句落点。后文另有补充。' },
    { blockId: 'b3', text: '另一处干扰：关键命题在此首次出现。\n\n中间桥梁段落完整保留。\n\n结尾印证句落点。完全不同的后缀！' },
  ]
  const startInFirst = blocks[0].text.indexOf('关键命题')
  const endInLast = blocks[2].text.indexOf('后文')
  const quote = highlights.buildCrossBlockQuote(blocks.slice(0, 3), startInFirst, endInLast)
  assert.equal(quote.exact, '关键命题在此首次出现。\n\n中间桥梁段落完整保留。\n\n结尾印证句落点。')
  assert.equal(quote.prefix, '导言前缀文字：')
  assert.equal(quote.suffix, '后文另有补充。')

  const resolved = highlights.resolveFlowQuoteSpan(blocks, 'b0', 'b2', quote)
  assert.deepEqual(resolved, [
    { blockId: 'b0', start: startInFirst, end: blocks[0].text.length },
    { blockId: 'b1', start: 0, end: blocks[1].text.length },
    { blockId: 'b2', start: 0, end: endInLast },
  ])

  const singleLineFallback = highlights.resolveFlowQuoteSpan(blocks, 'b0', 'b2', {
    ...quote,
    exact: quote.exact.replaceAll('\n\n', '\n'),
  })
  assert.deepEqual(singleLineFallback, resolved)

  const repeatedBlocks = [
    { blockId: 'b10', text: '甲前缀：相同开头' },
    { blockId: 'b11', text: '相同结尾：乙后缀' },
  ]
  const q2 = highlights.buildCrossBlockQuote(repeatedBlocks, 4, 4)
  assert.deepEqual(highlights.resolveFlowQuoteSpan(repeatedBlocks, 'b10', 'b11', q2), [
    { blockId: 'b10', start: 4, end: 8 },
    { blockId: 'b11', start: 0, end: 4 },
  ])
})

test('computeVisibleBlocks resolves manual CollapseRange folds and HighlightSqueeze context windows 0, 1, 2', () => {
  const blockIds = ['b0', 'b1', 'b2', 'b3', 'b4', 'b5', 'b6', 'b7']
  const manualFold = { id: 'f1', chapterHref: 'ch1.xhtml', fromBlockId: 'b1', toBlockId: 'b2', hiddenBlockCount: 2 }

  const manualOnly = state.computeVisibleBlocks(blockIds, [manualFold], false, 2, [])
  assert.deepEqual([...manualOnly.hiddenBlockIds], ['b1', 'b2'])
  assert.deepEqual([...manualOnly.visibleBlockIds], ['b0', 'b3', 'b4', 'b5', 'b6', 'b7'])
  assert.deepEqual(manualOnly.gaps, [{
    kind: 'manual',
    fromBlockId: 'b1',
    toBlockId: 'b2',
    blockIds: ['b1', 'b2'],
    count: 2,
    foldIds: ['f1'],
  }])

  const squeeze0 = state.computeVisibleBlocks(blockIds, [], true, 0, ['b3'])
  assert.deepEqual([...squeeze0.visibleBlockIds], ['b3'])
  assert.deepEqual(squeeze0.gaps.map(g => ({ kind: g.kind, from: g.fromBlockId, to: g.toBlockId, count: g.count })), [
    { kind: 'squeeze', from: 'b0', to: 'b2', count: 3 },
    { kind: 'squeeze', from: 'b4', to: 'b7', count: 4 },
  ])

  const squeeze1 = state.computeVisibleBlocks(blockIds, [], true, 1, ['b3'])
  assert.deepEqual([...squeeze1.visibleBlockIds], ['b2', 'b3', 'b4'])
  assert.deepEqual(squeeze1.gaps.map(g => [g.fromBlockId, g.toBlockId, g.count]), [
    ['b0', 'b1', 2],
    ['b5', 'b7', 3],
  ])

  const squeeze2 = state.computeVisibleBlocks(blockIds, [], true, 2, ['b3'])
  assert.deepEqual([...squeeze2.visibleBlockIds], ['b1', 'b2', 'b3', 'b4', 'b5'])
  assert.deepEqual(squeeze2.gaps.map(g => [g.fromBlockId, g.toBlockId, g.count]), [
    ['b0', 'b0', 1],
    ['b6', 'b7', 2],
  ])

  const tempExpanded = state.computeVisibleBlocks(blockIds, [manualFold], true, 0, ['b5'], ['b0'])
  assert.deepEqual([...tempExpanded.visibleBlockIds], ['b0', 'b5'])
  assert.deepEqual(tempExpanded.gaps.map(g => ({ kind: g.kind, from: g.fromBlockId, to: g.toBlockId })), [
    { kind: 'manual', from: 'b1', to: 'b2' },
    { kind: 'squeeze', from: 'b3', to: 'b4' },
    { kind: 'squeeze', from: 'b6', to: 'b7' },
  ])
})

test('foldsBetweenAnchors collapses strictly intermediate blocks across multi-referent anchors', () => {
  const blockIds = ['b0', 'b1', 'b2', 'b3', 'b4', 'b5', 'b6', 'b7', 'b8', 'b9']
  const anchors = [
    { id: 'a1', docId: 'd1', chapterHref: 'ch1.xhtml', kind: 'flow', startBlockId: 'b1', endBlockId: 'b2', quote: { exact: 'one' }, pageIndex: 0 },
    { id: 'a2', docId: 'd1', chapterHref: 'ch1.xhtml', kind: 'flow', startBlockId: 'b5', endBlockId: 'b5', quote: { exact: 'two' }, pageIndex: 0 },
    { id: 'a3', docId: 'd1', chapterHref: 'ch1.xhtml', kind: 'flow', startBlockId: 'b8', endBlockId: 'b9', quote: { exact: 'three' }, pageIndex: 0 },
    { id: 'a4', docId: 'd1', chapterHref: 'ch2.xhtml', kind: 'flow', startBlockId: 'b0', endBlockId: 'b0', quote: { exact: 'other chapter' }, pageIndex: 0 },
  ]
  const folds = state.foldsBetweenAnchors(blockIds, anchors, 'ch1.xhtml')
  assert.deepEqual(folds, [
    { id: 'fold-ch1.xhtml-b3-b4', chapterHref: 'ch1.xhtml', fromBlockId: 'b3', toBlockId: 'b4', hiddenBlockCount: 2 },
    { id: 'fold-ch1.xhtml-b6-b7', chapterHref: 'ch1.xhtml', fromBlockId: 'b6', toBlockId: 'b7', hiddenBlockCount: 2 },
  ])

  const adjacentOnly = state.foldsBetweenAnchors(blockIds, [
    { id: 'x1', docId: 'd1', chapterHref: 'ch1.xhtml', kind: 'flow', startBlockId: 'b2', quote: { exact: 'a' }, pageIndex: 0 },
    { id: 'x2', docId: 'd1', chapterHref: 'ch1.xhtml', kind: 'flow', startBlockId: 'b3', quote: { exact: 'b' }, pageIndex: 0 },
  ], 'ch1.xhtml')
  assert.deepEqual(adjacentOnly, [])
})

test('dog-ear slots capture, clone folds immutably, swap in sorted order, and clear cleanly', () => {
  const activeFolds = [{ id: 'f1', chapterHref: 'p1', fromBlockId: 'b1', toBlockId: 'b3', hiddenBlockCount: 3 }]
  let slots = state.upsertDogEar([], {
    slot: 2,
    label: 'Page 2 · b4',
    chapterHref: 'page:2',
    blockId: 'b4',
    offsetRatio: 1.4,
    folds: activeFolds,
  })
  activeFolds[0].fromBlockId = 'mutated'
  assert.equal(state.getDogEar(slots, 2)?.folds?.[0].fromBlockId, 'b1')
  assert.equal(state.getDogEar(slots, 2)?.offsetRatio, 1)

  slots = state.upsertDogEar(slots, {
    slot: 1,
    label: 'Page 1 · b0',
    chapterHref: 'page:1',
    blockId: 'b0',
    offsetRatio: -0.2,
    folds: [],
  })
  assert.deepEqual(slots.map(s => s.slot), [1, 2])
  assert.equal(state.getDogEar(slots, 1)?.offsetRatio, 0)

  slots = state.upsertDogEar(slots, {
    slot: 2,
    label: 'Page 3 · b2',
    chapterHref: 'page:3',
    blockId: 'b2',
    offsetRatio: 0.35,
  })
  assert.equal(slots.length, 2)
  assert.equal(state.getDogEar(slots, 2)?.chapterHref, 'page:3')

  slots = state.removeDogEar(slots, 1)
  assert.equal(state.getDogEar(slots, 1), undefined)
  assert.deepEqual(slots.map(s => s.slot), [2])
})

test('local file path parser and multi-anchor helpers handle PDF, Markdown, and parallel detection', async () => {
  globalThis.matchMedia = () => ({ matches: false })
  try {
    const { parseLocalFileInput } = await import('../src/shelf.ts')
    const { anchorChipLabel, findParallelAnchorGroup } = await import('../src/pin-layer.ts')

    assert.deepEqual(parseLocalFileInput(' /tmp/paper.PDF '), { pdfPath: '/tmp/paper.PDF' })
    assert.deepEqual(parseLocalFileInput('/tmp/notes.md'), { markdownPath: '/tmp/notes.md' })
    assert.deepEqual(parseLocalFileInput('/tmp/notes.MARKDOWN'), { markdownPath: '/tmp/notes.MARKDOWN' })
    assert.equal(parseLocalFileInput('/tmp/archive.epub'), undefined)
    assert.equal(parseLocalFileInput('   '), undefined)

    const card = {
      id: 'c1',
      docId: 'zotero:DOC1',
      sortOrder: 0,
      role: 'excerpt',
      color: 'sage',
      sourceOrigin: 'local',
      pin: { pinned: true, minimized: false, globalPin: true, xRatio: 0.5, yRatio: 0.1, width: 292, height: 220 },
      createdAt: 1,
      updatedAt: 1,
      anchors: [
        { id: 'a1', docId: 'zotero:DOC1', chapterHref: 'page:1', kind: 'flow', startBlockId: 'b1', endBlockId: 'b3', quote: { exact: 'q1' }, pageIndex: 0, pageLabel: '12' },
        { id: 'a2', docId: 'zotero:DOC1', chapterHref: 'page:1', kind: 'flow', startBlockId: 'b8', endBlockId: 'b8', quote: { exact: 'q2' }, pageIndex: 0, pageLabel: '12' },
      ],
    }
    assert.equal(anchorChipLabel(card.anchors[0], 'zotero:DOC1'), 'p.12 · b1-b3')
    assert.equal(anchorChipLabel(card.anchors[1], 'zotero:OTHER'), '跨书 · p.12 · b8')
    assert.deepEqual(findParallelAnchorGroup(card, 'zotero:DOC1'), { chapterHref: 'page:1', firstBlockId: 'b1' })
    assert.equal(findParallelAnchorGroup(card, 'zotero:OTHER'), undefined)
  } finally {
    delete globalThis.matchMedia
  }
})

test('formatCardsMarkdown and cardToUpsertInput preserve multi-anchor metadata, Zotero origin, and pin geometry', () => {
  const book = {
    kind: 'pdf',
    docId: 'zotero:ZPDF1',
    title: 'Active Paper',
    authors: 'Bush',
    parentItemKey: 'PARENT1',
    attachmentKey: 'ZPDF1',
    hasProgress: true,
    progressPct: 50,
  }
  const toc = [{ id: 't1', title: 'Introduction', href: 'page:1', level: 1 }]
  const card = {
    id: 'c-local',
    docId: 'zotero:ZPDF1',
    itemKey: 'PARENT1',
    boardId: 'zotero:ZPDF1',
    groupId: 'grp1',
    sortOrder: 2,
    role: 'excerpt',
    color: 'sky',
    title: 'Synthesis Claim',
    bodyMarkdown: 'Connects two sections.',
    sourceOrigin: 'local',
    pin: { pinned: true, minimized: false, globalPin: true, xRatio: 0.4, yRatio: 0.2, width: 300, height: 220 },
    createdAt: 10,
    updatedAt: 20,
    anchors: [
      { id: 'a1', docId: 'zotero:ZPDF1', chapterHref: 'page:1', kind: 'flow', startBlockId: 'b1', endBlockId: 'b2', quote: { exact: 'First passage' }, pageIndex: 0, pageLabel: '1' },
      { id: 'a2', docId: 'zotero:ZPDF1', chapterHref: 'page:2', kind: 'pdf-rect', quote: { exact: 'Second passage' }, pageIndex: 1, pageLabel: '2', rects: [[0.1, 0.1, 0.5, 0.2]] },
    ],
  }
  const roCard = {
    ...card,
    id: 'zotero-ann:RO1',
    sourceOrigin: 'zotero-readonly',
    title: '',
    anchors: [card.anchors[1]],
  }

  const md = highlights.formatCardsMarkdown(book, toc, [card, roCard])
  assert.match(md, /# 《Active Paper》标注与卡片（2 张）/)
  assert.match(md, /Zotero itemKey: `PARENT1`/)
  assert.match(md, /\*\*\[摘录\]\*\* Synthesis Claim/)
  assert.match(md, /来源：p\.1 · `b1`-`b2`/)
  assert.match(md, /\*\*\[摘录 · Zotero\]\*\*/)

  const upsert = state.cardToUpsertInput(card, { color: 'rose' })
  assert.equal(upsert.color, 'rose')
  assert.deepEqual(upsert.pin, card.pin)
  assert.equal(upsert.groupId, 'grp1')
  assert.equal(upsert.anchors?.length, 2)
})

test('PDF crop helpers normalize coordinates, format crop asset hrefs, and extract overlapping text blocks', async () => {
  globalThis.matchMedia = () => ({ matches: false })
  try {
    const pdfView = await import('../src/pdf-view.ts')

    assert.equal(pdfView.effectivePDFMode('page'), 'page')
    assert.equal(pdfView.effectivePDFMode('flow'), 'flow')
    assert.equal(pdfView.effectivePDFMode('reflow'), 'flow')
    assert.equal(pdfView.effectivePDFMode('split'), 'page')
    assert.equal(pdfView.effectivePDFMode(undefined), 'page')

    assert.deepEqual(
      pdfView.normalizeCropRect(0.82, 0.65, -0.1, 0.12),
      [0, 0.12, 0.82, 0.65],
    )
    assert.deepEqual(
      pdfView.normalizeCropRect(0.123456, 0.2, 0.54321, 1.4),
      [0.1235, 0.2, 0.5432, 1],
    )
    assert.equal(pdfView.normalizeCropRect(0.2, 0.2, 0.21, 0.5), undefined)
    assert.equal(pdfView.normalizeCropRect(0.2, 0.2, 0.5, 0.214), undefined)
    assert.equal(pdfView.normalizeCropRect(Number.NaN, 0.1, 0.5, 0.5), undefined)

    assert.equal(
      pdfView.formatCropAssetHref(3, [0.125, 0.2, 0.65, 0.48]),
      'pdf:crop:3:0.1250,0.2000,0.6500,0.4800',
    )

    const blocks = [
      { blockId: 'b0', text: 'Header outside box', rect: [0.1, 0.04, 0.9, 0.09] },
      { blockId: 'b1', text: 'Figure 2: Latency curve', rect: [0.15, 0.22, 0.55, 0.27] },
      { blockId: 'b2', text: 'Axis label with 35% area overlap', rect: [0.1, 0.4, 0.5, 0.5] },
      { blockId: 'b3', text: 'Tiny corner touch (< 30%)', rect: [0.58, 0.48, 0.9, 0.68] },
    ]
    const cropBox = [0.12, 0.2, 0.62, 0.435]
    const overlap = pdfView.extractOverlappingBlocks(blocks, cropBox)
    assert.deepEqual(overlap.blockIds, ['b1', 'b2'])
    assert.equal(overlap.startBlockId, 'b1')
    assert.equal(overlap.endBlockId, 'b2')
    assert.equal(overlap.text, 'Figure 2: Latency curve\n\nAxis label with 35% area overlap')

    const anchorWithText = pdfView.buildPDFCropAnchor({
      docId: 'zotero:PDF1',
      chapterHref: 'page:4',
      pageIndex: 3,
      pageLabel: '14',
      rect: cropBox,
      blocks,
    })
    assert.equal(anchorWithText.kind, 'pdf-rect')
    assert.equal(anchorWithText.startBlockId, 'b1')
    assert.equal(anchorWithText.endBlockId, 'b2')
    assert.equal(anchorWithText.quote?.exact, 'Figure 2: Latency curve\n\nAxis label with 35% area overlap')
    assert.equal(anchorWithText.cropAssetHref, 'pdf:crop:3:0.1200,0.2000,0.6200,0.4350')

    const pureGraphicAnchor = pdfView.buildPDFCropAnchor({
      docId: 'zotero:PDF1',
      chapterHref: 'page:4',
      pageIndex: 3,
      pageLabel: '14',
      rect: [0.2, 0.75, 0.8, 0.92],
      blocks,
    })
    assert.equal(pureGraphicAnchor.startBlockId, undefined)
    assert.equal(pureGraphicAnchor.quote?.exact, '')
    assert.equal(pureGraphicAnchor.cropAssetHref, 'pdf:crop:3:0.2000,0.7500,0.8000,0.9200')
  } finally {
    delete globalThis.matchMedia
  }
})

test('workbench group ordering, card reordering, dissolution, and optional empty-title outline export', async () => {
  globalThis.matchMedia = () => ({ matches: false })
  try {
    const wb = await import('../src/workbench.ts')

    const gUntitled = wb.createCardGroup([], 'sage')
    assert.equal(gUntitled.title, '')
    assert.equal(gUntitled.color, 'sage')
    assert.equal(gUntitled.sortOrder, 0)

    const gTitled = { id: 'g-methods', title: '研究方法', color: 'sky', sortOrder: 20, collapsed: false }
    const gFirst = { id: 'g-untitled', title: '', color: 'amber', sortOrder: 5, collapsed: false }

    const orderedGroups = wb.orderCardGroups([gTitled, gFirst])
    assert.deepEqual(orderedGroups.map(g => g.id), ['g-untitled', 'g-methods'])

    const movedGroups = wb.reorderCardGroups(orderedGroups, 'g-methods', -1)
    assert.deepEqual(movedGroups.map(g => [g.id, g.sortOrder]), [
      ['g-methods', 0],
      ['g-untitled', 10],
    ])
    assert.deepEqual(wb.reorderCardGroups(movedGroups, 'g-methods', -1).map(g => g.id), ['g-methods', 'g-untitled'])

    const makeCard = (id, role, groupId, sortOrder, title, quote, origin = 'local', color = 'amber') => ({
      id,
      docId: 'zotero:DOC1',
      groupId,
      sortOrder,
      role,
      color,
      title,
      bodyMarkdown: `Note for ${id}`,
      sourceOrigin: origin,
      pin: { pinned: false, minimized: false, globalPin: false, xRatio: 0.5, yRatio: 0.1, width: 292, height: 220 },
      createdAt: sortOrder,
      updatedAt: sortOrder,
      anchors: quote
        ? [{ id: `${id}:0`, docId: 'zotero:DOC1', chapterHref: 'page:2', kind: 'flow', startBlockId: 'b4', endBlockId: 'b5', quote: { exact: quote }, pageIndex: 1, pageLabel: '2' }]
        : [],
    })

    const c1 = makeCard('c1', 'excerpt', 'g-untitled', 0, '', 'Untitled cluster quote A')
    const c2 = makeCard('c2', 'highlight', 'g-untitled', 10, 'Card Two', 'Untitled cluster quote B', 'local', 'rose')
    const c3 = makeCard('c3', 'synthesis', 'g-methods', 0, 'Method Synthesis', '')
    const cRo = makeCard('zotero-ann:1', 'highlight', '', 0, '', 'Zotero original highlight', 'zotero-readonly', 'sky')

    assert.equal(wb.matchesWorkbenchFilter(cRo, 'zotero', 'all'), true)
    assert.equal(wb.matchesWorkbenchFilter(c1, 'zotero', 'all'), false)
    assert.equal(wb.matchesWorkbenchFilter(c3, 'synthesis', 'amber'), true)
    assert.equal(wb.matchesWorkbenchFilter(c2, 'highlight', 'rose'), true)
    assert.equal(wb.matchesWorkbenchFilter(c2, 'highlight', 'sky'), false)

    const stepped = wb.moveCardInWorkbench([c1, c2, c3, cRo], movedGroups, { kind: 'step', cardId: 'c2', delta: -1 })
    assert.deepEqual(stepped.map(c => [c.id, c.groupId, c.sortOrder]), [
      ['c2', 'g-untitled', 0],
      ['c1', 'g-untitled', 10],
    ])
    assert.deepEqual(wb.moveCardInWorkbench([cRo], movedGroups, { kind: 'step', cardId: 'zotero-ann:1', delta: -1 }), [])

    const placed = wb.moveCardInWorkbench([c1, c2, c3, cRo], movedGroups, {
      kind: 'place',
      cardId: 'c1',
      targetGroupId: 'g-methods',
      targetCardId: 'c3',
      placement: 'before',
    })
    assert.deepEqual(placed.map(c => [c.id, c.groupId, c.sortOrder]), [
      ['c1', 'g-methods', 0],
      ['c3', 'g-methods', 10],
      ['c2', 'g-untitled', 0],
    ])

    const book = {
      kind: 'pdf',
      docId: 'zotero:DOC1',
      title: 'Liquid Active Reading',
      authors: 'Tashman',
      parentItemKey: 'ITEM9',
      hasProgress: true,
      progressPct: 40,
    }
    const outline = wb.formatWorkbenchOutlineMarkdown(book, [], movedGroups, [c1, c2, c3, cRo])
    assert.match(outline, /# 《Liquid Active Reading》卡片提纲（4 张）/)
    assert.match(outline, /## 研究方法/)
    assert.match(outline, /\n---\n\n- \*\*\[摘录\]\*\*/)
    assert.doesNotMatch(outline, /Group 1|Group 2/)
    assert.match(outline, /## 未分组/)
    assert.match(outline, /\*\*\[划线 · Zotero\]\*\*/)

    const dissolved = wb.dissolveCardGroup(movedGroups, [c1, c2, c3, cRo], 'g-untitled')
    assert.deepEqual(dissolved.groups.map(g => [g.id, g.sortOrder]), [['g-methods', 0]])
    assert.deepEqual(dissolved.updatedCards.map(c => [c.id, c.groupId, c.sortOrder]), [
      ['c1', '', 0],
      ['c2', '', 10],
    ])
  } finally {
    delete globalThis.matchMedia
  }
})

test('resolveFlowQuoteSpan resolves cross-block quotes captured across folded intermediate blocks', () => {
  const blocks = [
    { blockId: 'b0', text: 'Opening context: start of folded selection.' },
    { blockId: 'b1', text: 'Hidden intermediate paragraph omitted while folded.' },
    { blockId: 'b2', text: 'Visible bridge paragraph included in selection.' },
    { blockId: 'b3', text: 'Another folded paragraph omitted.' },
    { blockId: 'b4', text: 'End of folded selection. Trailing remarks.' },
  ]

  const startB0 = blocks[0].text.indexOf('start of folded')
  const endB2 = blocks[2].text.indexOf(' included')
  const quoteAcrossOneFold = highlights.buildCrossBlockQuote([blocks[0], blocks[2]], startB0, endB2)
  assert.deepEqual(highlights.resolveFlowQuoteSpan(blocks.slice(0, 3), 'b0', 'b2', quoteAcrossOneFold), [
    { blockId: 'b0', start: startB0, end: blocks[0].text.length },
    { blockId: 'b2', start: 0, end: endB2 },
  ])

  const endB4 = blocks[4].text.indexOf(' Trailing')
  const quoteWithBridgeAndFolds = highlights.buildCrossBlockQuote([blocks[0], blocks[2], blocks[4]], startB0, endB4)
  assert.deepEqual(highlights.resolveFlowQuoteSpan(blocks, 'b0', 'b4', quoteWithBridgeAndFolds), [
    { blockId: 'b0', start: startB0, end: blocks[0].text.length },
    { blockId: 'b2', start: 0, end: blocks[2].text.length },
    { blockId: 'b4', start: 0, end: endB4 },
  ])

  assert.equal(
    highlights.resolveFlowQuoteSpan(blocks.slice(0, 3), 'b0', 'b2', { exact: 'wrong start\n\nwrong end' }),
    undefined,
  )

  // resolveQuoteJump relocates across straddled page <-> flow block shifts even when line wraps differ (\n vs space).
  const physicalPageBlocks = [
    { blockId: 'b0', text: 'Continuation tail from previous physical page.' },
    { blockId: 'b1', text: 'First new paragraph\non straddled physical page.' },
    { blockId: 'b2', text: 'Second paragraph on straddled physical page.' },
  ]
  const relocated = highlights.resolveQuoteJump(physicalPageBlocks, {
    href: 'page:13',
    blockId: 'b0',
    quote: { exact: 'First new paragraph on straddled physical page.' },
    pulse: true,
  })
  assert.equal(relocated.blockId, 'b1')
})

test('mountHighlights and mountPDFPageStage isolate cross-book anchors and preserve nowrap PDF page count', async () => {
  class FakeText {
    constructor(data) {
      this.data = data
      this.length = data.length
      this.parentElement = { closest: () => null }
    }
  }
  class FakeRange {
    setStart(node, offset) { this.startContainer = node; this.startOffset = offset }
    setEnd(node, offset) { this.endContainer = node; this.endOffset = offset }
    getClientRects() { return [] }
  }
  class FakeHighlight {
    ranges = []
    add(range) { this.ranges.push(range) }
  }

  const makeBlock = (id, text) => {
    const textNode = new FakeText(text)
    const rails = []
    return {
      dataset: { blockId: id },
      textNode,
      rails,
      append(rail) {
        rail.remove = () => {
          const idx = rails.indexOf(rail)
          if (idx >= 0) rails.splice(idx, 1)
        }
        rails.push(rail)
      },
    }
  }

  const b0 = makeBlock('b0', 'Shared opening sentence in both Markdown files.')
  const b1 = makeBlock('b1', 'Second paragraph.')
  const blockList = [b0, b1]

  const prose = {
    querySelectorAll(sel) {
      if (sel === '[data-block-id]') return blockList
      if (sel === '.card-beacon-rail') return blockList.flatMap(b => [...b.rails])
      return []
    },
    querySelector(sel) {
      const m = sel.match(/^\[data-block-id="(.+)"\]$/)
      return m ? blockList.find(b => b.dataset.blockId === m[1]) ?? null : null
    },
    addEventListener() {},
  }
  const viewport = {
    addEventListener() {},
    append(child) { this.lastChild = child },
    classList: { add() {}, remove() {}, toggle() {} },
  }
  const view = { append() {}, getBoundingClientRect: () => ({ left: 0, top: 0, width: 430, bottom: 800 }) }
  const highlightMap = new Map()

  const createMockElement = () => {
    const el = {
      className: '',
      contentEditable: '',
      innerHTML: '',
      hidden: false,
      style: {},
      dataset: {},
      classList: { add() {}, remove() {}, toggle() {} },
      setAttribute() {},
      addEventListener() {},
      remove() {},
      replaceChildren() { this.innerHTML = '' },
      append() {},
      querySelector(sel) {
        if (sel === '.pdf-rect-layer') return this._rectLayer ??= createMockElement()
        if (sel === '.pdf-text-layer') return this._textLayer ??= createMockElement()
        if (sel === '.pdf-crop-layer') return this._cropLayer ??= createMockElement()
        if (sel === '.pdf-zoom-group') return this._zoomGroup ??= createMockElement()
        if (sel === '.pdf-stage') return this._stage ??= createMockElement()
        if (sel === '[data-pdf-loading]') return this._loading ??= createMockElement()
        if (sel === '.pdf-page-img') return this._img ??= createMockElement()
        return null
      },
      querySelectorAll() { return [] },
    }
    return el
  }

  globalThis.matchMedia = () => ({ matches: false })
  globalThis.Text = FakeText
  globalThis.Range = FakeRange
  globalThis.Highlight = FakeHighlight
  globalThis.NodeFilter = { SHOW_TEXT: 4 }
  globalThis.CSS = { escape: s => s, highlights: highlightMap }
  globalThis.IntersectionObserver = class { observe() {} unobserve() {} disconnect() {} }
  globalThis.document = {
    addEventListener() {},
    createElement: () => createMockElement(),
    createTreeWalker(block) {
      let yielded = false
      return {
        nextNode() {
          if (yielded) return null
          yielded = true
          return block.textNode
        },
      }
    },
  }

  try {
    const basePin = { pinned: true, minimized: false, globalPin: true, xRatio: 0.5, yRatio: 0.1, width: 292, height: 220 }
    const foreignCard = {
      id: 'card-docA',
      docId: 'md:docA',
      sortOrder: 0,
      role: 'excerpt',
      color: 'amber',
      title: 'Global pinned from docA',
      bodyMarkdown: 'Should never paint on docB',
      sourceOrigin: 'local',
      pin: basePin,
      createdAt: 1,
      updatedAt: 1,
      anchors: [{
        id: 'a-docA',
        docId: 'md:docA',
        chapterHref: 'document.md',
        kind: 'flow',
        startBlockId: 'b0',
        endBlockId: 'b0',
        quote: { exact: 'Shared opening sentence' },
        pageIndex: 0,
      }],
    }
    const crossAnchorCard = {
      ...foreignCard,
      id: 'card-mixed',
      docId: 'md:docB',
      anchors: [{ ...foreignCard.anchors[0], id: 'a-foreign-on-local-card', docId: 'md:docA' }],
    }

    const controller = new AbortController()
    const surface = highlights.mountHighlights(prose, viewport, view, [foreignCard, crossAnchorCard], {
      docId: 'md:docB',
      chapterHref: 'document.md',
      pageIndex: 0,
      canAttach: false,
      canMessage: false,
      getActiveLinkTarget: () => undefined,
      getPendingFoldStart: () => undefined,
      saveHighlightCard: async () => foreignCard,
      updateCardColorOrNote: async () => foreignCard,
      pinExcerpt: async () => foreignCard,
      linkToActiveCard: async () => foreignCard,
      foldSelection: () => {},
      removeCard: async () => {},
      focusOrPromoteCard: () => {},
      attachSelection: async () => {},
      askSelection: async () => {},
      copySelection: async () => {},
      onError: () => {},
    }, controller.signal)

    assert.equal(b0.rails.length, 0)
    assert.equal(highlightMap.get('sr-hl-amber').ranges.length, 0)

    const localCard = {
      ...foreignCard,
      id: 'card-docB',
      docId: 'md:docB',
      anchors: [{ ...foreignCard.anchors[0], id: 'a-docB', docId: 'md:docB' }],
    }
    surface.draw([foreignCard, localCard])
    assert.equal(b0.rails.length, 1)
    assert.match(b0.rails[0].innerHTML, /data-beacon-card="card-docB"/)
    assert.equal(highlightMap.get('sr-hl-amber').ranges.length, 1)
    const shifted = { ...localCard.anchors[0], startBlockId: 'b1', endBlockId: 'b1' }
    surface.draw([{ ...localCard, anchors: [shifted] }])
    const [painted] = highlightMap.get('sr-hl-amber').ranges
    assert.equal(painted.startContainer, b0.textNode)
    assert.equal(painted.endOffset, 'Shared opening sentence'.length)
    assert.equal(b1.rails.length, 0)
    assert.equal(surface.locations.get(shifted).startBlockId, 'b0')
    assert.equal(surface.locations.get(shifted).endBlockId, 'b0')
    assert.equal(shifted.startBlockId, 'b1')
    controller.abort()

    const { mountPDFPageStage } = await import('../src/pdf-view.ts')
    const pdfAbort = new AbortController()
    const foreignRectCard = {
      ...foreignCard,
      id: 'pdf-foreign',
      docId: 'pdf:A',
      anchors: [{
        id: 'pa-foreign',
        docId: 'pdf:A',
        chapterHref: 'page:1',
        kind: 'pdf-rect',
        quote: { exact: '' },
        pageIndex: 0,
        rects: [[0.1, 0.1, 0.5, 0.3]],
      }],
    }
    const otherPageRectCard = {
      ...foreignCard,
      id: 'pdf-page2',
      docId: 'pdf:B',
      anchors: [{
        id: 'pa-page2',
        docId: 'pdf:B',
        chapterHref: 'page:2',
        kind: 'pdf-rect',
        quote: { exact: '' },
        pageIndex: 0,
        rects: [[0.2, 0.2, 0.6, 0.4]],
      }],
    }
    const localRectCard = {
      ...foreignCard,
      id: 'pdf-local',
      docId: 'pdf:B',
      anchors: [{
        id: 'pa-local',
        docId: 'pdf:B',
        chapterHref: 'page:1',
        kind: 'pdf-rect',
        quote: { exact: '' },
        pageIndex: 0,
        rects: [[0.15, 0.2, 0.45, 0.35]],
      }],
    }
    const stage = mountPDFPageStage({
      viewport,
      book: { docId: 'pdf:B', kind: 'pdf', title: 'Doc B', hasProgress: false, progressPct: 0 },
      chapter: { docId: 'pdf:B', chapterHref: 'page:1', spineIndex: 0, spineCount: 12, title: 'Page 1', html: '', highlights: [] },
      pdfPage: { pageIndex: 0, pageLabel: '1', widthPt: 612, heightPt: 792, assetHref: 'pdf:page:0', blocks: [] },
      initialCards: [foreignRectCard, otherPageRectCard],
      initialZoom: 'fit',
      initialCropMode: false,
      sourceLabel: '/tmp/docB.pdf',
      getActiveLinkTarget: () => undefined,
      onZoomChange: () => {},
      onCropModeChange: () => {},
      onFocusCard: () => {},
      onPinCropCard: async () => {},
      onLinkCropToActive: async () => {},
      onSaveCropToWorkbench: async () => {},
      onError: () => {},
      signal: pdfAbort.signal,
    })
    assert.match(viewport.lastChild.innerHTML, /<span class="pdf-page-count">第 1 \/ 12 页<\/span>/)
    assert.equal(viewport.lastChild._rectLayer.innerHTML, '')

    stage.setCards([foreignRectCard, otherPageRectCard, localRectCard])
    assert.match(viewport.lastChild._rectLayer.innerHTML, /data-rect-hit="0"/)
    assert.doesNotMatch(viewport.lastChild._rectLayer.innerHTML, /data-rect-hit="1"/)
    pdfAbort.abort()
  } finally {
    delete globalThis.document
    delete globalThis.IntersectionObserver
    delete globalThis.CSS
    delete globalThis.NodeFilter
    delete globalThis.Highlight
    delete globalThis.Range
    delete globalThis.Text
    delete globalThis.matchMedia
  }
})

test('recommendation prompt builders cover built-in fallback and optional tool enhancements cleanly', () => {
  const discover = state.buildDiscoverPrompt()
  assert.match(discover, /sideread-recommend/)
  assert.match(discover, /sideread_list_library/)
  assert.match(discover, /若.*zsemantic.*zfulltext/)
  assert.match(discover, /with-secrets/)
  assert.match(discover, /若.*search-router/)
  assert.match(discover, /arXiv \/ Crossref \/ OpenAlex/)
  assert.match(discover, /sideread_set_recommendations/)
  assert.match(discover, /open_sideread/)
  assert.match(discover, /明确确认/)
  assert.match(discover, /若环境可用.*browser-scholar.*zlib.*zotero-cli/)

  const fullPrompt = state.buildExternalImportPrompt({
    id: 'rec-2',
    kind: 'external',
    title: 'Code Without Copyright',
    authors: 'Amol Maitra',
    year: '2026',
    reason: 'Core comparative paper',
    doi: '10.2139/ssrn.12345',
    url: 'https://example.org/paper.pdf',
    source: 'exa',
  })
  assert.match(fullPrompt, /题名：Code Without Copyright/)
  assert.match(fullPrompt, /作者：Amol Maitra/)
  assert.match(fullPrompt, /年份：2026/)
  assert.match(fullPrompt, /DOI：10\.2139\/ssrn\.12345/)
  assert.match(fullPrompt, /链接：https:\/\/example\.org\/paper\.pdf/)
  assert.match(fullPrompt, /开放获取直链或 arXiv/)
  assert.match(fullPrompt, /若当前环境可用.*browser-scholar.*zlib/)
  assert.match(fullPrompt, /若环境装有 `zotero-cli`/)
  assert.match(fullPrompt, /若无 `zotero-cli`/)
  assert.match(fullPrompt, /手动拖入 Zotero/)
  assert.match(fullPrompt, /open_sideread/)

  const minimalPrompt = state.buildExternalImportPrompt({
    id: 'rec-3',
    kind: 'external',
    title: 'Minimal Title',
    reason: 'Direct hit',
  })
  assert.match(minimalPrompt, /题名：Minimal Title/)
  assert.doesNotMatch(minimalPrompt, /作者：|年份：|DOI：|链接：|undefined/)
})

test('safeColor and safeRoleLabel sanitize untrusted or unknown enum inputs with safe fallbacks', () => {
  for (const valid of state.colors) {
    assert.equal(state.safeColor(valid), valid)
  }
  assert.equal(state.safeColor('amber" onclick="alert(1)'), 'amber')
  assert.equal(state.safeColor(''), 'amber')
  assert.equal(state.safeColor('purple'), 'amber')
  assert.equal(state.safeColor(undefined), 'amber')
  assert.equal(state.safeColor(null), 'amber')
  assert.equal(state.safeColor(42), 'amber')

  assert.equal(state.safeRoleLabel('highlight'), '高亮')
  assert.equal(state.safeRoleLabel('excerpt'), '摘录')
  assert.equal(state.safeRoleLabel('synthesis'), '写作卡')
  assert.equal(state.safeRoleLabel('footnote-pin'), '脚注')
  assert.equal(state.safeRoleLabel('unknown-role'), '卡片')
  assert.equal(state.safeRoleLabel(undefined), '卡片')
  assert.equal(state.safeRoleLabel(null), '卡片')
  assert.equal(state.safeRoleLabel('<script>alert(1)</script>'), '卡片')
  assert.equal(
    state.safeRoleLabel('synthesis', { highlight: '划线', excerpt: '摘录', synthesis: '写作综合', 'footnote-pin': '脚注钉住' }),
    '写作综合',
  )
  assert.equal(
    state.safeRoleLabel('bogus', { highlight: '划线', excerpt: '摘录', synthesis: '写作综合', 'footnote-pin': '脚注钉住' }),
    '卡片',
  )
})

test('a saved page:1 flow highlight moves from b1 to b0 after page-number removal', () => {
  const blocks = [{ blockId: 'b0', text: 'Original paragraph' }, { blockId: 'b1', text: 'Other paragraph' }]
  const quote = { exact: 'Original paragraph' }
  assert.deepEqual(highlights.resolveFlowQuoteSpan(blocks, 'b1', 'b1', quote), [{ blockId: 'b0', start: 0, end: 18 }])
  assert.equal(highlights.resolveFlowQuoteSpan(blocks, 'b1', 'b1', { exact: '' }), undefined)
})

test('card jumps use the relocated flow quote and keep the stored target on a miss', () => {
  const blocks = [{ blockId: 'b0', text: 'Original paragraph' }, { blockId: 'b1', text: 'Other paragraph' }]
  const [anchor] = state.legacyHighlightToCard({
    id: 'h', docId: 'pdf:a', chapterHref: 'page:1', blockId: 'b1', quote: { exact: 'Original paragraph' },
  }).anchors
  const target = highlights.anchorJump(anchor)
  assert.equal(highlights.resolveQuoteJump(blocks, target).blockId, 'b0')
  assert.equal(highlights.resolveQuoteJump(blocks.slice(1), target).blockId, 'b1')
  assert.equal(highlights.resolveQuoteJump(blocks, { href: 'page:1', blockId: 'b1' }).blockId, 'b1')
  assert.equal(anchor.startBlockId, 'b1')
})

test('missing or shifted flow ranges use context, then distance for unqualified repeated quotes', () => {
  const blocks = ['First echo', 'middle', 'second echo', 'tail', 'last'].map((text, i) => ({ blockId: 'b' + i, text }))
  const resolve = (start, end, exact, context) => highlights.resolveFlowQuoteSpan(blocks, start, end, { exact, ...context })
  assert.deepEqual(resolve('b3', 'b3', 'echo'), [{ blockId: 'b2', start: 7, end: 11 }])
  assert.deepEqual(resolve('gone', 'gone', 'echo'), [{ blockId: 'b0', start: 6, end: 10 }])
  assert.deepEqual(resolve('b3', 'b4', 'echo', { prefix: 'First ' }), [{ blockId: 'b0', start: 6, end: 10 }])
  assert.deepEqual(resolve('b3', 'gone', 'echo\n\ntai'), [
    { blockId: 'b2', start: 7, end: 11 },
    { blockId: 'b3', start: 0, end: 3 },
  ])
  assert.deepEqual(resolve('b2', 'b2', 'echo', { prefix: 'First ' }), [{ blockId: 'b2', start: 7, end: 11 }])
})
