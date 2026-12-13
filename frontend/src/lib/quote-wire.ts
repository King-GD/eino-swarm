/** The phone and desktop use the same tagged quote format on the wire. */
export const SELECTED_TEXT_TAG = "selected_text"
export const USER_REQUEST_TAG = "user_request"
export const SELECTED_TEXT_LABEL = "Selected text"

export interface QuotedPayload {
  quotes: string[]
  body: string
}

export function normalizeSelectedText(raw: string): string {
  return raw.replace(/\u00a0/g, " ").replace(/\r\n?/g, "\n").trim()
}

export function formatQuotedMessage(quotes: readonly string[], draft: string): string {
  const selected = quotes.map(normalizeSelectedText).filter(Boolean)
  const body = draft.trim()
  if (selected.length === 0) return body
  const blocks = selected.map((text) => wrapTag(SELECTED_TEXT_TAG, text))
  if (body) blocks.push(wrapTag(USER_REQUEST_TAG, body))
  return blocks.join("\n\n")
}

function wrapTag(tag: string, text: string): string {
  const escaped = text.replace(/<(\/?)( *)(selected_text|user_request)>/g, "<$1 $2$3>")
  return `<${tag}>\n${escaped}\n</${tag}>`
}

export function parseQuotedMessage(text: string): QuotedPayload {
  const raw = text ?? ""
  const trimmed = raw.trim()
  if (!trimmed) return { quotes: [], body: "" }
  if (raw.startsWith(`${SELECTED_TEXT_LABEL}:`)) return parseLegacy(raw)
  const plain = { quotes: [], body: raw }
  const quotes: string[] = []
  let offset = 0
  while (offset < trimmed.length) {
    const tag = trimmed.startsWith(`<${SELECTED_TEXT_TAG}>`, offset) ? SELECTED_TEXT_TAG : USER_REQUEST_TAG
    if (!trimmed.startsWith(`<${tag}>`, offset)) return plain
    const start = offset + tag.length + 2
    const close = `</${tag}>`
    const end = trimmed.indexOf(close, start)
    if (end < 0) return plain
    const value = trimmed.slice(start, end).replace(/^\n|\n$/g, "").replace(/<(\/?) ( *)(selected_text|user_request)>/g, "<$1$2$3>")
    offset = end + close.length
    if (tag === USER_REQUEST_TAG) return offset === trimmed.length ? { quotes, body: value } : plain
    quotes.push(value)
    if (offset === trimmed.length) return { quotes, body: "" }
    if (!trimmed.startsWith("\n\n", offset)) return plain
    offset += 2
  }
  return plain
}

export function displayQuotedText(text: string): string {
  const { quotes, body } = parseQuotedMessage(text)
  return quotes.length ? [...quotes, body].filter(Boolean).join("\n\n") : text
}

function parseLegacy(text: string): QuotedPayload {
  const prefix = `${SELECTED_TEXT_LABEL}:`
  const rest = text.startsWith(`${prefix}\n`)
    ? text.slice(prefix.length + 1)
    : text.slice(prefix.length).replace(/^\n/, "")
  const chunks = rest.split(`\n\n${prefix}\n`)
  const quotes: string[] = []
  let body = ""
  chunks.forEach((chunk, i) => {
    if (i === chunks.length - 1) {
      const idx = chunk.indexOf("\n\n")
      if (idx >= 0) {
        quotes.push(chunk.slice(0, idx))
        body = chunk.slice(idx + 2)
        return
      }
    }
    quotes.push(chunk)
  })
  return { quotes, body }
}
