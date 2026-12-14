import { bytesToHex, randomBytes, utf8 } from "./bytes"
import type { LANAdapter, LANEndpoint, LANStream } from "./lan-stream"
import { decodeResponse, PROTOCOL_V, type RemoteResponse } from "./rpc"

export const LAN_NEGOTIATION_MS = 800
const LAN_RETRY_BUDGET_MS = 1_800
const LAN_RETRY_INITIAL_MS = 2_000
const LAN_RETRY_MAX_MS = 60_000
export const LAN_PROBE_MS = 2_000
export const LAN_AUTHORIZATION_MS = 6_000
const LAN_PULSE_MS = 500
const LAN_SILENCE_MS = 1_000
const LAN_FENCE_MS = 1_000
const LAN_OP = "lan_control"
const SOCKET_ERRORS = new Set(["lan_not_on_link", "lan_connect_timeout", "lan_unavailable", "lan_endpoint_invalid", "lan_tls_unavailable", "lan_disconnected", "lan_write_timeout", "lan_write_overflow"])

export type LANControl = {
  type: string
  nonce?: string
  endpoints?: LANEndpoint[]
  pin?: string
  token?: string
  receipt?: RemoteResponse
}

type Envelope = { v: number; id: string; op: string; lan: LANControl }
type Path = "negotiating" | "probing" | "direct" | "fencing" | "relay" | "closed"
type Deadline = { mono: number; wall: number }

type TransportCallbacks = {
  failure(attempt: string, stage: string, reason: string): void
  idle(): boolean
  relay(data: Uint8Array): void
  directResponse(response: RemoteResponse): void
  receipt(control: LANControl): void
  onFence(): void
  onPath(path: "direct" | "relay", recovered: boolean): void
  onUnavailable(): void
}

function after(ms: number): Deadline {
  return { mono: performance.now() + ms, wall: Date.now() + ms }
}

function remaining(deadline: Deadline): number {
  return Math.min(deadline.mono - performance.now(), deadline.wall - Date.now())
}

function expired(deadline: Deadline | undefined): boolean {
  return !deadline || remaining(deadline) <= 0
}

function nonce(): string {
  return bytesToHex(randomBytes(16))
}

function encodeControl(lan: LANControl, id = `lan-${nonce()}`): Uint8Array {
  return utf8(JSON.stringify({ v: PROTOCOL_V, op: LAN_OP, id, lan } satisfies Envelope))
}

function controlOf(response: RemoteResponse): Envelope | undefined {
  if (response.v !== PROTOCOL_V || response.op !== LAN_OP || typeof response.id !== "string") return
  const envelope = response as unknown as Envelope
  if (envelope.lan && typeof envelope.lan.type === "string") return envelope
}

function isEndpoint(endpoint: unknown): endpoint is LANEndpoint {
  if (!endpoint || typeof endpoint !== "object") return false
  const { host, port } = endpoint as LANEndpoint
  return typeof host === "string" && host.length <= 45 &&
    (/^\d{1,3}(\.\d{1,3}){3}$/.test(host) || host.includes(":") && /^[\da-f:.]+$/i.test(host)) &&
    Number.isInteger(port) && port > 0 && port <= 65535
}

/** Owns one connection's direct admission, authorization and acknowledged relay fence. */
export class LANTransport {
  private phase: Path = "negotiating"
  private wait?: { promise: Promise<void>; resolve(): void }
  private budget = after(LAN_NEGOTIATION_MS)
  private hello = nonce()
  private retryDelay = LAN_RETRY_INITIAL_MS
  private retrying = false
  private connecting = false
  private supported = true
  private streams = new Set<LANStream>()
  private direct?: LANStream
  private attachID = ""
  private fallback = ""
  private interrupted = false
  private helloAuthorization?: Deadline
  private fenceDeadline?: Deadline
  private authorization?: Deadline
  private pulses = new Map<string, Deadline>()
  private probes = new Map<string, Deadline>()
  private responsive?: Deadline
  private phaseTimer = 0
  private probeTimer = 0
  private pulseTimer = 0
  private authExpiry = 0
  private pulseExpiry = 0

  constructor(private adapter: LANAdapter, private callbacks: TransportCallbacks) {}

  start(): Promise<void> | undefined {
    this.phaseTimer = window.setTimeout(() => this.endNegotiation("timeout"), LAN_NEGOTIATION_MS)
    const attempt = this.hello
    void this.adapter.supported().then(supported => {
      if (this.phase !== "negotiating" || attempt !== this.hello) return
      this.supported = supported
      if (supported && !expired(this.budget)) {
        this.helloAuthorization = after(LAN_AUTHORIZATION_MS)
        this.control({ type: "hello", nonce: this.hello })
      } else this.endNegotiation(supported ? "timeout" : "unsupported")
    }, () => { if (attempt === this.hello) this.endNegotiation("bridge_error") })
    return this.whenReady()
  }

  private scheduleRetry(): void {
    if (!this.supported) return
    this.phaseTimer = window.setTimeout(() => {
      if (this.phase !== "relay") return
      if (document.hidden) { this.scheduleRetry(); return }
      this.retryDelay = Math.min(this.retryDelay * 2, LAN_RETRY_MAX_MS)
      this.phase = "probing"
      this.retrying = true
      this.connecting = false
      this.attachID = ""
      this.hello = nonce()
      this.budget = after(LAN_RETRY_BUDGET_MS)
      this.helloAuthorization = after(LAN_AUTHORIZATION_MS)
      this.phaseTimer = window.setTimeout(() => this.endNegotiation("timeout"), LAN_RETRY_BUDGET_MS)
      this.control({ type: "retry", nonce: this.hello })
    }, this.retryDelay)
  }

  whenReady(): Promise<void> | undefined {
    if (this.phase === "direct" && expired(this.authorization)) this.disconnect()
    if (this.phase === "direct" && this.direct && expired(this.responsive)) this.lostDirect(this.direct)
    if (this.phase !== "negotiating" && this.phase !== "fencing") return
    if (!this.wait) {
      let resolve!: () => void
      const promise = new Promise<void>(done => { resolve = done })
      this.wait = { promise, resolve }
    }
    return this.wait.promise
  }

  directStream(): LANStream | undefined {
    return this.phase === "direct" ? this.direct : undefined
  }

  acceptRelayApplication(): boolean {
    return this.phase === "relay" || this.phase === "probing" || this.phase === "negotiating" && (!this.attachID || this.retrying)
  }

  receiveRelay(response: RemoteResponse): boolean {
    if (response.op !== LAN_OP) return false
    const envelope = controlOf(response)
    if (!envelope) return true
    const { lan } = envelope
    switch (lan.type) {
      case "offer":
        if ((this.phase === "negotiating" || this.phase === "probing") && lan.nonce === this.hello && !this.streams.size && !this.attachID) {
          this.openOffer(lan)
        }
        break
      case "unavailable":
        if (lan.nonce === this.hello && !this.attachID) this.endNegotiation("host_unavailable")
        break
      case "proof":
        if (this.phase === "direct") this.receiveProof(lan.nonce, false)
        break
      case "fallback_ready":
        if (this.phase === "fencing" && lan.nonce === this.fallback) {
          if (expired(this.fenceDeadline)) this.disconnect()
          else this.ready("relay", this.interrupted)
        }
        break
      case "receipt_result":
      case "receipt_missing":
        if (this.phase === "relay" || this.phase === "probing") this.callbacks.receipt(lan)
        break
    }
    return true
  }

  relayForSystemUpdate(): Promise<void> | undefined {
    if (this.phase === "direct") this.fallbackToRelay("system_update")
    return this.whenReady()
  }

  readReceipt(requestID: string): void {
    if (this.phase === "relay" || this.phase === "probing") this.control({ type: "receipt", nonce: requestID })
  }

  lostDirect(stream: LANStream, error?: unknown): void {
    const reason = error instanceof Error && SOCKET_ERRORS.has(error.message) ? error.message : "socket_failed"
    if (stream === this.direct) {
      if (this.phase === "direct" && expired(this.authorization)) this.disconnect()
      else if (this.phase === "direct" || this.phase === "negotiating") this.fallbackToRelay(this.phase === "direct" && expired(this.responsive) ? "pulse_timeout" : reason)
    } else if (this.streams.delete(stream)) {
      stream.close()
      if (!this.streams.size) this.endNegotiation(reason)
    }
  }

  close(): void {
    this.phase = "closed"
    this.closeStreams()
    this.clearClocks()
    this.wait?.resolve()
    this.wait = undefined
  }

  private openOffer(offer: LANControl): void {
    if (expired(this.budget) || expired(this.helloAuthorization) || !offer.token || !/^[\w-]{43}$/.test(offer.token) ||
      !offer.pin || !/^[0-9a-f]{64}$/.test(offer.pin) || !Array.isArray(offer.endpoints)) {
      this.endNegotiation("invalid_or_late_offer")
      return
    }
    this.authorization = this.helloAuthorization
    this.connecting = true
    const token = offer.token
    const pin = offer.pin
    for (const endpoint of offer.endpoints.slice(0, 8).filter(isEndpoint)) {
      const stream = this.adapter.open(endpoint, pin, raw => this.receiveDirect(stream, raw), () => this.lostDirect(stream))
      this.streams.add(stream)
      void stream.ready.then(() => this.attach(stream, token)).catch(error => this.lostDirect(stream, error))
    }
    if (!this.streams.size) this.endNegotiation("no_endpoint")
  }

  private async attach(stream: LANStream, token: string): Promise<void> {
    if (!this.streams.has(stream) || this.direct) return
    if (this.phase === "probing") {
      if (!this.callbacks.idle()) { this.endNegotiation("relay_busy"); return }
      this.phase = "negotiating"
    }
    if (this.phase !== "negotiating") return
    if (expired(this.budget)) { this.endNegotiation("timeout"); return }
    this.direct = stream
    for (const other of this.streams) {
      if (other === stream) continue
      this.streams.delete(other)
      other.close()
    }
    this.attachID = `lan-${nonce()}`
    await stream.send(encodeControl({ type: "attach", token }, this.attachID))
  }

  private receiveDirect(stream: LANStream, raw: Uint8Array): void {
    if (stream !== this.direct) return
    let response: RemoteResponse
    try { response = decodeResponse(raw) } catch { this.lostDirect(stream); return }
    const envelope = controlOf(response)
    if (this.phase === "negotiating" && envelope?.lan.type === "ready" && envelope.id === this.attachID) {
      if (expired(this.budget)) { this.endNegotiation("timeout"); return }
      this.ready("direct", this.retrying)
      this.startDirectProbes()
      return
    }
    if (this.phase !== "direct") return
    if (expired(this.authorization)) { this.disconnect(); return }
    if (expired(this.responsive)) { this.lostDirect(stream); return }
    if (envelope?.lan.type === "pulsed") this.receiveProof(envelope.lan.nonce, true)
    else if (response.op !== LAN_OP) this.callbacks.directResponse(response)
  }

  private startDirectProbes(): void {
    if (!this.directStream()) return
    this.probeTimer = window.setInterval(() => this.probe(false), LAN_PROBE_MS)
    this.pulseTimer = window.setInterval(() => this.probe(true), LAN_PULSE_MS)
    this.probe(true)
    this.probe(false)
  }

  private probe(direct: boolean): void {
    if (this.phase !== "direct" || !this.direct) return
    if (expired(this.authorization)) { this.disconnect(); return }
    if (direct && expired(this.responsive)) { this.lostDirect(this.direct); return }
    const waiting = direct ? this.pulses : this.probes
    for (const [id, deadline] of waiting) if (expired(deadline)) waiting.delete(id)
    const id = nonce()
    waiting.set(id, after(direct ? LAN_SILENCE_MS : LAN_AUTHORIZATION_MS))
    if (direct) {
      const stream = this.direct
      void stream.send(encodeControl({ type: "pulse", nonce: id })).catch(error => this.lostDirect(stream, error))
    } else this.control({ type: "probe", nonce: id })
  }

  private receiveProof(id: string | undefined, direct: boolean): void {
    const waiting = direct ? this.pulses : this.probes
    const pending = id ? waiting.get(id) : undefined
    if (!id || !pending || expired(pending)) return
    waiting.delete(id)
    const current = direct ? this.responsive : this.authorization
    if (expired(current)) {
      if (direct && this.direct) this.lostDirect(this.direct)
      else this.disconnect()
      return
    }
    if (remaining(pending) <= remaining(current!)) return
    if (direct) this.responsive = pending
    else this.authorization = pending
    this.armExpiry(direct)
  }

  private armExpiry(direct: boolean): void {
    const deadline = direct ? this.responsive : this.authorization
    if (!deadline) return
    const timer = window.setTimeout(() => {
      if (this.phase !== "direct" || deadline !== (direct ? this.responsive : this.authorization)) return
      if (!expired(deadline)) { this.armExpiry(direct); return }
      if (direct && this.direct) this.lostDirect(this.direct)
      else this.disconnect()
    }, Math.max(0, Math.ceil(remaining(deadline))))
    window.clearTimeout(direct ? this.pulseExpiry : this.authExpiry)
    if (direct) this.pulseExpiry = timer
    else this.authExpiry = timer
  }

  private endNegotiation(reason: string): void {
    if (this.phase !== "negotiating" && this.phase !== "probing") return
    if (this.attachID) this.fallbackToRelay(reason)
    else {
      console.info("Pairlink LAN", this.retrying ? "retry" : "initial", reason)
      const stage = this.connecting ? "connect" : this.retrying ? "retry" : "initial"
      if (reason !== "relay_busy") this.callbacks.failure(this.hello, stage, reason)
      this.ready("relay", false)
    }
  }

  private fallbackToRelay(reason: string): void {
    console.info("Pairlink LAN", this.phase === "direct" ? "direct" : "attach", reason)
    if (reason !== "system_update") this.callbacks.failure(this.hello, this.phase === "direct" ? "direct" : "attach", reason)
    this.interrupted = this.phase === "direct"
    this.phase = "fencing"
    this.fallback = nonce()
    this.closeStreams()
    this.clearClocks()
    this.callbacks.onFence()
    if (this.phase !== "fencing") return
    this.fenceDeadline = after(LAN_FENCE_MS)
    this.phaseTimer = window.setTimeout(() => this.disconnect(), LAN_FENCE_MS)
    this.control({ type: "fallback", nonce: this.fallback })
  }

  private ready(path: "direct" | "relay", recovered: boolean): void {
    this.phase = path
    this.clearClocks()
    if (path === "relay") {
      this.closeStreams()
      this.scheduleRetry()
    } else {
      this.retryDelay = LAN_RETRY_INITIAL_MS
      this.responsive = after(LAN_SILENCE_MS)
      this.armExpiry(true)
      this.armExpiry(false)
    }
    this.callbacks.onPath(path, recovered)
    this.wait?.resolve()
    this.wait = undefined
  }

  private closeStreams(): void {
    this.direct = undefined
    for (const stream of this.streams) stream.close()
    this.streams.clear()
  }

  private clearClocks(): void {
    window.clearTimeout(this.phaseTimer)
    window.clearTimeout(this.authExpiry)
    window.clearTimeout(this.pulseExpiry)
    window.clearInterval(this.probeTimer)
    window.clearInterval(this.pulseTimer)
    this.pulses.clear()
    this.probes.clear()
  }

  private control(control: LANControl): void {
    try { this.callbacks.relay(encodeControl(control)) } catch { this.disconnect("relay_error") }
  }

  private disconnect(reason = this.phase === "fencing" ? "fence_timeout" : "authority_expired"): void {
    if (this.phase === "closed") return
    const stage = this.phase === "fencing" ? "fence" : this.phase === "direct" ? "direct" : this.retrying ? "retry" : "initial"
    this.callbacks.failure(this.hello, stage, reason)
    this.close()
    this.callbacks.onUnavailable()
  }
}
