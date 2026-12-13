export interface SelectionContext {
  before: string
  after: string
}

const sideLimit = 240
const blocks = "p,div,li,pre,blockquote,h1,h2,h3,h4,h5,h6,td,th,[data-quote-text],[data-quote-source]"
const inline = "a,span,strong,em,b,i,u,s,del,mark,code,kbd,small,sub,sup,abbr"
const excluded = 'pre,.line-clamp-3,.truncate,.hidden,.invisible,[hidden],[aria-hidden="true"],[data-find-ignore],.sr-only,button,[role="button"],textarea,select'

function paragraph(node: Node) {
  const element = node instanceof Element ? node : node.parentElement
  return element?.closest(excluded) ? null : element?.closest(blocks)
}

/** Walk outwards from a range endpoint. Stop at a control or another block.
 * Avoid copying the whole transcript or a long code block on selectionchange. */
function nearby(root: Element, node: Node, offset: number, before: boolean): string {
  // A Unicode code point takes at most two UTF-16 code units.
  const units = sideLimit * 2
  let text = ""
  if (node instanceof Text) {
    text = before ? node.data.slice(Math.max(0, offset - units), offset) : node.data.slice(offset, offset + units)
  }

  function nextSibling(current: Node): Node | null {
    while (current !== root && current.parentNode) {
      const sibling = before ? current.previousSibling : current.nextSibling
      if (sibling) return sibling
      current = current.parentNode
    }
    return null
  }

  let next: Node | null = node.childNodes[before ? offset - 1 : offset] ?? nextSibling(node)
  while (next && text.length < units) {
    if (next instanceof Text) {
      text = before ? next.data.slice(-units) + text : text + next.data.slice(0, units)
    } else if (next instanceof Element) {
      if (!next.matches(inline) || next.matches(excluded) || next.matches(blocks)) break
      if (next instanceof HTMLElement && (next.style.display === "none" || next.style.visibility === "hidden")) break
      const child: ChildNode | null = before ? next.lastChild : next.firstChild
      if (child) {
        next = child
        continue
      }
    }
    next = nextSibling(next)
  }
  // Plain messages can render multiple paragraphs in one pre-wrapped node.
  const paragraphs = text.replace(/\u00a0/g, " ").replace(/\r\n?/g, "\n").split(/\n[ \t]*\n/)
  const chars = Array.from(before ? paragraphs[paragraphs.length - 1] : paragraphs[0])
  return (before ? chars.slice(-sideLimit) : chars.slice(0, sideLimit)).join("")
}

/** The Range identifies one occurrence even when several words are identical. */
export function readSelectionContext(range: Range): SelectionContext | undefined {
  const root = paragraph(range.startContainer)
  if (!root || root !== paragraph(range.endContainer)) return
  const before = nearby(root, range.startContainer, range.startOffset, true)
  const after = nearby(root, range.endContainer, range.endOffset, false)
  if (before.trim() || after.trim()) return { before, after }
}
