import { expect, it } from "vitest"
import { turnsFromMessages } from "./attachments"
import { directOCR } from "./direct-ocr"
import { blankProvider } from "./direct-provider"
import { loadThreads, newThread, saveThreads, type DirectMessage } from "./direct-threads"
import { streamCompletion } from "./openai-client"

const image = {
  kind: "image" as const, name: "page.png", mediaType: "image/png",
  dataUrl: "data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAIAAAADCAIAAAA2iEnWAAAAEklEQVR4nGP4bySgcOYDAwoFAF/KCVhRsx0PAAAAAElFTkSuQmCC",
}

const frame = (value: unknown) => "data: " + JSON.stringify(value) + "\n\n"
const done = "data: [DONE]\n\n"
const delta = (content: string, finish: string | null = null) =>
  frame({ choices: [{ index: 0, delta: { content }, finish_reason: finish }] })
const sse = (text: string) => new Response(text, { headers: { "Content-Type": "text/event-stream" } })
const json = (content: string, finish = "stop") =>
  new Response(JSON.stringify({ choices: [{ message: { content }, finish_reason: finish }] }))

async function recognize(response: () => Response, options: {
  api?: "chat" | "responses"; count?: number; process?: () => Response
} = {}) {
  const provider = { ...blankProvider(), api: options.api ?? "chat", baseURL: "https://endpoint.invalid/v1", ocrModel: "reader", model: "chat" }
  const requests: string[] = []
  const saved: DirectMessage[] = []
  await directOCR({
    provider, model: provider.model, reasoning: "", instruction: "action",
    images: Array(options.count ?? 1).fill(image), assistant: { id: "m", role: "assistant", text: "" },
    signal: new AbortController().signal, save: message => saved.push(message),
    complete: input => streamCompletion({ ...input, fetchImpl: async (_url, init) => {
      const body = JSON.parse(String(init?.body))
      requests.push(body.model)
      return body.model === "reader" ? response() : options.process?.() ?? json("processed")
    } }),
  })
  return { requests, message: saved.at(-1)! }
}

it.each([
  ["length", () => sse(delta("partial", "length") + done)],
  ["missing terminal", () => sse(delta("partial"))],
  ["missing finish reason", () => sse(delta("partial") + done)],
  ["invalid frame", () => sse("data: {\n\n" + delta("partial", "stop") + done)],
  ["truncated JSON output", () => json("partial", "max_tokens")],
  ["filtered", () => json("partial", "content_filter")],
  ["empty body", () => new Response("")],
] as const)("does not process an incomplete page (%s)", async (_, response) => {
  const { requests, message } = await recognize(response)
  expect(requests).toEqual(["reader"])
  expect(message.ocr?.[0].error).toBeTruthy()
  expect(turnsFromMessages([message])).toEqual([])
})

it("preserves true deltas, repeated blocks and blank pages", async () => {
  const chunks = ["123", "1234", "\n  ", "1231234\n  "]
  const { message } = await recognize(() => sse(chunks.map(s => delta(s)).join("") + delta("", "stop") + done))
  expect(message.ocr?.[0].text).toBe(chunks.join(""))
  expect(message.text).toBe("processed")
  const blank = await recognize(() => sse(delta("", "stop") + done))
  expect(blank.requests).toEqual(["reader"])
  expect(blank.message.error).toBeUndefined()
})

it("requires a Responses terminal even on a personal provider and uses its snapshot only once", async () => {
  const prefix = frame({ type: "response.output_text.delta", delta: "123" }) +
    frame({ type: "response.output_text.delta", delta: "1234" })
  const cut = await recognize(() => sse(prefix + done), { api: "responses" })
  expect(cut.requests).toEqual(["reader"])
  const response = { object: "response", status: "completed", output_text: "1231234!" }
  const full = await recognize(() => sse(prefix + frame({ type: "response.completed", response })), {
    api: "responses", process: () => new Response(JSON.stringify({ ...response, output_text: "processed" })),
  })
  expect(full.message.ocr?.[0].text).toBe("1231234!")
  expect(full.message.text).toBe("processed")
})

it.each([401, 403])("stops the batch on HTTP %i", async status => {
  const result = await recognize(() => new Response("{}", { status }), { count: 3 })
  expect(result.requests).toEqual(["reader"])
  expect(result.message.ocr?.[0].error).toBe("ocr_access")
})

it("keeps the raw text exactly once after a processing failure and reload", async () => {
  const { message } = await recognize(() => json("page-canary"), { process: () => json("partial", "length") })
  expect(message.error).toBeTruthy()
  expect(message.text).toBe("")
  const thread = newThread({ providerId: "local", model: "chat", reasoning: "" })
  thread.messages = [{ id: "u", role: "user", text: "/ocr action", ocrInput: true, attachments: [image] }, message]
  expect(saveThreads([thread])).toBe(true)
  const replay = turnsFromMessages(loadThreads()[0]!.messages)
  expect(replay[1]?.parts).toEqual([{ kind: "text", text: "page-canary" }])
  expect(JSON.stringify(replay)).not.toContain(image.dataUrl)
})

it("stops on a filtered page without retaining the response or offering retry", async () => {
  const { requests, message } = await recognize(() => sse(delta("hidden") + delta("", "content_filter") + done), { count: 2 })
  expect(requests).toEqual(["reader"])
  expect(message.error).toBe("model_request_blocked")
  expect(JSON.stringify(message)).not.toContain("hidden")
})
