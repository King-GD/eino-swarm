import { normalizeNote, normalizeSelectedText, parseQuotedMessage as parseWire, displayQuotedText as displayWire, type QuotedPayload } from "./quote-wire"

export {
  SELECTED_TEXT_LABEL,
  SELECTED_TEXT_NOTE_TAG,
  SELECTED_TEXT_TAG,
  USER_REQUEST_TAG,
  formatQuotedMessage,
  normalizeNote,
  normalizeQuoteItem,
  normalizeSelectedText,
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
 *  The upload paths are already in the workspace, not new local file bytes. */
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
export function plainUserText(text: string, uploads?: string[]): string {
  const parsed = parseQuotedMessage(text, uploads)
  if (parsed.quotes.length === 0) return text ?? ""
  if (parsed.body.trim()) return parsed.body
  const notes = parsed.quotes.map((q) => q.note?.trim()).filter(Boolean)
  if (notes.length > 0) return notes.join(" ")
  return parsed.quotes.map((q) => q.text).join(" ")
}

function quoteId(n: number): string {
  return `q${n}-${Date.now().toString(36)}`
}

// Only a server-recorded association can identify an engine suffix.
export function uploadNotice(paths?: string[]) {
  return paths?.length ? "Attached files:\n- " + paths.join("\n- ") : ""
}

export function splitFileNotice(text: string, uploads?: string[]) {
  const notice = uploadNotice(uploads)
  const suffix = text === notice ? notice : "\n\n" + notice
  if (notice && text.endsWith(suffix)) return { body: text.slice(0, -suffix.length), fileNotice: suffix }
  return { body: text, fileNotice: "" }
}

export function parseQuotedMessage(text: string, uploads?: string[]): QuotedPayload & { fileNotice?: string } {
  const { body, fileNotice } = splitFileNotice(text, uploads)
  return fileNotice ? { ...parseWire(body), fileNotice } : parseWire(body)
}

export function displayQuotedText(text: string, uploads?: string[]) {
  const { body, fileNotice } = splitFileNotice(text, uploads)
  return displayWire(body) + fileNotice
}
