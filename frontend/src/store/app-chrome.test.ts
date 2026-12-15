import { afterEach, beforeEach, describe, expect, it, vi } from "vitest"

import { defaultAppearance } from "@/lib/appearance"
import { useApp } from "@/store/app"
import { useToasts } from "@/store/toasts"

const fake = vi.hoisted(() => ({
  savedUI: undefined as Record<string, string> | undefined,
  calls: [] as Array<Record<string, string>>,
  save: undefined as ((ui: Record<string, string>) => Promise<unknown>) | undefined,
}))

vi.mock("@/lib/api", () => ({
  api: {
    saveSettings: async (patch: { ui?: Record<string, string> }) => {
      if (!patch.ui) return patch
      fake.calls.push(patch.ui)
      if (fake.save) await fake.save(patch.ui)
      fake.savedUI = patch.ui
      return patch
    },
  },
}))

beforeEach(() => {
  fake.savedUI = undefined
  fake.calls.length = 0
  fake.save = undefined
  useToasts.getState().clear()
  useApp.setState({
    locale: "en",
    theme: "system",
    ...defaultAppearance(),
  })
})

afterEach(() => {
  vi.useRealTimers()
})

const saved = () => vi.waitFor(() => expect(fake.savedUI).toBeDefined())

describe("theme preference", () => {
  // Same reason as the language: a new desktop origin starts with empty
  // localStorage, so dark has to ride PUT /api/settings.
  it("writes the theme through settings so the next boot keeps it", async () => {
    useApp.getState().setTheme("dark")
    expect(useApp.getState().theme).toBe("dark")
    await saved()
    expect(fake.savedUI).toEqual({ theme: "dark" })
  })

  it("applies a boot theme without rewriting settings", () => {
    useApp.getState().setTheme("light", { persist: false })
    expect(useApp.getState().theme).toBe("light")
    expect(fake.savedUI).toBeUndefined()
  })

  // Two windows share one engine. Sending this tab's cached chrome would undo
  // a palette the other window just picked.
  it("an appearance write leaves the theme to the server", async () => {
    useApp.getState().setTheme("dark", { persist: false })
    useApp.getState().setAppearance({ palette: "fofa" })
    await saved()
    expect(fake.savedUI).toEqual({ palette: "fofa" })
  })

  it("persists picks in order so the last one is what a relaunch shows", async () => {
    let release: () => void = () => {}
    fake.save = (ui) => (ui.theme === "dark" ? new Promise<void>((resolve) => { release = resolve }) : Promise.resolve())
    useApp.getState().setTheme("dark")
    await vi.waitFor(() => expect(fake.calls).toHaveLength(1))
    useApp.getState().setTheme("light")
    useApp.getState().setTheme("dark")
    useApp.getState().setTheme("light")
    await Promise.resolve()
    expect(fake.calls).toHaveLength(1)
    fake.save = undefined
    release()
    await vi.waitFor(() => expect(fake.calls).toHaveLength(2))
    expect(fake.calls).toEqual([{ theme: "dark" }, { theme: "light" }])
    expect(fake.savedUI).toEqual({ theme: "light" })
  })

  it("retries a theme the engine refused while it was restoring", async () => {
    vi.useFakeTimers()
    let refuse = true
    fake.save = async () => {
      if (refuse) throw new Error("restoring")
    }
    useApp.getState().setTheme("dark")
    await vi.advanceTimersByTimeAsync(0)
    expect(fake.calls).toHaveLength(1)
    refuse = false
    await vi.advanceTimersByTimeAsync(2000)
    expect(fake.calls).toEqual([{ theme: "dark" }, { theme: "dark" }])
    expect(fake.savedUI).toEqual({ theme: "dark" })
    expect(useToasts.getState().toasts).toHaveLength(0)
  })

  it("says the theme was not saved once the retries run out", async () => {
    vi.useFakeTimers()
    fake.save = async () => {
      throw new Error("offline")
    }
    useApp.getState().setTheme("dark")
    await vi.advanceTimersByTimeAsync(20_000)
    expect(fake.calls).toHaveLength(5)
    expect(useApp.getState().theme).toBe("dark")
    expect(useToasts.getState().toasts.map((toast) => toast.message)).toEqual([
      "The theme was not saved. It applies in this window, but the next launch may use the previous one.",
    ])
  })

  it("a newer pick replaces a retry that has not run yet", async () => {
    vi.useFakeTimers()
    fake.save = async (ui) => {
      if (ui.theme === "dark") throw new Error("restoring")
    }
    useApp.getState().setTheme("dark")
    await vi.advanceTimersByTimeAsync(0)
    useApp.getState().setTheme("light")
    await vi.advanceTimersByTimeAsync(10_000)
    expect(fake.calls).toEqual([{ theme: "dark" }, { theme: "light" }])
    expect(useToasts.getState().toasts).toHaveLength(0)
  })

  it("keeps the newest theme retryable after queued choices fail to save", async () => {
    vi.useFakeTimers()
    let finishFirstSave!: () => void
    const firstSave = new Promise<void>((resolve) => { finishFirstSave = resolve })
    fake.save = () => firstSave
    const { setTheme } = useApp.getState()

    setTheme("dark")
    await vi.advanceTimersByTimeAsync(0)
    expect(fake.calls).toEqual([{ theme: "dark" }])
    setTheme("system")
    setTheme("light")
    fake.save = async () => { throw new Error("restoring") }
    finishFirstSave()
    await vi.advanceTimersByTimeAsync(0)
    expect(fake.calls.map(({ theme }) => theme)).toEqual(["dark", "light"])

    await vi.advanceTimersByTimeAsync(7000)
    expect(fake.calls.map(({ theme }) => theme)).toEqual([
      "dark", "light", "light", "light", "light",
    ])

    // Replace light just before its final retry. System's first failure must
    // leave it eligible for its own retry after the engine recovers.
    setTheme("system")
    await vi.advanceTimersByTimeAsync(1000)
    expect(fake.calls.slice(5)).toEqual([{ theme: "system" }])
    expect(fake.savedUI).toEqual({ theme: "dark" })

    fake.save = undefined
    await vi.advanceTimersByTimeAsync(1000)
    expect(fake.calls.slice(5)).toEqual([{ theme: "system" }, { theme: "system" }])
    expect(fake.savedUI).toEqual({ theme: "system" })
    expect(useToasts.getState().toasts).toHaveLength(0)
  })
})

describe("locale preference", () => {
  // Desktop binds a random loopback, so localStorage-only would forget the
  // language on every launch. The pin has to ride PUT /api/settings.
  it("writes the chrome language through settings so the next boot keeps it", async () => {
    useApp.getState().setLocale("zh")
    expect(useApp.getState().locale).toBe("zh")
    expect(document.documentElement.lang).toBe("zh-CN")
    await saved()
    expect(fake.savedUI).toEqual({ locale: "zh" })
  })

  it("applies a boot locale without rewriting settings", () => {
    useApp.getState().setLocale("zh", { persist: false })
    expect(useApp.getState().locale).toBe("zh")
    expect(fake.savedUI).toBeUndefined()
  })

  it("a language write does not resend the typeface or theme", async () => {
    useApp.getState().setAppearance({ font: "serif" }, { persist: false })
    useApp.getState().setTheme("dark", { persist: false })
    useApp.getState().setLocale("zh")
    await saved()
    expect(fake.savedUI).toEqual({ locale: "zh" })
  })
})

describe("appearance preference", () => {
  it("writes transcript mode through settings so the next boot keeps it", async () => {
    useApp.getState().setAppearance({ transcriptMode: "developer" })
    expect(useApp.getState().transcriptMode).toBe("developer")
    expect(document.documentElement.dataset.transcriptMode).toBe("developer")
    await saved()
    expect(fake.savedUI).toEqual({ transcript_mode: "developer" })
  })

  it("writes the typeface and conversation width through settings", async () => {
    useApp.getState().setAppearance({
      font: "serif",
      fontSize: "large",
      contentWidth: "full",
    })
    expect(useApp.getState().font).toBe("serif")
    expect(useApp.getState().fontSize).toBe("large")
    expect(useApp.getState().contentWidth).toBe("full")
    expect(document.documentElement.dataset.contentWidth).toBe("full")
    await saved()
    expect(fake.savedUI).toEqual({
      font: "serif",
      font_size: "large",
      content_width: "full",
    })
  })

  it("writes the named color set through settings so the next boot keeps it", async () => {
    useApp.getState().setAppearance({ palette: "fofa" })
    expect(useApp.getState().palette).toBe("fofa")
    expect(document.documentElement.dataset.palette).toBe("fofa")
    await saved()
    expect(fake.savedUI).toEqual({ palette: "fofa" })
  })

  it("sends the normalized value, not the raw pick", async () => {
    useApp.getState().setAppearance({ palette: "nope" as never })
    await saved()
    expect(fake.savedUI).toEqual({ palette: "zwai" })
  })

  it("applies boot chrome without rewriting settings", () => {
    useApp.getState().setAppearance({ font: "mono" }, { persist: false })
    expect(useApp.getState().font).toBe("mono")
    expect(fake.savedUI).toBeUndefined()
  })
})
