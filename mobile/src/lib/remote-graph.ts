import type { RemoteLink } from "./link"
import { OpGraph, OpGraphCancel, type GraphReply, type RemoteRequest, type RemoteResponse } from "./rpc"

// The PC uses the same limits as its other snapshot and file transfers.
const graphChunkBytes = 36 << 10
const maxGraphTransferBytes = 64 << 20

type Scope = Pick<RemoteRequest, "thread_id" | "project_id">

/** Keeps the existing small reply fast, and only exposes a split reply after
 *  all bytes of the same owner, revision and host generation arrive. */
export async function readPhoneGraph(link: RemoteLink, scope: Scope, generation: number, since: number,
  cachedOwner: string | undefined, signal: AbortSignal): Promise<RemoteResponse> {
  const options = { signal, dropOnTimeout: false }
  const reply = await link.rpc({ op: OpGraph, ...scope, graph_chunks: true, since, graph_owner: cachedOwner }, options)
  const first = reply.graph?.chunk
  if (!reply.ok || !first) return reply

  const owner = scope.thread_id ?? scope.project_id
  const revision = reply.graph!.revision
  const transferId = first.id
  const size = first.size
  let complete = false
  try {
    if (typeof transferId !== "string" || !transferId || transferId.length > 128 ||
      !Number.isSafeInteger(size) || size <= 0 || size > maxGraphTransferBytes ||
      !Number.isSafeInteger(revision) || revision < 0) {
      throw new Error("Invalid graph transfer")
    }
    const bytes = new Uint8Array(size)
    let current = reply
    for (let offset = 0; offset < size;) {
      if (signal.aborted) throw new DOMException("Aborted", "AbortError")
      const graph = current.graph
      const chunk = graph?.chunk
      const length = Math.min(graphChunkBytes, size - offset)
      if (!current.ok || current.data_generation !== generation || !graph || graph.owner !== owner ||
        graph.revision !== revision || graph.unchanged || !chunk || chunk.id !== transferId || chunk.size !== size ||
        chunk.offset !== offset || chunk.next_offset !== offset + length ||
        typeof chunk.data !== "string" || chunk.data.length !== 4 * Math.ceil(length / 3)) {
        throw new Error("Graph transfer identity or byte range changed")
      }
      const part = atob(chunk.data)
      if (part.length !== length) throw new Error("Graph transfer chunk is incomplete")
      bytes.set(Uint8Array.from(part, (character) => character.charCodeAt(0)), offset)
      offset = chunk.next_offset
      if (offset < size) {
        current = await link.rpc({ op: OpGraph, ...scope, graph_transfer_id: transferId, offset }, options)
      }
    }
    complete = true
    const graph = JSON.parse(new TextDecoder("utf-8", { fatal: true }).decode(bytes)) as GraphReply
    if (!graph || graph.owner !== owner || graph.revision !== revision || graph.unchanged || graph.chunk ||
      [graph.subjects, graph.links, graph.todos].some((rows) => rows !== undefined && !Array.isArray(rows))) {
      throw new Error("Invalid graph snapshot")
    }
    return { ...reply, graph }
  } finally {
    if (!complete && typeof transferId === "string" && transferId.length > 0 && transferId.length <= 128 && link.alive()) {
      void link.rpc({ op: OpGraphCancel, ...scope, graph_transfer_id: transferId }, { dropOnTimeout: false }).catch(() => undefined)
    }
  }
}
