import { graphSubjectsAndLinks, type GraphLink, type GraphSubject, type GraphTodo } from "../../../frontend/src/lib/graph/types"
import { OpGraph, OpGraphCancel, OpGraphCorrect, OpGraphEnrich, OpGraphExtract, OpGraphMerge, type EngineStartup, type RemoteRequest, type RemoteResponse } from "./rpc"
import type { MockHost } from "./mock-link"
import type { MockProjects } from "./mock-projects"
import type { MockThread } from "./mock-threads"
import { catalogGraph } from "./mock-work-graph-catalog"

/** Small, disconnected, split-transfer and old-host fixtures for paired work records. */
function mode() {
  return new URLSearchParams(location.search).get("graph")
}

export function mockGraphMeta(): EngineStartup {
  const value = mode()
  if (value === "correction") {
    const generation = new URLSearchParams(location.search).get("graph_generation")
    return { graph_available: true, graph_correction_available: true, data_generation: generation === "2" ? 2 : 1 }
  }
  if (value === "basic") return { graph_available: true, graph_subjects_and_links_available: true, data_generation: 1 }
  return value === "on" || value === "full-catalog" || value === "split" || value === "large" || value === "chunked" ? { graph_available: true, data_generation: 1 } : {}
}

type MockGraphPicture = { revision: number; rebuilt: boolean; todos: GraphTodo[]; links?: GraphLink[] }

const initialRevision = 3

function mockGraph(id: string | undefined, since: number, owner = "", empty = false, picture?: MockGraphPicture): Partial<RemoteResponse> {
  const value = mode()
  const { data_generation } = mockGraphMeta()
  if (data_generation === undefined) return { ok: false, code: "unknown_op" }
  if (!id) return { ok: false, code: "not_found" }
  if (value === "large") return { ok: false, code: "graph_too_large" }
  if (empty) return { data_generation, graph: { owner: id, revision: 0, total: 0 } }
  const revision = picture?.revision ?? initialRevision
  if (since === revision && owner === id) return { data_generation, graph: { owner: id, revision, unchanged: true } }
  if (value === "full-catalog" && !picture?.rebuilt) {
    const { total, subjects, links, todos } = catalogGraph(id, revision)
    return { data_generation, graph: { owner: id, revision, total, subjects,
      links: picture?.links ?? links, todos: [...todos, ...(picture?.todos ?? [])] } }
  }
  const updated_at = "2026-11-24T00:00:00Z"
  const subject = (id: string, kind: string, name: string, status: GraphSubject["status"] = "confirmed"): GraphSubject =>
    ({ id, kind, name, attrs: {}, status, version: 1, updated_at })
  const todo = (id: string, title: string, status: GraphTodo["status"], position: number, about?: string): GraphTodo =>
    ({ id, title, status, position, about, version: 1 })
  const split = value === "split"
  const subjects = picture?.rebuilt ? [] : [subject("s1", "org", "Example Org"), subject("s2", "domain", "example.test"), subject("s3", "domain", "old.example.test", "retracted"),
    ...(split ? [subject("s4", "file", "/work/findings.csv"), subject("s5", "other", "Notes: initial findings")] : [])]
  const seedLinks = [{ id: "l1", from: "s1", to: "s2", rel: "owns" }, { id: "l2", from: "s1", to: "s3", rel: "was" },
    ...(split ? [{ id: "l3", from: "s2", to: "s5", rel: "notes" }, { id: "l4", from: "s5", to: "s4", rel: "notes" }] : [])]
  const links = picture?.links ?? (picture?.rebuilt ? [] : seedLinks)
  const todos = picture?.rebuilt ? [] : [todo("t1", "Identify the organisation", "done", 1, "s1"), todo("t2", "List its domains", "open", 2, "s1")]
  return {
    data_generation,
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
      case OpGraphCorrect:
        return this.correct(req, thread())
      case OpGraphMerge:
        if (!req.project_id || thread()?.projectID !== req.project_id) return { ok: false, code: "graph_conflict" }
        this.merged.set(req.project_id, this.pictures.get(req.thread_id ?? ""))
        return {}
      case OpGraphExtract:
      case OpGraphEnrich:
        return this.replay(req, thread(), host)
    }
  }

  // Exercise real phone graph refresh after saving and undoing an original excerpt.
  // The encrypted RPC tests cover durable evidence and version enforcement.
  private correct(req: Omit<RemoteRequest, "v" | "id">, task?: MockThread): Partial<RemoteResponse> {
    const meta = mockGraphMeta()
    if (!meta.graph_correction_available) return { ok: false, code: "unknown_op" }
    if (!task || req.project_id || req.graph_owner !== task.id || req.data_generation !== meta.data_generation) {
      return { ok: false, code: "graph_conflict" }
    }
    const correction = req.graph_correction
    if (!correction?.request_id) return { ok: false, code: "graph_invalid" }
    const previous = this.pictures.get(task.id)
    const graph = mockGraph(task.id, -1, "", false, previous).graph
    if (!graph) return { ok: false, code: "graph_invalid" }
    const revision = graph.revision + 1
    if (correction.action === "undo") {
      const link = graph.links?.find((candidate) => candidate.id === `saved-${correction.undo_revision}` && candidate.human_recorded)
      if (!link || correction.undo_revision !== graph.revision) return { ok: false, code: "graph_conflict" }
      this.pictures.set(task.id, { revision, rebuilt: false, todos: previous?.todos ?? [],
        links: graph.links?.filter((candidate) => candidate.id !== link.id) })
      return { thread_id: task.id, data_generation: meta.data_generation,
        graph_correction: { revision, link_id: link.id, link_version: (link.version ?? 1) + 1 } }
    }
    const source = correction.source
    const selected = task.events.find((event) => event.graph_source && event.seq === source?.seq && event.turn_id === source.turn_id)
    const bytes = selected ? new TextEncoder().encode(selected.text) : undefined
    if (correction.action !== "add" || !correction.rel || !source || !bytes ||
        source.start_byte === undefined || source.end_byte === undefined ||
        new TextDecoder().decode(bytes.slice(source.start_byte, source.end_byte)) !== source.quote) {
      return { ok: false, code: "graph_invalid", error: "Choose one exact original message excerpt." }
    }
    const from = correction.from?.id, to = correction.to?.id
    if (!from || !to || ![from, to].every((id) => graph.subjects?.some((subject) => subject.id === id))) {
      return { ok: false, code: "graph_invalid" }
    }
    const link = { id: `saved-${revision}`, from, to, rel: correction.rel, version: 1, human_recorded: true }
    this.pictures.set(task.id, { revision, rebuilt: false, todos: previous?.todos ?? [], links: [...(graph.links ?? []), link] })
    return { thread_id: task.id, data_generation: meta.data_generation,
      graph_correction: { revision, link_id: link.id, link_version: link.version } }
  }

  private replay(req: Omit<RemoteRequest, "v" | "id">, thread: MockThread | undefined,
    host: Pick<MockHost, "push" | "settle" | "tickMs">): Partial<RemoteResponse> {
    if (!mockGraphMeta().graph_available) return { ok: false, code: "unknown_op" }
    if (!req.thread_id || req.project_id) return { ok: false, code: "bad_request" }
    if (!thread) return { ok: false, code: "not_found" }
    if (thread.running) return { ok: false, code: "busy" }
    const semantic = req.op === OpGraphEnrich
    const basic = semantic && req.graph_enrichment_mode === graphSubjectsAndLinks
    if (req.graph_enrichment_mode && (!basic || !mockGraphMeta().graph_subjects_and_links_available)) {
      return { ok: false, code: "bad_request" }
    }
    if (req.graph_clear && (semantic || !req.graph_owner)) return { ok: false, code: "bad_request" }
    if (req.graph_clear && req.graph_owner !== thread.id) return { ok: false, code: "graph_conflict" }
    const turnID = `${thread.id}-graph-${++this.nextTurn}`
    const script = thread.script = (thread.script ?? 0) + 1
    thread.running = true
    thread.graphReplayMode = basic ? "semantic_basic" : semantic ? "semantic" : "local"
    host.push(thread, { kind: "user_message", turnID, text: semantic ? "Enrich the working graph" : "Replay this conversation into the working graph" })
    this.later(() => {
      if (thread.script !== script) return
      const previous = this.pictures.get(thread.id)
      const revision = (previous?.revision ?? initialRevision) + 1
      if (basic) {
        const graph = mockGraph(thread.id, 0, "", false, previous).graph
        const links = graph?.links ?? []
        this.pictures.set(thread.id, { revision, rebuilt: Boolean(previous?.rebuilt), todos: previous?.todos ?? [],
          links: graph?.subjects?.length && !links.some((link) => link.id === "basic-record")
            ? [...links, { id: "basic-record", from: "s1", to: "s2", rel: "documented" }] : links })
      } else {
        const title = semantic ? "Semantic enrichment completed" : req.graph_clear ? "Rebuild completed" : "Replay completed"
        const retained = req.graph_clear ? [] : (previous?.todos ?? []).filter((todo) => todo.title !== title)
        this.pictures.set(thread.id, { revision, rebuilt: Boolean(req.graph_clear || previous?.rebuilt),
          todos: [...retained, { id: turnID, title, status: "done", position: 3 + retained.length, version: 1 }],
          links: req.graph_clear ? undefined : previous?.links })
      }
      host.settle(thread)
      host.push(thread, { kind: "done", turnID })
    }, host.tickMs)
    return { turn_id: turnID }
  }
}
