import { fake } from "./app-test-fixture"
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest"

import { api, ApiError } from "@/lib/api"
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

  it("carries a cached theme over once the engine finishes restoring", async () => {
    const meta = { mode: "web", configured: true, capabilities: {}, ui: { locale: "en" } }
    fake.metaBody = { ...meta, startup: "restoring" }
    useApp.setState({ theme: "dark" })
    const save = vi.spyOn(api, "saveSettings")

    await useApp.getState().boot()
    await useApp.getState().syncThreads()
    expect(useApp.getState().theme).toBe("dark")
    expect(save).not.toHaveBeenCalled()

    fake.metaBody = { ...meta, startup: "ready" }
    await Promise.all([useApp.getState().syncThreads(), useApp.getState().syncThreads()])
    expect(save.mock.calls).toEqual([[{ ui: { theme: "dark", theme_if_unset: true } }]])
    expect(fake.savedUI).toEqual({ theme: "dark", theme_if_unset: true })
  })

  it("retries a migration refused after boot read a ready snapshot", async () => {
    const meta = { mode: "web", configured: true, capabilities: {}, ui: { locale: "en" } }
    fake.metaBody = { ...meta, startup: "ready" }
    useApp.setState({ theme: "dark" })
    const save = vi.spyOn(api, "saveSettings")
      .mockRejectedValueOnce(new ApiError("Engine is restoring unfinished tasks.", 409, "restoring"))

    await useApp.getState().boot()
    fake.metaBody = { ...meta, startup: "restoring" }
    await useApp.getState().syncThreads()
    expect(save).toHaveBeenCalledTimes(1)
    expect(fake.savedUI).toBeUndefined()

    fake.metaBody = { ...meta, startup: "ready" }
    await useApp.getState().syncThreads()
    const migration = { ui: { theme: "dark", theme_if_unset: true } }
    expect(save.mock.calls).toEqual([[migration], [migration]])
    expect(fake.savedUI).toEqual(migration.ui)
  })

  it("drops a deferred migration when the user picks a theme", async () => {
    const meta = { mode: "web", configured: true, capabilities: {}, ui: { locale: "en" } }
    fake.metaBody = { ...meta, startup: "restoring" }
    useApp.setState({ theme: "dark" })
    const save = vi.spyOn(api, "saveSettings")

    await useApp.getState().boot()
    useApp.getState().setTheme("light")
    await vi.waitFor(() => expect(fake.savedUI).toEqual({ theme: "light" }))
    fake.metaBody = { ...meta, startup: "ready" }
    await useApp.getState().syncThreads()
    expect(save.mock.calls).toEqual([[{ ui: { theme: "light" } }]])
    expect(useApp.getState().theme).toBe("light")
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
