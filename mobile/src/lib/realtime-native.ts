import { Capacitor, registerPlugin, type PluginListenerHandle } from "@capacitor/core"
import type { Ticket, NativeDuplex, NativeEvent as CallEvent } from "../../../frontend/src/lib/realtime-call"

type ID = { id: string }
export type NativeEvent = ID & CallEvent
interface Bridge {
  addListener(name: "call", listener: (event: NativeEvent) => void): Promise<PluginListenerHandle>
  prepare(call: ID): Promise<void>
  connect(call: ID & { url: string; ticket: string; model: string; tools?: Ticket["tools"]; instructions?: string }): Promise<void>
  toolResult(call: ID & { callId: string; output: string }): Promise<void>
  mute(call: ID & { muted: boolean }): Promise<void>
  interrupt(call: ID): Promise<void>
  heartbeat(call: ID): Promise<void>
  startScreen(call: ID): Promise<void>
  frame(call: ID): Promise<{ image?: string }>
  stopScreen(call: ID): Promise<void>
  image(call: ID & { image: string }): Promise<void>
  close(call: ID): Promise<void>
}

const bridge = registerPlugin<Bridge>("Realtime")
export const nativePhone = Capacitor.isNativePlatform() && Capacitor.isPluginAvailable("Realtime")
  ? () => createNativeCall(bridge, Array.from(crypto.getRandomValues(new Uint8Array(16)), n => n.toString(16).padStart(2, "0")).join(""))
  : undefined

// Every transition, including cleanup, is bound to one instance. An old
// permission result, OS notification or WebView cannot take over a new call.
export function createNativeCall(plugin: Bridge, id: string): NativeDuplex {
  let closed = false
  let subscription: PluginListenerHandle | undefined
  let timer: number | undefined
  return {
    async prepare(listener) {
      const result = await plugin.addListener("call", event => {
        if (!closed && event.id === id) listener(event)
      })
      if (closed) return result.remove()
      subscription = result
      await plugin.prepare({ id })
      if (closed) return
      timer = window.setInterval(() => {
        if (!closed && !document.hidden) {
          void plugin.heartbeat({ id }).catch(() => listener({ type: "ended" }))
        }
      }, 3000)
    },
    async connect(ticket, model) {
      if (closed || !ticket.url.startsWith("wss://")) throw new Error("access")
      await plugin.connect({ id, url: ticket.url, ticket: ticket.value, model,
        ...(ticket.instructions && { instructions: ticket.instructions }),
        ...(ticket.tool_session && ticket.tools?.length && { tools: ticket.tools }),
      })
    },
    toolResult: (callId, output) => plugin.toolResult({ id, callId, output }),
    mute: muted => plugin.mute({ id, muted }),
    interrupt: () => plugin.interrupt({ id }),
    image: image => plugin.image({ id, image }),
    screen: {
      background: true,
      start: () => plugin.startScreen({ id }),
      frame: async () => (await plugin.frame({ id })).image,
      stop: () => plugin.stopScreen({ id }),
    },
    close() {
      if (closed) return
      closed = true
      clearInterval(timer)
      void subscription?.remove().catch(() => undefined)
      void plugin.close({ id }).catch(() => undefined)
    },
  }
}
