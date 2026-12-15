export interface GoalCondition {
  criterion: string
  done: boolean
  evidence?: string
  expected?: number
  at_least?: boolean
  observed?: number
}

export interface GoalProgress {
  items: GoalCondition[]
  passed: number
  total: number
  nextStep?: string
  clipped: boolean
}

function count(value: unknown): value is number {
  return typeof value === "number" && Number.isSafeInteger(value) && value >= 0
}

function validItem(value: unknown): value is GoalCondition {
  if (!value || typeof value !== "object") return false
  const item = value as Partial<GoalCondition>
  return typeof item.criterion === "string" && !!item.criterion.trim() && typeof item.done === "boolean" &&
    (item.at_least === undefined || typeof item.at_least === "boolean" && item.expected !== undefined) &&
    (item.evidence === undefined || typeof item.evidence === "string") &&
    ((!item.done && !item.observed) || !!item.evidence?.trim()) &&
    ((item.expected === undefined && item.observed === undefined) ||
      (count(item.expected) && item.expected > 0 && count(item.observed) && (!item.done || item.observed === item.expected || (item.at_least === true && item.observed > item.expected))))
}

/** A checklist is a manager observation. Only goal_complete can close the objective. */
export function goalProgress(ev: { seq: number; agent_id?: string; turn_id?: string; text?: string }): GoalProgress | undefined {
  if (ev.agent_id !== "manager" || !ev.turn_id || !ev.text || !count(ev.seq) || ev.seq === 0) return
  try {
    const source: Record<string, unknown> = JSON.parse(ev.text)
    const { items, passed, total, next_step: nextStep } = source
    if (nextStep !== undefined && typeof nextStep !== "string") return
    if (source.clipped === true) {
      if (count(passed) && count(total) && total && total <= 32 && passed <= total) return { items: [], total, passed, nextStep, clipped: true }
      return
    }
    if (!Array.isArray(items) || !items.length || items.length > 32 || !items.every(validItem) || new Set(items.map((item) => item.criterion.trim())).size !== items.length) return
    const done = items.filter((item) => item.done).length
    if (source.ready !== (done === items.length) || !!nextStep?.trim() !== (done < items.length)) return
    return { items, passed: done, total: items.length, nextStep, clipped: false }
  } catch {
    return
  }
}

export function goalPauseKey(text?: string) {
  try {
    switch (JSON.parse(text ?? "").reason) {
      case "model_retry_exhausted": return "notice.goalModelExhausted"
      case "unchanged_results": return "notice.goalUnchanged"
      case "model_retry_state_unavailable":
      case "goal_progress_unavailable": return "notice.goalProgressUnavailable"
    }
  } catch { /* Older notices contain plain text. */ }
}

export function goalPauseReasonKey(reason?: string) {
  switch (reason) {
    case "interrupted": return "goal.interruptedReason"
    case "unchanged_results": return "goal.unchangedReason"
    case "model_retry_exhausted": return "goal.modelErrorReason"
    case "schedule_claim_unverified": return "goal.unverifiedReason"
    case "schedule_claim_retry_state_unavailable":
    case "model_retry_state_unavailable":
    case "goal_progress_unavailable": return "goal.unavailableReason"
  }
}
