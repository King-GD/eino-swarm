import { describe, expect, it, vi } from "vitest"
import { SettingsPersist, persistPayload } from "./settings-persist"
import { normalizeUISettings } from "./appearance"
import { defaultRemoteSettings, type Settings } from "./types"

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

const copy = () => structuredClone(base)
function pending() { let resolve!: () => void; const promise = new Promise<void>((done) => { resolve = done }); return { promise, resolve } }

describe("desktop saves preserve separately changed PC timeouts", () => {
  it("sends only the changed font section", () => {
    const draft = copy(); draft.ui = normalizeUISettings({ font: "serif" })
    expect(Object.keys(persistPayload(draft, undefined, base))).toEqual(["ui"])
  })
  it("omits untouched worker duration when another swarm field changes", () => {
    const draft = copy(); draft.swarm.max_concurrent = 2
    const patch = persistPayload(draft, undefined, base)
    expect(Object.keys(patch)).toEqual(["swarm"])
    expect(patch.swarm?.max_concurrent).toBe(2)
    expect(patch.swarm).not.toHaveProperty("agent_timeout_seconds")
  })

  it("saves an edited max completion tokens value for desktop and web", () => {
    const before = copy()
    before.swarm.max_completion_tokens = 16384
    const draft = structuredClone(before)
    draft.swarm.max_completion_tokens = 64000
    const patch = persistPayload(draft, undefined, before)
    expect(patch.swarm?.max_completion_tokens).toBe(64000)
    expect(patch.swarm).not.toHaveProperty("agent_timeout_seconds")
  })
  it("saves only the edited answer-check choice", () => {
    const before = copy()
    before.swarm.schedule_answer_check = true
    before.swarm.schedule_answer_model = "auto"
    const draft = structuredClone(before)
    draft.swarm.schedule_answer_check = false
    const patch = persistPayload(draft, undefined, before)
    expect(patch.swarm?.schedule_answer_check).toBe(false)
    expect(patch.swarm).not.toHaveProperty("schedule_answer_model")
  })
  it("compares provider duration by ID while labels and order change", () => {
    const before = copy(); before.models.providers[0].first_byte_timeout_seconds = 30
    before.models.providers.push({ ...before.models.providers[0], id: "second", timeout_seconds: 90, first_byte_timeout_seconds: 12 })
    const draft = structuredClone(before); draft.models.providers.reverse(); draft.models.providers[1].label = "Renamed"
    const patch = persistPayload(draft, undefined, before)
    expect(patch.models?.providers.map((p) => p.id)).toEqual(["second", "default"])
    for (const p of patch.models!.providers) {
      expect(p).not.toHaveProperty("timeout_seconds"); expect(p).not.toHaveProperty("first_byte_timeout_seconds")
    }
  })
  it("retains explicit duration edits and a new provider's own duration", () => {
    const draft = copy(); draft.swarm.agent_timeout_seconds = 72
    draft.models.providers[0].timeout_seconds = 91
    draft.models.providers[0].first_byte_timeout_seconds = 19
    draft.models.providers.push({ ...draft.models.providers[0], id: "new" })
    const patch = persistPayload(draft, undefined, base)
    expect(patch.swarm?.agent_timeout_seconds).toBe(72)
    expect(patch.models?.providers[0]).toMatchObject({ timeout_seconds: 91, first_byte_timeout_seconds: 19 })
    expect(patch.models?.providers[1]).toMatchObject({ id: "new", timeout_seconds: 91, first_byte_timeout_seconds: 19 })
  })
  it("submits only changed local model budgets, including an explicit reset", () => {
    const before = copy()
    before.model_timeouts = { first_byte_timeout_seconds: 60, stream_idle_timeout_seconds: 300 }
    const draft = structuredClone(before)
    draft.log.level = "debug"
    expect(persistPayload(draft, undefined, before)).toEqual({ log: { level: "debug" } })
    draft.model_timeouts!.first_byte_timeout_seconds = 0
    expect(persistPayload(draft, undefined, before)).toEqual({
      log: { level: "debug" },
      model_timeouts: { first_byte_timeout_seconds: 0 },
    })
  })
  it("computes queued B-to-A reversion after the successful B write", async () => {
    const hold = pending(); const write = vi.fn().mockReturnValueOnce(hold.promise).mockResolvedValue(undefined)
    const persist = new SettingsPersist(write, 400, base)
    const b = copy(); b.log.level = "debug"
    persist.schedule(b); const first = persist.flush(); await Promise.resolve()
    persist.schedule(copy()); const second = persist.flush()
    hold.resolve(); await first; await second
    expect(write).toHaveBeenCalledTimes(2)
    expect(write.mock.calls[1][0]).toEqual({ log: { level: "info" } })
  })
  it("a failed write does not advance the dirty baseline", async () => {
    const write = vi.fn().mockRejectedValueOnce(new Error("disk full")).mockResolvedValue(undefined)
    const persist = new SettingsPersist(write, 400, base)
    const b = copy(); b.swarm.agent_timeout_seconds = 72
    persist.schedule(b); await expect(persist.flush()).rejects.toThrow("disk full")
    persist.schedule(b); await persist.flush()
    expect(write).toHaveBeenCalledTimes(2)
    expect(write.mock.calls[1][0]).toEqual(write.mock.calls[0][0])
    expect(write.mock.calls[1][0].swarm.agent_timeout_seconds).toBe(72)
  })
  it("uses the submitted draft, not concurrent values from a server response", async () => {
    const response = copy(); response.swarm.agent_timeout_seconds = 73
    const write = vi.fn().mockResolvedValue(response); const persist = new SettingsPersist(write, 400, base)
    const b = copy(); b.log.level = "debug"; persist.schedule(b); await persist.flush()
    const c = structuredClone(b); c.personality = { instructions: "brief" }; persist.schedule(c); await persist.flush()
    expect(write.mock.calls[1][0]).toEqual({ personality: { instructions: "brief" } })
  })
  it("never writes before an initial settings baseline was loaded", async () => {
    const write = vi.fn().mockResolvedValue(undefined); const persist = new SettingsPersist(write)
    const draft = copy(); draft.log.level = "debug"; persist.schedule(draft); await persist.flush()
    expect(write).not.toHaveBeenCalled()
  })
  it("keeps the submitted locale baseline when a later locale is queued mid-write", async () => {
    const hold = pending(); const write = vi.fn().mockReturnValueOnce(hold.promise).mockResolvedValue(undefined)
    const persist = new SettingsPersist(write, 400, base)
    const draft = copy(); draft.log.level = "debug"
    persist.schedule(draft, "en"); const first = persist.flush(); await Promise.resolve()
    persist.setLocale("zh"); persist.schedule(draft); const second = persist.flush()
    hold.resolve(); await first; await second
    expect(write.mock.calls[0][0].ui.locale).toBe("en")
    expect(write.mock.calls[1][0]).toEqual({ ui: expect.objectContaining({ locale: "zh" }) })
  })

})


describe("server-owned account settings", () => {
  it("adopts only confirmed remote state without writing it again or accepting unrelated draft fields", async () => {
    const write = vi.fn().mockResolvedValue(undefined)
    const loaded = copy(); loaded.remote = defaultRemoteSettings({ hub_url: "https://gateway.example", enabled: false })
    const persist = new SettingsPersist(write, 400, loaded)
    const remote = { ...loaded.remote, enabled: true, auth_mode: "account" as const }
    persist.acceptRemote(remote)
    const draft = { ...loaded, remote, log: { level: "debug" } }
    persist.schedule(draft); await persist.flush()
    expect(write).toHaveBeenCalledOnce()
    expect(write.mock.calls[0][0]).toEqual({ log: { level: "debug" } })
    const changed = structuredClone(draft); changed.models.providers[0].label = "My endpoint"
    persist.schedule(changed); await persist.flush()
    expect(write.mock.calls[1][0]).toHaveProperty("models")
    expect(write.mock.calls[1][0]).not.toHaveProperty("remote")
    persist.dispose()
  })
})

describe.each(["auto_dream", "relevant_context"] as const)("project memory preference %s", (key) => {
  it("omits an untouched switch when saving another memory setting", () => {
    const before = copy()
    before.memory[key] = true
    const draft = structuredClone(before)
    draft.memory.char_limit = 200
    const patch = persistPayload(draft, undefined, before)
    expect(patch.memory?.char_limit).toBe(200)
    expect(patch.memory).not.toHaveProperty(key)
    draft.memory[key] = false
    expect(persistPayload(draft, undefined, before).memory?.[key]).toBe(false)
  })
})
