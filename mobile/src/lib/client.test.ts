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
import { bytesToB64url, bytesToHex } from "./bytes"
import { marshalFrame, TYPE_DATA, TYPE_HANDSHAKE, TYPE_LABEL, TYPE_PUNCH_PING, unmarshalFrame } from "./frame"
import { hubDeviceFields } from "./device"
import { OpClients, OpHello, OpList, OpRefreshCatalog, OpSideChat, OpSideChatDelta, PROTOCOL_V } from "./rpc"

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

async function livePair(opts?: { keepAliveMs?: number; rpcTimeoutMs?: number; version?: string }) {
  const device = generateIdentity()
  const host = generateIdentity()
  const sid = new Uint8Array(16).fill(3)
  const sock = new FakeSocket()
  const link = new DeviceLink(device, host.pub, sid, {
    keepAliveMs: opts?.keepAliveMs ?? 0,
    rpcTimeoutMs: opts?.rpcTimeoutMs,
    version: opts?.version,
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
  await connected
  return { link, sock, device, host, hostSess: sess, sid }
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
