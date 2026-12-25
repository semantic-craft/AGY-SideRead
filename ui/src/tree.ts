import '@ui-sdk/web/tree'
import { icon } from './icons.ts'
import { chapterLabel, escapeHTML as html } from './state.ts'
import type { TOCNode } from './state.ts'

// Keep the full subtree of a matching heading and only the path to a matching descendant.
export function filterTOC(nodes: TOCNode[], query: string) {
  const term = query.trim().toLowerCase()
  const branches: string[] = []
  function visit(items: TOCNode[], all: boolean): TOCNode[] {
    const result: TOCNode[] = []
    for (const item of items) {
      const match = all || item.title.toLowerCase().includes(term)
      const children = visit(item.children ?? [], match)
      if (!match && !children.length) continue
      if (children.length) branches.push(item.id)
      result.push(match ? item : { ...item, children })
    }
    return result
  }
  return { items: term ? visit(nodes, false) : nodes, branches, filtering: Boolean(term) }
}

export function renderTree(list: HTMLElement, nodes: TOCNode[], activeBranch: TOCNode[],
  query: string, expanded: Set<string>, activate: (node: TOCNode) => void) {
  const { items, branches, filtering } = filterTOC(nodes, query)
  if (!items.length) {
    list.innerHTML = '<div class="empty-state">没有符合条件的目录项</div>'
    return
  }
  const current = activeBranch.at(-1)
  // The SDK reveals a current item on mount. Respect ancestors collapsed before filtering.
  const revealCurrent = filtering || activeBranch.slice(0, -1).every(node => expanded.has(node.id))
  const byId = new Map<string, TOCNode>()
  function rows(entries: TOCNode[], depth: number): string {
    return entries.map(node => {
      byId.set(node.id, node)
      const children = node.children ?? []
      const id = html(node.id)
      const title = html(node.title)
      return `<ui-tree-item value="${id}" label="${title}">
        <ui-tree-item-label class="toc-item lvl-${Math.min(3, depth + 1)}${current?.id === node.id ? ' is-current' : ''}" style="--toc-depth:${Math.min(5, depth)}">
          ${children.length ? `<ui-tree-item-indicator class="chev-fold" data-fold="${id}">${icon('right', 12)}</ui-tree-item-indicator>` : depth === 0 ? `<span class="chev-fold">${icon('right', 12)}</span>` : ''}
          <span class="toc-label" data-node="${id}" title="${title}"${!revealCurrent && current?.id === node.id ? ' aria-current="location"' : ''}>${title}</span>
          <span class="toc-anchor">${html(node.fragment ? '#' + node.fragment : chapterLabel(node.href))}</span>
        </ui-tree-item-label>
        ${children.length ? `<ui-tree-group>${rows(children, depth + 1)}</ui-tree-group>` : ''}
      </ui-tree-item>`
    }).join('')
  }
  const tree = document.createElement('ui-tree')
  tree.setAttribute('aria-label', '章节目录')
  tree.setAttribute('mode', 'none')
  tree.setAttribute('expand-on-press', 'false')
  tree.innerHTML = rows(items, 0)
  if (current && revealCurrent && byId.has(current.id)) tree.current = current.id
  tree.expanded = filtering ? branches : [...expanded]
  list.replaceChildren(tree)
  // Searching opens paths temporarily. Clearing the query restores the user's branches.
  if (!filtering) tree.addEventListener('expandedchange', event => {
    expanded.clear()
    for (const id of event.detail.value) expanded.add(id)
  })
  tree.addEventListener('action', event => {
    const node = byId.get(event.detail.value)
    if (node) activate(node)
  })
  // In navigation-only mode the SDK activates with Enter but leaves Space unbound.
  tree.addEventListener('keydown', event => {
    if (event.key !== ' ' || event.defaultPrevented || event.isComposing || event.altKey || event.ctrlKey || event.metaKey || event.shiftKey) return
    if (!(event.target instanceof HTMLElement) || !event.target.matches('ui-tree-item')) return
    event.preventDefault()
    if (!event.repeat) event.target.click()
  })
  return tree
}
