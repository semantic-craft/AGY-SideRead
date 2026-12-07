import { call, escapeHTML as html } from './api.ts'
import { swatches } from './highlights.ts'
import { icon } from './icons.ts'
import { cardToUpsertInput, defaultPinGeometry, isColor, toAnchorInput } from './state.ts'
import type { Book, CardAnchor, Jump, PinGeometry, ReadingCard, UpsertCardInput } from './state.ts'

const roleNames: Record<ReadingCard['role'], string> = {
  highlight: '高亮卡',
  excerpt: '摘录卡',
  synthesis: '写作卡',
  'footnote-pin': '脚注卡',
}

function clamp(value: number, min: number, max: number): number {
  return Math.max(min, Math.min(max, value))
}

function shortHref(href: string): string {
  return (href.split('/').at(-1) ?? href).replace(/\.(?:x?html?|md)$/i, '')
}

export function anchorChipLabel(anchor: CardAnchor, currentDocId: string): string {
  const parts: string[] = []
  if (anchor.docId && anchor.docId !== currentDocId) parts.push('跨书')
  if (anchor.pageLabel) {
    parts.push(`p.${anchor.pageLabel}`)
  } else if (anchor.chapterHref && anchor.chapterHref !== 'document.md') {
    parts.push(shortHref(anchor.chapterHref))
  }
  if (anchor.startBlockId) {
    const end = anchor.endBlockId
    parts.push(end && end !== anchor.startBlockId ? `${anchor.startBlockId}-${end}` : anchor.startBlockId)
  }
  return parts.join(' · ') || shortHref(anchor.chapterHref || anchor.docId)
}

export function findParallelAnchorGroup(
  card: ReadingCard,
  currentDocId: string,
): { chapterHref: string; firstBlockId: string } | undefined {
  const byChapter = new Map<string, string[]>()
  for (const anchor of card.anchors) {
    if ((anchor.docId || card.docId) !== currentDocId) continue
    if (!anchor.chapterHref || !anchor.startBlockId) continue
    const list = byChapter.get(anchor.chapterHref) ?? []
    if (!list.includes(anchor.startBlockId)) list.push(anchor.startBlockId)
    byChapter.set(anchor.chapterHref, list)
  }
  for (const [chapterHref, blockIds] of byChapter) {
    if (blockIds.length >= 2) {
      return { chapterHref, firstBlockId: blockIds[0] }
    }
  }
  return undefined
}

export type PinLayerOptions = {
  book: Book
  canAttach: boolean
  canMessage: boolean
  disableInitialLoad?: boolean
  saveCard: (input: UpsertCardInput) => Promise<ReadingCard>
  deleteCard: (id: string) => Promise<void>
  attachCard: (card: ReadingCard) => Promise<void>
  askCard: (card: ReadingCard) => Promise<void>
  onJump: (jump: Jump) => void
  onCrossBookJump?: (anchor: CardAnchor) => void
  onParallelView: (card: ReadingCard, chapterHref: string, firstBlockId: string) => void
  onPinStateChange?: () => void
  onError: (error: unknown) => void
}

export function mountPinLayer(host: HTMLElement, initialCards: readonly ReadingCard[], options: PinLayerOptions, signal: AbortSignal) {
  const layer = document.createElement('div')
  layer.className = 'pin-layer'
  layer.setAttribute('aria-label', '顶层悬浮卡片层')
  layer.innerHTML = `<div class="pin-dock" role="toolbar" aria-label="已最小化的钉住卡片" hidden></div>
    <div class="pin-cards"></div>`

  const dockEl = layer.querySelector<HTMLElement>('.pin-dock')!
  const cardsContainer = layer.querySelector<HTMLElement>('.pin-cards')!
  host.append(layer)

  const cardsById = new Map<string, ReadingCard>()
  const sessionGeometry = new Map<string, PinGeometry>()
  const cardEls = new Map<string, HTMLElement>()
  const cropCache = new Map<string, string>()
  const cropPending = new Set<string>()
  const pendingDraftTimers = new Map<string, { timer: number; flushNow: () => Promise<void> }>()
  let activeCardId: string | undefined
  let interactingCardId: string | undefined

  for (const card of initialCards) {
    cardsById.set(card.id, card)
    if (card.pin.pinned && !activeCardId && card.sourceOrigin === 'local') {
      activeCardId = card.id
    }
  }

  function effectivePin(card: ReadingCard): PinGeometry {
    if (card.sourceOrigin === 'zotero-readonly') {
      return sessionGeometry.get(card.id) ?? card.pin
    }
    if (card.pin.width > 0 && card.pin.height > 0) return card.pin
    return {
      ...defaultPinGeometry,
      pinned: card.pin.pinned,
      minimized: card.pin.minimized,
      globalPin: card.pin.globalPin,
      xRatio: card.pin.xRatio || defaultPinGeometry.xRatio,
      yRatio: card.pin.yRatio || defaultPinGeometry.yRatio,
    }
  }

  function pinnedCards(): ReadingCard[] {
    const list: ReadingCard[] = []
    for (const card of cardsById.values()) {
      const pin = effectivePin(card)
      if (!pin.pinned) continue
      const belongsHere = card.docId === options.book.docId ||
        card.anchors.some(a => a.docId === options.book.docId) ||
        pin.globalPin
      if (belongsHere) list.push(card)
    }
    return list.sort((a, b) => a.createdAt - b.createdAt || a.id.localeCompare(b.id))
  }

  function nextCascadedPin(base: Partial<PinGeometry> = {}): PinGeometry {
    const openCount = pinnedCards().filter(card => !effectivePin(card).minimized).length
    const step = (openCount % 5) * 0.035
    return {
      pinned: true,
      minimized: false,
      globalPin: false,
      xRatio: clamp((base.xRatio ?? defaultPinGeometry.xRatio) + step, 0.04, 0.72),
      yRatio: clamp((base.yRatio ?? defaultPinGeometry.yRatio) + step, 0.06, 0.68),
      width: base.width && base.width >= 180 ? base.width : defaultPinGeometry.width,
      height: base.height && base.height >= 140 ? base.height : defaultPinGeometry.height,
      ...base,
    }
  }

  function setActive(id: string | undefined) {
    activeCardId = id
    for (const [cid, el] of cardEls) {
      el.classList.toggle('is-active', cid === activeCardId)
    }
  }

  function clearPendingDraft(id: string) {
    const entry = pendingDraftTimers.get(id)
    if (entry) {
      window.clearTimeout(entry.timer)
      pendingDraftTimers.delete(id)
    }
  }

  function scheduleCardDraftSave(id: string, getFields: () => { title: string; bodyMarkdown: string }) {
    clearPendingDraft(id)
    const flushNow = async () => {
      pendingDraftTimers.delete(id)
      const current = cardsById.get(id)
      if (!current || current.sourceOrigin === 'zotero-readonly') return
      const { title, bodyMarkdown } = getFields()
      if ((current.title ?? '') === title && (current.bodyMarkdown ?? '') === bodyMarkdown) return
      try {
        const saved = await options.saveCard(cardToUpsertInput(current, { title, bodyMarkdown }))
        cardsById.set(saved.id, saved)
        if (!signal.aborted) sync()
      } catch (error) {
        if (!signal.aborted) options.onError(error)
      }
    }
    const timer = window.setTimeout(() => { void flushNow() }, 450)
    pendingDraftTimers.set(id, { timer, flushNow })
  }

  function loadCropAsset(docId: string, assetHref: string) {
    const cacheKey = `${docId}::${assetHref}`
    if (cropCache.has(cacheKey) || cropPending.has(cacheKey)) return
    cropPending.add(cacheKey)
    void call('get_asset', { docId, assetHref }, signal).then(({ dataUri }) => {
      cropPending.delete(cacheKey)
      if (signal.aborted || !/^data:image\//i.test(dataUri)) return
      cropCache.set(cacheKey, dataUri)
      sync()
    }, error => {
      cropPending.delete(cacheKey)
      if (!signal.aborted) options.onError(error)
    })
  }

  function positionCardElement(el: HTMLElement, pin: PinGeometry) {
    const bounds = layer.getBoundingClientRect()
    const layerW = bounds.width || 380
    const layerH = bounds.height || 560
    const width = clamp(pin.width || defaultPinGeometry.width, 220, Math.max(220, layerW - 16))
    const height = clamp(pin.height || defaultPinGeometry.height, 150, Math.max(150, layerH - 16))
    const maxLeft = Math.max(6, layerW - width - 6)
    const maxTop = Math.max(6, layerH - height - 6)
    const left = clamp(pin.xRatio * layerW, 6, maxLeft)
    const top = clamp(pin.yRatio * layerH, 6, maxTop)
    el.style.width = `${Math.round(width)}px`
    el.style.height = `${Math.round(height)}px`
    el.style.left = `${Math.round(left)}px`
    el.style.top = `${Math.round(top)}px`
  }

  function persistPinGeometry(card: ReadingCard, nextPin: PinGeometry) {
    if (card.sourceOrigin === 'zotero-readonly') {
      sessionGeometry.set(card.id, nextPin)
      sync()
      options.onPinStateChange?.()
      return
    }
    const updated: ReadingCard = { ...card, pin: nextPin }
    cardsById.set(card.id, updated)
    sync()
    options.onPinStateChange?.()
    void options.saveCard(cardToUpsertInput(updated, { pin: nextPin })).then(saved => {
      cardsById.set(saved.id, saved)
      if (!signal.aborted) {
        sync()
        options.onPinStateChange?.()
      }
    }, error => {
      if (!signal.aborted) options.onError(error)
    })
  }

  function toggleMinimized(card: ReadingCard, focusTarget = true) {
    const pin = effectivePin(card)
    const nextMin = !pin.minimized
    const nextPin: PinGeometry = { ...pin, pinned: true, minimized: nextMin }
    persistPinGeometry(card, nextPin)
    if (!focusTarget) return
    requestAnimationFrame(() => {
      if (signal.aborted) return
      if (nextMin) {
        dockEl.querySelector<HTMLButtonElement>(`[data-dock-card="${CSS.escape(card.id)}"]`)?.focus({ preventScroll: true })
      } else {
        setActive(card.id)
        const el = cardEls.get(card.id)
        const focusEl = el?.querySelector<HTMLElement>('.pin-body-input, .pin-title-input, button')
        focusEl?.focus({ preventScroll: true })
      }
    })
  }

  function bindDragAndResize(el: HTMLElement, cardId: string) {
    const head = el.querySelector<HTMLElement>('.pin-card-head')!
    const resizeHandle = el.querySelector<HTMLElement>('.pin-resize-handle')!

    head.onpointerdown = event => {
      if (event.button !== 0) return
      const target = event.target instanceof Element ? event.target : null
      if (target?.closest('button, input, textarea')) return
      const card = cardsById.get(cardId)
      if (!card) return
      setActive(cardId)
      event.preventDefault()
      head.setPointerCapture(event.pointerId)
      interactingCardId = cardId
      const bounds = layer.getBoundingClientRect()
      const rect = el.getBoundingClientRect()
      const startX = event.clientX
      const startY = event.clientY
      const origLeft = rect.left - bounds.left
      const origTop = rect.top - bounds.top
      let nextXRatio = effectivePin(card).xRatio
      let nextYRatio = effectivePin(card).yRatio

      const onMove = (moveEvent: PointerEvent) => {
        const layerW = Math.max(1, bounds.width)
        const layerH = Math.max(1, bounds.height)
        const maxLeft = Math.max(6, layerW - rect.width - 6)
        const maxTop = Math.max(6, layerH - rect.height - 6)
        const left = clamp(origLeft + (moveEvent.clientX - startX), 6, maxLeft)
        const top = clamp(origTop + (moveEvent.clientY - startY), 6, maxTop)
        el.style.left = `${Math.round(left)}px`
        el.style.top = `${Math.round(top)}px`
        nextXRatio = clamp(Number((left / layerW).toFixed(4)), 0.02, 0.92)
        nextYRatio = clamp(Number((top / layerH).toFixed(4)), 0.02, 0.92)
      }
      const onEnd = () => {
        head.removeEventListener('pointermove', onMove)
        head.removeEventListener('pointerup', onEnd)
        head.removeEventListener('pointercancel', onEnd)
        interactingCardId = undefined
        const latest = cardsById.get(cardId)
        if (!latest) return
        const pin = effectivePin(latest)
        if (pin.xRatio === nextXRatio && pin.yRatio === nextYRatio) return
        persistPinGeometry(latest, { ...pin, xRatio: nextXRatio, yRatio: nextYRatio })
      }
      head.addEventListener('pointermove', onMove)
      head.addEventListener('pointerup', onEnd)
      head.addEventListener('pointercancel', onEnd)
    }

    resizeHandle.onpointerdown = event => {
      if (event.button !== 0) return
      const card = cardsById.get(cardId)
      if (!card) return
      setActive(cardId)
      event.preventDefault()
      event.stopPropagation()
      resizeHandle.setPointerCapture(event.pointerId)
      interactingCardId = cardId
      const bounds = layer.getBoundingClientRect()
      const rect = el.getBoundingClientRect()
      const startX = event.clientX
      const startY = event.clientY
      let nextWidth = Math.round(rect.width)
      let nextHeight = Math.round(rect.height)

      const onMove = (moveEvent: PointerEvent) => {
        const maxW = Math.max(220, bounds.width - (rect.left - bounds.left) - 6)
        const maxH = Math.max(150, bounds.height - (rect.top - bounds.top) - 6)
        nextWidth = Math.round(clamp(rect.width + (moveEvent.clientX - startX), 220, Math.min(540, maxW)))
        nextHeight = Math.round(clamp(rect.height + (moveEvent.clientY - startY), 150, Math.min(500, maxH)))
        el.style.width = `${nextWidth}px`
        el.style.height = `${nextHeight}px`
      }
      const onEnd = () => {
        resizeHandle.removeEventListener('pointermove', onMove)
        resizeHandle.removeEventListener('pointerup', onEnd)
        resizeHandle.removeEventListener('pointercancel', onEnd)
        interactingCardId = undefined
        const latest = cardsById.get(cardId)
        if (!latest) return
        const pin = effectivePin(latest)
        if (pin.width === nextWidth && pin.height === nextHeight) return
        persistPinGeometry(latest, { ...pin, width: nextWidth, height: nextHeight })
      }
      resizeHandle.addEventListener('pointermove', onMove)
      resizeHandle.addEventListener('pointerup', onEnd)
      resizeHandle.addEventListener('pointercancel', onEnd)
    }
  }

  function updateCardDynamicContent(el: HTMLElement, card: ReadingCard) {
    const pin = effectivePin(card)
    const readOnly = card.sourceOrigin === 'zotero-readonly'
    el.dataset.color = card.color
    el.classList.toggle('is-active', card.id === activeCardId)
    el.classList.toggle('is-readonly', readOnly)
    el.style.setProperty('--pin-accent', `var(--sr-dot-${card.color})`)
    if (interactingCardId !== card.id) positionCardElement(el, pin)

    const badgeSlot = el.querySelector<HTMLElement>('[data-pin-badges]')!
    const crossBook = pin.globalPin && card.docId !== options.book.docId
    badgeSlot.innerHTML = `<span class="pin-color-dot" style="background:var(--sr-dot-${card.color})"></span>
      <span class="pin-role-label">${html(roleNames[card.role])}</span>
      ${readOnly ? '<span class="tag is-mono">Zotero</span>' : ''}
      ${crossBook ? '<span class="tag is-accent">跨书</span>' : ''}`

    const globalBtn = el.querySelector<HTMLButtonElement>('[data-global-pin]')
    if (globalBtn) {
      globalBtn.classList.toggle('is-active', pin.globalPin)
      globalBtn.setAttribute('aria-pressed', String(pin.globalPin))
    }

    const anchorsWrap = el.querySelector<HTMLElement>('[data-pin-anchors]')!
    const parallelTarget = findParallelAnchorGroup(card, options.book.docId)
    if (card.anchors.length === 0) {
      anchorsWrap.hidden = true
      anchorsWrap.replaceChildren()
    } else {
      anchorsWrap.hidden = false
      const canRemoveAnchor = !readOnly && card.anchors.length > 1
      anchorsWrap.innerHTML = card.anchors.map((anchor, idx) => {
        const chipText = anchorChipLabel(anchor, options.book.docId)
        const tip = anchor.quote.exact.trim().slice(0, 140) || chipText
        return `<span class="pin-anchor-chip">
          <button type="button" class="pin-anchor-jump" data-anchor-idx="${idx}" title="${html(tip)}">${html(chipText)}</button>
          ${canRemoveAnchor ? `<button type="button" class="pin-anchor-rm" data-remove-anchor="${idx}" aria-label="移除关联锚点" title="移除此锚点">×</button>` : ''}
        </span>`
      }).join('') + (parallelTarget
        ? `<button type="button" class="tb-btn is-active pin-parallel-btn" data-parallel-view title="跳转并折叠锚点之间的段落，同屏并排对照">${icon('fold', 11)}并排原处</button>`
        : '')
    }

    const cropsWrap = el.querySelector<HTMLElement>('[data-pin-crops]')!
    const cropAnchors = card.anchors.filter(anchor => Boolean(anchor.cropAssetHref))
    if (cropAnchors.length === 0) {
      cropsWrap.hidden = true
      cropsWrap.replaceChildren()
    } else {
      cropsWrap.hidden = false
      cropsWrap.innerHTML = cropAnchors.map(anchor => {
        const docId = anchor.docId || card.docId
        const href = anchor.cropAssetHref!
        const key = `${docId}::${href}`
        const uri = cropCache.get(key)
        if (!uri) loadCropAsset(docId, href)
        return uri
          ? `<img class="pin-crop-img" src="${html(uri)}" alt="PDF 区域摘录">`
          : '<span class="pin-crop-loading">正在载入摘录图像…</span>'
      }).join('')
    }

    const quotesWrap = el.querySelector<HTMLElement>('[data-pin-quotes]')!
    const nonEmptyQuotes = card.anchors.filter(anchor => anchor.quote.exact.trim().length > 0)
    if (nonEmptyQuotes.length === 0) {
      quotesWrap.hidden = true
      quotesWrap.replaceChildren()
    } else {
      quotesWrap.hidden = false
      quotesWrap.innerHTML = nonEmptyQuotes.map(anchor => {
        const snippet = Array.from(anchor.quote.exact.trim()).slice(0, 220).join('') +
          (Array.from(anchor.quote.exact.trim()).length > 220 ? '…' : '')
        return `<blockquote class="pin-quote-item">${html(snippet)}</blockquote>`
      }).join('')
    }

    if (readOnly) {
      const roNote = el.querySelector<HTMLElement>('[data-ro-note]')
      if (roNote) {
        roNote.hidden = !card.bodyMarkdown?.trim()
        roNote.textContent = card.bodyMarkdown ?? ''
      }
    } else {
      const titleInput = el.querySelector<HTMLInputElement>('.pin-title-input')
      const bodyInput = el.querySelector<HTMLTextAreaElement>('.pin-body-input')
      if (titleInput && document.activeElement !== titleInput && !pendingDraftTimers.has(card.id)) {
        titleInput.value = card.title ?? ''
      }
      if (bodyInput && document.activeElement !== bodyInput && !pendingDraftTimers.has(card.id)) {
        bodyInput.value = card.bodyMarkdown ?? ''
      }
      const swatchContainer = el.querySelector<HTMLElement>('[data-pin-swatches]')
      if (swatchContainer) swatchContainer.innerHTML = swatches(card.color)
    }
  }

  function createCardElement(card: ReadingCard): HTMLElement {
    const readOnly = card.sourceOrigin === 'zotero-readonly'
    const el = document.createElement('section')
    el.className = 'pin-card'
    el.tabIndex = -1
    el.dataset.cardId = card.id
    el.setAttribute('aria-label', roleNames[card.role])

    el.innerHTML = `<header class="pin-card-head">
        <div class="pin-head-left" data-pin-badges></div>
        <div class="pin-head-actions">
          ${!readOnly ? `<button type="button" class="icon-btn pin-ctl" data-global-pin title="跨书钉住：切换文献时继续保留在顶层">${icon('globe', 12)}跨书钉住</button>` : ''}
          <button type="button" class="icon-btn pin-ctl" data-minimize title="最小化到停靠栏 (Alt+Space)" aria-label="最小化卡片">${icon('minimize', 12)}</button>
          <button type="button" class="icon-btn pin-ctl" data-unpin title="收起顶层（保留在卡片库）" aria-label="收起顶层">${icon('close', 12)}</button>
        </div>
      </header>
      <div class="pin-anchors" data-pin-anchors hidden></div>
      <div class="pin-card-scroll">
        <div class="pin-crops" data-pin-crops hidden></div>
        <div class="pin-quotes" data-pin-quotes hidden></div>
        ${readOnly
          ? `<div class="pin-ro-note" data-ro-note hidden></div>`
          : `<input type="text" class="pin-title-input" placeholder="卡片标题（可选）" aria-label="卡片标题">
             <textarea class="pin-body-input" rows="3" placeholder="提炼观点、综合多处引文…" aria-label="卡片内容"></textarea>`}
      </div>
      <footer class="pin-card-foot">
        <div class="pin-foot-left">
          ${readOnly
            ? `<button type="button" class="tb-btn is-primary" data-clone-zotero>${icon('edit', 12)}克隆编辑</button>`
            : `<div class="swatches" data-pin-swatches></div>
               <button type="button" class="icon-btn pin-ctl" data-delete-card title="删除此卡片" aria-label="删除此卡片">${icon('trash', 12)}</button>`}
        </div>
        <div class="pin-foot-right">
          ${options.canAttach ? `<button type="button" class="tb-btn" data-attach-card title="将此卡片附入 AI 对话上下文">${icon('clip', 11)}附入对话</button>` : ''}
          ${options.canMessage ? `<button type="button" class="tb-btn" data-ask-card title="就此卡片向 AI 提问">${icon('chat', 11)}提问</button>` : ''}
        </div>
      </footer>
      <div class="pin-resize-handle" aria-hidden="true"></div>`

    el.addEventListener('focusin', () => {
      if (card.sourceOrigin === 'local') setActive(card.id)
    })
    el.addEventListener('pointerdown', () => {
      if (card.sourceOrigin === 'local') setActive(card.id)
    })

    if (!readOnly) {
      const titleInput = el.querySelector<HTMLInputElement>('.pin-title-input')!
      const bodyInput = el.querySelector<HTMLTextAreaElement>('.pin-body-input')!
      titleInput.value = card.title ?? ''
      bodyInput.value = card.bodyMarkdown ?? ''
      const onInput = () => {
        const latest = cardsById.get(card.id)
        if (!latest) return
        scheduleCardDraftSave(card.id, () => ({ title: titleInput.value, bodyMarkdown: bodyInput.value }))
      }
      titleInput.addEventListener('input', onInput)
      bodyInput.addEventListener('input', onInput)
    }

    el.onclick = event => {
      const button = event.target instanceof Element ? event.target.closest<HTMLButtonElement>('button') : null
      if (!button || button.disabled) return
      const current = cardsById.get(card.id)
      if (!current) return
      const pin = effectivePin(current)

      if (button.hasAttribute('data-minimize')) {
        toggleMinimized(current, true)
        return
      }
      if (button.hasAttribute('data-unpin')) {
        if (current.sourceOrigin === 'zotero-readonly') {
          sessionGeometry.delete(current.id)
          if (activeCardId === current.id) activeCardId = undefined
          sync()
          options.onPinStateChange?.()
          return
        }
        const pending = pendingDraftTimers.get(current.id)
        void Promise.resolve(pending?.flushNow()).then(() => {
          const refreshed = cardsById.get(current.id) ?? current
          persistPinGeometry(refreshed, { ...effectivePin(refreshed), pinned: false, minimized: false, globalPin: false })
          if (activeCardId === current.id) {
            activeCardId = pinnedCards().find(item => item.id !== current.id && item.sourceOrigin === 'local')?.id
            sync()
          }
        })
        return
      }
      if (button.hasAttribute('data-global-pin') && current.sourceOrigin === 'local') {
        persistPinGeometry(current, { ...pin, pinned: true, globalPin: !pin.globalPin })
        return
      }
      if (isColor(button.dataset.color) && current.sourceOrigin === 'local') {
        const nextColor = button.dataset.color
        if (nextColor === current.color) return
        const titleInput = el.querySelector<HTMLInputElement>('.pin-title-input')
        const bodyInput = el.querySelector<HTMLTextAreaElement>('.pin-body-input')
        clearPendingDraft(current.id)
        void options.saveCard(cardToUpsertInput(current, {
          color: nextColor,
          title: titleInput?.value ?? current.title,
          bodyMarkdown: bodyInput?.value ?? current.bodyMarkdown,
        })).then(saved => {
          cardsById.set(saved.id, saved)
          if (!signal.aborted) sync()
        }, options.onError)
        return
      }
      if (button.hasAttribute('data-delete-card') && current.sourceOrigin === 'local') {
        button.disabled = true
        clearPendingDraft(current.id)
        void options.deleteCard(current.id).catch(error => {
          button.disabled = false
          if (!signal.aborted) options.onError(error)
        })
        return
      }
      if (button.hasAttribute('data-clone-zotero')) {
        button.disabled = true
        const nextPin = nextCascadedPin(pin)
        void options.saveCard({
          docId: current.docId,
          role: current.role === 'highlight' ? 'excerpt' : current.role,
          color: current.color,
          title: current.title,
          bodyMarkdown: current.bodyMarkdown,
          anchors: current.anchors.map(anchor => toAnchorInput(anchor, false)),
          pin: nextPin,
        }).then(cloned => {
          sessionGeometry.delete(current.id)
          cardsById.set(cloned.id, cloned)
          setActive(cloned.id)
          sync()
          cardEls.get(cloned.id)?.querySelector<HTMLElement>('.pin-body-input')?.focus({ preventScroll: true })
        }, error => {
          button.disabled = false
          if (!signal.aborted) options.onError(error)
        })
        return
      }
      if (button.dataset.anchorIdx !== undefined) {
        const anchor = current.anchors[Number(button.dataset.anchorIdx)]
        if (!anchor) return
        if (anchor.docId && anchor.docId !== options.book.docId) {
          options.onCrossBookJump?.(anchor)
        } else {
          options.onJump({ href: anchor.chapterHref, blockId: anchor.startBlockId, pulse: true })
        }
        return
      }
      if (button.dataset.removeAnchor !== undefined && current.sourceOrigin === 'local' && current.anchors.length > 1) {
        const removeIdx = Number(button.dataset.removeAnchor)
        const remaining = current.anchors.filter((_, idx) => idx !== removeIdx).map(anchor => toAnchorInput(anchor))
        void options.saveCard(cardToUpsertInput(current, { anchors: remaining })).then(saved => {
          cardsById.set(saved.id, saved)
          if (!signal.aborted) sync()
        }, options.onError)
        return
      }
      if (button.hasAttribute('data-parallel-view')) {
        const group = findParallelAnchorGroup(current, options.book.docId)
        if (group) options.onParallelView(current, group.chapterHref, group.firstBlockId)
        return
      }
      if (button.hasAttribute('data-attach-card')) {
        button.disabled = true
        const pending = pendingDraftTimers.get(current.id)
        void Promise.resolve(pending?.flushNow())
          .then(() => options.attachCard(cardsById.get(current.id) ?? current))
          .catch(options.onError)
          .finally(() => { button.disabled = false })
        return
      }
      if (button.hasAttribute('data-ask-card')) {
        button.disabled = true
        const pending = pendingDraftTimers.get(current.id)
        void Promise.resolve(pending?.flushNow())
          .then(() => options.askCard(cardsById.get(current.id) ?? current))
          .catch(options.onError)
          .finally(() => { button.disabled = false })
      }
    }

    bindDragAndResize(el, card.id)
    updateCardDynamicContent(el, card)
    return el
  }

  function sync() {
    const visible = pinnedCards()
    const docked = visible.filter(card => effectivePin(card).minimized)
    const expanded = visible.filter(card => !effectivePin(card).minimized)

    if (activeCardId) {
      const active = cardsById.get(activeCardId)
      if (!active || !effectivePin(active).pinned || active.sourceOrigin === 'zotero-readonly') {
        activeCardId = expanded.find(card => card.sourceOrigin === 'local')?.id
      }
    } else {
      activeCardId = expanded.find(card => card.sourceOrigin === 'local')?.id
    }

    dockEl.hidden = docked.length === 0
    dockEl.innerHTML = docked.map(card => {
      const snippet = card.title?.trim() ||
        card.bodyMarkdown?.trim().split(/\n/)[0] ||
        card.anchors[0]?.quote.exact.trim() ||
        roleNames[card.role]
      const label = Array.from(snippet).slice(0, 18).join('') + (Array.from(snippet).length > 18 ? '…' : '')
      const anchorBadge = card.anchors.length > 0 ? `<span class="pin-dock-count">${card.anchors.length}</span>` : ''
      return `<button type="button" class="pin-dock-pill" data-dock-card="${html(card.id)}" title="点击展开卡片 (Alt+Space)">
        <span class="pin-color-dot" style="background:var(--sr-dot-${card.color})"></span>
        <span class="pin-dock-label">${html(label)}</span>${anchorBadge}
      </button>`
    }).join('')

    const expandedIds = new Set(expanded.map(card => card.id))
    for (const [id, el] of cardEls) {
      if (!expandedIds.has(id)) {
        el.remove()
        cardEls.delete(id)
      }
    }

    for (const card of expanded) {
      const existing = cardEls.get(card.id)
      if (existing) {
        updateCardDynamicContent(existing, card)
      } else {
        const created = createCardElement(card)
        cardEls.set(card.id, created)
        cardsContainer.append(created)
      }
    }
  }

  dockEl.onclick = event => {
    const pill = event.target instanceof Element ? event.target.closest<HTMLButtonElement>('[data-dock-card]') : null
    if (!pill?.dataset.dockCard) return
    const card = cardsById.get(pill.dataset.dockCard)
    if (card) toggleMinimized(card, true)
  }

  layer.addEventListener('keydown', event => {
    if (event.altKey && event.code === 'Space') {
      const target = event.target instanceof Element ? event.target : null
      const cardSec = target?.closest<HTMLElement>('.pin-card')
      const dockPill = target?.closest<HTMLElement>('[data-dock-card]')
      const id = cardSec?.dataset.cardId ?? dockPill?.dataset.dockCard
      const card = id ? cardsById.get(id) : undefined
      if (card) {
        event.preventDefault()
        toggleMinimized(card, true)
      }
    }
  }, { signal })

  if (typeof ResizeObserver !== 'undefined') {
    const observer = new ResizeObserver(() => {
      if (signal.aborted) return
      for (const [id, el] of cardEls) {
        if (interactingCardId === id) continue
        const card = cardsById.get(id)
        if (card) positionCardElement(el, effectivePin(card))
      }
    })
    observer.observe(layer)
    signal.addEventListener('abort', () => observer.disconnect(), { once: true })
  }

  async function loadAllPinned() {
    let offset = 0
    while (!signal.aborted) {
      const res = await call('list_cards', {
        docId: options.book.docId,
        includeGlobalPinned: true,
        offset,
      }, signal)
      if (signal.aborted) return
      for (const card of res.cards) {
        cardsById.set(card.id, card)
      }
      offset += res.cards.length
      if (!res.hasMore || res.cards.length === 0) break
    }
    sync()
  }

  if (!options.disableInitialLoad) {
    void loadAllPinned().catch(error => {
      if (!signal.aborted) options.onError(error)
    })
  }

  signal.addEventListener('abort', () => {
    for (const id of Array.from(pendingDraftTimers.keys())) clearPendingDraft(id)
    layer.remove()
  }, { once: true })

  sync()

  return {
    activeEditableCard(): ReadingCard | undefined {
      if (!activeCardId) return undefined
      const card = cardsById.get(activeCardId)
      if (!card || card.sourceOrigin === 'zotero-readonly' || !effectivePin(card).pinned) return undefined
      return card
    },
    nextPinGeometry(base?: Partial<PinGeometry>): PinGeometry {
      return nextCascadedPin(base)
    },
    upsertExternal(card: ReadingCard, opts?: { focusEditor?: boolean; pulse?: boolean }) {
      cardsById.set(card.id, card)
      if (effectivePin(card).pinned && card.sourceOrigin === 'local') {
        activeCardId = card.id
      }
      sync()
      const el = cardEls.get(card.id)
      if (!el) return
      if (opts?.pulse) {
        el.classList.remove('pin-card-pulse')
        void el.offsetWidth
        el.classList.add('pin-card-pulse')
        el.addEventListener('animationend', () => el.classList.remove('pin-card-pulse'), { once: true })
      }
      if (opts?.focusEditor) {
        const input = el.querySelector<HTMLElement>(card.role === 'synthesis' ? '.pin-title-input' : '.pin-body-input')
        input?.focus({ preventScroll: true })
      }
    },
    removeExternal(id: string) {
      clearPendingDraft(id)
      cardsById.delete(id)
      sessionGeometry.delete(id)
      if (activeCardId === id) activeCardId = undefined
      sync()
    },
    promoteOrFocus(card: ReadingCard) {
      cardsById.set(card.id, card)
      const currentPin = effectivePin(card)
      if (card.sourceOrigin === 'zotero-readonly') {
        sessionGeometry.set(card.id, currentPin.pinned && !currentPin.minimized ? currentPin : nextCascadedPin())
        sync()
        options.onPinStateChange?.()
        const el = cardEls.get(card.id)
        el?.focus({ preventScroll: true })
        return
      }
      if (currentPin.pinned && !currentPin.minimized) {
        setActive(card.id)
        const el = cardEls.get(card.id)
        if (el) {
          el.classList.remove('pin-card-pulse')
          void el.offsetWidth
          el.classList.add('pin-card-pulse')
          el.addEventListener('animationend', () => el.classList.remove('pin-card-pulse'), { once: true })
          el.querySelector<HTMLElement>('.pin-body-input')?.focus({ preventScroll: true })
        }
        return
      }
      const nextPin: PinGeometry = currentPin.pinned
        ? { ...currentPin, minimized: false }
        : nextCascadedPin(card.pin.width > 0 ? card.pin : undefined)
      setActive(card.id)
      void options.saveCard(cardToUpsertInput(card, { pin: nextPin })).then(saved => {
        cardsById.set(saved.id, saved)
        setActive(saved.id)
        if (!signal.aborted) {
          sync()
          cardEls.get(saved.id)?.querySelector<HTMLElement>('.pin-body-input')?.focus({ preventScroll: true })
        }
      }, options.onError)
    },
    async flush() {
      const tasks = Array.from(pendingDraftTimers.values()).map(item => {
        window.clearTimeout(item.timer)
        return item.flushNow()
      })
      pendingDraftTimers.clear()
      await Promise.all(tasks)
    },
    allCards(): ReadingCard[] {
      return Array.from(cardsById.values())
    },
    replaceCards(cards: readonly ReadingCard[]) {
      cardsById.clear()
      for (const card of cards) cardsById.set(card.id, card)
      sync()
    },
    isCardPinned(id: string): boolean {
      const card = cardsById.get(id)
      return card ? effectivePin(card).pinned : false
    },
    toggleCardPin(card: ReadingCard) {
      cardsById.set(card.id, card)
      const currentPin = effectivePin(card)
      if (!currentPin.pinned) {
        this.promoteOrFocus(card)
        return
      }
      if (card.sourceOrigin === 'zotero-readonly') {
        sessionGeometry.delete(card.id)
        if (activeCardId === card.id) activeCardId = undefined
        sync()
        options.onPinStateChange?.()
        return
      }
      const pending = pendingDraftTimers.get(card.id)
      void Promise.resolve(pending?.flushNow()).then(() => {
        const refreshed = cardsById.get(card.id) ?? card
        persistPinGeometry(refreshed, { ...effectivePin(refreshed), pinned: false, minimized: false, globalPin: false })
        if (activeCardId === card.id) {
          activeCardId = pinnedCards().find(item => item.id !== card.id && item.sourceOrigin === 'local')?.id
          sync()
        }
      })
    },
  }
}
