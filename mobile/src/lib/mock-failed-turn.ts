import type { MockHost } from "./mock-link"
import type { MockThread } from "./mock-threads"
import type { Step } from "./mock-turn"
import { PROTOCOL_V, type RemoteRequest, type RemoteResponse } from "./rpc"

const turnId = "failed-check"

export const mockFailedTurnHistory: Step[] = [
  { kind: "user_message", turnID: "older-check", text: "Check the earlier snapshot." },
  { kind: "error", turnID: "older-check", agentID: "manager", err: "Earlier model failure." },
  { kind: "user_message", turnID: turnId, text: "Verify the latest observation." },
  { kind: "agent_message", turnID: turnId, agentID: "manager", text: "The inspection result was saved." },
  { kind: "model_retry", turnID: turnId, agentID: "manager", text: JSON.stringify({ reason: "model_unavailable" }) },
  { kind: "model_backoff", turnID: turnId, agentID: "manager", text: JSON.stringify({ scope: "origin", wait_ms: 5000 }) },
  { kind: "generation_interrupted", turnID: turnId, agentID: "manager", messageID: "attempt", text: JSON.stringify({ reason: "model_error", detail: "HTTP 502 Bad Gateway" }) },
  { kind: "error", turnID: turnId, agentID: "manager", err: "The model connection closed." },
]

export function mockRetryableTurn(th: MockThread) {
  const terminal = th.events.at(-1)
  return !th.running && terminal?.kind === "error" && terminal.turn_id === turnId ? turnId : undefined
}

export function mockRetryFailed(host: MockHost, th: MockThread | undefined, req: Pick<RemoteRequest, "expected_turn_id">, id: string): RemoteResponse {
  if (!th || mockRetryableTurn(th) !== turnId || req.expected_turn_id !== turnId) {
    return { v: PROTOCOL_V, id, ok: false, code: "no_failed_turn" }
  }
  th.running = true
  host.later(() => {
    host.push(th, { kind: "failure_continued", agentID: "manager", turnID: turnId, text: "Continuing from the failed step." })
    host.push(th, { kind: "agent_message", agentID: "manager", turnID: turnId, text: "The observation is confirmed." })
    host.settle(th)
    host.push(th, { kind: "done", agentID: "manager", turnID: turnId })
  }, 250)
  return { v: PROTOCOL_V, id, ok: true, turn_id: turnId }
}
