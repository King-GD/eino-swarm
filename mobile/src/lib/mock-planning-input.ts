import { OpDeliver, OpFollowupSteer, OpPlanningInput, type RemoteRequest } from "./rpc"

// Model an out-of-date planning screen independently of a queued row
// which the PC itself knows belongs to an earlier planning turn.
export function mockPlanningRefusal(req: Pick<RemoteRequest, "op" | "followup_id">) {
  const args = new URLSearchParams(location.search)
  if (req.op === OpPlanningInput) {
    return args.get("planningInput") === "stale" ? "plan_changed" : "unknown_op"
  }
  if (req.followup_id && (req.op === OpFollowupSteer || req.op === OpDeliver) && args.has("planningQueue")) {
    return "followup_planning_required"
  }
}
