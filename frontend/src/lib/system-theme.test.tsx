import { act, cleanup, render, waitFor } from "@testing-library/react"
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest"

import { App } from "@/App"
import { api } from "@/lib/api"
import { APPEARANCE_KEY } from "@/lib/appearance"
import { useApp, type Theme } from "@/store/app"

vi.mock("@/components/app/terminal-panel", () => ({ TerminalPanel: () => null }))

const initialState = useApp.getState()

describe("system theme changes while the app is open", () => {
  let media: EventTarget & { matches: boolean }

  beforeEach(() => {
    media = Object.assign(new EventTarget(), { matches: false })
    vi.stubGlobal("matchMedia", vi.fn((query: string) =>
      query === "(prefers-color-scheme: dark)"
        ? media
        : Object.assign(new EventTarget(), { matches: false }),
    ))
    vi.spyOn(api, "clients").mockResolvedValue({ enabled: false, tools: [] })
    // setTheme now records the choice in config.yaml; keep it off the network.
    vi.spyOn(api, "saveSettings").mockResolvedValue(undefined as never)
    useApp.setState({ boot: vi.fn(async () => {}), status: { running: false } })
    useApp.getState().setTheme("system")
  })

  afterEach(() => {
    cleanup()
    useApp.setState(initialState)
    vi.restoreAllMocks()
    vi.unstubAllGlobals()
    document.documentElement.classList.remove("dark")
  })

  function changeSystemTheme(dark: boolean) {
    act(() => {
      media.matches = dark
      media.dispatchEvent(new Event("change"))
    })
  }

  it("updates the mounted app for both OS color scheme changes", () => {
    render(<App />)
    expect(document.documentElement).not.toHaveClass("dark")

    changeSystemTheme(true)
    expect(document.documentElement).toHaveClass("dark")
    expect(useApp.getState().theme).toBe("system")

    changeSystemTheme(false)
    expect(document.documentElement).not.toHaveClass("dark")
    expect(localStorage.getItem("zwai.theme")).toBe("system")
  })

  it("shares the rendered sidebar colour with the Windows caption", async () => {
    const postMessage = vi.fn()
    vi.stubGlobal("chrome", { webview: { postMessage } })
    const getStyle = window.getComputedStyle.bind(window)
    const root = document.documentElement
    const palette = root.getAttribute("data-palette")
    const appearance = localStorage.getItem(APPEARANCE_KEY)
    vi.spyOn(window, "getComputedStyle").mockImplementation((element, pseudo) => {
      const style = getStyle(element, pseudo)
      if (element.hasAttribute("data-workspace-sidebar")) {
        const light = root.dataset.palette === "fofa" ? "rgb(248, 248, 249)" : "rgb(247, 247, 248)"
        style.backgroundColor = root.classList.contains("dark") ? "rgb(19, 19, 22)" : light
      }
      return style
    })
    root.dataset.palette = "zwai"
    const view = render(<App />)
    const expectColour = (colour: number[]) => waitFor(() => {
      expect(JSON.parse(postMessage.mock.lastCall?.[0] ?? "{}")).toEqual({
        type: "zwai:windows-caption", colour, revision: expect.any(Number),
      })
    })
    try {
      await expectColour([247, 247, 248])
      changeSystemTheme(true)
      await expectColour([19, 19, 22])
      act(() => useApp.getState().setTheme("light"))
      await expectColour([247, 247, 248])
      act(() => useApp.getState().setAppearance({ palette: "fofa" }, { persist: false }))
      await expectColour([248, 248, 249])
      view.unmount()
      postMessage.mockClear()
      root.dataset.palette = "zwai"
      await Promise.resolve()
      expect(postMessage).not.toHaveBeenCalled()
    } finally {
      if (palette == null) root.removeAttribute("data-palette")
      else root.setAttribute("data-palette", palette)
      if (appearance == null) localStorage.removeItem(APPEARANCE_KEY)
      else localStorage.setItem(APPEARANCE_KEY, appearance)
    }
  })

  it.each<Theme>(["light", "dark"])("keeps the explicit %s preference", (theme) => {
    useApp.getState().setTheme(theme)
    const add = vi.spyOn(media, "addEventListener")
    render(<App />)

    changeSystemTheme(true)
    changeSystemTheme(false)
    expect(document.documentElement.classList.contains("dark")).toBe(theme === "dark")
    expect(add).not.toHaveBeenCalled()
  })

  it("stops following on an explicit preference and resumes when system is selected", () => {
    const remove = vi.spyOn(media, "removeEventListener")
    render(<App />)
    act(() => useApp.getState().setTheme("light"))
    expect(remove).toHaveBeenCalledWith("change", expect.any(Function))

    changeSystemTheme(true)
    expect(document.documentElement).not.toHaveClass("dark")
    act(() => useApp.getState().setTheme("system"))
    expect(document.documentElement).toHaveClass("dark")
    changeSystemTheme(false)
    expect(document.documentElement).not.toHaveClass("dark")
  })

  it("removes its OS listener when the app unmounts", () => {
    const remove = vi.spyOn(media, "removeEventListener")
    const view = render(<App />)
    view.unmount()
    expect(remove).toHaveBeenCalledWith("change", expect.any(Function))

    changeSystemTheme(true)
    expect(document.documentElement).not.toHaveClass("dark")
  })

  it("still mounts when color scheme observation is unavailable", () => {
    vi.stubGlobal("matchMedia", undefined)
    const view = render(<App />)
    expect(document.documentElement).not.toHaveClass("dark")
    view.unmount()
  })
})
