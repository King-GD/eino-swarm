import type { Step } from "./mock-turn"

/** Retained history describes an old interrupted output and a distinct live
 *  generation owned by the same worker. No finished receipt is fabricated. */
export function generationHistory(): Step[] {
  const first = "generation-before-restart"
  const cause = { reason: "engine_restart", detail: "", recovery: "pending" }
  return [
    { kind: "user_message", text: "Continue the assigned work." },
    { kind: "spawned", agentID: "worker-1", role: "worker" },
    { kind: "reasoning", agentID: "worker-1", messageID: first, text: "Interrupted thought before restart." },
    { kind: "generation_interrupted", agentID: "worker-1", messageID: first, text: JSON.stringify(cause) },
    { kind: "generation_recovered", agentID: "worker-1", messageID: first, text: JSON.stringify({ ...cause, recovery: "recovered" }) },
    { kind: "reasoning", agentID: "worker-1", messageID: "generation-after-restart", text: "New thought after recovery." },
  ]
}

export function modelFailureHistory(history: "model-read-timeout" | "model-response-error" | "scheduled-tool-prose" | "scheduled-preamble"): Step[] {
  if (history === "scheduled-preamble") {
    return [
      { kind: "schedule_fired", agentID: "manager" },
      { kind: "error", agentID: "manager", err: "scheduled_preamble_only: The scheduled response only announced work and gave no result. This recurring check is paused after 3 consecutive incomplete replies. Review the task or model and resume the schedule." },
    ]
  }
  if (history === "scheduled-tool-prose") {
    return [
      { kind: "schedule_fired", agentID: "manager" },
      { kind: "model_retry", agentID: "manager", text: JSON.stringify({ attempt: 1, cap: 1, reason: "scheduled_tool_prose" }) },
      { kind: "error", agentID: "manager", err: "the model printed a tool call as text again, so that call did not run" },
    ]
  }
  const readTimeout = history === "model-read-timeout"
  const reason = readTimeout ? "model_read_timeout" : "model_response_invalid"
  const error = readTimeout ? "model response read timed out" : "the model service returned a response that could not be decoded"
  const interrupted: Step[] = readTimeout ? [
    { kind: "reasoning", agentID: "manager", messageID: "partial", text: "Reviewing the available findings." },
    { kind: "generation_interrupted", agentID: "manager", messageID: "partial", text: JSON.stringify({ reason: "model_error", recovery: "none", detail: error }) },
  ] : []
  return [
    ...interrupted,
    { kind: "model_retry", agentID: "manager", text: JSON.stringify({ attempt: 1, cap: 2, reason }) },
    { kind: "model_retry", agentID: "manager", text: JSON.stringify({ attempt: 2, cap: 2, reason }) },
    { kind: "error", agentID: "manager", err: error },
    { kind: "done" },
  ]
}

const blockedErrors = {
  "model-request-blocked": "model_request_blocked",
  "legacy-model-request-blocked": "model API request failed: HTTP 403 Forbidden: Request blocked by the integration security guard.",
  "filtered-error": "model API request failed: the model response was stopped by content filtering",
  "filtered-incomplete": "the model service stopped the response because of content filtering",
}

export function blockedHistory(history: keyof typeof blockedErrors): Step[] {
  const error = blockedErrors[history]
  const turnID = "blocked-turn"
  const legacy = history !== "model-request-blocked"
  return [
    { kind: "user_message", turnID, text: "Perform the requested check" },
    { kind: "generation_interrupted", turnID, agentID: "manager", messageID: "blocked", text: JSON.stringify({ reason: legacy ? "model_error" : error, detail: legacy ? error : "", recovery: "none" }) },
    { kind: "error", turnID, agentID: "manager", err: error },
  ]
}
