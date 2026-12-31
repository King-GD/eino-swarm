import { expect, it, vi } from "vitest"
import { desktopScreen } from "./realtime-screen"

it("polls for explicit picker acceptance, rotates tokens and fails closed on a native stop", async () => {
  const events = new EventTarget()
  vi.stubGlobal("window", Object.assign(events, { setTimeout, clearTimeout }))
  const seen: {action: string; token: string}[] = []
  let stopped = false
  const capture = desktopScreen(message => {
    if (message === "wails:runtime:ready") return
    const request = JSON.parse(message)
    seen.push(request)
    const result = request.action === "start" ? "pending" : request.action === "frame"
      ? stopped ? "ended" : "data:image/jpeg;base64,/9j/" : "ok"
    events.dispatchEvent(new CustomEvent("zwai:realtime-screen-result", { detail: { requestId: request.requestId, result } }))
  })
  try {
    await expect(capture.frame()).rejects.toThrow()
    await capture.start()
    expect(seen.map(m => m.action)).toEqual(["start", "status"])
    expect(await capture.frame()).toEqual("data:image/jpeg;base64,/9j/")
    stopped = true
    await expect(capture.frame()).rejects.toThrow()
    await capture.stop()
    expect(new Set(seen.map(m => m.token)).size).toBe(1)
    await capture.start()
    await capture.stop()
    expect(seen[0].token).not.toBe(seen.at(-1)?.token)
    expect(seen.at(-1)?.action).toBe("stop")
  } finally { vi.unstubAllGlobals() }
})
