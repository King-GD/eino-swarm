import type { Step } from "./mock-turn"
import type { ThreadDetail } from "./rpc"

export type MockGoalFields = {
  goal?: string
  goalComplete?: boolean
  goalCapped?: boolean
  goalBlocked?: boolean
  goalBlockReason?: string
  goalIdle?: boolean
  goalVerification?: ThreadDetail["goal_verification"]
}

/** The offline host keeps the same pause in its detail replies and events. */
export function mockGoalFixture(history: string | null): { fields: MockGoalFields; events: Step[] } | undefined {
  if (!["goal-active", "goal-checklist", "goal-complete", "goal-paused", "goal-blocked", "goal-idle", "goal-verification-progress"].includes(history ?? "")) return undefined
  const goal = history === "goal-complete" ? "Verify current work" : "Verify the required artifact."
  const fields: MockGoalFields = { goal }
  const events: Step[] = [{ kind: "goal", text: goal }]
  if (history === "goal-active") {
    events.push({ kind: "spawned", agentID: "goal-worker", role: "reader" })
  } else if (history === "goal-checklist") {
    events.push({ kind: "goal_progress", agentID: "manager", turnID: "inspection", text: JSON.stringify({
      items: [
        { criterion: "Inspect the inputs", done: true, evidence: "Input checks passed." },
        { criterion: "Review the outputs", done: false, observed: 2, expected: 4, evidence: "Two outputs checked." },
      ],
      ready: false, next_step: "Review the remaining outputs.",
    }) })
  } else if (history === "goal-paused") {
    fields.goalCapped = true
    events.push({ kind: "goal_capped", text: '{"auto_turns":1,"cap":1}' })
  } else if (history === "goal-blocked") {
    fields.goalBlocked = true
    fields.goalBlockReason = "Required evidence is unavailable."
    events.push({ kind: "goal_blocked", text: JSON.stringify({ reason: fields.goalBlockReason }) })
  } else if (history === "goal-idle") {
    fields.goalIdle = true
    events.push({ kind: "goal_idle" })
  } else if (history === "goal-verification-progress") {
    fields.goalVerification = { state: "pending" }
  }
  return { fields, events }
}

export function mockGoalDetail(fields: MockGoalFields): Pick<ThreadDetail,
  "goal" | "goal_on" | "goal_complete" | "goal_capped" | "goal_blocked" | "goal_block_reason" | "goal_idle" | "goal_verification"
> {
  return {
    goal: fields.goal,
    goal_on: Boolean(fields.goal),
    goal_complete: fields.goalComplete,
    goal_capped: fields.goalCapped,
    ...(fields.goalBlocked === undefined ? {} : { goal_blocked: fields.goalBlocked }),
    ...(fields.goalBlockReason === undefined ? {} : { goal_block_reason: fields.goalBlockReason }),
    ...(fields.goalIdle === undefined ? {} : { goal_idle: fields.goalIdle }),
    ...(fields.goalVerification === undefined ? {} : { goal_verification: fields.goalVerification }),
  }
}

/** The verified-goal browser fixture fails the first check and passes a retry. */
export function advanceMockGoalVerification(fields: MockGoalFields, step: Step): void {
  if (step.kind !== "done" || (step.agentID && step.agentID !== "manager")) return
  if (fields.goalVerification?.state === "pending") fields.goalVerification = { state: "failed", exit_code: 3 }
  else if (fields.goalVerification?.state === "failed") fields.goalVerification = { state: "passed" }
}

export function resumeMockGoal(fields: MockGoalFields): void {
  fields.goalCapped = false
  fields.goalComplete = false
  if (fields.goalBlocked !== undefined) fields.goalBlocked = false
  if (fields.goalBlockReason !== undefined) fields.goalBlockReason = ""
  if (fields.goalIdle !== undefined) fields.goalIdle = false
}
