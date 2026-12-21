import { describe, expect, it } from "vitest"

import { bindGraphTextSource, graphTextareaSource, readGraphTextSource, resolveGraphSource } from "./corrections"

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
