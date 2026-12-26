import { afterEach, expect, it, vi } from "vitest"

import { useSideChat } from "./app-side-chat"

afterEach(() => {
  useSideChat.getState().reset()
  vi.unstubAllGlobals()
  vi.restoreAllMocks()
})

it("replaces provisional side-chat text and keeps only the completed answer", async () => {
  const answer = "The reading was 52 units."
  const frames = [
    ["delta", { text: "I’ll look up the record." }],
    ["delta", { text: "The reading was ", replace: true }],
    ["delta", { text: "52 units." }],
    ["done", { answer }],
  ].map(([kind, body]) => `event: ${kind}\ndata: ${JSON.stringify(body)}\n\n`).join("")
  vi.stubGlobal("fetch", vi.fn().mockResolvedValue(new Response(frames, {
    headers: { "Content-Type": "text/event-stream" },
  })))
  const { api } = await import("@/lib/api")
  vi.spyOn(api, "sideChat").mockResolvedValue([])

  const question = "What was the earlier reading?"
  useSideChat.getState().open("th_measurement", { question })
  const previews: string[] = []
  const unsubscribe = useSideChat.subscribe(({ session }) => {
    if (session?.preview) previews.push(session.preview)
  })
  try {
    await useSideChat.getState().ask()

    expect(previews).toEqual(["I’ll look up the record.", "The reading was ", answer])
    expect(useSideChat.getState().session).toMatchObject({
      request: undefined,
      preview: undefined,
      exchanges: [{ question, answer }],
    })
  } finally {
    unsubscribe()
  }
})

it("keeps a waiting side reply with its own task after switching away and back", async () => {
  let finish!: (value: { answer: string }) => void
  const pending = new Promise<{ answer: string }>((resolve) => { finish = resolve })
  vi.stubGlobal("fetch", vi.fn().mockResolvedValue(new Response(
    'event: done\ndata: {"answer":"Held reply"}\n\n',
    { headers: { "Content-Type": "text/event-stream" } },
  )))
  const { api } = await import("@/lib/api")
  vi.spyOn(api, "askSideChat").mockReturnValue(pending)
  vi.spyOn(api, "sideChat").mockResolvedValue([])

  useSideChat.getState().open("th_previous", { question: "Read the previous record" })
  const previous = useSideChat.getState().ask()
  useSideChat.getState().hide()
  useSideChat.getState().open("th_current", { question: "Read the current record" })
  finish({ answer: "Held reply" })
  await previous

  expect(useSideChat.getState().sessions.th_previous).toMatchObject({
    threadId: "th_previous",
    exchanges: [{ question: "Read the previous record", answer: "Held reply" }],
  })
  useSideChat.getState().open("th_previous")
  expect(useSideChat.getState().session).toMatchObject({
    threadId: "th_previous",
    exchanges: [{ question: "Read the previous record", answer: "Held reply" }],
  })
})

it("restores a closed side chat for the same task instead of starting blank", async () => {
  const { api } = await import("@/lib/api")
  vi.spyOn(api, "askSideChat").mockResolvedValue({ answer: "Kept answer" })
  vi.spyOn(api, "sideChat").mockResolvedValue([])

  useSideChat.getState().open("th_keep", { question: "What remains?" })
  await useSideChat.getState().ask()
  useSideChat.getState().close()
  expect(useSideChat.getState().session).toBeUndefined()
  useSideChat.getState().open("th_keep")
  expect(useSideChat.getState().session?.exchanges).toEqual([
    { question: "What remains?", answer: "Kept answer" },
  ])
})

it("reloads a conversation's saved side chat after the in-memory session is gone", async () => {
  const { api } = await import("@/lib/api")
  vi.spyOn(api, "sideChat").mockResolvedValue([
    { question: "What remains?", answer: "The recorded finding." },
  ])
  useSideChat.getState().open("th_reload")
  await vi.waitFor(() => {
    expect(useSideChat.getState().session?.exchanges).toEqual([
      { question: "What remains?", answer: "The recorded finding." },
    ])
  })
})

it("still loads saved side chat when a local answer arrives before history", async () => {
  let finishHistory!: (rows: { question: string; answer: string }[]) => void
  const history = new Promise<{ question: string; answer: string }[]>((resolve) => { finishHistory = resolve })
  const { api } = await import("@/lib/api")
  vi.spyOn(api, "sideChat").mockReturnValue(history)
  vi.spyOn(api, "askSideChat").mockResolvedValue({ answer: "Local answer" })

  useSideChat.getState().open("th_hydrate", { question: "What remains?" })
  await useSideChat.getState().ask()
  expect(useSideChat.getState().session?.exchanges).toEqual([
    { question: "What remains?", answer: "Local answer" },
  ])
  finishHistory([{ question: "Earlier?", answer: "Saved finding." }])
  await vi.waitFor(() => {
    expect(useSideChat.getState().session?.exchanges).toEqual([
      { question: "Earlier?", answer: "Saved finding." },
      { question: "What remains?", answer: "Local answer" },
    ])
  })
})

it("retries saved side chat after the first history request fails", async () => {
  const { api } = await import("@/lib/api")
  vi.spyOn(api, "sideChat")
    .mockRejectedValueOnce(new Error("history unavailable"))
    .mockResolvedValueOnce([{ question: "What remains?", answer: "The recorded finding." }])

  useSideChat.getState().open("th_retry")
  await vi.waitFor(() => expect(api.sideChat).toHaveBeenCalledTimes(1))
  expect(useSideChat.getState().session?.exchanges).toEqual([])
  useSideChat.getState().close()
  useSideChat.getState().open("th_retry")
  await vi.waitFor(() => {
    expect(useSideChat.getState().session?.exchanges).toEqual([
      { question: "What remains?", answer: "The recorded finding." },
    ])
  })
})

it("does not replace a hidden pending side question with a new supplied question", async () => {
  let finish!: (value: { answer: string }) => void
  const pending = new Promise<{ answer: string }>((resolve) => { finish = resolve })
  const { api } = await import("@/lib/api")
  vi.spyOn(api, "askSideChat").mockReturnValue(pending)
  vi.spyOn(api, "sideChat").mockResolvedValue([])

  useSideChat.getState().open("th_pending", { question: "Keep this question" })
  const asking = useSideChat.getState().ask()
  useSideChat.getState().hide()
  expect(useSideChat.getState().open("th_pending", { question: "Replace me" })).toBe(false)
  expect(useSideChat.getState().sessions.th_pending).toMatchObject({
    question: "Keep this question",
  })
  expect(useSideChat.getState().sessions.th_pending?.request).toBeTruthy()
  finish({ answer: "Held reply" })
  await asking
})

it("does not show another task's late side reply on the newly opened panel", async () => {
  let body!: ReadableStreamDefaultController<Uint8Array>
  const stream = new ReadableStream<Uint8Array>({
    start(controller) { body = controller },
  })
  vi.stubGlobal("fetch", vi.fn().mockResolvedValue(new Response(stream, {
    headers: { "Content-Type": "text/event-stream" },
  })))
  const { api } = await import("@/lib/api")
  vi.spyOn(api, "sideChat").mockResolvedValue([])

  useSideChat.getState().open("th_previous", { question: "Read the previous record" })
  const previous = useSideChat.getState().ask()
  useSideChat.getState().open("th_current", { question: "Read the current record" })
  body.enqueue(new TextEncoder().encode('event: delta\ndata: {"text":"Old reply","replace":true}\n\nevent: done\ndata: {"answer":"Old reply"}\n\n'))
  body.close()
  await previous

  expect(useSideChat.getState().session).toMatchObject({
    threadId: "th_current",
    question: "Read the current record",
    exchanges: [],
  })
  expect(useSideChat.getState().session?.preview).toBeUndefined()
  expect(useSideChat.getState().sessions.th_previous?.exchanges).toEqual([
    { question: "Read the previous record", answer: "Old reply" },
  ])
})
