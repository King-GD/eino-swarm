import { describe, expect, it } from "vitest"

import { bindGraphTextSource, graphTextareaSource, readGraphTextSource, resolveGraphSource } from "./corrections"
import { escapeQuoteTags } from "../quote-wire"

const turnId = "turn-review"
const first = { threadId: "task-review", turnId, seq: 7 }
const quoted = "书柜🗃️"

function body(rawText: string) {
  const el = document.createElement("div")
  el.textContent = rawText
  bindGraphTextSource(el, { ...first, rawText })
  return el
}

describe("work-record quote selection", () => {
  it("uses the selected duplicate's exact saved UTF-8 offsets rather than matching the first", () => {
    const prefix = `${quoted}，再核对：`
    const rawText = prefix + quoted
    const message = body(rawText)
    const range = document.createRange()
    range.setStart(message.firstChild!, prefix.length)
    range.setEnd(message.firstChild!, rawText.length)
    const source = readGraphTextSource(range, quoted)
    expect(source).toMatchObject({ offsets: { start: prefix.length, end: rawText.length }, quote: quoted })
    expect(resolveGraphSource(source!)).toMatchObject({
      seq: 7, turn_id: turnId, quote: quoted,
      start_byte: new TextEncoder().encode(prefix).length,
      end_byte: new TextEncoder().encode(rawText).length,
    })
  })

  it("requires an exact original passage when rendered formatting obscures a duplicate", () => {
    const rawText = `**${quoted}**\r\n第二次：**${quoted}**`
    const message = body(rawText)
    message.textContent = `${quoted}\n第二次：${quoted}`
    const range = document.createRange()
    range.selectNodeContents(message)
    const source = readGraphTextSource(range, quoted)
    expect(source?.offsets).toBeUndefined()
    expect(resolveGraphSource(source!)).toBeUndefined()
    const end = rawText.length - 3 // skip final formatting and the hidden CR
    expect(graphTextareaSource(source!, end - quoted.length, end)).toMatchObject({
      seq: 7, quote: quoted, start_byte: new TextEncoder().encode(rawText.slice(0, rawText.lastIndexOf(quoted))).length,
    })
  })

  it("maps a plain quoted request body back into the full wire event", () => {
    const rawText = "<selected_text>\nalpha\n</selected_text>\n\n<user_request>\nalpha\n</user_request>"
    const message = document.createElement("div")
    message.textContent = "alpha"
    const displayStart = rawText.lastIndexOf("alpha")
    bindGraphTextSource(message, { ...first, rawText, displayText: "alpha", displayStart })
    const range = document.createRange()
    range.selectNodeContents(message)
    const source = readGraphTextSource(range, "alpha")
    expect(source).toMatchObject({ offsets: { start: displayStart, end: displayStart + 5 } })
    expect(resolveGraphSource(source!)).toMatchObject({
      start_byte: new TextEncoder().encode(rawText.slice(0, displayStart)).length,
    })
  })

  it("maps reserved tags through the escaped wire body", () => {
    const display = "prefix <user_request> aaaa"
    const rawBody = escapeQuoteTags(display)
    const rawText = `<selected_text>\nsource\n</selected_text>\n\n<user_request>\n${rawBody}\n</user_request>`
    const message = document.createElement("div")
    message.textContent = display
    const displayStart = rawText.indexOf(rawBody)
    bindGraphTextSource(message, { ...first, rawText, displayText: display, displayStart })
    const node = message.firstChild!
    const range = document.createRange()
    const start = display.lastIndexOf("aa")
    range.setStart(node, start)
    range.setEnd(node, start + 2)
    const source = readGraphTextSource(range, "aa")
    const rawStart = displayStart + rawBody.lastIndexOf("aa")
    expect(source).toMatchObject({ offsets: { start: rawStart, end: rawStart + 2 } })
    expect(resolveGraphSource(source!)).toMatchObject({
      start_byte: new TextEncoder().encode(rawText.slice(0, rawStart)).length,
      end_byte: new TextEncoder().encode(rawText.slice(0, rawStart + 2)).length,
    })
  })

  it("returns the escaped quote when selecting a literal protocol tag", () => {
    const display = "prefix <selected_text_note> suffix"
    const rawBody = escapeQuoteTags(display)
    const rawText = `<selected_text>\nsource\n</selected_text>\n<selected_text_note>\ncomment\n</selected_text_note>\n\n<user_request>\n${rawBody}\n</user_request>`
    const message = document.createElement("div")
    message.textContent = display
    const displayStart = rawText.indexOf(rawBody)
    bindGraphTextSource(message, { ...first, rawText, displayText: display, displayStart })
    const node = message.firstChild!
    const quote = "<selected_text_note>"
    const start = display.indexOf(quote)
    const range = document.createRange()
    range.setStart(node, start)
    range.setEnd(node, start + quote.length)
    const source = readGraphTextSource(range, quote)
    const rawQuote = escapeQuoteTags(quote)
    expect(source).toMatchObject({ quote: rawQuote })
    expect(resolveGraphSource(source!)).toMatchObject({ quote: rawQuote })
  })

  it("does not guess evidence when markdown changes the displayed text", () => {
    const display = "`<selected_text_note>`"
    const rawBody = escapeQuoteTags(display)
    const rawText = `<selected_text>\nsource\n</selected_text>\n\n<user_request>\n${rawBody}\n</user_request>`
    const message = document.createElement("div")
    message.textContent = "<selected_text_note>"
    bindGraphTextSource(message, { ...first, rawText, displayText: display, displayStart: rawText.indexOf(rawBody) })
    const range = document.createRange()
    range.selectNodeContents(message)
    expect(readGraphTextSource(range, "<selected_text_note>")).toBeUndefined()
  })

  it("rejects historical unescaped protocol text before mapping offsets", () => {
    const display = "<selected_text_note>aaaa"
    const rawText = [
      "<selected_text>\nsource\n</selected_text>",
      "<selected_text_note>\ncomment\n</selected_text_note>",
      "<user_request>\n" + display + "\n</user_request>",
    ].join("\n\n")
    const message = document.createElement("div")
    message.textContent = display
    const displayStart = rawText.lastIndexOf(display)
    bindGraphTextSource(message, { ...first, rawText, displayText: display, displayStart })
    const node = message.firstChild!
    const range = document.createRange()
    const start = display.indexOf("aa")
    range.setStart(node, start)
    range.setEnd(node, start + 2)
    expect(readGraphTextSource(range, "aa")).toBeUndefined()
  })

  it("does not treat a selection spanning multiple saved messages as evidence", () => {
    const container = document.createElement("div")
    const head = body("first")
    const tail = body("second")
    container.append(head, tail)
    const range = document.createRange()
    range.setStart(head.firstChild!, 0)
    range.setEnd(tail.firstChild!, 6)
    expect(readGraphTextSource(range, "firstsecond")).toBeUndefined()
  })
})
