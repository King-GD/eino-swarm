import { nativeTitlebarInvoke, type TitlebarInvoke } from "./titlebar"
import type { ScreenCapture } from "./realtime-video"

const resultEvent = "zwai:realtime-screen-result"
const randomID = () => Array.from(crypto.getRandomValues(new Uint8Array(16)), n => n.toString(16).padStart(2, "0")).join("")

export function desktopScreen(invoke: TitlebarInvoke): ScreenCapture {
  let selection = ""
  function request(action: string, token: string) {
    if (!token) return Promise.reject(new Error("inactive"))
    const requestId = randomID()
    return new Promise<string>((resolve, reject) => {
      const timeout = window.setTimeout(() => finish(), 5000)
      const receive = (event: Event) => {
        const detail = (event as CustomEvent).detail
        if (detail?.requestId === requestId) finish(detail.result)
      }
      function finish(result?: string) {
        window.clearTimeout(timeout)
        window.removeEventListener(resultEvent, receive)
        if (typeof result === "string" && (result === "ok" || result === "pending" || result.startsWith("data:image/jpeg;base64,"))) {
          resolve(result)
        } else reject(new Error("screen"))
      }
      window.addEventListener(resultEvent, receive)
      try {
        if (action === "start") invoke("wails:runtime:ready")
        invoke(JSON.stringify({ type: "zwai:realtime-screen", action, token, requestId }))
      } catch { finish() }
    })
  }
  return {
    async start() {
      const token = selection = randomID()
      let state = await request("start", token)
      const until = performance.now() + 90000
      while (state === "pending" && performance.now() < until) {
        await new Promise(resolve => window.setTimeout(resolve, 200))
        if (selection !== token) throw new Error("cancelled")
        state = await request("status", token)
      }
      if (state !== "ok" || selection !== token) throw new Error("screen")
    },
    async frame() {
      const value = await request("frame", selection)
      if (value !== "pending") return value
    },
    async stop() {
      const token = selection
      selection = ""
      if (token) await request("stop", token)
    },
  }
}

export function nativeDesktopScreen() {
  const invoke = nativeTitlebarInvoke()
  if (invoke && /Mac/.test(navigator.platform) && typeof navigator.mediaDevices?.getDisplayMedia !== "function") return desktopScreen(invoke)
}
