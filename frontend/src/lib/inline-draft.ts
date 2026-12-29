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
