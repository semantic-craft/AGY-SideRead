export function anchorAt(root: HTMLElement, fragment: string) {
  const escaped = CSS.escape(fragment)
  return root.querySelector<HTMLElement>(`[data-anchor="${escaped}"], #sr-a-${escaped}`)
}

const backArrow = /(?<!\S)(?:↩[\uFE0E\uFE0F]?|↑)(?!\S)/gu
const paragraph = 'aside, blockquote, dd, div, dt, figcaption, h1, h2, h3, h4, h5, h6, li, p, pre, section'

export function cleanPreviewText(text: string) {
  const cleaned = text.split(/\n\s*\n/).map(part => part.replace(backArrow, '').replace(/\s+/g, ' ').trim())
    .filter(Boolean).join('\n\n')
  const chars = Array.from(cleaned)
  if (chars.length <= 1400) return cleaned
  const head = chars.slice(0, 1399).join('').trimEnd()
  if (/\s/u.test(chars[1398]) || /\s/u.test(chars[1399])) return head + '…'
  const boundary = head.search(/\s\S*$/u)
  return (boundary >= head.length - 32 ? head.slice(0, boundary).trimEnd() : head) + '…'
}

function readableText(node: Node): string {
  if (node.nodeType === Node.TEXT_NODE) return (node.textContent ?? '').replace(/\s+/g, ' ')
  if (!(node instanceof Element) || node.matches('.note-card, .card-beacon, .fold-bar')) return ''
  if (node.matches('br')) return ' '
  if (node.matches('a') && /^(?:↩[\uFE0E\uFE0F]?|↑)$/u.test(node.textContent.trim())) return ''
  const text = Array.from(node.childNodes, readableText).join('')
  return node.matches(paragraph) ? `\n\n${text}\n\n` : text
}

export function extractPreview(target: HTMLElement) {
  const term = target.closest('dt')
  const note = target.closest('[data-sr-note], aside')
  const heading = target.closest('h1,h2,h3,h4,h5,h6')
  const elements: Element[] = [term ?? note ?? heading ?? target]
  if (term) {
    for (let next = term.nextElementSibling; next?.matches('dd'); next = next.nextElementSibling) elements.push(next)
  } else if (!note && heading) {
    for (let next = heading.nextElementSibling; next?.matches('p') && elements.length < 3; next = next.nextElementSibling) elements.push(next)
  } else if (!note && (target.matches('a,span,sup,sub') || target.textContent.trim().length < 20)) {
    elements[0] = target.closest('[data-block-id], li, p, dd, aside, blockquote') ?? target
  }
  const block = '[data-block-id]'
  const source = target.closest<HTMLElement>(block) ?? elements
    .map(element => element.matches(block) ? element as HTMLElement : element.querySelector<HTMLElement>(block))
    .find(Boolean)
  return { blockId: source?.dataset.blockId, text: cleanPreviewText(elements.map(readableText).join('\n\n')) }
}
