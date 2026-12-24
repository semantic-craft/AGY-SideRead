import assert from 'node:assert/strict'
import { test } from 'node:test'
import { setImmediate as flush } from 'node:timers/promises'
import { App } from '@modelcontextprotocol/ext-apps'
import { blockText, rangeInBlock } from '../src/highlights.ts'
import * as pdf from '../src/pdf-view.ts'

test('only display URLs of PDF page, crop and tile assets follow appearance', () => {
  const rect = [0, 0.25, 0.5, 1]
  const crop = 'pdf:crop:2:0.0000,0.2500,0.5000,1.0000'
  const anchor = pdf.buildPDFCropAnchor({ docId: 'doc', chapterHref: 'page:3', pageIndex: 2, rect, blocks: [] })
  assert.equal(anchor.cropAssetHref, crop)
  for (const href of ['pdf:page:2', crop, 'pdf:tile:2:216:0,0,0.5,0.3333']) {
    assert.equal(pdf.themedPDFAssetHref(href, 'dark'), href + '?theme=dark')
    assert.equal(pdf.themedPDFAssetHref(href + '?theme=light', 'dark'), href + '?theme=dark')
    assert.equal(pdf.themedPDFAssetHref(href + '?theme=dark', 'light'), href)
    assert.equal(pdf.themedPDFAssetHref(href + '?theme=dark'), href)
  }
  for (const href of ['pdf:cover:2', 'book.png?theme=light', 'epub:page:2']) {
    assert.equal(pdf.themedPDFAssetHref(href, 'dark'), href)
  }
})

class StageElement extends EventTarget {
  hidden = false
  style = {}
  dataset = {}
  children = []
  classList = { add() {}, remove() {}, toggle() {} }
  append(child) { this.children.push(child) }
  replaceChildren() { this.children = [] }
  remove() {}
  closest() { return this }
  querySelectorAll() { return [] }
}

function mount(t, { blocks = [], zoom = 'fit', appearance = 'light', observe = false, respond } = {}) {
  t.mock.timers.enable({ apis: ['setTimeout'] })
  const controller = new AbortController()
  const viewport = new StageElement()
  const root = { dataset: { appearance } }
  const parts = new Map()
  const images = []
  const requests = []
  const errors = []
  const observers = []
  let mutations
  function element(tag) {
    const el = new StageElement()
    if (tag === 'img') {
      images.push(el)
      el.replaceWith = next => parts.set('.pdf-page-img', next)
    }
    el.querySelector = sel => {
      if (!parts.has(sel)) {
        const child = element(sel === '.pdf-page-img' ? 'img' : 'div')
        child.hidden = sel === '.pdf-page-img'
        parts.set(sel, child)
      }
      return parts.get(sel)
    }
    return el
  }
  class Observer {
    targets = new Set()
    constructor(callback, options) {
      this.callback = callback
      this.options = options
      observers.push(this)
    }
    observe(target) { this.targets.add(target) }
    unobserve(target) { this.targets.delete(target) }
    disconnect() { this.targets.clear() }
    intersect(target, isIntersecting = true) { this.callback([{ target, isIntersecting }]) }
  }
  const globals = {
    document: { documentElement: root, createElement: element },
    Element: StageElement,
    IntersectionObserver: observe ? Observer : undefined,
    MutationObserver: class {
      constructor(callback) { this.callback = callback }
      observe(target, options) {
        assert.equal(target, root)
        assert.deepEqual(options.attributeFilter, ['data-appearance'])
        mutations = this.callback
      }
      disconnect() { mutations = undefined }
    },
  }
  Object.assign(globalThis, globals)
  t.after(() => {
    controller.abort()
    for (const key of Object.keys(globals)) delete globalThis[key]
  })
  t.mock.method(App.prototype, 'callServerTool', async ({ name, arguments: args }, { signal }) => {
    assert.equal(name, 'sideread_app_get_asset')
    assert.equal(args.docId, 'doc')
    const href = args.assetHref
    requests.push({ href, signal })
    await respond?.(href, signal)
    return { content: [], structuredContent: { dataUri: 'data:image/png,' + href, mimeType: 'image/png' } }
  })
  const loaded = t.mock.fn()
  const stage = pdf.mountPDFPageStage({
    viewport, book: { docId: 'doc' }, chapter: { chapterHref: 'page:3', spineIndex: 2, spineCount: 4 },
    pdfPage: { pageIndex: 2, pageLabel: '3', widthPt: 600, heightPt: 800, assetHref: 'pdf:page:2', blocks },
    initialCards: [], initialZoom: zoom, initialCropMode: false, sourceLabel: 'test.pdf',
    onZoomChange() {}, onPageImageLoaded: loaded, onError: error => errors.push(error), signal: controller.signal,
  })
  return {
    stage, viewport, observers, requests, images, loaded, errors,
    page: () => parts.get('.pdf-page-img'),
    tiles: () => parts.get('.pdf-tile-layer').children,
    changeZoom(pdfZoom) {
      const target = new StageElement()
      target.dataset.pdfZoom = pdfZoom
      parts.get('.pdf-zoom-group').onclick({ target })
    },
    theme(value) {
      root.dataset.appearance = value
      mutations()
    },
    abort() {
      controller.abort()
      assert.equal(mutations, undefined)
    },
  }
}

test('one positioned block per anchor, block-relative lines and exact cross-line highlight offsets', t => {
  const blocks = [
    { blockId: 'a', rect: [0.2, 0.1, 0.6, 0.3], text: 'A & <B>  中文🙂', lines: [
      { text: 'A & <B> ', rect: [0.3, 0.1, 0.6, 0.15] },
      { text: ' 中文🙂', rect: [0.2, 0.25, 0.4, 0.3] },
    ] },
    { blockId: 'figure', rect: [0.1, 0.4, 0.8, 0.7], text: '' },
    { blockId: 'legacy', rect: [0, 0.7, 1, 0.8], text: 'old & text', lines: [] },
    { blockId: 'tiny', rect: [0, 0, 0, 0], text: 'x', lines: [{ text: 'x', rect: [0, 0, 0, 0] }] },
  ]
  const { stage } = mount(t, { blocks })
  const markup = stage.textLayer.innerHTML
  assert.deepEqual([...markup.matchAll(/data-block-id="([^"]+)"/g)].map(m => m[1]), ['a', 'figure', 'legacy', 'tiny'])
  assert.doesNotMatch(markup, /NaN|Infinity/)
  const [first, figure, legacy] = markup.split('</div>')
  assert.match(first, /data-has-lines="1"/)
  assert.match(first, /left:20\.000%;top:10\.000%;width:40\.000%;height:20\.000%.*pointer-events:none/)
  const lines = [...first.matchAll(/<span class="pdf-text-line" style="([^"]+)">/g)]
  assert.equal(lines.length, 2)
  assert.match(lines[0][1], /left:25\.000%;top:0\.000%;width:75\.000%;height:25\.000%/)
  assert.match(lines[1][1], /left:0\.000%;top:75\.000%;width:50\.000%;height:25\.000%/)
  assert.match(lines[0][1], /font-size:[\d.]+cqw.*white-space:pre.*pointer-events:auto/)
  assert.match(figure, /class="pdf-text-block is-anchor-only".*width:70\.000%;height:30\.000%.*pointer-events:none"?>$/)
  assert.match(legacy, /is-unmapped/)
  assert.match(legacy, />old &amp; text$/)

  // Keep every text run, including any accidental whitespace between tags.
  class Text {
    constructor(data) { this.data = data; this.length = data.length }
  }
  const nodes = first.split(/<[^>]*>/).filter(Boolean).map(s =>
    new Text(s.replaceAll('&lt;', '<').replaceAll('&gt;', '>').replaceAll('&amp;', '&')))
  globalThis.Text = Text
  globalThis.NodeFilter = { SHOW_TEXT: 4 }
  globalThis.Range = class {
    setStart(node, offset) { this.start = [node, offset] }
    setEnd(node, offset) { this.end = [node, offset] }
  }
  t.after(() => { delete globalThis.Text; delete globalThis.NodeFilter; delete globalThis.Range })
  document.createTreeWalker = () => {
    const iter = nodes.values()
    return { nextNode: () => iter.next().value }
  }
  assert.equal(blockText(stage.textLayer).text, blocks[0].text)
  const range = rangeInBlock(stage.textLayer, 2, 10)
  assert.deepEqual(range.start, [nodes[0], 2])
  assert.deepEqual(range.end, [nodes[1], 2])
})

test('theme swaps only loaded previews, ignores stale loads and restores progress once', async t => {
  const view = mount(t, { appearance: 'dark' })
  await flush()
  assert.equal(view.requests[0].href, 'pdf:page:2?theme=dark')
  view.images.at(-1).dispatchEvent(new Event('load'))
  const original = view.page()
  assert.equal(original.hidden, false)
  view.theme('dark')
  view.theme('light')
  await flush()
  assert.equal(view.requests.length, 2)
  assert.equal(view.requests[1].href, 'pdf:page:2')
  assert.equal(view.page(), original)
  const stale = view.images.at(-1)
  view.theme('dark')
  await flush()
  stale.dispatchEvent(new Event('load'))
  assert.equal(view.page(), original)
  view.images.at(-1).dispatchEvent(new Event('load'))
  view.theme('light')
  await flush()
  view.images.at(-1).dispatchEvent(new Event('load'))
  assert.equal(view.page().src, 'data:image/png,pdf:page:2')
  assert.equal(view.loaded.mock.callCount(), 1)
  view.abort()
  assert.equal(view.requests.at(-1).signal.aborted, true)
})

test('a renderer without dark assets still provides a first preview', async t => {
  const view = mount(t, { appearance: 'dark', respond(href) {
    if (href.includes('?theme=')) throw new Error('invalid PDF page asset href')
  } })
  await flush()
  assert.deepEqual(view.requests.map(r => r.href), ['pdf:page:2?theme=dark', 'pdf:page:2'])
  view.images.at(-1).dispatchEvent(new Event('load'))
  assert.equal(view.page().src, 'data:image/png,pdf:page:2')
  assert.deepEqual(view.errors, [])
})

test('zoom settles for 100ms, loads six tiles without observers and clears on zoom out', async t => {
  const view = mount(t, { respond(href) { if (href.endsWith('0.5,1')) throw new Error('missing tile') } })
  assert.match(view.viewport.children[0].innerHTML, /class="pdf-page-img"[^>]*>\s*<div class="pdf-tile-layer"[^>]*><\/div>\s*<div class="pdf-rect-layer"/)
  view.changeZoom('160')
  t.mock.timers.tick(60)
  view.changeZoom('130')
  t.mock.timers.tick(99)
  await flush()
  assert.equal(view.requests.length, 1)
  t.mock.timers.tick(1)
  await flush()
  assert.deepEqual(view.requests.slice(1).map(r => r.href), [
    'pdf:tile:2:216:0,0,0.5,0.3333', 'pdf:tile:2:216:0.5,0,1,0.3333',
    'pdf:tile:2:216:0,0.3333,0.5,0.6667', 'pdf:tile:2:216:0.5,0.3333,1,0.6667',
    'pdf:tile:2:216:0,0.6667,0.5,1', 'pdf:tile:2:216:0.5,0.6667,1,1',
  ])
  const tile = view.tiles()[0]
  assert.equal(tile.className, 'pdf-tile-img')
  assert.equal(tile.style.visibility, 'hidden')
  tile.dispatchEvent(new Event('load'))
  assert.equal(tile.style.visibility, 'visible')
  assert.deepEqual(view.errors, [])
  view.changeZoom('100')
  assert.equal(view.tiles().length, 0)
  assert.ok(view.requests.slice(1).every(r => r.signal.aborted))
  view.changeZoom('160')
  view.changeZoom('fit')
  t.mock.timers.tick(100)
  await flush()
  assert.equal(view.requests.length, 7)
})

test('lazy page and viewport tiles track theme, cancel pending requests and disconnect on abort', async t => {
  const view = mount(t, { observe: true, zoom: '160', respond(href, signal) {
    if (href.startsWith('pdf:tile:')) return new Promise(resolve => signal.addEventListener('abort', resolve))
  } })
  const page = view.observers[0]
  view.theme('dark')
  await flush()
  assert.equal(view.requests.length, 0)
  page.intersect([...page.targets][0])
  t.mock.timers.tick(100)
  const tiles = view.observers.at(-1)
  assert.equal(tiles.options.root, view.viewport)
  assert.equal(tiles.options.rootMargin, '160px')
  assert.equal(tiles.targets.size, 6)
  const [first, second] = tiles.targets
  tiles.intersect(first, false)
  tiles.intersect(second)
  await flush()
  assert.deepEqual(view.requests.map(r => r.href), ['pdf:page:2?theme=dark', 'pdf:tile:2:264:0.5,0,1,0.3333?theme=dark'])
  assert.equal(tiles.targets.has(second), false)
  view.theme('light')
  assert.equal(view.requests[1].signal.aborted, true)
  assert.equal(tiles.targets.size, 0)
  t.mock.timers.tick(100)
  const next = view.observers.at(-1)
  next.intersect([...next.targets][0])
  await flush()
  assert.equal(view.requests.at(-1).href, 'pdf:tile:2:264:0,0,0.5,0.3333')
  view.abort()
  assert.equal(view.requests.at(-1).signal.aborted, true)
  assert.equal(next.targets.size, 0)
  assert.equal(view.tiles().length, 0)
})

test('physical glyph positions keep exact text offsets at any zoom', t => {
  const rect = [0.1, 0.2, 0.8, 0.3]
  const text = '挑🙂<&'
  const { stage } = mount(t, { zoom: '160', blocks: [
    { blockId: 'b1', rect, text, lines: [{ text, rect, ends: [3000, 5700, 7000, 10000] }] },
  ] })
  const markup = stage.textLayer.innerHTML
  assert.deepEqual([...markup.matchAll(/class="pdf-glyph" style="width:([\d.]+)%"/g)].map(m => Number(m[1])), [30, 27, 13, 30])
  assert.equal(markup.replace(/<[^>]+>/g, ''), '挑🙂&lt;&amp;')
})
