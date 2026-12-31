import { expect, it, vi } from "vitest"
import { LiveTranscript } from "./realtime-transcript"

it("reserves turn order for late server captions without displaying speech detector events", () => {
  const view = vi.fn()
  const text = new LiveTranscript(view)
  text.enable()
  text.start("first")
  text.answer("reply", "Good")
  text.answer("reply", " day")
  expect(view).toHaveBeenLastCalledWith([{ id: "model:reply", speaker: "model", text: "Good day" }])
  text.input("first", "par")
  text.input("first", "tial")
  expect(view.mock.lastCall![0][0].text).toBe("partial")
  text.input("first", "My words", true)
  text.answer("reply", "Good day!", true)
  for (let i = 0; i < 50; i++) text.start("noise" + i)
  text.input("noise49", "   ", true)
  text.disable()
  expect(view).toHaveBeenLastCalledWith([])
  text.input("hidden", "hidden", true)
  text.enable()
  expect(view).toHaveBeenLastCalledWith([
    { id: "user:first", speaker: "user", text: "My words" },
    { id: "model:reply", speaker: "model", text: "Good day!" },
  ])
  text.disable(true)
  text.enable()
  expect(view).toHaveBeenLastCalledWith([])
})

it("bounds the visible history and never duplicates the last delta on completion", () => {
  const view = vi.fn()
  const text = new LiveTranscript(view)
  text.enable()
  for (let i = 0; i < 100; i++) text.answer(String(i), "x".repeat(8000))
  text.answer("99", "final", true)
  expect(view.mock.lastCall![0]).toHaveLength(32)
  expect(view.mock.lastCall![0].at(-2).text.length).toBe(4096)
  expect(view.mock.lastCall![0].at(-1).text).toBe("final")
})

it("marks a cancelled caption without inventing an answer or marking the following turn", () => {
  const view = vi.fn()
  const text = new LiveTranscript(view)
  text.enable()
  text.answer("a", "Hello")
  text.interrupted("a")
  text.interrupted("missing")
  text.answer("b", "Next")
  expect(view.mock.lastCall![0]).toEqual([
    { id: "model:a", speaker: "model", text: "Hello", interrupted: true },
    { id: "model:b", speaker: "model", text: "Next" },
  ])
})
