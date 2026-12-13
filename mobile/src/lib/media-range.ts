import type { FileLocation } from "../../../frontend/src/lib/types"
import type { RemoteLink } from "./link"
import { readWorkspaceFileChunk } from "./remote-files"

export type MediaRequest = { method: string; range?: string }
export type MediaResponse = {
  status: number
  headers: Record<string, string>
  body?: AsyncGenerator<Uint8Array, void>
}

const commonHeaders = { "Cache-Control": "no-store", "X-Content-Type-Options": "nosniff" }

export function mediaError(status: number, size?: number): MediaResponse {
  return {
    status,
    headers: {
      ...commonHeaders,
      "Content-Length": "0",
      ...(size === undefined ? {} : { "Content-Range": `bytes */${size}` }),
    },
  }
}

function selectRange(header: string | undefined, size: number) {
  if (!header) return { start: 0, end: size }
  const parts = /^bytes=(\d*)-(\d*)$/i.exec(header)
  if (!parts || (!parts[1] && !parts[2]) || !size) return
  const start = parts[1] ? Number(parts[1]) : Math.max(0, size - Number(parts[2]))
  const end = parts[1] && parts[2] ? Math.min(size, Number(parts[2]) + 1) : size
  if (start < end) return { start, end }
}

/** The media decoder pulls a chunk at a time. Retain only the prefix used by
 * the initial probe, and let a new Range start at its own byte offset. */
export function workspaceMediaReader(link: RemoteLink, threadId: string, path: string, location: FileLocation,
  mime: string, lifetime: AbortSignal) {
  const read = (offset: number, signal: AbortSignal, root = location.root) =>
    readWorkspaceFileChunk(link, threadId, path, offset, { ...location, root }, signal)
  let firstRead: ReturnType<typeof read> | undefined

  return async ({ method, range }: MediaRequest, signal: AbortSignal): Promise<MediaResponse> => {
    lifetime.throwIfAborted()
    signal.throwIfAborted()
    if (method !== "GET" && method !== "HEAD") return mediaError(405)
    firstRead ??= read(0, lifetime).catch((error) => {
      firstRead = undefined
      throw error
    })
    const first = await firstRead
    lifetime.throwIfAborted()
    signal.throwIfAborted()
    const selected = selectRange(range, first.size)
    if (!selected) return mediaError(416, first.size)
    const { start, end } = selected
    const headers = {
      ...commonHeaders,
      "Content-Type": mime,
      "Accept-Ranges": "bytes",
      "Content-Length": String(end - start),
      ...(range ? { "Content-Range": `bytes ${start}-${end - 1}/${first.size}` } : {}),
    }
    async function* stream() {
      for (let offset = start; offset < end;) {
        lifetime.throwIfAborted()
        signal.throwIfAborted()
        const chunk = offset < first.next_offset ? first : await read(offset, signal, first.root)
        lifetime.throwIfAborted()
        signal.throwIfAborted()
        if (chunk.root !== first.root || chunk.size !== first.size || chunk.mime !== first.mime || chunk.modified !== first.modified) {
          throw new Error("file changed during playback")
        }
        const next = Math.min(end, chunk.next_offset)
        yield chunk.bytes.subarray(offset - chunk.offset, next - chunk.offset)
        offset = next
      }
    }
    return { status: range ? 206 : 200, headers, body: method === "GET" && start < end ? stream() : undefined }
  }
}

export type WorkspaceMediaReader = ReturnType<typeof workspaceMediaReader>
