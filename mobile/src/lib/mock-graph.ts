import type { GraphSubject, GraphTodo } from "../../../frontend/src/lib/graph/types"
import { OpGraph, OpGraphCancel, OpGraphMerge, type EngineStartup, type RemoteRequest, type RemoteResponse } from "./rpc"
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

function mockGraph(id: string | undefined, since: number, owner = "", empty = false): Partial<RemoteResponse> {
  const value = mode()
  if (value !== "on" && value !== "large" && value !== "chunked") return { ok: false, code: "unknown_op" }
  if (!id) return { ok: false, code: "not_found" }
  if (value === "large") return { ok: false, code: "graph_too_large" }
  if (empty) return { data_generation: 1, graph: { owner: id, revision: 0, total: 0 } }
  const revision = 3
  if (since === revision && owner === id) return { data_generation: 1, graph: { owner: id, revision, unchanged: true } }
  const updated_at = "2026-11-24T00:00:00Z"
  const subject = (id: string, kind: string, name: string, status: GraphSubject["status"] = "confirmed"): GraphSubject =>
    ({ id, kind, name, attrs: {}, status, version: 1, updated_at })
  const todo = (id: string, title: string, status: GraphTodo["status"], position: number, about?: string): GraphTodo =>
    ({ id, title, status, position, about, version: 1 })
  return {
    data_generation: 1,
    graph: {
      owner: id, revision, total: 3,
      subjects: [subject("s1", "org", "Example Org"), subject("s2", "domain", "example.test"), subject("s3", "domain", "old.example.test", "retracted")],
      links: [{ id: "l1", from: "s1", to: "s2", rel: "owns" }, { id: "l2", from: "s1", to: "s3", rel: "was" }],
      todos: [todo("t1", "Identify the organisation", "done", 1, "s1"), todo("t2", "List its domains", "open", 2, "s1")],
    },
  }
}

function mockGraphRead(req: Pick<RemoteRequest, "since" | "graph_owner" | "graph_transfer_id" | "graph_chunks" | "offset">,
  owner?: string, empty = false): Partial<RemoteResponse> {
  const reply = mockGraph(owner, req.since ?? 0, req.graph_owner, empty)
  if (mode() !== "chunked" || !reply.graph || reply.graph.unchanged || empty) return reply
  if (!req.graph_chunks && !req.graph_transfer_id) return { ok: false, code: "graph_too_large" }
  const graph = {
    ...reply.graph,
    todos: Array.from({ length: 6 }, (_, index): GraphTodo => ({
      id: `large-${index}`, title: `Review evidence ${index + 1}`, status: "failed", position: index, version: 1,
      result: "结".repeat(3990) + "Final evidence detail",
    })),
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
  private readonly merged = new Set<string>()

  handle(req: Omit<RemoteRequest, "v" | "id">, projects: MockProjects, thread: () => MockThread | undefined): Partial<RemoteResponse> | undefined {
    switch (req.op) {
      case OpGraph: {
        const project = projects.list().find((item) => item.id === req.project_id)
        return mockGraphRead(req, thread()?.id ?? project?.id, Boolean(project && !this.merged.has(project.id)))
      }
      case OpGraphCancel:
        return {}
      case OpGraphMerge:
        if (!req.project_id || thread()?.projectID !== req.project_id) return { ok: false, code: "graph_conflict" }
        this.merged.add(req.project_id)
        return {}
    }
  }
}
