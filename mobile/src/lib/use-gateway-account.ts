import { refreshGatewayFunctionalModels } from "./gateway-account"
import { publishGatewayCapabilities } from "./gateway-capabilities"
import { GATEWAY_MODEL_REFRESH_EVENT } from "./gateway-models"
import { invalidateGatewayCapabilities, GATEWAY_CAPABILITY_REFRESH_EVENT } from "./gateway-capabilities"
import { useCallback, useEffect, useRef, useState } from "react"
import { App } from "@capacitor/app"
import {
  clearGatewayPending, clearGatewaySession, dropGatewayLinks, GatewayError,
  getGatewayOrigin, loadGatewayPending, loadGatewaySession,
  logoutGatewaySession, pollGatewayLogin, readGatewaySession, refreshGatewaySession, saveGatewaySession,
  setGatewayOrigin, startGatewayLogin, normalizeGatewayOrigin,
  type GatewayBootstrap, type GatewayHost, type GatewayPending, type GatewayStatus,
} from "./gateway-account"
import { loadSavedLinks, saveLink } from "./store"
import { usePhoneVisibility } from "./phone-visibility"
import { gatewayFetch } from "./gateway-fetch"
import { accountHostLink, completeAccountHostLink, gatewayUpgradePending, sameGatewaySession, upgradeAnonymousGatewayLinks } from "./gateway-link-upgrade"
import { sameGatewayAuthority, watchGatewayRefusal } from "./gateway-authority"
import { sameLinkAuthority } from "./link-authority"

export function useGatewayAccount() {
  const [origin, putOrigin] = useState(getGatewayOrigin)
  const [session, putSession] = useState(loadGatewaySession)
  const [status, putStatus] = useState<GatewayStatus>(() => loadGatewaySession() ? "checking" : "signed_out")
  const [bootstrap, putBootstrap] = useState<GatewayBootstrap>()
  const [hosts, putHosts] = useState<GatewayHost[]>([])
  const [error, putError] = useState<string>()
  const [busy, putBusy] = useState(false)
  // A memory-only verification signal for a newly completed sign-in. Automatic
  // PC preparation also runs for returning sessions, independently of this flag.
  const [freshLogin, putFreshLogin] = useState(false)
  const freshToken = useRef("")
  const generation = useRef(0)
  const active = useRef<AbortController | undefined>(undefined)
  const pollTimer = useRef(0)
  const pending = useRef<GatewayPending | null>(loadGatewayPending())
  const polling = useRef<GatewayPending | null>(null)
  const nextPoll = useRef(0)
  const selecting = useRef(0)
  const refreshing = useRef<number | null>(null)
  const pollRef = useRef<() => Promise<void>>(async () => undefined)

  const forgetFreshLogin = useCallback(() => {
    freshToken.current = ""
    putFreshLogin(false)
  }, [])

  const cancel = useCallback(() => {
    generation.current++
    active.current?.abort()
    window.clearTimeout(pollTimer.current)
    pending.current = null
    polling.current = null
    refreshing.current = null
    putBusy(false)
  }, [])

  const clearResources = useCallback(() => {
    putBootstrap(undefined)
    putHosts([])
  }, [])

  const failure = useCallback(async (err: unknown) => {
    if (err instanceof DOMException && err.name === "AbortError") return
    forgetFreshLogin()
    if (err instanceof GatewayError && (err.status === 401 || err.status === 403)) {
      cancel()
      selecting.current++
    }
    clearResources()
    if (err instanceof GatewayError && err.status === 401) {
      clearGatewaySession()
      putSession(null)
      putStatus("expired")
    } else {
      putStatus(err instanceof GatewayError && err.status === 403 ? "access_denied" : "error")
      putError(err instanceof GatewayError ? err.code : "gateway_unavailable")
      if (err instanceof GatewayError && err.status === 403) {
        dropGatewayLinks()
        const current = loadGatewaySession()
        if (!current) return
        const round = generation.current
        const restricted = { ...current, user: { ...current.user, approval_status: undefined } }
        saveGatewaySession(restricted)
        putSession(restricted)
        const controller = new AbortController()
        active.current = controller
        refreshing.current = round
        try {
          const checked = await readGatewaySession(current, gatewayFetch, controller.signal)
          if (round !== generation.current || controller.signal.aborted || loadGatewaySession()?.token !== current.token) return
          saveGatewaySession(checked)
          putSession(checked)
          if (checked.user.approval_status === "pending" || checked.user.approval_status === "rejected") putStatus(checked.user.approval_status === "pending" ? "account_pending" : "account_rejected")
        } catch { /* The account remains restricted until its state can be verified. */ }
        finally { if (refreshing.current === round) refreshing.current = null }
      }
    }
  }, [cancel, clearResources, forgetFreshLogin])

  const refresh = useCallback(async () => {
    if (pending.current) {
      if (Date.now() >= nextPoll.current) await pollRef.current()
      return
    }
    const current = loadGatewaySession()
    if (!current || refreshing.current === generation.current) return
    const round = generation.current
    refreshing.current = round
    const controller = new AbortController()
    active.current = controller
    try {
      const state = await refreshGatewaySession(current, gatewayFetch, controller.signal)
      const stored = loadGatewaySession()
      if (round !== generation.current || controller.signal.aborted || !sameGatewaySession(current) || stored?.user.approval_status !== current.user.approval_status) return
      saveGatewaySession(state.session)
      putSession(state.session)
      putStatus(state.status)
      putBootstrap(state.bootstrap)
      putHosts(state.hosts)
      putError(undefined)
      if (freshToken.current === current.token) {
        freshToken.current = ""
        if (state.status === "authorized") putFreshLogin(true)
      }
      if (state.status !== "authorized") {
        selecting.current++
        dropGatewayLinks()
      } else {
        try {
          await upgradeAnonymousGatewayLinks(state.session, state.hosts, () => round === generation.current && !controller.signal.aborted)
        } catch (err) {
          if (round !== generation.current || controller.signal.aborted || !sameGatewaySession(current)) return
          if (err instanceof GatewayError && [401, 403].includes(err.status)) await failure(err)
          else putError("pc_upgrade_failed")
        }
      }
      if (state.status === "authorized" && state.bootstrap) {
        const functional = await refreshGatewayFunctionalModels(state.session, state.bootstrap, gatewayFetch, controller.signal)
        if (round === generation.current && !controller.signal.aborted && sameGatewaySession(current)) {
          putBootstrap(functional)
          publishGatewayCapabilities(state.session, functional)
        }
      }
    } catch (err) {
      if (round === generation.current && !controller.signal.aborted && sameGatewaySession(current)) {
        invalidateGatewayCapabilities(current)
        putBootstrap(previous => previous ? { ...previous, capabilities: undefined, capability_status: "unavailable" } : previous)
        await failure(err)
      }
    } finally { if (refreshing.current === round) refreshing.current = null }
  }, [failure])

  useEffect(() => watchGatewayRefusal(({ session: refused, status: code }) => {
    const current = loadGatewaySession()
    if (current && !sameGatewayAuthority(refused, current)) return
    cancel()
    selecting.current++
    if (code === 401) {
      clearResources()
      putSession(null)
      putStatus("expired")
      putError("session_expired")
    } else {
      // A Web grant can be denied while the account and PC ownership remain
      // valid. Re-read account/bootstrap before deciding which resources remain.
      if (!current) return
      const restricted = { ...current, user: { ...current.user, approval_status: undefined } }
      saveGatewaySession(restricted)
      putSession(restricted)
      const round = generation.current
      void refresh().finally(() => {
        const checked = loadGatewaySession()
        if (round === generation.current && checked && sameGatewayAuthority(refused, checked) && checked.user.approval_status === undefined) putStatus("access_denied")
      })
    }
  }), [cancel, clearResources, refresh])

  useEffect(() => {
    const request = () => { void refresh() }
    window.addEventListener(GATEWAY_MODEL_REFRESH_EVENT, request)
    window.addEventListener(GATEWAY_CAPABILITY_REFRESH_EVENT, request)
    return () => { window.removeEventListener(GATEWAY_MODEL_REFRESH_EVENT, request); window.removeEventListener(GATEWAY_CAPABILITY_REFRESH_EVENT, request) }
  }, [refresh])

  const poll = useCallback(async () => {
    const flow = pending.current
    if (!flow || polling.current === flow || Date.now() < nextPoll.current) return
    polling.current = flow
    window.clearTimeout(pollTimer.current)
    const round = generation.current
    const controller = new AbortController()
    active.current = controller
    nextPoll.current = Date.now() + flow.interval * 1000
    try {
      const result = await pollGatewayLogin(flow, gatewayFetch, controller.signal)
      if (round !== generation.current || pending.current !== flow || controller.signal.aborted) return
      // A new credential still needs the same account checks as a saved one.
      putStatus(result.session ? "checking" : result.status)
      putError(undefined)
      if (result.session) {
        pending.current = null
        clearGatewayPending()
        saveGatewaySession(result.session)
        putSession(result.session)
        freshToken.current = result.session.token
        await refresh()
      } else if (result.status === "expired" || result.status === "access_denied") {
        pending.current = null
        clearGatewayPending()
      } else {
        pollTimer.current = window.setTimeout(() => { void pollRef.current() }, flow.interval * 1000)
      }
    } catch (err) {
      if (round !== generation.current || controller.signal.aborted) return
      if (err instanceof GatewayError && err.status === 429) {
        pollTimer.current = window.setTimeout(() => { void pollRef.current() }, flow.interval * 1000)
      } else {
        pending.current = null
        clearGatewayPending()
        await failure(err)
      }
    } finally { if (polling.current === flow) polling.current = null }
  }, [failure, refresh])
  pollRef.current = poll

  const login = useCallback(async () => {
    cancel()
    clearGatewaySession()
    clearResources()
    putSession(null)
    forgetFreshLogin()
    putError(undefined)
    putStatus("checking")
    putBusy(true)
    const round = generation.current
    const controller = new AbortController()
    active.current = controller
    try {
      const flow = await startGatewayLogin(getGatewayOrigin(), gatewayFetch, controller.signal)
      if (round !== generation.current || controller.signal.aborted) return
      pending.current = flow
      putStatus("authorization_pending")
      nextPoll.current = Date.now() + flow.interval * 1000
      pollTimer.current = window.setTimeout(() => { void pollRef.current() }, flow.interval * 1000)
    } catch (err) {
      if (round === generation.current && !controller.signal.aborted) {
        clearGatewayPending()
        await failure(err)
      }
    } finally { if (round === generation.current) putBusy(false) }
  }, [cancel, clearResources, failure, forgetFreshLogin])

  const cancelLogin = useCallback(() => {
    // A late tap after authorization must never revoke a saved session.
    if (loadGatewaySession()) return
    cancel()
    clearGatewayPending()
    putStatus("signed_out")
    putError(undefined)
  }, [cancel])

  const logout = useCallback(async () => {
    cancel()
    const round = generation.current
    const current = loadGatewaySession()
    clearGatewaySession()
    clearResources()
    putSession(null)
    forgetFreshLogin()
    putStatus("signed_out")
    putError(undefined)
    if (current) {
      try { await logoutGatewaySession(current) } catch { if (round === generation.current) putError("logout_unconfirmed") }
    }
  }, [cancel, clearResources, forgetFreshLogin])

  const setOrigin = useCallback((raw: string) => {
    if (normalizeGatewayOrigin(raw) === getGatewayOrigin()) return
    setGatewayOrigin(raw)
    cancel()
    putOrigin(getGatewayOrigin())
    putSession(null)
    forgetFreshLogin()
    clearResources()
    putStatus("signed_out")
    putError(undefined)
  }, [cancel, clearResources, forgetFreshLogin])

  const connectHost = useCallback(async (id: string, options?: { select?: boolean }) => {
    const current = loadGatewaySession()
    if (!current || status !== "authorized") throw new GatewayError(401, "session_expired")
    const round = generation.current
    const select = options?.select !== false
    const selection = select ? ++selecting.current : selecting.current
    const selected = hosts.find((host) => host.id === id)
    if (!selected?.enabled || !selected.online) throw new GatewayError(409, "pc_unavailable")
    const existing = loadSavedLinks().find(link => link.gatewayOrigin === current.origin && link.gatewayOwnerID === current.user.id
      && link.gatewayMobileID === current.device.id && link.gatewayHostID === id && (!selected.host_pub || selected.host_pub === link.hostPub) && !gatewayUpgradePending(link))
    const saved = existing ?? await accountHostLink(current, selected).catch(async (err: unknown) => {
      if (round === generation.current && (!select || selection === selecting.current) && sameGatewaySession(current) && err instanceof GatewayError && (err.status === 401 || err.status === 403)) await failure(err)
      throw err
    })
    if (round !== generation.current || (select && selection !== selecting.current) || !sameGatewaySession(current)) {
      completeAccountHostLink(current, id, saved)
      throw new GatewayError(401, "session_expired")
    }
    // Account refresh may already have upgraded this pairing while issuance
    // was pending. Background preparation must retain its label and position.
    const persisted = !select && loadSavedLinks().find(link => sameLinkAuthority(link, saved))
    try { if (!persisted) saveLink(saved, select) } catch (error) { window.dispatchEvent(new Event("zwai.gateway.account")); throw error }
    completeAccountHostLink(current, id, saved)
    return persisted || saved
  }, [failure, hosts, status])

  useEffect(() => {
    if (pending.current) {
      putStatus("authorization_pending")
      nextPoll.current = Date.now() + pending.current.interval * 1000
      pollTimer.current = window.setTimeout(() => { void pollRef.current() }, pending.current.interval * 1000)
    } else { void refresh() }
    const interval = window.setInterval(() => { void refresh() }, 30_000)
    return () => {
      generation.current++
      active.current?.abort()
      window.clearTimeout(pollTimer.current)
      window.clearInterval(interval)
    }
  }, [refresh])

  usePhoneVisibility(() => { void refresh() })
  useEffect(() => {
    const listener = App.addListener("appStateChange", ({ isActive }) => { if (isActive) void refresh() })
    return () => { void listener.then((handle) => handle.remove()).catch(() => undefined) }
  }, [refresh])

  const consumeFreshLogin = useCallback(() => putFreshLogin(false), [])

  return { origin, session, status, bootstrap, hosts, error, busy, freshLogin, consumeFreshLogin, login, cancelLogin, refresh, logout, setOrigin, connectHost }
}
