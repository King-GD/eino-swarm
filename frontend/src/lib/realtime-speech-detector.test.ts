import { expect, it, vi } from "vitest"
import { loadDetector } from "./realtime-speech-detector"

it("scores sustained broadband noise locally without modifying microphone data or using a released detector", async () => {
  const call = new AbortController()
  const detect = await loadDetector(call.signal)
  expect(detect).toBeTypeOf("function")
  let seed = 17
  const noise = () => Int16Array.from({ length: 2400 }, () => {
    seed = (1664525 * seed + 1013904223) >>> 0
    return (seed / 2 ** 32 - .5) * 6000
  })
  detect!(noise())
  for (let i = 0; i < 4; i++) {
    const pcm = noise()
    const original = pcm.slice()
    expect(detect!(pcm)).toBeLessThan(.2)
    expect(pcm).toEqual(original)
  }
  call.abort()
  expect(detect!(noise())).toBeUndefined()
  expect(await loadDetector(call.signal)).toBeUndefined()
})

it("keeps calls usable on browsers without WebAssembly", async () => {
  const call = new AbortController()
  vi.stubGlobal("WebAssembly", undefined)
  try {
    expect(await loadDetector(call.signal)).toBeUndefined()
  } finally {
    vi.unstubAllGlobals()
  }
})
