/* Only virtual media URLs are handled. The requesting app page owns all data
 * and answers in single-chunk pulls through a private message port. */
self.addEventListener("install", () => self.skipWaiting())
self.addEventListener("activate", (event) => event.waitUntil(self.clients.claim()))

const prefix = new URL("__zwai_media__/", self.registration.scope).pathname
self.addEventListener("fetch", (event) => {
  const url = new URL(event.request.url)
  if (url.origin !== self.location.origin || !url.pathname.startsWith(prefix)) return
  const token = url.pathname.slice(prefix.length)
  if (!/^[a-f0-9]{32}$/.test(token)) return
  event.respondWith(proxyMedia(event, token))
})

async function proxyMedia(event, token) {
  const client = await self.clients.get(event.clientId)
  if (!client) return new Response(null, { status: 404 })

  const { port1, port2 } = new MessageChannel()
  const close = () => {
    port1.postMessage("cancel")
    port1.close()
  }
  function next() {
    return new Promise((resolve, reject) => {
      const timer = setTimeout(() => {
        close()
        reject(new Error("Preview no longer responds"))
      }, 30_000)
      port1.onmessage = (event) => {
        clearTimeout(timer)
        resolve(event.data)
      }
    })
  }
  const headers = next()
  client.postMessage({ token, method: event.request.method, range: event.request.headers.get("range") ?? undefined }, [port2])
  try {
    const { status, headers: fields, streaming } = await headers
    if (!status) throw new Error("Preview closed")
    if (!streaming) { port1.close(); return new Response(null, { status, headers: fields }) }
    const body = new ReadableStream({
      async pull(controller) {
        const part = next()
        port1.postMessage("pull")
        const { done, value, failed } = await part
        if (failed) controller.error(new Error("Preview interrupted"))
        else if (done) controller.close()
        else controller.enqueue(value)
        if (done) port1.close()
      },
      cancel: close,
    }, { highWaterMark: 0 })
    return new Response(body, { status, headers: fields })
  } catch {
    close()
    return new Response(null, { status: 502 })
  }
}
