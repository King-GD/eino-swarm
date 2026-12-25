import type { ProjectSettings, RemoteRequest, RemoteResponse } from "./rpc"

export class MockProjects {
  private rows: ProjectSettings[] = [
    { id: "p-platform", name: "Platform", system_prompt: "", workdir: "", memory_enabled: true },
    { id: "p-notes", name: "Field notes", system_prompt: "", workdir: "", memory_enabled: true },
  ]
  private archive = new Map<string, string[]>()
  list() { return this.rows.map(({ id, name }) => ({ id, name })) }
  handle(req: Omit<RemoteRequest, "v" | "id"> & { id?: string }): RemoteResponse {
    const base = { v: 1, id: req.id ?? "", ok: true, memory_available: true }
    const scenario = new URLSearchParams(location.search).get("projects")
    if (scenario === "legacy") return { ...base, ok: false, code: "unknown_op" }
    const found = this.rows.find((p) => p.id === req.project_id)
    const history = this.archive.get(req.project_id ?? "") ?? []
    if (found && scenario === "review" && found.instruction_revision === undefined) {
      found.instruction_revision = 0
      found.system_prompt = "Original"
      found.instruction_proposal = { id: "proposed", text: "Revised", created_at: new Date().toISOString(), turn_id: "test" }
    }
    if (req.op === "project_get" && req.instruction_version !== undefined) {
      const revision = req.instruction_version
      return { ...base, instruction_version: { revision, text: history[revision], archived_at: new Date().toISOString() } }
    }
    if (req.op === "project_get") return found ? { ...base, project: { ...found } } : { ...base, ok: false, code: "not_found" }
    if (scenario === "save-fail") return { ...base, ok: false, error: "Could not save project" }
    const patch = req.project_patch
    if (!patch || !patch.name?.trim() && req.op === "project_create") return { ...base, ok: false, code: "bad_request" }
    if (req.op === "project_create") {
      const row = { id: `p-${this.rows.length}`, name: "", system_prompt: "", workdir: "", memory_enabled: true, ...patch }
      this.rows.push(row)
      return { ...base, projects: [{ id: row.id, name: row.name }] }
    }
    if (!found) return { ...base, ok: false, code: "not_found" }
    const decision = patch.instruction_decision
    if (decision) {
      if (decision.revision !== found.instruction_revision || (decision.action !== "restore" && decision.proposal_id !== found.instruction_proposal?.id)) return { ...base, ok: false }
      if (decision.action !== "reject") {
        history.push(found.system_prompt)
        this.archive.set(found.id, history)
        found.system_prompt = decision.action === "restore" ? history[decision.restore] : found.instruction_proposal!.text
        found.instruction_revision = history.length
      }
      delete found.instruction_proposal
    } else Object.assign(found, patch)
    return { ...base, projects: [{ id: found.id, name: found.name }] }
  }
}
