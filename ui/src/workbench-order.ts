import { createReorder, createTransfer, definePrimitive } from '@ui-sdk/core'
import type { ReorderDraft, TransferDraft, TransferLists } from '@ui-sdk/core'

type BoardOrder = {
  groups: string[]
  lists: TransferLists
  groupDraft: ReorderDraft | null
  cardDraft: TransferDraft | null
}

type OrderActions = {
  moveCard: (id: string, group: string, before?: string) => void
  moveGroups: (ids: string[]) => void
  cardLabel: (id: string) => string
  groupLabel: (id: string) => string
}

// Keep the ungrouped list distinct from a missing target and from object keys.
export const listKey = (groupId: string) => 'group:' + groupId
export const groupIdForList = (list: string) => list.slice('group:'.length)
const verbs = { grab: '拿起', move: '移动', drop: '放下', cancel: '取消移动' }

export function workbenchOrder(actions: OrderActions) {
  const order = definePrimitive({
    name: 'workbench-order',
    state: (): BoardOrder => ({ groups: [], lists: {}, groupDraft: null, cardDraft: null }),
    api: context => {
      const { store } = context
      const cards = createTransfer<BoardOrder>(context, {
        key: 'lists', draft: 'cardDraft',
        label: actions.cardLabel,
        listLabel: list => actions.groupLabel(groupIdForList(list)),
        message: ({ type, label, list, position, total }) => `${verbs[type]}${label}，${list}，第 ${position} 张，共 ${total} 张`,
        accepts: (_, list) => Object.hasOwn(store.get().lists, list),
        set(lists, { key, to }) {
          const index = lists[to].indexOf(key)
          if (index < 0) return false
          actions.moveCard(key, groupIdForList(to), lists[to][index + 1])
          return true
        },
      })
      const groups = createReorder<BoardOrder>(context, {
        slot: 'group', key: 'groups', draft: 'groupDraft', preview: true,
        label: actions.groupLabel,
        message: ({ type, label, position, total }) => `${verbs[type]}${label}，第 ${position} 组，共 ${total} 组`,
        set(ids) {
          actions.moveGroups(ids)
          return true
        },
      })
      return {
        cards, groups,
        sync(ids: string[], lists: TransferLists) {
          store.set({ groups: ids, lists })
        },
        stepCard(id: string, delta: -1 | 1) {
          const entry = Object.entries(store.get().lists).find(([, ids]) => ids.includes(id))
          if (!entry) return false
          const [list, ids] = entry
          const index = ids.indexOf(id) + delta
          return index >= 0 && index < ids.length && cards.move(id, list, index)
        },
        stepGroup(id: string, delta: -1 | 1) {
          const ids = store.get().groups
          const index = ids.indexOf(id) + delta
          return index >= 0 && index < ids.length && groups.move(id, index)
        },
      }
    },
    slots: slot => ({ group: slot({}) }),
  })
  return order({ id: 'workbench-order' })
}
