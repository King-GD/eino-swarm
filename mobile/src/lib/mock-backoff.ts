import type { Step } from "./mock-turn"

/** Different roles retain their Trace receipts but share one chat cooldown. */
export function backoffHistory(): Step[] {
  const origin = (agentID: string, cooldown_id: string, wait_ms: number): Step => ({
    kind: "model_backoff", agentID, text: JSON.stringify({ scope: "origin", cooldown_id, wait_ms }),
  })
  const candidate = (code: string, wait_ms: number, detail?: string, last_failure?: { code: string; detail?: string }): Step => ({
    kind: "model_backoff", agentID: "schedule-answer-policy",
    text: JSON.stringify({ scope: "schedule_answer", candidate_id: detail === "unavailable" ? "private-answer-previous" : "private-answer", code, wait_ms, detail, last_failure }),
  })
  return [
    { kind: "user_message", text: "Continue the assigned work." },
    origin("manager", "service:1", 5000),
    origin("worker-1", "service:1", 4000),
    origin("worker-2", "service:1", 0),
    origin("manager", "service:2", 10000),
    candidate("classification_unavailable", 5000),
    candidate("classification_invalid", 10000, "json"),
    candidate("classification_deferred", 0, "attempts", { code: "classification_invalid", detail: "scope_quote" }),
    candidate("classification_deferred", 0, "unavailable", { code: "classification_unavailable" }),
  ]
}

export function invalidAnswerHistory(): Step[] {
  const turnID = "completed-inspection"
  const candidate = { scope: "schedule_answer", candidate_id: "private-answer" }
  const failure = { code: "classification_invalid", detail: "scope_quote" }
  const receipt = (body: object): Step => ({
    kind: "model_backoff", turnID, agentID: "schedule-answer-policy", text: JSON.stringify({ ...candidate, ...body }),
  })
  return [
    { kind: "user_message", turnID, text: "Inspect the task state." },
    ...[5_000, 10_000, 0].map((wait_ms, index) => receipt({ ...failure, attempt: index + 1, wait_ms })),
    receipt({ code: "classification_deferred", detail: "invalid", attempt: 3, wait_ms: 0, last_failure: failure }),
    { kind: "agent_message", turnID, agentID: "manager", text: "The inspection is complete." },
    { kind: "done", turnID },
  ]
}


export function recoveredAnswerHistory(): Step[] {
  const turnID = "recovered-verification"
  const receipt = (code: string, wait_ms: number): Step => ({
    kind: "model_backoff", turnID, agentID: "schedule-answer-policy",
    text: JSON.stringify({ scope: "schedule_answer", candidate_id: "private-answer", code, wait_ms, attempt: 1 }),
  })
  return [
    { kind: "user_message", turnID, text: "Inspect the task state." },
    receipt("classification_unavailable", 5000),
    receipt("classification_recovered", 0),
    { kind: "agent_message", turnID, agentID: "manager", text: "The inspection is complete." },
    { kind: "done", turnID },
  ]
}
