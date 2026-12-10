import { beforeEach, describe, expect, it, vi } from "vitest"
import {
  resetWindowBackgroundSyncForTest,
  resolveWindowBackground,
  syncWindowBackground,
  WINDOW_BG,
} from "./window-bg"

describe("window-bg", () => {
  beforeEach(() => {
    resetWindowBackgroundSyncForTest()
    document.documentElement.classList.remove("dark")
    document.documentElement.dataset.palette = "zwai"
  })

  it("maps every palette and theme combination to exact palette canvas RGB", () => {
    expect(resolveWindowBackground("zwai", false)).toEqual(WINDOW_BG.zwai.light)
    expect(resolveWindowBackground("zwai", true)).toEqual(WINDOW_BG.zwai.dark)
    expect(resolveWindowBackground("fofa", false)).toEqual(WINDOW_BG.fofa.light)
    expect(resolveWindowBackground("fofa", true)).toEqual(WINDOW_BG.fofa.dark)
    expect(resolveWindowBackground(undefined, true)).toEqual(WINDOW_BG.zwai.dark)
  })

  it("posts zwai:window-bg through the Wails bridge and deduplicates identical colours", () => {
    const invoke = vi.fn()
    const fakeWin = { _wails: { invoke } } as unknown as Window
    document.documentElement.dataset.palette = "fofa"
    document.documentElement.classList.add("dark")

    syncWindowBackground(fakeWin)
    syncWindowBackground(fakeWin)
    expect(invoke).toHaveBeenCalledTimes(1)
    expect(JSON.parse(invoke.mock.calls[0][0])).toEqual({
      type: "zwai:window-bg",
      colour: [4, 11, 31],
    })

    document.documentElement.classList.remove("dark")
    syncWindowBackground(fakeWin)
    expect(invoke).toHaveBeenCalledTimes(2)
    expect(JSON.parse(invoke.mock.calls[1][0])).toEqual({
      type: "zwai:window-bg",
      colour: [249, 250, 251],
    })
  })

  it("is a no-op when no native bridge is present", () => {
    const fakeWin = {} as unknown as Window
    expect(() => syncWindowBackground(fakeWin)).not.toThrow()
  })
})
