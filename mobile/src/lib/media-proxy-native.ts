import { registerPlugin, type PluginListenerHandle } from "@capacitor/core"
import { mediaError, type MediaResponse, type WorkspaceMediaReader } from "./media-range"

type SocketRequest = { token: string; id: string; headers: string }
type SocketClosed = { token: string; id: string }

interface LoopbackMediaPlugin {
  open(options: { token: string }): Promise<{ url: string }>
  close(options: { token: string }): Promise<void>
  write(options: { token: string; id: string; data: string; end?: boolean }): Promise<void>
  addListener(event: "mediaRequest", listener: (request: SocketRequest) => void): Promise<PluginListenerHandle>
  addListener(event: "mediaClosed", listener: (request: SocketClosed) => void): Promise<PluginListenerHandle>
}

const plugin = registerPlugin<LoopbackMediaPlugin>("LoopbackMedia")
const reason: Record<number, string> = {
  200: "OK", 206: "Partial Content", 400: "Bad Request", 404: "Not Found",
  405: "Method Not Allowed", 416: "Range Not Satisfiable", 502: "Bad Gateway",
}

function encodeBytes(bytes: Uint8Array) {
  return btoa(String.fromCharCode(...bytes))
}

export async function openNativeMedia(token: string, reader: WorkspaceMediaReader, lifetime: AbortSignal) {
  const requests = new Map<string, AbortController>()
  const handles: PluginListenerHandle[] = []
  let endpoint: URL | undefined

  const close = () => {
    for (const controller of requests.values()) controller.abort()
    requests.clear()
    void plugin.close({ token }).catch(() => undefined)
    for (const handle of handles.splice(0)) void handle.remove().catch(() => undefined)
  }

  const respond = async (request: SocketRequest, signal: AbortSignal): Promise<MediaResponse> => {
    const [line, ...fields] = request.headers.split("\r\n")
    const match = /^([A-Z]+) (\S+) HTTP\/1\.[01]$/.exec(line)
    if (!match) return mediaError(400)
    const host = fields.filter((field) => /^host:/i.test(field)).map((field) => field.slice(5).trim())
    if (!endpoint || match[2] !== endpoint.pathname || host.length !== 1 || host[0] !== endpoint.host) {
      return mediaError(404)
    }
    const ranges = fields.filter((field) => /^range:/i.test(field)).map((field) => field.slice(6).trim())
    if (ranges.length > 1) return mediaError(400)
    try {
      return await reader({ method: match[1], range: ranges[0] }, signal)
    } catch {
      return mediaError(502)
    }
  }

  const handleRequest = async (request: SocketRequest) => {
    const { id } = request
    const controller = new AbortController()
    requests.set(id, controller)
    const { signal } = controller
    try {
      const { status, headers, body } = await respond(request, signal)
      signal.throwIfAborted()
      const lines = Object.entries(headers).map(([name, value]) => `${name}: ${value}`)
      const header = [`HTTP/1.1 ${status} ${reason[status]}`, "Connection: close", ...lines, "", ""].join("\r\n")
      await plugin.write({ token, id, data: btoa(header), end: !body })
      if (!body) return
      for await (const bytes of body) {
        signal.throwIfAborted()
        await plugin.write({ token, id, data: encodeBytes(bytes) })
      }
      await plugin.write({ token, id, data: "", end: true })
    } catch {
      if (!signal.aborted) await plugin.write({ token, id, data: "", end: true }).catch(() => undefined)
    } finally {
      requests.delete(id)
    }
  }

  try {
    handles.push(await plugin.addListener("mediaClosed", (event) => {
      if (event.token === token) requests.get(event.id)?.abort()
    }))
    handles.push(await plugin.addListener("mediaRequest", (event) => {
      if (event.token === token && !lifetime.aborted) void handleRequest(event)
    }))
    lifetime.throwIfAborted()
    const { url } = await plugin.open({ token })
    lifetime.throwIfAborted()
    endpoint = new URL(url)
    lifetime.addEventListener("abort", close, { once: true })
    return url
  } catch (cause) {
    close()
    throw cause
  }
}
