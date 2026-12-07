import { Capacitor, registerPlugin } from "@capacitor/core"

/** Native datagram plane for pairlink punch. Browser builds stay on relay. */

export type UdpDatagram = {
  data: string
  from: string
}

export type PairlinkUdpPlugin = {
  open(): Promise<{ endpoints: string[] }>
  send(opts: { to: string; data: string }): Promise<void>
  close(): Promise<void>
  addListener(
    eventName: "datagram",
    listener: (event: UdpDatagram) => void,
  ): Promise<{ remove(): Promise<void> }>
}

const NativeUDP = registerPlugin<PairlinkUdpPlugin>("PairlinkUDP")

export type UdpSocket = {
  endpoints: string[]
  send(to: string, bytes: Uint8Array): Promise<void>
  close(): Promise<void>
}

function bytesToB64(bytes: Uint8Array): string {
  let s = ""
  for (const b of bytes) s += String.fromCharCode(b)
  return btoa(s)
}

function b64ToBytes(text: string): Uint8Array {
  const raw = atob(text)
  const out = new Uint8Array(raw.length)
  for (let i = 0; i < raw.length; i++) out[i] = raw.charCodeAt(i)
  return out
}

/** Opens the native UDP socket when the Capacitor plugin is present. */
export async function openUdpSocket(
  onDatagram: (from: string, bytes: Uint8Array) => void,
  plugin: PairlinkUdpPlugin | null = nativeUdpPlugin(),
): Promise<UdpSocket | null> {
  if (!plugin) return null
  const handle = await plugin.addListener("datagram", (event) => {
    if (!event?.data || !event.from) return
    try {
      onDatagram(event.from, b64ToBytes(event.data))
    } catch {
      // junk datagram
    }
  })
  try {
    const opened = await plugin.open()
    const endpoints = Array.isArray(opened?.endpoints)
      ? opened.endpoints.filter((ep): ep is string => typeof ep === "string" && Boolean(ep.trim()))
      : []
    return {
      endpoints,
      async send(to, bytes) {
        await plugin.send({ to, data: bytesToB64(bytes) })
      },
      async close() {
        try {
          await handle.remove()
        } catch {
          // already gone
        }
        await plugin.close().catch(() => undefined)
      },
    }
  } catch {
    try {
      await handle.remove()
    } catch {
      // ignore
    }
    return null
  }
}

export function nativeUdpPlugin(): PairlinkUdpPlugin | null {
  if (!Capacitor.isNativePlatform()) return null
  return NativeUDP
}

export const udpCodec = { bytesToB64, b64ToBytes }
