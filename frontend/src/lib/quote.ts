import { normalizeNote, normalizeSelectedText, parseQuotedMessage } from "./quote-wire"

export {
  SELECTED_TEXT_LABEL,
  SELECTED_TEXT_NOTE_TAG,
  SELECTED_TEXT_TAG,
  USER_REQUEST_TAG,
  displayQuotedText,
  formatQuotedMessage,
  normalizeNote,
  normalizeQuoteItem,
  normalizeSelectedText,
  parseQuotedMessage,
  quotedBodyOffset,
  type QuoteInput,
  type QuotedItem,
  type QuotedPayload,
} from "./quote-wire"

/** One snippet the user pulled out of the transcript to send with the next
 *  message, optionally paired with a per-quote prompt (`note`). */
export interface Quote {
  id: string
  text: string
  note?: string
}

export function annotationLabel(count: number): string {
  if (count <= 0) return ""
  return count === 1 ? "1 annotation" : `${count} annotations`
}

export function appendQuote(
  quotes: Quote[],
  text: string,
  id?: string,
  note?: string,
): Quote[] {
  const normalized = normalizeSelectedText(text)
  if (!normalized) return quotes
  const cleanNote = normalizeNote(note)
  const item: Quote = { id: id ?? quoteId(quotes.length), text: normalized }
  if (cleanNote) item.note = cleanNote
  return [...quotes, item]
}

/** A queued follow-up or unread steer, split the way the composer edits it.
 *  Cards hold the highlights and per-quote notes; the box holds the overall
 *  request. Sending tags them again, so the wire format does not leak into the draft. */
export function composerDraftFromStored(text: string): { quotes: Quote[]; body: string } {
  const parsed = parseQuotedMessage(text ?? "")
  return {
    quotes: parsed.quotes.reduce<Quote[]>(
      (acc, snippet) => appendQuote(acc, snippet.text, undefined, snippet.note),
      [],
    ),
    body: parsed.body,
  }
}

export function editQuote(quotes: Quote[], id: string, text: string): Quote[] {
  const normalized = normalizeSelectedText(text)
  if (!normalized) return quotes.filter((q) => q.id !== id)
  return quotes.map((q) => (q.id === id ? { ...q, text: normalized } : q))
}

export function editQuoteNote(quotes: Quote[], id: string, note: string): Quote[] {
  return quotes.map((q) => {
    if (q.id !== id) return q
    if (!note) {
      const { note: _dropped, ...rest } = q
      return rest
    }
    return { ...q, note }
  })
}

export function removeQuote(quotes: Quote[], id: string): Quote[] {
  return quotes.filter((q) => q.id !== id)
}

/** What a label or jump tick should show: the human's request, not the
 *  wire tags. Falls back to per-quote prompts before raw highlights. */
export function plainUserText(text: string): string {
  const parsed = parseQuotedMessage(text)
  if (parsed.quotes.length === 0) return text ?? ""
  if (parsed.body.trim()) return parsed.body
  const notes = parsed.quotes.map((q) => q.note?.trim()).filter(Boolean)
  if (notes.length > 0) return notes.join(" ")
  return parsed.quotes.map((q) => q.text).join(" ")
}

function quoteId(n: number): string {
  return `q${n}-${Date.now().toString(36)}`
}
