import { describe, expect, it, vi } from "vitest"
import { Capacitor } from "@capacitor/core"
import { MAX_LAN_FRAME, nativeLAN, pluginLAN, type PairlinkLANPlugin } from "./lan-stream"

type NativeEvent = { id: string; data?: string }

function bridge() {
  const listeners = { frame: new Set<(event: NativeEvent) => void>(), closed: new Set<(event: NativeEvent) => void>() }
  const supported = vi.fn(async () => ({ supported: true }))
  const open = vi.fn(async (_opts: Parameters<PairlinkLANPlugin["open"]>[0]) => undefined as void)
  const send = vi.fn(async (_opts: Parameters<PairlinkLANPlugin["send"]>[0]) => undefined as void)
  const close = vi.fn(async (_opts: Parameters<PairlinkLANPlugin["close"]>[0]) => undefined as void)
  const plugin: PairlinkLANPlugin = {
    supported, open, send, close,
    async addListener(event, fn) {
      listeners[event].add(fn)
      return { async remove() { listeners[event].delete(fn) } }
    },
  }
  const emit = (event: keyof typeof listeners, data: NativeEvent) => {
    for (const fn of listeners[event]) fn(data)
  }
  return { adapter: pluginLAN(plugin), open, send, close, emit, listeners }
}

const endpoint = { host: "192.168.99.2", port: 21372 }
const pin = "a".repeat(64)

describe("native LAN bridge ownership", () => {
  it("distinguishes an unsupported native build from a browser", async () => {
    const platform = vi.spyOn(Capacitor, "isNativePlatform").mockReturnValue(false)
    const plugin = vi.spyOn(Capacitor, "isPluginAvailable").mockReturnValue(false)
    try {
      expect(nativeLAN()).toBeNull()
      platform.mockReturnValue(true)
      expect(await nativeLAN()?.supported()).toBe(false)
    } finally { platform.mockRestore(); plugin.mockRestore() }
  })
  it("owns complete frames and socket events per connection", async () => {
    const natives = bridge()
    const oneFrame = vi.fn(), twoFrame = vi.fn(), oneClosed = vi.fn(), twoClosed = vi.fn()
    expect(await natives.adapter.supported()).toBe(true)
    const one = natives.adapter.open(endpoint, pin, oneFrame, oneClosed)
    const two = natives.adapter.open(endpoint, pin, twoFrame, twoClosed)
    await Promise.all([one.ready, two.ready])
    try {
      const [a, b] = natives.open.mock.calls.map(([opts]) => opts)
      expect(a).toMatchObject({ ...endpoint, pin, id: expect.stringMatching(/^[0-9a-f]{32}$/) })
      expect(b.id).not.toBe(a.id)
      const sample = new Uint8Array(MAX_LAN_FRAME).fill(128)
      await one.send(sample)
      expect(natives.send.mock.calls[0][0].id).toBe(a.id)
      natives.emit("frame", natives.send.mock.calls[0][0])
      expect(oneFrame).toHaveBeenCalledWith(sample)
      expect(twoFrame).not.toHaveBeenCalled()
      await expect(one.send(new Uint8Array(MAX_LAN_FRAME + 1))).rejects.toThrow("bad LAN frame size")
      natives.emit("frame", { id: a.id, data: "!" })
      expect(oneClosed).toHaveBeenCalledOnce()
      expect(natives.close).toHaveBeenCalledWith({ id: a.id })
      expect(twoClosed).not.toHaveBeenCalled()
      natives.emit("frame", { id: b.id, data: "WA==" })
      expect(twoFrame).toHaveBeenCalledWith(new Uint8Array([88]))
      expect(natives.listeners.frame.size).toBe(1)
    } finally { one.close(); two.close() }
  })

  it("cleans up a pin acknowledgement that arrives after cancellation", async () => {
    const natives = bridge()
    let finish!: () => void
    const tls = new Promise<void>(resolve => { finish = resolve })
    natives.open.mockImplementationOnce(() => tls)
    const onFrame = vi.fn(), onClosed = vi.fn()
    const socket = natives.adapter.open(endpoint, pin, onFrame, onClosed)
    await vi.waitFor(() => expect(natives.open).toHaveBeenCalledOnce())
    const { id } = natives.open.mock.calls[0][0]
    const settled = expect(socket.ready).rejects.toThrow("LAN connection closed")
    socket.close()
    finish()
    await settled
    expect(natives.close.mock.calls).toEqual([[{ id }], [{ id }]])
    expect(natives.listeners.frame.size).toBe(0)
    expect(natives.listeners.closed.size).toBe(0)
    natives.emit("frame", { id, data: "WA==" })
    expect(onFrame).not.toHaveBeenCalled()
    expect(onClosed).not.toHaveBeenCalled()
  })
})
