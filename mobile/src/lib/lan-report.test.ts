import { expect, it, vi } from "vitest"
import { reportLANFailure } from "./lan-report"

it("refuses insecure or ambiguous report destinations and aborts slow uploads", async () => {
  vi.useFakeTimers()
  const post = vi.fn((_url: string, init: RequestInit) => new Promise<Response>((_, reject) => {
    init.signal?.addEventListener("abort", () => reject(Error("cancelled")))
  }))
  vi.stubGlobal("fetch", post)
  const report = (url: string) => reportLANFailure(url, "private", "00".repeat(16), "11".repeat(16), "direct", "pulse_timeout")
  try {
    for (const url of ["http://hub.invalid", "https://hub.invalid/path", "https://hub.invalid/?token=private", "https://user@hub.invalid", "invalid"]) await report(url)
    expect(post).not.toHaveBeenCalled()
    const pending = report("https://hub.invalid")
    await vi.advanceTimersByTimeAsync(3000)
    await pending
    expect(post).toHaveBeenCalledOnce()
    expect(post.mock.calls[0][1].signal?.aborted).toBe(true)
  } finally { vi.unstubAllGlobals(); vi.useRealTimers() }
})
