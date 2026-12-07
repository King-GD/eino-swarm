import { afterEach, describe, expect, it, vi } from "vitest"

import {
  SETTINGS_SAVE_DEBOUNCE_MS,
  SettingsPersist,
  persistPayload,
} from "./settings-persist"
import type { Settings } from "./types"
import { defaultSpeechSettings } from "./speech-types"

const base: Settings = {
  server: { addr: "127.0.0.1:1", open_browser: false },
  models: {
    default: "default",
    providers: [
      {
        id: "default",
        label: "Endpoint",
        base_url: "http://endpoint.invalid/v1",
        model: "",
        catalog: [],
        timeout_seconds: 300,
        has_api_key: false,
        ready: false,
      },
    ],
  },
  swarm: {
    max_concurrent: 1,
    agent_timeout_seconds: 1,
    max_turns: 1,
    manager_max_iterations: 1,
    progress_interval_seconds: 1,
    delta_coalesce_ms: 1,
    auto_title: true,
  },
  tools: {
    disabled: [],
    enabled: [],
    proxy: { http: "", https: "", no_proxy: "" },
    web_search_max_results: 8,
  },
  memory: {
    enabled: true,
    auto_review: true,
    char_limit: 1,
    entry_max: 1,
    review_max_iterations: 1,
    skills_index_max: 1,
    notifications: "on",
  },
  log: { level: "info" },
}

describe("persistPayload", () => {
  it("saves speech independently without overwriting unrelated model settings", () => {
    const speech = defaultSpeechSettings()
    speech.input.enabled = true
    speech.input.language = "zh"
    const patch = persistPayload({ ...base, speech }, undefined, base)
    expect(patch.speech).toEqual(speech)
    expect(patch.models).toBeUndefined()
    expect(patch.remote).toBeUndefined()
  })
  it("keeps the locale with the rest of the document", () => {
    const patch = persistPayload(base, "zh")
    expect(patch.memory).toEqual(base.memory)
    expect(patch.search).toEqual(base.search)
    expect(patch.ui).toEqual({
      locale: "zh",
      font: "system",
      ui_font_size: "medium",
      content_font: "ui",
      font_size: "ui",
      code_font: "mono",
      code_font_size: "content",
      content_width: "comfortable",
      transcript_mode: "user",
      palette: "zwai",
    })
  })

  it("keeps a search pin with the rest of the document", () => {
    const patch = persistPayload({
      ...base,
      search: {
        embedding: true,
        embedding_provider: "default",
        embedding_model: "named-embed",
      },
    })
    expect(patch.search).toEqual({
      embedding: true,
      embedding_provider: "default",
      embedding_model: "named-embed",
    })
    expect(patch.memory).toEqual(base.memory)
  })

  it("keeps a typeface already on the document", () => {
    const patch = persistPayload(
      {
        ...base,
        ui: {
          locale: "en",
          font: "serif",
          ui_font_size: "medium",
          content_font: "ui",
          font_size: "large",
          code_font: "mono",
          code_font_size: "content",
          content_width: "full",
          transcript_mode: "user",
          palette: "zwai",
        },
      },
      "zh",
    )
    expect(patch.ui).toEqual({
      locale: "zh",
      font: "serif",
      ui_font_size: "medium",
      content_font: "ui",
      font_size: "large",
      code_font: "mono",
      code_font_size: "content",
      content_width: "full",
      transcript_mode: "user",
      palette: "zwai",
    })
  })
})

describe("SettingsPersist", () => {
  afterEach(() => {
    vi.useRealTimers()
  })

  it("does not write until the debounce has elapsed", async () => {
    vi.useFakeTimers()
    const write = vi.fn().mockResolvedValue(undefined)
    const persist = new SettingsPersist(write, SETTINGS_SAVE_DEBOUNCE_MS, base)
    persist.schedule({ ...base, log: { level: "debug" } })
    expect(write).not.toHaveBeenCalled()
    await vi.advanceTimersByTimeAsync(SETTINGS_SAVE_DEBOUNCE_MS - 1)
    expect(write).not.toHaveBeenCalled()
    await vi.advanceTimersByTimeAsync(1)
    expect(write).toHaveBeenCalledTimes(1)
    expect(write.mock.calls[0][0].log).toEqual({ level: "debug" })
  })

  // Typing a URL or spinning a number must not rewrite config.yaml per key.
  it("coalesces edits into one write", async () => {
    vi.useFakeTimers()
    const write = vi.fn().mockResolvedValue(undefined)
    const persist = new SettingsPersist(write, SETTINGS_SAVE_DEBOUNCE_MS, base)
    persist.schedule({ ...base, swarm: { ...base.swarm, max_concurrent: 2 } })
    persist.schedule({ ...base, swarm: { ...base.swarm, max_concurrent: 3 } })
    await vi.advanceTimersByTimeAsync(SETTINGS_SAVE_DEBOUNCE_MS)
    expect(write).toHaveBeenCalledTimes(1)
    expect(write.mock.calls[0][0].swarm.max_concurrent).toBe(3)
  })

  it("flush writes the pending document immediately", async () => {
    vi.useFakeTimers()
    const write = vi.fn().mockResolvedValue(undefined)
    const persist = new SettingsPersist(write, SETTINGS_SAVE_DEBOUNCE_MS, base)
    persist.schedule({ ...base, log: { level: "warn" } })
    await persist.flush()
    expect(write).toHaveBeenCalledTimes(1)
    await vi.advanceTimersByTimeAsync(SETTINGS_SAVE_DEBOUNCE_MS)
    expect(write).toHaveBeenCalledTimes(1)
  })

  it("flush is a no-op when nothing is pending", async () => {
    const write = vi.fn().mockResolvedValue(undefined)
    const persist = new SettingsPersist(write, SETTINGS_SAVE_DEBOUNCE_MS, base)
    await persist.flush()
    expect(write).not.toHaveBeenCalled()
  })

  // Back to app must not drop the last keystrokes because the timer was killed.
  it("dispose without flush drops an unwritten edit", async () => {
    vi.useFakeTimers()
    const write = vi.fn().mockResolvedValue(undefined)
    const persist = new SettingsPersist(write, SETTINGS_SAVE_DEBOUNCE_MS, base)
    persist.schedule({ ...base, log: { level: "error" } })
    persist.dispose()
    await vi.advanceTimersByTimeAsync(SETTINGS_SAVE_DEBOUNCE_MS)
    expect(write).not.toHaveBeenCalled()
  })

  // A language click PUTs ui immediately; a still-pending swarm edit must
  // not flush the previous pin a beat later and undo it.
  it("uses the language at write time, not at the first keystroke", async () => {
    vi.useFakeTimers()
    const write = vi.fn().mockResolvedValue(undefined)
    const persist = new SettingsPersist(write, SETTINGS_SAVE_DEBOUNCE_MS, base)
    persist.schedule({ ...base, log: { level: "debug" } }, "en")
    persist.setLocale("zh")
    await persist.flush()
    expect(write).toHaveBeenCalledTimes(1)
    expect(write.mock.calls[0][0].ui).toEqual({
      locale: "zh",
      font: "system",
      ui_font_size: "medium",
      content_font: "ui",
      font_size: "ui",
      code_font: "mono",
      code_font_size: "content",
      content_width: "comfortable",
      transcript_mode: "user",
      palette: "zwai",
    })
    expect(write.mock.calls[0][0].log).toEqual({ level: "debug" })
  })

  it("a failed write does not block the next one", async () => {
    vi.useFakeTimers()
    const write = vi
      .fn()
      .mockRejectedValueOnce(new Error("disk full"))
      .mockResolvedValueOnce(undefined)
    const persist = new SettingsPersist(write, SETTINGS_SAVE_DEBOUNCE_MS, base)
    persist.schedule({ ...base, log: { level: "debug" } })
    await vi.advanceTimersByTimeAsync(SETTINGS_SAVE_DEBOUNCE_MS)
    await expect(persist.flush()).rejects.toThrow("disk full")
    persist.schedule({ ...base, log: { level: "warn" } })
    await vi.advanceTimersByTimeAsync(SETTINGS_SAVE_DEBOUNCE_MS)
    expect(write).toHaveBeenCalledTimes(2)
  })
})

it("reports only the latest draft, including failure and recovery", async () => {
  const write = vi.fn().mockResolvedValueOnce(undefined).mockRejectedValueOnce(new Error("offline")).mockResolvedValue(undefined)
  const persist = new SettingsPersist(write, 1000, base)
  const states: Array<string | undefined> = []
  persist.onStatus = state => states.push(state)
  const draft = (n: number) => ({ ...base, swarm: { ...base.swarm, max_concurrent: n } })
  persist.schedule(draft(2))
  const first = persist.flush()
  persist.schedule(draft(3))
  await first
  expect(states).toEqual(["saving", "saving"])
  await expect(persist.flush()).rejects.toThrow("offline")
  expect(states.at(-1)).toBe("failed")
  persist.schedule(draft(3))
  await persist.flush()
  expect(states.at(-1)).toBe("saved")
})

it("does not claim a save when the draft returned to the saved baseline", async () => {
  const write = vi.fn().mockResolvedValue(undefined)
  const persist = new SettingsPersist(write, 1000, base)
  const states: Array<string | undefined> = []
  persist.onStatus = state => states.push(state)
  persist.schedule(structuredClone(base))
  await persist.flush()
  expect(write).not.toHaveBeenCalled()
  expect(states).toEqual(["saving", undefined])
})

it("keeps a superseded failure from painting over the newest draft", async () => {
  let failFirst!: (reason: Error) => void
  const firstWrite = new Promise<unknown>((_, reject) => { failFirst = reject })
  const write = vi.fn().mockReturnValueOnce(firstWrite).mockResolvedValue(undefined)
  const persist = new SettingsPersist(write, 1000, base)
  const states: Array<string | undefined> = []
  persist.onStatus = state => states.push(state)
  const draft = (n: number) => ({ ...base, swarm: { ...base.swarm, max_concurrent: n } })
  persist.schedule(draft(2))
  const older = persist.flush()
  persist.schedule(draft(3))
  const newer = persist.flush()
  failFirst(new Error("offline"))
  await expect(older).rejects.toThrow("offline")
  await newer
  // The newer draft's write landed, so the stale failure never shows.
  expect(states).toEqual(["saving", "saving", "saved"])
})

it("stops reporting once the sheet is disposed", async () => {
  let finish!: () => void
  const write = vi.fn().mockReturnValue(new Promise<void>((done) => { finish = done }))
  const persist = new SettingsPersist(write, 1000, base)
  const states: Array<string | undefined> = []
  persist.onStatus = state => states.push(state)
  persist.schedule({ ...base, swarm: { ...base.swarm, max_concurrent: 2 } })
  const pending = persist.flush()
  persist.dispose()
  finish()
  await pending
  expect(states).toEqual(["saving"])
})
