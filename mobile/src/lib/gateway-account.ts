import { discoverRealtime, type PhoneModel } from "./gateway-realtime"
import { discoverGatewayImageModels, type GatewayImageModels } from "./gateway-image-models"
import { discoverGatewayVoiceModels, type GatewayVoiceModels, type GatewayAudioParameters } from "./gateway-speech"
import { parseCapabilities, type ClientCapabilities } from "../../../frontend/src/lib/capabilities"
import { publishGatewayCapabilities, knownGatewayVoiceModels, knownGatewayAudioParameters, knownGatewayImageModels, realtimeCatalog } from "./gateway-capabilities"
import { Browser } from "@capacitor/browser"
import { AppLauncher } from "@capacitor/app-launcher"
import { Capacitor } from "@capacitor/core"
import { sha256 } from "@noble/hashes/sha2.js"
import { acceptAvatarURL } from "./avatar-url"
import { softwareVersion } from "./app-update"
import { b64urlToBytes, bytesToB64url, bytesToHex, randomBytes, utf8 } from "./bytes"
import { fingerprint } from "./crypto"
import { SESSION_ID_SIZE } from "./frame"
import { hubDeviceFields } from "./device"
import { gatewayFetch } from "./gateway-fetch"
import { loadOrCreateIdentity, loadSavedLinks, removeLink, saveLink, type SavedLink } from "./store"

// Official builds have a working default; self-hosted installations can override it.
export const DEFAULT_GATEWAY_ORIGIN = "https://ai.fofa.info:2440"
export const GATEWAY_ACCOUNT_EVENT = "zwai.gateway.account"
export const OFFICIAL_MODEL_ALIAS = "account"
const workspaceToolNames = new Set(["read", "write", "edit", "exec", "web_search", "web_fetch", "python_runner", "screenshot"])
const ORIGIN_KEY = "zwai.phone.gateway.origin"
const SESSION_KEY = "zwai.phone.gateway.session"
const PENDING_KEY = "zwai.phone.gateway.pending"
const CLIENT_PATH = "/client/api/v1"

export type GatewayStatus = "signed_out" | "checking" | "authorization_pending" | "account_pending" | "account_rejected" | "authorized" | "access_denied" | "expired" | "error"
export type GatewayUser = { id: string; username: string; display_name?: string; avatar_url?: string; approval_status?: string; enabled?: boolean }

// Copies only the fields the phone may keep. A picture is kept for the same
// person when a later response omits it; an address that fails the public
// rule never replaces a saved one. Mail and access keys are not fields here.
export function gatewayUser(user: GatewayUser, previous?: GatewayUser): GatewayUser {
  const next: GatewayUser = { id: user.id, username: typeof user.username === "string" ? user.username : "" }
  if (typeof user.display_name === "string") next.display_name = user.display_name
  if (typeof user.approval_status === "string" && user.approval_status) next.approval_status = user.approval_status
  if (typeof user.enabled === "boolean") next.enabled = user.enabled
  const avatar = acceptAvatarURL(user.avatar_url) ?? (previous?.id === user.id ? acceptAvatarURL(previous.avatar_url) : undefined)
  if (avatar) next.avatar_url = avatar
  return next
}
export type GatewayDevice = { id: string; expires_at: string; name?: string; platform?: string }
export type GatewaySession = { origin: string; token: string; user: GatewayUser; device: GatewayDevice }
export type GatewayHost = { id: string; name: string; hostname: string; display_name?: string; version: string; online: boolean; enabled: boolean; owner_user_id?: string; host_pub?: string; host_fp?: string }
export type GatewayModelProfile = { label: string; tools?: string[]; context_window?: number }
export type GatewayModelRole = { id: string; enabled: boolean; label: string }
export type GatewayModelSourceDescriptor = { source_id: string; source_kind: "gateway"; label: string; execution: "phone"; api_base_url: string; catalog_url: string; api_access_enabled: boolean; configurable?: boolean; defaults?: Record<string, string> }
export type GatewayBootstrap = {
  voice_parameters?: GatewayAudioParameters
  voice_models?: GatewayVoiceModels
  image_models?: GatewayImageModels
  realtime_models?: PhoneModel[]
  ocr_models?: GatewayImageModels
  capabilities_url?: string
  capabilities?: ClientCapabilities
  capability_status?: "ready" | "unavailable"
  gateway_models?: GatewayModelSourceDescriptor
  user: GatewayUser
  device: GatewayDevice
  models: { source_id: string; source_kind: "gateway"; label: string; execution: "phone"; api_base_url: string; catalog_url: string; api_access_enabled: boolean; profile?: GatewayModelProfile; configurable?: boolean; defaults?: Record<string,string>; roles?: GatewayModelRole[]; client_catalog_url?: string; reasoning_efforts?: string[] }
  pairlink: { enabled: boolean; hub_url: string; redeem_url: string; websocket_url: string; info_url: string }
  heartbeat_interval: number
  presence_ttl: number
}
export type GatewayPending = { origin: string; verifier: string; candidateToken: string; deviceCode: string; userCode: string; verificationURI: string; expiresAt: number; interval: number }
export type GatewayState = { status: GatewayStatus; session: GatewaySession; bootstrap?: GatewayBootstrap; hosts: GatewayHost[] }

export class GatewayError extends Error {
  constructor(readonly status: number, readonly code: string) {
    super(code)
    this.name = "GatewayError"
  }
}

export function normalizeGatewayOrigin(raw: string): string {
  let parsed: URL
  try { parsed = new URL(raw.trim()) } catch { throw new GatewayError(0, "invalid_gateway") }
  const local = parsed.hostname === "localhost" || parsed.hostname === "127.0.0.1" || parsed.hostname === "[::1]"
  if ((parsed.protocol !== "https:" && !(local && parsed.protocol === "http:")) || parsed.username || parsed.password || parsed.search || parsed.hash || parsed.pathname !== "/") {
    throw new GatewayError(0, "invalid_gateway")
  }
  return parsed.origin
}

export function getGatewayOrigin(): string {
  try { return normalizeGatewayOrigin(localStorage.getItem(ORIGIN_KEY) || DEFAULT_GATEWAY_ORIGIN) } catch { return DEFAULT_GATEWAY_ORIGIN }
}

export function setGatewayOrigin(origin: string) {
  const next = normalizeGatewayOrigin(origin)
  if (next !== getGatewayOrigin()) clearGatewaySession()
  localStorage.setItem(ORIGIN_KEY, next)
  localStorage.removeItem(PENDING_KEY)
  announce()
}

function announce() { window.dispatchEvent(new Event(GATEWAY_ACCOUNT_EVENT)) }

function validUsername(value: unknown): boolean {
  return typeof value === "string" && value.trim().length > 0
}

export function loadGatewaySession(): GatewaySession | null {
  try {
    const raw = localStorage.getItem(SESSION_KEY)
    const session = JSON.parse(raw || "null") as GatewaySession | null
    if (!session || normalizeGatewayOrigin(session.origin) !== session.origin || !/^agm_[a-f0-9]{64}$/.test(session.token) || !session.user?.id || !validUsername(session.user.username) || !session.device?.id || !Number.isFinite(Date.parse(session.device.expires_at))) return null
    const clean: GatewaySession = { origin: session.origin, token: session.token, user: gatewayUser(session.user), device: { id: session.device.id, expires_at: session.device.expires_at, name: session.device.name, platform: session.device.platform } }
    if (!clean.device.name) delete clean.device.name
    if (!clean.device.platform) delete clean.device.platform
    const encoded = JSON.stringify(clean)
    if (raw !== encoded) localStorage.setItem(SESSION_KEY, encoded)
    return clean
  } catch { return null }
}

export function saveGatewaySession(session: GatewaySession) {
  const clean: GatewaySession = { origin: session.origin, token: session.token, user: gatewayUser(session.user), device: session.device }
  localStorage.setItem(SESSION_KEY, JSON.stringify(clean))
  localStorage.removeItem(PENDING_KEY)
  announce()
}

export function clearGatewaySession() {
  // Tickets carry account authority. An independent anonymous pairing remains independent.
  localStorage.removeItem(SESSION_KEY)
  localStorage.removeItem(PENDING_KEY)
  dropGatewayLinks()
}

export function dropGatewayLinks() {
  for (const link of loadSavedLinks()) if (link.gatewayOwnerID) removeLink(link.fingerprint)
  announce()
}

export function saveGatewayPending(pending: GatewayPending) {
  localStorage.setItem(PENDING_KEY, JSON.stringify(pending))
}

export function loadGatewayPending(): GatewayPending | null {
  try {
    const value = JSON.parse(localStorage.getItem(PENDING_KEY) || "null") as GatewayPending | null
    if (!value || value.origin !== getGatewayOrigin() || !Number.isFinite(value.expiresAt) || value.expiresAt <= Date.now() || !Number.isInteger(value.interval) || value.interval < 5 || value.interval > 60 || !/^agm_[a-f0-9]{64}$/.test(value.candidateToken) || !/^[A-Za-z0-9_-]{43}$/.test(value.verifier) || !/^[A-Za-z0-9_-]{43}$/.test(value.deviceCode)) return null
    validateVerification(value.origin, value.verificationURI, value.userCode)
    return value
  } catch { return null }
}

export function clearGatewayPending() { localStorage.removeItem(PENDING_KEY) }

async function request<T>(origin: string, path: string, fetcher: typeof fetch, token = "", body?: unknown, signal?: AbortSignal, absoluteURL?: string, roles?: "3" | "4"): Promise<{ data: T; meta?: { total?: number } }> {
  const headers: Record<string, string> = { "Content-Type": "application/json" }
  if (token) headers.Authorization = "Bearer " + token
  if (roles || path === "/bootstrap") headers["X-AIGateway-Model-Roles"] = roles ?? "4"
  const controller = new AbortController()
  const aborted = () => controller.abort()
  signal?.addEventListener("abort", aborted, { once: true })
  if (signal?.aborted) controller.abort()
  const timer = window.setTimeout(() => controller.abort(), 15_000)
  try {
    const response = await fetcher(absoluteURL ?? normalizeGatewayOrigin(origin) + CLIENT_PATH + path, {
      method: body === undefined ? "GET" : "POST", headers,
      body: body === undefined ? undefined : JSON.stringify(body),
      credentials: "omit", cache: "no-store", redirect: "error", signal: controller.signal,
    })
    if (!response.ok) throw new GatewayError(response.status, response.status === 401 ? "session_expired" : response.status === 403 ? "access_denied" : response.status === 409 ? "pc_unavailable" : response.status === 429 ? "rate_limited" : "gateway_unavailable")
    const text = await response.text()
    if (text.length > (2 << 20)) throw new GatewayError(0, "invalid_gateway_response")
    const value = JSON.parse(text) as { data: T; meta?: { total?: number } }
    if (!value || typeof value !== "object" || !("data" in value)) throw new GatewayError(0, "invalid_gateway_response")
    return value
  } catch (err) {
    if (controller.signal.aborted && !signal?.aborted) throw new GatewayError(0, "gateway_timeout")
    throw err
  } finally {
    window.clearTimeout(timer)
    signal?.removeEventListener("abort", aborted)
  }
}

function safeGatewayVerificationPath(path: string): boolean {
  if (path === "/login") return true
  const prefix = CLIENT_PATH + "/auth/sso/"
  if (!path.startsWith(prefix) || !path.endsWith("/start")) return false
  const id = path.slice(prefix.length, -"/start".length)
  if (!id || id.length > 32 || id[0] < "a" || id[0] > "z" || id.endsWith("-")) return false
  return /^[a-z][a-z0-9-]*[a-z0-9]$|^[a-z]$/.test(id)
}

function validateVerification(origin: string, raw: string, publicCode: string) {
  const url = new URL(raw)
  if (url.origin !== origin || url.username || url.password || url.hash || !safeGatewayVerificationPath(url.pathname) || [...url.searchParams.keys()].length !== 1 || url.searchParams.get("mobile_code") !== publicCode || !/^[a-fA-F0-9]{4}(?:-[a-fA-F0-9]{4}){3}$/.test(publicCode)) {
    throw new GatewayError(0, "invalid_verification_url")
  }
}

function mobilePlatform(): "ios" | "android" {
  const platform = Capacitor.getPlatform()
  if (platform === "ios" || platform === "android") return platform
  return /iPhone|iPad|iPod/i.test(navigator.userAgent) ? "ios" : "android"
}

/** Bound this login's wait for a native acknowledgement. Ending the JavaScript
 * wait does not cancel an already dispatched system-browser operation. */
function nativeLoginStep<T>(start: () => Promise<T>, signal?: AbortSignal): Promise<T> {
  return new Promise((resolve, reject) => {
    let settled = false
    let timer: number | undefined
    const finish = (complete: () => void) => {
      if (settled) return
      settled = true
      window.clearTimeout(timer)
      signal?.removeEventListener("abort", aborted)
      complete()
    }
    const aborted = () => finish(() => reject(new DOMException("Aborted", "AbortError")))
    if (signal?.aborted) { aborted(); return }
    signal?.addEventListener("abort", aborted, { once: true })
    timer = window.setTimeout(() => finish(() => reject(new GatewayError(0, "gateway_timeout"))), 15_000)
    try {
      Promise.resolve(start()).then(
        (value) => finish(() => resolve(value)),
        (error: unknown) => finish(() => reject(error)),
      )
    } catch (error) { finish(() => reject(error)) }
  })
}

export async function startGatewayLogin(origin = getGatewayOrigin(), fetcher: typeof fetch = gatewayFetch, signal?: AbortSignal): Promise<GatewayPending> {
  const base = normalizeGatewayOrigin(origin)
  const verifier = bytesToB64url(randomBytes(32))
  const candidateToken = "agm_" + bytesToHex(randomBytes(32))
  const version = await nativeLoginStep(() => softwareVersion(), signal)
  if (signal?.aborted) throw new DOMException("Aborted", "AbortError")
  const { name } = hubDeviceFields(version)
  const { data } = await request<{ device_code: string; user_code: string; verification_uri: string; expires_at: string; interval: number }>(base, "/auth/mobile/start", fetcher, "", {
    name, version, device_pub: bytesToB64url(loadOrCreateIdentity().pub), platform: mobilePlatform(),
    candidate_token: candidateToken, code_challenge: bytesToB64url(sha256(utf8(verifier))),
  }, signal)
  validateVerification(base, data.verification_uri, data.user_code)
  const expiresAt = Date.parse(data.expires_at)
  if (!/^[A-Za-z0-9_-]{43}$/.test(data.device_code) || !Number.isFinite(expiresAt) || expiresAt <= Date.now() || expiresAt > Date.now() + 610_000 || !Number.isInteger(data.interval) || data.interval < 5 || data.interval > 60) throw new GatewayError(0, "invalid_gateway_response")
  const pending = { origin: base, verifier, candidateToken, deviceCode: data.device_code, userCode: data.user_code, verificationURI: data.verification_uri, expiresAt, interval: data.interval }
  if (signal?.aborted) throw new DOMException("Aborted", "AbortError")
  saveGatewayPending(pending)
  await nativeLoginStep(async () => {
    try {
      if (Capacitor.getPlatform() === "android") {
        const opened = await AppLauncher.openUrl({ url: pending.verificationURI })
        if (opened?.completed !== true) throw new GatewayError(0, "browser_unavailable")
      } else if (Capacitor.getPlatform() === "ios") {
        // Capacitor 7's fullscreen presenter creates a temporary window without
        // a UIWindowScene. Popover presents from the existing scene-owned bridge.
        await Browser.open({ url: pending.verificationURI, presentationStyle: "popover" })
      } else {
        await Browser.open({ url: pending.verificationURI })
      }
    } catch { throw new GatewayError(0, "browser_unavailable") }
  }, signal)
  return pending
}

export async function pollGatewayLogin(pending: GatewayPending, fetcher: typeof fetch = gatewayFetch, signal?: AbortSignal): Promise<{ status: GatewayStatus; session?: GatewaySession }> {
  if (Date.now() >= pending.expiresAt) return { status: "expired" }
  const { data } = await request<{ status: GatewayStatus; user?: GatewayUser; mobile_id?: string }>(pending.origin, "/auth/mobile/poll", fetcher, "", { device_code: pending.deviceCode, code_verifier: pending.verifier }, signal)
  if (!["authorization_pending", "account_pending", "account_rejected", "authorized", "access_denied", "expired"].includes(data.status)) throw new GatewayError(0, "invalid_gateway_response")
  if (data.status !== "authorized") return { status: data.status }
  const { data: principal } = await request<{ user: GatewayUser; device: GatewayDevice }>(pending.origin, "/auth/me", fetcher, pending.candidateToken, undefined, signal)
  if (!principal.user?.id || principal.user.id !== data.user?.id || !principal.device?.id || principal.device.id !== data.mobile_id || !Number.isFinite(Date.parse(principal.device.expires_at))) throw new GatewayError(0, "invalid_gateway_response")
  if (!validUsername(principal.user.username)) throw new GatewayError(0, "invalid_account_profile")
  return { status: "authorized", session: { origin: pending.origin, token: pending.candidateToken, user: gatewayUser(principal.user, data.user), device: principal.device } }
}

export async function readGatewaySession(session: GatewaySession, fetcher: typeof fetch = gatewayFetch, signal?: AbortSignal): Promise<GatewaySession> {
  if (Date.parse(session.device.expires_at) <= Date.now()) throw new GatewayError(401, "session_expired")
  const { data: principal } = await request<{ user: GatewayUser; device: GatewayDevice }>(session.origin, "/auth/me", fetcher, session.token, undefined, signal)
  if (principal.user?.id !== session.user.id || principal.device?.id !== session.device.id || principal.user.enabled === false || !Number.isFinite(Date.parse(principal.device.expires_at)) || Date.parse(principal.device.expires_at) <= Date.now()) throw new GatewayError(401, "session_expired")
  if (!validUsername(principal.user.username)) throw new GatewayError(0, "invalid_account_profile")
  return { origin: session.origin, token: session.token, user: gatewayUser(principal.user, session.user), device: principal.device }
}

export async function refreshGatewaySession(session: GatewaySession, fetcher: typeof fetch = gatewayFetch, signal?: AbortSignal): Promise<GatewayState> {
  const current = await readGatewaySession(session, fetcher, signal)
  if (current.user.approval_status !== "approved") return { status: current.user.approval_status === "rejected" ? "account_rejected" : "account_pending", session: current, hosts: [] }
  const { data: bootstrap } = await request<GatewayBootstrap>(session.origin, "/bootstrap", fetcher, session.token, undefined, signal)
  validateBootstrap(session.origin, bootstrap, current)
  bootstrap.capability_status = "unavailable"
  delete bootstrap.capabilities
  delete bootstrap.image_models
  delete bootstrap.realtime_models
  delete bootstrap.ocr_models
  try {
    const url = bootstrap.capabilities_url && new URL(bootstrap.capabilities_url)
    if (url && url.origin === session.origin && !url.username && !url.password && !url.search && !url.hash) {
      const { data } = await request<unknown>(session.origin, "", fetcher, session.token, undefined, signal, url.href, "4")
      bootstrap.capabilities = parseCapabilities(data)
      const caps = bootstrap.capabilities
      if (caps?.model_roles_version === 3 && [caps.sources.preset, caps.sources.gateway].some(s => s?.capabilities.image?.available || s?.capabilities.translation?.available)) {
        const { data: legacy } = await request<GatewayBootstrap>(session.origin, "/bootstrap", fetcher, session.token, undefined, signal, undefined, "3")
        validateBootstrap(session.origin, legacy, current)
        const sameSource = (a?: GatewayModelSourceDescriptor, b?: GatewayModelSourceDescriptor) =>
          a?.source_id === b?.source_id && a?.api_access_enabled === b?.api_access_enabled &&
          a?.configurable === b?.configurable && a?.api_base_url === b?.api_base_url && a?.catalog_url === b?.catalog_url
        if (legacy.capabilities_url !== bootstrap.capabilities_url || legacy.models.client_catalog_url !== bootstrap.models.client_catalog_url ||
          !sameSource(legacy.models, bootstrap.models) || !sameSource(legacy.gateway_models, bootstrap.gateway_models)) throw new GatewayError(0, "invalid_gateway_response")
        bootstrap.models = legacy.models
        bootstrap.gateway_models = legacy.gateway_models
      }
      if (caps) bootstrap.capability_status = "ready"
    }
  } catch (error) {
    if (signal?.aborted || error instanceof GatewayError && (error.status === 401 || error.status === 403)) throw error
    delete bootstrap.capabilities
    // Discovery failure closes gateway features without discarding account PCs.
  }
  bootstrap.image_models = knownGatewayImageModels(current)
  bootstrap.realtime_models = realtimeCatalog(current)
  bootstrap.voice_models = knownGatewayVoiceModels(current)
  bootstrap.voice_parameters = knownGatewayAudioParameters(current)
  publishGatewayCapabilities(current, bootstrap)
  if (bootstrap.user?.id === current.user.id) current.user = gatewayUser({ ...current.user, avatar_url: bootstrap.user.avatar_url }, current.user)
  const hosts: GatewayHost[] = []
  if (bootstrap.pairlink.enabled) {
    for (let page = 1; page <= 100; page++) {
      const { data, meta } = await request<GatewayHost[]>(session.origin, `/link-hosts?page=${page}&page_size=100`, fetcher, session.token, undefined, signal)
      if (!Array.isArray(data)) throw new GatewayError(0, "invalid_gateway_response")
      hosts.push(...data)
      if (data.length < 100 || hosts.length >= (meta?.total ?? Infinity)) break
    }
  }
  await request(session.origin, "/heartbeat", fetcher, session.token, {}, signal)
  return { status: "authorized", session: current, bootstrap, hosts }
}

export async function refreshGatewayFunctionalModels(session: GatewaySession, bootstrap: GatewayBootstrap, fetcher: typeof fetch = gatewayFetch, signal?: AbortSignal): Promise<GatewayBootstrap> {
  const voice_parameters: GatewayAudioParameters = {}
  const readCatalog = async (url: string) => {
    const target = new URL(url)
    if (target.origin !== session.origin || target.username || target.password || target.search || target.hash) throw new GatewayError(0, "invalid_gateway_response")
    return (await request<unknown>(session.origin, "", fetcher, session.token, undefined, signal, target.href)).data
  }
  const [voice_models, image_models, ocr_models, realtime_models] = await Promise.all([
    discoverGatewayVoiceModels(bootstrap, readCatalog, voice_parameters),
    discoverGatewayImageModels(bootstrap, readCatalog),
    discoverGatewayImageModels(bootstrap, readCatalog, "ocr"),
    discoverRealtime(bootstrap, readCatalog),
  ])
  if (signal?.aborted) throw new DOMException("Aborted", "AbortError")
  return { ...bootstrap, voice_models, voice_parameters, image_models, ocr_models, realtime_models }
}

function validateBootstrap(origin: string, bootstrap: GatewayBootstrap, session: GatewaySession) {
  if (bootstrap.user?.id !== session.user.id || bootstrap.device?.id !== session.device.id || !bootstrap.models?.source_id?.startsWith("gateway:") || !bootstrap.pairlink) throw new GatewayError(0, "invalid_gateway_response")
  const expected = [
    [bootstrap.models.api_base_url, origin + "/v1"], [bootstrap.models.catalog_url, origin + "/v1/models"],
    [bootstrap.pairlink.hub_url, origin], [bootstrap.pairlink.redeem_url, origin + "/pairlink/v1/pairings/redeem"],
    [bootstrap.pairlink.info_url, origin + "/pairlink/v1/info"], [bootstrap.pairlink.websocket_url, origin.replace(/^http/, "ws") + "/pairlink/v1/ws"],
  ]
  if (expected.some(([value, target]) => value !== target)) throw new GatewayError(0, "invalid_gateway_response")
  const invalid = () => { throw new GatewayError(0, "invalid_gateway_response") }
  const models = bootstrap.models
  if (typeof models.api_access_enabled !== "boolean" || (models.configurable !== undefined && typeof models.configurable !== "boolean")) invalid()
  if (models.client_catalog_url !== undefined && models.client_catalog_url !== origin + "/client/models/v1/preset/models") invalid()
  const roleIDs = new Set(["conversation", "title", "compact", "translation", "naming", "embedding", "ocr", "decisions", "transcription", "speech", "image", "realtime"])
  if (models.roles !== undefined) {
    if (!Array.isArray(models.roles) || models.roles.length > roleIDs.size) invalid()
    const seen = new Set<string>()
    for (const role of models.roles) {
      if (!role || !roleIDs.has(role.id) || seen.has(role.id) || typeof role.enabled !== "boolean" || typeof role.label !== "string" || role.label.length > 255 || /[\u0000-\u001f\u007f]/.test(role.label)) invalid()
      seen.add(role.id)
    }
    models.roles = models.roles.map(({ id, enabled, label }) => ({ id, enabled, label }))
  }
  if (models.defaults !== undefined) {
    if (!models.defaults || typeof models.defaults !== "object" || Array.isArray(models.defaults) || Object.entries(models.defaults).some(([role, name]) => !roleIDs.has(role) || typeof name !== "string" || !name || name.length > 255)) invalid()
  }
  if (bootstrap.gateway_models !== undefined) {
    const source = bootstrap.gateway_models
    if (!source || source.configurable !== undefined && typeof source.configurable !== "boolean" || source.defaults !== undefined && (!source.defaults || typeof source.defaults !== "object" || Array.isArray(source.defaults) || Object.entries(source.defaults).some(([role, name]) => !roleIDs.has(role) || role === "naming" || typeof name !== "string" || !name || name.length > 255)) || typeof source.source_id !== "string" || !source.source_id.startsWith("gateway:") || source.source_id.length > 128 || source.source_id === models.source_id || source.source_kind !== "gateway" || source.execution !== "phone" || typeof source.label !== "string" || source.label.length > 255 || typeof source.api_access_enabled !== "boolean" || source.api_base_url !== origin + "/client/models/v1/gateway" || source.catalog_url !== origin + "/client/models/v1/gateway/models") invalid()
    bootstrap.gateway_models = { source_id: source.source_id, source_kind: "gateway", execution: "phone", label: source.label, api_access_enabled: source.api_access_enabled, api_base_url: source.api_base_url, catalog_url: source.catalog_url, configurable: source.configurable, defaults: source.defaults }
  }
  const profile = acceptAccountProfile(bootstrap.models.profile)
  if (profile) bootstrap.models.profile = profile
  else delete bootstrap.models.profile
}

// Keep guidance off the serializable profile, settings and direct chat.
// Only a live call using this exact preset can read it.
const voiceGuidance = new WeakMap<GatewayModelProfile, string>()
export function presetCallGuidance(profile?: GatewayModelProfile) {
  return profile && voiceGuidance.get(profile)
}
function acceptAccountProfile(raw: unknown): GatewayModelProfile | undefined {
  if (raw == null) return undefined
  if (typeof raw !== "object" || Array.isArray(raw)) throw new GatewayError(0, "invalid_gateway_response")
  const body = raw as Record<string, unknown>
  const label = typeof body.label === "string" ? body.label.trim() : ""
  if (!label || [...label].length > 64) throw new GatewayError(0, "invalid_gateway_response")
  if ("instruction" in body) {
    if (typeof body.instruction !== "string" || new TextEncoder().encode(body.instruction.trim()).length > 8192) {
      throw new GatewayError(0, "invalid_gateway_response")
    }
  }
  let tools: string[] | undefined
  if ("tools" in body) {
    if (!Array.isArray(body.tools)) throw new GatewayError(0, "invalid_gateway_response")
    const seen = new Set<string>()
    tools = []
    for (const item of body.tools) {
      const name = typeof item === "string" ? item.trim() : ""
      if (!workspaceToolNames.has(name) || seen.has(name)) throw new GatewayError(0, "invalid_gateway_response")
      seen.add(name)
      tools.push(name)
    }
  }
  if (body.context_window != null && (typeof body.context_window !== "number" || !Number.isInteger(body.context_window) || body.context_window <= 0)) {
    throw new GatewayError(0, "invalid_gateway_response")
  }
  const profile = {
    label,
    ...(tools ? { tools } : {}),
    ...(typeof body.context_window === "number" ? { context_window: body.context_window } : {}),
  }
  if (typeof body.instruction === "string" && body.instruction.trim()) voiceGuidance.set(profile, body.instruction.trim())
  return profile
}

export async function logoutGatewaySession(session: GatewaySession, fetcher: typeof fetch = gatewayFetch) {
  await request(session.origin, "/auth/logout", fetcher, session.token, {})
}

export async function issueGatewayHostLink(session: GatewaySession, hostID: string, fetcher: typeof fetch = gatewayFetch): Promise<SavedLink> {
  requireCurrentGatewaySession(session)
  if (!hostID) throw new GatewayError(400, "invalid_pc")
  const { data } = await request<{ binding_id: string; ticket: string; host_pub: string; session_id: string }>(session.origin, "/link-hosts/" + encodeURIComponent(hostID) + "/connect", fetcher, session.token, {
    device_pub: bytesToB64url(loadOrCreateIdentity().pub), ...hubDeviceFields(await softwareVersion()),
  })
  requireCurrentGatewaySession(session)
  const hostPub = b64urlToBytes(data.host_pub)
  if (hostPub.length !== 32 || !/^[a-f0-9]+$/i.test(data.session_id) || data.session_id.length !== SESSION_ID_SIZE * 2 || !/^[a-f0-9]{64}$/i.test(data.ticket) || !data.binding_id) throw new GatewayError(0, "invalid_gateway_response")
  return { hubURL: session.origin, ticket: data.ticket, hostPub: data.host_pub, sessionID: data.session_id, fingerprint: fingerprint(hostPub), gatewayOrigin: session.origin, gatewayOwnerID: session.user.id, gatewayHostID: hostID, gatewayMobileID: session.device.id }
}

export function requireCurrentGatewaySession(session: GatewaySession) {
  const current = loadGatewaySession()
  if (!current || current.token !== session.token || current.origin !== session.origin || current.user.id !== session.user.id || current.device.id !== session.device.id || Date.parse(current.device.expires_at) <= Date.now()) throw new GatewayError(401, "session_expired")
  if (current.user.approval_status !== "approved") throw new GatewayError(403, "access_denied")
}

export async function connectGatewayHost(session: GatewaySession, hostID: string, fetcher: typeof fetch = gatewayFetch): Promise<SavedLink> {
  const saved = await issueGatewayHostLink(session, hostID, fetcher)
  saveLink(saved)
  return saved
}

export function gatewayLinkForReconnect(saved: SavedLink): SavedLink {
  const session = loadGatewaySession()
  if (!session || session.origin !== saved.gatewayOrigin || session.user.id !== saved.gatewayOwnerID || session.device.id !== saved.gatewayMobileID || Date.parse(session.device.expires_at) <= Date.now() || !saved.gatewayHostID) throw new GatewayError(401, "session_expired")
  if (session.user.approval_status !== "approved") throw new GatewayError(403, "access_denied")
  const current = loadSavedLinks().find((row) => row.fingerprint === saved.fingerprint && row.hostPub === saved.hostPub && row.gatewayOwnerID === saved.gatewayOwnerID && row.gatewayOrigin === saved.gatewayOrigin && row.gatewayHostID === saved.gatewayHostID && row.gatewayMobileID === saved.gatewayMobileID)
  if (!current) throw new GatewayError(403, "pc_unlinked")
  // The Hub validates the ticket's live authority. Reconnect cannot undo a
  // revoked binding or spend another binding row by issuing a replacement.
  return current
}
