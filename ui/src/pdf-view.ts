import { call, escapeHTML as html } from './api.ts'
import { icon } from './icons.ts'
import { TEST_IDS } from './selectors.ts'
import { safeColor } from './state.ts'
import type {
  Book, Chapter, PDFMode, PDFPageLayout, PDFRect, PDFRectCardAnchorInput, PDFTextBlock, ReadingCard,
} from './state.ts'

export const pdfZoomLevels = ['fit', '100', '130', '160'] as const
export type PDFZoom = typeof pdfZoomLevels[number]

export function isPDFZoom(value: string | undefined): value is PDFZoom {
  return value === 'fit' || value === '100' || value === '130' || value === '160'
}

export function effectivePDFMode(mode: PDFMode | undefined): 'page' | 'flow' {
  return mode === 'flow' || mode === 'reflow' ? 'flow' : 'page'
}

function clamp01(value: number): number {
  if (!Number.isFinite(value)) return 0
  return Math.max(0, Math.min(1, value))
}

function round4(value: number): number {
  return Math.round(value * 10000) / 10000
}

export function normalizeCropRect(
  startX: number,
  startY: number,
  endX: number,
  endY: number,
  minSpan = 0.015,
): PDFRect | undefined {
  if (!Number.isFinite(startX) || !Number.isFinite(startY) || !Number.isFinite(endX) || !Number.isFinite(endY)) {
    return undefined
  }
  const sx = clamp01(startX)
  const sy = clamp01(startY)
  const ex = clamp01(endX)
  const ey = clamp01(endY)
  const x0 = round4(Math.min(sx, ex))
  const y0 = round4(Math.min(sy, ey))
  const x1 = round4(Math.max(sx, ex))
  const y1 = round4(Math.max(sy, ey))
  if (x1 - x0 < minSpan || y1 - y0 < minSpan) return undefined
  if (x0 < 0 || x1 > 1 || y0 < 0 || y1 > 1 || x0 >= x1 || y0 >= y1) return undefined
  return [x0, y0, x1, y1]
}

export function formatCropAssetHref(pageIndex: number, rect: PDFRect): string {
  const safePage = Math.max(0, Math.floor(pageIndex))
  const x0 = clamp01(rect[0]).toFixed(4)
  const y0 = clamp01(rect[1]).toFixed(4)
  const x1 = clamp01(rect[2]).toFixed(4)
  const y1 = clamp01(rect[3]).toFixed(4)
  return `pdf:crop:${safePage}:${x0},${y0},${x1},${y1}`
}

export function themedPDFAssetHref(assetHref: string, appearance?: string): string {
  if (!/^pdf:(page|crop|tile):/.test(assetHref)) return assetHref
  const base = assetHref.replace(/\?theme=.*$/, '')
  return appearance === 'dark' ? `${base}?theme=dark` : base
}

export type CropBlockOverlap = {
  text: string
  startBlockId?: string
  endBlockId?: string
  blockIds: string[]
}

export function extractOverlappingBlocks(
  blocks: readonly PDFTextBlock[],
  box: PDFRect,
  minOverlapRatio = 0.3,
): CropBlockOverlap {
  const [qx0, qy0, qx1, qy1] = box
  const matched: PDFTextBlock[] = []

  for (const block of blocks) {
    const [bx0, by0, bx1, by1] = block.rect
    const bw = Math.max(0, bx1 - bx0)
    const bh = Math.max(0, by1 - by0)
    if (bw <= 0 || bh <= 0) continue

    const cx = (bx0 + bx1) * 0.5
    const cy = (by0 + by1) * 0.5
    const centerInside = cx >= qx0 && cx <= qx1 && cy >= qy0 && cy <= qy1

    const ix = Math.max(0, Math.min(bx1, qx1) - Math.max(bx0, qx0))
    const iy = Math.max(0, Math.min(by1, qy1) - Math.max(by0, qy0))
    const overlapRatio = (ix * iy) / (bw * bh)

    if (centerInside || overlapRatio >= minOverlapRatio) {
      matched.push(block)
    }
  }

  const blockIds = matched.map(item => item.blockId)
  const text = matched
    .map(item => item.text.trim())
    .filter(Boolean)
    .join('\n\n')

  return {
    text,
    startBlockId: blockIds[0],
    endBlockId: blockIds.length > 0 ? blockIds[blockIds.length - 1] : undefined,
    blockIds,
  }
}

export function buildPDFCropAnchor(params: {
  docId: string
  chapterHref: string
  pageIndex: number
  pageLabel?: string
  rect: PDFRect
  blocks: readonly PDFTextBlock[]
}): PDFRectCardAnchorInput {
  const overlap = extractOverlappingBlocks(params.blocks, params.rect)
  return {
    docId: params.docId,
    chapterHref: params.chapterHref,
    kind: 'pdf-rect',
    ...(overlap.startBlockId ? { startBlockId: overlap.startBlockId } : {}),
    ...(overlap.endBlockId ? { endBlockId: overlap.endBlockId } : {}),
    ...(overlap.text ? { quote: { exact: overlap.text } } : { quote: { exact: '' } }),
    pageIndex: Math.max(0, Math.floor(params.pageIndex)),
    pageLabel: params.pageLabel,
    rects: [params.rect],
    cropAssetHref: formatCropAssetHref(params.pageIndex, params.rect),
  }
}

// Keep offsets identical to the flow text, including spaces inserted by the
// reading engine. Percentages follow the page through zoom and pane resizing.
function lineMarkup(text: string, ends?: number[]): string {
  const escape = (s: string) => html(s).replaceAll('\r', '&#13;')
  const chars = Array.from(text)
  if (!ends || ends.length !== chars.length || ends.at(-1) !== 10000 ||
      ends.some((edge, i) => !Number.isInteger(edge) || edge < (ends[i - 1] ?? 0))) return escape(text)
  return chars.map((char, i) =>
    `<span class="pdf-glyph" style="width:${(ends[i] - (ends[i - 1] ?? 0)) / 100}%">${escape(char)}</span>`,
  ).join('')
}

function boxStyle(left: number, top: number, width: number, height: number): string {
  return `left:${(left * 100).toFixed(3)}%;top:${(top * 100).toFixed(3)}%;width:${(width * 100).toFixed(3)}%;height:${(height * 100).toFixed(3)}%`
}

function renderTextBlock(block: PDFTextBlock, widthPt: number, heightPt: number): string {
  const [x0, y0, x1, y1] = block.rect.map(clamp01)
  const width = Math.max(0.002, x1 - x0)
  const height = Math.max(0.002, y1 - y0)
  const box = boxStyle(x0, y0, width, height)
  const id = html(block.blockId)
  if (!block.text) {
    return `<div class="pdf-text-block is-anchor-only" data-block-id="${id}" style="${box};pointer-events:none"></div>`
  }
  if (!block.lines?.length) {
    // Guessing the font and wrapping the paragraph can silently quote a different line.
    return `<div class="pdf-text-block is-unmapped" data-block-id="${id}" style="${box}">${html(block.text)}</div>`
  }

  // Only the outer block is a scroll anchor. Even whitespace between spans shifts highlight offsets.
  const lines = block.lines.map(({ rect: [lx0, ly0, lx1, ly1], text, ends }) => {
    const left = clamp01((lx0 - x0) / width)
    const top = clamp01((ly0 - y0) / height)
    const w = Math.max(0, clamp01((lx1 - x0) / width) - left)
    const h = Math.max(0, clamp01((ly1 - y0) / height) - top)
    const fontCqw = (h * height * heightPt / widthPt * 100).toFixed(3)
    return `<span class="pdf-text-line" style="position:absolute;${boxStyle(left, top, w, h)};font-size:${fontCqw}cqw;line-height:1;white-space:pre;color:transparent;pointer-events:auto">${lineMarkup(text, ends)}</span>`
  }).join('')
  return `<div class="pdf-text-block" data-block-id="${id}" data-has-lines="1" style="${box};pointer-events:none">${lines}</div>`
}

export type PDFStageOptions = {
  viewport: HTMLElement
  book: Book
  chapter: Chapter
  pdfPage: PDFPageLayout
  initialCards: readonly ReadingCard[]
  initialZoom: PDFZoom
  initialCropMode: boolean
  sourceLabel: string
  getActiveLinkTarget: () => ReadingCard | undefined
  onZoomChange: (zoom: PDFZoom) => void
  onCropModeChange: (active: boolean) => void
  onFocusCard: (card: ReadingCard) => void
  onPinCropCard: (anchor: PDFRectCardAnchorInput) => Promise<void>
  onLinkCropToActive: (anchor: PDFRectCardAnchorInput) => Promise<void>
  onSaveCropToWorkbench: (anchor: PDFRectCardAnchorInput) => Promise<void>
  onPageImageLoaded?: () => void
  onError: (error: unknown) => void
  signal: AbortSignal
}

const zoomLabels: Record<PDFZoom, string> = {
  fit: '适应宽',
  '100': '100%',
  '130': '130%',
  '160': '160%',
}

const zoomScale: Record<Exclude<PDFZoom, 'fit'>, number> = {
  '100': 1,
  '130': 1.3,
  '160': 1.6,
}

export function mountPDFPageStage(options: PDFStageOptions) {
  const { viewport, book, chapter, pdfPage, signal } = options
  const widthPt = Math.max(72, pdfPage.widthPt || 612)
  const heightPt = Math.max(72, pdfPage.heightPt || 792)
  const pageLabel = pdfPage.pageLabel || String(chapter.spineIndex + 1)
  const isLocalSource = !book.docId.startsWith('zotero:')

  let currentCards: readonly ReadingCard[] = options.initialCards
  let currentZoom: PDFZoom = options.initialZoom
  const root = document.documentElement
  const appearance = () => root?.dataset.appearance === 'dark' ? 'dark' : 'light'
  let currentAppearance = appearance()
  let pageRequest: AbortController | undefined
  let tileRequests: AbortController | undefined
  let cropMode = options.initialCropMode
  let activeCropRect: PDFRect | undefined

  const wrap = document.createElement('div')
  wrap.className = 'pdf-stage-wrap'
  wrap.innerHTML = `<div class="pdf-stage-bar">
      <div class="ch-kicker pdf-stage-kicker">
        <span class="tag is-pdf">PDF</span>
        <span class="pdf-page-count">第 ${html(pageLabel)} / ${chapter.spineCount} 页</span>
        <span>·</span>
        <span class="chapter-source${isLocalSource ? ' is-markdown' : ''}" title="${html(options.sourceLabel)}">${html(options.sourceLabel)}</span>
      </div>
      ${pdfPage.blocks.some(b => b.text && !b.lines?.length) ? '<span class="pdf-selection-hint">部分段落缺少行坐标，请切到流式重排选文</span>' : ''}
      <div class="seg-group pdf-zoom-group" role="group" aria-label="PDF 页面缩放">
        ${pdfZoomLevels.map(level => `<button type="button" class="seg-btn${level === currentZoom ? ' is-active' : ''}" data-pdf-zoom="${level}" aria-pressed="${level === currentZoom}">${zoomLabels[level]}</button>`).join('')}
      </div>
    </div>
    <div class="pdf-stage-canvas">
      <div class="pdf-stage" data-testid="${TEST_IDS.pdfStage}" style="aspect-ratio: ${widthPt} / ${heightPt}">
        <div class="pdf-page-loading" data-pdf-loading>正在渲染第 ${html(pageLabel)} 页…</div>
        <img class="pdf-page-img" alt="第 ${html(pageLabel)} 页" draggable="false" hidden>
        <div class="pdf-tile-layer" style="position:absolute;inset:0;pointer-events:none;overflow:hidden"></div>
        <div class="pdf-rect-layer"></div>
        <div class="pdf-text-layer"></div>
        <div class="pdf-crop-layer"></div>
      </div>
    </div>`

  const zoomBar = wrap.querySelector<HTMLElement>('.pdf-zoom-group')!
  const stage = wrap.querySelector<HTMLElement>('.pdf-stage')!
  const loadingEl = wrap.querySelector<HTMLElement>('[data-pdf-loading]')!
  let pageImg = wrap.querySelector<HTMLImageElement>('.pdf-page-img')!
  const tileLayer = wrap.querySelector<HTMLElement>('.pdf-tile-layer')!
  const rectLayer = wrap.querySelector<HTMLElement>('.pdf-rect-layer')!
  const textLayer = wrap.querySelector<HTMLElement>('.pdf-text-layer')!
  const cropLayer = wrap.querySelector<HTMLElement>('.pdf-crop-layer')!

  textLayer.innerHTML = pdfPage.blocks.map(block => renderTextBlock(block, widthPt, heightPt)).join('')

  viewport.append(wrap)

  function applyZoom(nextZoom: PDFZoom) {
    currentZoom = nextZoom
    for (const btn of zoomBar.querySelectorAll<HTMLButtonElement>('[data-pdf-zoom]')) {
      const selected = btn.dataset.pdfZoom === currentZoom
      btn.classList.toggle('is-active', selected)
      btn.setAttribute('aria-pressed', String(selected))
    }
    if (currentZoom === 'fit') {
      stage.style.width = '100%'
      stage.style.maxWidth = '920px'
      viewport.classList.remove('is-pdf-zoomed')
    } else {
      const scale = zoomScale[currentZoom]
      const targetWidth = Math.round(widthPt * (96 / 72) * scale)
      stage.style.width = `${targetWidth}px`
      stage.style.maxWidth = 'none'
      viewport.classList.add('is-pdf-zoomed')
    }
    refreshTiles()
  }

  function applyCropModeClass() {
    stage.classList.toggle('is-crop-mode', cropMode)
    for (const line of textLayer.querySelectorAll<HTMLElement>('.pdf-text-line')) {
      line.style.pointerEvents = cropMode ? 'none' : 'auto'
    }
  }

  function clearCropSelection() {
    activeCropRect = undefined
    cropLayer.replaceChildren()
  }

  function collectPageRectHits(): { card: ReadingCard; rect: PDFRect; isCrop: boolean }[] {
    const items: { card: ReadingCard; rect: PDFRect; isCrop: boolean }[] = []
    for (const card of currentCards) {
      for (const anchor of card.anchors) {
        if (anchor.kind !== 'pdf-rect') continue
        if ((anchor.docId || card.docId) !== book.docId) continue
        const onPage = anchor.chapterHref
          ? anchor.chapterHref === chapter.chapterHref
          : anchor.pageIndex === pdfPage.pageIndex
        if (!onPage) continue
        const isCrop = Boolean(anchor.cropAssetHref)
        for (const r of anchor.rects ?? []) {
          const x0 = clamp01(r[0])
          const y0 = clamp01(r[1])
          const x1 = clamp01(r[2])
          const y1 = clamp01(r[3])
          if (x1 > x0 && y1 > y0) {
            items.push({ card, rect: [x0, y0, x1, y1], isCrop })
          }
        }
      }
    }
    return items
  }

  function renderRectOverlays() {
    const items = collectPageRectHits()
    rectLayer.innerHTML = items.map((item, idx) => {
      const [x0, y0, x1, y1] = item.rect
      const left = (x0 * 100).toFixed(3)
      const top = (y0 * 100).toFixed(3)
      const width = ((x1 - x0) * 100).toFixed(3)
      const height = ((y1 - y0) * 100).toFixed(3)
      const originLabel = item.card.sourceOrigin === 'zotero-readonly' ? 'Zotero 标注' : (item.isCrop ? '图表摘录' : '区域高亮')
      const titleText = item.card.title?.trim() || item.card.bodyMarkdown?.trim() || originLabel
      const color = safeColor(item.card.color)
      return `<button type="button" class="pdf-rect-overlay is-${color}${item.isCrop ? ' is-crop' : ''}" data-rect-hit="${idx}" style="left:${left}%;top:${top}%;width:${width}%;height:${height}%" title="${html(titleText)}（点击查看卡片）" aria-label="${html(originLabel)}"></button>`
    }).join('')

    rectLayer.onclick = event => {
      const btn = event.target instanceof Element ? event.target.closest<HTMLButtonElement>('[data-rect-hit]') : null
      if (!btn?.dataset.rectHit) return
      event.preventDefault()
      event.stopPropagation()
      const hit = items[Number(btn.dataset.rectHit)]
      if (hit) options.onFocusCard(hit.card)
    }
  }

  function renderCropSelectionPopover(rect: PDFRect) {
    activeCropRect = rect
    cropLayer.replaceChildren()

    const boxEl = document.createElement('div')
    boxEl.className = 'pdf-crop-box'
    boxEl.style.left = `${(rect[0] * 100).toFixed(3)}%`
    boxEl.style.top = `${(rect[1] * 100).toFixed(3)}%`
    boxEl.style.width = `${((rect[2] - rect[0]) * 100).toFixed(3)}%`
    boxEl.style.height = `${((rect[3] - rect[1]) * 100).toFixed(3)}%`

    const activeTarget = options.getActiveLinkTarget()
    const linkTip = activeTarget
      ? `将框选区域追加关联到卡片：${activeTarget.title?.trim() || '当前激活卡片'}`
      : '先在顶层钉住或激活一张可编辑卡片以追加关联'

    const pop = document.createElement('div')
    pop.className = 'pdf-crop-popover'
    pop.setAttribute('role', 'toolbar')
    pop.setAttribute('aria-label', '框选图表摘录操作')
    pop.innerHTML = `<button type="button" class="tb-btn is-primary" data-crop-act="pin">${icon('pin', 12)}Pin 截图卡</button>
      <button type="button" class="tb-btn${activeTarget ? ' is-active' : ''}" data-crop-act="link" title="${html(linkTip)}"${activeTarget ? '' : ' disabled'}>${icon('link', 12)}+关联到激活卡</button>
      <button type="button" class="tb-btn" data-crop-act="workbench">${icon('layout', 12)}存至编排台</button>
      <button type="button" class="icon-btn find-ctl" data-crop-act="cancel" title="取消框选 (Esc)" aria-label="取消框选">${icon('close', 12)}</button>`

    const placeBelow = rect[3] <= 0.82
    pop.style.left = `${Math.max(1, Math.min(54, rect[0] * 100)).toFixed(2)}%`
    if (placeBelow) {
      pop.style.top = `calc(${(rect[3] * 100).toFixed(2)}% + 6px)`
    } else {
      pop.style.bottom = `calc(${((1 - rect[1]) * 100).toFixed(2)}% + 6px)`
    }

    pop.onpointerdown = event => event.stopPropagation()
    pop.onclick = event => {
      const btn = event.target instanceof Element ? event.target.closest<HTMLButtonElement>('[data-crop-act]') : null
      if (!btn || btn.disabled) return
      event.preventDefault()
      event.stopPropagation()
      const act = btn.dataset.cropAct
      if (act === 'cancel') {
        clearCropSelection()
        return
      }
      const anchor = buildPDFCropAnchor({
        docId: book.docId,
        chapterHref: chapter.chapterHref,
        pageIndex: pdfPage.pageIndex,
        pageLabel: pdfPage.pageLabel,
        rect,
        blocks: pdfPage.blocks,
      })
      const task = act === 'pin'
        ? () => options.onPinCropCard(anchor)
        : act === 'link'
          ? () => options.onLinkCropToActive(anchor)
          : () => options.onSaveCropToWorkbench(anchor)

      for (const ctl of pop.querySelectorAll('button')) ctl.disabled = true
      void task().then(() => {
        if (signal.aborted) return
        clearCropSelection()
        if (cropMode) {
          cropMode = false
          applyCropModeClass()
          options.onCropModeChange(false)
        }
      }, error => {
        if (!signal.aborted) options.onError(error)
        for (const ctl of pop.querySelectorAll('button')) {
          if (ctl.dataset.cropAct === 'link' && !options.getActiveLinkTarget()) continue
          ctl.disabled = false
        }
      })
    }

    cropLayer.append(boxEl, pop)
  }

  stage.addEventListener('pointerdown', event => {
    if (event.button !== 0) return
    const target = event.target instanceof Element ? event.target : null
    if (target?.closest('.pdf-crop-popover')) return
    if (!cropMode && !event.altKey) return

    event.preventDefault()
    event.stopPropagation()
    getSelection()?.removeAllRanges()
    clearCropSelection()
    stage.setPointerCapture(event.pointerId)

    const bounds = stage.getBoundingClientRect()
    if (bounds.width <= 0 || bounds.height <= 0) return
    const startX = clamp01((event.clientX - bounds.left) / bounds.width)
    const startY = clamp01((event.clientY - bounds.top) / bounds.height)
    let curX = startX
    let curY = startY

    const rubber = document.createElement('div')
    rubber.className = 'pdf-crop-box is-dragging'
    cropLayer.append(rubber)

    const syncRubber = () => {
      const x0 = Math.min(startX, curX)
      const y0 = Math.min(startY, curY)
      const x1 = Math.max(startX, curX)
      const y1 = Math.max(startY, curY)
      rubber.style.left = `${(x0 * 100).toFixed(3)}%`
      rubber.style.top = `${(y0 * 100).toFixed(3)}%`
      rubber.style.width = `${((x1 - x0) * 100).toFixed(3)}%`
      rubber.style.height = `${((y1 - y0) * 100).toFixed(3)}%`
    }
    syncRubber()

    const onMove = (moveEvent: PointerEvent) => {
      curX = clamp01((moveEvent.clientX - bounds.left) / bounds.width)
      curY = clamp01((moveEvent.clientY - bounds.top) / bounds.height)
      syncRubber()
    }
    const onEnd = () => {
      stage.removeEventListener('pointermove', onMove)
      stage.removeEventListener('pointerup', onEnd)
      stage.removeEventListener('pointercancel', onEnd)
      rubber.remove()
      const normalized = normalizeCropRect(startX, startY, curX, curY)
      if (normalized) renderCropSelectionPopover(normalized)
    }

    stage.addEventListener('pointermove', onMove)
    stage.addEventListener('pointerup', onEnd)
    stage.addEventListener('pointercancel', onEnd)
  }, { signal })

  stage.addEventListener('click', event => {
    if (cropMode || event.altKey || activeCropRect) return
    if (!getSelection()?.isCollapsed) return
    const target = event.target instanceof Element ? event.target : null
    if (target?.closest('.pdf-rect-overlay, .pdf-crop-popover, button, a')) return
    const bounds = stage.getBoundingClientRect()
    if (bounds.width <= 0 || bounds.height <= 0) return
    const nx = (event.clientX - bounds.left) / bounds.width
    const ny = (event.clientY - bounds.top) / bounds.height
    const hits = collectPageRectHits()
    const matched = hits.find(({ rect }) => nx >= rect[0] && nx <= rect[2] && ny >= rect[1] && ny <= rect[3])
    if (matched) options.onFocusCard(matched.card)
  }, { signal })

  zoomBar.onclick = event => {
    const btn = event.target instanceof Element ? event.target.closest<HTMLButtonElement>('[data-pdf-zoom]') : null
    const zoom = btn?.dataset.pdfZoom
    if (!isPDFZoom(zoom) || zoom === currentZoom) return
    applyZoom(zoom)
    options.onZoomChange(zoom)
  }

  function refreshTiles() {
    tileRequests?.abort()
    if (signal.aborted || currentZoom === 'fit' || currentZoom === '100') return
    const dpi = currentZoom === '130' ? 216 : 264
    tileRequests = new AbortController()
    const tileSignal = tileRequests.signal
    let observer: IntersectionObserver | undefined

    function loadTile(img: HTMLImageElement) {
      const assetHref = img.dataset.tileHref
      if (!assetHref || tileSignal.aborted) return
      delete img.dataset.tileHref
      observer?.unobserve(img)
      void call('get_asset', { docId: book.docId, assetHref }, tileSignal).then(({ dataUri }) => {
        if (tileSignal.aborted || !/^data:image\//i.test(dataUri)) return
        img.addEventListener('load', () => {
          img.style.visibility = 'visible'
        }, { once: true, signal: tileSignal })
        img.src = dataUri
      }, () => { /* The preview remains visible beneath missing tiles. */ })
    }

    const timer = setTimeout(() => {
      if (typeof IntersectionObserver !== 'undefined') {
        observer = new IntersectionObserver(entries => {
          for (const entry of entries) {
            if (entry.isIntersecting) loadTile(entry.target as HTMLImageElement)
          }
        }, { root: viewport, rootMargin: '160px' })
      }
      for (let row = 0; row < 3; row++) {
        for (let col = 0; col < 2; col++) {
          const x0 = col / 2, x1 = (col + 1) / 2
          const y0 = round4(row / 3), y1 = round4((row + 1) / 3)
          const href = `pdf:tile:${pdfPage.pageIndex}:${dpi}:${x0},${y0},${x1},${y1}`
          const img = document.createElement('img')
          img.className = 'pdf-tile-img'
          img.alt = ''
          img.draggable = false
          img.dataset.tileHref = themedPDFAssetHref(href, currentAppearance)
          // Keep a measurable slot for IntersectionObserver before the image loads.
          img.style.cssText = `position:absolute;${boxStyle(x0, y0, x1 - x0, y1 - y0)}`
          img.style.visibility = 'hidden'
          tileLayer.append(img)
          if (observer) observer.observe(img)
          else loadTile(img)
        }
      }
    }, 100)
    tileSignal.addEventListener('abort', () => {
      clearTimeout(timer)
      observer?.disconnect()
      tileLayer.replaceChildren()
    }, { once: true })
  }

  let previewLoaded = false
  function loadPageImage(assetHref = themedPDFAssetHref(pdfPage.assetHref, currentAppearance)) {
    if (signal.aborted) return
    pageRequest?.abort()
    pageRequest = new AbortController()
    const pageSignal = pageRequest.signal
    function failed(error: unknown) {
      if (pageSignal.aborted) return
      // Older renderers reject theme queries. Keep the first page readable there too.
      const base = themedPDFAssetHref(pdfPage.assetHref)
      if (!previewLoaded && assetHref !== base) return loadPageImage(base)
      loadingEl.textContent = '原版页渲染失败，可切换至流式重排查看正文'
      options.onError(error)
    }
    void call('get_asset', { docId: book.docId, assetHref }, pageSignal).then(({ dataUri }) => {
      if (pageSignal.aborted) return
      if (!/^data:image\//i.test(dataUri)) return failed(new Error('无效的 PDF 页面图片'))
      const next = document.createElement('img')
      next.className = 'pdf-page-img'
      next.alt = pageImg.alt
      next.draggable = false
      next.addEventListener('load', () => {
        pageImg.replaceWith(next)
        pageImg = next
        loadingEl.hidden = true
        tileLayer.style.opacity = assetHref === themedPDFAssetHref(pdfPage.assetHref, currentAppearance) ? '1' : '0'
        if (!previewLoaded) {
          previewLoaded = true
          options.onPageImageLoaded?.()
        }
      }, { once: true, signal: pageSignal })
      next.addEventListener('error', () => failed(new Error('PDF 页面图片加载失败')), { once: true, signal: pageSignal })
      next.src = dataUri
    }, failed)
  }

  if (typeof MutationObserver !== 'undefined') {
    const observer = new MutationObserver(() => {
      const next = appearance()
      if (signal.aborted || next === currentAppearance) return
      currentAppearance = next
      // Avoid painting tiles from one theme over a preview from another.
      tileLayer.style.opacity = '0'
      if (pageRequest) loadPageImage()
      refreshTiles()
    })
    observer.observe(root, { attributes: true, attributeFilter: ['data-appearance'] })
    signal.addEventListener('abort', () => observer.disconnect(), { once: true })
  }

  if (typeof IntersectionObserver === 'undefined') {
    loadPageImage()
  } else {
    const observer = new IntersectionObserver(entries => {
      for (const entry of entries) {
        if (!entry.isIntersecting) continue
        observer.unobserve(entry.target)
        loadPageImage()
      }
    }, { root: viewport, rootMargin: '320px 0px' })
    observer.observe(stage)
    signal.addEventListener('abort', () => observer.disconnect(), { once: true })
  }

  signal.addEventListener('abort', () => {
    pageRequest?.abort()
    tileRequests?.abort()
    viewport.classList.remove('is-pdf-zoomed')
    wrap.remove()
  }, { once: true })

  applyZoom(currentZoom)
  applyCropModeClass()
  renderRectOverlays()

  return {
    textLayer,
    blockElements(): HTMLElement[] {
      return Array.from(textLayer.querySelectorAll<HTMLElement>('[data-block-id]'))
    },
    setCards(cards: readonly ReadingCard[]) {
      currentCards = cards
      renderRectOverlays()
    },
    setCropMode(active: boolean) {
      cropMode = active
      if (!active) clearCropSelection()
      applyCropModeClass()
    },
    isCropMode(): boolean {
      return cropMode
    },
    cancelActiveInteraction(): boolean {
      if (activeCropRect) {
        clearCropSelection()
        return true
      }
      if (cropMode) {
        cropMode = false
        applyCropModeClass()
        options.onCropModeChange(false)
        return true
      }
      return false
    },
  }
}
