import { fake } from "./app-test-fixture"
import { beforeEach, describe, expect, it } from "vitest"

import { useApp } from "@/store/app"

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
  // user's dark. Carry it over once, alongside the server's own chrome rather
  // than this tab's cached language or palette.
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
    expect(fake.savedUI).toMatchObject({ locale: "zh", palette: "fofa", theme: "dark" })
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
