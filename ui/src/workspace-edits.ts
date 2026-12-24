import { z } from 'zod'
import { colors, defaultPinGeometry } from './state.ts'
import type { CardGroup, ReadingCard } from './state.ts'
import { moveCardInWorkbench, orderCardGroups, orderWorkbenchCards } from './workbench.ts'

const id = z.string().min(1).max(256)
const title = z.string().max(512)
const body = z.string().max(16000)
const color = z.enum(colors)
export const workspaceEdit = z.discriminatedUnion('action', [
  z.strictObject({ action: z.literal('create'), title, body: body.optional(), color: color.optional() }),
  z.strictObject({ action: z.literal('edit'), cardId: id, title: title.optional(), body: body.optional(), color: color.optional() }),
  z.strictObject({ action: z.literal('pin'), cardId: id, pinned: z.boolean(), minimized: z.boolean().optional(),
    xRatio: z.number().min(0).max(1).optional(), yRatio: z.number().min(0).max(1).optional() }),
  z.strictObject({ action: z.literal('move'), cardIds: z.array(id).min(1).max(200),
    groupId: z.string().max(256).optional(), newGroup: title.trim().min(1).optional(), beforeId: id.optional() }),
  z.strictObject({ action: z.literal('delete'), cardId: id }),
  z.strictObject({ action: z.literal('undo') }),
])
export type Edit = z.infer<typeof workspaceEdit>
type Change = { id: string; before?: ReadingCard; after?: ReadingCard }
export type Batch = { docId: string; changes: Change[]; beforeGroups?: CardGroup[]; afterGroups?: CardGroup[] }
export type Receipt = { cards: ReadingCard[]; deleted: string[] }
type Board = { docId: string; cards: ReadingCard[]; groups: CardGroup[] }

function local(board: Board, id: string) {
  const card = board.cards.find(item => item.id === id && item.docId === board.docId && item.sourceOrigin === 'local')
  if (!card) throw new Error('卡片不存在、属于其他书或为只读')
  return card
}

function prepare(board: Board, edit: Exclude<Edit, { action: 'undo' }>): Batch {
  const { docId, groups } = board
  if (edit.action === 'create') {
    const id = crypto.randomUUID()
    const card: ReadingCard = {
      id, docId, title: edit.title, bodyMarkdown: edit.body, color: edit.color ?? 'amber', role: 'synthesis',
      sourceOrigin: 'local', anchors: [], pin: { ...defaultPinGeometry, pinned: false },
      sortOrder: Math.max(0, ...board.cards.map(c => c.sortOrder)) + 10, createdAt: 0, updatedAt: 0,
    }
    return { docId, changes: [{ id, after: card }] }
  }
  if (edit.action === 'move') {
    if ((edit.groupId === undefined) === (edit.newGroup === undefined)) throw new Error('请指定目标组或新组名称')
    const ids = new Set(edit.cardIds)
    if (ids.size !== edit.cardIds.length || (edit.beforeId && ids.has(edit.beforeId))) throw new Error('移动目标重复')
    const afterGroups = orderCardGroups(groups)
    const targetGroupId = edit.groupId ?? crypto.randomUUID()
    if (edit.newGroup) {
      afterGroups.push({ id: targetGroupId, title: edit.newGroup, color: 'amber', collapsed: false,
        sortOrder: (afterGroups.at(-1)?.sortOrder ?? 0) + 10 })
    } else if (targetGroupId && !groups.some(g => g.id === targetGroupId)) throw new Error('目标组不存在')
    if (edit.beforeId && (local(board, edit.beforeId).groupId ?? '') !== targetGroupId) throw new Error('参照卡不在目标组')
    const cards = new Map(board.cards.map(c => [c.id, c]))
    for (const cardId of edit.cardIds) {
      local(board, cardId)
      const moved = moveCardInWorkbench([...cards.values()], afterGroups, {
        kind: 'place', cardId, targetGroupId, targetCardId: edit.beforeId, placement: 'before',
      })
      for (const card of moved) cards.set(card.id, card)
    }
    const changes: Change[] = []
    for (const before of board.cards) {
      const after = cards.get(before.id)!
      if (before.sortOrder !== after.sortOrder || before.groupId !== after.groupId) changes.push({ id: before.id, before, after })
    }
    return { docId, changes, beforeGroups: groups, afterGroups }
  }
  const before = local(board, edit.cardId)
  const id = before.id
  if (edit.action === 'delete') return { docId, changes: [{ id, before }] }
  const after = edit.action === 'edit' ? {
    ...before, title: edit.title ?? before.title, bodyMarkdown: edit.body ?? before.bodyMarkdown, color: edit.color ?? before.color,
  } : { ...before, pin: {
    ...before.pin, pinned: edit.pinned, minimized: edit.pinned && !!edit.minimized,
    xRatio: edit.xRatio ?? before.pin.xRatio, yRatio: edit.yRatio ?? before.pin.yRatio,
  } }
  return { docId, changes: [{ id, before, after }] }
}

const conflict = () => new Error('卡片或分组已再次修改，未覆盖现有内容')
const equal = (a: unknown, b: unknown) => JSON.stringify(a) === JSON.stringify(b)

function arrangement(board: Board, affected: Set<string>) {
  return orderWorkbenchCards(board.cards.filter(c => affected.has(c.groupId ?? '')))
    .map(c => [c.id, c.groupId ?? '', c.sortOrder])
}

type History = { batch: Batch; order?: ReturnType<typeof arrangement>; affected: Set<string> }

// Invert fields changed by this operation, never an old snapshot of the entire document.
function reverse(board: Board, history: History): Batch {
  const { batch, order, affected } = history
  if (order && (!equal(order, arrangement(board, affected)) ||
      !equal(orderCardGroups(board.groups), batch.afterGroups))) throw conflict()
  const changes = batch.changes.map(({ id, before, after }) => {
    const current = board.cards.find(c => c.id === id)
    if (!after) {
      if (current || (before?.groupId && !board.groups.some(g => g.id === before.groupId))) throw conflict()
      return { id, after: before }
    }
    if (!current || current.sourceOrigin !== 'local') throw conflict()
    if (!before) {
      if (!equal({ ...current, updatedAt: 0 }, { ...after, updatedAt: 0 })) throw conflict()
      return { id, before: current }
    }
    const restored = { ...current }
    for (const key of ['groupId', 'sortOrder', 'title', 'bodyMarkdown', 'color', 'pin'] as const) {
      if (equal(before[key], after[key])) continue
      if (!equal(current[key], after[key])) throw conflict()
      Object.assign(restored, { [key]: before[key] })
    }
    return { id, before: current, after: restored }
  })
  return { docId: board.docId, changes, beforeGroups: batch.afterGroups, afterGroups: batch.beforeGroups }
}

export function workspaceHistory() {
  const books = new Map<string, History[]>()
  return {
    clear: () => books.clear(),
    depth: (docId: string) => books.get(docId)?.length ?? 0,
    async execute(board: Board, edit: Edit, save: (batch: Batch) => Promise<Receipt>) {
      const stack = books.get(board.docId) ?? []
      const last = stack.at(-1)
      if (edit.action === 'undo' && !last) throw new Error('本次会话中没有可撤销的修改')
      const batch = edit.action === 'undo' ? reverse(board, last!) : prepare(board, edit)
      if (!batch.changes.length) return { cards: [], deleted: [] }
      const result = await save(batch)
      if (edit.action === 'undo') stack.pop()
      else {
        const saved = new Map(result.cards.map(card => [card.id, card]))
        const affected = new Set<string>()
        for (const change of batch.changes) {
          change.after = saved.get(change.id)
          affected.add(change.before?.groupId ?? '')
          affected.add(change.after?.groupId ?? '')
        }
        const order = batch.afterGroups && arrangement({
          ...board, cards: board.cards.map(c => saved.get(c.id) ?? c),
        }, affected)
        stack.push(structuredClone({ batch, order, affected }))
      }
      books.set(board.docId, stack)
      return result
    },
  }
}
