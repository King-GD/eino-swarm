/** Reads one fetch body framed as SSE. Events are split on a blank line. */
export async function readSSE(
  res: Response,
  onEvent: (name: string, data: unknown) => void | false,
): Promise<void> {
  const body = res.body
  if (!body) return
  const reader = body.getReader()
  const decode = new TextDecoder()
  let buf = ""
  for (;;) {
    const chunk = await reader.read()
    if (chunk.done) break
    buf += decode.decode(chunk.value, { stream: true })
    let cut = buf.indexOf("\n\n")
    while (cut >= 0) {
      if (!emitSSE(buf.slice(0, cut), onEvent)) {
        // A terminal event is enough for an opted-in caller. Deliver it even
        // if the transport takes longer to close.
        void reader.cancel().catch(() => undefined)
        return
      }
      buf = buf.slice(cut + 2)
      cut = buf.indexOf("\n\n")
    }
  }
  if (buf.trim() !== "") emitSSE(buf, onEvent)
}

function emitSSE(block: string, onEvent: (name: string, data: unknown) => void | false): boolean {
  let name = "message"
  const data: string[] = []
  for (const line of block.split("\n")) {
    if (line.startsWith(":")) continue
    if (line.startsWith("event:")) name = line.slice(6).trim()
    else if (line.startsWith("data:")) data.push(line.slice(5).trim())
  }
  if (data.length === 0) return true
  try {
    return onEvent(name, JSON.parse(data.join("\n"))) !== false
  } catch {
    // The next frame can still deliver a result.
    return true
  }
}
