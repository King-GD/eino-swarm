import { fake } from "./app-test-fixture"
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest"

import { api } from "@/lib/api"
import { useApp } from "@/store/app"

afterEach(() => {
  vi.restoreAllMocks()
  vi.unstubAllGlobals()
})

// Desktop binds a fresh loopback port per engine, so a relaunch can open on an
// origin whose localStorage is empty. config.yaml is the theme record that
// survives that; these cover how boot reconciles the two.
describe("boot theme", () => {
  beforeEach(() => {
    fake.savedUI = undefined
    fake.metaBody = undefined
    useApp.setState({ theme: "system", locale: "en" })
  })

  it("applies the theme config.yaml recorded without writing it back", async () => {
    fake.metaBody = { mode: "web", configured: true, capabilities: {}, ui: { theme: "dark" } }
    await useApp.getState().boot()
    expect(useApp.getState().theme).toBe("dark")
    expect(document.documentElement.classList.contains("dark")).toBe(true)
    expect(fake.savedUI).toBeUndefined()
  })

  it("lets config.yaml win over a stale value this origin remembered", async () => {
    useApp.setState({ theme: "dark" })
    fake.metaBody = { mode: "web", configured: true, capabilities: {}, ui: { theme: "light" } }
    await useApp.getState().boot()
    expect(useApp.getState().theme).toBe("light")
    expect(fake.savedUI).toBeUndefined()
  })

  // An upgrade: config.yaml predates the field, but this origin still has the
  // user's dark. Carry it over once, as theme only, and only if the server
  // still has none when the write lands.
  it("carries an explicit local theme into a config that has none", async () => {
    useApp.setState({ theme: "dark" })
    fake.metaBody = {
      mode: "web",
      configured: true,
      capabilities: {},
      ui: { locale: "zh", palette: "fofa" },
    }
    await useApp.getState().boot()
    expect(useApp.getState().theme).toBe("dark")
    expect(fake.savedUI).toEqual({ theme: "dark", theme_if_unset: true })
  })

  // Goes through the real settings client, which normalizes the reply. A mock
  // that answered with ui.theme directly once hid that the client dropped it,
  // leaving the second window on its old theme until a reload.
  it("takes the theme the server kept when another window saved one first", async () => {
    const real = await vi.importActual<typeof import("@/lib/api")>("@/lib/api")
    const fetch = vi.fn(async (_url: string, _init?: RequestInit) => new Response(JSON.stringify({
      settings: { tools: {}, ui: { locale: "en", theme: "light" } },
    })))
    vi.stubGlobal("fetch", fetch)
    vi.spyOn(api, "saveSettings").mockImplementation(real.api.saveSettings)
    useApp.setState({ theme: "dark" })
    fake.metaBody = { mode: "web", configured: true, capabilities: {}, ui: { locale: "en" } }
    await useApp.getState().boot()
    await vi.waitFor(() => expect(useApp.getState().theme).toBe("light"))
    expect(JSON.parse(String(fetch.mock.calls[0][1]?.body))).toEqual({ ui: { theme: "dark", theme_if_unset: true } })
  })

  it("keeps a pick made while boot was still reading the server", async () => {
    let answer: (meta: unknown) => void = () => {}
    vi.spyOn(api, "meta").mockReturnValue(new Promise((resolve) => { answer = resolve }) as never)
    const booted = useApp.getState().boot()
    useApp.getState().setTheme("dark")
    answer({ mode: "web", configured: true, capabilities: {}, ui: { theme: "light" } })
    await booted
    expect(useApp.getState().theme).toBe("dark")
    await vi.waitFor(() => expect(fake.savedUI).toEqual({ theme: "dark" }))
  })

  it("does not write when neither side has picked a theme", async () => {
    fake.metaBody = { mode: "web", configured: true, capabilities: {}, ui: { locale: "en" } }
    await useApp.getState().boot()
    expect(useApp.getState().theme).toBe("system")
    expect(fake.savedUI).toBeUndefined()
  })

  it("does not write to a server that reports no ui section", async () => {
    useApp.setState({ theme: "dark" })
    await useApp.getState().boot()
    expect(useApp.getState().theme).toBe("dark")
    expect(fake.savedUI).toBeUndefined()
  })
})
