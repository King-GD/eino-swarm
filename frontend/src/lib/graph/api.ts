import { ApiError } from "@/lib/api"
import type { Turn } from "@/lib/types"
import { graphSubjectsAndLinks, type GraphEnrichmentMode, type GraphView } from "./types"
import type { GraphCorrectionRequest, GraphCorrectionResult } from "./corrections"

const validators = new WeakMap<GraphView, string>()

async function read(path: string, signal?: AbortSignal, previous?: GraphView): Promise<GraphView> {
  const tag = previous && validators.get(previous)
  const response = await fetch(path, { signal, cache: "no-store", ...(tag ? { headers: { "If-None-Match": tag } } : {}) })
  if (response.status === 304 && tag && previous) return previous
  if (!response.ok) {
    const body = (await response.json().catch(() => ({}))) as { error?: string; code?: string }
    throw new ApiError(body.error || response.statusText, response.status, body.code)
  }
  const view = await response.json() as GraphView
  const next = response.headers.get("ETag")
  if (next) validators.set(view, next)
  return view
}

export const graphAPI = {
  thread: (threadId: string, signal?: AbortSignal) => read(`/api/threads/${encodeURIComponent(threadId)}/graph?preview=1`, signal),
  taskRecords: (threadId: string, signal?: AbortSignal) => read(`/api/threads/${encodeURIComponent(threadId)}/graph`, signal),
  project: (projectId: string, signal?: AbortSignal, previous?: GraphView) =>
    read(`/api/projects/${encodeURIComponent(projectId)}/graph?preview=1`, signal, previous?.owner_id === projectId ? previous : undefined),
  correct: async (threadId: string, request: GraphCorrectionRequest): Promise<GraphCorrectionResult> => {
    const response = await fetch(`/api/threads/${encodeURIComponent(threadId)}/graph/corrections`, {
      method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify(request),
    })
    const body = await response.json().catch(() => ({})) as Partial<GraphCorrectionResult> & { error?: string; code?: string }
    if (!response.ok) throw new ApiError(body.error || response.statusText, response.status, body.code)
    if (typeof body.revision !== "number") throw new Error("Missing work record revision")
    return { revision: body.revision, link_id: body.link_id, link_version: body.link_version, replayed: body.replayed }
  },
  merge: async (threadId: string, projectId: string): Promise<void> => {
    const response = await fetch(`/api/threads/${encodeURIComponent(threadId)}/graph/merge`, {
      method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ project_id: projectId }),
    })
    if (!response.ok) {
      const body = (await response.json().catch(() => ({}))) as { error?: string; code?: string }
      throw new ApiError(body.error || response.statusText, response.status, body.code)
    }
  },
  extract: async (threadId: string, clear = false, ownerId?: string, semantic: boolean | GraphEnrichmentMode = false): Promise<Turn> => {
    const query = new URLSearchParams()
    if (clear) {
      query.set("clear", "1")
      if (ownerId) query.set("owner_id", ownerId)
    }
    if (semantic === graphSubjectsAndLinks) query.set("mode", semantic)
    const endpoint = `/api/threads/${encodeURIComponent(threadId)}/graph/${semantic ? "enrich" : "extract"}`
    const params = query.toString()
    const response = await fetch(params ? `${endpoint}?${params}` : endpoint, { method: "POST" })
    const body = (await response.json().catch(() => ({}))) as { error?: string; code?: string; turn?: Turn }
    if (!response.ok) throw new ApiError(body.error || response.statusText, response.status, body.code)
    if (!body.turn?.id) throw new Error("Missing graph operation turn")
    return body.turn
  },
}
