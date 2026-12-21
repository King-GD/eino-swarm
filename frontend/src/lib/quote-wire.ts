/** The phone and desktop use the same tagged quote format on the wire. */
export const SELECTED_TEXT_TAG = "selected_text"
export const SELECTED_TEXT_NOTE_TAG = "selected_text_note"
export const USER_REQUEST_TAG = "user_request"
export const SELECTED_TEXT_LABEL = "Selected text"

export interface QuotedItem {
  text: string
  note?: string
}

export type QuoteInput = string | QuotedItem

export interface QuotedPayload {
  quotes: QuotedItem[]
  body: string
}

export function normalizeSelectedText(raw: string): string {
  return raw.replace(/\u00a0/g, " ").replace(/\r\n?/g, "\n").trim()
}

export function normalizeNote(raw?: string): string | undefined {
  if (!raw) return undefined
  const clean = raw.replace(/\r\n?/g, "\n").trim()
  return clean || undefined
}

export function normalizeQuoteItem(entry: QuoteInput): QuotedItem {
  if (typeof entry === "string") return { text: entry }
  const note = normalizeNote(entry.note)
  return note ? { text: entry.text, note } : { text: entry.text }
}

/** Prefixes each highlight as <selected_text>, binds any per-quote prompt as
 *  an immediately following <selected_text_note>, and puts the overall draft
 *  in <user_request>. An empty main box still sends the quotes (and notes). */
export function formatQuotedMessage(quotes: readonly QuoteInput[], draft: string): string {
  const parts = quotes
    .map((entry): QuotedItem | null => {
      const raw = typeof entry === "string" ? entry : entry.text
      const text = normalizeSelectedText(raw)
      if (!text) return null
      const note = typeof entry === "string" ? undefined : normalizeNote(entry.note)
      return note ? { text, note } : { text }
    })
    .filter((item): item is QuotedItem => item !== null)
  const body = draft.trim()
  if (parts.length === 0) return body
  const blocks = parts.map((item) => {
    const quoted = wrapTag(SELECTED_TEXT_TAG, item.text)
    if (!item.note) return quoted
    return `${quoted}\n${wrapTag(SELECTED_TEXT_NOTE_TAG, item.note)}`
  })
  if (body) blocks.push(wrapTag(USER_REQUEST_TAG, body))
  return blocks.join("\n\n")
}

function wrapTag(tag: string, text: string): string {
  const escaped = escapeQuoteTags(text)
  return `<${tag}>\n${escaped}\n</${tag}>`
}

const RESERVED_TAG_RE = /<(\/?)((?: *)?)(selected_text_note|selected_text|user_request)>/g

export function escapeQuoteTags(text: string): string {
  return text.replace(RESERVED_TAG_RE, "<$1 $2$3>")
}

export function quoteWireOffset(text: string, displayedOffset: number): number {
  return escapeQuoteTags(text.slice(0, displayedOffset)).length
}

function unescapeTag(text: string): string {
  return text.replace(/<(\/?) ( *)(selected_text_note|selected_text|user_request)>/g, "<$1$2$3>")
}

export function parseQuotedMessage(text: string): QuotedPayload {
  const raw = text ?? ""
  const trimmed = raw.trim()
  if (!trimmed) return { quotes: [], body: "" }
  if (raw.startsWith(`${SELECTED_TEXT_LABEL}:`)) return parseLegacy(raw)
  const plain: QuotedPayload = { quotes: [], body: raw }
  const quotes: QuotedItem[] = []
  let offset = 0
  while (offset < trimmed.length) {
    const tag = trimmed.startsWith(`<${SELECTED_TEXT_TAG}>`, offset) ? SELECTED_TEXT_TAG : USER_REQUEST_TAG
    if (!trimmed.startsWith(`<${tag}>`, offset)) return plain
    const start = offset + tag.length + 2
    const close = `</${tag}>`
    const end = trimmed.indexOf(close, start)
    if (end < 0) return plain
    const value = unescapeTag(trimmed.slice(start, end).replace(/^\n|\n$/g, ""))
    offset = end + close.length
    if (tag === USER_REQUEST_TAG) {
      return offset === trimmed.length && quotes.length > 0 ? { quotes, body: value } : plain
    }
    const item: QuotedItem = { text: value }
    const noteOpen = `\n<${SELECTED_TEXT_NOTE_TAG}>`
    if (trimmed.startsWith(noteOpen, offset)) {
      const noteStart = offset + noteOpen.length
      const noteClose = `</${SELECTED_TEXT_NOTE_TAG}>`
      const noteEnd = trimmed.indexOf(noteClose, noteStart)
      if (noteEnd < 0) return plain
      const note = normalizeNote(unescapeTag(trimmed.slice(noteStart, noteEnd).replace(/^\n|\n$/g, "")))
      if (note) item.note = note
      offset = noteEnd + noteClose.length
    }
    quotes.push(item)
    if (offset === trimmed.length) return { quotes, body: "" }
    if (!trimmed.startsWith("\n\n", offset)) return plain
    offset += 2
  }
  return plain
}

export function quotedBodyOffset(text: string): number | undefined {
  const trimmed = text.trim()
  if (trimmed.startsWith(SELECTED_TEXT_LABEL + ":")) return undefined
  const open = `<${USER_REQUEST_TAG}>\n`
  const at = trimmed.lastIndexOf(open)
  if (!trimmed || at < 0) return undefined
  const start = at + open.length
  if (trimmed.indexOf(`\n</${USER_REQUEST_TAG}>`, start) < start) return undefined
  return text.length - trimmed.length + start
}

export function displayQuotedText(text: string): string {
  const { quotes, body } = parseQuotedMessage(text)
  if (!quotes.length) return text ?? ""
  const parts = quotes.map((q) => (q.note ? `${q.text}\n${q.note}` : q.text))
  if (body.trim()) parts.push(body)
  return parts.join("\n\n")
}

function parseLegacy(text: string): QuotedPayload {
  const prefix = `${SELECTED_TEXT_LABEL}:`
  const rest = text.startsWith(`${prefix}\n`)
    ? text.slice(prefix.length + 1)
    : text.slice(prefix.length).replace(/^\n/, "")
  const chunks = rest.split(`\n\n${prefix}\n`)
  const quotes: QuotedItem[] = []
  let body = ""
  chunks.forEach((chunk, i) => {
    if (i === chunks.length - 1) {
      const idx = chunk.indexOf("\n\n")
      if (idx >= 0) {
        quotes.push({ text: chunk.slice(0, idx) })
        body = chunk.slice(idx + 2)
        return
      }
    }
    quotes.push({ text: chunk })
  })
  return { quotes, body }
}
