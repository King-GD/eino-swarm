import { act, fireEvent, render, screen, waitFor, within } from "@testing-library/react"
import { beforeEach, describe, expect, it, vi } from "vitest"

import { DestRail } from "./dest-rail"
import { DesktopAccountMenu } from "./desktop-account-menu"
import { showLoginGate } from "@/lib/account-models"
import { refreshMetaAndModels } from "@/store/app-models"
import type { Meta, RemoteStatus } from "@/lib/types"
import { useApp } from "@/store/app"
import { useSettingsSheet } from "@/store/settings-sheet"
import { resetToasts, useToasts } from "@/store/toasts"

const fake = vi.hoisted(() => ({
  status: undefined as RemoteStatus | undefined,
  unavailable: false,
  busy: false,
  refresh: vi.fn(async () => {}),
  isCurrent: vi.fn(() => true),
  perform: vi.fn(async (action: () => Promise<RemoteStatus>, accepted?: (status: RemoteStatus) => void) => {
    const receipt = await action()
    accepted?.(receipt)
  }),
  start: vi.fn(),
  cancel: vi.fn(),
  logout: vi.fn(),
  settings: vi.fn(),
  saveSettings: vi.fn(),
  remoteStatus: vi.fn(),
  meta: vi.fn(async (): Promise<Partial<Meta>> => ({ product_mode: "local" })),
  models: vi.fn(async () => ({ models: [] })),
}))

vi.mock("@/lib/use-remote-status", () => ({
  useDesktopAccount: () => ({
    status: fake.status, unavailable: fake.unavailable, busy: fake.busy,
    refresh: fake.refresh, perform: fake.perform, isCurrent: fake.isCurrent,
  }),
}))
vi.mock("@/lib/api", () => ({
  api: {
    threads: async () => [],
    clients: async () => ({ enabled: false, pending: false, tools: [] }),
    startRemoteLogin: fake.start,
    cancelRemoteLogin: fake.cancel,
    logoutRemote: fake.logout,
    settings: fake.settings,
    saveSettings: fake.saveSettings,
    remoteStatus: fake.remoteStatus,
    meta: fake.meta,
    models: fake.models,
  },
}))

const anonymous: RemoteStatus = {
  enabled: false, hub_url: "https://configured.example", auth_mode: "independent",
  has_token: false, online: false, login_available: true,
}
const props = { onSettings: vi.fn(), onToggleTheme: vi.fn(), onToggleLocale: vi.fn() }

function openMenu() {
  const trigger = screen.getByRole("button", { name: "Account" })
  trigger.focus()
  fireEvent.keyDown(trigger, { key: "ArrowDown" })
  return screen.getByRole("menu")
}

function openAccount() {
  const menu = openMenu()
  fireEvent.click(within(menu).getByRole("menuitem", { name: /Sign in|Account details/ }))
  return screen.getByRole("dialog", { name: "Account" })
}

function animateMenuExit() {
  const computedStyle = window.getComputedStyle.bind(window)
  return vi.spyOn(window, "getComputedStyle").mockImplementation((element, pseudo) => {
    const original = computedStyle(element, pseudo)
    if (element.getAttribute("role") !== "menu") return original
    // Radix Presence sees live computed CSS in a browser. jsdom needs a
    // live animation name to retain the closed menu until animationend.
    return new Proxy(original, {
      get(target, key) {
        if (key === "animationName") return element.getAttribute("data-state") === "closed" ? "menu-exit" : "menu-enter"
        const value = Reflect.get(target, key, target)
        return typeof value === "function" ? value.bind(target) : value
      },
    })
  })
}

beforeEach(() => {
  vi.clearAllMocks()
  fake.status = anonymous
  fake.unavailable = false
  fake.busy = false
  fake.start.mockResolvedValue({ ...anonymous, auth_mode: "account", enabled: true, login: { state: "authorization_pending" } })
  fake.cancel.mockResolvedValue({ ...anonymous, login: { state: "cancelled" } })
  fake.logout.mockResolvedValue({ ...anonymous, auth_mode: "account", login: { state: "signed_out" } })
  fake.saveSettings.mockResolvedValue({})
  useApp.setState({ meta: undefined })
  useSettingsSheet.setState({ open: false, section: "general" })
  resetToasts()
})

describe("desktop account entry", () => {
  it("restores avatar focus on a later Escape after opening Settings from the account dialog", async () => {
    render(<DestRail {...props} />)
    const dialog = openAccount()
    await act(async () => { await new Promise((resolve) => setTimeout(resolve, 0)) })
    fireEvent.click(within(dialog).getByRole("button", { name: "Connection settings" }))
    await act(async () => { await new Promise((resolve) => setTimeout(resolve, 0)) })
    useSettingsSheet.setState({ open: false, section: "general" })
    const menu = openMenu()
    within(menu).getByRole("menuitem", { name: "Sign in" }).focus()
    await act(async () => {
      fireEvent.keyDown(menu, { key: "Escape" })
      await new Promise((resolve) => setTimeout(resolve, 0))
    })
    expect(screen.getByRole("button", { name: "Account" })).toHaveFocus()
  })

  it("hands connection settings focus away from a menu that would retain its exit animation", async () => {
    const style = animateMenuExit()
    try {
      render(<DestRail {...props} />)
      const avatar = screen.getByRole("button", { name: "Account" })
      const menu = openMenu()
      fireEvent.click(within(menu).getByRole("menuitem", { name: "Connection settings" }))
      await act(async () => { await new Promise((resolve) => setTimeout(resolve, 0)) })
      expect(useSettingsSheet.getState()).toMatchObject({ open: true, section: "remote" })
      expect(menu).not.toBeInTheDocument()
      // Settings owns the next focus target. Restoring the old menu trigger
      // would be an outside-focus event on that newly opened nonmodal sheet.
      expect(avatar).not.toHaveFocus()
    } finally {
      style.mockRestore()
    }
  })

  it("keeps the account dialog open when the selected menu would retain an exit animation", async () => {
    const style = animateMenuExit()
    try {
      render(<DestRail {...props} />)
      const menu = openMenu()
      const item = within(menu).getByRole("menuitem", { name: "Sign in" })
      fireEvent.click(item)
      const dialog = screen.getByRole("dialog", { name: "Account" })
      await act(async () => { await Promise.resolve() })
      const leave = new Event("pointerout", { bubbles: true })
      Object.defineProperties(leave, {
        pointerType: { value: "mouse" },
        relatedTarget: { value: within(dialog).getByRole("button", { name: "Connection settings" }) },
      })
      // A disappearing menu item fires this transition when the dialog covers
      // it. A retained Radix menu then focuses itself and dismisses the dialog.
      fireEvent(item, leave)
      await act(async () => { await Promise.resolve() })
      expect(screen.getByRole("dialog", { name: "Account" })).toBeVisible()
      expect(menu).not.toBeInTheDocument()
    } finally {
      style.mockRestore()
    }
  })

  it.each(["starting", "authorization_pending", "account_pending", "account_rejected", "access_denied", "expired", "error"] as const)(
    "hides sign-out during %s even with a saved credential", (state) => {
      fake.status = { ...anonymous, enabled: true, auth_mode: "account", has_token: true, login: { state } }
      render(<DestRail {...props} />)
      const menu = openMenu()
      expect(within(menu).queryByRole("menuitem", { name: /sign.?out/i })).not.toBeInTheDocument()
      fireEvent.click(within(menu).getByRole("menuitem", { name: "Account details" }))
      const panel = screen.getByRole("dialog", { name: "Account" })
      expect(within(panel).queryByRole("button", { name: /sign.?out/i })).not.toBeInTheDocument()
    },
  )

  it("disables account mutations while another client is signing out", () => {
    fake.status = { ...anonymous, enabled: true, auth_mode: "account", has_token: true,
      login: { state: "signing_out" as NonNullable<RemoteStatus["login"]>["state"] } }
    render(<DestRail {...props} />)
    const menu = openMenu()
    expect(within(menu).getByText("Signing out of this PC…")).toBeVisible()
    expect(within(menu).queryByRole("menuitem", { name: "Sign out" })).not.toBeInTheDocument()
    fireEvent.click(within(menu).getByRole("menuitem", { name: "Account details" }))
    const panel = screen.getByRole("dialog", { name: "Account" })
    expect(within(panel).queryByRole("button", { name: "Sign out" })).not.toBeInTheDocument()
    for (const button of within(panel).getAllByRole("button", { name: /Sign in|Reconnect as a new device/ })) {
      expect(button).toBeDisabled()
    }
    expect(fake.start).not.toHaveBeenCalled()
    expect(fake.logout).not.toHaveBeenCalled()
  })

  it("explains an unsupported Gateway logout without reporting that local credentials were cleared", () => {
    fake.status = { ...anonymous, enabled: true, auth_mode: "account", has_token: true,
      login: { state: "error", error_code: "logout_unsupported" } }
    render(<DestRail {...props} />)
    const panel = openAccount()
    expect(within(panel).getByText("This Gateway needs an update before this PC can sign out safely. Your sign-in credential has been retained.")).toBeVisible()
    expect(fake.logout).not.toHaveBeenCalled()
  })

  it("adds an anonymous local avatar after Settings without starting login or fetching an image", () => {
    render(<DestRail {...props} />)
    const rail = screen.getByTestId("dest-rail")
    const avatar = within(rail).getByRole("button", { name: "Account" })
    expect(rail.lastElementChild?.lastElementChild).toContainElement(avatar)
    expect(avatar.querySelector("svg")).toBeInTheDocument()
    expect(avatar.querySelector("img")).toBeNull()
    expect(within(rail).getByRole("button", { name: "Settings" })).toBeInTheDocument()
    expect(within(rail).getByRole("button", { name: "App menu" })).toBeInTheDocument()
    expect(fake.start).not.toHaveBeenCalled()
    expect(fake.logout).not.toHaveBeenCalled()
  })

  it("opens an independent login dialog and only the explicit sign-in enables account mode", async () => {
    render(<DestRail {...props} />)
    const menu = openMenu()
    expect(fake.start).not.toHaveBeenCalled()
    fireEvent.click(within(menu).getByRole("menuitem", { name: "Sign in" }))
    const dialog = screen.getByRole("dialog", { name: "Account" })
    expect(within(dialog).getByText("You can keep using local conversations without signing in.")).toBeVisible()
    expect(useSettingsSheet.getState().open).toBe(false)
    await waitFor(() => expect(fake.start).toHaveBeenCalledWith(false, true))
    expect(fake.perform).toHaveBeenCalledOnce()
  })

  it.each([
    ["nosec_alvaro_0123456789abcdef", " Álvaro García ", "Álvaro García", "Á"],
    ["nosec_名字_2_0123456789abcdef", " ", "名字_2", "名"],
    ["nosec_名字_2_0123456789abcdeg", undefined, "nosec_名字_2_0123456789abcdeg", "N"],
    ["álvaro", undefined, "álvaro", "Á"],
  ] as const)("shows the account label for %s without claiming PC connectivity", (username, display_name, name, initial) => {
    const login = { state: "authorized" as const, username, display_name }
    fake.status = { ...anonymous, enabled: true, auth_mode: "account", has_token: true, login }
    render(<DestRail {...props} />)
    const trigger = screen.getByRole("button", { name: "Account" })
    expect(trigger).toHaveTextContent(initial)
    expect(trigger.querySelector("img")).toBeNull()
    const menu = openMenu()
    expect(within(menu).getByText(name)).toBeVisible()
    expect(within(menu).getByText("Signed in · PC offline")).toBeVisible()
    const dialog = (() => {
      fireEvent.click(within(menu).getByRole("menuitem", { name: "Account details" }))
      return screen.getByRole("dialog", { name: "Account" })
    })()
    expect(within(dialog).getByText("Authorized. Waiting for this PC to connect to the hub.")).toBeVisible()
    expect(within(dialog).getByRole("switch", { name: "This PC's connection" })).toBeChecked()
    expect(within(dialog).getByText(`Account: ${name}`)).toBeVisible()
  })

  it("shows a public avatar and returns to the initial when the image cannot load", () => {
    const picture = "https://images.fofa.info/a.png?sig=a+b&v=1"
    fake.status = {
      ...anonymous, enabled: true, auth_mode: "account", has_token: true,
      login: { state: "authorized", display_name: "Ada", avatar_url: picture },
    }
    render(<DestRail {...props} />)
    const trigger = screen.getByRole("button", { name: "Account" })
    const image = trigger.querySelector("img")
    expect(image).toHaveAttribute("src", picture)
    expect(image).toHaveAttribute("referrerpolicy", "no-referrer")
    expect(trigger).not.toHaveTextContent("A")
    fireEvent.error(image!)
    expect(trigger.querySelector("img")).toBeNull()
    expect(trigger).toHaveTextContent("A")
  })

  it("does not request an avatar address that is not a public image URL", () => {
    fake.status = {
      ...anonymous, enabled: true, auth_mode: "account", has_token: true,
      login: { state: "authorized", display_name: "Ada", avatar_url: "javascript:alert(1)" },
    }
    render(<DestRail {...props} />)
    const trigger = screen.getByRole("button", { name: "Account" })
    expect(trigger.querySelector("img")).toBeNull()
    expect(trigger).toHaveTextContent("A")
  })

  it("says an authorized connection that is off is not waiting, and turning it on keeps the saved remote", async () => {
    const saved = {
      enabled: false, hub_url: "https://configured.example", auth_mode: "account" as const,
      thread_limit: 5, summary_chars: 280, open_turns: 6, event_chars: 4000, watch_events: 80,
      keep_awake: true, display_name: "this-pc",
    }
    fake.status = { ...anonymous, auth_mode: "account", has_token: true, login: { state: "authorized", display_name: "Ada" } }
    fake.settings.mockResolvedValue({ remote: saved })
    fake.saveSettings.mockResolvedValue({})
    fake.remoteStatus.mockResolvedValue({ ...fake.status, enabled: true })
    render(<DestRail {...props} />)
    const menu = openMenu()
    expect(within(menu).getByText("Signed in · PC connection is off")).toBeVisible()
    expect(within(menu).queryByText("Signed in · PC offline")).not.toBeInTheDocument()
    fireEvent.click(within(menu).getByRole("menuitem", { name: "Account details" }))
    const dialog = screen.getByRole("dialog", { name: "Account" })
    expect(within(dialog).getByText("Signed in, but this PC's connection is off, so it is not connecting to the hub.")).toBeVisible()
    expect(within(dialog).queryByText("Authorized. Waiting for this PC to connect to the hub.")).not.toBeInTheDocument()
    const toggle = within(dialog).getByRole("switch", { name: "This PC's connection" })
    expect(toggle).not.toBeChecked()
    fireEvent.click(toggle)
    await waitFor(() => expect(fake.saveSettings).toHaveBeenCalledWith({ remote: { ...saved, enabled: true } }))
    expect(fake.start).not.toHaveBeenCalled()
    expect(fake.remoteStatus).toHaveBeenCalledOnce()
  })

  it("says a recorded connection failure is not still waiting", () => {
    fake.status = {
      ...anonymous, enabled: true, auth_mode: "account", has_token: true, online: false,
      error: "remote: authorized host connection failed",
      login: { state: "authorized", display_name: "Ada" },
    }
    render(<DestRail {...props} />)
    expect(within(openMenu()).getByText("Signed in · PC could not connect")).toBeVisible()
    expect(screen.queryByText("remote: authorized host connection failed")).not.toBeInTheDocument()
  })

  it.each([
    ["authorization_pending", "Awaiting browser authorization", "Complete sign-in and authorize this PC in your browser."],
    ["account_pending", "Waiting for approval", "Waiting for administrator approval. No device is connected yet."],
    ["account_rejected", "Account rejected", "This account was rejected. Ask an administrator to review it."],
    ["access_denied", "Access denied", "This account cannot connect devices. Contact an administrator."],
  ] as const)("keeps %s truthful and preserves public approval details", async (state, summary, detail) => {
    fake.status = { ...anonymous, enabled: true, auth_mode: "account", login: { state, username: "pending-user", user_code: "ABCD-1234", host_fp: "public-fingerprint" } }
    render(<DestRail {...props} />)
    const menu = openMenu()
    expect(within(menu).getByText(summary)).toBeVisible()
    fireEvent.click(within(menu).getByRole("menuitem", { name: "Account details" }))
    const dialog = screen.getByRole("dialog", { name: "Account" })
    expect(within(dialog).getByText(detail)).toBeVisible()
    expect(within(dialog).getByText("ABCD-1234")).toBeVisible()
    expect(within(dialog).getByText("public-fingerprint")).toBeVisible()
    expect(screen.getByRole("button", { name: "Account" })).not.toHaveTextContent("P")
  })

  it("reports unreadable status as unknown and offers a read retry instead of a false signed-out state", async () => {
    fake.unavailable = true
    fake.status = { ...anonymous, auth_mode: "account", has_token: true, login: { state: "authorized", username: "alice" } }
    render(<DestRail {...props} />)
    const menu = openMenu()
    expect(within(menu).getByText("Account status unavailable")).toBeVisible()
    expect(screen.getByRole("button", { name: "Account" })).not.toHaveTextContent("A")
    fireEvent.click(within(menu).getByRole("menuitem", { name: "Refresh account status" }))
    expect(fake.refresh).toHaveBeenCalledOnce()
    expect(fake.start).not.toHaveBeenCalled()
  })

  it.each([
    ["menu", "fofa", true, "signed_out", true],
    ["details", "fofa", true, "signed_out", true],
    ["details", "fofa", true, "error", false],
    ["details", "fofa", true, "cancelled", false],
    ["menu", "local", true, "signed_out", false],
    ["menu", "fofa", false, "signed_out", false],
    ["details", "local", true, "signed_out", false],
    ["details", "fofa", false, "signed_out", false],
  ] as const)("handles %s sign-out in %s (desktop %s, %s)", async (entry, mode, desktop, state, closes) => {
    window.history.replaceState(null, "", desktop ? "/?shell=desktop" : "/")
    try {
      useApp.setState({ meta: { product_mode: mode, models_revision: 12, account_models: { state: "ready" } } as Meta })
      fake.status = { ...anonymous, auth_mode: "account", login: { state: "authorized" } }
      const receipt: RemoteStatus = { ...anonymous, auth_mode: "account", login: { state } }
      let finish!: (value: RemoteStatus) => void
      fake.logout.mockReturnValueOnce(new Promise((resolve) => { finish = resolve }))
      const { rerender } = render(<DesktopAccountMenu />)
      if (entry === "menu") fireEvent.click(within(openMenu()).getByRole("menuitem", { name: "Sign out" }))
      else fireEvent.click(within(openAccount()).getByRole("button", { name: "Sign out" }))
      expect(fake.logout).toHaveBeenCalledOnce()
      fake.busy = true
      rerender(<DesktopAccountMenu />)
      // Metadata alone cannot dismiss the panel while the operation is pending.
      if (entry === "details") {
        await act(async () => {
          useApp.setState({ meta: { product_mode: mode, account_models: { state: "signed_out" } } as Meta })
        })
      }
      if (entry === "menu" && closes) expect(screen.queryByRole("dialog")).not.toBeInTheDocument()
      else expect(screen.getByTestId("desktop-account-dialog")).toBeVisible()
      await act(async () => { finish(receipt) })
      fake.status = receipt
      fake.busy = false
      rerender(<DesktopAccountMenu />)
      if (closes) {
        expect(screen.queryByTestId("desktop-account-dialog")).not.toBeInTheDocument()
        expect(showLoginGate(useApp.getState().meta)).toBe(true)
        if (entry === "menu") expect(useApp.getState().meta?.models_revision).toBeUndefined()
        else expect(useApp.getState().meta?.account_models?.state).toBe("signed_out")
        // Let the previous Radix focus scope restore focus to the trigger.
        await act(async () => { await new Promise((resolve) => setTimeout(resolve, 0)) })
        // After sign-out, menu sign-in hands off to the welcome screen.
        const login = within(openMenu()).getByRole("menuitem", { name: "Sign in" })
        await act(async () => { fireEvent.click(login) })
        expect(fake.start).toHaveBeenCalledExactlyOnceWith(false, true)
        expect(screen.queryByTestId("desktop-account-dialog")).toBeNull()
        fake.status = { ...receipt, login: { state: "authorization_pending" } }
        rerender(<DesktopAccountMenu />)
        const reopened = openAccount()
        await act(async () => {
          useApp.setState({ meta: { product_mode: mode, account_models: { state: "signed_out" } } as Meta })
        })
        rerender(<DesktopAccountMenu />)
        expect(reopened).toBeVisible()
      } else {
        expect(screen.getByTestId("desktop-account-dialog")).toBeVisible()
      }
    } finally {
      window.history.replaceState(null, "", "/")
    }
  })

  it.each([
    ["fofa", true, true, false],
    ["fofa", true, false, false],
    ["local", true, true, true],
    [undefined, true, true, true],
    ["fofa", false, false, true],
  ] as const)("starts menu sign-in in %s (desktop %s, cold %s)", async (mode, desktop, cold, panel) => {
    window.history.replaceState(null, "", desktop ? "/?shell=desktop" : "/")
    try {
      const meta = { product_mode: mode, account_models: { state: "signed_out" } } as Meta
      if (cold) fake.meta.mockResolvedValueOnce(meta)
      else useApp.setState({ meta })
      render(<DesktopAccountMenu />)
      const login = within(openMenu()).getByRole("menuitem", { name: "Sign in" })
      await act(async () => { fireEvent.click(login) })
      expect(fake.start).toHaveBeenCalledExactlyOnceWith(false, true)
      expect(!!screen.queryByTestId("desktop-account-dialog")).toBe(panel)
      expect(fake.meta).toHaveBeenCalledTimes(cold ? 1 : 0)
      if (!panel) expect(showLoginGate(useApp.getState().meta)).toBe(true)
    } finally {
      window.history.replaceState(null, "", "/")
    }
  })

  it.each(["login", "logout"])("retains a restoring snapshot when cold %s is refused, then retries", async (action) => {
    window.history.replaceState(null, "", "/?shell=desktop")
    try {
      const logout = action === "logout"
      const meta = {
        product_mode: "fofa", startup: "restoring", models_revision: logout ? 12 : 13,
        account_models: { state: logout ? "ready" : "signed_out", models: logout ? 1 : 0 },
      } as Meta
      fake.meta.mockResolvedValueOnce(meta)
      if (logout) fake.status = { ...anonymous, auth_mode: "account", login: { state: "authorized" } }
      const post = logout ? fake.logout : fake.start
      post.mockRejectedValueOnce(new Error("restoring"))
      render(<DesktopAccountMenu />)
      const submit = () => within(openMenu()).getByRole("menuitem", { name: logout ? "Sign out" : "Sign in" })
      const first = submit()
      await act(async () => { fireEvent.click(first) })
      expect(post).toHaveBeenCalledOnce()
      expect(useApp.getState().meta).toEqual(meta)
      expect(showLoginGate(useApp.getState().meta)).toBe(!logout)
      const retry = submit()
      await act(async () => { fireEvent.click(retry) })
      expect(post).toHaveBeenCalledTimes(2)
      expect(fake.meta).toHaveBeenCalledOnce()
      expect(useApp.getState().meta?.startup).toBe("restoring")
      expect(showLoginGate(useApp.getState().meta)).toBe(true)
      expect(screen.queryByTestId("desktop-account-dialog")).toBeNull()
    } finally {
      window.history.replaceState(null, "", "/")
    }
  })

  it("does not submit a cold account action after the account changes during discovery", async () => {
    window.history.replaceState(null, "", "/?shell=desktop")
    try {
      fake.isCurrent.mockReturnValueOnce(false)
      fake.meta.mockResolvedValueOnce({ product_mode: "fofa" })
      render(<DesktopAccountMenu />)
      const login = within(openMenu()).getByRole("menuitem", { name: "Sign in" })
      await act(async () => { fireEvent.click(login) })
      expect(fake.start).not.toHaveBeenCalled()
      expect(useApp.getState().meta).toBeUndefined()
      expect(screen.queryByRole("dialog")).toBeNull()
    } finally {
      window.history.replaceState(null, "", "/")
    }
  })

  it.each(["menu", "details"])("resolves the desktop mode before %s sign-out when the account loads first", async (entry) => {
    window.history.replaceState(null, "", "/?shell=desktop")
    try {
      fake.status = { ...anonymous, auth_mode: "account", login: { state: "authorized" } }
      fake.meta.mockRejectedValueOnce(new Error("offline"))
      const ready = { product_mode: "fofa", models_revision: 12, account_models: { state: "ready", models: 1 } } as const
      fake.meta.mockResolvedValueOnce(ready)
      render(<DesktopAccountMenu />)
      const panel = entry === "details" ? openAccount() : undefined
      const signOut = () => panel
        ? within(panel).getByRole("button", { name: "Sign out" })
        : within(openMenu()).getByRole("menuitem", { name: "Sign out" })
      const first = signOut()
      await act(async () => { fireEvent.click(first) })
      expect(fake.logout).not.toHaveBeenCalled()
      expect(useApp.getState().meta).toBeUndefined()
      if (panel) expect(within(panel).getByRole("alert")).toBeVisible()
      else expect(useToasts.getState().toasts).toHaveLength(1)

      let finish!: (status: RemoteStatus) => void
      fake.logout.mockReturnValueOnce(new Promise((resolve) => { finish = resolve }))
      const retry = signOut()
      await act(async () => { fireEvent.click(retry) })
      expect(fake.logout).toHaveBeenCalledOnce()
      expect(fake.models).not.toHaveBeenCalled()
      expect(screen.queryByRole("dialog")).toBe(panel ?? null)
      expect(showLoginGate(useApp.getState().meta)).toBe(false)
      await act(async () => { finish({ ...anonymous, auth_mode: "account", login: { state: "signed_out" } }) })
      expect(screen.queryByRole("dialog")).toBeNull()
      expect(showLoginGate(useApp.getState().meta)).toBe(true)
      expect(useApp.getState().meta?.models_revision).toBeUndefined()
    } finally {
      window.history.replaceState(null, "", "/")
    }
  })

  it("keeps menu sign-out out of the dialog and preserves details opened during retry", async () => {
    window.history.replaceState(null, "", "/?shell=desktop")
    try {
      useApp.setState({ meta: { product_mode: "fofa", account_models: { state: "ready" } } as Meta })
      fake.status = { ...anonymous, auth_mode: "account", login: { state: "authorized" } }
      fake.logout.mockRejectedValueOnce(new Error("private error"))
      const view = render(<DesktopAccountMenu />)
      const signOut = within(openMenu()).getByRole("menuitem", { name: "Sign out" })
      await act(async () => { fireEvent.click(signOut) })
      expect(screen.queryByRole("dialog")).not.toBeInTheDocument()
      expect(useToasts.getState().toasts.map((toast) => toast.message)).toEqual([
        "The account action could not finish. Refresh the status or try again.",
      ])
      expect(showLoginGate(useApp.getState().meta)).toBe(false)

      fake.status = { ...fake.status, has_token: true, login: { state: "error", host_id: "host", user_id: "user" } }
      let finish!: (value: RemoteStatus) => void
      fake.logout.mockReturnValueOnce(new Promise((resolve) => { finish = resolve }))
      view.rerender(<DesktopAccountMenu />)
      fireEvent.click(within(openMenu()).getByRole("menuitem", { name: "Retry sign-out" }))
      fake.busy = true
      view.rerender(<DesktopAccountMenu />)
      expect(screen.queryByRole("dialog")).not.toBeInTheDocument()
      await waitFor(() => expect(screen.getByTestId("desktop-account-trigger")).toHaveFocus())
      const panel = openAccount()
      expect(within(panel).getByRole("button", { name: "Retry sign-out" })).toBeDisabled()
      await act(async () => { finish({ ...anonymous, auth_mode: "account", login: { state: "signed_out" } }) })
      expect(showLoginGate(useApp.getState().meta)).toBe(true)
      expect(screen.getByTestId("desktop-account-dialog")).toBe(panel)
      expect(useToasts.getState().toasts).toHaveLength(0)
      expect(fake.logout).toHaveBeenCalledTimes(2)
    } finally {
      window.history.replaceState(null, "", "/")
    }
  })

  it.each([false, true])("applies an accepted sign-out after Escape (reopen %s)", async (reopen) => {
    window.history.replaceState(null, "", "/?shell=desktop")
    try {
      useApp.setState({ meta: { product_mode: "fofa", account_models: { state: "ready" } } as Meta })
      fake.status = { ...anonymous, auth_mode: "account", login: { state: "authorized" } }
      let finish!: (value: RemoteStatus) => void
      fake.logout.mockReturnValueOnce(new Promise((resolve) => { finish = resolve }))
      const view = render(<DesktopAccountMenu />)
      fireEvent.click(within(openAccount()).getByRole("button", { name: "Sign out" }))
      fake.busy = true
      view.rerender(<DesktopAccountMenu />)
      const original = screen.getByTestId("desktop-account-dialog")
      fireEvent.keyDown(original, { key: "Escape" })
      await waitFor(() => expect(original).not.toBeInTheDocument())
      const next = reopen ? openAccount() : null
      expect(showLoginGate(useApp.getState().meta)).toBe(false)
      await act(async () => {
        fake.status = { ...anonymous, auth_mode: "account", login: { state: "signed_out" } }
        fake.busy = false
        finish(fake.status)
      })
      view.rerender(<DesktopAccountMenu />)
      expect(showLoginGate(useApp.getState().meta)).toBe(true)
      expect(screen.queryByTestId("desktop-account-dialog")).toBe(next)
      expect(fake.logout).toHaveBeenCalledOnce()
    } finally {
      window.history.replaceState(null, "", "/")
    }
  })

  it.each(["sidebar", "capabilities"])("rejects a late %s catalog without losing sign-out", async (source) => {
    window.history.replaceState(null, "", "/?shell=desktop")
    try {
      const ready = { product_mode: "fofa", models_revision: 12, account_models: { state: "ready", models: 1 } } as const
      useApp.setState({ meta: ready as Meta, modelsRevision: 12 })
      fake.status = { ...anonymous, auth_mode: "account", login: { state: "authorized" } }
      const { rerender } = render(<DesktopAccountMenu />)
      const panel = openAccount()
      let release!: (value: typeof ready) => void
      fake.meta.mockReturnValueOnce(new Promise<typeof ready>((resolve) => { release = resolve }))
      const read = source === "sidebar" ? useApp.getState().syncThreads() : refreshMetaAndModels()
      const receipt: RemoteStatus = { ...anonymous, auth_mode: "account", login: { state: "signed_out" } }
      fake.logout.mockResolvedValueOnce(receipt)
      await act(async () => { fireEvent.click(within(panel).getByRole("button", { name: "Sign out" })) })
      fake.status = receipt
      rerender(<DesktopAccountMenu />)
      expect(showLoginGate(useApp.getState().meta)).toBe(true)
      await act(async () => { release(ready); await read })
      expect(showLoginGate(useApp.getState().meta)).toBe(true)
      expect(screen.queryByTestId("desktop-account-dialog")).not.toBeInTheDocument()
    } finally {
      window.history.replaceState(null, "", "/")
    }
  })

  it("uses real logout, keeps errors visible, and does not clear the confirmed account locally", async () => {
    fake.status = { ...anonymous, enabled: true, auth_mode: "account", has_token: true, login: { state: "authorized", username: "alice" } }
    fake.logout.mockRejectedValue(new Error("private-credential-must-not-render"))
    render(<DestRail {...props} />)
    const dialog = openAccount()
    fireEvent.click(within(dialog).getByRole("button", { name: "Sign out" }))
    await waitFor(() => expect(fake.logout).toHaveBeenCalledOnce())
    expect(fake.cancel).not.toHaveBeenCalled()
    expect(await within(dialog).findByRole("alert")).toHaveTextContent("The account action could not finish. Refresh the status or try again.")
    expect(screen.queryByText("private-credential-must-not-render")).not.toBeInTheDocument()
    expect(screen.getByRole("button", { name: "Account" })).toHaveTextContent("A")
  })

  it("preserves explicit new-device confirmation and enables account mode only after confirmation", async () => {
    fake.status = { ...anonymous, enabled: true, auth_mode: "account", login: { state: "error", error_code: "device_conflict" } }
    render(<DestRail {...props} />)
    const dialog = openAccount()
    fireEvent.click(within(dialog).getByRole("button", { name: "Reconnect as a new device" }))
    expect(fake.start).not.toHaveBeenCalled()
    const confirm = screen.getByRole("dialog", { name: "Reconnect as a new device?" })
    fireEvent.click(within(confirm).getByRole("button", { name: "Confirm reconnect" }))
    await waitFor(() => expect(fake.start).toHaveBeenCalledWith(true, true))
  })

  it("closes the keyboard menu with Escape and restores avatar focus", async () => {
    render(<DestRail {...props} />)
    const menu = openMenu()
    await act(async () => {
      fireEvent.keyDown(menu, { key: "Escape" })
      await new Promise((resolve) => setTimeout(resolve, 0))
    })
    expect(screen.queryByRole("menu")).not.toBeInTheDocument()
    expect(screen.getByRole("button", { name: "Account" })).toHaveFocus()
    expect(fake.start).not.toHaveBeenCalled()
  })

  it("keeps the connection settings link explicit and closes the account dialog", async () => {
    render(<DestRail {...props} />)
    const dialog = openAccount()
    fireEvent.click(within(dialog).getByRole("button", { name: "Connection settings" }))
    expect(useSettingsSheet.getState()).toMatchObject({ open: true, section: "remote" })
    await act(async () => {})
    expect(screen.queryByRole("dialog", { name: "Account" })).not.toBeInTheDocument()
  })

  it("shows a portrait in account details and writes local after three clicks", async () => {
    render(<DestRail {...props} />)
    const dialog = openAccount()
    const portrait = within(dialog).getByTestId("account-portrait")
    expect(portrait.querySelector("svg")).toBeTruthy()
    fireEvent.click(portrait)
    fireEvent.click(portrait)
    expect(fake.saveSettings).not.toHaveBeenCalled()
    fireEvent.click(portrait)
    expect(fake.saveSettings).not.toHaveBeenCalled()
    fireEvent.click(screen.getByRole("button", { name: "Switch mode" }))
    await waitFor(() => expect(fake.saveSettings).toHaveBeenCalledWith({ product: { mode: "local" } }))
    expect(fake.saveSettings).toHaveBeenCalledTimes(1)
  })

  it("names the target mode in the confirmation and leaves the mode alone when it is cancelled", async () => {
    useApp.setState({ meta: { product_mode: "local" } as Meta })
    render(<DestRail {...props} />)
    const dialog = openAccount()
    const portrait = within(dialog).getByTestId("account-portrait")
    fireEvent.click(portrait)
    fireEvent.click(portrait)
    fireEvent.click(portrait)
    const target = "Switch to gateway mode?"
    const confirm = within(dialog).getByRole("group", { name: target })
    expect(within(confirm).getByText(target)).toBeVisible()
    expect(within(confirm).getByRole("button", { name: "Cancel" })).toHaveFocus()
    fireEvent.click(within(confirm).getByRole("button", { name: "Cancel" }))
    expect(within(dialog).queryByRole("group", { name: target })).toBeNull()
    expect(fake.saveSettings).not.toHaveBeenCalled()
    expect(portrait).toHaveFocus()
    // Cancelling settles the gesture: three more clicks ask again.
    fireEvent.click(portrait)
    fireEvent.click(portrait)
    fireEvent.click(portrait)
    expect(within(dialog).getByRole("group", { name: target })).toBeVisible()
  })

  it("marks each account menu action with an icon that stays out of its accessible name", () => {
    render(<DestRail {...props} />)
    const menu = openMenu()
    for (const name of ["Sign in", "Refresh account status", "Connection settings"]) {
      const item = within(menu).getByRole("menuitem", { name })
      expect(item.querySelector("svg")).toHaveAttribute("aria-hidden", "true")
    }
  })

  it("keeps the account name and its connection state together above the details", () => {
    fake.status = { ...anonymous, enabled: true, auth_mode: "account", has_token: true,
      login: { state: "authorized", display_name: "Ada" } }
    render(<DestRail {...props} />)
    const dialog = openAccount()
    const identity = dialog.querySelector(".wb-account-identity") as HTMLElement
    expect(identity).toContainElement(within(dialog).getByTestId("account-portrait"))
    expect(identity).toHaveTextContent("Ada")
    expect(identity).toHaveTextContent("Signed in · PC offline")
  })

  it("names the running conversation when three clicks are refused", async () => {
    const engine = "engine: a backup or restore is already running, or a task is still active"
    fake.saveSettings.mockRejectedValueOnce(Object.assign(new Error(engine), {
      code: "backup_busy",
      details: { active: [{ id: "th_running", title: "Open work" }, null, { id: "", title: "  " }] },
    }))
    render(<DestRail {...props} />)
    const portrait = within(openAccount()).getByTestId("account-portrait")
    fireEvent.click(portrait)
    fireEvent.click(portrait)
    fireEvent.click(portrait)
    expect(fake.saveSettings).not.toHaveBeenCalled()
    fireEvent.click(screen.getByRole("button", { name: "Switch mode" }))
    await waitFor(() => expect(useToasts.getState().toasts.map((toast) => toast.message)).toEqual([
      "Open work is still running. Switching mode waits until it finishes.",
    ]))
    expect(fake.meta).not.toHaveBeenCalled()
  })

  it("counts several running conversations when three clicks are refused", async () => {
    fake.saveSettings.mockRejectedValueOnce(Object.assign(new Error("busy"), {
      code: "backup_busy",
      details: {
        active: [
          { id: "th_a", title: "First" },
          { id: "th_b", title: "Second" },
        ],
      },
    }))
    render(<DestRail {...props} />)
    const portrait = within(openAccount()).getByTestId("account-portrait")
    fireEvent.click(portrait)
    fireEvent.click(portrait)
    fireEvent.click(portrait)
    expect(fake.saveSettings).not.toHaveBeenCalled()
    fireEvent.click(screen.getByRole("button", { name: "Switch mode" }))
    await waitFor(() => expect(useToasts.getState().toasts.map((toast) => toast.message)).toEqual([
      "2 conversations are still running. Switching mode waits until they finish.",
    ]))
  })

  it("explains a mode switch that is blocked without naming a conversation", async () => {
    fake.saveSettings.mockRejectedValueOnce(Object.assign(new Error("engine: a backup or restore is already running, or a task is still active"), {
      code: "backup_busy",
    }))
    render(<DestRail {...props} />)
    const portrait = within(openAccount()).getByTestId("account-portrait")
    fireEvent.click(portrait)
    fireEvent.click(portrait)
    fireEvent.click(portrait)
    expect(fake.saveSettings).not.toHaveBeenCalled()
    fireEvent.click(screen.getByRole("button", { name: "Switch mode" }))
    await waitFor(() => expect(useToasts.getState().toasts.map((toast) => toast.message)).toEqual([
      "A backup, recovery, or model request is still active. Switching mode waits until it finishes.",
    ]))
  })

  it("keeps an unexpected settings failure in the toast", async () => {
    fake.saveSettings.mockRejectedValueOnce(new Error("settings file could not be written"))
    render(<DestRail {...props} />)
    const portrait = within(openAccount()).getByTestId("account-portrait")
    fireEvent.click(portrait)
    fireEvent.click(portrait)
    fireEvent.click(portrait)
    expect(fake.saveSettings).not.toHaveBeenCalled()
    fireEvent.click(screen.getByRole("button", { name: "Switch mode" }))
    await waitFor(() => expect(useToasts.getState().toasts.map((toast) => toast.message)).toEqual([
      "settings file could not be written",
    ]))
  })

  it("writes fofa after three more clicks when the install is local", async () => {
    useApp.setState({ meta: { product_mode: "local" } as Meta })
    render(<DestRail {...props} />)
    const portrait = within(openAccount()).getByTestId("account-portrait")
    fireEvent.click(portrait)
    fireEvent.click(portrait)
    expect(fake.saveSettings).not.toHaveBeenCalled()
    fireEvent.click(portrait)
    expect(fake.saveSettings).not.toHaveBeenCalled()
    fireEvent.click(screen.getByRole("button", { name: "Switch mode" }))
    await waitFor(() => expect(fake.saveSettings).toHaveBeenCalledWith({ product: { mode: "fofa" } }))
    expect(fake.saveSettings).toHaveBeenCalledTimes(1)
  })
})
