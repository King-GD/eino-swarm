import { act, fireEvent, render, screen, waitFor, within } from "@testing-library/react"
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest"
import { App } from "@/app"
import type { useGatewayAccount } from "@/lib/use-gateway-account"
import { saveLink } from "@/lib/store"
import { setLocale, t } from "@/lib/i18n"

const mocks = vi.hoisted(() => ({ account: {} as ReturnType<typeof useGatewayAccount>, discover: vi.fn() }))
vi.mock("@/lib/use-gateway-account", () => ({ useGatewayAccount: () => mocks.account }))
vi.mock("@/lib/openai-client", async (original) => ({ ...await original<typeof import("@/lib/openai-client")>(), discoverModelCatalog: mocks.discover }))

const session = { origin: "https://gateway.invalid", token: "agm_" + "a".repeat(64), user: { id: "owner", username: "User", approval_status: "approved" }, device: { id: "phone", expires_at: "2099-01-01T00:00:00Z" } }
const bootstrap = { user: session.user, device: session.device, models: { source_id: "gateway:owner", source_kind: "gateway" as const, label: "Team", execution: "phone" as const, api_base_url: "https://gateway.invalid/v1", catalog_url: "https://gateway.invalid/v1/models", api_access_enabled: true }, pairlink: { enabled: true, hub_url: session.origin, redeem_url: session.origin + "/pairlink/v1/pairings/redeem", websocket_url: "wss://gateway.invalid/pairlink/v1/ws", info_url: session.origin + "/pairlink/v1/info" }, heartbeat_interval: 30, presence_ttl: 90 }
const noModels = { ...bootstrap, models: { ...bootstrap.models, api_access_enabled: false } }
const pc = (id: string, name: string, online = true) => ({ id, name, hostname: name, version: "1", online, enabled: true })

// The page's own listener is registered on mount, after this one, so stopping
// propagation keeps the fixture from booting a real connection to a fake PC.
const opened: string[] = []
const record = (event: Event) => { opened.push((event as CustomEvent<string>).detail); event.stopImmediatePropagation() }

beforeEach(() => {
  setLocale("en")
  opened.length = 0
  window.addEventListener("zwai.gateway.connect", record)
  window.addEventListener("zwai.gateway.auto-connect", record)
  mocks.account = { status: "signed_out", session: null, bootstrap: undefined, hosts: [], origin: session.origin, error: undefined, busy: false, freshLogin: false, consumeFreshLogin: vi.fn(), setOrigin: vi.fn(), login: vi.fn(), refresh: vi.fn(async () => undefined), cancelLogin: vi.fn(), logout: vi.fn(async () => undefined), connectHost: vi.fn() }
  mocks.discover.mockReset().mockResolvedValue([{ id: "shared-model" }])
})
afterEach(() => {
  window.removeEventListener("zwai.gateway.connect", record)
  window.removeEventListener("zwai.gateway.auto-connect", record)
})

const signedIn = (patch: Partial<ReturnType<typeof useGatewayAccount>>) => {
  mocks.account = { ...mocks.account, status: "authorized", session, bootstrap, ...patch }
}

describe("automatically connecting account PCs", () => {
  const prepared = (id: string, options?: { select?: boolean }) => {
    const saved = { fingerprint: "fp-" + id, gatewayHostID: id, gatewayOrigin: session.origin,
      gatewayOwnerID: session.user.id, gatewayMobileID: session.device.id, hubURL: session.origin,
      ticket: id, hostPub: id, sessionID: id }
    saveLink(saved, options?.select !== false)
    return saved
  }
  it.each([true, false])("automatically prepares all online PCs for freshLogin=%s", async freshLogin => {
    signedIn({ hosts: [pc("first", "Work PC"), pc("second", "Lab PC"), pc("offline", "Home PC", false)],
      freshLogin, connectHost: vi.fn(async (id: string, options?: { select?: boolean }) => prepared(id, options)) })
    const { rerender } = render(<App />)
    await waitFor(() => expect(mocks.account.connectHost).toHaveBeenCalledTimes(2))
    await waitFor(() => expect(opened).toHaveLength(1))
    expect(mocks.account.connectHost).toHaveBeenCalledWith("first", { select: false })
    expect(mocks.account.connectHost).toHaveBeenCalledWith("second", { select: false })
    rerender(<App />)
    expect(mocks.account.connectHost).toHaveBeenCalledTimes(2)
  })
  it.each([{ hosts: [] }, { hosts: [pc("offline", "Home PC", false)] }])("does not dial unavailable PCs: %j", async ({ hosts }) => {
    signedIn({ hosts })
    render(<App />)
    await screen.findByTestId("pc-wait")
    expect(mocks.account.connectHost).not.toHaveBeenCalled()
    expect(opened).toEqual([])
  })
  it("waits for the authorized bootstrap before preparing credentials", () => {
    signedIn({ hosts: [pc("first", "Work PC")], bootstrap: undefined })
    render(<App />)
    expect(mocks.account.connectHost).not.toHaveBeenCalled()
  })
  it("keeps the PC list available when automatic preparation fails", async () => {
    signedIn({ bootstrap: noModels, hosts: [pc("first", "Work PC")], connectHost: vi.fn(async () => { throw new Error("offline") }) })
    render(<App />)
    await waitFor(() => expect(mocks.account.connectHost).toHaveBeenCalledOnce())
    expect(opened).toEqual([])
    expect(screen.getByRole("button", { name: "Connect Work PC" })).toBeEnabled()
  })
})

describe("the signed-in start page", () => {
  it("keeps pairing by QR and a model service of one's own under Other ways in Local mode", async () => {
    localStorage.setItem("zwai.phone.mode", "local")
    signedIn({ bootstrap: noModels, hosts: [] })
    render(<App />)
    expect(screen.getByRole("heading", { name: t("account.pcs") })).toBeVisible()
    expect(screen.queryByRole("button", { name: t("home.addHost") })).not.toBeInTheDocument()
    fireEvent.click(screen.getByRole("button", { name: t("welcome.other") }))
    fireEvent.click(screen.getByRole("button", { name: t("chat.connect") }))
    expect(await screen.findByRole("dialog", { name: t("chat.add") })).toBeVisible()
    fireEvent.click(within(screen.getByRole("dialog", { name: t("chat.add") })).getAllByRole("button", { name: t("home.close") })[0])
    fireEvent.click(screen.getByRole("button", { name: t("home.addHost") }))
    expect(await screen.findByRole("dialog", { name: t("home.addHost") })).toBeVisible()
    expect(screen.getByLabelText(t("scan.uri"))).toBeVisible()
  })

  it("opts into direct Chat on this phone and returns to waiting when disabled", async () => {
    signedIn({ hosts: [] })
    const showSettings = () => {
      fireEvent.click(screen.getByRole("button", { name: "Menu" }))
      fireEvent.click(screen.getByRole("menuitem", { name: "Device settings" }))
      return screen.getByRole("switch", { name: "Show Chat tab" })
    }
    const back = () => {
      let handled: boolean | undefined
      act(() => { handled = window.__zwaiAndroidBack?.() })
      return handled
    }
    const first = render(<App />)
    await screen.findByTestId("pc-wait")
    expect(screen.queryByRole("tab", { name: "Chat" })).not.toBeInTheDocument()
    const toggle = showSettings()
    expect(toggle).not.toBeChecked()
    fireEvent.click(toggle)
    expect(toggle).toBeChecked()
    expect(back()).toBe(true)
    expect(screen.queryByRole("dialog")).not.toBeInTheDocument()
    expect(back()).toBe(false)
    expect(screen.getByRole("tab", { name: "Chat" })).toHaveAttribute("aria-selected", "false")
    first.unmount()
    render(<App />)
    fireEvent.click(await screen.findByRole("tab", { name: "Chat" }))
    expect(screen.getByLabelText("Message")).toBeVisible()
    fireEvent.click(showSettings())
    expect(back()).toBe(true)
    expect(screen.getByTestId("pc-wait")).toBeVisible()
    expect(screen.queryByRole("tab", { name: "Chat" })).not.toBeInTheDocument()
    expect(screen.queryByLabelText("Message")).not.toBeInTheDocument()
    expect(mocks.account.connectHost).not.toHaveBeenCalled()
  })

  it("does not enable Chat when the saved choice is invalid or the device cannot persist it", async () => {
    signedIn({ hosts: [] })
    localStorage.setItem("zwai.phone.showChatTab", "unknown")
    render(<App />)
    await screen.findByTestId("pc-wait")
    fireEvent.click(screen.getByRole("button", { name: "Menu" }))
    fireEvent.click(screen.getByRole("menuitem", { name: "Device settings" }))
    const toggle = screen.getByRole("switch", { name: "Show Chat tab" })
    const write = vi.spyOn(localStorage, "setItem").mockImplementation(() => { throw new Error("storage full") })
    try {
      const language = screen.getByRole("combobox", { name: "Interface language" })
      fireEvent.change(language, { target: { value: "zh" } })
      expect(language).toHaveValue("en")
      expect(screen.getByRole("alert")).toHaveTextContent(t("device.failed"))
      fireEvent.click(toggle)
      expect(toggle).not.toBeChecked()
      expect(screen.getByRole("alert")).toHaveTextContent(t("device.failed"))
    } finally { write.mockRestore() }
    fireEvent.click(screen.getByRole("button", { name: "Close" }))
    expect(screen.queryByRole("tab", { name: "Chat" })).not.toBeInTheDocument()
  })

  it("keeps alternate configuration out of the gateway waiting page", async () => {
    signedIn({ hosts: [pc("pc-online", "Work PC")], freshLogin: false })
    render(<App />)
    await screen.findByTestId("pc-wait")
    expect(screen.queryByRole("tab", { name: "Chat" })).not.toBeInTheDocument()
    expect(screen.getByRole("button", { name: "Connect Work PC" })).toBeVisible()
    expect(screen.queryByRole("button", { name: t("welcome.other") })).not.toBeInTheDocument()
  })
})

describe("Device settings", () => {
  it("moves LOCAL preferences into one sheet and returns from Models before dismissing it", async () => {
    localStorage.setItem("zwai.phone.mode", "local")
    signedIn({ hosts: [] })
    render(<App />)
    fireEvent.click(await screen.findByRole("button", { name: "Other ways" }))
    fireEvent.click(screen.getByRole("button", { name: "Device settings" }))
    const panel = () => within(screen.getByRole("dialog", { name: "Device settings" }))
    expect(panel().getByLabelText("Phone chat Web tools")).toHaveValue("auto")
    expect(panel().getByLabelText("PC conversation Web tools")).toHaveValue("inherit")
    fireEvent.click(panel().getByText("Personal speech"))
    fireEvent.change(panel().getByLabelText("Chinese voice"), { target: { value: "selected" } })
    expect(JSON.parse(localStorage.getItem("zwai.phone.localSpeech")!).output.voice_zh).toBe("selected")
    fireEvent.click(panel().getByRole("button", { name: "Models" }))
    expect(screen.getByTestId("provider-sheet")).toBeVisible()
    expect(screen.queryByLabelText("Chinese voice")).not.toBeInTheDocument()
    const back = () => { let handled = false; act(() => { handled = Boolean(window.__zwaiAndroidBack?.()) }); return handled }
    expect(back()).toBe(true)
    expect(panel().getByLabelText("Chinese voice")).toHaveValue("selected")
    expect(back()).toBe(true)
    expect(screen.queryByRole("dialog")).not.toBeInTheDocument()
    expect(back()).toBe(false)
  })

  it("keeps personal options out of Account and changes the language in place", async () => {
    signedIn({ hosts: [] })
    render(<App />)
    fireEvent.click(await screen.findByRole("button", { name: "Menu" }))
    fireEvent.click(screen.getByRole("menuitem", { name: "Device settings" }))
    const sheet = screen.getByRole("dialog", { name: "Device settings" })
    expect(within(sheet).queryByRole("button", { name: "Models" })).not.toBeInTheDocument()
    expect(within(sheet).queryByText("Personal speech")).not.toBeInTheDocument()
    expect(within(sheet).queryByLabelText("Phone chat Web tools")).not.toBeInTheDocument()
    fireEvent.change(within(sheet).getByLabelText("Interface language"), { target: { value: "zh" } })
    expect(sheet).toHaveAccessibleName("本机设置")
    expect(localStorage.getItem("zwai.phone.locale")).toBe("zh")
    fireEvent.click(within(sheet).getByRole("button", { name: "关闭" }))
    expect(screen.getByRole("button", { name: "菜单" })).toBeVisible()
    expect(screen.getByTestId("pc-wait")).toHaveTextContent(t("pcWait.title"))
    expect(mocks.account.connectHost).not.toHaveBeenCalled()
  })
})
