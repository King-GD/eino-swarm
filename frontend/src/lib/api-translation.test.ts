import { expect, it, vi } from "vitest"
import { readTranslation } from "./api-translation"

const headers = { "Content-Type": "text/event-stream" }
const frame = (kind: string, value: unknown) => `event: ${kind}\ndata: ${JSON.stringify(value)}\n\n`

it("delivers Chinese across split bytes before completion and replaces an invalid preview", async () => {
  const preview = vi.fn()
  let source!: ReadableStreamDefaultController<Uint8Array>
  const body = new ReadableStream<Uint8Array>({ start(controller) { source = controller } })
  const pending = readTranslation(new Response(body, { headers }), preview)
  const encoder = new TextEncoder()
  for (const byte of encoder.encode(frame("delta", { text: "暂译" }))) source.enqueue(Uint8Array.of(byte))
  await vi.waitFor(() => expect(preview).toHaveBeenCalledWith("暂译"))
  const final = "完整译文\nEnglish: Definition"
  source.enqueue(encoder.encode(frame("delta", { text: "完整译文", replace: true }) +
    frame("delta", { text: "\nEnglish: Definition" }) + frame("done", { text: final })))
  await expect(pending).resolves.toEqual({ text: final })
  expect(preview.mock.calls.flat()).toEqual(["暂译", "完整译文", final])
})

it("requires a final result, preserves typed failures and reads legacy JSON", async () => {
  const partial = frame("delta", { text: "草稿" })
  await expect(readTranslation(new Response(partial, { headers }))).rejects.toMatchObject({ status: 502 })
  const error = { status: 504, code: "selection_translation_timeout", translation_failure: { reason: "deadline", seconds: 60 } }
  await expect(readTranslation(new Response(partial + frame("error", error), { headers }))).rejects.toMatchObject({ status: 504, details: error })
  await expect(readTranslation(Response.json({ text: "译文" }))).resolves.toEqual({ text: "译文" })
})
