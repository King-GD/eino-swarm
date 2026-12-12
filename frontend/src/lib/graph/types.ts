/** Wire shapes of the graph kernel (`GET /api/threads/:id/graph`). */

export type SubjectStatus = "lead" | "confirmed" | "retracted"
export type TodoStatus = "open" | "doing" | "done" | "failed" | "superseded"
export type GraphReplayMode = "local" | "semantic" | "semantic_basic"
export const graphSubjectsAndLinks = "subjects_and_links"
export type GraphEnrichmentMode = typeof graphSubjectsAndLinks

export interface GraphEvidence {
  thread_id?: string
  turn_id?: string
  seq?: number
  url?: string
  label?: string
  span?: { start: number; end: number; sha256: string; event_sha256: string }
  unavailable?: boolean
}

export interface GraphSubject {
  id: string
  kind: string
  name: string
  attrs: Record<string, unknown>
  status: SubjectStatus
  evidence?: GraphEvidence[]
  /** Attribute names whose values this reader never receives. */
  credentials?: string[]
  found_by_todo?: string
  version: number
  updated_at: string
}

export interface GraphLink {
  unverified_legacy_replay?: boolean
  id: string
  from: string
  to: string
  rel: string
  status?: "current" | "superseded"
  version?: number
  human_recorded?: boolean
  correction_unavailable?: boolean
  attrs?: Record<string, unknown>
  evidence?: GraphEvidence[]
  history?: { version: number; status: "current" | "superseded"; attrs?: Record<string, unknown>; evidence?: GraphEvidence[] }[]
  found_by_todo?: string
}

export interface GraphTodo {
  updated_at?: string
  id: string
  title: string
  about?: string
  status: TodoStatus
  turn_id?: string
  updated_turn_id?: string
  result?: string
  evidence?: GraphEvidence[]
  origin_evidence?: GraphEvidence[]
  position: number
  version: number
}

export interface GraphView {
  owner_id: string
  revision: number
  subjects: GraphSubject[]
  links: GraphLink[]
  todos: GraphTodo[]
  total: number
  more: boolean
}

export interface KindAttr {
  name: string
  type: string
  label: Record<string, string>
  secret?: boolean
}

export interface KindDef {
  id: string
  name: Record<string, string>
  description: string
  attrs: KindAttr[]
  keys?: { parts: string[]; required?: string[] }[]
}
