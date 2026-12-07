import { act, fireEvent, render, screen, waitFor, within } from "@testing-library/react"
import userEvent from "@testing-library/user-event"
import { beforeEach, describe, expect, it, vi } from "vitest"

import { SettingsDialog } from "./settings-dialog"
import { ToastStack } from "./toast-stack"
import { defaultAppearance } from "@/lib/appearance"
import { defaultSpeechSettings } from "@/lib/speech-types"
import { defaultRemoteSettings, type Meta, type RemoteStatus, type Settings } from "@/lib/types"
import { useApp } from "@/store/app"
import { gatewayVoicePolicy } from "@/test/gateway-policy"

class ResizeObserverStub {
  observe() {}
  unobserve() {}
  disconnect() {}
}
vi.stubGlobal("ResizeObserver", ResizeObserverStub)

// These cases verify Settings persistence. Capability discovery has a separate
// lifecycle and must not be mistaken for speech-model discovery.
vi.mock("@/lib/refresh-capabilities", () => ({ refreshCapabilities: vi.fn(async () => {}) }))

vi.mock("@/lib/api", () => ({
  api: {
    settings: vi.fn(),
    tools: vi.fn(),
    saveSettings: vi.fn(),
    mcpServers: vi.fn(),
    mcpPolicy: vi.fn(),
    remoteStatus: vi.fn(),
    remoteOffer: vi.fn(),
    saveRemoteToken: vi.fn(),
    remoteBindings: vi.fn(),
    revokeRemoteBinding: vi.fn(),
    startRemoteLogin: vi.fn(),
    cancelRemoteLogin: vi.fn(),
  },
}))

const { api } = await import("@/lib/api")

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

function dialogNode(props: Partial<Parameters<typeof SettingsDialog>[0]> = {}) {
  return (
    <>
      <ToastStack />
      <SettingsDialog
        open
        theme="system"
        locale="system"
        appearance={defaultAppearance()}
        onOpenChange={vi.fn()}
        onThemeChange={vi.fn()}
        onLocaleChange={vi.fn()}
        onAppearanceChange={vi.fn()}
        onSaved={vi.fn()}
        {...props}
      />
    </>
  )
}

function renderDialog(props: Partial<Parameters<typeof SettingsDialog>[0]> = {}) {
  return render(dialogNode(props))
}

function activePanel() {
  return document.querySelector('[role="tabpanel"][data-state="active"]')
}

/** The rail's save notice. One element owns every save state. */
function saveNotice() {
  const node = document.querySelector<HTMLElement>(".settings-save-status")
  if (!node) throw new Error("save notice missing")
  return node
}

async function waitSettingsLoaded() {
  await waitFor(() =>
    expect(screen.getByRole("heading", { name: "General" })).toBeVisible(),
  )
}

beforeEach(() => {
  vi.mocked(api.startRemoteLogin).mockReset()
  vi.mocked(api.settings).mockReset()
  vi.mocked(api.settings).mockResolvedValue(base)
  vi.mocked(api.tools).mockResolvedValue({ catalog: [], enabled: [] })
  vi.mocked(api.mcpServers).mockResolvedValue([])
  vi.mocked(api.mcpPolicy).mockResolvedValue(5)
  vi.mocked(api.saveSettings).mockReset()
  vi.mocked(api.saveSettings).mockResolvedValue(base)
  vi.mocked(api.remoteStatus).mockResolvedValue({
    enabled: false,
    hub_url: "",
    has_token: false,
    online: false,
  })
  vi.mocked(api.remoteBindings).mockResolvedValue([])
  useApp.setState({ meta: { product_mode: "local" } as Meta })
})

describe("Settings dialog", () => {
  it.each([
    ["signed out without a profile", undefined],
    ["signed in with a retained profile", { state: "ready", models: 1, profile: { presentation: "full" } }],
  ] as const)("keeps voice parameters without model configuration for a managed account when %s", async (_label, account_models) => {
    const speech = defaultSpeechSettings()
    speech.input = { ...speech.input, source: "custom", base_url: "http://private-speech.invalid/v1", model: "private-speech-model", has_api_key: true }
    speech.output = { ...speech.output, source: "custom", base_url: "http://private-speech.invalid/v1", has_api_key: true }
    const model_policy = gatewayVoicePolicy()
    vi.mocked(api.settings).mockResolvedValue({ ...base, speech, model_policy })
    useApp.setState({ meta: { product_mode: "fofa", account_models, model_policy } as Meta })
    renderDialog({ initialSection: "speech" })
    await screen.findByRole("switch", { name: "Voice input" })
    expect(screen.getByRole("group", { name: "Voice input" })).toBeVisible()
    expect(screen.queryByRole("tab", { name: "Speech" })).toBeNull()
    expect(within(screen.getByRole("group", { name: "Voice input" })).queryByTestId("account-models-card")).toBeNull()
    expect(screen.queryByRole("heading", { name: "Read aloud" })).toBeNull()
    expect(screen.queryByRole("button", { name: "Add a provider" })).toBeNull()
    expect(screen.queryByRole("combobox", { name: "Model list" })).toBeNull()
    expect(screen.queryByLabelText("API base URL")).toBeNull()
    expect(screen.queryByLabelText("API key")).toBeNull()
    expect(screen.queryByDisplayValue("private-speech-model")).toBeNull()
  })

  it("keeps Models and personal providers available for a configurable Gateway account", async () => {
    const model_policy = gatewayVoicePolicy(true)
    vi.mocked(api.settings).mockResolvedValue({ ...base, model_policy })
    useApp.setState({ meta: { product_mode: "fofa", model_policy } as Meta })
    renderDialog({ initialSection: "models" })
    await screen.findByRole("heading", { name: "Models", level: 2 })
    expect(screen.getByRole("button", { name: "Add a provider" })).toBeVisible()
    expect(screen.getByRole("switch", { name: "Voice input" })).toBeVisible()
    expect(screen.queryByRole("tab", { name: "Speech" })).toBeNull()
  })

  it("saves voice switches from Models without rewriting the model configuration", async () => {
    useApp.setState({ meta: { product_mode: "local" } as Meta })
    renderDialog({ initialSection: "models" })
    await screen.findByRole("switch", { name: "Voice input" })
    expect(screen.getByRole("group", { name: "Voice input" })).toBeVisible()
    expect(screen.queryByRole("tab", { name: "Speech" })).toBeNull()
    fireEvent.click(screen.getByRole("switch", { name: "Voice input" }))
    await waitFor(() => expect(api.saveSettings).toHaveBeenCalled())
    const patch = vi.mocked(api.saveSettings).mock.lastCall![0]
    expect(patch.speech?.input.enabled).toBe(true)
    expect(patch.speech?.output.enabled).toBe(false)
    expect(patch.models).toBeUndefined()
  })

  it.each(["voice", "tts", "语音"])("opens Models when settings search matches %s", async (query) => {
    useApp.setState({ meta: { product_mode: "local" } as Meta })
    renderDialog()
    await waitSettingsLoaded()
    fireEvent.change(screen.getByLabelText("Search settings"), { target: { value: query } })
    expect(await screen.findByRole("tab", { name: "Models" })).toHaveAttribute("aria-selected", "true")
    expect(screen.getByRole("switch", { name: "Voice input" })).toBeVisible()
    expect(screen.queryByRole("tab", { name: "Speech" })).toBeNull()
    fireEvent.change(screen.getByLabelText("Search settings"), { target: { value: "" } })
    expect(screen.getByRole("tab", { name: "Models" })).toHaveAttribute("aria-selected", "true")
  })

  it("flushes voice edits before discovery and closing Models while preserving saved secrets", async () => {
    const speech = defaultSpeechSettings()
    speech.input.has_api_key = true
    speech.output.has_api_key = true
    speech.input.enabled = true
    speech.output.enabled = true
    vi.mocked(api.settings).mockResolvedValue({ ...base, speech })
    useApp.setState({ meta: { product_mode: "local" } as Meta })
    const onOpenChange = vi.fn()
    let finishSave!: (value: Settings) => void
    vi.mocked(api.saveSettings).mockReturnValueOnce(new Promise((done) => { finishSave = done }))
    const fetcher = vi.spyOn(globalThis, "fetch").mockResolvedValue(new Response(JSON.stringify({ models: ["voice-model"] })))
    try {
      renderDialog({ initialSection: "models", onOpenChange })
      fireEvent.click(await screen.findByRole("button", { name: "Configure Voice input" }))
      const input = within(screen.getByRole("group", { name: "Voice input" }))
      fireEvent.change(input.getByLabelText("API base URL"), { target: { value: "http://speech.invalid/v1" } })
      fireEvent.click(input.getByRole("button", { name: "Discover models" }))
      await waitFor(() => expect(api.saveSettings).toHaveBeenCalledOnce())
      expect(fetcher).not.toHaveBeenCalled()
      expect(vi.mocked(api.saveSettings).mock.lastCall![0].speech?.input.api_key).toBeUndefined()
      expect(vi.mocked(api.saveSettings).mock.lastCall![0].speech?.output.api_key).toBeUndefined()
      await act(async () => { finishSave(base) })
      await waitFor(() => expect(fetcher).toHaveBeenCalledOnce())
      expect(fetcher.mock.calls[0][0]).toBe("/api/audio/models")
      vi.mocked(api.saveSettings).mockReturnValueOnce(new Promise((done) => { finishSave = done }))
      fireEvent.click(screen.getByRole("button", { name: "Configure Voice input" }))
      fireEvent.click(screen.getByRole("button", { name: "Configure Read aloud" }))
      fireEvent.change(screen.getByLabelText("Default voice ID"), { target: { value: "speaker" } })
      fireEvent.change(screen.getByLabelText("Chinese voice ID"), { target: { value: "chinese-speaker" } })
      fireEvent.change(screen.getByLabelText("English voice ID"), { target: { value: "english-speaker" } })
      fireEvent.click(screen.getByRole("button", { name: "Configure Read aloud" }))
      fireEvent.click(screen.getByRole("button", { name: "Back to app" }))
      await waitFor(() => expect(api.saveSettings).toHaveBeenCalledTimes(2))
      expect(onOpenChange).not.toHaveBeenCalled()
      const patch = vi.mocked(api.saveSettings).mock.lastCall![0]
      expect(patch.speech?.output).toMatchObject({ voice: "speaker", voice_zh: "chinese-speaker", voice_en: "english-speaker" })
      expect(patch.speech?.input.has_api_key).toBe(true)
      expect(patch.speech?.input.api_key).toBeUndefined()
      expect(patch.speech?.output.api_key).toBeUndefined()
      expect(patch.models).toBeUndefined()
      await act(async () => { finishSave(base) })
      await waitFor(() => expect(onOpenChange).toHaveBeenCalledWith(false))
    } finally { fetcher.mockRestore() }
  })

  it("saves gateway voice opt-out from its drawer", async () => {
    const model_policy = gatewayVoicePolicy()
    vi.mocked(api.settings).mockResolvedValue({ ...base, model_policy })
    const speech = defaultSpeechSettings()
    useApp.setState({ meta: { product_mode: "fofa", model_policy, speech: {
      ...speech, execution: "gateway",
      input: { ...speech.input, execution: "gateway", model: "recognizer", label: "Voice input", enabled: true, ready: true },
      output: { ...speech.output, ready: false, label: "" },
    } } as unknown as Meta })
    renderDialog({ initialSection: "speech" })
    await screen.findByRole("switch", { name: "Voice input" })
    fireEvent.click(screen.getByRole("switch", { name: "Voice input" }))
    await waitFor(() => expect(api.saveSettings).toHaveBeenCalled())
    const patch = vi.mocked(api.saveSettings).mock.lastCall![0]
    expect(patch.speech?.input.gateway_disabled).toBe(true)
    expect(patch.speech?.output.gateway_disabled).toBeUndefined()
    expect(patch.models).toBeUndefined()
  })

  it("withholds Gateway voice controls until its capabilities are verified", async () => {
    useApp.setState({ meta: { product_mode: "fofa" } as Meta })
    renderDialog({ initialSection: "speech" })
    await screen.findByRole("tab", { name: "General" })
    expect(screen.queryByRole("tab", { name: "Speech" })).toBeNull()
    expect(screen.queryByRole("heading", { name: "Voice input" })).toBeNull()
    expect(api.saveSettings).not.toHaveBeenCalled()
  })

  it("drains an earlier save before account login and does not rewrite enabled account settings", async () => {
    const loaded = structuredClone(base)
    loaded.remote = defaultRemoteSettings({ enabled: false, auth_mode: "independent", hub_url: "https://gateway.example" })
    const status: RemoteStatus = { ...loaded.remote, online: false, has_token: false, login_available: true }
    const pending: RemoteStatus = { ...status, enabled: true, auth_mode: "account", login: { state: "authorization_pending", user_code: "NEW1-0000-0000-0000" } }
    vi.mocked(api.settings).mockResolvedValue(loaded)
    vi.mocked(api.remoteStatus).mockResolvedValue(status)
    vi.mocked(api.startRemoteLogin).mockResolvedValue(pending)
    let finish!: (value: Settings) => void
    vi.mocked(api.saveSettings).mockReturnValueOnce(new Promise<Settings>((done) => { finish = done }))
    const onOpenChange = vi.fn()
    renderDialog({ initialSection: "personality", onOpenChange })
    fireEvent.change(await screen.findByLabelText("Personal preferences"), { target: { value: "Keep this pending edit" } })
    fireEvent.click(screen.getByRole("tab", { name: "Phone" }))
    const login = await screen.findByRole("button", { name: "Sign in" })
    await waitFor(() => expect(login).toBeEnabled())
    fireEvent.click(login)
    await waitFor(() => expect(api.saveSettings).toHaveBeenCalledOnce())
    expect(api.startRemoteLogin).not.toHaveBeenCalled()
    fireEvent.click(screen.getByRole("button", { name: "Back to app" }))
    expect(onOpenChange).not.toHaveBeenCalledWith(false)
    vi.mocked(api.remoteStatus).mockResolvedValue(pending)
    await act(async () => { finish(loaded) })
    await screen.findByText("NEW1-0000-0000-0000")
    expect(api.startRemoteLogin).toHaveBeenCalledWith(false, true)
    expect(api.saveSettings).toHaveBeenCalledOnce()
    fireEvent.click(screen.getByRole("tab", { name: "Personality" }))
    fireEvent.change(await screen.findByLabelText("Personal preferences"), { target: { value: "Next independent edit" } })
    await waitFor(() => expect(api.saveSettings).toHaveBeenCalledTimes(2))
    expect(vi.mocked(api.saveSettings).mock.calls[1][0]).not.toHaveProperty("remote")
    expect(api.startRemoteLogin).toHaveBeenCalledOnce()
  })

  it("waits for an account operation before a new open loads and never applies its old-scope reply", async () => {
    const loaded = structuredClone(base)
    loaded.remote = defaultRemoteSettings({ enabled: false, hub_url: "https://first.example", auth_mode: "independent" })
    const newer = { ...loaded, remote: { ...loaded.remote, hub_url: "https://next.example" } }
    const initial: RemoteStatus = { ...loaded.remote, online: false, has_token: false, login_available: true }
    vi.mocked(api.settings).mockResolvedValueOnce(loaded).mockResolvedValue(newer)
    vi.mocked(api.remoteStatus).mockResolvedValue(initial)
    let finish!: (value: RemoteStatus) => void
    vi.mocked(api.startRemoteLogin).mockReturnValue(new Promise<RemoteStatus>((done) => { finish = done }))
    const ui = renderDialog({ initialSection: "remote" })
    const login = await screen.findByRole("button", { name: "Sign in" })
    await waitFor(() => expect(login).toBeEnabled())
    fireEvent.click(login)
    await waitFor(() => expect(api.startRemoteLogin).toHaveBeenCalledOnce())
    ui.rerender(dialogNode({ open: false }))
    ui.rerender(dialogNode({ open: true, initialSection: "personality" }))
    expect(api.settings).toHaveBeenCalledTimes(1)
    await act(async () => {
      finish({ ...initial, enabled: true, auth_mode: "account", login: { state: "authorization_pending", user_code: "OLD-SCOPE-REPLY" } })
    })
    await screen.findByLabelText("Personal preferences")
    expect(api.settings).toHaveBeenCalledTimes(2)
    vi.mocked(api.remoteStatus).mockResolvedValue({ ...initial, hub_url: "https://next.example" })
    fireEvent.click(screen.getByRole("tab", { name: "Phone" }))
    expect(screen.queryByText("https://next.example", { exact: true })).not.toBeInTheDocument()
    expect(screen.queryByText("Configured server")).not.toBeInTheDocument()
    expect(screen.queryByText("OLD-SCOPE-REPLY")).not.toBeInTheDocument()
    expect(api.saveSettings).not.toHaveBeenCalled()
  })

  it("offers remote-only recovery when start and its settings acknowledgement both fail", async () => {
    const loaded = structuredClone(base)
    loaded.remote = defaultRemoteSettings({ enabled: false, auth_mode: "independent", hub_url: "https://gateway.example" })
    const enabled = { ...loaded, remote: { ...loaded.remote, enabled: true, auth_mode: "account" as const } }
    vi.mocked(api.settings).mockResolvedValueOnce(loaded).mockRejectedValueOnce(new Error("fixture status unavailable")).mockResolvedValue(enabled)
    vi.mocked(api.remoteStatus).mockResolvedValue({ ...loaded.remote, online: false, has_token: false, login_available: true })
    vi.mocked(api.startRemoteLogin).mockRejectedValue(new Error("fixture start acknowledgement lost"))
    renderDialog({ initialSection: "remote" })
    const login = await screen.findByRole("button", { name: "Sign in" })
    await waitFor(() => expect(login).toBeEnabled())
    fireEvent.click(login)
    const retry = await screen.findByRole("button", { name: "Reload account settings" })
    expect(screen.queryByRole("button", { name: "Sign in" })).not.toBeInTheDocument()
    vi.mocked(api.remoteStatus).mockResolvedValue({ ...enabled.remote, online: false, has_token: false, login_available: true, login: { state: "signed_out" } })
    fireEvent.click(retry)
    await waitFor(() => expect(screen.getByRole("button", { name: "Sign in" })).toBeEnabled())
    expect(api.settings).toHaveBeenCalledTimes(3)
    expect(api.startRemoteLogin).toHaveBeenCalledOnce()
    expect(api.saveSettings).not.toHaveBeenCalled()
  })

  it.each(["pending", "in-flight", "failed"])("drains %s recovery edits before adopting the saved account", async (phase) => {
    const loaded = structuredClone(base)
    loaded.remote = defaultRemoteSettings({ enabled: false, auth_mode: "independent", hub_url: "https://gateway.example" })
    const enabled = { ...loaded, remote: { ...loaded.remote, enabled: true, auth_mode: "account" as const } }
    vi.mocked(api.settings).mockResolvedValueOnce(loaded).mockRejectedValueOnce(new Error("fixture settings unavailable")).mockResolvedValue(enabled)
    vi.mocked(api.remoteStatus).mockResolvedValue({ ...loaded.remote, online: false, has_token: false, login_available: true })
    vi.mocked(api.startRemoteLogin).mockRejectedValue(new Error("fixture start acknowledgement lost"))
    let finish!: (value: Settings) => void
    let fail!: (reason: Error) => void
    vi.mocked(api.saveSettings).mockReturnValueOnce(new Promise<Settings>((done, reject) => { finish = done; fail = reject }))
    renderDialog({ initialSection: "remote" })
    const login = await screen.findByRole("button", { name: "Sign in" })
    await waitFor(() => expect(login).toBeEnabled())
    fireEvent.click(login)
    await screen.findByRole("button", { name: "Reload account settings" })
    fireEvent.click(screen.getByRole("tab", { name: "Personality" }))
    fireEvent.change(await screen.findByLabelText("Personal preferences"), { target: { value: "Keep this independent edit" } })
    if (phase === "in-flight") await waitFor(() => expect(api.saveSettings).toHaveBeenCalledOnce())
    fireEvent.click(screen.getByRole("tab", { name: "Phone" }))
    vi.mocked(api.remoteStatus).mockResolvedValue({ ...enabled.remote, online: false, has_token: false, login_available: true, login: { state: "signed_out" } })
    fireEvent.click(await screen.findByRole("button", { name: "Reload account settings" }))
    await waitFor(() => expect(api.saveSettings).toHaveBeenCalledOnce())
    expect(api.settings).toHaveBeenCalledTimes(2)
    expect(vi.mocked(api.saveSettings).mock.calls[0][0]).not.toHaveProperty("remote")
    await act(async () => {
      if (phase === "failed") fail(new Error("fixture independent save unavailable"))
      else finish(loaded)
    })
    await waitFor(() => expect(api.settings).toHaveBeenCalledTimes(3))
    await waitFor(() => expect(screen.getByRole("button", { name: "Sign in" })).toBeEnabled())
    fireEvent.click(screen.getByRole("tab", { name: "Personality" }))
    expect(await screen.findByLabelText("Personal preferences")).toHaveValue("Keep this independent edit")
    fireEvent.change(await screen.findByLabelText("Personal preferences"), { target: { value: "Next edit retains account" } })
    await waitFor(() => expect(api.saveSettings).toHaveBeenCalledTimes(2))
    expect(vi.mocked(api.saveSettings).mock.calls[1][0]).not.toHaveProperty("remote")
    expect(api.startRemoteLogin).toHaveBeenCalledOnce()
  })

  it("adopts saved remote state when account enabling succeeded but login start failed", async () => {
    const loaded = structuredClone(base)
    loaded.remote = defaultRemoteSettings({ enabled: false, auth_mode: "independent", hub_url: "https://gateway.example" })
    const enabled = { ...loaded, remote: { ...loaded.remote, enabled: true, auth_mode: "account" as const } }
    vi.mocked(api.settings).mockResolvedValueOnce(loaded).mockResolvedValue(enabled)
    vi.mocked(api.remoteStatus).mockResolvedValue({ ...loaded.remote, online: false, has_token: false, login_available: true })
    vi.mocked(api.startRemoteLogin).mockImplementation(async () => {
      vi.mocked(api.remoteStatus).mockResolvedValue({ ...enabled.remote, online: false, has_token: false, login_available: true, login: { state: "error", error_code: "device_conflict" } })
      throw new Error("fixture login start refused")
    })
    renderDialog({ initialSection: "remote" })
    const login = await screen.findByRole("button", { name: "Sign in" })
    await waitFor(() => expect(login).toBeEnabled())
    fireEvent.click(login)
    await waitFor(() => expect(api.settings).toHaveBeenCalledTimes(2))
    fireEvent.click(screen.getByRole("tab", { name: "Personality" }))
    fireEvent.change(await screen.findByLabelText("Personal preferences"), { target: { value: "Do not undo the saved account mode" } })
    await waitFor(() => expect(api.saveSettings).toHaveBeenCalledOnce())
    expect(vi.mocked(api.saveSettings).mock.calls[0][0]).not.toHaveProperty("remote")
  })

  it("seeds the loaded draft and ignores unrelated phone values in save replies", async () => {
    const phone = structuredClone(base); phone.swarm.agent_timeout_seconds = 73
    vi.mocked(api.saveSettings).mockResolvedValue(phone)
    renderDialog(); await waitSettingsLoaded()
    const user = userEvent.setup()
    await user.click(screen.getByRole("tab", { name: "Personality" }))
    const box = await screen.findByLabelText("Personal preferences")
    fireEvent.change(box, { target: { value: "first preference" } })
    await waitFor(() => expect(api.saveSettings).toHaveBeenCalledTimes(1))
    expect(vi.mocked(api.saveSettings).mock.calls[0][0]).toEqual({ personality: expect.any(Object) })
    fireEvent.change(box, { target: { value: "second preference" } })
    await waitFor(() => expect(api.saveSettings).toHaveBeenCalledTimes(2))
    expect(vi.mocked(api.saveSettings).mock.calls[1][0]).toEqual({ personality: expect.any(Object) })
  })

  it("does not let an older open's late load replace its new baseline", async () => {
    let resolve!: (value: Settings) => void
    const old = new Promise<Settings>((done) => { resolve = done })
    const newer = structuredClone(base); newer.swarm.agent_timeout_seconds = 73
    vi.mocked(api.settings).mockReturnValueOnce(old).mockResolvedValueOnce(newer)
    const ui = renderDialog()
    await waitFor(() => expect(api.settings).toHaveBeenCalledTimes(1))
    ui.rerender(dialogNode({ open: false }))
    ui.rerender(dialogNode({ open: true, initialSection: "swarm" }))
    expect(await screen.findByLabelText("Sub-agent timeout (seconds)")).toHaveValue(73)
    resolve(base); await Promise.resolve()
    expect(screen.getByLabelText("Sub-agent timeout (seconds)")).toHaveValue(73)
    fireEvent.change(screen.getByLabelText("Sub-agents at once"), { target: { value: "2" } })
    await waitFor(() => expect(api.saveSettings).toHaveBeenCalled())
    expect(vi.mocked(api.saveSettings).mock.calls.at(-1)?.[0].swarm).not.toHaveProperty("agent_timeout_seconds")
  })

  it("waits for an earlier write before reopening and ignores its stale close", async () => {
    let finish!: (value: Settings) => void
    vi.mocked(api.saveSettings).mockReturnValueOnce(new Promise<Settings>((done) => { finish = done }))
    const newer = structuredClone(base); newer.swarm.agent_timeout_seconds = 73
    vi.mocked(api.settings).mockResolvedValueOnce(base).mockResolvedValueOnce(newer)
    const onOpenChange = vi.fn(); const ui = renderDialog({ onOpenChange })
    await waitSettingsLoaded(); const user = userEvent.setup()
    await user.click(screen.getByRole("tab", { name: "Personality" }))
    fireEvent.change(await screen.findByLabelText("Personal preferences"), { target: { value: "pending preference" } })
    await user.click(screen.getByRole("button", { name: "Back to app" }))
    await waitFor(() => expect(api.saveSettings).toHaveBeenCalledTimes(1))
    ui.rerender(dialogNode({ open: false, onOpenChange }))
    ui.rerender(dialogNode({ open: true, initialSection: "swarm", onOpenChange }))
    expect(api.settings).toHaveBeenCalledTimes(1)
    finish(base)
    expect(await screen.findByLabelText("Sub-agent timeout (seconds)")).toHaveValue(73)
    expect(onOpenChange).not.toHaveBeenCalledWith(false)
  })

  it("opens on General, the same first page as everyone else", async () => {
    renderDialog()
    await waitSettingsLoaded()
    expect(screen.getByRole("tab", { name: "General" })).toHaveAttribute(
      "aria-selected",
      "true",
    )
    expect(screen.getByRole("heading", { name: "General" })).toBeVisible()
    expect(screen.getByLabelText("Conversation width")).toBeVisible()
    expect(
      screen.queryByRole("button", { name: "Add a provider" }),
    ).not.toBeInTheDocument()
  })

  it("still shows General when the landing id is empty", async () => {
    renderDialog({ initialSection: "" as "general" })
    await waitSettingsLoaded()
    expect(screen.getByRole("tab", { name: "General" })).toHaveAttribute(
      "aria-selected",
      "true",
    )
    expect(screen.getByRole("heading", { name: "General" })).toBeVisible()
  })

  it("opens on Models when the caller was already on providers", async () => {
    renderDialog({ initialSection: "models" })
    await waitFor(() =>
      expect(
        screen.getByRole("button", { name: "Add a provider" }),
      ).toBeInTheDocument(),
    )
    expect(screen.getByRole("tab", { name: "Models" })).toHaveAttribute(
      "data-state",
      "active",
    )
  })

  // The Add-a-provider outline sits on the last pixel of the Models
  // scrollport. overflow-y-auto leaves TabsContent's overflow-hidden in
  // place, and with no bottom padding the 1px border is clipped.
  // Swarm used to skip the scrollport, so Save left the window.
  it("keeps MCP connections on the Tools page", async () => {
    const user = userEvent.setup()
    renderDialog()
    await waitSettingsLoaded()
    expect(screen.queryByRole("tab", { name: "MCP" })).toBeNull()
    await user.click(screen.getByRole("tab", { name: "Tools" }))
    expect(await screen.findByRole("heading", { name: "Tools" })).toBeVisible()
    expect(screen.getByRole("tab", { name: "Built-in" })).toHaveAttribute("aria-selected", "true")
    expect(screen.queryByRole("button", { name: "Add server" })).toBeNull()
    await user.click(screen.getByRole("tab", { name: "MCP" }))
    expect(await screen.findByRole("button", { name: "Add server" })).toBeVisible()
    expect(screen.queryByRole("heading", { name: "Proxy" })).toBeNull()
    await user.clear(screen.getByLabelText("Search settings"))
    await user.type(screen.getByLabelText("Search settings"), "stdio")
    await waitFor(() =>
      expect(screen.getByRole("tab", { name: "Tools" })).toHaveAttribute("data-state", "active"),
    )
    expect(screen.getByRole("tab", { name: "MCP" })).toHaveAttribute("aria-selected", "true")
    expect(screen.getByRole("button", { name: "Add server" })).toBeVisible()
  })

  it("lets every tab scroll inside a full-page sheet", async () => {
    renderDialog()
    await waitSettingsLoaded()

    expect(screen.getByRole("dialog").className).toMatch(/\bh-dvh\b/)
    expect(screen.getByRole("button", { name: "Back to app" })).toBeInTheDocument()
    expect(screen.getByRole("heading", { name: "Settings" })).toBeVisible()
    // modal={false}: Radix otherwise walks the conversation to aria-hide it.
    expect(document.querySelector(".bg-black\\/60")).toBeNull()
    expect(screen.queryByTestId("settings-titlebar")).toBeNull()
    expect(screen.getByLabelText("Search settings")).toBeInTheDocument()
    expect(screen.queryByRole("tab", { name: "Clients" })).toBeNull()
    expect(screen.queryByText(/Stored in/)).toBeNull()
    expect(screen.queryByRole("button", { name: "Save" })).toBeNull()
    expect(screen.queryByRole("button", { name: "Cancel" })).toBeNull()
    expect(api.saveSettings).not.toHaveBeenCalled()

    for (const name of [
      "Models",
      "Swarm",
      "Tools",
      "Memory",
      "Personality",
      "General",
      "Phone",
    ] as const) {
      fireEvent.click(screen.getByRole("tab", { name }))
      const panel = activePanel()
      expect(panel?.className).toMatch(/\boverflow-auto\b/)
      expect(panel?.className).toMatch(/\bpb-1\b/)
      expect(panel?.className).toMatch(/\bflex-1\b/)
      expect(panel?.className).not.toMatch(/\boverflow-hidden\b/)
      expect(panel?.className).not.toMatch(/\boverflow-y-auto\b/)
    }
  })

  it("jumps to Swarm when search matches a visible swarm field", async () => {
    const user = userEvent.setup()
    renderDialog()
    await waitSettingsLoaded()
    await user.type(screen.getByLabelText("Search settings"), "manager")
    await waitFor(() =>
      expect(screen.getByRole("tab", { name: "Swarm" })).toHaveAttribute(
        "data-state",
        "active",
      ),
    )
    expect(screen.getByLabelText("Manager tool rounds")).toBeInTheDocument()
    expect(screen.queryByLabelText("Stream coalesce (ms)")).not.toBeInTheDocument()
  })

  it("opens Tools when settings search matches a translated tool description", async () => {
    vi.mocked(api.tools).mockResolvedValue({
      catalog: [{ name: "read", title: "Read file", summary: "Read a file", group: "files", network: false, default_off: false }],
      enabled: ["read"],
    })
    const locale = useApp.getState().locale
    useApp.setState({ locale: "zh" })
    const dialog = renderDialog({ locale: "zh" })
    try {
      await screen.findByRole("heading", { name: "通用" })
      fireEvent.change(screen.getByLabelText("搜索设置"), { target: { value: "分页" } })
      expect(screen.getByRole("tab", { name: "工具" })).toHaveAttribute("aria-selected", "true")
      expect(await screen.findByRole("switch", { name: /读取文件.*read/ })).toBeVisible()
    } finally {
      dialog.unmount()
      useApp.setState({ locale })
    }
  })

  it("does not reveal internal swarm timings through search", async () => {
    const user = userEvent.setup()
    renderDialog()
    await waitSettingsLoaded()
    await user.type(screen.getByLabelText("Search settings"), "coalesce")
    expect(await screen.findByText("No matching settings.")).toBeInTheDocument()
    expect(screen.queryByLabelText("Stream coalesce (ms)")).not.toBeInTheDocument()
    expect(screen.queryByRole("tab", { name: "Swarm" })).not.toBeInTheDocument()
  })

  it("exposes compact settings on the Swarm tab", async () => {
    const user = userEvent.setup()
    renderDialog()
    await waitSettingsLoaded()
    await user.click(screen.getByRole("tab", { name: "Swarm" }))
    await waitFor(() =>
      expect(
        screen.getByLabelText("Messages to keep when compacting"),
      ).toBeInTheDocument(),
    )
    expect(screen.getByLabelText("Auto-compact at (tokens)")).toBeInTheDocument()
    expect(
      screen.queryByLabelText("Context budget (characters)"),
    ).not.toBeInTheDocument()
    expect(
      screen.queryByLabelText("Compact timeout (seconds)"),
    ).not.toBeInTheDocument()
    expect(
      screen.getByLabelText("Goal auto-continue turns"),
    ).toBeInTheDocument()
  })

  // Settings covers the app header, so it reserves the native drag strip
  // above Back to app.
  it("keeps Back to app below the native title bar on desktop", async () => {
    renderDialog({ trafficInset: true })
    await waitSettingsLoaded()

    const titlebar = screen.getByTestId("settings-titlebar")
    const back = screen.getByRole("button", { name: "Back to app" })
    expect(titlebar).toHaveAttribute("data-drag-region")
    expect(titlebar).toHaveClass("h-(--macos-titlebar-height)")
    expect(titlebar).not.toContainElement(back)
    expect(
      titlebar.compareDocumentPosition(back) & Node.DOCUMENT_POSITION_FOLLOWING,
    ).toBeTruthy()
  })

  // Codex/Cursor write on the toggle; a Save/Cancel pair implies a draft
  // that the rest of this sheet no longer has.
  it("writes a memory toggle without a Save button", async () => {
    const user = userEvent.setup()
    renderDialog()
    await waitSettingsLoaded()
    await user.click(screen.getByRole("tab", { name: "Memory" }))
    const toggle = await screen.findByRole("switch", {
      name: "Remember anything at all",
    })
    expect(toggle).toBeChecked()
    expect(
      screen.getByLabelText("Per-note cap (characters)"),
    ).toBeInTheDocument()
    await user.click(toggle)
    await waitFor(() => expect(api.saveSettings).toHaveBeenCalled())
    expect(vi.mocked(api.saveSettings).mock.calls[0][0].memory?.enabled).toBe(
      false,
    )
    expect(vi.mocked(api.saveSettings).mock.calls[0][0].ui).toBeUndefined()
  })

  it("autosaves the project skill verifier opt-in and explicit opt-out", async () => {
    const user = userEvent.setup()
    renderDialog()
    await waitSettingsLoaded()
    await user.click(screen.getByRole("tab", { name: "Memory" }))
    const toggle = screen.getByRole("switch", { name: "Verify and correct project skills" })
    expect(toggle).not.toBeChecked()
    await user.click(toggle)
    await waitFor(() => expect(api.saveSettings).toHaveBeenLastCalledWith({
      memory: { ...base.memory, auto_dream: true },
    }))
    await user.click(toggle)
    await waitFor(() => expect(api.saveSettings).toHaveBeenLastCalledWith({
      memory: { ...base.memory, auto_dream: false },
    }))
    expect(toggle).not.toBeChecked()
  })

  it("does not autosave an invalid sub-agent cap and saves a correction", async () => {
    renderDialog()
    await waitSettingsLoaded()
    fireEvent.click(screen.getByRole("tab", { name: "Swarm" }))
    const cap = screen.getByRole("spinbutton", { name: "Sub-agents at once" })
    for (const value of ["", "0", "-1", "1.5"]) {
      fireEvent.change(cap, { target: { value } })
      expect(cap).toHaveAttribute("aria-invalid", "true")
      expect(screen.getByText("Enter a whole number of at least 1.")).toBeVisible()
    }
    await new Promise((resolve) => setTimeout(resolve, 450))
    expect(api.saveSettings).not.toHaveBeenCalled()
    fireEvent.change(cap, { target: { value: "2" } })
    expect(cap).not.toHaveAttribute("aria-invalid", "true")
    await waitFor(() => expect(api.saveSettings).toHaveBeenCalled())
    expect(vi.mocked(api.saveSettings).mock.calls.at(-1)?.[0].swarm?.max_concurrent).toBe(2)
  })

  it("keeps invalid cloud tool JSON across pages and blocks auto-save and leaving", async () => {
    vi.mocked(api.settings).mockResolvedValue({
      ...base,
      models: { ...base.models, providers: [{ ...base.models.providers[0], api_mode: "responses" }] },
    })
    const onOpenChange = vi.fn()
    renderDialog({ onOpenChange })
    await waitSettingsLoaded()
    fireEvent.click(screen.getByRole("tab", { name: "Models" }))
    fireEvent.click(screen.getByRole("button", { name: "Endpoint details" }))
    fireEvent.change(screen.getByLabelText("Provider"), { target: { value: "Changed" } })
    fireEvent.change(screen.getByLabelText("Cloud built-in tools (JSON)"), { target: { value: "[" } })
    fireEvent.click(screen.getByRole("tab", { name: "Swarm" }))
    fireEvent.change(screen.getByLabelText("Sub-agents at once"), { target: { value: "2" } })
    await new Promise((resolve) => setTimeout(resolve, 450))
    expect(api.saveSettings).not.toHaveBeenCalled()
    // A refused draft never becomes a request, so the notice says unsaved
    // without the save-failure toast a rejected write produces.
    expect(saveNotice()).toHaveTextContent("Unsaved changes")
    expect(saveNotice()).toHaveAttribute("data-state", "invalid")
    expect(screen.queryByText("Couldn't save settings")).toBeNull()
    fireEvent.click(screen.getByRole("button", { name: "Back to app" }))
    expect(onOpenChange).not.toHaveBeenCalled()
    expect(screen.getByLabelText("Cloud built-in tools (JSON)")).toHaveValue("[")
    expect(screen.getByRole("alert")).toHaveTextContent("Enter a JSON array")

    fireEvent.change(screen.getByLabelText("Cloud built-in tools (JSON)"), { target: { value: '[{"type":"file_search","vector_store_ids":["store-a"]}]' } })
    expect(screen.getByLabelText("Cloud built-in tools (JSON)")).toBeVisible()
    expect(screen.getByLabelText("API mode")).toBeVisible()
    fireEvent.click(screen.getByRole("button", { name: "Back to app" }))
    await waitFor(() => expect(onOpenChange).toHaveBeenCalledWith(false))
    expect(vi.mocked(api.saveSettings).mock.calls.at(-1)?.[0].models?.providers[0].builtin_tools).toEqual([
      { type: "file_search", vector_store_ids: ["store-a"] },
    ])
    expect(vi.mocked(api.saveSettings).mock.calls.at(-1)?.[0].swarm?.max_concurrent).toBe(2)
  })

  it.each(["[", '[{"type":"file_search"}]'])("drops a deleted provider's cloud draft before its ID is reused: %s", async (draft) => {
    vi.mocked(api.settings).mockResolvedValue({
      ...base,
      models: { ...base.models, providers: [base.models.providers[0], { ...base.models.providers[0], id: "provider-2", label: "Second", api_mode: "responses" }] },
    })
    const onOpenChange = vi.fn()
    renderDialog({ onOpenChange })
    await waitSettingsLoaded()
    fireEvent.click(screen.getByRole("tab", { name: "Models" }))
    fireEvent.click(screen.getByRole("button", { name: "Second details" }))
    fireEvent.change(screen.getByLabelText("Cloud built-in tools (JSON)"), { target: { value: draft } })
    fireEvent.click(screen.getByRole("button", { name: "Remove Second" }))
    fireEvent.click(screen.getByRole("button", { name: "Remove provider" }))
    fireEvent.click(screen.getByRole("button", { name: "Add a provider" }))
    expect(screen.getByRole("button", { name: "provider-2 details" })).toBeVisible()
    expect(screen.getByLabelText("Cloud built-in tools (JSON)")).toHaveValue("[]")
    expect(screen.getByLabelText("Cloud built-in tools (JSON)")).toHaveAttribute("aria-invalid", "false")
    fireEvent.click(screen.getByRole("button", { name: "Back to app" }))
    await waitFor(() => expect(onOpenChange).toHaveBeenCalledWith(false))
    expect(vi.mocked(api.saveSettings).mock.calls.at(-1)?.[0].models?.providers[1].builtin_tools).toEqual([])
    expect(vi.mocked(api.saveSettings).mock.calls.at(-1)?.[0].models?.providers[1].api_mode).toBe("chat_completions")
  })

  it("writes personality without a Save button", async () => {
    const user = userEvent.setup()
    renderDialog()
    await waitSettingsLoaded()
    await user.click(screen.getByRole("tab", { name: "Personality" }))
    const box = await screen.findByLabelText("Personal preferences")
    fireEvent.change(box, { target: { value: "prefer compact replies" } })
    await waitFor(() => expect(api.saveSettings).toHaveBeenCalled())
    expect(
      vi.mocked(api.saveSettings).mock.calls.at(-1)?.[0].personality
        ?.instructions,
    ).toBe("prefer compact replies")
  })

  it("writes the chrome language with the rest of the document", async () => {
    const user = userEvent.setup()
    renderDialog({ locale: "zh" })
    await waitSettingsLoaded()
    await user.click(screen.getByRole("tab", { name: "Memory" }))
    await user.click(
      await screen.findByRole("switch", { name: "Remember anything at all" }),
    )
    await waitFor(() => expect(api.saveSettings).toHaveBeenCalled())
    const patch = vi.mocked(api.saveSettings).mock.calls.at(-1)?.[0]
    expect(patch?.memory?.enabled).toBe(false)
    expect(patch?.ui).toMatchObject({
      locale: "zh",
      font: "system",
      content_width: "comfortable",
    })
  })

  it("flushes a pending edit when leaving", async () => {
    const onOpenChange = vi.fn()
    const onSaved = vi.fn()
    renderDialog({ onOpenChange, onSaved })
    await waitSettingsLoaded()
    const user = userEvent.setup()
    await user.click(screen.getByRole("tab", { name: "Swarm" }))
    fireEvent.change(await screen.findByLabelText("Sub-agents at once"), {
      target: { value: "3" },
    })
    await user.click(screen.getByRole("button", { name: "Back to app" }))
    await waitFor(() => expect(api.saveSettings).toHaveBeenCalled())
    expect(
      vi.mocked(api.saveSettings).mock.calls.at(-1)?.[0].swarm?.max_concurrent,
    ).toBe(3)
    expect(onSaved).toHaveBeenCalled()
    expect(onOpenChange).toHaveBeenCalledWith(false)
  })

  it("keeps the sheet open and toasts when a write fails", async () => {
    vi.mocked(api.saveSettings).mockRejectedValue(new Error("disk full"))
    const onOpenChange = vi.fn()
    renderDialog({ onOpenChange })
    await waitSettingsLoaded()
    const user = userEvent.setup()
    await user.click(screen.getByRole("tab", { name: "Memory" }))
    await user.click(
      await screen.findByRole("switch", { name: "Remember anything at all" }),
    )
    fireEvent.click(screen.getByRole("button", { name: "Back to app" }))
    const alert = await screen.findByRole("alert")
    expect(alert).toHaveTextContent("Couldn't save settings")
    expect(alert).toHaveTextContent("disk full")
    expect(onOpenChange).not.toHaveBeenCalledWith(false)
    expect(screen.getByRole("dialog")).toBeInTheDocument()
  })

  it("opens General with the appearance page, not the model list", async () => {
    renderDialog()
    await waitSettingsLoaded()
    expect(screen.getByRole("tab", { name: "General" })).toHaveAttribute(
      "data-state",
      "active",
    )
    expect(screen.getByRole("heading", { name: "General" })).toBeVisible()
    expect(
      screen.queryByRole("button", { name: "Add a provider" }),
    ).not.toBeInTheDocument()
    expect(screen.getByLabelText("Conversation width")).toBeInTheDocument()
  })
})

describe("Settings save feedback", () => {
  // Item 25: the notice follows the newest draft, not whichever reply the
  // network returns last.
  it("reports saving, then saved, then clears the notice", async () => {
    const user = userEvent.setup()
    renderDialog()
    await waitSettingsLoaded()
    await user.click(screen.getByRole("tab", { name: "Memory" }))
    await user.click(await screen.findByRole("switch", { name: "Remember anything at all" }))
    expect(saveNotice()).toHaveTextContent("Saving…")
    expect(saveNotice()).toHaveAttribute("data-state", "saving")
    await waitFor(() => expect(api.saveSettings).toHaveBeenCalledOnce())
    await waitFor(() => expect(saveNotice()).toHaveAttribute("data-state", "saved"))
    expect(saveNotice()).toHaveTextContent("Saved")
    await waitFor(() => expect(saveNotice()).toBeEmptyDOMElement(), { timeout: 4000 })
  })

  it("marks a rejected write unsaved and accepts the retried draft", async () => {
    vi.mocked(api.saveSettings).mockRejectedValueOnce(new Error("disk full"))
    const user = userEvent.setup()
    renderDialog()
    await waitSettingsLoaded()
    await user.click(screen.getByRole("tab", { name: "Personality" }))
    const box = await screen.findByLabelText("Personal preferences")
    fireEvent.change(box, { target: { value: "first preference" } })
    await waitFor(() => expect(api.saveSettings).toHaveBeenCalledOnce())
    await waitFor(() => expect(saveNotice()).toHaveAttribute("data-state", "failed"))
    expect(saveNotice()).toHaveTextContent("Unsaved changes")
    expect(await screen.findByRole("alert")).toHaveTextContent("disk full")
    fireEvent.change(box, { target: { value: "second preference" } })
    await waitFor(() => expect(api.saveSettings).toHaveBeenCalledTimes(2))
    await waitFor(() => expect(saveNotice()).toHaveAttribute("data-state", "saved"))
  })

  it("keeps a slower older draft from claiming the newer one is saved", async () => {
    let finishOlder!: (value: Settings) => void
    let finishNewer!: (value: Settings) => void
    vi.mocked(api.saveSettings)
      .mockReturnValueOnce(new Promise<Settings>((done) => { finishOlder = done }))
      .mockReturnValueOnce(new Promise<Settings>((done) => { finishNewer = done }))
    const user = userEvent.setup()
    renderDialog()
    await waitSettingsLoaded()
    await user.click(screen.getByRole("tab", { name: "Personality" }))
    const box = await screen.findByLabelText("Personal preferences")
    fireEvent.change(box, { target: { value: "older draft" } })
    await waitFor(() => expect(api.saveSettings).toHaveBeenCalledOnce())
    fireEvent.change(box, { target: { value: "newer draft" } })
    expect(saveNotice()).toHaveAttribute("data-state", "saving")
    // Let the newer draft queue its own request behind the older one.
    await new Promise((resolve) => setTimeout(resolve, 450))
    await act(async () => { finishOlder(base) })
    await waitFor(() => expect(api.saveSettings).toHaveBeenCalledTimes(2))
    expect(saveNotice()).toHaveAttribute("data-state", "saving")
    await act(async () => { finishNewer(base) })
    await waitFor(() => expect(saveNotice()).toHaveAttribute("data-state", "saved"))
  })

  it("forgets the last notice when the sheet reopens", async () => {
    const user = userEvent.setup()
    const ui = renderDialog()
    await waitSettingsLoaded()
    await user.click(screen.getByRole("tab", { name: "Memory" }))
    await user.click(await screen.findByRole("switch", { name: "Remember anything at all" }))
    await waitFor(() => expect(saveNotice()).toHaveAttribute("data-state", "saved"))
    ui.rerender(dialogNode({ open: false }))
    ui.rerender(dialogNode({ open: true }))
    await waitSettingsLoaded()
    expect(saveNotice()).toBeEmptyDOMElement()
  })
})

describe("optional AI features", () => {
  // A local policy makes model selection configurable; without one the sheet
  // only reports the managed default.
  const localPolicy = { mode: "local", configurable: true, ready: true, scope: "local" } as Meta["model_policy"]
  const aiSettings = () => ({
    ...base,
    model_policy: localPolicy,
    swarm: { ...base.swarm, composer_predictions: false, graph: false, selection_translation: false },
  })

  it("switches each feature in its own row and writes only that setting", async () => {
    vi.mocked(api.settings).mockResolvedValue(aiSettings())
    useApp.setState({ meta: { product_mode: "local", model_policy: localPolicy } as Meta })
    const user = userEvent.setup()
    renderDialog({ initialSection: "models" })
    await screen.findByRole("heading", { name: "Models", level: 2 })
    // No drawer: the row owns the switch.
    expect(screen.queryByRole("dialog", { name: "Suggest a next step" })).toBeNull()
    const naming = screen.getByRole("group", { name: "Name conversations automatically" })
    expect(within(naming).getByText("Uses the default conversation model from local settings.")).toBeVisible()
    await user.click(within(naming).getByRole("switch", { name: "Name conversations automatically" }))
    await waitFor(() => expect(vi.mocked(api.saveSettings).mock.lastCall![0].swarm?.auto_title).toBe(false))
    // The mode note explained an enabled feature; turning it off removes it.
    expect(within(naming).queryByText("Uses the default conversation model from local settings.")).toBeNull()

    const prediction = screen.getByRole("group", { name: "Suggest a next step" })
    expect(within(prediction).queryByRole("combobox", { name: "Model" })).toBeNull()
    await user.click(within(prediction).getByRole("switch", { name: "Suggest a next step" }))
    expect(within(prediction).getByRole("combobox", { name: "Model" })).toBeVisible()
    await waitFor(() => expect(vi.mocked(api.saveSettings).mock.lastCall![0].swarm?.composer_predictions).toBe(true))
    expect(vi.mocked(api.saveSettings).mock.lastCall![0].swarm?.graph).toBeUndefined()

    const graph = screen.getByRole("group", { name: "Work graph" })
    await user.click(within(graph).getByRole("switch", { name: "Work graph" }))
    await waitFor(() => expect(vi.mocked(api.saveSettings).mock.lastCall![0].swarm?.graph).toBe(true))
    expect(within(graph).queryByRole("combobox")).toBeNull()

    const translation = screen.getByRole("group", { name: "Translation" })
    expect(within(translation).queryByRole("combobox", { name: "Translation Provider" })).toBeNull()
    await user.click(within(translation).getByRole("switch", { name: "Translation" }))
    expect(within(translation).getByRole("combobox", { name: "Translation Provider" })).toBeVisible()
    await waitFor(() => expect(vi.mocked(api.saveSettings).mock.lastCall![0].swarm?.selection_translation).toBe(true))
    // The other three switches keep their own state.
    expect(within(prediction).getByRole("switch", { name: "Suggest a next step" })).toBeChecked()
    expect(within(graph).getByRole("switch", { name: "Work graph" })).toBeChecked()
    expect(within(naming).getByRole("switch", { name: "Name conversations automatically" })).not.toBeChecked()
  })

  it("explains a feature whose service is not configured yet", async () => {
    useApp.setState({ meta: { product_mode: "local", model_policy: localPolicy, configured: false } as Meta })
    vi.mocked(api.settings).mockResolvedValue({ ...base, model_policy: localPolicy, swarm: { ...base.swarm, composer_predictions: true } })
    renderDialog({ initialSection: "models" })
    const prediction = await screen.findByRole("group", { name: "Suggest a next step" })
    expect(within(prediction).getByRole("status")).toHaveTextContent("Needs configuration")
  })
})

describe("inline speech settings", () => {
  const group = (name: string) => screen.getByRole("group", { name })

  it("expands voice input in place on the first enable and keeps it on when collapsed", async () => {
    const user = userEvent.setup()
    renderDialog({ initialSection: "models" })
    await screen.findByRole("heading", { name: "Models", level: 2 })
    const input = group("Voice input")
    const toggle = within(input).getByRole("switch", { name: "Voice input" })
    expect(toggle).not.toBeChecked()
    // Nothing to expand before the direction is on.
    expect(screen.queryByRole("button", { name: "Configure Voice input" })).toBeNull()
    await user.click(toggle)
    await waitFor(() => expect(vi.mocked(api.saveSettings).mock.lastCall![0].speech?.input.enabled).toBe(true))
    expect(within(group("Read aloud")).getByRole("switch", { name: "Read aloud" })).not.toBeChecked()
    expect(vi.mocked(api.saveSettings).mock.lastCall![0].speech?.output.enabled).toBe(false)
    const configure = screen.getByRole("button", { name: "Configure Voice input" })
    expect(configure).toHaveAttribute("aria-expanded", "true")
    expect(within(input).getByRole("combobox", { name: "Microphone" })).toBeVisible()
    expect(screen.queryByRole("dialog", { name: "Voice input" })).toBeNull()
    await user.click(configure)
    expect(configure).toHaveAttribute("aria-expanded", "false")
    expect(within(input).queryByRole("combobox", { name: "Microphone" })).toBeNull()
    expect(toggle).toBeChecked()
    expect(screen.queryByRole("dialog", { name: "Voice input" })).toBeNull()
  })

  it("keeps the direction's saved parameters after collapsing and reopening", async () => {
    const speech = defaultSpeechSettings()
    speech.input = { ...speech.input, enabled: true, source: "custom", base_url: "http://speech.invalid/v1", model: "voice-model" }
    vi.mocked(api.settings).mockResolvedValue({ ...base, speech })
    renderDialog({ initialSection: "models" })
    await screen.findByRole("heading", { name: "Models", level: 2 })
    const configure = await screen.findByRole("button", { name: "Configure Voice input" })
    expect(configure).toHaveAttribute("aria-expanded", "false")
    fireEvent.click(configure)
    const input = group("Voice input")
    expect(within(input).getByDisplayValue("http://speech.invalid/v1")).toBeVisible()
    fireEvent.click(configure)
    expect(within(input).queryByDisplayValue("http://speech.invalid/v1")).toBeNull()
    fireEvent.click(configure)
    expect(within(input).getByDisplayValue("http://speech.invalid/v1")).toBeVisible()
  })
})
