import type { GraphSubject, GraphTodo } from "../../../frontend/src/lib/graph/types"
import { OpGraph, OpGraphCancel, OpGraphEnrich, OpGraphExtract, OpGraphMerge, type EngineStartup, type RemoteRequest, type RemoteResponse } from "./rpc"
import type { MockHost } from "./mock-link"
import type { MockProjects } from "./mock-projects"
import type { MockThread } from "./mock-threads"

/** Small, split-transfer and old-host fixtures for paired work records. */
function mode() {
  return new URLSearchParams(location.search).get("graph")
}

export function mockGraphMeta(): EngineStartup {
  const value = mode()
  return value === "on" || value === "large" || value === "chunked" ? { graph_available: true, data_generation: 1 } : {}
}

type MockGraphPicture = { revision: number; rebuilt: boolean; todos: GraphTodo[] }

const initialRevision = 3

function mockGraph(id: string | undefined, since: number, owner = "", empty = false, picture?: MockGraphPicture): Partial<RemoteResponse> {
  const value = mode()
  if (value !== "on" && value !== "large" && value !== "chunked") return { ok: false, code: "unknown_op" }
  if (!id) return { ok: false, code: "not_found" }
  if (value === "large") return { ok: false, code: "graph_too_large" }
  if (empty) return { data_generation: 1, graph: { owner: id, revision: 0, total: 0 } }
  const revision = picture?.revision ?? initialRevision
  if (since === revision && owner === id) return { data_generation: 1, graph: { owner: id, revision, unchanged: true } }
  const updated_at = "2026-11-24T00:00:00Z"
  const subject = (id: string, kind: string, name: string, status: GraphSubject["status"] = "confirmed"): GraphSubject =>
    ({ id, kind, name, attrs: {}, status, version: 1, updated_at })
  const todo = (id: string, title: string, status: GraphTodo["status"], position: number, about?: string): GraphTodo =>
    ({ id, title, status, position, about, version: 1 })
  const subjects = picture?.rebuilt ? [] : [subject("s1", "org", "Example Org"), subject("s2", "domain", "example.test"), subject("s3", "domain", "old.example.test", "retracted")]
  const links = picture?.rebuilt ? [] : [{ id: "l1", from: "s1", to: "s2", rel: "owns" }, { id: "l2", from: "s1", to: "s3", rel: "was" }]
  const todos = picture?.rebuilt ? [] : [todo("t1", "Identify the organisation", "done", 1, "s1"), todo("t2", "List its domains", "open", 2, "s1")]
  return {
    data_generation: 1,
    graph: { owner: id, revision, total: subjects.length, subjects, links, todos: [...todos, ...(picture?.todos ?? [])] },
  }
}

function mockGraphRead(req: Pick<RemoteRequest, "since" | "graph_owner" | "graph_transfer_id" | "graph_chunks" | "offset">,
  owner?: string, empty = false, picture?: MockGraphPicture): Partial<RemoteResponse> {
  const reply = mockGraph(owner, req.since ?? 0, req.graph_owner, empty, picture)
  if (mode() !== "chunked" || !reply.graph || reply.graph.unchanged || empty) return reply
  if (!req.graph_chunks && !req.graph_transfer_id) return { ok: false, code: "graph_too_large" }
  const largeTodos = Array.from({ length: 6 }, (_, index): GraphTodo => ({
    id: `large-${index}`, title: `Review evidence ${index + 1}`, status: "failed", position: index, version: 1,
    result: "结".repeat(3990) + "Final evidence detail",
  }))
  const graph = {
    ...reply.graph,
    todos: picture?.rebuilt ? picture.todos : [...largeTodos, ...(picture?.todos ?? [])],
  }
  const body = new TextEncoder().encode(JSON.stringify(graph))
  const offset = req.offset ?? 0
  const next_offset = Math.min(offset + (36 << 10), body.length)
  const data = btoa(String.fromCharCode(...body.subarray(offset, next_offset)))
  return { data_generation: 1, graph: {
    owner, revision: graph.revision,
    chunk: { id: `${owner}-graph`, size: body.length, offset, next_offset, data },
  } }
}

export class MockGraphs {
  private readonly merged = new Map<string, MockGraphPicture | undefined>()
  private readonly pictures = new Map<string, MockGraphPicture>()
  private nextTurn = 0

  constructor(private readonly later: (fn: () => void, delay: number) => void) {}

  handle(req: Omit<RemoteRequest, "v" | "id">, projects: MockProjects, thread: () => MockThread | undefined,
    host: Pick<MockHost, "push" | "settle" | "tickMs">): Partial<RemoteResponse> | undefined {
    switch (req.op) {
      case OpGraph: {
        const project = projects.list().find((item) => item.id === req.project_id)
        const task = thread()
        const picture = task ? this.pictures.get(task.id) : project ? this.merged.get(project.id) : undefined
        return mockGraphRead(req, task?.id ?? project?.id, Boolean(project && !this.merged.has(project.id)), picture)
      }
      case OpGraphCancel:
        return {}
      case OpGraphMerge:
        if (!req.project_id || thread()?.projectID !== req.project_id) return { ok: false, code: "graph_conflict" }
        this.merged.set(req.project_id, this.pictures.get(req.thread_id ?? ""))
        return {}
      case OpGraphExtract:
      case OpGraphEnrich:
        return this.replay(req, thread(), host)
    }
  }

  private replay(req: Omit<RemoteRequest, "v" | "id">, thread: MockThread | undefined,
    host: Pick<MockHost, "push" | "settle" | "tickMs">): Partial<RemoteResponse> {
    if (!mockGraphMeta().graph_available) return { ok: false, code: "unknown_op" }
    if (!req.thread_id || req.project_id) return { ok: false, code: "bad_request" }
    if (!thread) return { ok: false, code: "not_found" }
    if (thread.running) return { ok: false, code: "busy" }
    const semantic = req.op === OpGraphEnrich
    if (req.graph_clear && (semantic || !req.graph_owner)) return { ok: false, code: "bad_request" }
    if (req.graph_clear && req.graph_owner !== thread.id) return { ok: false, code: "graph_conflict" }
    const turnID = `${thread.id}-graph-${++this.nextTurn}`
    const script = thread.script = (thread.script ?? 0) + 1
    thread.running = true
    thread.graphReplayMode = semantic ? "semantic" : "local"
    host.push(thread, { kind: "user_message", turnID, text: semantic ? "Enrich the working graph" : "Replay this conversation into the working graph" })
    this.later(() => {
      if (thread.script !== script) return
      const previous = this.pictures.get(thread.id)
      const title = semantic ? "Semantic enrichment completed" : req.graph_clear ? "Rebuild completed" : "Replay completed"
      const retained = req.graph_clear ? [] : (previous?.todos ?? []).filter((todo) => todo.title !== title)
      this.pictures.set(thread.id, {
        revision: (previous?.revision ?? initialRevision) + 1,
        rebuilt: Boolean(req.graph_clear || previous?.rebuilt),
        todos: [...retained, { id: turnID, title, status: "done", position: 3 + retained.length, version: 1 }],
      })
      host.settle(thread)
      host.push(thread, { kind: "done", turnID })
    }, host.tickMs)
    return { turn_id: turnID }
  }
}
