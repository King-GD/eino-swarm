import { act, fireEvent, render, renderHook, screen, within } from "@testing-library/react"
import { afterEach, beforeEach, expect, it, vi } from "vitest"

import { api } from "@/lib/api"
import type { Meta, RemoteStatus } from "@/lib/types"
import { useDesktopAccount } from "@/lib/use-remote-status"
import { useApp } from "@/store/app"
import { refreshMetaAndModels } from "@/store/app-models"

import { DesktopAccountMenu } from "./desktop-account-menu"
import { WelcomeGate } from "./welcome-gate"

const local: RemoteStatus = {
  enabled: true, auth_mode: "account", hub_url: "https://server.example", has_token: true,
  online: false, login_available: true, login: { state: "authorized" },
}
const pending: RemoteStatus = {
  ...local, login: { state: "authorization_pending", verification_uri: "https://server.example/old" },
}
const rejected = (revision?: number) => ({
  product_mode: "fofa", models_revision: revision, account_models: { state: "signed_out", reason: "rejected", models: 0 },
} as Meta)
const ready = { ...rejected(14), account_models: { state: "ready", models: 1 } } as Meta
const signIn = () => screen.getByRole("button", { name: "Sign in" })
const cancel = () => screen.getByRole("button", { name: "Cancel sign-in" })
const uncertain = "Sign-in status is unclear. You can try signing in again."

beforeEach(() => {
  window.history.replaceState(null, "", "/?shell=desktop")
  useApp.setState({ meta: rejected(13), locale: "en", palette: "zwai" })
  vi.spyOn(api, "remoteStatus").mockResolvedValue(local)
  vi.spyOn(api, "startRemoteLogin").mockResolvedValue(pending)
  vi.spyOn(api, "cancelRemoteLogin").mockRejectedValue(new Error("lost response"))
  vi.spyOn(api, "meta").mockResolvedValue(rejected(13))
  vi.spyOn(api, "models").mockResolvedValue({ models: [], models_revision: 13, default: "", mock: false })
})

afterEach(() => {
  window.history.replaceState(null, "", "/")
  vi.restoreAllMocks()
})

async function request() {
  const { result } = renderHook(() => useDesktopAccount())
  render(<><WelcomeGate /><DesktopAccountMenu /></>)
  await act(async () => { await result.current.refresh() })
  await act(async () => fireEvent.click(signIn()))
  expect(screen.getByRole("link")).toHaveAttribute("href", pending.login?.verification_uri)
  return () => act(async () => { await result.current.refresh() })
}

it.each(["main", "details"])("recovers after a lost %s cancellation without repeating the request", async (entry) => {
  const read = await request()
  if (entry === "details") {
    fireEvent.keyDown(screen.getByTestId("desktop-account-trigger"), { key: "ArrowDown" })
    fireEvent.click(screen.getByRole("menuitem", { name: "Account details" }))
  }
  const panel = screen.queryByTestId("desktop-account-dialog")
  const target = panel ?? screen.getByTestId("login-required")
  if (entry === "details") expect(panel).toBeVisible()
  await act(async () => fireEvent.click(within(target).getByRole("button", { name: "Cancel sign-in" })))
  expect(api.cancelRemoteLogin).toHaveBeenCalledOnce()
  if (panel) fireEvent.keyDown(panel, { key: "Escape" })
  await read()
  await read()
  expect(screen.getByText(uncertain)).toBeVisible()
  expect(signIn()).toBeEnabled()
  expect(screen.queryByRole("alert")).toBeNull()
  expect(api.startRemoteLogin).toHaveBeenCalledOnce()
  vi.mocked(api.startRemoteLogin).mockResolvedValueOnce(local)
  await act(async () => fireEvent.click(signIn()))
  expect(api.startRemoteLogin).toHaveBeenCalledTimes(2)
  expect(cancel()).toBeDisabled()
  expect(screen.queryByText(uncertain)).toBeNull()
  act(() => useApp.setState({ meta: rejected(15) }))
  expect(signIn()).toBeEnabled()
})

it("hides the old link until a fresh pending read restores the current request", async () => {
  const read = await request()
  vi.mocked(api.remoteStatus).mockRejectedValueOnce(new Error("offline"))
  await act(async () => fireEvent.click(cancel()))
  expect(screen.queryByRole("link")).toBeNull()
  expect(cancel()).toBeDisabled()
  vi.mocked(api.remoteStatus).mockResolvedValueOnce({
    ...pending, login: { state: "authorization_pending", verification_uri: "https://server.example/current" },
  })
  await read()
  expect(screen.getByRole("link")).toHaveAttribute("href", "https://server.example/current")
  expect(cancel()).toBeEnabled()
  await read()
  expect(cancel()).toBeDisabled()
  expect(api.startRemoteLogin).toHaveBeenCalledOnce()
})

it.each(["approval", "lost", "accepted"])("allows the current catalog to win after %s", async (order) => {
  const read = await request()
  if (order === "accepted") vi.mocked(api.cancelRemoteLogin).mockResolvedValueOnce(local)
  if (order !== "approval") await act(async () => fireEvent.click(cancel()))
  await read()
  act(() => useApp.setState({ meta: rejected(13) }))
  if (order === "approval") {
    expect(cancel()).toBeDisabled()
    act(() => useApp.setState({ meta: ready }))
  } else {
    expect(screen.getByText(uncertain)).toBeVisible()
    vi.mocked(api.meta).mockResolvedValueOnce(ready)
    await act(async () => fireEvent.click(signIn()))
  }
  expect(screen.queryByTestId("login-required")).toBeNull()
  expect(api.startRemoteLogin).toHaveBeenCalledOnce()
})

it("withdraws both links while DELETE is unresolved and offers a safe retry without a revision", async () => {
  useApp.setState({ meta: rejected() })
  const read = await request()
  let resolve!: (value: RemoteStatus) => void
  vi.mocked(api.cancelRemoteLogin).mockReturnValueOnce(new Promise((done) => { resolve = done }))
  fireEvent.keyDown(screen.getByTestId("desktop-account-trigger"), { key: "ArrowDown" })
  fireEvent.click(screen.getByRole("menuitem", { name: "Account details" }))
  const panel = screen.getByTestId("desktop-account-dialog")
  fireEvent.click(within(panel).getByRole("button", { name: "Cancel sign-in" }))
  expect(document.querySelector("a[href='https://server.example/old']")).toBeNull()
  await act(async () => resolve(local))
  fireEvent.keyDown(panel, { key: "Escape" })
  await read()
  expect(screen.getByText(uncertain)).toBeVisible()
  expect(signIn()).toBeEnabled()
  expect(api.startRemoteLogin).toHaveBeenCalledOnce()
})

it("keeps retry manual if the catalog check fails and ignores the previous authority", async () => {
  const read = await request()
  await act(async () => fireEvent.click(cancel()))
  await read()
  vi.mocked(api.meta).mockRejectedValueOnce(new Error("offline"))
  await act(async () => fireEvent.click(signIn()))
  expect(api.startRemoteLogin).toHaveBeenCalledOnce()
  expect(screen.getByRole("alert")).toBeVisible()
  expect(signIn()).toBeEnabled()
  vi.mocked(api.remoteStatus).mockResolvedValue({ ...local, hub_url: "https://next.example" })
  await read()
  expect(screen.queryByText(uncertain)).toBeNull()
  expect(signIn()).toBeEnabled()
})

it.each(["manual first", "background first", "background fails"])(
  "never repeats sign-in when a background read supersedes the manual check (%s)", async (order) => {
    const read = await request()
    await act(async () => fireEvent.click(cancel()))
    await read()
    const listed = { models: [], models_revision: 14, default: "", mock: false }
    let finishManual!: () => void
    let finishBackground!: () => void
    vi.mocked(api.meta).mockResolvedValueOnce(ready).mockResolvedValueOnce(ready)
    vi.mocked(api.models)
      .mockReturnValueOnce(new Promise((resolve) => { finishManual = () => resolve(listed) }))
      .mockReturnValueOnce(new Promise((resolve, reject) => {
        finishBackground = () => order === "background fails" ? reject(new Error("offline")) : resolve(listed)
      }))

    await act(async () => fireEvent.click(signIn()))
    expect(signIn()).toBeDisabled()
    const background = refreshMetaAndModels().catch(() => undefined)
    const complete = () => act(async () => { finishBackground(); await background })
    if (order === "background first") await complete()
    await act(async () => finishManual())
    expect(api.startRemoteLogin).toHaveBeenCalledOnce()
    if (order !== "background first") {
      expect(signIn()).toBeEnabled()
      await complete()
    }
    if (order === "background fails") {
      expect(screen.getByText(uncertain)).toBeVisible()
      await act(async () => fireEvent.click(signIn()))
      expect(api.startRemoteLogin).toHaveBeenCalledTimes(2)
    } else {
      expect(useApp.getState().meta).toBe(ready)
      expect(screen.queryByTestId("login-required")).toBeNull()
      expect(api.startRemoteLogin).toHaveBeenCalledOnce()
    }
  },
)

it.each(["replaced", "inconsistent"])("skips retry when the model list is %s", async (change) => {
  const read = await request()
  await act(async () => fireEvent.click(cancel()))
  await read()
  vi.mocked(api.models).mockImplementationOnce(async () => {
    if (change === "replaced") useApp.setState({ models: [], modelsRevision: 14 })
    return { models: [], models_revision: change === "replaced" ? 13 : 14, default: "", mock: false }
  })
  await act(async () => fireEvent.click(signIn()))
  expect(api.startRemoteLogin).toHaveBeenCalledOnce()
  expect(signIn()).toBeEnabled()
})
