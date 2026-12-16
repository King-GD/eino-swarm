import type { MockHost } from "./mock-link"
import { OpDeliver, OpFollowupDrop, OpFollowupSelection, OpFollowupSteer, OpPlanningInput, type RemoteRequest, type RemoteResponse } from "./rpc"

// Model an out-of-date planning screen independently of a queued row
// which the PC itself knows belongs to an earlier planning turn.
function mockPlanningRefusal(req: Pick<RemoteRequest, "op" | "thread_id" | "followup_id">, host: Pick<MockHost, "find" | "push">) {
  const args = new URLSearchParams(location.search)
  if (req.op === OpPlanningInput) {
    const state = args.get("planningInput")
    if (state === "leave") {
      const thread = host.find(req.thread_id ?? "")
      if (thread) host.push(thread, { kind: "plan_cancelled" })
    }
    return state === "stale" || state === "leave" ? "plan_changed" : "unknown_op"
  }
  if (req.followup_id && (req.op === OpFollowupSteer || req.op === OpDeliver) && args.has("planningQueue")) {
    return "followup_planning_required"
  }
}

type Input = Omit<RemoteRequest, "v" | "id"> & { id?: string }

export function mockInput(request: Input, host: Pick<MockHost, "find" | "push">): { req: Input; reply?: Partial<RemoteResponse> } {
  let req = request
  if (request.op === OpFollowupSelection) {
    const selection = request.selection
    const thread = host.find(request.thread_id ?? "")
    const item = thread?.followups?.find(row => row.id === request.followup_id)
    const state = new URLSearchParams(location.search).get("queueSelection")
    if (state === "legacy") return { req, reply: { ok: false, code: "unknown_op" } }
    if (!thread || !item || !selection) return { req, reply: { ok: false, code: "bad_request" } }
    if (state === "edit" && item.seq === 2) {
      thread.followups = thread.followups?.map(row => row === item ? { ...item, seq: 3, text: "updated on desktop" } : row)
    }
    if (!thread.followups?.some(row => row.id === item.id && row.seq === selection.seq)) {
      return { req, reply: { ok: false, code: "followup_changed", followups: thread.followups ?? [] } }
    }
    if (selection.action === OpFollowupDrop) {
      thread.followups = thread.followups.filter(row => row !== item)
      return { req, reply: { followups: thread.followups } }
    }
    req = { ...request, op: selection.planning_only ? OpPlanningInput : selection.action, selection: undefined }
  }
  const code = mockPlanningRefusal(req, host)
  return { req, reply: code ? { ok: false, code } : undefined }
}
