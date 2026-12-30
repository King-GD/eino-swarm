import { describe, it, expect } from "vitest"
import { atomOffset, insertAtom, removeAtom, replaceQuoteRange } from "./inline-draft"
import { formatQuotedMessage, parseQuotedMessage } from "./quote-wire"

const draft = { text: "总要求", quotes: [
  {id: "1", text: "A", note: "12312"},
  {id: "2", text: "B", note: "另一问"},
  {id: "3", text: "C", note: "第三问"},
] }

describe("inline quotation boundaries", () => {
  it.each([
    [0, "总要求12312", ["另一问", "第三问"]],
    [1, "总要求\n另一问", ["12312", "第三问"]],
    [2, "总要求\n第三问", ["12312", "另一问"]],
  ] as const)("preserves remaining questions after deleting %i", (index, text, notes) => {
    const next = removeAtom(draft, index)
    expect(next.text).toBe(text)
    expect(next.quotes.map(q => q.note)).toEqual(notes)
    expect(parseQuotedMessage(formatQuotedMessage(next.quotes, next.text))).toEqual({
      body: text, quotes: next.quotes.map(q => ({text: q.text, note: q.note})),
    })
  })
  it.each([
    [8, 11, "X", "总要求\nX一问", ["1231", "第三问"]],
    [8, 13, "", "总要求", ["1231", "第三问"]],
    [8, 15, "", "总要求\n三问", ["1231"]],
    [1, 11, "X", "总X一问", ["第三问"]],
    [0, 17, "X", "X", []],
  ] as const)("replaces [%i,%i) without reassigning questions", (from, to, value, text, notes) => {
    const edit = replaceQuoteRange(draft, from, to, value)!
    expect(edit.draft.text).toBe(text)
    expect(edit.draft.quotes.map(q => q.note)).toEqual(notes)
    if (value) expect(edit.caret).toBe(text.indexOf(value) + 1)
  })
  it("leaves a range ending before the next atom to the editor", () => {
    expect(replaceQuoteRange(draft, 4, 9, "X")).toBeUndefined()
  })
  it("splits at the caret, keeping adjacent quotes and draft whitespace", () => {
    const next = insertAtom(draft, "D", atomOffset(draft, 1))
    expect(next.quotes.map(q => q.note)).toEqual(["12312", "", "另一问", "第三问"])
    next.quotes[1].note = " \n"
    const restored = removeAtom(next, 1)
    expect(restored.quotes[0].note).toBe("12312 \n")
    expect(restored.text).toBe(draft.text)
  })
})
