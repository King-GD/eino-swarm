import { act, fireEvent, render, renderHook, screen, within } from "@testing-library/react"
import { afterEach, beforeEach, expect, it, vi } from "vitest"

import { api, ApiError } from "@/lib/api"
import { desktopAccountEn } from "@/lib/messages-desktop-account"
import * as capabilities from "@/lib/refresh-capabilities"
import { remoteAuthorityKey } from "@/lib/remote-status-owner"
import type { Meta, RemoteStatus } from "@/lib/types"
import { ACCOUNT_MODELS_POLL_MAX, ACCOUNT_MODELS_POLL_MS } from "@/lib/use-account-models-sync"
import { useDesktopAccount } from "@/lib/use-remote-status"
import { useApp } from "@/store/app"
import { refreshMetaAndModels } from "@/store/app-models"

import { AccountModelsSync } from "./account-models-sync"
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

async function mountAccount() {
  const { result } = renderHook(() => useDesktopAccount())
  render(<><WelcomeGate /><DesktopAccountMenu /></>)
  const read = () => act(async () => { await result.current.refresh() })
  await read()
  return read
}

async function loseStart(menu = false) {
  if (menu) vi.mocked(api.remoteStatus).mockResolvedValue({ ...local, has_token: false, login: { state: "signed_out" } })
  vi.mocked(api.startRemoteLogin).mockRejectedValueOnce(new TypeError("lost reply"))
  const read = await mountAccount()
  await clickStart(menu)
  expect(screen.getByRole("alert")).toBeVisible()
  return read
}

async function clickStart(menu = false) {
  if (menu) fireEvent.keyDown(screen.getByTestId("desktop-account-trigger"), { key: "ArrowDown" })
  const button = menu ? screen.getByRole("menuitem", { name: "Sign in" }) : signIn()
  await act(async () => fireEvent.click(button))
}

it.each(["ready", "same rejection", "new rejection"])("rechecks a lost start before retrying (%s)", async (result) => {
  const read = await loseStart()
  await read()
  expect(signIn()).toBeEnabled()
  vi.mocked(api.remoteStatus).mockClear()
  const revision = result === "same rejection" ? 13 : 15
  vi.mocked(api.meta).mockResolvedValue(result === "ready" ? { ...ready, models_revision: 15 } : rejected(revision))
  let release!: () => void
  vi.mocked(api.models).mockImplementationOnce(() => new Promise((resolve) => {
    release = () => resolve({ models: [], models_revision: revision, default: "", mock: false })
  }))
  await clickStart()
  expect(api.remoteStatus).toHaveBeenCalledOnce()
  expect(api.remoteStatus).toHaveBeenCalledBefore(vi.mocked(api.meta))
  expect(api.startRemoteLogin).toHaveBeenCalledOnce()
  expect(signIn()).toBeDisabled()
  await act(async () => release())
  if (result === "ready") {
    expect(screen.queryByTestId("login-required")).toBeNull()
    expect(api.startRemoteLogin).toHaveBeenCalledOnce()
    return
  }
  if (revision === 15) {
    expect(api.startRemoteLogin).toHaveBeenCalledOnce()
    vi.mocked(api.models).mockResolvedValue({ models: [], models_revision: revision, default: "", mock: false })
    await clickStart()
  }
  expect(api.startRemoteLogin).toHaveBeenCalledTimes(2)
  expect(cancel()).toBeEnabled()
})

it.each([[true, false], [false, true], [true, true]])(
  "resumes a pending request before the next watch tick (menu start %s, menu retry %s)", async (start, retry) => {
    if (!start) vi.mocked(api.remoteStatus).mockResolvedValue({ ...local, has_token: false, login: { state: "signed_out" } })
    await loseStart(start)
    vi.mocked(api.remoteStatus).mockResolvedValueOnce(pending)
    await clickStart(retry)
    expect(api.startRemoteLogin).toHaveBeenCalledOnce()
    expect(screen.queryByRole("alert")).toBeNull()
    expect(cancel()).toBeEnabled()
    expect(screen.getByRole("link")).toHaveAttribute("href", pending.login?.verification_uri)
    expect(api.meta).not.toHaveBeenCalled()
  },
)

it.each(["status", "permission", "authority", "list", "mismatch", "superseded"])(
  "does not repeat a lost start on a failed or stale check (%s)", async (reason) => {
    const read = await loseStart()
    if (reason === "status") vi.mocked(api.remoteStatus).mockRejectedValueOnce(new Error("offline"))
    if (reason === "permission") vi.mocked(api.remoteStatus).mockResolvedValueOnce({ ...local, login_available: false })
    if (reason === "authority") vi.mocked(api.remoteStatus).mockResolvedValueOnce({ ...local, hub_url: "https://next.example" })
    if (reason === "list") vi.mocked(api.models).mockRejectedValueOnce(new Error("offline"))
    if (reason === "mismatch") vi.mocked(api.models).mockResolvedValueOnce({ models: [], models_revision: 14, default: "", mock: false })
    if (reason === "superseded") vi.mocked(api.meta).mockImplementationOnce(async () => {
      await refreshMetaAndModels()
      return rejected(13)
    })
    await clickStart()
    expect(api.startRemoteLogin).toHaveBeenCalledOnce()
    await read()
    expect(signIn()).toBeEnabled()
    await clickStart()
    expect(api.startRemoteLogin).toHaveBeenCalledTimes(2)
  },
)

it("drops a retry catalog that belongs to a previous configuration", async () => {
  await loseStart()
  let release!: () => void
  vi.mocked(api.meta).mockResolvedValueOnce(ready)
  vi.mocked(api.models).mockImplementationOnce(() => new Promise((resolve) => {
    release = () => resolve({ models: [], models_revision: 14, default: "", mock: false })
  }))
  await clickStart()
  const next = { ...local, hub_url: "https://next.example" }
  vi.mocked(api.remoteStatus).mockResolvedValue(next)
  renderHook(() => useDesktopAccount(remoteAuthorityKey(next)))
  await act(async () => release())
  expect(api.startRemoteLogin).toHaveBeenCalledOnce()
  expect(useApp.getState().meta).toEqual(rejected(13))
  expect(screen.queryByText(uncertain)).toBeNull()
  expect(signIn()).toBeEnabled()
})

it("can retry an undelivered start with a fresh unversioned pair", async () => {
  useApp.setState({ meta: rejected() })
  await loseStart()
  vi.mocked(api.meta).mockResolvedValueOnce(rejected())
  vi.mocked(api.models).mockResolvedValueOnce({ models: [], default: "", mock: false })
  await clickStart()
  expect(api.models).toHaveBeenCalledOnce()
  expect(api.startRemoteLogin).toHaveBeenCalledTimes(2)
  expect(cancel()).toBeEnabled()
})

it("keeps manual recovery for a signed-out host without account catalog fields", async () => {
  const legacy = { product_mode: "fofa" } as Meta
  useApp.setState({ meta: legacy })
  await loseStart(true)
  vi.mocked(api.meta).mockResolvedValueOnce(legacy)
  vi.mocked(api.models).mockResolvedValueOnce({ models: [], default: "", mock: false })
  await clickStart()
  expect(api.models).toHaveBeenCalledOnce()
  expect(api.startRemoteLogin).toHaveBeenCalledTimes(2)
  expect(cancel()).toBeEnabled()
})

it("allows retry after the host explicitly refuses the start", async () => {
  vi.mocked(api.startRemoteLogin).mockRejectedValueOnce(new ApiError("busy", 409, "remote_login_unavailable"))
  await mountAccount()
  await clickStart()
  expect(screen.getByRole("alert")).toBeVisible()
  expect(screen.queryByText(uncertain)).toBeNull()
  await clickStart()
  expect(api.startRemoteLogin).toHaveBeenCalledTimes(2)
  expect(api.meta).not.toHaveBeenCalled()
})

async function publishRejection(revision: number) {
  vi.mocked(api.meta).mockResolvedValueOnce(rejected(revision))
  vi.mocked(api.models).mockResolvedValueOnce({ models: [], models_revision: revision, default: "", mock: false })
  await act(async () => { await refreshMetaAndModels() })
}

async function request() {
  const read = await mountAccount()
  await act(async () => fireEvent.click(signIn()))
  expect(screen.getByRole("link")).toHaveAttribute("href", pending.login?.verification_uri)
  return read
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
  await publishRejection(15)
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

it.each(["welcome", "avatar"])("holds a direct approval from %s without a pending render", async (entry) => {
  if (entry === "avatar") {
    vi.mocked(api.remoteStatus).mockResolvedValue({ ...local, has_token: false, login: { state: "signed_out" } })
  }
  vi.mocked(api.startRemoteLogin).mockResolvedValueOnce(local)
  await mountAccount()
  if (entry === "avatar") {
    fireEvent.keyDown(screen.getByTestId("desktop-account-trigger"), { key: "ArrowDown" })
    await act(async () => fireEvent.click(screen.getByRole("menuitem", { name: "Sign in" })))
  } else {
    await act(async () => fireEvent.click(signIn()))
  }
  expect(screen.queryByRole("button", { name: "Sign in" })).toBeNull()
  expect(cancel()).toBeDisabled()
  expect(screen.queryByTestId("desktop-account-dialog")).toBeNull()
  expect(vi.mocked(api.startRemoteLogin).mock.calls).toEqual([[false, true]])
  act(() => useApp.setState({ meta: ready }))
  expect(screen.queryByTestId("login-required")).toBeNull()
})

it.each(["before", "after", "cancel"])("does not mistake a UI save for rejection (%s approval)", async (order) => {
  const read = await request()
  const save = () => act(() => useApp.setState({ meta: rejected(14), palette: "fofa" }))
  if (order !== "after") save()
  if (order === "cancel") await act(async () => fireEvent.click(cancel()))
  await read()
  if (order === "after") save()
  if (order === "cancel") {
    expect(screen.getByText(uncertain)).toBeVisible()
    vi.mocked(api.meta).mockResolvedValueOnce({ ...ready, models_revision: 15 })
    await act(async () => fireEvent.click(signIn()))
    expect(api.meta).toHaveBeenCalledOnce()
  } else {
    expect(screen.queryByRole("button", { name: "Sign in" })).toBeNull()
    expect(cancel()).toBeDisabled()
    act(() => useApp.setState({ meta: { ...ready, models_revision: 15 } }))
  }
  expect(api.startRemoteLogin).toHaveBeenCalledOnce()
  expect(screen.queryByTestId("login-required")).toBeNull()
})

const rejection = desktopAccountEn["accountModels.reason.rejected"]

it.each(["fofa", "zwai"] as const)("lets a rejected device sign in again on %s", async (palette) => {
  useApp.setState({ palette })
  const read = await mountAccount()
  expect(screen.getByRole("status")).toHaveTextContent(rejection)
  expect(screen.getByRole("heading")).toHaveTextContent(desktopAccountEn["welcome.title"])
  expect(api.startRemoteLogin).not.toHaveBeenCalled()
  vi.mocked(api.startRemoteLogin).mockRejectedValueOnce(new Error("offline"))
    .mockResolvedValueOnce({ ...local, login: { state: "starting" } })
  fireEvent.click(signIn())
  expect(await screen.findByRole("alert")).toBeVisible()
  expect(signIn()).toBeEnabled()
  await act(async () => fireEvent.click(signIn()))
  expect(vi.mocked(api.startRemoteLogin).mock.calls).toEqual([[false, true], [false, true]])
  expect(cancel()).toBeEnabled()
  await read()
  await publishRejection(13)
  expect(screen.getByRole("heading")).toHaveTextContent(desktopAccountEn["welcome.waiting"])
  expect(screen.getByRole("status")).not.toHaveTextContent(rejection)
  expect(cancel()).toBeDisabled()
  await publishRejection(15)
  expect(screen.getByRole("status")).toHaveTextContent(rejection)
  expect(signIn()).toBeEnabled()
  vi.mocked(api.remoteStatus).mockResolvedValueOnce({ ...local, login: { state: "starting" } })
  await read()
  await read()
  expect(screen.getByRole("heading")).toHaveTextContent(desktopAccountEn["welcome.waiting"])
})

it("keeps an observed approval request separate from a rejected device catalog", async () => {
  vi.mocked(api.remoteStatus).mockResolvedValueOnce({ ...local, login: { state: "account_rejected" } })
  const read = await mountAccount()
  expect(screen.getByRole("status")).toHaveTextContent("This account was rejected")
  expect(screen.getByRole("status")).not.toHaveTextContent(rejection)
  await read()
  expect(screen.getByRole("heading")).toHaveTextContent(desktopAccountEn["welcome.waiting"])
  vi.mocked(api.remoteStatus).mockRejectedValueOnce(new Error("offline"))
  await read()
  expect(screen.getByRole("button", { name: "Reopen browser" })).toBeDisabled()
  await publishRejection(15)
  expect(signIn()).toBeDisabled()
  await read()
  expect(signIn()).toBeEnabled()
})

it.each(["before POST returns", "before status read", "after status read"])(
  "confirms a new rejection published %s only with a post-approval read", async (order) => {
    const read = await mountAccount()
    if (order === "before POST returns") {
      vi.mocked(api.startRemoteLogin).mockImplementationOnce(async () => {
        useApp.setState({ meta: rejected(15) })
        return local
      })
    }
    await act(async () => fireEvent.click(signIn()))
    if (order === "before status read") await publishRejection(15)
    await read()
    if (order === "after status read") act(() => useApp.setState({ meta: rejected(15) }))
    expect(cancel()).toBeDisabled()
    expect(api.startRemoteLogin).toHaveBeenCalledOnce()
    await publishRejection(15)
    expect(signIn()).toBeEnabled()
    await act(async () => fireEvent.click(signIn()))
    expect(api.startRemoteLogin).toHaveBeenCalledTimes(2)
  },
)

it("ignores a catalog read started before approval and clears the attempt when ready wins", async () => {
  const read = await request()
  let release!: (meta: Meta) => void
  vi.mocked(api.meta).mockReturnValueOnce(new Promise((resolve) => { release = resolve }))
  vi.mocked(api.models).mockResolvedValueOnce({ models: [], models_revision: 14, default: "", mock: false })
  const old = refreshMetaAndModels()
  await read()
  await act(async () => { release(rejected(14)); await old })
  expect(cancel()).toBeDisabled()
  act(() => useApp.setState({ meta: { ...ready, models_revision: 15 } }))
  expect(screen.queryByTestId("login-required")).toBeNull()
  act(() => useApp.setState({ meta: rejected(16) }))
  expect(signIn()).toBeEnabled()
  expect(api.startRemoteLogin).toHaveBeenCalledOnce()
})

it("does not settle approval with an inconsistent or superseded directory", async () => {
  const read = await request()
  await read()
  vi.mocked(api.meta).mockResolvedValue(rejected(15))
  await act(async () => { await refreshMetaAndModels() })
  expect(cancel()).toBeDisabled()
  let release!: (meta: Meta) => void
  vi.mocked(api.meta).mockReturnValueOnce(new Promise((resolve) => { release = resolve }))
  vi.mocked(api.models).mockResolvedValue({ models: [], models_revision: 15, default: "", mock: false })
  const old = refreshMetaAndModels()
  vi.mocked(api.meta).mockRejectedValueOnce(new Error("offline"))
  await expect(refreshMetaAndModels()).rejects.toThrow("offline")
  await act(async () => { release(rejected(15)); expect(await old).toBeUndefined() })
  expect(cancel()).toBeDisabled()
  expect(api.startRemoteLogin).toHaveBeenCalledOnce()
  await publishRejection(15)
  expect(signIn()).toBeEnabled()
})

it.each(["logout", "authority"])("does not carry approval across %s", async (change) => {
  const read = await request()
  await read()
  expect(cancel()).toBeDisabled()
  vi.mocked(api.remoteStatus).mockResolvedValueOnce(change === "logout"
    ? { ...local, login: { state: "signed_out" } }
    : { ...local, hub_url: "https://next.example" })
  await read()
  await read()
  expect(signIn()).toBeEnabled()
  expect(screen.getByRole("status")).toHaveTextContent(rejection)
})

it.each([450, 28500, 31000])("keeps the original polling schedule when the catalog becomes pending at %i ms", async (at) => {
  vi.useFakeTimers({ now: 0 })
  try {
    vi.spyOn(capabilities, "refreshCapabilities").mockResolvedValue(undefined)
    const read = await request()
    const times: number[] = []
    const meta = vi.mocked(api.meta).mockImplementation(async () => {
      times.push(Date.now())
      return useApp.getState().meta!
    })
    render(<AccountModelsSync />)
    await read()
    await act(async () => { await vi.advanceTimersByTimeAsync(at) })

    vi.spyOn(api, "threads").mockResolvedValue([])
    meta.mockResolvedValueOnce({ ...ready, account_models: { state: "pending", models: 0 } })
    vi.mocked(api.models).mockResolvedValue({ models: [], models_revision: 14, default: "", mock: false })
    await act(useApp.getState().syncThreads)
    expect(screen.queryByTestId("login-required")).toBeNull()
    await act(async () => { await vi.advanceTimersByTimeAsync(ACCOUNT_MODELS_POLL_MS * ACCOUNT_MODELS_POLL_MAX) })
    expect(times).toEqual(Array.from({ length: ACCOUNT_MODELS_POLL_MAX }, (_, i) => i * ACCOUNT_MODELS_POLL_MS))
    expect(api.startRemoteLogin).toHaveBeenCalledOnce()
  } finally {
    vi.useRealTimers()
  }
})

it.each(["exhausted", "ahead", "delayed", "replaced", "generation"])(
  "recovers a rejected approval through sidebar sync after polling stops (%s)", async (order) => {
    vi.useFakeTimers()
    vi.stubGlobal("fetch", vi.fn().mockResolvedValue({ ok: true }))
    try {
      useApp.setState({ models: [], modelsRevision: 13 })
      const read = await request()
      vi.spyOn(api, "threads").mockResolvedValue([])
      const sync = useApp.getState().syncThreads
      const list = { models: [], models_revision: 15, default: "", mock: false }
      vi.mocked(api.meta).mockResolvedValue(rejected(15))
      const models = vi.mocked(api.models).mockResolvedValue(list)
      let release!: () => void
      const hold = () => models.mockReturnValueOnce(new Promise((resolve) => {
        release = () => resolve(list)
      }))
      if (order === "ahead") await act(sync)
      if (order === "delayed") hold()
      const earlier = order === "delayed" ? sync() : undefined
      await act(async () => { await Promise.resolve() })
      expect(cancel()).toBeEnabled()

      render(<AccountModelsSync />)
      models.mockClear().mockRejectedValue(new Error("offline"))
      await read()
      if (earlier) await act(async () => { release(); await earlier })
      await act(async () => { await vi.advanceTimersByTimeAsync(ACCOUNT_MODELS_POLL_MS * ACCOUNT_MODELS_POLL_MAX) })
      expect(models).toHaveBeenCalledTimes(ACCOUNT_MODELS_POLL_MAX + 1)
      expect(cancel()).toBeDisabled()

      if (order === "replaced") {
        hold()
        const stale = sync()
        await act(async () => {
          await Promise.resolve()
          useApp.setState({ models: [], modelsRevision: 15 })
          release()
          await stale
        })
        expect(cancel()).toBeDisabled()
      }
      models.mockClear()
      await act(sync)
      expect(useApp.getState().meta?.models_revision).toBe(15)
      expect(cancel()).toBeDisabled()
      expect(models).toHaveBeenCalledOnce()
      models.mockResolvedValue({ ...list, models_revision: 16 })
      await act(sync)
      expect(cancel()).toBeDisabled()
      if (order === "generation") {
        act(() => useApp.setState({ meta: { ...rejected(15), data_generation: 1 } }))
        vi.mocked(api.meta).mockResolvedValue({ ...rejected(15), data_generation: 2 })
        vi.spyOn(api, "projects").mockResolvedValue([])
      }
      models.mockResolvedValue(list)
      await act(sync)
      if (order === "generation") expect(api.projects).toHaveBeenCalledOnce()
      expect(signIn()).toBeEnabled()
      expect(api.startRemoteLogin).toHaveBeenCalledOnce()
      await act(sync)
      await act(async () => { await vi.advanceTimersByTimeAsync(ACCOUNT_MODELS_POLL_MS * 2) })
      expect(models).toHaveBeenCalledTimes(3)
      await act(async () => fireEvent.click(signIn()))
      expect(api.startRemoteLogin).toHaveBeenCalledTimes(2)
    } finally {
      vi.unstubAllGlobals()
      vi.useRealTimers()
    }
  },
)
