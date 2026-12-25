import { groupIdForList, listKey, workbenchOrder } from './workbench-order.ts'
import { call, escapeHTML as html } from './api.ts'
import { anchorJump } from './highlights.ts'
import { icon, swatches } from './icons.ts'
import { anchorChipLabel, findParallelAnchorGroup } from './pin-layer.ts'
import { TEST_IDS } from './selectors.ts'
import { bookTitle, cardToUpsertInput, colors, flattenTOC, isColor, safeColor, safeRoleLabel, toAnchorInput } from './state.ts'
import type {
  Book, CardAnchor, CardGroup, CardRole, Color, Jump, ReadingCard, TOCNode, UpsertCardInput,
} from './state.ts'

export const workbenchRoleFilters = ['all', 'synthesis', 'excerpt', 'highlight', 'zotero', 'footnote-pin'] as const
export type WorkbenchRoleFilter = typeof workbenchRoleFilters[number]

export function isWorkbenchRoleFilter(value: string | undefined): value is WorkbenchRoleFilter {
  return value === 'all' || value === 'synthesis' || value === 'excerpt' || value === 'highlight' || value === 'zotero' || value === 'footnote-pin'
}

const roleFilterLabels: Record<WorkbenchRoleFilter, string> = {
  all: '全部',
  synthesis: '写作',
  excerpt: '摘录',
  highlight: '划线',
  zotero: 'Zotero',
  'footnote-pin': '脚注',
}

const cardRoleBadgeLabels: Record<CardRole, string> = {
  highlight: '划线',
  excerpt: '摘录',
  synthesis: '写作',
  'footnote-pin': '脚注',
}

export function matchesWorkbenchFilter(
  card: ReadingCard,
  roleFilter: WorkbenchRoleFilter,
  colorFilter: 'all' | Color,
): boolean {
  if (colorFilter !== 'all' && card.color !== colorFilter) return false
  switch (roleFilter) {
    case 'all':
      return true
    case 'synthesis':
      return card.role === 'synthesis'
    case 'excerpt':
      return card.role === 'excerpt' || card.role === 'footnote-pin'
    case 'footnote-pin':
      return card.role === 'footnote-pin'
    case 'highlight':
      return card.role === 'highlight'
    case 'zotero':
      return card.sourceOrigin === 'zotero-readonly'
    default: {
      const _exhaustive: never = roleFilter
      return _exhaustive
    }
  }
}

export function orderCardGroups(groups: readonly CardGroup[]): CardGroup[] {
  return [...groups].sort((a, b) => a.sortOrder - b.sortOrder || a.id.localeCompare(b.id))
}

export function orderWorkbenchCards(cards: readonly ReadingCard[]): ReadingCard[] {
  return [...cards].sort((a, b) =>
    a.sortOrder - b.sortOrder ||
    a.createdAt - b.createdAt ||
    a.id.localeCompare(b.id),
  )
}

export type PartitionedWorkbench = {
  groups: { group: CardGroup; cards: ReadingCard[] }[]
  ungrouped: ReadingCard[]
}

export function partitionCardsByGroup(
  cards: readonly ReadingCard[],
  groups: readonly CardGroup[],
): PartitionedWorkbench {
  const orderedGroups = orderCardGroups(groups)
  const buckets = new Map<string, ReadingCard[]>()
  for (const group of orderedGroups) buckets.set(group.id, [])
  const ungrouped: ReadingCard[] = []

  for (const card of cards) {
    const gid = card.groupId ?? ''
    const bucket = gid ? buckets.get(gid) : undefined
    if (bucket) bucket.push(card)
    else ungrouped.push(card)
  }

  return {
    groups: orderedGroups.map(group => ({
      group,
      cards: orderWorkbenchCards(buckets.get(group.id) ?? []),
    })),
    ungrouped: orderWorkbenchCards(ungrouped),
  }
}

export function createCardGroup(existingGroups: readonly CardGroup[], color: Color = 'amber'): CardGroup {
  const ordered = orderCardGroups(existingGroups)
  const nextOrder = ordered.length > 0 ? ordered[ordered.length - 1].sortOrder + 10 : 0
  const rand = Math.random().toString(36).slice(2, 8)
  return {
    id: `grp-${Date.now()}-${rand}`,
    title: '',
    color,
    sortOrder: nextOrder,
    collapsed: false,
  }
}

export function reorderCardGroups(
  groups: readonly CardGroup[],
  groupId: string,
  delta: -1 | 1,
): CardGroup[] {
  const ordered = orderCardGroups(groups)
  const idx = ordered.findIndex(item => item.id === groupId)
  const targetIdx = idx + delta
  if (idx < 0 || targetIdx < 0 || targetIdx >= ordered.length) {
    return ordered.map((group, index) => ({ ...group, sortOrder: index * 10 }))
  }
  const swapped = [...ordered]
  const temp = swapped[idx]
  swapped[idx] = swapped[targetIdx]
  swapped[targetIdx] = temp
  return swapped.map((group, index) => ({ ...group, sortOrder: index * 10 }))
}

export function dissolveCardGroup(
  groups: readonly CardGroup[],
  cards: readonly ReadingCard[],
  groupId: string,
): { groups: CardGroup[]; updatedCards: ReadingCard[] } {
  const remainingGroups = orderCardGroups(groups)
    .filter(item => item.id !== groupId)
    .map((group, index) => ({ ...group, sortOrder: index * 10 }))

  const existingUngroupedLocal = orderWorkbenchCards(
    cards.filter(card => card.sourceOrigin === 'local' && (!card.groupId || !remainingGroups.some(g => g.id === card.groupId)) && card.groupId !== groupId),
  )
  let nextSort = existingUngroupedLocal.length > 0
    ? existingUngroupedLocal[existingUngroupedLocal.length - 1].sortOrder + 10
    : 0

  const movedLocal = orderWorkbenchCards(
    cards.filter(card => card.sourceOrigin === 'local' && card.groupId === groupId),
  )
  const updatedCards: ReadingCard[] = movedLocal.map(card => {
    const updated: ReadingCard = { ...card, groupId: '', sortOrder: nextSort }
    nextSort += 10
    return updated
  })

  return { groups: remainingGroups, updatedCards }
}

export type WorkbenchCardMove =
  | { kind: 'step'; cardId: string; delta: -1 | 1 }
  | { kind: 'place'; cardId: string; targetGroupId: string; targetCardId?: string; placement?: 'before' | 'after' }

export function moveCardInWorkbench(
  cards: readonly ReadingCard[],
  groups: readonly CardGroup[],
  move: WorkbenchCardMove,
): ReadingCard[] {
  const moving = cards.find(item => item.id === move.cardId)
  if (!moving || moving.sourceOrigin !== 'local') return []

  const validGroupIds = new Set(groups.map(group => group.id))
  const bucketKey = (card: ReadingCard): string =>
    card.groupId && validGroupIds.has(card.groupId) ? card.groupId : ''

  if (move.kind === 'step') {
    const currentBucket = bucketKey(moving)
    const bucketCards = orderWorkbenchCards(
      cards.filter(item => item.sourceOrigin === 'local' && bucketKey(item) === currentBucket),
    )
    const idx = bucketCards.findIndex(item => item.id === moving.id)
    const nextIdx = idx + move.delta
    if (idx < 0 || nextIdx < 0 || nextIdx >= bucketCards.length) return []

    const reordered = [...bucketCards]
    const tmp = reordered[idx]
    reordered[idx] = reordered[nextIdx]
    reordered[nextIdx] = tmp

    const changed: ReadingCard[] = []
    reordered.forEach((card, position) => {
      const nextOrder = position * 10
      const normalizedGroup = currentBucket
      if (card.sortOrder !== nextOrder || (card.groupId ?? '') !== normalizedGroup) {
        changed.push({ ...card, groupId: normalizedGroup, sortOrder: nextOrder })
      }
    })
    return changed
  }

  const destGroup = move.targetGroupId && validGroupIds.has(move.targetGroupId) ? move.targetGroupId : ''
  const srcGroup = bucketKey(moving)

  const destCards = orderWorkbenchCards(
    cards.filter(item => item.sourceOrigin === 'local' && item.id !== moving.id && bucketKey(item) === destGroup),
  )

  let insertIndex = destCards.length
  if (move.targetCardId) {
    const refIdx = destCards.findIndex(item => item.id === move.targetCardId)
    if (refIdx >= 0) {
      insertIndex = move.placement === 'after' ? refIdx + 1 : refIdx
    }
  }
  destCards.splice(insertIndex, 0, { ...moving, groupId: destGroup })

  const changed: ReadingCard[] = []
  destCards.forEach((card, position) => {
    const nextOrder = position * 10
    const prevOriginal = cards.find(item => item.id === card.id)
    if (!prevOriginal || prevOriginal.sortOrder !== nextOrder || (prevOriginal.groupId ?? '') !== destGroup) {
      changed.push({ ...card, groupId: destGroup, sortOrder: nextOrder })
    }
  })

  if (srcGroup !== destGroup) {
    const remainingSrc = orderWorkbenchCards(
      cards.filter(item => item.sourceOrigin === 'local' && item.id !== moving.id && bucketKey(item) === srcGroup),
    )
    remainingSrc.forEach((card, position) => {
      const nextOrder = position * 10
      if (card.sortOrder !== nextOrder) {
        changed.push({ ...card, groupId: srcGroup, sortOrder: nextOrder })
      }
    })
  }

  return changed
}

const exportRoleLabels: Record<CardRole, string> = {
  highlight: '划线',
  excerpt: '摘录',
  synthesis: '写作综合',
  'footnote-pin': '脚注钉住',
}

export function formatWorkbenchOutlineMarkdown(
  book: Book,
  toc: readonly TOCNode[],
  groups: readonly CardGroup[],
  cards: readonly ReadingCard[],
): string {
  const lines = [`# 《${bookTitle(book)}》卡片提纲（${cards.length} 张）`, '']
  if (book.authors) lines.push(`- 作者：${book.authors}`)
  if (book.docId.startsWith('zotero:')) {
    const key = book.parentItemKey || book.attachmentKey
    if (key) lines.push(`- Zotero itemKey: \`${key}\``)
  } else if (book.filePath) {
    const ticks = '`'.repeat(1 + Math.max(0, ...(book.filePath.match(/`+/g) ?? []).map(run => run.length)))
    const path = ticks.length > 1 ? ` ${book.filePath} ` : book.filePath
    lines.push(`- 文件：${ticks}${path}${ticks}`)
  }

  const chapterTitles = new Map<string, string>()
  for (const node of flattenTOC([...toc])) {
    if (!chapterTitles.has(node.href)) chapterTitles.set(node.href, node.title)
  }

  const appendCardLines = (card: ReadingCard) => {
    const origin = card.sourceOrigin === 'zotero-readonly' ? ' · Zotero' : ''
    const heading = card.title?.trim() ? ` ${card.title.trim()}` : ''
    lines.push('', `- **[${safeRoleLabel(card.role, exportRoleLabels)}${origin}]**${heading}`)
    for (const anchor of card.anchors) {
      const ch = chapterTitles.get(anchor.chapterHref) ?? anchor.chapterHref
      const locParts = [anchor.pageLabel ? `p.${anchor.pageLabel}` : ch]
      if (anchor.startBlockId) {
        locParts.push(anchor.endBlockId && anchor.endBlockId !== anchor.startBlockId
          ? `\`${anchor.startBlockId}\`-\`${anchor.endBlockId}\``
          : `\`${anchor.startBlockId}\``)
      }
      lines.push(`  - 来源：${locParts.join(' · ')}`)
      if (anchor.quote.exact.trim()) {
        for (const qLine of anchor.quote.exact.split(/\r\n?|\n/)) {
          lines.push(`    > ${qLine}`)
        }
      }
    }
    if (card.bodyMarkdown?.trim()) {
      lines.push(`  - 笔记：${card.bodyMarkdown.trim().replace(/\r\n?|\n/g, '\n    ')}`)
    }
  }

  const partitioned = partitionCardsByGroup(cards, groups)
  const nonEmptyGroups = partitioned.groups.filter(entry => entry.cards.length > 0)

  if (nonEmptyGroups.length === 0) {
    for (const card of partitioned.ungrouped) appendCardLines(card)
    return lines.join('\n') + '\n'
  }

  for (const entry of nonEmptyGroups) {
    const trimmedTitle = entry.group.title.trim()
    if (trimmedTitle) {
      lines.push('', `## ${trimmedTitle}`)
    } else {
      lines.push('', '---')
    }
    for (const card of entry.cards) appendCardLines(card)
  }

  if (partitioned.ungrouped.length > 0) {
    lines.push('', '## 未分组')
    for (const card of partitioned.ungrouped) appendCardLines(card)
  }

  return lines.join('\n') + '\n'
}

export type WorkbenchOptions = {
  book: Book
  getTOC: () => readonly TOCNode[]
  canAttach: boolean
  isCardPinned: (cardId: string) => boolean
  onTogglePin: (card: ReadingCard) => void
  onSaveCard: (input: UpsertCardInput) => Promise<ReadingCard>
  onSaveCardsBatch: (inputs: UpsertCardInput[]) => Promise<void>
  onDeleteCard: (id: string) => Promise<void>
  onUpdateGroups: (groups: CardGroup[]) => void
  onBeforeReorder?: () => Promise<void>
  onFlushGroups: () => Promise<void>
  onAttachOutline: (cardIds?: string[]) => Promise<void>
  onCopyText: (text: string, button: HTMLButtonElement) => Promise<void>
  onJump: (jump: Jump) => void
  onCrossBookJump?: (anchor: CardAnchor) => void
  onParallelView: (card: ReadingCard, chapterHref: string, firstBlockId: string) => void
  onClose: () => void
  onError: (error: unknown) => void
}

function syncOrderedChildren(container: HTMLElement, desired: readonly HTMLElement[]) {
  const desiredSet = new Set(desired)
  for (const child of Array.from(container.children)) {
    if (child instanceof HTMLElement && !desiredSet.has(child)) {
      child.remove()
    }
  }
  desired.forEach((node, index) => {
    const current = container.children[index]
    if (current !== node) {
      container.insertBefore(node, current ?? null)
    }
  })
}

export function mountWorkbench(
  host: HTMLElement,
  initialCards: readonly ReadingCard[],
  initialGroups: readonly CardGroup[],
  options: WorkbenchOptions,
  signal: AbortSignal,
) {
  let allCards: ReadingCard[] = [...initialCards]
  let groups: CardGroup[] = orderCardGroups(initialGroups)
  let roleFilter: WorkbenchRoleFilter = 'all'
  let colorFilter: 'all' | Color = 'all'
  let ordering = Promise.resolve()
  let lastOrder = ordering
  const unbind = new Map<HTMLElement, () => void>()

  const cardEls = new Map<string, HTMLElement>()
  const groupEls = new Map<string, HTMLElement>()
  const cropCache = new Map<string, string>()
  const cropPending = new Set<string>()
  const pendingCardDrafts = new Map<string, {
    timer: number
    fields: { title: string; bodyMarkdown: string }
    flushNow: () => Promise<void>
  }>()
  const pendingGroupDrafts = new Map<string, { timer: number; flushNow: () => void }>()

  host.dataset.testid = TEST_IDS.workbenchPane
  host.innerHTML = `<header class="wb-head">
      <div class="wb-head-top">
        <div class="wb-title-row">
          ${icon('layout', 14)}
          <strong>编排台</strong>
          <span class="wb-count-badge" data-wb-count>0</span>
        </div>
        <div class="wb-head-actions">
          <button type="button" class="tb-btn" data-wb-new-group data-testid="${TEST_IDS.workbenchNewGroup}" title="新建卡片组（标题可留空）">${icon('folder', 12)}+新建组</button>
          <button type="button" class="tb-btn is-active" data-wb-new-synthesis title="新建写作综合卡">${icon('plus', 12)}+写作卡</button>
          <button type="button" class="icon-btn find-ctl" data-wb-close title="收起编排台" aria-label="收起编排台">${icon('close', 13)}</button>
        </div>
      </div>
      <div class="wb-filter-bar">
        <div class="wb-role-pills" data-wb-roles role="group" aria-label="按类型筛选卡片"></div>
        <div class="swatches wb-color-dots" data-wb-colors role="group" aria-label="按颜色筛选卡片"></div>
      </div>
    </header>
    <div class="wb-body" data-wb-body>
      <div class="wb-groups-wrap" data-wb-groups></div>
      <section class="wb-ungrouped" data-wb-ungrouped data-drop-group="">
        <header class="wb-ungrouped-head" data-wb-ungrouped-head hidden>
          <span>未分组</span>
          <span class="wb-group-count" data-wb-ungrouped-count>0</span>
        </header>
        <div class="wb-card-list" data-wb-ungrouped-list></div>
      </section>
      <div class="empty-state wb-empty" data-wb-empty hidden></div>
    </div>
    <footer class="wb-foot">
      <span class="rail-meta" data-wb-summary></span>
      <div class="wb-foot-actions">
        <button type="button" class="tb-btn" data-wb-copy>${icon('copy', 12)}复制提纲</button>
        ${options.canAttach ? `<button type="button" class="tb-btn is-primary" data-wb-attach data-testid="${TEST_IDS.workbenchAttachOutline}">${icon('clip', 12)}附提纲到对话</button>` : ''}
      </div>
    </footer>`

  const countBadge = host.querySelector<HTMLElement>('[data-wb-count]')!
  const rolesEl = host.querySelector<HTMLElement>('[data-wb-roles]')!
  const colorsEl = host.querySelector<HTMLElement>('[data-wb-colors]')!
  const bodyEl = host.querySelector<HTMLElement>('[data-wb-body]')!
  const groupsWrap = host.querySelector<HTMLElement>('[data-wb-groups]')!
  const ungroupedSec = host.querySelector<HTMLElement>('[data-wb-ungrouped]')!
  const ungroupedHead = host.querySelector<HTMLElement>('[data-wb-ungrouped-head]')!
  const ungroupedCount = host.querySelector<HTMLElement>('[data-wb-ungrouped-count]')!
  const ungroupedList = host.querySelector<HTMLElement>('[data-wb-ungrouped-list]')!
  const emptyEl = host.querySelector<HTMLElement>('[data-wb-empty]')!
  const summaryEl = host.querySelector<HTMLElement>('[data-wb-summary]')!
  const copyBtn = host.querySelector<HTMLButtonElement>('[data-wb-copy]')!
  const attachBtn = host.querySelector<HTMLButtonElement>('[data-wb-attach]')

  function bookCards(): ReadingCard[] {
    return allCards.filter(card =>
      card.docId === options.book.docId || card.anchors.some(a => a.docId === options.book.docId),
    )
  }

  function filteredCards(): ReadingCard[] {
    return bookCards().filter(card => matchesWorkbenchFilter(card, roleFilter, colorFilter))
  }

  const board = workbenchOrder({
    cardLabel: id => allCards.find(c => c.id === id)?.title || '卡片',
    groupLabel: id => groups.find(g => g.id === id)?.title || (id ? '未命名组' : '未分组'),
    moveCard: (cardId, targetGroupId, targetCardId) => {
      enqueueWrite(async () => {
        if (targetGroupId && !groups.some(g => g.id === targetGroupId)) return
        const changed = moveCardInWorkbench(bookCards(), groups, {
          kind: 'place', cardId, targetGroupId, targetCardId, placement: 'before',
        })
        await saveOrder(changed)
      })
    },
    moveGroups: ids => {
      enqueueWrite(async () => {
        const current = new Map(groups.map(g => [g.id, g]))
        // A group created during the draft flush keeps its slot. Reorder only
        // surviving participants, using their latest titles and colors.
        const participants = new Set(ids)
        const order = ids.filter(id => current.has(id))
        let index = 0
        groups = groups.map((group, i) => {
          const next = participants.has(group.id) ? current.get(order[index++])! : group
          return { ...next, sortOrder: i * 10 }
        })
        options.onUpdateGroups(groups)
      })
    },
  })
  const { cards: transfer, groups: reorder } = board.api
  transfer.bindList(ungroupedSec, listKey(''))
  board.subscribe(() => {
    for (const el of bodyEl.querySelectorAll('.is-dragging, .is-drop-target, .is-drop-before, .is-drop-after')) {
      el.classList.remove('is-dragging', 'is-drop-target', 'is-drop-before', 'is-drop-after')
    }
    const { cardDraft, groupDraft, groups: groupIds } = board.get()
    if (groupDraft?.keys.length) {
      const slot = groupDraft.order.indexOf(groupDraft.key)
      const target = groupIds[slot]
      if (target !== groupDraft.key) groupEls.get(target)?.classList.add('is-drop-target')
      return
    }
    if (!cardDraft?.keys.length) return
    const { key, lists } = cardDraft
    cardEls.get(key)?.classList.add('is-dragging')
    const target = Object.entries(lists).find(([, ids]) => ids.includes(key))
    if (!target) return
    const [list, ids] = target
    const idx = ids.indexOf(key)
    if (ids[idx + 1]) cardEls.get(ids[idx + 1])?.classList.add('is-drop-before')
    else if (idx > 0) cardEls.get(ids[idx - 1])?.classList.add('is-drop-after')
    else (groupEls.get(groupIdForList(list)) ?? ungroupedSec).classList.add('is-drop-target')
  })

  function readFilter() {
    return { role: roleFilter, color: colorFilter, visibleCount: filteredCards().length, totalCount: bookCards().length }
  }

  function setFilter(role: WorkbenchRoleFilter, color: Color | 'all' = 'all') {
    if (!isWorkbenchRoleFilter(role) || (color !== 'all' && !isColor(color))) throw new Error('无效的卡片筛选条件')
    if (role !== roleFilter || color !== colorFilter) {
      transfer.cancel()
      reorder.cancel()
      roleFilter = role
      colorFilter = color
      sync()
    }
    return readFilter()
  }

  function loadCropAsset(docId: string, assetHref: string) {
    const key = `${docId}::${assetHref}`
    if (cropCache.has(key) || cropPending.has(key)) return
    cropPending.add(key)
    void call('get_asset', { docId, assetHref }, signal).then(({ dataUri }) => {
      cropPending.delete(key)
      if (signal.aborted || !/^data:image\//i.test(dataUri)) return
      cropCache.set(key, dataUri)
      sync()
    }, error => {
      cropPending.delete(key)
      if (!signal.aborted) options.onError(error)
    })
  }

  function clearPendingCardDraft(id: string) {
    const entry = pendingCardDrafts.get(id)
    if (entry) {
      window.clearTimeout(entry.timer)
      pendingCardDrafts.delete(id)
    }
  }

  function scheduleCardDraft(id: string, fields: { title: string; bodyMarkdown: string }) {
    clearPendingCardDraft(id)
    let saving: Promise<void> | undefined
    const flushNow = () => {
      if (saving) return saving
      saving = (async () => {
        await options.onBeforeReorder?.()
        if (signal.aborted || pendingCardDrafts.get(id)?.flushNow !== flushNow) return
        const current = allCards.find(item => item.id === id)
        const { title, bodyMarkdown } = fields
        if (!current || current.sourceOrigin !== 'local' ||
            ((current.title ?? '') === title && (current.bodyMarkdown ?? '') === bodyMarkdown)) {
          pendingCardDrafts.delete(id)
          return
        }
        const saved = await options.onSaveCard(cardToUpsertInput(current, fields))
        allCards = allCards.map(card => card === current ? saved : card)
        if (pendingCardDrafts.get(id)?.flushNow === flushNow) pendingCardDrafts.delete(id)
      })().finally(() => { saving = undefined })
      return saving
    }
    const timer = window.setTimeout(() => {
      void ordering.then(() => {
        if (pendingCardDrafts.get(id)?.flushNow === flushNow) return flushNow()
      }).catch(options.onError)
    }, 450)
    pendingCardDrafts.set(id, { timer, fields, flushNow })
  }

  function scheduleGroupTitleDraft(groupId: string, readTitle: () => string) {
    const prev = pendingGroupDrafts.get(groupId)
    if (prev) window.clearTimeout(prev.timer)
    const flushNow = () => {
      pendingGroupDrafts.delete(groupId)
      const nextTitle = readTitle()
      const idx = groups.findIndex(g => g.id === groupId)
      if (idx < 0 || groups[idx].title === nextTitle) return
      groups = groups.map(g => g.id === groupId ? { ...g, title: nextTitle } : g)
      options.onUpdateGroups(groups)
      syncGroupSelectOptions()
    }
    const timer = window.setTimeout(flushNow, 320)
    pendingGroupDrafts.set(groupId, { timer, flushNow })
  }

  function groupOptionLabel(group: CardGroup, index: number): string {
    const trimmed = group.title.trim()
    return trimmed || `未命名组 ${index + 1}`
  }

  function syncGroupSelectOptions() {
    const orderedGroups = orderCardGroups(groups)
    const validIds = new Set(orderedGroups.map(g => g.id))
    for (const [cardId, el] of cardEls) {
      const sel = el.querySelector<HTMLSelectElement>('.wb-group-select')
      if (!sel) continue
      const card = allCards.find(item => item.id === cardId)
      const selectedId = card?.groupId && validIds.has(card.groupId) ? card.groupId : ''
      sel.innerHTML = `<option value="">未分组</option>` +
        orderedGroups.map((g, idx) => `<option value="${html(g.id)}">${html(groupOptionLabel(g, idx))}</option>`).join('')
      sel.value = selectedId
    }
  }

  async function saveOrder(changed: ReadingCard[]) {
    if (!changed.length) return
    await options.onSaveCardsBatch(changed.map(card => cardToUpsertInput(card)))
    const saved = new Map(changed.map(c => [c.id, c]))
    allCards = allCards.map(card => {
      const next = saved.get(card.id)
      return next ? { ...card, groupId: next.groupId, sortOrder: next.sortOrder } : card
    })
  }

  function enqueueWrite(change: () => Promise<void>) {
    lastOrder = ordering.then(async () => {
      signal.throwIfAborted()
      await options.onBeforeReorder?.()
      await flushDrafts()
      signal.throwIfAborted()
      await change()
      await options.onFlushGroups()
    })
    ordering = lastOrder.catch(error => {
      if (!signal.aborted) options.onError(error)
    }).finally(() => {
      if (!signal.aborted) {
        sync()
        syncGroupSelectOptions()
      }
    })
    return ordering
  }

  // An upsert replaces the entire card. Build it only after previous moves
  // and drafts have returned, so a field edit cannot restore an older order.
  function editCard(id: string, patch: (card: ReadingCard) => Partial<UpsertCardInput> | undefined) {
    enqueueWrite(async () => {
      const current = allCards.find(item => item.id === id)
      if (!current || current.sourceOrigin !== 'local') return
      const fields = patch(current)
      if (!fields) return
      const saved = await options.onSaveCard(cardToUpsertInput(current, fields))
      allCards = allCards.map(item => item === current ? saved : item)
    })
  }

  function updateCardElement(el: HTMLElement, card: ReadingCard, bucketIndex: number, bucketLocalCount: number) {
    const readOnly = card.sourceOrigin === 'zotero-readonly'
    const isPinned = options.isCardPinned(card.id)
    const color = safeColor(card.color)
    el.dataset.color = color
    el.classList.toggle('is-readonly', readOnly)
    el.classList.toggle('is-pinned', isPinned)
    el.style.setProperty('--wb-accent', `var(--sr-dot-${color})`)

    const badgeEl = el.querySelector<HTMLElement>('[data-wb-card-badges]')!
    badgeEl.innerHTML = `<span class="pin-color-dot" style="background:var(--sr-dot-${color})"></span>
      <span class="wb-role-tag">${html(safeRoleLabel(card.role, cardRoleBadgeLabels))}</span>
      ${readOnly ? '<span class="tag is-mono">Zotero</span>' : ''}`

    const pinBtn = el.querySelector<HTMLButtonElement>('[data-wb-pin]')!
    pinBtn.classList.toggle('is-active', isPinned)
    pinBtn.setAttribute('aria-pressed', String(isPinned))

    if (!readOnly) {
      const upBtn = el.querySelector<HTMLButtonElement>('[data-card-move="-1"]')
      const downBtn = el.querySelector<HTMLButtonElement>('[data-card-move="1"]')
      if (upBtn) upBtn.disabled = bucketIndex <= 0
      if (downBtn) downBtn.disabled = bucketIndex < 0 || bucketIndex >= bucketLocalCount - 1

      const orderedGroups = orderCardGroups(groups)
      const validIds = new Set(orderedGroups.map(g => g.id))
      const sel = el.querySelector<HTMLSelectElement>('.wb-group-select')
      if (sel && document.activeElement !== sel) {
        const selectedId = card.groupId && validIds.has(card.groupId) ? card.groupId : ''
        sel.innerHTML = `<option value="">未分组</option>` +
          orderedGroups.map((g, idx) => `<option value="${html(g.id)}">${html(groupOptionLabel(g, idx))}</option>`).join('')
        sel.value = selectedId
      }
    }

    const anchorsEl = el.querySelector<HTMLElement>('[data-wb-anchors]')!
    const parallelTarget = findParallelAnchorGroup(card, options.book.docId)
    if (card.anchors.length === 0) {
      anchorsEl.hidden = true
      anchorsEl.replaceChildren()
    } else {
      anchorsEl.hidden = false
      const canRemoveAnchor = !readOnly && card.anchors.length > 1
      anchorsEl.innerHTML = card.anchors.map((anchor, idx) => {
        const chip = anchorChipLabel(anchor, options.book.docId)
        const tip = anchor.quote.exact.trim().slice(0, 140) || chip
        return `<span class="pin-anchor-chip">
          <button type="button" class="pin-anchor-jump" data-wb-anchor="${idx}" title="${html(tip)}">${html(chip)}</button>
          ${canRemoveAnchor ? `<button type="button" class="pin-anchor-rm" data-wb-rm-anchor="${idx}" aria-label="移除关联锚点" title="移除此锚点">×</button>` : ''}
        </span>`
      }).join('') + (parallelTarget
        ? `<button type="button" class="tb-btn is-active pin-parallel-btn" data-wb-parallel title="跳转并折叠锚点之间的段落，同屏并排对照">${icon('fold', 11)}并排原处</button>`
        : '')
    }

    const cropsEl = el.querySelector<HTMLElement>('[data-wb-crops]')!
    const cropAnchors = card.anchors.filter(anchor => Boolean(anchor.cropAssetHref))
    if (cropAnchors.length === 0) {
      cropsEl.hidden = true
      cropsEl.replaceChildren()
    } else {
      cropsEl.hidden = false
      cropsEl.innerHTML = cropAnchors.map((anchor, idx) => {
        const docId = anchor.docId || card.docId
        const href = anchor.cropAssetHref!
        const uri = cropCache.get(`${docId}::${href}`)
        if (!uri) loadCropAsset(docId, href)
        return uri
          ? `<button type="button" class="wb-crop-thumb-btn" data-wb-crop-jump="${idx}" title="点击跳转到原版页位置"><img class="wb-crop-img" src="${html(uri)}" alt="PDF 区域摘录"></button>`
          : '<span class="pin-crop-loading">正在载入截图摘录…</span>'
      }).join('')
    }

    const quotesEl = el.querySelector<HTMLElement>('[data-wb-quotes]')!
    const quotes = card.anchors.filter(anchor => anchor.quote.exact.trim().length > 0)
    if (quotes.length === 0) {
      quotesEl.hidden = true
      quotesEl.replaceChildren()
    } else {
      quotesEl.hidden = false
      quotesEl.innerHTML = quotes.map(anchor => {
        const chars = Array.from(anchor.quote.exact.trim())
        const snippet = chars.slice(0, 180).join('') + (chars.length > 180 ? '…' : '')
        return `<blockquote class="pin-quote-item">${html(snippet)}</blockquote>`
      }).join('')
    }

    if (readOnly) {
      const roNote = el.querySelector<HTMLElement>('[data-wb-ro-note]')
      if (roNote) {
        roNote.hidden = !card.bodyMarkdown?.trim()
        roNote.textContent = card.bodyMarkdown ?? ''
      }
    } else {
      const titleInput = el.querySelector<HTMLInputElement>('.wb-title-input')
      const bodyInput = el.querySelector<HTMLTextAreaElement>('.wb-body-input')
      if (titleInput && document.activeElement !== titleInput && !pendingCardDrafts.has(card.id)) {
        titleInput.value = card.title ?? ''
      }
      if (bodyInput && document.activeElement !== bodyInput && !pendingCardDrafts.has(card.id)) {
        bodyInput.value = card.bodyMarkdown ?? ''
      }
      const swatchWrap = el.querySelector<HTMLElement>('[data-wb-card-swatches]')
      if (swatchWrap) swatchWrap.innerHTML = swatches(color)
    }
  }

  function createCardElement(card: ReadingCard): HTMLElement {
    const readOnly = card.sourceOrigin === 'zotero-readonly'
    const el = document.createElement('article')
    el.className = 'wb-card'
    el.dataset.cardId = card.id
    el.tabIndex = -1

    el.innerHTML = `<header class="wb-card-head">
        <div class="wb-card-head-left">
          ${!readOnly ? `<span class="wb-drag-handle" title="拖拽移动分组或调整顺序" role="button" tabindex="0">${icon('grip', 12)}</span>` : ''}
          <div class="wb-card-badges" data-wb-card-badges></div>
        </div>
        <div class="wb-card-head-right">
          ${!readOnly
            ? `<select class="wb-group-select" aria-label="移动到分组" title="选择所属分组"></select>
               <button type="button" class="icon-btn wb-mini-btn" data-card-move="-1" title="上移卡片" aria-label="上移卡片">${icon('up', 12)}</button>
               <button type="button" class="icon-btn wb-mini-btn" data-card-move="1" title="下移卡片" aria-label="下移卡片">${icon('down', 12)}</button>`
            : ''}
          <button type="button" class="tb-btn wb-pin-btn" data-wb-pin title="钉到或收起顶层悬浮卡片层">${icon('pin', 11)}Pin 浮层</button>
        </div>
      </header>
      <div class="wb-card-anchors" data-wb-anchors hidden></div>
      <div class="wb-card-content">
        <div class="pin-crops" data-wb-crops hidden></div>
        <div class="pin-quotes" data-wb-quotes hidden></div>
        ${readOnly
          ? `<div class="pin-ro-note" data-wb-ro-note hidden></div>`
          : `<input type="text" class="wb-title-input" placeholder="卡片标题（可选）…" aria-label="卡片标题">
             <textarea class="wb-body-input" rows="2" placeholder="整理批注或综合论点…" aria-label="卡片笔记"></textarea>`}
      </div>
      <footer class="wb-card-foot">
        ${readOnly
          ? `<button type="button" class="tb-btn is-primary" data-wb-clone>${icon('edit', 12)}克隆编辑</button>`
          : `<div class="swatches" data-wb-card-swatches></div>
             <button type="button" class="icon-btn wb-mini-btn" data-wb-delete title="删除卡片" aria-label="删除卡片">${icon('trash', 12)}</button>`}
      </footer>`

    if (!readOnly) {
      const titleInput = el.querySelector<HTMLInputElement>('.wb-title-input')!
      const bodyInput = el.querySelector<HTMLTextAreaElement>('.wb-body-input')!
      const draft = pendingCardDrafts.get(card.id)?.fields
      titleInput.value = draft?.title ?? card.title ?? ''
      bodyInput.value = draft?.bodyMarkdown ?? card.bodyMarkdown ?? ''
      const onInput = () => {
        scheduleCardDraft(card.id, { title: titleInput.value, bodyMarkdown: bodyInput.value })
      }
      titleInput.addEventListener('input', onInput)
      bodyInput.addEventListener('input', onInput)

      const groupSelect = el.querySelector<HTMLSelectElement>('.wb-group-select')!
      groupSelect.addEventListener('change', () => {
        transfer.move(card.id, listKey(groupSelect.value), Number.MAX_SAFE_INTEGER)
      })

      unbind.set(el, transfer.bindItem(el, card.id))
      const handle = el.querySelector<HTMLElement>('.wb-drag-handle')!
      handle.setAttribute('aria-label', '移动卡片，空格拿起或放下，上下排序，左右换组，Esc 取消')
      handle.style.touchAction = 'none'
      handle.onkeydown = event => { transfer.keydown(event, card.id) }
      el.onpointerdown = event => {
        if (event.target instanceof Element && !event.target.closest('input,textarea,select,button,a')) {
          transfer.pointerdown(event, card.id)
        }
      }
    }

    el.onclick = event => {
      const btn = event.target instanceof Element ? event.target.closest<HTMLButtonElement>('button') : null
      if (!btn || btn.disabled) return
      const current = allCards.find(item => item.id === card.id)
      if (!current) return

      if (btn.hasAttribute('data-wb-pin')) {
        enqueueWrite(async () => {
          const latest = allCards.find(item => item.id === card.id)
          if (latest) options.onTogglePin(latest)
        })
        return
      }
      if (btn.dataset.cardMove !== undefined && current.sourceOrigin === 'local') {
        const delta = Number(btn.dataset.cardMove) < 0 ? -1 : 1
        board.api.stepCard(current.id, delta)
        return
      }
      if (btn.dataset.wbAnchor !== undefined) {
        const anchor = current.anchors[Number(btn.dataset.wbAnchor)]
        if (!anchor) return
        if (anchor.docId && anchor.docId !== options.book.docId) {
          options.onCrossBookJump?.(anchor)
        } else {
          options.onJump(anchorJump(anchor))
        }
        return
      }
      if (btn.dataset.wbCropJump !== undefined) {
        const cropAnchors = current.anchors.filter(a => Boolean(a.cropAssetHref))
        const anchor = cropAnchors[Number(btn.dataset.wbCropJump)]
        if (anchor) {
          options.onJump({ href: anchor.chapterHref, blockId: anchor.startBlockId, pulse: true })
        }
        return
      }
      if (btn.dataset.wbRmAnchor !== undefined && current.sourceOrigin === 'local' && current.anchors.length > 1) {
        const anchor = current.anchors[Number(btn.dataset.wbRmAnchor)]
        if (!anchor) return
        editCard(card.id, latest => {
          const remaining = latest.anchors.filter(item => item.id !== anchor.id)
          if (!remaining.length || remaining.length === latest.anchors.length) return
          return { anchors: remaining.map(item => toAnchorInput(item)) }
        })
        return
      }
      if (btn.hasAttribute('data-wb-parallel')) {
        const parallel = findParallelAnchorGroup(current, options.book.docId)
        if (parallel) options.onParallelView(current, parallel.chapterHref, parallel.firstBlockId)
        return
      }
      if (isColor(btn.dataset.color) && current.sourceOrigin === 'local') {
        const nextColor = btn.dataset.color
        editCard(card.id, latest => latest.color === nextColor ? undefined : { color: nextColor })
        return
      }
      if (btn.hasAttribute('data-wb-delete') && current.sourceOrigin === 'local') {
        btn.disabled = true
        clearPendingCardDraft(current.id)
        void enqueueWrite(async () => {
          if (allCards.some(item => item.id === card.id && item.sourceOrigin === 'local')) {
            await options.onDeleteCard(card.id)
          }
        }).finally(() => { btn.disabled = false })
        return
      }
      if (btn.hasAttribute('data-wb-clone')) {
        btn.disabled = true
        void options.onSaveCard({
          docId: current.docId,
          role: current.role === 'highlight' ? 'excerpt' : current.role,
          color: current.color,
          title: current.title,
          bodyMarkdown: current.bodyMarkdown,
          anchors: current.anchors.map(a => toAnchorInput(a, false)),
          pin: { pinned: false, minimized: false, globalPin: false, xRatio: 0.52, yRatio: 0.12, width: 292, height: 220 },
        }).then(cloned => {
          if (signal.aborted) return
          cardEls.get(cloned.id)?.querySelector<HTMLElement>('.wb-body-input')?.focus({ preventScroll: true })
        }, error => {
          btn.disabled = false
          if (!signal.aborted) options.onError(error)
        })
      }
    }

    return el
  }

  function updateGroupElement(
    sec: HTMLElement,
    group: CardGroup,
    groupIndex: number,
    totalGroups: number,
    cardsInGroup: readonly ReadingCard[],
  ) {
    const groupColor = safeColor(group.color)
    sec.dataset.color = groupColor
    sec.style.setProperty('--wb-group-accent', `var(--sr-dot-${groupColor})`)
    sec.classList.toggle('is-collapsed', group.collapsed)

    const toggleBtn = sec.querySelector<HTMLButtonElement>('[data-group-collapse]')!
    toggleBtn.setAttribute('aria-expanded', String(!group.collapsed))
    toggleBtn.innerHTML = icon(group.collapsed ? 'right' : 'down', 12)

    const titleInput = sec.querySelector<HTMLInputElement>('.wb-group-title')!
    if (document.activeElement !== titleInput && !pendingGroupDrafts.has(group.id)) {
      titleInput.value = group.title
    }

    const count = sec.querySelector<HTMLElement>('[data-group-count]')!
    count.textContent = String(cardsInGroup.length)
    count.setAttribute('aria-label', `移动分组，${groupOptionLabel(group, groupIndex)}，共 ${cardsInGroup.length} 张，空格拿起或放下，上下排序，Esc 取消`)

    const swatchesEl = sec.querySelector<HTMLElement>('[data-group-swatches]')!
    swatchesEl.innerHTML = colors.map(c =>
      `<button type="button" class="wb-group-dot${c === groupColor ? ' is-selected' : ''}" data-group-color="${c}" aria-label="组颜色 ${c}" aria-pressed="${c === groupColor}" style="background:var(--sr-dot-${c})"></button>`,
    ).join('')

    const upBtn = sec.querySelector<HTMLButtonElement>('[data-group-move="-1"]')!
    const downBtn = sec.querySelector<HTMLButtonElement>('[data-group-move="1"]')!
    upBtn.disabled = groupIndex <= 0
    downBtn.disabled = groupIndex >= totalGroups - 1

    const listContainer = sec.querySelector<HTMLElement>('[data-group-list]')!
    listContainer.hidden = group.collapsed
    const emptyHint = sec.querySelector<HTMLElement>('[data-group-empty]')!
    emptyHint.hidden = group.collapsed || cardsInGroup.length > 0

    const localCards = cardsInGroup.filter(c => c.sourceOrigin === 'local')
    const renderedCardNodes = cardsInGroup.map(c => {
      const existing = cardEls.get(c.id) ?? createCardElement(c)
      cardEls.set(c.id, existing)
      const localIdx = localCards.findIndex(item => item.id === c.id)
      updateCardElement(existing, c, localIdx, localCards.length)
      return existing
    })
    syncOrderedChildren(listContainer, renderedCardNodes)
  }

  function createGroupElement(group: CardGroup): HTMLElement {
    const sec = document.createElement('section')
    sec.className = 'wb-group'
    sec.dataset.groupId = group.id

    sec.innerHTML = `<header class="wb-group-head">
        <button type="button" class="chev-fold" data-group-collapse aria-label="折叠或展开分组"></button>
        <input type="text" class="wb-group-title" placeholder="可选组标题…" aria-label="可选组标题">
        <span class="wb-group-count" data-group-count role="button" tabindex="0" title="拖拽移动分组">0</span>
        <div class="wb-group-swatches" data-group-swatches></div>
        <button type="button" class="icon-btn wb-mini-btn" data-group-move="-1" title="上移分组" aria-label="上移分组">${icon('up', 12)}</button>
        <button type="button" class="icon-btn wb-mini-btn" data-group-move="1" title="下移分组" aria-label="下移分组">${icon('down', 12)}</button>
        <button type="button" class="icon-btn wb-mini-btn" data-group-dissolve title="解散此组（保留组内卡片至未分组）" aria-label="解散此组">${icon('close', 12)}</button>
      </header>
      <div class="wb-group-empty" data-group-empty hidden>拖拽卡片至此组，或用卡片右上角菜单移入</div>
      <div class="wb-card-list" data-group-list></div>`

    const titleInput = sec.querySelector<HTMLInputElement>('.wb-group-title')!
    titleInput.value = group.title
    titleInput.addEventListener('input', () => {
      scheduleGroupTitleDraft(group.id, () => titleInput.value)
    })

    sec.tabIndex = -1
    const unbindList = transfer.bindList(sec, listKey(group.id))
    // Measure and preview just the header, even for a long or collapsed group.
    const head = sec.querySelector<HTMLElement>('.wb-group-head')!
    const handle = head.querySelector<HTMLElement>('[data-group-count]')!
    handle.style.cursor = 'grab'
    handle.style.touchAction = 'none'
    handle.style.userSelect = 'none'
    handle.onkeydown = event => { reorder.keydown(event, group.id) }
    head.onpointerdown = event => {
      if (event.target instanceof Element && !event.target.closest('input, button')) {
        reorder.pointerdown(event, group.id)
      }
    }
    const unbindGroup = reorder.bind(head, { key: group.id, props: {} })
    unbind.set(sec, () => {
      unbindList()
      unbindGroup()
    })

    sec.onclick = event => {
      const btn = event.target instanceof Element ? event.target.closest<HTMLButtonElement>('button') : null
      if (!btn || btn.disabled) return
      if (btn.closest('.wb-card')) return
      const currentGroup = groups.find(item => item.id === group.id)
      if (!currentGroup) return

      if (btn.hasAttribute('data-group-collapse')) {
        groups = groups.map(g => g.id === group.id ? { ...g, collapsed: !g.collapsed } : g)
        options.onUpdateGroups(groups)
        sync()
        return
      }
      if (isColor(btn.dataset.groupColor)) {
        const nextColor = btn.dataset.groupColor
        if (nextColor === currentGroup.color) return
        groups = groups.map(g => g.id === group.id ? { ...g, color: nextColor } : g)
        options.onUpdateGroups(groups)
        sync()
        return
      }
      if (btn.dataset.groupMove !== undefined) {
        const delta = Number(btn.dataset.groupMove) < 0 ? -1 : 1
        board.api.stepGroup(group.id, delta)
        return
      }
      if (btn.hasAttribute('data-group-dissolve')) {
        enqueueWrite(async () => {
          if (!groups.some(g => g.id === group.id)) return
          const dissolved = dissolveCardGroup(groups, bookCards(), group.id)
          await saveOrder(dissolved.updatedCards)
          groups = groups.filter(g => g.id !== group.id).map((g, i) => ({ ...g, sortOrder: i * 10 }))
          options.onUpdateGroups(groups)
          sync()
          if (document.activeElement === document.body) host.querySelector<HTMLButtonElement>('[data-wb-new-group]')?.focus()
        })
      }
    }

    return sec
  }

  function renderFilterControls() {
    rolesEl.innerHTML = workbenchRoleFilters.filter(key => key !== 'footnote-pin' || key === roleFilter).map(key => {
      const active = roleFilter === key
      return `<button type="button" class="chip wb-filter-pill${active ? ' is-active' : ''}" data-wb-role="${key}" aria-pressed="${active}">${roleFilterLabels[key]}</button>`
    }).join('')

    colorsEl.innerHTML = colors.map(color => {
      const active = colorFilter === color
      return `<button type="button" class="swatch-dot${active ? ' is-selected' : ''}" data-wb-color="${color}" aria-label="筛选颜色 ${color}" aria-pressed="${active}" style="background:var(--sr-dot-${color})"></button>`
    }).join('')
  }

  function sync() {
    const focused = document.activeElement
    const focusRow = focused?.closest<HTMLElement>('.wb-card, .wb-group')
    const totalBookCards = bookCards()
    const visible = filteredCards()
    countBadge.textContent = String(totalBookCards.length)
    renderFilterControls()

    const isFiltered = roleFilter !== 'all' || colorFilter !== 'all'
    summaryEl.textContent = isFiltered
      ? `显示 ${visible.length} / ${totalBookCards.length} 张`
      : `共 ${totalBookCards.length} 张${groups.length > 0 ? ` · ${groups.length} 组` : ''}`
    copyBtn.disabled = visible.length === 0
    if (attachBtn) attachBtn.disabled = visible.length === 0

    const visibleIds = new Set(visible.map(c => c.id))
    for (const [id, el] of cardEls) {
      if (!visibleIds.has(id)) {
        unbind.get(el)?.()
        unbind.delete(el)
        el.remove()
        cardEls.delete(id)
      }
    }

    const activeGroupIds = new Set(groups.map(g => g.id))
    for (const [gid, el] of groupEls) {
      if (!activeGroupIds.has(gid)) {
        unbind.get(el)?.()
        unbind.delete(el)
        el.remove()
        groupEls.delete(gid)
      }
    }

    const partitioned = partitionCardsByGroup(visible, groups)
    const localIds = (cards: ReadingCard[]) => cards.filter(c => c.sourceOrigin === 'local').map(c => c.id)
    board.api.sync(groups.map(g => g.id), Object.fromEntries([
      ...partitioned.groups.map(({ group, cards }) => [listKey(group.id), localIds(cards)]),
      [listKey(''), localIds(partitioned.ungrouped)],
    ]))
    const renderedGroupNodes = partitioned.groups.map((entry, idx) => {
      const existing = groupEls.get(entry.group.id) ?? createGroupElement(entry.group)
      groupEls.set(entry.group.id, existing)
      updateGroupElement(existing, entry.group, idx, partitioned.groups.length, entry.cards)
      return existing
    })
    syncOrderedChildren(groupsWrap, renderedGroupNodes)

    const hasGroups = partitioned.groups.length > 0
    ungroupedHead.hidden = !hasGroups
    ungroupedCount.textContent = String(partitioned.ungrouped.length)
    ungroupedSec.hidden = !hasGroups && partitioned.ungrouped.length === 0

    const ungroupedLocal = partitioned.ungrouped.filter(c => c.sourceOrigin === 'local')
    const renderedUngroupedNodes = partitioned.ungrouped.map(c => {
      const existing = cardEls.get(c.id) ?? createCardElement(c)
      cardEls.set(c.id, existing)
      const localIdx = ungroupedLocal.findIndex(item => item.id === c.id)
      updateCardElement(existing, c, localIdx, ungroupedLocal.length)
      return existing
    })
    syncOrderedChildren(ungroupedList, renderedUngroupedNodes)

    if (focused instanceof HTMLElement && focusRow && bodyEl.contains(focusRow) && document.activeElement !== focused) {
      const next = focused.matches(':disabled') ? focusRow.querySelector<HTMLElement>('[data-card-move]:enabled, [data-group-move]:enabled') : focused
      const target = next ?? focusRow
      const collapsed = target.closest('.wb-group.is-collapsed')
      const fallback = target.closest('[data-group-list]') && collapsed?.querySelector<HTMLElement>('[data-group-collapse]')
      if (fallback) fallback.focus({ preventScroll: true })
      else target.focus({ preventScroll: true })
    }
    const completelyEmpty = !hasGroups && visible.length === 0
    emptyEl.hidden = !completelyEmpty
    if (completelyEmpty) {
      emptyEl.textContent = totalBookCards.length === 0
        ? '尚无卡片。可在正文划词、在 PDF 原版页框选图表，或点上方「+写作卡」「+新建组」开始编排。'
        : '没有符合当前筛选条件的卡片。'
    }
  }

  async function flushDrafts() {
    for (const entry of pendingGroupDrafts.values()) {
      window.clearTimeout(entry.timer)
      entry.flushNow()
    }
    pendingGroupDrafts.clear()

    const cardTasks = Array.from(pendingCardDrafts.values()).map(entry => {
      window.clearTimeout(entry.timer)
      return entry.flushNow()
    })
    await Promise.all([...cardTasks, options.onFlushGroups()])
  }

  async function flushAllPending() {
    await ordering
    await flushDrafts()
  }

  async function flushStrict() {
    for (;;) {
      const pending = lastOrder
      try {
        await pending
      } finally {
        if (pending === lastOrder) lastOrder = ordering
      }
      const settled = ordering
      await settled
      signal.throwIfAborted()
      await flushDrafts()
      signal.throwIfAborted()
      if (ordering === settled && pendingCardDrafts.size === 0 && pendingGroupDrafts.size === 0) return
    }
  }

  function refreshGroups(nextGroups: readonly CardGroup[]) {
    groups = orderCardGroups(nextGroups)
    sync()
    syncGroupSelectOptions()
  }

  rolesEl.onclick = event => {
    const btn = event.target instanceof Element ? event.target.closest<HTMLButtonElement>('[data-wb-role]') : null
    const role = btn?.dataset.wbRole
    if (isWorkbenchRoleFilter(role) && role !== roleFilter) {
      setFilter(role, colorFilter)
      rolesEl.querySelector<HTMLElement>('[aria-pressed="true"]')?.focus()
    }
  }

  colorsEl.onclick = event => {
    const btn = event.target instanceof Element ? event.target.closest<HTMLButtonElement>('[data-wb-color]') : null
    const color = btn?.dataset.wbColor
    if (isColor(color)) {
      setFilter(roleFilter, colorFilter === color ? 'all' : color)
      colorsEl.querySelector<HTMLElement>(`[data-wb-color="${color}"]`)?.focus()
    }
  }

  host.querySelector<HTMLButtonElement>('[data-wb-close]')!.onclick = () => options.onClose()

  host.querySelector<HTMLButtonElement>('[data-wb-new-group]')!.onclick = () => {
    const created = createCardGroup(groups, colorFilter === 'all' ? 'amber' : colorFilter)
    groups = [...orderCardGroups(groups), created]
    options.onUpdateGroups(groups)
    sync()
    const createdEl = groupEls.get(created.id)
    createdEl?.scrollIntoView({ block: 'nearest' })
    createdEl?.querySelector<HTMLInputElement>('.wb-group-title')?.focus({ preventScroll: true })
  }

  const newSynthBtn = host.querySelector<HTMLButtonElement>('[data-wb-new-synthesis]')!
  newSynthBtn.onclick = () => {
    newSynthBtn.disabled = true
    const currentBookCards = bookCards()
    const targetGroupId = groups.length > 0 ? orderCardGroups(groups)[0].id : ''
    const existingInTarget = orderWorkbenchCards(
      currentBookCards.filter(c => c.sourceOrigin === 'local' && (c.groupId ?? '') === targetGroupId),
    )
    const nextSort = existingInTarget.length > 0 ? existingInTarget[existingInTarget.length - 1].sortOrder + 10 : 0
    void options.onSaveCard({
      docId: options.book.docId,
      groupId: targetGroupId,
      sortOrder: nextSort,
      role: 'synthesis',
      color: colorFilter === 'all' ? 'amber' : colorFilter,
      title: '',
      bodyMarkdown: '',
      anchors: [],
      pin: { pinned: false, minimized: false, globalPin: false, xRatio: 0.52, yRatio: 0.12, width: 292, height: 220 },
    }).then(created => {
      if (signal.aborted) return
      if (roleFilter !== 'all' && roleFilter !== 'synthesis') {
        roleFilter = 'all'
        sync()
      }
      const el = cardEls.get(created.id)
      el?.scrollIntoView({ block: 'nearest' })
      el?.querySelector<HTMLInputElement>('.wb-title-input')?.focus({ preventScroll: true })
    }, options.onError).finally(() => {
      newSynthBtn.disabled = false
    })
  }

  copyBtn.onclick = () => {
    void flushAllPending().then(() => {
      const visible = filteredCards()
      if (!visible.length) return
      const md = formatWorkbenchOutlineMarkdown(options.book, options.getTOC(), groups, visible)
      return options.onCopyText(md, copyBtn)
    }).catch(options.onError)
  }

  if (attachBtn) {
    attachBtn.onclick = () => {
      attachBtn.disabled = true
      void flushAllPending().then(() => {
        const total = bookCards()
        const visible = filteredCards()
        if (!visible.length) return
        const isSubset = visible.length !== total.length
        return options.onAttachOutline(isSubset ? visible.map(c => c.id) : undefined)
      }).catch(options.onError).finally(() => {
        if (!signal.aborted) attachBtn.disabled = filteredCards().length === 0
      })
    }
  }

  signal.addEventListener('abort', () => {
    for (const entry of pendingGroupDrafts.values()) window.clearTimeout(entry.timer)
    for (const entry of pendingCardDrafts.values()) window.clearTimeout(entry.timer)
    pendingGroupDrafts.clear()
    pendingCardDrafts.clear()
    board.destroy()
    unbind.clear()
    host.replaceChildren()
  }, { once: true })

  sync()

  return {
    readFilter, setFilter,
    setCards(cards: readonly ReadingCard[]) {
      allCards = [...cards]
      sync()
    },
    setGroups: refreshGroups,
    refreshGroups,
    refreshPinStates() {
      sync()
    },
    focusCard(cardId: string) {
      if (roleFilter !== 'all' || colorFilter !== 'all') {
        const target = allCards.find(c => c.id === cardId)
        if (target && !matchesWorkbenchFilter(target, roleFilter, colorFilter)) {
          roleFilter = 'all'
          colorFilter = 'all'
        }
      }
      const target = allCards.find(c => c.id === cardId)
      if (target?.groupId) {
        const grp = groups.find(g => g.id === target.groupId)
        if (grp?.collapsed) {
          groups = groups.map(g => g.id === grp.id ? { ...g, collapsed: false } : g)
          options.onUpdateGroups(groups)
        }
      }
      sync()
      const el = cardEls.get(cardId)
      if (!el) return
      el.scrollIntoView({ block: 'nearest' })
      el.classList.remove('wb-card-pulse')
      void el.offsetWidth
      el.classList.add('wb-card-pulse')
      el.addEventListener('animationend', () => el.classList.remove('wb-card-pulse'), { once: true })
    },
    flushStrict,
    flush: () => flushAllPending().catch(options.onError),
  }
}
