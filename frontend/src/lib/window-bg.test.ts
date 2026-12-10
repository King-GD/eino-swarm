import { afterEach, beforeEach, describe, expect, it, vi } from "vitest"
import { resetWindowBackgroundSyncForTest, syncWindowBackground } from "./window-bg"

describe("window-bg", () => {
  beforeEach(() => {
    resetWindowBackgroundSyncForTest()
    window.history.replaceState({}, "", "/?shell=desktop")
  })

  afterEach(() => {
    document.documentElement.style.backgroundColor = ""
    window.history.replaceState({}, "", "/")
    vi.unstubAllGlobals()
  })

  it("saves the computed canvas colour to the same-origin engine and deduplicates it", async () => {
    const send = vi.fn().mockResolvedValue(new Response(null, { status: 204 }))
    vi.stubGlobal("fetch", send)
    const root = document.documentElement
    root.style.backgroundColor = "rgb(4, 12, 32)"

    await syncWindowBackground()
    await syncWindowBackground()
    expect(send).toHaveBeenCalledExactlyOnceWith("/api/desktop/window-background", {
      method: "PUT",
      mode: "same-origin",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ colour: [4, 12, 32] }),
      keepalive: true,
    })

    root.style.backgroundColor = "rgb(249, 250, 251)"
    await syncWindowBackground()
    expect(send).toHaveBeenCalledTimes(2)
    expect(JSON.parse(send.mock.calls[1][1].body)).toEqual({ colour: [249, 250, 251] })
  })

  it("tries again on the next sync if the engine could not save the colour", async () => {
    const send = vi.fn()
      .mockRejectedValueOnce(new TypeError("offline"))
      .mockResolvedValueOnce(new Response(null, { status: 409 }))
      .mockResolvedValueOnce(new Response(null, { status: 204 }))
    vi.stubGlobal("fetch", send)
    document.documentElement.style.backgroundColor = "rgb(4, 12, 32)"

    await syncWindowBackground()
    await syncWindowBackground()
    await syncWindowBackground()
    await syncWindowBackground()
    expect(send).toHaveBeenCalledTimes(3)
  })

  it("keeps the last saved colour until an opaque canvas colour is available", async () => {
    const send = vi.fn()
    vi.stubGlobal("fetch", send)
    document.documentElement.style.backgroundColor = "transparent"

    await syncWindowBackground()
    expect(send).not.toHaveBeenCalled()
  })

  it("leaves the desktop cache alone from a normal browser page", async () => {
    const send = vi.fn()
    vi.stubGlobal("fetch", send)
    window.history.replaceState({}, "", "/")
    document.documentElement.style.backgroundColor = "white"

    await syncWindowBackground()
    expect(send).not.toHaveBeenCalled()
  })
})
