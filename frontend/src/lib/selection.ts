import { readSelectionContext, type SelectionContext } from "./selection-context"
import { readGraphTextSource, type GraphCorrectionSourceDraft } from "./graph/corrections"

/** Transcript (and sub-agent) scrollers that may be quoted into the composer.
 *  A selection that is not fully inside one of these is just a selection. */
export const QUOTE_SOURCE_ATTR = "data-quote-source"

/** Selecting transcript text fires this so live-edge follow unpins. Otherwise
 *  the next token yanks the scroller and Add to chat is gone before the click. */
export const QUOTE_SELECTION_EVENT = "zwai:quote-selection"

export interface PageSelection {
  text: string
  rect: SelectionRect
  /** Terminal quotes include provenance that is outside the selection. */
  translationText?: string
  context?: SelectionContext
  graphSource?: GraphCorrectionSourceDraft & { threadId: string }
}

export interface SelectedMessageRef {
  turn_id: string
  seq: number
}

export interface SelectionRect {
  top: number
  left: number
  width: number
  height: number
  bottom: number
}

/** Strip the junk a browser selection picks up (nbsp, CR) without flattening
 *  the line breaks the user actually highlighted. */
export function normalizeSelectedText(raw: string): string {
  return raw
    .replace(/\u00a0/g, " ")
    .replace(/\r\n/g, "\n")
    .replace(/\r/g, "\n")
    .trim()
}

export function quoteSourceOf(range: Range, doc: Document = document): Element | null {
  const nodes = doc.querySelectorAll(`[${QUOTE_SOURCE_ATTR}]`)
  for (const root of Array.from(nodes)) {
    if (root.contains(range.startContainer) && root.contains(range.endContainer)) {
      return root
    }
  }
  return null
}

/** Read a quote-worthy selection. Empty, collapsed, or spanning outside a
 *  quote source (composer, sidebar, the Add to chat pill itself) is nothing. */
export function readTextSelection(doc: Document = document): PageSelection | null {
  const sel = doc.defaultView?.getSelection()
  if (!sel || sel.isCollapsed || sel.rangeCount === 0) return null
  const range = sel.getRangeAt(0)
  if (!quoteSourceOf(range, doc)) return null
  const rawText = sel.toString()
  const text = normalizeSelectedText(rawText)
  if (!text) return null
  // jsdom's Range has no layout, so tests (and a headless tab) still get the
  // text; the pill just sits at 0,0 instead of covering the highlight.
  const rect =
    typeof range.getBoundingClientRect === "function"
      ? range.getBoundingClientRect()
      : { top: 0, left: 0, width: 0, height: 0, bottom: 0 }
  return {
    text,
    context: readSelectionContext(range),
    graphSource: readGraphTextSource(range, rawText),
    rect: {
      top: rect.top,
      left: rect.left,
      width: rect.width,
      height: rect.height,
      bottom: rect.bottom,
    },
  }
}

/** The Add to chat pill is a snapshot. A live quote-source range replaces it;
 *  an empty range only dismisses when the user settled (mouseup / key). Token
 *  replacements and auto-follow scroll both look like "the selection vanished"
 *  and used to flash the pill then hide it mid-stream. A click that never
 *  paints a new range is not this signal: Chromium collapses that click after
 *  mouseup, so the menu dismisses the unchanged click itself. */
export function nextMenuSelection(
  current: PageSelection | null,
  live: PageSelection | null,
  clearIfEmpty: boolean,
): PageSelection | null {
  if (live) return live
  if (clearIfEmpty) return null
  return current
}

/** Sit the Add to chat pill on the selection, above when there is room so it
 *  does not cover the words the user just highlighted. */
export function menuPosition(
  rect: SelectionRect,
  viewport: { width: number; height: number },
  menuWidth = 0,
  menuHeight = 40,
): { top: number; left: number; place: "above" | "below" } {
  const gap = 8
  const center = rect.left + rect.width / 2
  const above = rect.top - gap
  const below = viewport.height - rect.bottom - gap
  const place = above >= menuHeight + gap || above >= below ? "above" : "below"
  const offset = place === "above" ? menuHeight : 0
  const anchor = place === "above" ? above : rect.bottom + gap
  const top = Math.max(gap, Math.min(anchor - offset, viewport.height - gap - menuHeight)) + offset
  const edge = Math.min(gap + menuWidth / 2, viewport.width / 2)
  const left =
    viewport.width > 0
      ? Math.min(Math.max(center, edge), viewport.width - edge)
      : Math.max(center, gap)
  return { top, left, place }
}

/** A pointer drag across the page looks like click-and-drag to the browser,
 *  so it paints a selection through whatever text the cursor crosses. Hold
 *  selection off until the gesture ends. */
export function holdSelection(doc: Document = document): () => void {
  const selection = doc.defaultView?.getSelection()
  selection?.removeAllRanges()
  const body = doc.body
  const prevUser = body.style.userSelect
  const prevWebkit = body.style.webkitUserSelect
  body.style.userSelect = "none"
  body.style.webkitUserSelect = "none"
  const block = (event: Event) => event.preventDefault()
  doc.addEventListener("selectstart", block)
  return () => {
    body.style.userSelect = prevUser
    body.style.webkitUserSelect = prevWebkit
    doc.removeEventListener("selectstart", block)
    selection?.removeAllRanges()
  }
}
