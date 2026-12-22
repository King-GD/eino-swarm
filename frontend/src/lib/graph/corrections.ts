import type { GraphLink, GraphSubject } from "./types"
import { escapeQuoteTags, quoteWireOffset } from "../quote-wire"

export type GraphCorrectionAction = "add" | "edit" | "replace" | "withdraw"

export interface GraphCorrectionSource {
  turn_id: string
  seq: number
  quote: string
  start_byte?: number
  end_byte?: number
  event_sha256?: string
}

export interface GraphCorrectionEndpoint {
  id?: string
  kind?: string
  attrs?: Record<string, unknown>
}

export interface GraphCorrectionRequest {
  request_id: string
  action: GraphCorrectionAction | "undo"
  data_generation?: number
  link_id?: string
  link_version?: number
  from?: GraphCorrectionEndpoint
  to?: GraphCorrectionEndpoint
  rel?: string
  detail?: string
  source?: GraphCorrectionSource
  reason?: string
  undo_revision?: number
}

export interface GraphCorrectionResult {
  revision: number
  link_id?: string
  link_version?: number
  replayed?: boolean
}

export interface GraphCorrectionSourceDraft {
  turnId: string
  seq: number
  quote: string
  rawText: string
  offsets?: { start: number; end: number }
}

export interface GraphCorrectionDraft {
  action: GraphCorrectionAction
  link?: GraphLink
  source?: GraphCorrectionSourceDraft
}

interface BoundMessage extends Omit<GraphCorrectionSourceDraft, "quote" | "offsets"> {
  threadId: string
  displayText?: string
  displayStart?: number
}

const messageSources = new WeakMap<Element, BoundMessage>()

/** Only rendered, durable transcript bodies opt into graph selection. */
export function bindGraphTextSource(node: Element | null, source: BoundMessage | undefined) {
  if (!node) return
  if (source?.threadId && source.turnId && Number.isSafeInteger(source.seq) && source.seq > 0 && source.rawText) {
    messageSources.set(node, source)
  } else {
    messageSources.delete(node)
  }
}

export function readGraphTextSource(range: Range, quote: string): (GraphCorrectionSourceDraft & { threadId: string }) | undefined {
  const bound = (node: Node) => {
    for (let element = node.nodeType === Node.ELEMENT_NODE ? node as Element : node.parentElement;
      element; element = element.parentElement) {
      const source = messageSources.get(element)
      if (source) return { element, source }
    }
    return undefined
  }
  const start = bound(range.startContainer)
  const end = bound(range.endContainer)
  if (!start || start.element !== end?.element || !quote.trim()) return undefined
  const { displayText, displayStart, ...source } = start.source
  const draft = { ...source, quote }
  if (displayText !== undefined) {
    if (displayStart === undefined || start.element.textContent !== displayText) return undefined
    const encodedDisplay = escapeQuoteTags(displayText)
    if (source.rawText.slice(displayStart, displayStart + encodedDisplay.length) !== encodedDisplay) return undefined
    const prefix = range.cloneRange()
    prefix.selectNodeContents(start.element)
    prefix.setEnd(range.startContainer, range.startOffset)
    const offset = prefix.toString().length
    const rawStart = displayStart + quoteWireOffset(displayText, offset)
    const rawEnd = displayStart + quoteWireOffset(displayText, offset + quote.length)
    const rawQuote = escapeQuoteTags(quote)
    if (displayText.slice(offset, offset + quote.length) === quote && source.rawText.slice(rawStart, rawEnd) === rawQuote) {
      return { ...draft, quote: rawQuote, offsets: { start: rawStart, end: rawEnd } }
    }
    return undefined
  }
  if (start.element.textContent !== draft.rawText) return draft

  // Plain transcript bodies retain the exact saved text. Their DOM range
  // identifies which occurrence was selected, even if the words repeat.
  const prefix = range.cloneRange()
  prefix.selectNodeContents(start.element)
  prefix.setEnd(range.startContainer, range.startOffset)
  const offset = prefix.toString().length
  if (draft.rawText.slice(offset, offset + quote.length) !== quote) return draft
  return { ...draft, offsets: { start: offset, end: offset + quote.length } }
}

export function graphSourceRange(source: GraphCorrectionSourceDraft, start: number, end: number): GraphCorrectionSource | undefined {
  const { turnId, seq, rawText } = source
  if (start < 0 || end <= start || end > rawText.length) return undefined
  const quote = rawText.slice(start, end)
  if (!quote.trim()) return undefined
  // DOM offsets count UTF-16 code units, but the store requires exact UTF-8 bytes.
  const encoder = new TextEncoder()
  if (new TextDecoder().decode(encoder.encode(quote)) !== quote) return undefined
  return { turn_id: turnId, seq, quote, start_byte: encoder.encode(rawText.slice(0, start)).length,
    end_byte: encoder.encode(rawText.slice(0, end)).length }
}

export function resolveGraphSource(source: GraphCorrectionSourceDraft): GraphCorrectionSource | undefined {
  if (source.offsets && source.rawText.slice(source.offsets.start, source.offsets.end) === source.quote) {
    return graphSourceRange(source, source.offsets.start, source.offsets.end)
  }
  const start = source.rawText.indexOf(source.quote)
  if (start < 0 || source.rawText.indexOf(source.quote, start + 1) >= 0) return undefined
  return graphSourceRange(source, start, start + source.quote.length)
}

/** A textarea displays CRLF as one newline. Convert its offsets to the raw message. */
export function graphTextareaSource(source: GraphCorrectionSourceDraft, start: number, end: number) {
  const rawOffset = (offset: number) => {
    let raw = 0
    for (let displayed = 0; displayed < offset && raw < source.rawText.length; displayed++) {
      raw += source.rawText.slice(raw, raw + 2) === "\r\n" ? 2 : 1
    }
    return raw
  }
  return graphSourceRange(source, rawOffset(start), rawOffset(end))
}

export async function graphSourceDigest(text: string): Promise<string | undefined> {
  if (!crypto.subtle) return undefined
  const digest = await crypto.subtle.digest("SHA-256", new TextEncoder().encode(text))
  return Array.from(new Uint8Array(digest), (byte) => byte.toString(16).padStart(2, "0")).join("")
}

export function isStoredGraphSubject(subject: GraphSubject) {
  return subject.version > 0 && subject.kind !== "scope" && subject.status !== "retracted" && !subject.id.startsWith("preview-")
}

export function isCorrectableGraphLink(link: GraphLink, subjects: ReadonlySet<string>): boolean {
  return !!link.version && link.version > 0 && link.status !== "superseded" && link.rel !== "recorded_with" &&
    !link.correction_unavailable && !link.id.startsWith("preview-") && subjects.has(link.from) && subjects.has(link.to)
}
