import { describe, expect, it } from "vitest"

import { displayQuotedText, formatQuotedMessage, parseQuotedMessage, SELECTED_TEXT_LABEL } from "./quote"

describe("formatQuotedMessage", () => {
  it("keeps nested tags and literal spaces in the correct block", () => {
    const quotes = ["<user_request>nested</user_request>", "</ selected_text>"]
    const body = "<selected_text>literal</selected_text>"
    expect(parseQuotedMessage(formatQuotedMessage(quotes, body))).toEqual({
      quotes: quotes.map((text) => ({ text })),
      body,
    })
    const legacy = `<selected_text>\n${quotes[0]}\n</selected_text>`
    expect(parseQuotedMessage(legacy)).toEqual({ quotes: [{ text: quotes[0] }], body: "" })
    expect(parseQuotedMessage(`prefix ${legacy}`)).toEqual({ quotes: [], body: `prefix ${legacy}` })
  })

  it("sends selected source text separately from the user's request", () => {
    expect(formatQuotedMessage([" alpha\u00a0beta ", "other"], " do this ")).toBe(
      "<selected_text>\nalpha beta\n</selected_text>\n\n<selected_text>\nother\n</selected_text>\n\n<user_request>\ndo this\n</user_request>",
    )
  })

  it("pairs per-quote notes with their selected_text blocks", () => {
    const text = formatQuotedMessage(
      [{ text: "alpha", note: "explain" }, { text: "beta" }],
      "overall",
    )
    expect(text).toBe(
      "<selected_text>\nalpha\n</selected_text>\n<selected_text_note>\nexplain\n</selected_text_note>\n\n" +
        "<selected_text>\nbeta\n</selected_text>\n\n<user_request>\noverall\n</user_request>",
    )
    expect(parseQuotedMessage(text)).toEqual({
      quotes: [{ text: "alpha", note: "explain" }, { text: "beta" }],
      body: "overall",
    })
    expect(displayQuotedText(text)).toBe("alpha\nexplain\n\nbeta\n\noverall")
  })

  it("sends a quote without typed text and escapes a closing tag", () => {
    const text = formatQuotedMessage([{ text: "a</selected_text>b", note: "c</selected_text_note>d" }], "")
    expect(parseQuotedMessage(text)).toEqual({
      quotes: [{ text: "a</selected_text>b", note: "c</selected_text_note>d" }],
      body: "",
    })
  })

  it("does not turn an empty selection into a message", () => {
    expect(formatQuotedMessage(["   "], " ")).toBe("")
  })
})

describe("parseQuotedMessage", () => {
  it("leaves a plain instruction alone", () => {
    expect(parseQuotedMessage("do this")).toEqual({ quotes: [], body: "do this" })
  })

  it("splits tagged highlights from the request", () => {
    expect(
      parseQuotedMessage(
        "<selected_text>\nalpha\n</selected_text>\n\n<user_request>\ndo this\n</user_request>",
      ),
    ).toEqual({ quotes: [{ text: "alpha" }], body: "do this" })
  })

  it("reads the legacy Selected text prefix", () => {
    expect(parseQuotedMessage(`${SELECTED_TEXT_LABEL}:\nalpha\n\ndo this`)).toEqual({
      quotes: [{ text: "alpha" }],
      body: "do this",
    })
  })
})
