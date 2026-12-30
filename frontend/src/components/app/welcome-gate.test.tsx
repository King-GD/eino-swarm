import { act, fireEvent, render, screen, waitFor } from "@testing-library/react"
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest"

import { desktopAccountEn, desktopAccountZh } from "@/lib/messages-desktop-account"
import type { AccountModels, Meta, RemoteStatus } from "@/lib/types"
import { useApp } from "@/store/app"
import { useSettingsSheet } from "@/store/settings-sheet"
import { resetToasts, useToasts } from "@/store/toasts"

import { WelcomeGate } from "./welcome-gate"

const fake = vi.hoisted(() => ({
  status: undefined as RemoteStatus | undefined,
  unavailable: false,
  busy: false,
  perform: vi.fn(async (action: () => Promise<RemoteStatus>, accepted?: (status: RemoteStatus) => void) => {
    const receipt = await action()
    accepted?.(receipt)
  }),
  start: vi.fn(),
  cancel: vi.fn(),
  openURL: vi.fn(),
  save: vi.fn(),
}))

vi.mock("@/lib/use-remote-status", () => ({
  useDesktopAccount: () => ({
    status: fake.status, unavailable: fake.unavailable, busy: fake.busy,
    refresh: vi.fn(async () => {}), perform: fake.perform,
  }),
}))
vi.mock("@/lib/api", () => ({
  api: { startRemoteLogin: fake.start, cancelRemoteLogin: fake.cancel, openURL: fake.openURL, saveSettings: fake.save },
}))

const signedOut: RemoteStatus = {
  enabled: false, hub_url: "https://server.example", auth_mode: "account", has_token: false,
  online: false, login_available: true, login: { state: "signed_out" },
}
const meta = (patch: Partial<Meta> = {}): Meta => ({
  version: "test", mode: "desktop", mock: false, configured: false, default_provider: "",
  reasoning_levels: [], data_dir: "", capabilities: {}, swarm: {} as Meta["swarm"],
  account_models: { state: "signed_out", models: 0 }, ...patch,
})

beforeEach(() => {
  vi.clearAllMocks()
  fake.status = signedOut
  fake.unavailable = false
  fake.busy = false
  fake.start.mockResolvedValue({ ...signedOut, login: { state: "authorization_pending" } })
  fake.cancel.mockResolvedValue(signedOut)
  fake.save.mockResolvedValue({})
  useApp.setState({ meta: meta(), palette: "zwai", locale: "en" })
  useSettingsSheet.setState({ open: false, section: "general", focus: "" })
})

describe("FOFA desktop sign-in", () => {
  beforeEach(() => {
    window.history.replaceState(null, "", "/?shell=desktop")
    useApp.setState({ meta: meta({ product_mode: "fofa", mode: "engine", capabilities: { open_url: true } }) })
  })
  afterEach(() => {
    resetToasts()
    window.history.replaceState(null, "", "/")
  })

  it.each(["textbox", "button"] as const)("releases only blocked composer focus on entry from %s", (role) => {
    const content = (blocked: boolean) => (
      <>
        <div data-composer-stage="" inert={blocked}><textarea /></div>
        <button>Account details</button>
        {blocked && <WelcomeGate />}
      </>
    )
    const { rerender } = render(content(false))
    const active = screen.getByRole(role)
    active.focus()
    expect(active).toHaveFocus()
    rerender(content(true))
    expect(active).toBeInTheDocument()
    if (role === "textbox") expect(active).not.toHaveFocus()
    else expect(active).toHaveFocus()
  })

  it("keeps the desktop account screen through recovery until a current catalog arrives", () => {
    const restoring = meta({ product_mode: "fofa", startup: "restoring" })
    useApp.setState({ meta: restoring })
    const view = render(<WelcomeGate />)
    expect(screen.getByTestId("login-required")).toHaveTextContent(desktopAccountEn["welcome.title"])
    fake.status = { ...signedOut, login: { state: "starting" } }
    view.rerender(<WelcomeGate />)
    expect(screen.getByTestId("login-required")).toHaveTextContent(desktopAccountEn["welcome.waiting"])
    act(() => useApp.setState({ meta: { ...restoring, startup: "ready" } }))
    expect(screen.getByTestId("login-required")).toHaveTextContent(desktopAccountEn["welcome.waiting"])
    act(() => useApp.setState({ meta: meta({ product_mode: "fofa", account_models: { state: "ready", models: 1 } }) }))
    expect(screen.queryByTestId("login-required")).toBeNull()
    act(() => useApp.setState({ meta: { ...restoring, product_mode: "local" } }))
    expect(screen.queryByTestId("login-required")).toBeNull()
    window.history.replaceState(null, "", "/")
    act(() => useApp.setState({ meta: restoring }))
    expect(screen.queryByTestId("login-required")).toBeNull()
  })

  it.each([
    { locale: "zh", labels: desktopAccountZh, cancel: "取消登录" },
    { locale: "en", labels: desktopAccountEn, cancel: "Cancel sign-in" },
  ] as const)("keeps one waiting screen and reopens the same pending request ($locale)", ({ locale, labels, cancel }) => {
    useApp.setState({ locale })
    const { rerender } = render(<WelcomeGate />)
    expect(screen.getByRole("heading", { name: labels["welcome.title"] })).toBeVisible()
    expect(screen.getByText(labels["welcome.browser"])).toBeVisible()
    fireEvent.click(screen.getByRole("button", { name: labels["banner.signIn"] }))
    expect(fake.start).toHaveBeenCalledWith(false, true)
    fake.status = { ...signedOut, login: { state: "starting" } }
    rerender(<WelcomeGate />)
    const gate = screen.getByTestId("login-required")
    const waiting = labels["welcome.waiting"] + labels["welcome.browser"] + cancel + labels["welcome.reopen"]
    expect(gate.textContent).toBe(waiting)
    expect(screen.getByRole("button", { name: cancel })).toBeEnabled()
    const disabled = screen.getByRole("button", { name: labels["welcome.reopen"] })
    expect(disabled).toBeDisabled()
    fireEvent.click(disabled)
    expect(fake.openURL).not.toHaveBeenCalled()
    expect(screen.queryByRole("link")).toBeNull()

    const url = "https://server.example/device"
    fake.status = { ...signedOut, login: {
      state: "authorization_pending", user_code: "ABCD-EFGH", verification_uri: url,
    } }
    rerender(<WelcomeGate />)
    expect(screen.getByRole("heading", { name: labels["welcome.waiting"] })).toBeVisible()
    expect(screen.getByText(labels["welcome.browser"])).toBeVisible()
    expect(gate.textContent).toBe(waiting)
    expect(gate.querySelectorAll("a")).toHaveLength(1)
    const reopen = screen.getByRole("link", { name: labels["welcome.reopen"] })
    expect(reopen).toHaveAttribute("href", url)
    fireEvent.click(reopen)
    expect(fake.openURL).toHaveBeenCalledWith(url)
    expect(fake.start).toHaveBeenCalledTimes(1)
    fireEvent.click(screen.getByRole("button", { name: cancel }))
    expect(fake.cancel).toHaveBeenCalledTimes(1)
    fake.status = { ...signedOut, login: { state: "cancelled", verification_uri: url } }
    rerender(<WelcomeGate />)
    expect(screen.queryByRole("link")).toBeNull()
    expect(screen.getByRole("button", { name: labels["banner.signIn"] })).toBeEnabled()
  })

  it("allows cancellation during startup but never reopens a stale URL", () => {
    fake.status = { ...signedOut, login: { state: "starting", verification_uri: "https://server.example/device" } }
    render(<WelcomeGate />)
    expect(screen.queryByRole("link")).toBeNull()
    expect(screen.getByRole("button", { name: "Reopen browser" })).toBeDisabled()
    fireEvent.click(screen.getByRole("button", { name: "Cancel sign-in" }))
    expect(fake.cancel).toHaveBeenCalledTimes(1)
  })

  it.each([
    ["account_pending", "Waiting for administrator approval. No device is connected yet."],
    ["account_rejected", "This account was rejected. Ask an administrator to review it."],
  ] as const)("keeps the waiting layout and feedback during %s", (state, message) => {
    const url = "https://server.example/device"
    fake.status = { ...signedOut, login: { state: "authorization_pending", verification_uri: url } }
    const { rerender } = render(<WelcomeGate />)
    const gate = screen.getByTestId("login-required")
    const waiting = gate.textContent
    fake.status = { ...signedOut, login: { state, user_code: "ABCD-EFGH" } }
    rerender(<WelcomeGate />)
    expect(gate.textContent).toBe(waiting + message)
    expect(gate.querySelector("svg")).toBeInTheDocument()
    expect(screen.getByRole("status")).toHaveTextContent(message)
    expect(screen.getByRole("button", { name: "Cancel sign-in" })).toBeEnabled()
    expect(screen.getByRole("button", { name: "Reopen browser" })).toBeDisabled()
    expect(screen.queryByRole("link")).toBeNull()

    fake.status.login!.verification_uri = url
    rerender(<WelcomeGate />)
    expect(gate.textContent).toBe(waiting + message)
    fireEvent.click(screen.getByRole("link", { name: "Reopen browser" }))
    expect(fake.openURL.mock.calls).toEqual([[url]])
    expect(fake.start).not.toHaveBeenCalled()
    fireEvent.click(screen.getByRole("button", { name: "Cancel sign-in" }))
    expect(fake.cancel).toHaveBeenCalledTimes(1)
  })

  const rejected = (revision?: number) => meta({
    product_mode: "fofa", models_revision: revision,
    account_models: { state: "signed_out", reason: "rejected", models: 0 },
  })
  const restored: RemoteStatus = { ...signedOut, has_token: true, login: { state: "authorized" } }
  const rejection = desktopAccountEn["accountModels.reason.rejected"]

  it.each(["fofa", "zwai"] as const)("lets a rejected device sign in again on %s", async (palette) => {
    useApp.setState({ palette, meta: rejected(13) })
    fake.status = restored
    const { rerender } = render(<WelcomeGate />)
    const signIn = () => screen.getByRole("button", { name: "Sign in" })
    expect(screen.getByRole("status")).toHaveTextContent(rejection)
    expect(screen.getByRole("heading")).toHaveTextContent(desktopAccountEn["welcome.title"])
    expect(fake.start).not.toHaveBeenCalled()
    fake.start.mockRejectedValueOnce(new Error("offline"))
    fireEvent.click(signIn())
    expect(await screen.findByRole("alert")).toBeVisible()
    expect(signIn()).toBeEnabled()
    await act(async () => fireEvent.click(signIn()))
    expect(fake.start.mock.calls).toEqual([[false, true], [false, true]])
    fake.status = { ...signedOut, login: { state: "starting" } }
    rerender(<WelcomeGate />)
    expect(screen.getByRole("button", { name: "Cancel sign-in" })).toBeEnabled()
    fake.status = restored
    act(() => useApp.setState({ meta: rejected(13) }))
    expect(screen.getByRole("heading")).toHaveTextContent(desktopAccountEn["welcome.waiting"])
    expect(screen.getByRole("status")).not.toHaveTextContent(rejection)
    expect(screen.getByRole("button", { name: "Cancel sign-in" })).toBeDisabled()
    act(() => useApp.setState({ meta: rejected(15) }))
    expect(screen.getByRole("status")).toHaveTextContent(rejection)
    expect(signIn()).toBeEnabled()
    fake.status = { ...signedOut, login: { state: "starting" } }
    rerender(<WelcomeGate />)
    fake.status = restored
    rerender(<WelcomeGate />)
    expect(screen.getByRole("heading")).toHaveTextContent(desktopAccountEn["welcome.waiting"])
  })

  it("does not infer rejection from an older catalog without a reason", () => {
    useApp.setState({ meta: rejected() })
    fake.status = restored
    render(<WelcomeGate />)
    expect(screen.getByRole("button", { name: "Sign in" })).toBeEnabled()
    act(() => useApp.setState({ meta: meta({ product_mode: "fofa" }) }))
    expect(screen.getByRole("heading")).toHaveTextContent(desktopAccountEn["welcome.waiting"])
  })

  it("keeps an observed approval request separate from a rejected device catalog", () => {
    useApp.setState({ meta: rejected(13) })
    fake.status = { ...signedOut, login: { state: "account_rejected" } }
    const view = render(<WelcomeGate />)
    expect(screen.getByRole("status")).toHaveTextContent("This account was rejected")
    expect(screen.getByRole("status")).not.toHaveTextContent(rejection)
    fake.status = restored
    view.rerender(<WelcomeGate />)
    expect(screen.getByRole("heading")).toHaveTextContent(desktopAccountEn["welcome.waiting"])
    fake.unavailable = true
    view.rerender(<WelcomeGate />)
    expect(screen.getByRole("button", { name: "Reopen browser" })).toBeDisabled()
    act(() => useApp.setState({ meta: rejected(15) }))
    expect(screen.getByRole("button", { name: "Sign in" })).toBeDisabled()
    fake.unavailable = false
    view.rerender(<WelcomeGate />)
    expect(screen.getByRole("button", { name: "Sign in" })).toBeEnabled()
  })

  it("keeps the waiting screen inert after authorization until the workspace takes over", () => {
    fake.status = { ...signedOut, login: { state: "authorization_pending", verification_uri: "https://server.example/device" } }
    const { rerender } = render(<WelcomeGate />)
    const waiting = screen.getByTestId("login-required").textContent
    fake.status = { ...signedOut, has_token: true, login: { state: "authorized" } }
    rerender(<WelcomeGate />)
    expect(screen.getByTestId("login-required").textContent).toBe(waiting)
    expect(screen.queryByRole("link")).toBeNull()
    expect(screen.getByRole("button", { name: "Reopen browser" })).toBeDisabled()
    expect(screen.getByRole("button", { name: "Cancel sign-in" })).toBeDisabled()
    act(() => useApp.setState({ meta: meta({ product_mode: "fofa", account_models: { state: "ready", models: 1 } }) }))
    expect(screen.queryByTestId("login-required")).toBeNull()
  })

  it("keeps browser and reopen failures free of codes, copy instructions and plain URLs", async () => {
    const url = "https://server.example/device"
    fake.status = { ...signedOut, login: {
      state: "authorization_pending", user_code: "ABCD-EFGH", verification_uri: url, error_code: "browser_unavailable",
    } }
    fake.openURL.mockRejectedValueOnce(new Error(url))
    const { rerender } = render(<WelcomeGate />)
    const gate = screen.getByTestId("login-required")
    expect(gate).toHaveTextContent(desktopAccountEn["welcome.browserUnavailable"])
    expect(gate).not.toHaveTextContent(/ABCD|confirmation code|copy|https:|link below/i)
    expect(gate.querySelectorAll("a")).toHaveLength(1)
    fake.status = { ...signedOut, login: { state: "authorization_pending", verification_uri: url } }
    rerender(<WelcomeGate />)
    const reopen = screen.getByRole("link", { name: "Reopen browser" })
    fireEvent.click(reopen)
    await waitFor(() => expect(useToasts.getState().toasts).toHaveLength(1))
    expect(useToasts.getState().toasts[0].message).toBe(desktopAccountEn["welcome.browserUnavailable"])
    fireEvent.click(reopen)
    expect(fake.openURL.mock.calls).toEqual([[url], [url]])
    expect(fake.start).not.toHaveBeenCalled()
    expect(screen.getByRole("button", { name: "Cancel sign-in" })).toBeEnabled()
  })

  it("keeps cancellation available without a URL", () => {
    fake.status = { ...signedOut, login: { state: "authorization_pending", user_code: "ABCD-EFGH" } }
    render(<WelcomeGate />)
    expect(screen.getByTestId("login-required")).not.toHaveTextContent(/ABCD|confirmation code/i)
    expect(screen.getByRole("button", { name: "Reopen browser" })).toBeDisabled()
    expect(screen.queryByRole("link")).toBeNull()
    expect(screen.getByRole("button", { name: "Cancel sign-in" })).toBeEnabled()
  })

  it.each(["starting", "authorization_pending", "account_pending", "account_rejected", "authorized"] as const)(
    "keeps the waiting layout but withdraws actions when a read fails during %s", (state) => {
      fake.status = { ...signedOut, login: { state, user_code: "ABCD-EFGH", verification_uri: "https://server.example/old" } }
      const { rerender } = render(<WelcomeGate />)
      const heading = screen.getByRole("heading")
      fake.unavailable = true
      rerender(<WelcomeGate />)
      expect(heading).toHaveTextContent(desktopAccountEn["welcome.waiting"])
      expect(screen.getByRole("status")).toHaveTextContent("Cannot read connection status")
      expect(screen.getByRole("button", { name: "Cancel sign-in" })).toBeDisabled()
      expect(screen.getByRole("button", { name: "Reopen browser" })).toBeDisabled()
      expect(screen.getByTestId("login-required").querySelector("[href]")).toBeNull()
      expect(screen.getByTestId("login-required")).not.toHaveTextContent(/ABCD|https:|copy/i)
    },
  )

  it("uses only the recovered receipt for reopening and returns to welcome on expiry", () => {
    useApp.setState({ palette: "fofa" })
    fake.status = undefined
    fake.unavailable = true
    const { rerender } = render(<WelcomeGate />)
    expect(screen.getByRole("button", { name: "Sign in" })).toBeDisabled()
    const url = "https://server.example/new"
    fake.unavailable = false
    fake.status = { ...signedOut, login: { state: "authorization_pending", verification_uri: "https://server.example/old" } }
    rerender(<WelcomeGate />)
    fake.unavailable = true
    rerender(<WelcomeGate />)
    expect(screen.queryByRole("link")).toBeNull()
    expect(screen.getByRole("button", { name: "Cancel sign-in" })).toBeDisabled()
    fake.unavailable = false
    fake.status = { ...signedOut, login: { state: "authorization_pending", verification_uri: url } }
    rerender(<WelcomeGate />)
    fireEvent.click(screen.getByRole("link", { name: "Reopen browser" }))
    expect(fake.openURL.mock.calls).toEqual([[url]])
    fake.status = { ...signedOut, login: { state: "expired" } }
    rerender(<WelcomeGate />)
    expect(screen.getByRole("button", { name: "Sign in" })).toBeEnabled()
    fake.unavailable = true
    rerender(<WelcomeGate />)
    expect(screen.getByRole("button", { name: "Sign in" })).toBeDisabled()
    expect(screen.queryByRole("link")).toBeNull()
  })

  it("keeps the same sign-in request when switching desktop palettes", () => {
    useApp.setState({ palette: "fofa" })
    const { rerender } = render(<WelcomeGate />)
    const layer = screen.getByTestId("login-required-screen")
    const earth = () => layer.querySelector(".wb-home-earth")
    expect(earth()).toHaveAttribute("aria-hidden", "true")
    expect(screen.getByRole("heading")).toHaveClass("home-title-gradient")
    fireEvent.click(screen.getByRole("button", { name: "Sign in" }))
    const url = "https://server.example/device"
    fake.status = { ...signedOut, login: { state: "authorization_pending", user_code: "ABCD-EFGH", verification_uri: url } }
    rerender(<WelcomeGate />)
    const reopen = screen.getByRole("link", { name: "Reopen browser" })
    expect(earth()).toBeInTheDocument()
    expect(screen.getByRole("heading")).not.toHaveClass("home-title-gradient")
    expect(layer).not.toHaveTextContent(/ABCD|https:|copy/i)
    act(() => useApp.setState({ palette: "zwai" }))
    expect(earth()).toBeNull()
    act(() => useApp.setState({ palette: "fofa" }))
    expect(earth()).toBeInTheDocument()
    expect(reopen).toHaveAttribute("href", url)
    fireEvent.click(reopen)
    expect(fake.openURL.mock.calls).toEqual([[url]])
    expect(fake.start).toHaveBeenCalledTimes(1)
  })

  it("keeps the original Web gate on the FOFA palette", () => {
    window.history.replaceState(null, "", "/")
    useApp.setState({ palette: "fofa" })
    const url = "https://server.example/device"
    fake.status = { ...signedOut, login: { state: "authorization_pending", user_code: "ABCD-EFGH", verification_uri: url } }
    render(<WelcomeGate />)
    expect(screen.getByTestId("login-required-screen").querySelector(".wb-home-earth")).toBeNull()
    expect(screen.getByText("ABCD-EFGH")).toBeVisible()
    expect(screen.getByRole("link", { name: url })).toHaveAttribute("href", url)
    expect(screen.getByRole("link", { name: "Open sign-in page" })).toBeVisible()
  })
})

describe("first-run welcome", () => {
  it("asks a default install to sign in and leaves the account button usable", () => {
    useApp.setState({ meta: meta({ product_mode: "fofa", configured: false }) })
    render(<WelcomeGate />)
    expect(screen.getByTestId("login-required")).toBeTruthy()
    const screenLayer = screen.getByTestId("login-required-screen")
    expect(screenLayer.className).toContain("bg-background")
    expect(screenLayer.className).not.toContain("pointer-events-none")
    expect(screen.getByRole("button", { name: "Sign in to the official server" })).toBeTruthy()
    expect(screen.queryByRole("button", { name: "Not now" })).toBeNull()
    expect(screen.queryByRole("button", { name: "Use my own model service" })).toBeNull()
    fireEvent.keyDown(screen.getByTestId("login-required"), { key: "Escape" })
    expect(screen.getByTestId("login-required")).toBeTruthy()
  })

  it("leads with the server account and keeps the own-service path beside it", () => {
    render(<WelcomeGate />)
    const dialog = screen.getByRole("dialog", { name: "Welcome to FOFA One" })
    expect(dialog).toBeTruthy()
    expect(screen.getByRole("button", { name: "Sign in to the official server" })).toBeTruthy()
    expect(screen.getByRole("button", { name: "Use my own model service" })).toBeTruthy()
    expect(screen.getByRole("button", { name: "Not now" })).toBeTruthy()
  })

  it("signs in through the account link and shows the browser confirmation code", async () => {
    render(<WelcomeGate />)
    fireEvent.click(screen.getByRole("button", { name: "Sign in to the official server" }))
    await waitFor(() => expect(fake.start).toHaveBeenCalledWith(false, true))
    act(() => {
      fake.status = { ...signedOut, login: { state: "authorization_pending", user_code: "ABCD-EFGH" } }
      useApp.setState({ meta: meta() })
    })
    expect(await screen.findByText("ABCD-EFGH")).toBeTruthy()
    fireEvent.click(screen.getByRole("button", { name: "Cancel sign-in" }))
    await waitFor(() => expect(fake.cancel).toHaveBeenCalled())
  })

  it("remembers 'Not now' without touching any other setting", async () => {
    render(<WelcomeGate />)
    fireEvent.click(screen.getByRole("button", { name: "Not now" }))
    await waitFor(() => expect(fake.save).toHaveBeenCalledWith({ ui: { welcome_dismissed: true } }))
    await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull())
    expect(useApp.getState().meta?.ui?.welcome_dismissed).toBe(true)
    expect(useSettingsSheet.getState().open).toBe(false)
  })

  it("sends 'my own model service' to the Models page and settles the question", async () => {
    render(<WelcomeGate />)
    fireEvent.click(screen.getByRole("button", { name: "Use my own model service" }))
    await waitFor(() => expect(useSettingsSheet.getState()).toMatchObject({ open: true, section: "models" }))
    expect(fake.save).toHaveBeenCalledWith({ ui: { welcome_dismissed: true } })
    expect(screen.queryByRole("dialog")).toBeNull()
  })

  it("does not hide when the answer could not be saved", async () => {
    fake.save.mockRejectedValue(new Error("disk full"))
    render(<WelcomeGate />)
    fireEvent.click(screen.getByRole("button", { name: "Not now" }))
    await waitFor(() => expect(fake.save).toHaveBeenCalled())
    expect(screen.getByRole("dialog", { name: "Welcome to FOFA One" })).toBeTruthy()
    expect(useApp.getState().meta?.ui?.welcome_dismissed).toBeFalsy()
  })

  it("explains a signed-in account that has no models and still offers the own-service path", () => {
    const account: AccountModels = { state: "no_access", models: 0 }
    fake.status = { ...signedOut, has_token: true, login: { state: "authorized" } }
    useApp.setState({ meta: meta({ account_models: account }) })
    render(<WelcomeGate />)
    expect(screen.getByText(/cannot use server models/)).toBeTruthy()
    expect(screen.queryByRole("button", { name: "Sign in to the official server" })).toBeNull()
    expect(screen.getByRole("button", { name: "Use my own model service" })).toBeTruthy()
  })

  it("explains unavailable server sign-in without blocking the own-service path", () => {
    fake.status = { ...signedOut, login_available: false }
    render(<WelcomeGate />)
    expect((screen.getByRole("button", { name: "Sign in to the official server" }) as HTMLButtonElement).disabled).toBe(true)
    expect(screen.getByText(/Device sign-in is unavailable/)).toBeTruthy()
    expect((screen.getByRole("button", { name: "Use my own model service" }) as HTMLButtonElement).disabled).toBe(false)
  })

  it("stays out of the way once models exist, was answered, or the engine is restoring", () => {
    for (const patch of [
      { configured: true },
      { ui: { welcome_dismissed: true } as Meta["ui"] },
      { startup: "restoring" as const },
    ]) {
      useApp.setState({ meta: meta(patch) })
      const { unmount } = render(<WelcomeGate />)
      expect(screen.queryByRole("dialog")).toBeNull()
      unmount()
    }
  })
})
