import { Capacitor, registerPlugin, type PluginListenerHandle } from "@capacitor/core"
import { bytesToHex, randomBytes } from "./bytes"

export type LANEndpoint = { host: string; port: number }

export type LANStream = {
  ready: Promise<void>
  send(frame: Uint8Array): Promise<void>
  close(): void
}

export type LANAdapter = {
  supported(): Promise<boolean>
  open(endpoint: LANEndpoint, pin: string, onFrame: (frame: Uint8Array) => void, onClose: () => void): LANStream
}

export type PairlinkLANPlugin = {
  supported(): Promise<{ supported: boolean }>
  open(opts: LANEndpoint & { id: string; pin: string }): Promise<void>
  send(opts: { id: string; data: string }): Promise<void>
  close(opts: { id: string }): Promise<void>
  addListener(event: "frame" | "closed", listener: (event: { id: string; data?: string }) => void): Promise<PluginListenerHandle>
}

const native = registerPlugin<PairlinkLANPlugin>("PairlinkLAN")
export const MAX_LAN_FRAME = (64 << 10) - 24 // Match the sealed relay's plaintext limit.

export function nativeLAN(): LANAdapter | null {
  if (!Capacitor.isNativePlatform()) return null
  const adapter = pluginLAN(native)
  return Capacitor.isPluginAvailable("PairlinkLAN") ? adapter : { ...adapter, supported: async () => false }
}

export function pluginLAN(plugin: PairlinkLANPlugin): LANAdapter {
  return {
    async supported() { return (await plugin.supported()).supported === true },
    open(endpoint, pin, onFrame, onClose) {
      const id = bytesToHex(randomBytes(16))
      const listeners: PluginListenerHandle[] = []
      let closed = false
      let started = false
      const close = () => {
        if (closed) return
        closed = true
        for (const listener of listeners.splice(0)) void listener.remove().catch(() => undefined)
        if (started) void plugin.close({ id }).catch(() => undefined)
      }
      const subscribe = async (event: "frame" | "closed", callback: (event: { id: string; data?: string }) => void) => {
        const handle = await plugin.addListener(event, callback)
        if (closed) await handle.remove()
        else listeners.push(handle)
      }
      const ready = (async () => {
        try {
          await Promise.all([
            subscribe("frame", event => {
              if (closed || event.id !== id || typeof event.data !== "string") return
              let frame: Uint8Array
              try {
                if (event.data.length > Math.ceil(MAX_LAN_FRAME / 3) * 4) throw new Error("large frame")
                const decoded = atob(event.data)
                frame = Uint8Array.from(decoded, ch => ch.charCodeAt(0))
                if (frame.length === 0 || frame.length > MAX_LAN_FRAME) throw new Error("bad frame size")
              } catch {
                close()
                onClose()
                return
              }
              onFrame(frame)
            }),
            subscribe("closed", event => {
              if (closed || event.id !== id) return
              close()
              onClose()
            }),
          ])
          if (closed) throw new Error("LAN connection closed")
          started = true
          await plugin.open({ ...endpoint, pin, id })
          if (closed) {
            // A bridge may acknowledge an open after the original close.
            await plugin.close({ id }).catch(() => undefined)
            throw new Error("LAN connection closed")
          }
        } catch (error) {
          close()
          throw error
        }
      })()
      return {
        ready,
        async send(frame) {
          if (closed) throw new Error("LAN connection closed")
          if (frame.length === 0 || frame.length > MAX_LAN_FRAME) throw new Error("bad LAN frame size")
          let binary = ""
          for (const byte of frame) binary += String.fromCharCode(byte)
          await plugin.send({ id, data: btoa(binary) })
        },
        close,
      }
    },
  }
}
