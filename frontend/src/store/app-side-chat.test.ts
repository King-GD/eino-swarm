import { afterEach, expect, it, vi } from "vitest"

import { useSideChat } from "./app-side-chat"

afterEach(() => {
  useSideChat.getState().close()
  vi.unstubAllGlobals()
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

it("ignores replacement and completion frames after switching tasks", async () => {
  let body!: ReadableStreamDefaultController<Uint8Array>
  const stream = new ReadableStream<Uint8Array>({
    start(controller) { body = controller },
  })
  // An in-flight frame can arrive even after the panel aborts its request.
  vi.stubGlobal("fetch", vi.fn().mockResolvedValue(new Response(stream, {
    headers: { "Content-Type": "text/event-stream" },
  })))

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
})
