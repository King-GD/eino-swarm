import {
  PATH_DIRECT,
  PATH_RELAY,
  acceptPunchPing,
  acceptPunchPong,
  blankPathPlane,
  expireDirect,
  preferredSendPeer,
  punchTargets,
  rememberLocalEndpoints,
  rememberPeerEndpoints,
  type PathKind,
  type PathPlane,
} from "./path-plane"
import {
  KEY_SIZE,
  TYPE_DISCO,
  TYPE_OBSERVED,
  TYPE_PATH,
  TYPE_PUNCH_PING,
  TYPE_PUNCH_PONG,
  marshalFrame,
  unmarshalFrame,
  type Frame,
} from "./frame"
import { equalBytes } from "./bytes"
import type { Session } from "./crypto"
import type { UdpSocket } from "./udp-socket"

export const PUNCH_INTERVAL_MS = 400
export const DIRECT_STALE_MS = 2_000
export const PATH_CODE_RELAY = 1
export const PATH_CODE_DIRECT = 2

export type PunchTransport = {
  sendRelay(frame: Frame): void
  sendUdp?(to: string, bytes: Uint8Array): Promise<void> | void
  onPath?(path: PathKind): void
  now?: () => number
}

/** Owns discovery / punch / path preference for one DeviceLink session. */
export class PunchController {
  plane: PathPlane
  private timer = 0
  private readonly hostPub: Uint8Array
  private readonly selfPub: Uint8Array
  private readonly sessionID: Uint8Array
  private sess: Session | null = null
  private udp: UdpSocket | null = null
  private readonly transport: PunchTransport

  constructor(
    hostPub: Uint8Array,
    selfPub: Uint8Array,
    sessionID: Uint8Array,
    transport: PunchTransport,
    lan: string[] = [],
  ) {
    this.hostPub = hostPub
    this.selfPub = selfPub
    this.sessionID = sessionID
    this.transport = transport
    this.plane = rememberPeerEndpoints(blankPathPlane(), lan)
  }

  attachSession(sess: Session) {
    this.sess = sess
  }

  attachUdp(udp: UdpSocket | null) {
    this.udp = udp
    if (udp?.endpoints?.length) {
      this.plane = rememberLocalEndpoints(this.plane, udp.endpoints)
    }
  }

  start() {
    this.stop()
    if (!this.udp || !this.sess) return
    this.sendDisco()
    this.announcePath(this.plane.path)
    const now = this.transport.now ?? Date.now
    this.timer = window.setInterval(() => this.tick(now()), PUNCH_INTERVAL_MS)
  }

  stop() {
    if (this.timer) {
      window.clearInterval(this.timer)
      this.timer = 0
    }
  }

  /** Relay frames that are not application data. */
  handleRelayFrame(fr: Frame): boolean {
    if (!equalBytes(fr.src, this.hostPub) && fr.type !== TYPE_OBSERVED) return false
    if (fr.type === TYPE_DISCO) {
      this.onDisco(fr.payload)
      return true
    }
    if (fr.type === TYPE_OBSERVED) {
      this.onObserved(fr.payload)
      return true
    }
    return false
  }

  handleUdp(from: string, bytes: Uint8Array): Frame | null {
    let fr: Frame
    try {
      fr = unmarshalFrame(bytes)
    } catch {
      return null
    }
    if (!equalBytes(fr.src, this.hostPub)) return null
    if (fr.type === TYPE_PUNCH_PING) {
      const next = acceptPunchPing(this.plane, from)
      if (!next) return null
      this.plane = next
      this.sendPunch(from, TYPE_PUNCH_PONG)
      return null
    }
    if (fr.type === TYPE_PUNCH_PONG) {
      const next = acceptPunchPong(this.plane, from, (this.transport.now ?? Date.now)())
      if (!next) return null
      this.setPlane(next)
      return null
    }
    if (fr.type === TYPE_DISCO) {
      this.onDisco(fr.payload)
      return null
    }
    return fr
  }

  preferredPeer(): string | null {
    return preferredSendPeer(this.plane)
  }

  async sendSealedData(rawFrame: Uint8Array): Promise<"direct" | "relay"> {
    const peer = preferredSendPeer(this.plane)
    if (!peer || !this.udp) return "relay"
    try {
      await this.udp.send(peer, rawFrame)
      return "direct"
    } catch {
      this.setPlane({ ...this.plane, path: PATH_RELAY, peer: null })
      return "relay"
    }
  }

  private tick(nowMs: number) {
    if (!this.udp || !this.sess) return
    const before = this.plane.path
    if (!this.plane.punched) this.sendDisco()
    for (const target of punchTargets(this.plane)) {
      this.sendPunch(target, TYPE_PUNCH_PING)
    }
    this.setPlane(expireDirect(this.plane, nowMs, DIRECT_STALE_MS))
    if (this.plane.path !== before && this.plane.path === PATH_RELAY) {
      this.announcePath(PATH_RELAY)
    }
  }

  private onDisco(payload: Uint8Array) {
    if (!this.sess) return
    let plain: Uint8Array
    try {
      plain = this.sess.open(payload)
    } catch {
      return
    }
    let body: { endpoints?: string[] }
    try {
      body = JSON.parse(new TextDecoder().decode(plain)) as { endpoints?: string[] }
    } catch {
      return
    }
    const endpoints = Array.isArray(body.endpoints) ? body.endpoints : []
    this.plane = rememberPeerEndpoints(this.plane, endpoints)
    for (const target of punchTargets(this.plane)) {
      this.sendPunch(target, TYPE_PUNCH_PING)
    }
  }

  private onObserved(payload: Uint8Array) {
    try {
      const body = JSON.parse(new TextDecoder().decode(payload)) as { addr?: string; via?: string }
      if (body.via === "udp" && typeof body.addr === "string" && body.addr.trim()) {
        this.plane = rememberLocalEndpoints(this.plane, [body.addr])
      }
    } catch {
      // ignore
    }
  }

  private sendDisco() {
    if (!this.sess || this.plane.local.length === 0) return
    let sealed: Uint8Array
    try {
      sealed = this.sess.seal(
        new TextEncoder().encode(JSON.stringify({ endpoints: this.plane.local, call_me: true })),
      )
    } catch {
      return
    }
    this.transport.sendRelay(this.frame(TYPE_DISCO, sealed))
  }

  private sendPunch(to: string, type: number) {
    if (!this.udp) return
    const raw = marshalFrame(this.frame(type, new Uint8Array(0)))
    void this.udp.send(to, raw).catch(() => undefined)
  }

  private announcePath(path: PathKind) {
    const code = path === PATH_DIRECT ? PATH_CODE_DIRECT : PATH_CODE_RELAY
    this.transport.sendRelay(this.frame(TYPE_PATH, new Uint8Array([code])))
  }

  private setPlane(next: PathPlane) {
    const changed = next.path !== this.plane.path
    this.plane = next
    if (changed) {
      this.announcePath(next.path)
      this.transport.onPath?.(next.path)
    }
  }

  private frame(type: number, payload: Uint8Array): Frame {
    return {
      type,
      dst: this.hostPub,
      src: this.selfPub,
      sessionID: this.sessionID,
      payload,
    }
  }
}

export function zeroKey(): Uint8Array {
  return new Uint8Array(KEY_SIZE)
}
