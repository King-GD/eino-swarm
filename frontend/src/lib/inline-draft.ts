import { appendQuote, type Quote } from "./quote"

export type InlineDraft = { text: string; quotes: Quote[] }

// Each atom occupies one caret position. Its following text belongs to it.
export function insertAtom(draft: InlineDraft, text: string, offset: number): InlineDraft {
  const quotes = appendQuote(draft.quotes, text)
  if (quotes === draft.quotes) return draft
  const atom = quotes.pop()!
  let lead = draft.text
  let index = 0
  let segment = lead
  while (offset > segment.length && index < quotes.length) {
    offset -= segment.length + 1
    segment = quotes[index++].note ?? ""
  }
  const before = segment.slice(0, offset)
  if (index) quotes[index - 1] = { ...quotes[index - 1], note: before }
  else lead = before
  quotes.splice(index, 0, { ...atom, note: segment.slice(offset) })
  return { text: lead, quotes }
}

export function removeAtom(draft: InlineDraft, index: number): InlineDraft {
  const quotes = draft.quotes.slice()
  const note = quotes.splice(index, 1)[0].note ?? ""
  let text = draft.text
  if (!index) text += note
  else if (note.trim()) {
    if (text && !text.endsWith("\n") && !note.startsWith("\n")) text += "\n"
    text += note
  } else if (note) {
    const previous = quotes[index - 1]
    quotes[index - 1] = { ...previous, note: (previous.note ?? "") + note }
  }
  return { text, quotes }
}

export function atomOffset(draft: InlineDraft, index: number) {
  return draft.quotes.slice(0, index).reduce((n, q) => n + 1 + (q.note?.length ?? 0), draft.text.length)
}

// A range that crosses quotes consumes all intervening notes. Only the suffix
// after the last selected atom can survive without its original owner.
export function replaceQuoteRange(draft: InlineDraft, start: number, end: number, replacement: string) {
  let offset = draft.text.length
  let first = -1
  let last = -1
  let suffix = ""
  for (const [i, quote] of draft.quotes.entries()) {
    if (offset >= end) break
    const note = quote.note ?? ""
    if (offset >= start) {
      if (first < 0) first = i
      last = i
      suffix = note.slice(end - offset - 1)
    }
    offset += 1 + note.length
  }
  if (first < 0) return
  const quotes = draft.quotes.slice()
  let text = draft.text
  if (first === 0) text = text.slice(0, start)
  else {
    const prev = quotes[first - 1]
    const keep = start - atomOffset(draft, first - 1) - 1
    quotes[first - 1] = { ...prev, note: prev.note?.slice(0, keep) }
  }
  const note = replacement + suffix
  quotes.splice(first, last - first + 1, { ...quotes[last], note })
  const next = removeAtom({ text, quotes }, first)
  const caret = replacement && (!first || note.trim())
    ? next.text.length - suffix.length
    : first ? atomOffset(next, first) : text.length
  return { draft: next, caret }
}
