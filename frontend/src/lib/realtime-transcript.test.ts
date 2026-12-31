import { expect, it, vi } from "vitest"
import { LiveTranscript } from "./realtime-transcript"

it("keeps both speakers in turn order and cancels opt-in recognition on hide", async () => {
  const recognize = vi.fn(async (_wav: Blob, _signal: AbortSignal) => "My words")
  const view = vi.fn()
  const text = new LiveTranscript(view)
  const block = new Uint8Array(4800).fill(12)
  text.audio(block)
  text.start("before")
  text.end()
  expect(recognize).not.toHaveBeenCalled()
  text.enable({ recognize, maxBytes: 480044, maxSeconds: 10 })
  text.audio(block)
  text.start("input")
  text.audio(block)
  text.end()
  text.answer("reply", "Good")
  text.answer("reply", " day")
  await vi.waitFor(() => expect(view).toHaveBeenLastCalledWith([
    { id: "user:input", speaker: "user", text: "My words" },
    { id: "model:reply", speaker: "model", text: "Good day" },
  ]))
  expect(recognize).toHaveBeenCalledOnce()
  const wav = recognize.mock.calls[0][0]
  expect(wav.size).toBe(44 + block.length * 2)
  const reader = new FileReader()
  const data = new Promise<ArrayBuffer>(resolve => { reader.onload = () => resolve(reader.result as ArrayBuffer) })
  reader.readAsArrayBuffer(wav)
  expect(new DataView(await data).getUint32(24, true)).toBe(24000)
  text.start("late")
  text.audio(block)
  text.end()
  text.disable()
  await Promise.resolve()
  expect(recognize.mock.calls[1][1].aborted).toBe(true)
  expect(view).toHaveBeenLastCalledWith([])
})

it("prefers native input transcripts, replaces deltas on completion and bounds the visible history", () => {
  const view = vi.fn(), recognize = vi.fn()
  const text = new LiveTranscript(view)
  text.enable({ recognize, maxBytes: 480044, maxSeconds: 10 })
  text.start("a")
  text.audio(new Uint8Array(4800).fill(2))
  text.input("a", "par")
  text.input("a", "partial", true)
  text.end()
  expect(recognize).not.toHaveBeenCalled()
  expect(view).toHaveBeenLastCalledWith([{ id: "user:a", speaker: "user", text: "partial" }])
  for (let i = 0; i < 100; i++) text.answer(String(i), "x".repeat(8000))
  expect(view.mock.lastCall![0].length).toBeLessThanOrEqual(32)
  expect(view.mock.lastCall![0].at(-1).text.length).toBeLessThanOrEqual(4096)
})

it("keeps pre-roll and newly captured audio within the configured WAV byte limit", () => {
  const recognize = vi.fn(async (_wav: Blob, _signal: AbortSignal) => "ok")
  const text = new LiveTranscript(vi.fn())
  const block = new Uint8Array(4800)
  const maxBytes = 44 + 2 * block.length
  text.enable({ recognize, maxBytes, maxSeconds: 10 })
  text.audio(block)
  text.audio(block)
  text.start("short")
  text.audio(block)
  text.end()
  expect(recognize.mock.calls.map(([wav]) => wav.size)).toEqual([maxBytes, 44 + block.length])
})
