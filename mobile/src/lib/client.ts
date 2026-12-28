import { openHubSocket, openBrowserSocket, type HubSocket, type SocketOpener } from "./hub-socket"
import { b64urlToBytes, bytesToB64url, bytesToHex, equalBytes, hexToBytes } from "./bytes"
import { fingerprint, finish, initiate, type Identity, type Session } from "./crypto"
import { t } from "./i18n"
import {
  httpToWS,
  KEY_SIZE,
  marshalFrame,
  originURL,
  TYPE_DATA,
  TYPE_HANDSHAKE,
  TYPE_LABEL,
  TYPE_PUNCH_PING,
  unmarshalFrame,
  type Frame,
} from "./frame"
import { MAX_LAN_FRAME, nativeLAN, type LANAdapter, type LANStream } from "./lan-stream"
import { LANTransport, type LANControl } from "./lan-transport"
import { reportLANFailure } from "./lan-report"
import { parseOffer, type Offer } from "./offer"
import { softwareVersion } from "./app-update"
import { deviceLabel, hubDeviceFields } from "./device"
import {
  decodeResponse,
  encodeRequest,
  nextRPCId,
  OpAnswer,
  OpAudioChunk,
  OpCatalog,
  OpDeliver,
  OpFollowupSelection,
  OpPlanningInput,
  OpFileChunk,
  OpFiles,
  OpGeneratedImageChunk,
  OpGetCompletionLimit,
  OpGetTimeouts,
  OpGoalVerificationReceipt,
  OpHello,
  OpHostUpdateCheck,
  OpHostUpdateStart,
  OpHostUpdateStatus,
  OpInboxCheck,
  OpInputImageChunk,
  OpList,
  OpLog,
  OpMeta,
  OpMore,
  OpOpen,
  OpProjectGet,
  OpSearchThreads,
  OpSend,
  OpSideChatDelta,
  OpTranslationDelta,
  OpStart,
  OpSteer,
  OpStop,
  OpTaskPanelRead,
  OpUnwatch,
  OpWatch,
  PROTOCOL_V,
  type RemoteRequest,
  type RemoteResponse,
} from "./rpc"
import {
  loadOrCreateIdentity,
  type SavedLink,
} from "./store"

export const TICKET_PROTO = "pairlink.ticket."
/** Same cadence as the Go host: hub quiet-WS is 60s, so this must be shorter. */
export const KEEP_ALIVE_MS = 15_000
export const RPC_TIMEOUT_MS = 15_000
export const WS_OPEN_TIMEOUT_MS = 10_000
export const HANDSHAKE_TIMEOUT_MS = 5_000

const NET_DOWN = new Set(["ws error", "ws timeout", "fetch failed"])
const NET_TIMEOUT = new Set(["rpc timeout", "handshake timeout"])
const NET_CLOSED = new Set(["offline"])
// No close frame, or the peer vanished: the browser will not say why.
const CLOSE_DOWN = new Set([0, 1001, 1006, 1015])
const CLOSE_CLEAN = new Set([1000, 1005])
const RETRYABLE_LAN_READS = new Set([
  OpAudioChunk, OpCatalog, OpFileChunk, OpFiles, OpGeneratedImageChunk, OpGetCompletionLimit, OpGetTimeouts,
  OpGoalVerificationReceipt, OpHello, OpInboxCheck, OpInputImageChunk, OpList, OpLog, OpMeta, OpMore, OpOpen, OpProjectGet, OpSearchThreads,
])
const GATEWAY_UPDATE_OPS = new Set([OpHostUpdateCheck, OpHostUpdateStart, OpHostUpdateStatus])
const USER_WRITE_OPS = new Set([OpAnswer, OpDeliver, OpFollowupSelection, OpPlanningInput, OpSend, OpStart, OpSteer, OpStop])
const WRITE_RECEIPT_MS = 1_000

export type FaultKind = "network" | "remote"

export class LinkFault extends Error {
  readonly kind: FaultKind
  constructor(code: string, kind: FaultKind) {
    super(code)
    this.name = "LinkFault"
    this.kind = kind
  }
}

// A WebSocket error event has no status. The close code is the fact:
// 1006/1015 never got a frame (server down or the network cut); a reason
// or an application close code is the peer answering.
export function faultFromClose(ev: { code?: number; reason?: string }): LinkFault {
  const reason = typeof ev.reason === "string" ? ev.reason.trim() : ""
  if (reason) return new LinkFault(reason, "remote")
  const code = typeof ev.code === "number" ? ev.code : 1006
  if (CLOSE_CLEAN.has(code)) return new LinkFault("offline", "network")
  if (CLOSE_DOWN.has(code)) return new LinkFault(`ws close ${code}`, "network")
  return new LinkFault(`ws close ${code}`, "remote")
}

export function linkFault(err: unknown): LinkFault {
  if (err instanceof LinkFault) return err
  if (err instanceof TypeError) return new LinkFault("fetch failed", "network")
  const raw = err instanceof Error ? err.message : String(err)
  if (raw === "host offline" || NET_DOWN.has(raw) || NET_TIMEOUT.has(raw) || NET_CLOSED.has(raw)) {
    return new LinkFault(raw, "network")
  }
  const close = /^ws close (\d+)$/.exec(raw)
  if (close) return faultFromClose({ code: Number(close[1]) })
  return new LinkFault(raw, "remote")
}

export type RedeemResult = {
  ticket: string
  hostPub: Uint8Array
  sessionID: Uint8Array
}

export function hubError(status: number, text: string): Error {
  const trimmed = text.trim()
  let msg = trimmed || String(status)
  if (trimmed.startsWith("{")) {
    try {
      const body = JSON.parse(trimmed) as { error?: string }
      if (body.error?.trim()) msg = body.error.trim()
    } catch {
      // raw text is still the error
    }
  }
  if (msg === "host offline") return new LinkFault(msg, "network")
  return new LinkFault(msg, "remote")
}

export function bindError(err: unknown): string {
  return linkError(err)
}

export function remoteError(detail: string): string {
  const text = detail.trim()
  if (text === "web_execution_unsupported") return t("account.webPCUpgrade")
  if (!text) return t("err.rpc")
  return t("err.remote", { detail: text })
}

export function linkError(err: unknown, managed = false): string {
  const fault = linkFault(err)
  if (fault.message === "rpc outcome unknown") return t("err.rpc.unconfirmed")
  if (fault.message === "pc_upgrade_pending" || fault.message === "pc_pairing_busy") return t("account.upgradeFailed")
  if (fault.message === "host offline") return t(managed ? "account.hostOffline" : "scan.hostOffline")
  if (fault.kind === "remote") return remoteError(fault.message)
  if (NET_TIMEOUT.has(fault.message)) {
    return t("err.net.timeout", { reason: fault.message })
  }
  if (NET_DOWN.has(fault.message) || fault.message.startsWith("ws close ")) {
    return t("err.net.down", { reason: fault.message })
  }
  return t("err.net.closed", { reason: fault.message })
}

export type PendingWait = {
  resolve: (r: RemoteResponse) => void
  reject: (e: Error) => void
  timer: number
  onTranslationDelta?: (resp: RemoteResponse) => void
  onSideChatDelta?: (resp: RemoteResponse) => void
}

type TrackedRPC = PendingWait & {
  request: RemoteRequest
  raw: Uint8Array
  via: "direct" | "relay" | "receipt"
  deadline: number
}

export type RPCOptions = {
  dropOnTimeout?: boolean
  timeoutMs?: number
  signal?: AbortSignal
  onTranslationDelta?: PendingWait["onTranslationDelta"]
  onSideChatDelta?: PendingWait["onSideChatDelta"]
  /** Treat timeout as inactivity and keep listening for the original reply. */
  onSlow?: () => void
}

export type DeviceLinkOpts = {
  bindingScoped?: boolean
  keepAliveMs?: number
  rpcTimeoutMs?: number
  version?: string
  onPathChange?: (path: string) => void
  lanAdapter?: LANAdapter | null
}

export async function redeemOffer(
  offer: Offer,
  device: Identity,
  fetcher: typeof fetch = fetch,
  version = "",
): Promise<RedeemResult> {
  const res = await fetcher(originURL(offer.hubURL) + "/pairlink/v1/pairings/redeem", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({
      code: offer.code,
      device_pub: bytesToB64url(device.pub),
      ...hubDeviceFields(version),
    }),
  })
  const text = await res.text()
  if (!res.ok) throw hubError(res.status, text)
  const body = JSON.parse(text) as {
    ticket: string
    host_pub: string
    session_id: string
  }
  const hostPub = b64urlToBytes(body.host_pub)
  if (hostPub.length !== 32) throw new Error("bad host_pub")
  return {
    ticket: body.ticket,
    hostPub,
    sessionID: hexToBytes(body.session_id),
  }
}

export function linkFromBind(bound: {
  identity: Identity
  redeemed: RedeemResult
  version: string
  onPathChange?: DeviceLinkOpts["onPathChange"]
  lanAdapter?: DeviceLinkOpts["lanAdapter"]
}): DeviceLink {
  return new DeviceLink(bound.identity, bound.redeemed.hostPub, bound.redeemed.sessionID, {
    version: bound.version,
    onPathChange: bound.onPathChange,
    lanAdapter: bound.lanAdapter,
  })
}

export class DeviceLink {
  private ws: HubSocket | null = null
  private sess: Session | null = null
  private pending = new Map<string, TrackedRPC>()
  private keepTimer = 0
  private closing = false
  private dropped = false
  private readonly keepAliveMs: number
  private readonly rpcTimeoutMs: number
  private readonly version: string
  private readonly bindingScoped: boolean
  private readonly lanAdapter: LANAdapter | null
  private lan?: LANTransport
  private lastDisconnect?: Error
  private desiredWatch?: string
  private watchInFlight?: string
  path = "relay"
  sessionIDHex = ""
  onPush?: (resp: RemoteResponse) => void
  onDisconnect?: (err: Error) => void
  onPathChange?: (path: string) => void
  onRouteRecovered?: () => void
  onWriteUnconfirmed?: (request: RemoteRequest) => void

  constructor(
    readonly identity: Identity,
    readonly hostPub: Uint8Array,
    readonly sessionID: Uint8Array,
    opts: DeviceLinkOpts = {},
  ) {
    this.sessionIDHex = bytesToHex(sessionID)
    this.keepAliveMs = opts.keepAliveMs ?? KEEP_ALIVE_MS
    this.rpcTimeoutMs = opts.rpcTimeoutMs ?? RPC_TIMEOUT_MS
    this.version = opts.version ?? ""
    this.bindingScoped = opts.bindingScoped ?? false
    this.onPathChange = opts.onPathChange
    this.lanAdapter = opts.lanAdapter === undefined ? nativeLAN() : opts.lanAdapter
  }

  get systemUpdateRequiresRelay(): boolean { return this.path === "direct" }

  alive(): boolean {
    return Boolean(this.sess && this.ws && this.ws.readyState === 1)
  }

  async connect(
    hubURL: string,
    ticket: string,
    open: SocketOpener = openBrowserSocket,
  ): Promise<void> {
    this.closing = false
    this.dropped = false
    this.lastDisconnect = undefined
    this.desiredWatch = undefined
    this.watchInFlight = undefined
    const url = httpToWS(hubURL)
    const proto = TICKET_PROTO + ticket
    const ws = openHubSocket(url, proto, this.identity.pub, this.hostPub, this.sessionID, open, this.bindingScoped)
    this.ws = ws
    try {
      await new Promise<void>((resolve, reject) => {
        const timer = window.setTimeout(
          () => reject(new LinkFault("ws timeout", "network")),
          WS_OPEN_TIMEOUT_MS,
        )
        const fail = (err: Error) => {
          window.clearTimeout(timer)
          reject(err)
        }
        ws.onopen = () => {
          window.clearTimeout(timer)
          resolve()
        }
        ws.onerror = () => {
          window.setTimeout(() => {
            if (ws.readyState !== 1) fail(new LinkFault("ws error", "network"))
          }, 0)
        }
        ws.onclose = (ev) => fail(faultFromClose(ev))
      })
      this.announceLabels()
      await this.handshake()
      if (!this.alive() || this.ws !== ws) throw new LinkFault("offline", "network")
      ws.onmessage = (ev) => this.onMessage(ev)
      ws.onerror = () => {
        window.setTimeout(() => {
          if (this.ws === ws) this.drop(new LinkFault("ws error", "network"))
        }, 0)
      }
      ws.onclose = (ev) => { if (this.ws === ws) this.drop(faultFromClose(ev)) }
      this.startKeepAlive()
      await this.startLAN(hubURL, ticket)
      if (!this.alive() || this.ws !== ws) throw this.lastDisconnect ?? new LinkFault("offline", "network")
    } catch (error) {
      if (this.ws === ws) {
        this.ws = null
        this.sess = null
        this.stopLAN()
        this.stopKeepAlive()
      }
      ws.close()
      throw error
    }
  }

  /** Hub-visible name and software version. Not a sealed hello. */
  private announceLabels() {
    if (!this.ws || this.ws.readyState !== 1) return
    const payload = new TextEncoder().encode(JSON.stringify(hubDeviceFields(this.version)))
    this.ws.send(
      marshalFrame({
        type: TYPE_LABEL,
        dst: new Uint8Array(KEY_SIZE),
        src: this.identity.pub,
        sessionID: this.sessionID,
        payload,
      }),
    )
  }

  /** Tell the PC the model line. An old host answers unknown_op; ignore it. */
  async announceDevice(label = deviceLabel()): Promise<RemoteResponse | undefined> {
    if (!this.alive()) return
    try {
      return await this.rpc({ op: OpHello, text: label })
    } catch {
      return
    }
  }

  private handshake(): Promise<void> {
    if (!this.ws) return Promise.reject(new LinkFault("offline", "network"))
    const { hs, msg } = initiate(this.identity, this.hostPub)
    this.ws.send(
      marshalFrame({
        type: TYPE_HANDSHAKE,
        dst: this.hostPub,
        src: this.identity.pub,
        sessionID: this.sessionID,
        payload: msg,
      }),
    )
    return new Promise((resolve, reject) => {
      const timer = window.setTimeout(
        () => reject(new LinkFault("handshake timeout", "network")),
        HANDSHAKE_TIMEOUT_MS,
      )
      const fail = (err: Error) => {
        window.clearTimeout(timer)
        reject(err)
      }
      const sock = this.ws!
      sock.onerror = () => {
        window.setTimeout(() => {
          if (!this.sess) fail(new LinkFault("ws error", "network"))
        }, 0)
      }
      sock.onclose = (ev) => fail(faultFromClose(ev))
      this.ws!.onmessage = (ev) => {
        try {
          const fr = unmarshalFrame(asBytes(ev.data))
          if (fr.type === TYPE_HANDSHAKE && equalBytes(fr.src, this.hostPub)) {
            this.sess = finish(hs, fr.payload)
            window.clearTimeout(timer)
            resolve()
            return
          }
          this.onFrame(fr)
        } catch (err) {
          window.clearTimeout(timer)
          reject(err)
        }
      }
    })
  }

  private onMessage(ev: MessageEvent) {
    try {
      this.onFrame(unmarshalFrame(asBytes(ev.data)))
    } catch {
      // junk frame: keep the session
    }
  }

  private onFrame(fr: Frame) {
    if (fr.type !== TYPE_DATA || !this.sess) return
    this.deliverSealed(fr.payload)
  }

  private deliverSealed(payload: Uint8Array) {
    if (!this.sess) return
    let plain: Uint8Array
    try {
      plain = this.sess.open(payload)
    } catch {
      return
    }
    let resp: RemoteResponse
    try {
      resp = decodeResponse(plain)
    } catch {
      return
    }
    if (this.lan?.receiveRelay(resp) || this.lan && !this.lan.acceptRelayApplication()) return
    deliverResponse(this.pending, resp, this.onPush)
  }

  private sendRelay(raw: Uint8Array): void {
    if (!this.ws || !this.sess || !this.alive()) throw new LinkFault("offline", "network")
    this.ws.send(marshalFrame({
      type: TYPE_DATA,
      dst: this.hostPub,
      src: this.identity.pub,
      sessionID: this.sessionID,
      payload: this.sess.seal(raw),
    }))
  }

  async rpc(
    partial: Omit<RemoteRequest, "v" | "id"> & { id?: string },
    opts?: RPCOptions,
  ): Promise<RemoteResponse> {
    const signal = opts?.signal
    if (signal?.aborted) throw new DOMException("Aborted", "AbortError")
    if (!this.alive() || !this.sess || !this.ws) throw new LinkFault("offline", "network")
    const req: RemoteRequest = {
      v: PROTOCOL_V,
      id: partial.id ?? nextRPCId(),
      ...partial,
    }
    const watch = req.op === OpWatch || req.op === OpUnwatch
    if (watch) this.desiredWatch = this.watchInFlight = req.id
    try {
      const update = GATEWAY_UPDATE_OPS.has(req.op)
      // Ready callbacks can start another handover before a suspended caller runs.
      for (;;) {
        const wait = update ? this.lan?.relayForSystemUpdate() : this.lan?.whenReady()
        if (!wait) break
        await waitForRPCPath(wait, signal)
      }
      if (signal?.aborted) throw new DOMException("Aborted", "AbortError")
      if (!this.alive()) throw this.lastDisconnect ?? new LinkFault("offline", "network")
      if (watch && this.desiredWatch !== req.id) throw new DOMException("Aborted", "AbortError")
      return await this.sendRequest(req, opts)
    } finally {
      if (this.watchInFlight === req.id) this.watchInFlight = undefined
    }
  }

  private async sendRequest(req: RemoteRequest, opts?: RPCOptions): Promise<RemoteResponse> {
    const raw = encodeRequest(req)
    if (raw.length > MAX_LAN_FRAME) throw new LinkFault("too_large", "remote")
    if (this.pending.has(req.id)) throw new LinkFault("duplicate request id", "remote")
    const stream = this.lan?.directStream()
    const signal = opts?.signal
    const timeout = opts?.timeoutMs ?? this.rpcTimeoutMs
    const deadline = performance.now() + timeout
    const abort = () => {
      this.clearWait(req.id)?.reject(new DOMException("Aborted", "AbortError"))
    }
    const p = new Promise<RemoteResponse>((resolve, reject) => {
      const timer = window.setTimeout(() => {
        if (opts?.onSlow) {
          opts.onSlow()
          return
        }
        const pending = this.clearWait(req.id)
        if (!pending) return
        const err = pending.via === "direct" && !this.retryable(req)
          ? this.unconfirmed(req) : new LinkFault("rpc timeout", "network")
        reject(err)
        // Inbox RPCs own the socket. A side read (local agent list) must
        // not tear the PC down when the walk is slow.
        if (opts?.dropOnTimeout !== false) this.drop(err)
      }, timeout)
      this.pending.set(req.id, {
        request: req, raw, via: stream ? "direct" : "relay", resolve, reject, timer, deadline,
        onTranslationDelta: opts?.onTranslationDelta, onSideChatDelta: opts?.onSideChatDelta,
      })
    })
    signal?.addEventListener("abort", abort, { once: true })
    if (stream) this.sendDirect(stream, raw)
    else this.sendApplicationRelay(raw)
    try {
      return await p
    } finally {
      signal?.removeEventListener("abort", abort)
    }
  }

  close() {
    this.closing = true
    this.stopKeepAlive()
    this.stopLAN()
    const ws = this.ws
    this.ws = null
    this.sess = null
    this.failPending(new LinkFault("offline", "network"))
    try {
      ws?.close()
    } catch {
      // already gone
    }
  }

  private startLAN(hubURL: string, ticket: string): Promise<void> | undefined {
    this.stopLAN()
    if (!this.lanAdapter) return
    const lan = new LANTransport(this.lanAdapter, {
      failure: (attempt, stage, reason) => { void reportLANFailure(hubURL, ticket, this.sessionIDHex, attempt, stage, reason) },
      relay: raw => this.sendRelay(raw),
      idle: () => this.pending.size === 0,
      directResponse: resp => deliverResponse(this.pending, resp, this.onPush),
      receipt: control => this.readWriteReceipt(control),
      onFence: () => this.setPath("reconnecting"),
      onPath: (path, recovered) => {
        this.setPath(path)
        if (!recovered) return
        if (path === "relay") this.resumeAfterDirectLoss(lan)
        if (this.alive() && !this.watchInFlight) this.onRouteRecovered?.()
      },
      onUnavailable: () => this.drop(new LinkFault("offline", "network")),
    })
    this.lan = lan
    return lan.start()
  }

  private stopLAN(): void {
    this.lan?.close()
    this.lan = undefined
    this.setPath("relay")
  }

  private setPath(path: string): void {
    if (this.path === path) return
    this.path = path
    this.onPathChange?.(path)
  }

  private sendApplicationRelay(raw: Uint8Array): void {
    try { this.sendRelay(raw) } catch { this.drop(new LinkFault("offline", "network")) }
  }

  private sendDirect(stream: LANStream, raw: Uint8Array): void {
    void stream.send(raw).catch(error => this.lan?.lostDirect(stream, error))
  }

  private retryable(request: RemoteRequest): boolean {
    if (request.op === OpWatch || request.op === OpUnwatch) return request.id === this.desiredWatch
    if (request.op === OpTaskPanelRead) return Boolean(request.transfer_id)
    return RETRYABLE_LAN_READS.has(request.op)
  }

  private resumeAfterDirectLoss(lan: LANTransport): void {
    for (const [id, waiting] of this.pending) {
      if (waiting.via !== "direct") continue
      if (this.retryable(waiting.request)) {
        waiting.via = "relay"
        this.sendApplicationRelay(waiting.raw)
      } else if (waiting.request.op === OpWatch || waiting.request.op === OpUnwatch) {
        this.clearWait(id)?.reject(new DOMException("Aborted", "AbortError"))
      } else {
        waiting.via = "receipt"
        window.clearTimeout(waiting.timer)
        const wait = Math.max(0, Math.min(WRITE_RECEIPT_MS, waiting.deadline - performance.now()))
        waiting.timer = window.setTimeout(() => this.rejectUnconfirmed(id), wait)
        lan.readReceipt(id)
      }
    }
  }

  private readWriteReceipt(control: LANControl): void {
    const id = control.nonce
    if (!id || this.pending.get(id)?.via !== "receipt") return
    const response = control.receipt
    if (control.type === "receipt_result" && response?.id === id && response.v === PROTOCOL_V && typeof response.ok === "boolean") {
      deliverResponse(this.pending, response)
    } else this.rejectUnconfirmed(id)
  }

  private rejectUnconfirmed(id: string): void {
    const wait = this.clearWait(id)
    if (wait) wait.reject(this.unconfirmed(wait.request))
  }

  private unconfirmed(request: RemoteRequest): LinkFault {
    if (USER_WRITE_OPS.has(request.op)) this.onWriteUnconfirmed?.(request)
    return new LinkFault("rpc outcome unknown", "network")
  }

  private startKeepAlive() {
    this.stopKeepAlive()
    if (this.keepAliveMs <= 0) return
    this.keepTimer = window.setInterval(() => this.ping(), this.keepAliveMs)
  }

  private stopKeepAlive() {
    if (this.keepTimer) {
      window.clearInterval(this.keepTimer)
      this.keepTimer = 0
    }
  }

  private ping() {
    if (!this.alive() || !this.ws) return
    try {
      // Data frame, not a WebSocket ping: the hub only resets its idle
      // deadline on a binary message. Control pings never reach ReadMessage.
      this.ws.send(
        marshalFrame({
          type: TYPE_PUNCH_PING,
          dst: this.identity.pub,
          src: this.identity.pub,
          sessionID: this.sessionID,
          payload: new Uint8Array(0),
        }),
      )
    } catch {
      this.drop(new LinkFault("offline", "network"))
    }
  }

  private drop(err: Error) {
    if (this.closing || this.dropped) return
    this.dropped = true
    this.lastDisconnect = err
    this.stopKeepAlive()
    this.stopLAN()
    const ws = this.ws
    this.ws = null
    this.sess = null
    this.failPending(err)
    try {
      ws?.close()
    } catch {
      // already gone
    }
    this.onDisconnect?.(err)
  }

  private clearWait(id: string) {
    const wait = this.pending.get(id)
    if (!wait) return
    window.clearTimeout(wait.timer)
    this.pending.delete(id)
    return wait
  }

  private failPending(err: Error) {
    const waiting = [...this.pending.values()]
    this.pending.clear()
    for (const wait of waiting) {
      window.clearTimeout(wait.timer)
      const ambiguous = wait.via === "receipt" || wait.via === "direct" && !this.retryable(wait.request)
      wait.reject(ambiguous ? this.unconfirmed(wait.request) : err)
    }
  }
}

async function waitForRPCPath(wait: Promise<void>, signal?: AbortSignal): Promise<void> {
  if (!signal) return wait
  if (signal.aborted) throw new DOMException("Aborted", "AbortError")
  let abort!: () => void
  try {
    await Promise.race([wait, new Promise<void>((_, reject) => {
      abort = () => reject(new DOMException("Aborted", "AbortError"))
      signal.addEventListener("abort", abort, { once: true })
    })])
  } finally {
    signal.removeEventListener("abort", abort)
  }
}

/** Side-chat deltas belong to the pending call. Only its terminal reply settles it. */
export function deliverResponse(
  pending: Map<string, PendingWait>,
  resp: RemoteResponse,
  onPush?: (r: RemoteResponse) => void,
) {
  const wait = resp.id ? pending.get(resp.id) : undefined
  if (resp.op === OpTranslationDelta) {
    wait?.onTranslationDelta?.(resp)
    return
  }
  if (resp.op === OpSideChatDelta) {
    wait?.onSideChatDelta?.(resp)
    return
  }
  if (wait) {
    pending.delete(resp.id)
    window.clearTimeout(wait.timer)
    wait.resolve(resp)
    return
  }
  if (!resp.id) onPush?.(resp)
}

function asBytes(data: unknown): Uint8Array {
  if (data instanceof ArrayBuffer) return new Uint8Array(data)
  if (data instanceof Uint8Array) return data
  throw new Error("not binary")
}

export async function bindFromURI(
  uri: string,
  fetcher: typeof fetch = fetch,
): Promise<{ offer: Offer; saved: SavedLink; identity: Identity; redeemed: RedeemResult; version: string }> {
  const offer = parseOffer(uri)
  const identity = loadOrCreateIdentity()
  const version = await softwareVersion()
  const redeemed = await redeemOffer(offer, identity, fetcher, version)
  const saved: SavedLink = {
    hubURL: offer.hubURL,
    ticket: redeemed.ticket,
    hostPub: bytesToB64url(redeemed.hostPub),
    sessionID: bytesToHex(redeemed.sessionID),
    fingerprint: fingerprint(redeemed.hostPub),
    lan: offer.lan.length ? offer.lan : undefined,
  }
  return { offer, saved, identity, redeemed, version }
}

export async function openSaved(
  saved: SavedLink,
  identity = loadOrCreateIdentity(),
  open?: (url: string, protocol: string) => WebSocket,
  opts: Pick<DeviceLinkOpts, "onPathChange" | "lanAdapter"> = {},
): Promise<DeviceLink> {
  const link = new DeviceLink(
    identity,
    b64urlToBytes(saved.hostPub),
    hexToBytes(saved.sessionID),
    {
      version: await softwareVersion(),
      bindingScoped: Boolean(saved.gatewayOwnerID),
      onPathChange: opts.onPathChange,
      lanAdapter: opts.lanAdapter,
    },
  )
  await link.connect(saved.hubURL, saved.ticket, open)
  return link
}
