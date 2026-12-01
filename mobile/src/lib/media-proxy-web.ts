import { mediaError, type MediaResponse, type WorkspaceMediaReader } from "./media-range"

type WorkerRequest = { token: string; method: string; range?: string }

export async function openWebMedia(token: string, reader: WorkspaceMediaReader, lifetime: AbortSignal) {
  const workers = navigator.serviceWorker
  if (!workers) throw new Error("Media streaming requires a secure browser origin")
  const workerURL = new URL("media-preview-sw.js", document.baseURI)
  await workers.register(workerURL)
  const registration = await workers.ready
  lifetime.throwIfAborted()
  const worker = registration.active
  if (!worker) throw new Error("Media worker did not activate")

  const onRequest = (event: MessageEvent<WorkerRequest>) => {
    if (event.source !== worker || event.data?.token !== token || !event.ports.length) return
    const port = event.ports[0]
    const controller = new AbortController()
    const signal = AbortSignal.any([lifetime, controller.signal])
    let body: MediaResponse["body"]
    const close = () => {
      controller.abort()
      port.close()
      lifetime.removeEventListener("abort", stop)
      void body?.return(undefined)
    }
    const stop = () => { port.postMessage({ done: true, failed: true }); close() }
    lifetime.addEventListener("abort", stop, { once: true })
    port.onmessage = async (message) => {
      if (message.data !== "pull" || !body) { close(); return }
      try {
        const part = await body.next()
        port.postMessage(part)
        if (part.done) close()
      } catch {
        stop()
      }
    }
    void reader(event.data, signal).catch(() => mediaError(502)).then((response) => {
      if (signal.aborted) return
      body = response.body
      port.postMessage({ status: response.status, headers: response.headers, streaming: Boolean(body) })
      if (!body) close()
    })
  }

  workers.addEventListener("message", onRequest)
  lifetime.addEventListener("abort", () => {
    workers.removeEventListener("message", onRequest)
  }, { once: true })
  return new URL(`__zwai_media__/${token}`, registration.scope).href
}
