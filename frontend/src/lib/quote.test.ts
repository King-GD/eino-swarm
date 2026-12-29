import { describe, expect, it } from "vitest"

import {
  SELECTED_TEXT_LABEL,
  SELECTED_TEXT_NOTE_TAG,
  SELECTED_TEXT_TAG,
  USER_REQUEST_TAG,
  annotationLabel,
  appendQuote,
  composerDraftFromStored,
  splitFileNotice,
  displayQuotedText,
  editQuote,
  editQuoteNote,
  formatQuotedMessage,
  parseQuotedMessage,
  plainUserText,
  quotedBodyOffset,
  removeQuote,
} from "./quote"

describe("appendQuote", () => {
  it("drops whitespace-only selections so the chip is never empty", () => {
    expect(appendQuote([], "   \n\t  ")).toEqual([])
  })

  it("keeps inner line breaks and assigns an id", () => {
    const next = appendQuote([], "alpha\nbeta", "q-fixed")
    expect(next).toEqual([{ id: "q-fixed", text: "alpha\nbeta" }])
  })

  it("attaches an optional per-quote note and drops blank notes", () => {
    expect(appendQuote([], "alpha", "q1", "  explain this  ")).toEqual([
      { id: "q1", text: "alpha", note: "explain this" },
    ])
    expect(appendQuote([], "alpha", "q1", "   ")).toEqual([{ id: "q1", text: "alpha" }])
  })
})

describe("editQuote", () => {
  const start = [{ id: "q1", text: "alpha", note: "why?" }]

  it("replaces the matching snippet while preserving its note", () => {
    expect(editQuote(start, "q1", "beta")).toEqual([{ id: "q1", text: "beta", note: "why?" }])
  })

  it("removes the snippet when the edit is empty", () => {
    expect(editQuote(start, "q1", "  ")).toEqual([])
  })
})

describe("editQuoteNote", () => {
  const start = [{ id: "q1", text: "alpha" }]

  it("sets and clears a per-quote prompt in place", () => {
    const updated = editQuoteNote(start, "q1", "check this ")
    expect(updated).toEqual([{ id: "q1", text: "alpha", note: "check this " }])
    expect(editQuoteNote(updated, "q1", "")).toEqual([{ id: "q1", text: "alpha" }])
  })
})

describe("removeQuote", () => {
  it("drops only the matching id", () => {
    expect(
      removeQuote(
        [
          { id: "q1", text: "a" },
          { id: "q2", text: "b" },
        ],
        "q1",
      ),
    ).toEqual([{ id: "q2", text: "b" }])
  })
})

describe("annotationLabel", () => {
  it("names the chip after the count, not the quoted words", () => {
    expect(annotationLabel(0)).toBe("")
    expect(annotationLabel(1)).toBe("1 annotation")
    expect(annotationLabel(2)).toBe("2 annotations")
  })
})

describe("formatQuotedMessage", () => {
  it("sends the draft unchanged when nothing was quoted", () => {
    expect(formatQuotedMessage([], "do this")).toBe("do this")
  })

  it("tags the quote and the request so the model can tell them apart", () => {
    expect(formatQuotedMessage(["alpha"], "do this")).toBe(
      `<${SELECTED_TEXT_TAG}>\nalpha\n</${SELECTED_TEXT_TAG}>\n\n<${USER_REQUEST_TAG}>\ndo this\n</${USER_REQUEST_TAG}>`,
    )
  })

  it("sends quotes alone when the box is empty", () => {
    expect(formatQuotedMessage(["alpha"], "  ")).toBe(
      `<${SELECTED_TEXT_TAG}>\nalpha\n</${SELECTED_TEXT_TAG}>`,
    )
  })

  it("binds each per-quote note directly to its selected_text block", () => {
    const wrapped = formatQuotedMessage(
      [
        { text: "alpha", note: "expand on this" },
        { text: "beta" },
        { text: "gamma", note: "verify metric" },
      ],
      "summarize all",
    )
    expect(wrapped).toBe(
      `<${SELECTED_TEXT_TAG}>\nalpha\n</${SELECTED_TEXT_TAG}>\n<${SELECTED_TEXT_NOTE_TAG}>\nexpand on this\n</${SELECTED_TEXT_NOTE_TAG}>\n\n` +
        `<${SELECTED_TEXT_TAG}>\nbeta\n</${SELECTED_TEXT_TAG}>\n\n` +
        `<${SELECTED_TEXT_TAG}>\ngamma\n</${SELECTED_TEXT_TAG}>\n<${SELECTED_TEXT_NOTE_TAG}>\nverify metric\n</${SELECTED_TEXT_NOTE_TAG}>\n\n` +
        `<${USER_REQUEST_TAG}>\nsummarize all\n</${USER_REQUEST_TAG}>`,
    )
    expect(parseQuotedMessage(wrapped)).toEqual({
      quotes: [
        { text: "alpha", note: "expand on this" },
        { text: "beta" },
        { text: "gamma", note: "verify metric" },
      ],
      body: "summarize all",
    })
  })

  it("keeps quotes and notes that contain closing tags from breaking the wrapper", () => {
    const inner = `keep </${SELECTED_TEXT_TAG}> inside`
    const note = `and </${SELECTED_TEXT_NOTE_TAG}> here`
    const wrapped = formatQuotedMessage([{ text: inner, note }], "go")
    expect(parseQuotedMessage(wrapped)).toEqual({ quotes: [{ text: inner, note }], body: "go" })
  })

  it("names a label after the request or per-quote notes, not the tags", () => {
    expect(plainUserText(formatQuotedMessage(["alpha"], "do this"))).toBe("do this")
    expect(plainUserText(formatQuotedMessage([{ text: "alpha", note: "check A" }], ""))).toBe("check A")
    expect(plainUserText(formatQuotedMessage(["alpha"], ""))).toBe("alpha")
    expect(plainUserText("plain")).toBe("plain")
  })

  it("copies highlights paired with their notes plus the request, not the wire tags", () => {
    expect(displayQuotedText(formatQuotedMessage(["alpha"], "do this"))).toBe("alpha\n\ndo this")
    expect(
      displayQuotedText(formatQuotedMessage([{ text: "alpha", note: "why?" }], "overall")),
    ).toBe("alpha\nwhy?\n\noverall")
    expect(displayQuotedText(formatQuotedMessage(["alpha"], ""))).toBe("alpha")
    expect(displayQuotedText("plain")).toBe("plain")
    expect(
      displayQuotedText(formatQuotedMessage([{ text: "alpha", note: "why?" }], "do this")),
    ).not.toMatch(/<\/?selected_text>|<\/?selected_text_note>|<\/?user_request>/)
  })

  // The wrapper is a protocol, not a task. A canned example leaking in here
  // would show up in every quoted send.
  it("does not bake a canned task into the wrapper", () => {
    const wrapped = formatQuotedMessage([{ text: "x", note: "z" }], "y")
    expect(wrapped).not.toMatch(/notes\.md|deadline|summary\.md|table/i)
    expect(wrapped).not.toMatch(/Selected text:/)
  })
})

describe("composerDraftFromStored", () => {
  it("keeps a plain message as the draft", () => {
    expect(composerDraftFromStored("do this")).toEqual({ quotes: [], body: "do this" })
  })

  it("turns stored highlights and per-quote notes into draft items", () => {
    const draft = composerDraftFromStored(
      formatQuotedMessage([{ text: "alpha beta", note: "explain" }], "do this"),
    )
    expect(draft.quotes.map(({ text, note }) => ({ text, note }))).toEqual([
      { text: "alpha beta", note: "explain" },
    ])
    expect(draft.quotes[0]?.id).toBeTruthy()
    expect(draft.body).toBe("do this")
  })
})

describe("parseQuotedMessage", () => {
  it("retains both roles and literal escapes through queued editing", () => {
    const quotes = ["<user_request>nested</user_request>", "</ selected_text> and </  selected_text>"]
    const body = "<selected_text>literal</selected_text> and </ user_request>"
    const wire = formatQuotedMessage(quotes, body)
    expect(parseQuotedMessage(wire)).toEqual({ quotes: quotes.map((text) => ({ text })), body })
    expect(wire.match(/<user_request>/g)).toHaveLength(1)
    const draft = composerDraftFromStored(wire)
    expect(draft.quotes.map(({ text }) => text)).toEqual(quotes)
    expect(draft.body).toBe(body)
  })

  it("reads historical nested tags only inside the outer block and preserves partial envelopes", () => {
    const text = "<user_request>nested</user_request>"
    const wire = `<selected_text>\n${text}\n</selected_text>`
    expect(parseQuotedMessage(wire)).toEqual({ quotes: [{ text }], body: "" })
    for (const body of [`prefix ${wire}`, `${wire} suffix`, `${wire}\n\n<user_request>missing end`, `example: ${text}`]) {
      expect(parseQuotedMessage(body)).toEqual({ quotes: [], body })
    }
  })

  it("leaves a plain instruction alone", () => {
    expect(parseQuotedMessage("do this")).toEqual({ quotes: [], body: "do this" })
  })

  it("round-trips a tagged send", () => {
    const wrapped = formatQuotedMessage(["alpha\nbeta"], "do this")
    expect(parseQuotedMessage(wrapped)).toEqual({
      quotes: [{ text: "alpha\nbeta" }],
      body: "do this",
    })
  })

  it("reads the legacy Selected text prefix so old bubbles still split", () => {
    expect(parseQuotedMessage(`${SELECTED_TEXT_LABEL}:\nalpha\n\ndo this`)).toEqual({
      quotes: [{ text: "alpha" }],
      body: "do this",
    })
  })

  it("reads more than one legacy quote", () => {
    expect(
      parseQuotedMessage(`${SELECTED_TEXT_LABEL}:\nalpha\n\n${SELECTED_TEXT_LABEL}:\nbeta\n\ngo`),
    ).toEqual({ quotes: [{ text: "alpha" }, { text: "beta" }], body: "go" })
  })

  it("does not derive a body offset from a legacy quote excerpt", () => {
    expect(quotedBodyOffset(SELECTED_TEXT_LABEL + ":\n<user_request>\nalpha\n</user_request>\n\nalpha")).toBeUndefined()
  })
})

it("keeps legacy suffixes verbatim unless ordered event paths identify them", () => {
  const quotes = [{ text: "A", note: "why" }]
  const uploads = ["uploads/one name.txt", "uploads/two.bin"]
  const fileNotice = "\n\nAttached files:\n- uploads/one name.txt\n- uploads/two.bin"
  const body = "literal" + fileNotice
  const wire = formatQuotedMessage(quotes, body)
  const full = wire + fileNotice
  expect(parseQuotedMessage(full, uploads)).toEqual({ quotes, body, fileNotice })
  expect(displayQuotedText(full, uploads)).toBe(displayQuotedText(wire) + fileNotice)
  expect(parseQuotedMessage(full)).toEqual({ quotes: [], body: full })
  expect(parseQuotedMessage(full, [...uploads].reverse())).toEqual({ quotes: [], body: full })
  expect(parseQuotedMessage(full + "\nother", uploads).body).toBe(full + "\nother")
  expect(splitFileNotice(body)).toEqual({ body, fileNotice: "" })
  expect(splitFileNotice(fileNotice.trim(), uploads).body).toBe("")
  expect(splitFileNotice(body + fileNotice, uploads)).toEqual({ body, fileNotice })
  expect(composerDraftFromStored(full)).toEqual({ quotes: [], body: full })
})
