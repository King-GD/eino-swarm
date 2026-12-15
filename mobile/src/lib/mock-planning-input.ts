import type { MockHost } from "./mock-link"
import { OpDeliver, OpFollowupSteer, OpPlanningInput, type RemoteRequest } from "./rpc"

// Model an out-of-date planning screen independently of a queued row
// which the PC itself knows belongs to an earlier planning turn.
export function mockPlanningRefusal(req: Pick<RemoteRequest, "op" | "thread_id" | "followup_id">, host: Pick<MockHost, "find" | "push">) {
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
