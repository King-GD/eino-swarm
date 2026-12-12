import { normalizeSelectedText, parseQuotedMessage } from "./quote-wire"

export { SELECTED_TEXT_LABEL, SELECTED_TEXT_TAG, USER_REQUEST_TAG, displayQuotedText, formatQuotedMessage, parseQuotedMessage, type QuotedPayload } from "./quote-wire"

/** One snippet the user pulled out of the transcript to send with the next
 *  message. The composer shows a count chip at rest (hover to read / edit /
 *  drop), not as textarea text, so the question stays editable on its own. */
export interface Quote {
  id: string
  text: string
}

export function annotationLabel(count: number): string {
  if (count <= 0) return ""
  return count === 1 ? "1 annotation" : `${count} annotations`
}

export function appendQuote(quotes: Quote[], text: string, id?: string): Quote[] {
  const normalized = normalizeSelectedText(text)
  if (!normalized) return quotes
  return [...quotes, { id: id ?? quoteId(quotes.length), text: normalized }]
}

/** A queued follow-up or unread steer, split the way the composer edits it.
 *  Chips hold the highlights; the box holds the request. Sending tags them
 *  again, so the wire format does not leak into the draft. */
export function composerDraftFromStored(text: string): { quotes: Quote[]; body: string } {
  const parsed = parseQuotedMessage(text ?? "")
  return {
    quotes: parsed.quotes.reduce<Quote[]>((acc, snippet) => appendQuote(acc, snippet), []),
    body: parsed.body,
  }
}

export function editQuote(quotes: Quote[], id: string, text: string): Quote[] {
  const normalized = normalizeSelectedText(text)
  if (!normalized) return quotes.filter((q) => q.id !== id)
  return quotes.map((q) => (q.id === id ? { ...q, text: normalized } : q))
}

export function removeQuote(quotes: Quote[], id: string): Quote[] {
  return quotes.filter((q) => q.id !== id)
}

/** What a label or jump tick should show: the human's request, not the
 *  wire tags. Quote-only sends fall back to the highlight. */
export function plainUserText(text: string): string {
  const parsed = parseQuotedMessage(text)
  if (parsed.quotes.length === 0) return text ?? ""
  if (parsed.body.trim()) return parsed.body
  return parsed.quotes.join(" ")
}

function quoteId(n: number): string {
  return `q${n}-${Date.now().toString(36)}`
}
