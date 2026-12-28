import { expect, it } from "vitest"
import { turnsFromMessages } from "./attachments"
import { directOCR, missingOCRPages, needsOCR, ocrTarget } from "./direct-ocr"
import { blankProvider } from "./direct-provider"
import { loadThreads, newThread, saveThreads, type DirectMessage, type StoredAttachment } from "./direct-threads"
import { readOCRPage } from "./ocr"
import type { RemoteLink } from "./link"

it("reuses good pages after reload, retries processing without images, and excludes pixels from future turns", async () => {
  const provider = { ...blankProvider(), model: "dialog", ocrModel: "extractor" }
  expect(ocrTarget(blankProvider())).toBeUndefined()
  const image: StoredAttachment = { kind: "image", name: "p.png", dataUrl: "private", mediaType: "image/png" }
  const images = [image, image]
  const user: DirectMessage = { id: "u", role: "user", text: "/ocr do", attachments: images, ocrInput: true }
  let assistant: DirectMessage = { id: "a", role: "assistant", text: "", ocr: [], ocrPending: true }
  const thread = newThread({ providerId: provider.id, model: provider.model, reasoning: "" })
  let scans = 0, calls = 0
  const captured: unknown[] = []
  const run = (attachments: StoredAttachment[]) => directOCR({
    provider, model: provider.model, reasoning: "", instruction: "do", images: attachments,
    assistant: { ...assistant, error: undefined, ocrPending: true }, signal: new AbortController().signal,
    complete: async input => {
      if (input.isolatedOCR === "extract") {
        if (++scans === 2) throw new Error("failed")
        input.onDelta({ text: "text" + scans, reasoning: "" })
      } else {
        captured.push(input.turns)
        if (++calls === 1) throw new Error("failed")
        input.onDelta({ text: "done", reasoning: "" })
      }
    },
    save: message => { assistant = message },
  })
  await run(images)
  expect(assistant.error).toBeTruthy()
  expect(calls).toBe(0)
  expect(saveThreads([{ ...thread, messages: [user, { ...assistant, error: undefined, ocrPending: true }] }])).toBe(true)
  const saved = loadThreads()[0]!.messages
  expect(saved[1]?.error).toBeTruthy()
  const chips = saved[0]!.attachments!
  expect(missingOCRPages(chips, assistant.ocr!)).toEqual([1])
  await run([chips[0]!, image])
  expect(assistant.error).toBeTruthy()
  expect(needsOCR(chips, assistant.ocr!)).toBe(false)
  await run(chips)
  expect(assistant.text).toBe("done")
  expect(assistant.error).toBeUndefined()
  expect([scans, calls]).toEqual([3, 2])
  expect(JSON.stringify([captured, turnsFromMessages([user, assistant])])).not.toContain("private")
  expect(JSON.stringify(captured)).toContain(JSON.stringify("text1\n\ntext3"))
})

it("reads clipped text by code point and refuses a nonadvancing chunk", async () => {
  const request = { index: 1, total: 1, seq: 7, text: "", clipped: true }
  const chunks = [{ text: "图🔎", next: 2, more: true }, { text: "余", next: 3 }, { text: "x", next: 0 }]
  const link = { rpc: async () => ({ ok: true, ocr_text: chunks.shift() }) } as unknown as RemoteLink
  expect(await readOCRPage(link, "th", "turn", request)).toBe("图🔎余")
  await expect(readOCRPage(link, "th", "turn", request)).rejects.toThrow()
})

it("refuses an older paired PC before staging the image or submitting a turn", async () => {
  const { sendComposed } = await import("./turn-send")
  const ops: string[] = []
  const result = await sendComposed(async req => {
    ops.push(req.op)
    return { v: 1, id: "test", ok: false, code: "unknown_op" }
  }, { op: "send", text: "／ocr" }, {
    images: [new File(["data"], "page.png", { type: "image/png" })], files: [],
    providerId: "", model: "", reasoning: "",
  })
  expect(result.code).toBe("ocr_upgrade")
  expect(ops).toEqual(["ocr_check"])
})

it("preserves actionable recognition errors and never calls processing on a failed page", async () => {
  const { ModelHttpError } = await import("./openai-client")
  for (const [status, code] of [[403, "ocr_access"], [429, "ocr_busy"], [504, "ocr_timeout"]] as const) {
    const saved: DirectMessage[] = []
    const requests: string[] = []
    await directOCR({
      provider: { ...blankProvider(), ocrModel: "reader" }, model: "chat", reasoning: "", instruction: "do",
      images: [{ kind: "image", name: "p.png", dataUrl: "private", mediaType: "image/png" }],
      assistant: { id: "m", role: "assistant", text: "" }, signal: new AbortController().signal,
      complete: async input => { requests.push(input.model); throw new ModelHttpError("failure", status) },
      save: message => { saved.push(message) },
    })
    expect(requests).toEqual(["reader"])
    expect(saved.at(-1)?.ocr?.[0]?.error).toBe(code)
  }
})
