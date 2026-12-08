import { render, screen, waitFor } from "@testing-library/react"
import { expect, vi } from "vitest"

import { SettingsDialog } from "./settings-dialog"
import { ToastStack } from "./toast-stack"
import { defaultAppearance } from "@/lib/appearance"
import type { Meta, Settings } from "@/lib/types"
import { useApp } from "@/store/app"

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

export const { api } = await import("@/lib/api")

export const base: Settings = {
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

export function dialogNode(props: Partial<Parameters<typeof SettingsDialog>[0]> = {}) {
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

export function renderDialog(props: Partial<Parameters<typeof SettingsDialog>[0]> = {}) {
  return render(dialogNode(props))
}

/** The rail's save notice. One element owns every save state. */
export function saveNotice() {
  const node = document.querySelector<HTMLElement>(".settings-save-status")
  if (!node) throw new Error("save notice missing")
  return node
}

export async function waitSettingsLoaded() {
  await waitFor(() =>
    expect(screen.getByRole("heading", { name: "General" })).toBeVisible(),
  )
}

export function resetSettingsDialogFixture() {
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
}
