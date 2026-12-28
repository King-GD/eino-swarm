import { readPCUnread } from "./pc-unread"
import { describe, expect, it, vi } from "vitest"

import {
  bindError,
  deliverResponse,
  DeviceLink,
  faultFromClose,
  hubError,
  linkError,
  redeemOffer,
  TICKET_PROTO,
  type PendingWait,
} from "./client"
import { readWorkspaceFile } from "./remote-files"
import type { RemoteResponse } from "./rpc"
import { generateIdentity, respond } from "./crypto"
import { bytesToB64url, bytesToHex, utf8 } from "./bytes"
import { marshalFrame, TYPE_DATA, TYPE_HANDSHAKE, TYPE_LABEL, TYPE_PUNCH_PING, unmarshalFrame } from "./frame"
import { hubDeviceFields } from "./device"
import { OpAnswer, OpClients, OpFileChunk, OpFollowupDrop, OpFollowupSelection, OpHello, OpHostUpdateCheck, OpList, OpPlanningInput, OpRefreshCatalog, OpSearchThreads, OpSend, OpSideChat, OpSideChatDelta, PROTOCOL_V } from "./rpc"
import type { LANAdapter } from "./lan-stream"
import type { LANControl } from "./lan-transport"

describe("redeemOffer", () => {
  it("posts the device public key and reads ticket fields", async () => {
    const device = generateIdentity()
    const hostPub = generateIdentity().pub
    const sid = new Uint8Array(16).fill(7)
    const fetcher = vi.fn(async (_input: RequestInfo | URL, _init?: RequestInit) => {
      return new Response(
        JSON.stringify({
          ticket: "abc123",
          host_pub: bytesToB64url(hostPub),
          session_id: bytesToHex(sid),
        }),
        { status: 200, headers: { "Content-Type": "application/json" } },
      )
    })
    const got = await redeemOffer(
      {
        hubURL: "http://127.0.0.1:7780",
        code: "ScanCode01",
        hostPub,
        lan: [],
      },
      device,
      fetcher as unknown as typeof fetch,
    )
    expect(got.ticket).toBe("abc123")
    expect(got.hostPub).toEqual(hostPub)
    expect(fetcher).toHaveBeenCalledOnce()
    expect(JSON.stringify(fetcher.mock.calls)).toContain("pairings/redeem")
    const posted = JSON.parse(String(fetcher.mock.calls[0]?.[1]?.body)) as {
      name?: string
      model?: string
      version?: string
    }
    expect(posted.name).toBeTruthy()
    expect(posted.name).not.toBe("127.0.0.1")
    expect(posted.model ?? "").toBe("")
    expect(posted.version).toBe("")
    expect(TICKET_PROTO).toBe("pairlink.ticket.")
  })

  it("unwraps a hub JSON error so the scan screen is not a raw blob", async () => {
    const device = generateIdentity()
    const fetcher = vi.fn(async () => {
      return new Response(JSON.stringify({ error: "host offline" }), { status: 409 })
    })
    await expect(
      redeemOffer(
        {
          hubURL: "http://127.0.0.1:7780",
          code: "ScanCode01",
          hostPub: generateIdentity().pub,
          lan: [],
        },
        device,
        fetcher as unknown as typeof fetch,
      ),
    ).rejects.toThrow("host offline")
  })
})

describe("hubError", () => {
  it("prefers JSON error, then raw text, then the status", () => {
    expect(hubError(409, '{"error":"host offline"}').message).toBe("host offline")
    expect(hubError(500, "not-json").message).toBe("not-json")
    expect(hubError(502, "{").message).toBe("{")
    expect(hubError(503, "   ").message).toBe("503")
  })
})

describe("bindError", () => {
  it("splits a dead socket from a server refusal", async () => {
    const { setLocale, t } = await import("./i18n")
    setLocale("en")
    const down = t("err.net.down", { reason: "ws error" })
    const timed = t("err.net.timeout", { reason: "rpc timeout" })
    const closed = t("err.net.closed", { reason: "offline" })
    const remote = t("err.remote", { detail: "quota" })
    expect(bindError(new Error("host offline"))).toBe(t("scan.hostOffline"))
    expect(linkError(new Error("host offline"), true)).toBe("This PC is offline. Wait for the desktop to reconnect, then refresh and try again.")
    expect(bindError("ws timeout")).toBe(t("err.net.down", { reason: "ws timeout" }))
    expect(linkError(new Error("ws error"))).toBe(down)
    expect(linkError(new Error("offline"))).toBe(closed)
    expect(linkError(new Error("rpc timeout"))).toBe(timed)
    expect(linkError(new Error("handshake timeout"))).toBe(
      t("err.net.timeout", { reason: "handshake timeout" }),
    )
    expect(linkError(new Error("quota"))).toBe(remote)
    expect(linkError(new TypeError("Failed to fetch"))).toBe(
      t("err.net.down", { reason: "fetch failed" }),
    )
    expect(down).not.toBe(remote)
    expect(down).not.toBe(timed)
    expect(down).not.toBe(closed)
    expect(remote).not.toContain("ws error")
    expect(hubError(500, '{"error":"quota"}').message).toBe("quota")
    expect(linkError(hubError(500, '{"error":"quota"}'))).toBe(remote)
    expect(linkError(hubError(409, '{"error":"host offline"}'))).toBe(t("scan.hostOffline"))
    expect(linkError(faultFromClose({ code: 1006 }))).toBe(
      t("err.net.down", { reason: "ws close 1006" }),
    )
    expect(linkError(faultFromClose({ code: 1000 }))).toBe(closed)
    expect(linkError(faultFromClose({ code: 1011, reason: "quota" }))).toBe(remote)
    expect(linkError(faultFromClose({ code: 1011 }))).toBe(
      t("err.remote", { detail: "ws close 1011" }),
    )
    expect(linkError(faultFromClose({ code: 1011 }))).not.toBe(
      t("err.net.down", { reason: "ws close 1011" }),
    )
  })
})

describe("deliverResponse", () => {
  it("keeps a translation pending until the terminal reply and ignores late frames", () => {
    const pending = new Map<string, PendingWait>()
    const resolve = vi.fn()
    const onTranslationDelta = vi.fn()
    const push = vi.fn()
    pending.set("tr", { resolve, reject: vi.fn(), timer: 0, onTranslationDelta })
    const frame = { v: 1, id: "tr", ok: true, op: "translation_delta", translation_delta: { text: "译文" } }
    deliverResponse(pending, frame, push)
    expect(resolve).not.toHaveBeenCalled()
    const done = { v: 1, id: "tr", ok: true, translation: "译文" }
    deliverResponse(pending, done, push)
    deliverResponse(pending, frame, push)
    deliverResponse(pending, { ...frame, id: "" }, push)
    expect(onTranslationDelta).toHaveBeenCalledExactlyOnceWith(frame)
    expect(resolve).toHaveBeenCalledExactlyOnceWith(done)
    expect(push).not.toHaveBeenCalled()
  })

  it("keeps a side chat waiter alive through deltas and drops late deltas before the task watch", () => {
    const pending = new Map<string, PendingWait>()
    const resolve = vi.fn()
    const onSideChatDelta = vi.fn()
    const onPush = vi.fn()
    pending.set("side", { resolve, reject: vi.fn(), timer: 0, onSideChatDelta })
    const delta = { v: 1, id: "side", ok: true, op: OpSideChatDelta, side_chat_delta: "fragment" }
    deliverResponse(pending, delta, onPush)
    expect(onSideChatDelta).toHaveBeenCalledExactlyOnceWith(delta)
    expect(pending.has("side")).toBe(true)
    expect(resolve).not.toHaveBeenCalled()
    const final = { ...delta, op: OpSideChat, side_chat_answer: "complete" }
    deliverResponse(pending, final, onPush)
    expect(resolve).toHaveBeenCalledExactlyOnceWith(final)
    deliverResponse(pending, delta, onPush)
    deliverResponse(pending, { ...delta, id: "" }, onPush)
    expect(onSideChatDelta).toHaveBeenCalledTimes(1)
    expect(onPush).not.toHaveBeenCalled()
  })

  it("routes a matching id to the waiter and only id-less frames to onPush", () => {
    const pending = new Map<string, PendingWait>()
    const waiter = vi.fn()
    const push = vi.fn()
    pending.set("m1", { resolve: waiter, reject: vi.fn(), timer: 0 })
    const rpc: RemoteResponse = { v: 1, id: "m1", ok: true }
    deliverResponse(pending, rpc, push)
    expect(waiter).toHaveBeenCalledWith(rpc)
    expect(push).not.toHaveBeenCalled()
    const event: RemoteResponse = {
      v: 1,
      id: "",
      ok: true,
      op: "event",
      thread_id: "t",
    }
    deliverResponse(pending, event, push)
    expect(push).toHaveBeenCalledWith(event)
  })
})

class FakeSocket {
  binaryType = "arraybuffer"
  readyState = 0
  sent: Uint8Array[] = []
  onopen: ((ev: Event) => void) | null = null
  onclose: ((ev: Event) => void) | null = null
  onerror: ((ev: Event) => void) | null = null
  onmessage: ((ev: MessageEvent) => void) | null = null

  send(data: BufferSource) {
    if (this.readyState !== 1) throw new Error("closed")
    const view =
      data instanceof ArrayBuffer
        ? new Uint8Array(data)
        : new Uint8Array(data.buffer, data.byteOffset, data.byteLength)
    this.sent.push(view.slice())
  }

  close() {
    if (this.readyState === 3) return
    this.readyState = 3
    this.onclose?.({ type: "close" } as Event)
  }

  open() {
    this.readyState = 1
    this.onopen?.({ type: "open" } as Event)
  }

  deliver(bytes: Uint8Array) {
    const copy = bytes.slice()
    this.onmessage?.({ data: copy.buffer } as MessageEvent)
  }
}

async function waitUntil(ok: () => boolean) {
  for (let i = 0; i < 40; i++) {
    if (ok()) return
    await Promise.resolve()
  }
  throw new Error("timed out")
}

async function startingPair(opts?: { keepAliveMs?: number; rpcTimeoutMs?: number; version?: string; lanAdapter?: LANAdapter }) {
  const device = generateIdentity()
  const host = generateIdentity()
  const sid = new Uint8Array(16).fill(3)
  const sock = new FakeSocket()
  const link = new DeviceLink(device, host.pub, sid, {
    keepAliveMs: opts?.keepAliveMs ?? 0,
    rpcTimeoutMs: opts?.rpcTimeoutMs,
    version: opts?.version,
    lanAdapter: opts?.lanAdapter,
  })
  const connected = link.connect("http://127.0.0.1:9", "tick", () => sock as unknown as WebSocket)
  sock.open()
  await waitUntil(() => sock.sent.length >= 2)
  const label = unmarshalFrame(sock.sent[0])
  expect(label.type).toBe(TYPE_LABEL)
  const announced = JSON.parse(new TextDecoder().decode(label.payload)) as {
    name?: string
    model?: string
    version?: string
  }
  expect(announced).toEqual(hubDeviceFields(opts?.version ?? ""))
  const fr = unmarshalFrame(sock.sent[1])
  expect(fr.type).toBe(TYPE_HANDSHAKE)
  const { msg, sess } = respond(host, device.pub, fr.payload)
  sock.deliver(
    marshalFrame({
      type: TYPE_HANDSHAKE,
      dst: device.pub,
      src: host.pub,
      sessionID: sid,
      payload: msg,
    }),
  )
  return { connected, link, sock, device, host, hostSess: sess, sid }
}

async function livePair(opts?: Parameters<typeof startingPair>[0]) {
  const pair = await startingPair(opts)
  await pair.connected
  return pair
}

describe("DeviceLink drop", () => {
  it("keepalives with a punch-ping data frame", async () => {
    const { sock } = await livePair({ keepAliveMs: 40 })
    const before = sock.sent.length
    await new Promise((r) => setTimeout(r, 55))
    expect(sock.sent.length).toBeGreaterThan(before)
    expect(unmarshalFrame(sock.sent[sock.sent.length - 1]).type).toBe(TYPE_PUNCH_PING)
  })

  it("rejects in-flight rpc and tells the UI when the socket closes", async () => {
    const { link, sock } = await livePair()
    const onDisconnect = vi.fn()
    link.onDisconnect = onDisconnect
    const pending = link.rpc({ op: OpList })
    sock.close()
    await expect(pending).rejects.toThrow("ws close 1006")
    expect(onDisconnect).toHaveBeenCalledOnce()
    expect(linkError(onDisconnect.mock.calls[0][0])).toBe(
      (await import("./i18n")).t("err.net.down", { reason: "ws close 1006" }),
    )
    expect(link.alive()).toBe(false)
    await expect(link.rpc({ op: OpList })).rejects.toThrow("offline")
  })

  it("treats a close reason as the server speaking, not a dead socket", async () => {
    const { setLocale, t } = await import("./i18n")
    setLocale("en")
    const { link, sock } = await livePair()
    const onDisconnect = vi.fn()
    link.onDisconnect = onDisconnect
    const pending = link.rpc({ op: OpList })
    sock.onclose?.({ code: 1011, reason: "quota" } as CloseEvent)
    await expect(pending).rejects.toThrow("quota")
    expect(linkError(onDisconnect.mock.calls[0][0])).toBe(t("err.remote", { detail: "quota" }))
    expect(linkError(onDisconnect.mock.calls[0][0])).not.toBe(
      t("err.net.down", { reason: "quota" }),
    )
  })

  it("does not call onDisconnect when the user unlinks", async () => {
    const { link } = await livePair()
    const onDisconnect = vi.fn()
    link.onDisconnect = onDisconnect
    link.close()
    expect(onDisconnect).not.toHaveBeenCalled()
    expect(link.alive()).toBe(false)
  })

  it("announces a model line over hello and ignores a down socket", async () => {
    const { link, sock, host, hostSess, sid } = await livePair()
    const pending = link.announceDevice("Phone 1.0 Device")
    await waitUntil(() => sock.sent.some((b) => unmarshalFrame(b).type === TYPE_DATA))
    const fr = unmarshalFrame(sock.sent[sock.sent.length - 1])
    const req = JSON.parse(new TextDecoder().decode(hostSess.open(fr.payload))) as {
      op: string
      text: string
      id: string
    }
    expect(req.op).toBe(OpHello)
    expect(req.text).toBe("Phone 1.0 Device")
    sock.deliver(
      marshalFrame({
        type: TYPE_DATA,
        dst: fr.src,
        src: host.pub,
        sessionID: sid,
        payload: hostSess.seal(
          new TextEncoder().encode(JSON.stringify({ v: PROTOCOL_V, id: req.id, ok: true })),
        ),
      }),
    )
    const resp = await pending
    expect(resp?.ok).toBe(true)
    link.close()
    await expect(link.announceDevice("Phone 1.0 Device")).resolves.toBeUndefined()
  })

  it("extends a file read through validated progress and accepts the original reply after a silent interval", async () => {
    const { link, sock, device, host, hostSess, sid } = await livePair({ rpcTimeoutMs: 15 })
    vi.useFakeTimers()
    const controller = new AbortController()
    const onProgress = vi.fn()
    const onSlow = vi.fn()
    const onDisconnect = vi.fn()
    link.onDisconnect = onDisconnect
    const file = readWorkspaceFile(link, "thread", "photo.png", { signal: controller.signal, onProgress, onSlow })
    const outcome = file.catch((err: unknown) => err)
    const reply = async (offset: number) => {
      const frame = unmarshalFrame(sock.sent.at(-1)!)
      const request = JSON.parse(new TextDecoder().decode(hostSess.open(frame.payload)))
      expect(request).toMatchObject({ op: "file_chunk", file_path: "photo.png", before: offset })
      const result = { v: PROTOCOL_V, id: request.id, ok: true, file_chunk: {
        path: "photo.png", name: "photo.png", offset, next_offset: offset + 1, size: 3,
        data: btoa("abc"[offset]), mime: "image/png", more: offset < 2,
      } }
      sock.deliver(marshalFrame({ type: TYPE_DATA, dst: device.pub, src: host.pub, sessionID: sid,
        payload: hostSess.seal(new TextEncoder().encode(JSON.stringify(result))),
      }))
      await vi.advanceTimersByTimeAsync(0)
    }

    try {
      await vi.advanceTimersByTimeAsync(10)
      await reply(0)
      await vi.advanceTimersByTimeAsync(10)
      await reply(1)
      expect(onProgress.mock.calls).toEqual([[1, 3], [2, 3]])
      expect(onSlow).not.toHaveBeenCalled()
      const sent = sock.sent.length
      await vi.advanceTimersByTimeAsync(30)
      expect(onSlow).toHaveBeenCalledOnce()
      expect(onDisconnect).not.toHaveBeenCalled()
      expect(sock.sent).toHaveLength(sent)
      expect(link.alive()).toBe(true)

      await reply(2)
      expect(await outcome).toEqual({ bytes: new Uint8Array([97, 98, 99]), mime: "image/png" })
      expect(onProgress).toHaveBeenLastCalledWith(3, 3)
    } finally {
      controller.abort()
      link.close()
      vi.useRealTimers()
    }
  })

  it("cancels a pending file reply without affecting the socket or delivering a late push", async () => {
    const { link, sock, device, host, hostSess, sid } = await livePair()
    const controller = new AbortController()
    const onProgress = vi.fn()
    const onSlow = vi.fn()
    const push = vi.fn()
    link.onPush = push
    const sentBeforeRead = sock.sent.length
    const file = readWorkspaceFile(link, "thread", "photo.png", { signal: controller.signal, onProgress, onSlow })
    const sentRequest = () => sock.sent.slice(sentBeforeRead).map(unmarshalFrame).find((frame) => frame.type === TYPE_DATA)
    const settled = expect(file).rejects.toMatchObject({ name: "AbortError" })
    try {
      // The path selector resolves asynchronously before relaying the file RPC.
      await waitUntil(() => sentRequest() !== undefined)
      const frame = sentRequest()!
      const request = JSON.parse(new TextDecoder().decode(hostSess.open(frame.payload)))
      expect(request).toMatchObject({ op: "file_chunk", file_path: "photo.png", id: expect.any(String) })
      const { id } = request
      controller.abort()
      await settled
      sock.deliver(marshalFrame({ type: TYPE_DATA, dst: device.pub, src: host.pub, sessionID: sid,
        payload: hostSess.seal(new TextEncoder().encode(JSON.stringify({ v: PROTOCOL_V, id, ok: true }))),
      }))
      expect(push).not.toHaveBeenCalled()
      expect(onProgress).not.toHaveBeenCalled()
      expect(onSlow).not.toHaveBeenCalled()
      expect(link.alive()).toBe(true)
    } finally {
      controller.abort()
      link.close()
      await settled
    }
  })

  it("treats a silent rpc timeout as a dropped socket", async () => {
    const { link } = await livePair({ rpcTimeoutMs: 40 })
    const onDisconnect = vi.fn()
    link.onDisconnect = onDisconnect
    await expect(link.rpc({ op: OpList })).rejects.toThrow("rpc timeout")
    expect(onDisconnect).toHaveBeenCalledOnce()
    expect(link.alive()).toBe(false)
  })

  it("allows explicit refresh extra transport time without changing or dropping the session", async () => {
    const { link } = await livePair({ rpcTimeoutMs: 40 })
    vi.useFakeTimers()
    try {
      const disconnected = vi.fn()
      link.onDisconnect = disconnected
      const settled = vi.fn()
      const pending = link.rpc({ op: OpRefreshCatalog }, { dropOnTimeout: false, timeoutMs: 120 })
      void pending.then(settled, settled)

      await vi.advanceTimersByTimeAsync(119)
      expect(settled).not.toHaveBeenCalled()
      expect(link.alive()).toBe(true)

      const rejected = expect(pending).rejects.toThrow("rpc timeout")
      await vi.advanceTimersByTimeAsync(1)
      await rejected
      expect(disconnected).not.toHaveBeenCalled()
      expect(link.alive()).toBe(true)
    } finally {
      link.close()
      vi.useRealTimers()
    }
  })

  it("keeps the socket when a side rpc times out", async () => {
    const { link } = await livePair({ rpcTimeoutMs: 40 })
    const onDisconnect = vi.fn()
    link.onDisconnect = onDisconnect
    await expect(link.rpc({ op: OpClients }, { dropOnTimeout: false })).rejects.toThrow("rpc timeout")
    expect(onDisconnect).not.toHaveBeenCalled()
    expect(link.alive()).toBe(true)
    link.close()
  })
})

function fakeLAN() {
  const sent: Array<{ op: string; id: string; lan?: LANControl }> = []
  const close = vi.fn()
  let incoming!: (frame: Uint8Array) => void
  let disconnected!: () => void
  const adapter: LANAdapter = {
    supported: async () => true,
    open: vi.fn((_endpoint, _pin, onFrame, onClose) => {
      incoming = onFrame
      disconnected = onClose
      return {
        ready: Promise.resolve(),
        async send(raw: Uint8Array) { sent.push(JSON.parse(new TextDecoder().decode(raw))) },
        close,
      }
    }),
  }
  return { adapter, sent, close, deliver: (data: unknown) => incoming(utf8(JSON.stringify(data))), drop: () => disconnected() }
}

function control(lan: LANControl, id = "lan-host") {
  return { v: PROTOCOL_V, id, op: "lan_control", lan }
}

async function startLANPair() {
  const native = fakeLAN()
  const pair = await startingPair({ lanAdapter: native.adapter })
  let cursor = 2
  const relay = () => pair.sock.sent.slice(cursor).map(unmarshalFrame).filter(frame => frame.type === TYPE_DATA)
  const readRelay = () => {
    const messages = relay().map(frame => JSON.parse(new TextDecoder().decode(pair.hostSess.open(frame.payload))) as {
      op: string; id: string; lan?: LANControl
    })
    cursor = pair.sock.sent.length
    return messages
  }
  const replyRelay = (data: unknown) => pair.sock.deliver(marshalFrame({
    type: TYPE_DATA, dst: pair.device.pub, src: pair.host.pub, sessionID: pair.sid,
    payload: pair.hostSess.seal(utf8(JSON.stringify(data))),
  }))
  await waitUntil(() => relay().length === 1)
  const [hello] = readRelay()
  expect(hello.lan).toMatchObject({ type: "hello", nonce: expect.stringMatching(/^[0-9a-f]{32}$/) })
  replyRelay(control({ type: "offer", nonce: hello.lan!.nonce, endpoints: [{ host: "192.168.100.4", port: 4000 }],
    pin: "a".repeat(64), token: "b".repeat(43) }, hello.id))
  await waitUntil(() => native.sent.length === 1)
  const [attach] = native.sent
  expect(attach.lan).toMatchObject({ type: "attach", token: "b".repeat(43) })
  return { ...pair, native, readRelay, replyRelay, attach, helloNonce: hello.lan!.nonce }
}

async function admitLAN() {
  const pair = await startLANPair()
  pair.native.deliver(control({ type: "ready" }, pair.attach.id))
  await pair.connected
  expect(pair.link.path).toBe("direct")
  expect(pair.readRelay()[0]?.lan?.type).toBe("probe")
  return pair
}

describe("reliable LAN route", () => {
  it("sends the same read-only badge query over direct and the acknowledged relay", async () => {
    const pair = await admitLAN()
    const query = { op: "more", group: "attention", count_only: true }
    const signal = new AbortController().signal
    try {
      const direct = readPCUnread(pair.link, signal)
      const sent = pair.native.sent.at(-1)!
      expect(sent).toMatchObject(query)
      pair.native.deliver({ v: 1, id: sent.id, ok: true, attention_count: 7 })
      await expect(direct).resolves.toBe(7)
      const retry = readPCUnread(pair.link, signal)
      const id = pair.native.sent.at(-1)!.id
      pair.native.drop()
      const [fence] = pair.readRelay()
      pair.replyRelay(control({ type: "fallback_ready", nonce: fence.lan?.nonce }, fence.id))
      expect(pair.readRelay()).toMatchObject([{ ...query, id }])
      pair.replyRelay({ v: 1, id, ok: true, attention_count: 0 })
      await expect(retry).resolves.toBe(0)
      expect(pair.link.path).toBe("relay")
    } finally { pair.link.close() }
  })

  it("reports failed LAN attachment to the owning hub without waiting for telemetry", async () => {
    const post = vi.fn(async (_url: string, _init: RequestInit) => { throw Error("unreachable") })
    vi.stubGlobal("fetch", post)
    const pair = await startLANPair()
    try {
      pair.native.drop()
      const [fence] = pair.readRelay()
      pair.replyRelay(control({ type: "fallback_ready", nonce: fence.lan?.nonce }, fence.id))
      await pair.connected
      expect(pair.link.path).toBe("relay")
      expect(post).toHaveBeenCalledOnce()
      const [url, init] = post.mock.calls[0]
      expect(url).toBe("http://127.0.0.1:9/pairlink/v1/lan-failure")
      expect(init.redirect).toBe("error")
      expect(new Headers(init.headers).get("Authorization")).toBe("Bearer tick")
      expect(JSON.parse(String(init.body))).toEqual({side:"phone", session:bytesToHex(pair.sid), attempt:pair.helloNonce, reason:"socket_failed", stage:"attach"})
    } finally { pair.link.close(); vi.unstubAllGlobals() }
  })
  it("checks updates only over acknowledged relay even if direct wins while waiting", async () => {
    const pair = await startLANPair()
    try {
      const check = pair.link.rpc({ op: OpHostUpdateCheck })
      pair.native.deliver(control({ type: "ready" }, pair.attach.id))
      await pair.connected
      await waitUntil(() => pair.link.path === "reconnecting")
      const fence = pair.readRelay().find(frame => frame.lan?.type === "fallback")!
      pair.replyRelay(control({ type: "fallback_ready", nonce: fence.lan?.nonce }, fence.id))
      await waitUntil(() => pair.readRelay().some(frame => {
        if (frame.op !== OpHostUpdateCheck) return false
        pair.replyRelay({ v: 1, id: frame.id, ok: true })
        return true
      }))
      await expect(check).resolves.toMatchObject({ ok: true })
      expect(pair.native.sent.some(frame => frame.op === OpHostUpdateCheck)).toBe(false)
    } finally { pair.link.close() }
  })

  it("serves requests when an older host ignores retries and cancels the next probe on close", async () => {
    vi.useFakeTimers({ toFake: ["performance", "Date", "setTimeout", "clearTimeout", "setInterval", "clearInterval"] })
    const pair = await admitLAN()
    try {
      pair.native.drop()
      const [fence] = pair.readRelay()
      pair.replyRelay(control({ type: "fallback_ready", nonce: fence.lan?.nonce }, fence.id))
      await vi.advanceTimersByTimeAsync(3_800)
      expect(pair.readRelay().map(frame => frame.lan?.type)).toEqual(["retry"])
      const list = pair.link.rpc({ op: OpList })
      const [request] = pair.readRelay()
      pair.replyRelay({ v: 1, id: request.id, ok: true })
      await expect(list).resolves.toMatchObject({ ok: true })
      expect(pair.link.path).toBe("relay")
      pair.link.close()
      await vi.advanceTimersByTimeAsync(60_000)
      expect(pair.readRelay()).toEqual([])
    } finally { pair.link.close(); vi.useRealTimers() }
  })

  it("keeps relay writes alive while probing and upgrades the same session only when idle", async () => {
    vi.useFakeTimers({ toFake: ["performance", "Date", "setTimeout", "clearTimeout", "setInterval", "clearInterval"] })
    const pair = await admitLAN()
    try {
      pair.native.drop()
      const [fence] = pair.readRelay()
      pair.replyRelay(control({ type: "fallback_ready", nonce: fence.lan?.nonce }, fence.id))
      await vi.advanceTimersByTimeAsync(2_000)
      const [retry] = pair.readRelay()
      expect(retry?.lan?.type).toBe("retry")
      const write = pair.link.rpc({ op: OpSend, text: "once" })
      const [sent] = pair.readRelay()
      expect(sent.op).toBe(OpSend)
      const offer = { type: "offer", nonce: retry.lan!.nonce, endpoints: [{ host: "192.168.100.4", port: 4000 }],
        pin: "a".repeat(64), token: "b".repeat(43) }
      pair.replyRelay(control(offer, retry.id))
      await vi.advanceTimersByTimeAsync(10)
      expect(pair.native.sent.filter(frame => frame.lan?.type === "attach")).toHaveLength(1)
      pair.replyRelay({ v: 1, id: sent.id, ok: true })
      await expect(write).resolves.toMatchObject({ ok: true })
      await vi.advanceTimersByTimeAsync(4_000)
      const [next] = pair.readRelay()
      expect(next.lan?.nonce).not.toBe(retry.lan?.nonce)
      pair.replyRelay(control(offer, retry.id))
      expect(pair.native.adapter.open).toHaveBeenCalledTimes(2)
      pair.replyRelay(control({ ...offer, nonce: next.lan!.nonce }, next.id))
      await vi.advanceTimersByTimeAsync(1)
      const attach = pair.native.sent.at(-1)!
      expect(attach.lan?.type).toBe("attach")
      let refresh: Promise<RemoteResponse> | undefined
      pair.link.onPathChange = path => {
        if (path === "direct") refresh = pair.link.rpc({ op: OpList })
      }
      pair.native.deliver(control({ type: "ready" }, attach.id))
      expect(pair.link.path).toBe("direct")
      const directList = pair.native.sent.find(frame => frame.op === OpList)!
      pair.native.deliver({ v: 1, id: directList.id, ok: true })
      await expect(refresh).resolves.toMatchObject({ ok: true })
      expect(pair.readRelay().map(frame => frame.lan?.type)).toEqual(["probe"])
    } finally { pair.link.close(); vi.useRealTimers() }
  })

  it.each([OpAnswer, OpPlanningInput, OpFollowupSelection])("uses only the admitted stream and checks exact %s receipts before resuming writes", async (op) => {
    const pair = await admitLAN()
    const paths = vi.fn()
    const pushed = vi.fn()
    const restored = vi.fn()
    const unconfirmedNotice = vi.fn()
    pair.link.onPathChange = paths
    pair.link.onPush = pushed
    pair.link.onRouteRecovered = restored
    pair.link.onWriteUnconfirmed = unconfirmedNotice
    try {
      const first = pair.link.rpc({ op: OpList })
      const firstRequest = pair.native.sent.at(-1)!
      expect(firstRequest.op).toBe(OpList)
      const large = "a".repeat(60_000)
      pair.replyRelay({ v: 1, id: firstRequest.id, ok: false })
      pair.native.deliver({ v: 1, id: firstRequest.id, ok: true, error: large })
      await expect(first).resolves.toMatchObject({ ok: true, error: large })
      expect(pair.readRelay()).toEqual([])

      const read = pair.link.rpc({ op: OpList })
      const requestRead = pair.native.sent.at(-1)!
      const search = pair.link.rpc({ op: OpSearchThreads, query: "archival review" }, { dropOnTimeout: false })
      const requestSearch = pair.native.sent.at(-1)!
      const write = pair.link.rpc({ op: OpSend, thread_id: "t", text: "send once" })
      const requestWrite = pair.native.sent.at(-1)!
      const unconfirmed = pair.link.rpc(op === OpFollowupSelection
        ? { op, thread_id: "t", followup_id: "row", selection: { action: OpFollowupDrop, seq: 2 } }
        : { op, planning_action: op === OpPlanningInput ? OpAnswer : undefined, thread_id: "t", call_id: "c", text: "answer once" })
      const requestAnswer = pair.native.sent.at(-1)!
      const noAnswerProof = expect(unconfirmed).rejects.toMatchObject({ message: "rpc outcome unknown" })
      pair.native.drop()
      expect(pair.link.path).toBe("reconnecting")
      expect(pair.native.close).toHaveBeenCalledOnce()
      const [fence] = pair.readRelay()
      expect(fence.lan?.type).toBe("fallback")
      pair.replyRelay(control({ type: "fallback_ready", nonce: "wrong" }, fence.id))
      expect(pair.readRelay()).toEqual([])
      expect(restored).not.toHaveBeenCalled()

      pair.replyRelay(control({ type: "fallback_ready", nonce: fence.lan?.nonce }, fence.id))
      const recovered = pair.readRelay()
      expect(recovered).toMatchObject([
        { op: OpList, id: requestRead.id },
        { op: OpSearchThreads, id: requestSearch.id, query: "archival review" },
        { op: "lan_control", lan: { type: "receipt", nonce: requestWrite.id } },
        { op: "lan_control", lan: { type: "receipt", nonce: requestAnswer.id } },
      ])
      expect(paths.mock.calls).toEqual([["reconnecting"], ["relay"]])
      expect(restored).toHaveBeenCalledOnce()
      pair.native.deliver({ v: 1, id: requestRead.id, ok: false })
      pair.replyRelay({ v: 1, id: requestRead.id, ok: true, path: "direct" })
      pair.replyRelay({ v: 1, id: requestSearch.id, ok: true, search_hits: [] })
      pair.replyRelay(control({ type: "receipt_result", nonce: requestWrite.id,
        receipt: { v: 1, id: requestWrite.id, ok: true } }))
      pair.replyRelay(control({ type: "receipt_missing", nonce: requestAnswer.id }))
      await expect(read).resolves.toMatchObject({ ok: true })
      await expect(search).resolves.toMatchObject({ ok: true, search_hits: [] })
      await expect(write).resolves.toMatchObject({ ok: true })
      await noAnswerProof
      expect(unconfirmedNotice).toHaveBeenCalledExactlyOnceWith(expect.objectContaining({ op, id: requestAnswer.id }))
      expect(pair.link.path).toBe("relay")
      expect(pair.native.sent.filter(x => x.op === OpSend || x.op === op)).toHaveLength(2)
      expect(pushed).not.toHaveBeenCalled()
    } finally { pair.link.close() }
  })

  it("continues a file at the last verified offset across an acknowledged fallback", async () => {
    const pair = await admitLAN()
    const abort = new AbortController()
    const progress = vi.fn()
    try {
      const file = readWorkspaceFile(pair.link, "thread", "work.txt", { signal: abort.signal, onProgress: progress })
      const initial = pair.native.sent.at(-1)!
      expect(initial).toMatchObject({ op: OpFileChunk, before: 0 })
      const reply = (id: string, offset: number, data: string) => ({ v: 1, id, ok: true, file_chunk: {
        path: "work.txt", mime: "text/plain", size: 4, offset, next_offset: offset + data.length,
        data: btoa(data), more: offset + data.length < 4,
      } })
      pair.native.deliver(reply(initial.id, 0, "ab"))
      await waitUntil(() => pair.native.sent.at(-1)?.id !== initial.id)
      const pending = pair.native.sent.at(-1)!
      expect(pending).toMatchObject({ op: OpFileChunk, before: 2 })
      pair.native.drop()
      const [fence] = pair.readRelay()
      pair.replyRelay(control({ type: "fallback_ready", nonce: fence.lan?.nonce }, fence.id))
      expect(pair.readRelay()).toMatchObject([{ op: OpFileChunk, id: pending.id, before: 2 }])
      pair.native.deliver(reply(pending.id, 2, "xx"))
      pair.replyRelay(reply(pending.id, 2, "cd"))
      const result = await file
      expect(Array.from(result.bytes)).toEqual([97, 98, 99, 100])
      expect(result.mime).toBe("text/plain")
      expect(progress.mock.calls).toEqual([[2, 4], [4, 4]])
    } finally { abort.abort(); pair.link.close() }
  })

  it("retires an attempted attach on the 800 ms boundary before using relay", async () => {
    vi.useFakeTimers({ toFake: ["performance", "Date", "setTimeout", "clearTimeout", "setInterval", "clearInterval"] })
    const pair = await startLANPair()
    try {
      const task = pair.link.rpc({ op: OpList })
      await vi.advanceTimersByTimeAsync(799)
      expect(pair.readRelay()).toEqual([])
      await vi.advanceTimersByTimeAsync(1)
      const [fence] = pair.readRelay()
      expect(fence.lan?.type).toBe("fallback")
      pair.native.deliver(control({ type: "ready" }, pair.attach.id))
      expect(pair.link.path).toBe("reconnecting")
      pair.replyRelay(control({ type: "fallback_ready", nonce: fence.lan?.nonce }, fence.id))
      await pair.connected
      await waitUntil(() => pair.readRelay().some(x => {
        if (x.op !== OpList) return false
        pair.replyRelay({ v: 1, id: x.id, ok: true })
        return true
      }))
      await expect(task).resolves.toMatchObject({ ok: true })
      expect(pair.link.path).toBe("relay")
    } finally { pair.link.close(); vi.useRealTimers() }
  })

  it("fences a silent LAN stream after 1 second while the authorized Gateway is still available", async () => {
    vi.useFakeTimers({ toFake: ["performance", "Date", "setTimeout", "clearTimeout", "setInterval", "clearInterval"] })
    const pair = await admitLAN()
    try {
      await vi.advanceTimersByTimeAsync(999)
      expect(pair.link.path).toBe("direct")
      await vi.advanceTimersByTimeAsync(1)
      expect(pair.link.path).toBe("reconnecting")
      const [fence] = pair.readRelay()
      expect(fence.lan?.type).toBe("fallback")
      pair.replyRelay(control({ type: "fallback_ready", nonce: fence.lan?.nonce }, fence.id))
      expect(pair.link.path).toBe("relay")
    } finally { pair.link.close(); vi.useRealTimers() }
  })

  it("closes a healthy LAN when current Gateway authorization stops", async () => {
    vi.useFakeTimers({ toFake: ["performance", "Date", "setTimeout", "clearTimeout", "setInterval", "clearInterval"] })
    const pair = await admitLAN()
    const lost = vi.fn()
    pair.link.onDisconnect = lost
    try {
      for (let pulseTime = 0; pulseTime < 6_000; pulseTime += 500) {
        const pulse = pair.native.sent.at(-1)!
        expect(pulse.lan?.type).toBe("pulse")
        pair.native.deliver(control({ type: "pulsed", nonce: pulse.lan?.nonce }, pulse.id))
        await vi.advanceTimersByTimeAsync(500)
      }
      expect(lost).toHaveBeenCalledOnce()
      expect(pair.link.alive()).toBe(false)
      expect(pair.native.close).toHaveBeenCalledOnce()
      await expect(pair.link.rpc({ op: OpList })).rejects.toThrow("offline")
      expect(pair.readRelay().map(x => x.lan?.type)).toEqual(["probe", "probe"])
    } finally { pair.link.close(); vi.useRealTimers() }
  })
})
