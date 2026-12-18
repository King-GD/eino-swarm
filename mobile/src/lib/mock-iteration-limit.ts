import type { RemoteEvent, RemoteRequest, RemoteResponse } from "./rpc"
import type { Step } from "./mock-turn"

const turnID = "iteration-turn"
const pauseID = "iteration-pause"
const refused = new WeakSet<object>()

type PausedThread = { running: boolean; events: RemoteEvent[] }

export function iterationLimitHistory(): Step[] {
  if (new URLSearchParams(location.search).get("verification") === "blocked") {
    return [
      { kind: "user_message", turnID, text: "Inspect the current workspace." },
      { kind: "model_backoff", agentID: "schedule-answer-policy", turnID, text: JSON.stringify({
        scope: "schedule_answer", code: "classification_deferred", candidate_id: "private-answer",
        detail: "security_guard", last_failure: { code: "classification_blocked", http_status: 403 }, attempt: 1, wait_ms: 0,
      }) },
      { kind: "max_iterations", turnID, text: JSON.stringify({
        reason: "classification_deferred", detail: "security_guard", limit: 1, extend_by: 2000, continue_pause_id: pauseID,
      }) },
    ]
  }
  return [
    { kind: "user_message", turnID, text: "Inspect the current workspace." },
    { kind: "max_iterations", turnID, text: JSON.stringify({ limit: 6, extend_by: 24, continue_pause_id: pauseID }) },
  ]
}

export function mockContinueStatus(thread: PausedThread): { awaiting_continue: boolean; continue_pause_id?: string } {
  const settled = { awaiting_continue: false }
  if (!thread.running) return settled
  const last = [...thread.events].reverse().find((event) =>
    (!event.agent_id || event.agent_id === "manager") &&
    ["max_iterations", "max_iterations_continued", "done", "error"].includes(event.kind))
  if (last?.kind !== "max_iterations") return settled
  try {
    const pause = JSON.parse(last.text)
    if (pause.reason === "workers_uncollected" && pause.automatic_resume === true) return settled
    return { awaiting_continue: true, continue_pause_id: pause.continue_pause_id }
  } catch { return settled }
}

export function iterationSnapshotOnly(thread: { id: string }): boolean {
  const params = new URLSearchParams(location.search)
  return thread.id === "t-live" && params.get("history") === "iteration-limit" && params.get("cap_snapshot") === "1"
}

export function mockContinueIteration<T extends PausedThread>(
  host: { push(thread: T, step: Step): void; settle(thread: T): void },
  thread: T | undefined,
  request: Pick<RemoteRequest, "continue" | "expected_turn_id" | "continue_pause_id">,
  id: string,
): RemoteResponse {
  const response: RemoteResponse = { v: 1, id, ok: false }
  if (!thread) return { ...response, code: "not_found", error: "no such thread" }
  if (typeof request.continue !== "boolean") return { ...response, code: "bad_request", error: "continue is required" }
  const status = mockContinueStatus(thread)
  if (!status.awaiting_continue) return { ...response, code: "idle", error: "continuation no longer awaited" }
  // The browser fixture requires the targeted fields for its modern pause so
  // a client that drops them cannot pass the interaction test by using legacy RPC.
  if (status.continue_pause_id && (request.expected_turn_id !== turnID || request.continue_pause_id !== status.continue_pause_id)) {
    return { ...response, code: "idle", error: "continuation does not match the current pause" }
  }
  if (new URLSearchParams(location.search).get("continuefail") === "1" && !refused.has(host)) {
    refused.add(host)
    return { ...response, code: "bad_request", error: "PC rejected continuation" }
  }
  if (request.continue) {
    host.push(thread, { kind: "max_iterations_continued", turnID, text: "continuing for another 24 tool rounds" })
    host.push(thread, { kind: "agent_message", turnID, text: "The paused turn resumed." })
  }
  host.settle(thread)
  host.push(thread, request.continue ? { kind: "done", turnID } : { kind: "error", turnID, err: "interrupted" })
  return { ...response, ok: true }
}
