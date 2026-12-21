import { expect, it } from "vitest"

import { applyEvent } from "./transcript"

// The PC's Earlier-page filter must use this same visible wire protocol.
it.each([
  "workers_uncollected", "graph_unrecorded", "schedule_claim_unverified", "scheduled_tool_prose", "context_overflow", "invalid_tool_json", "rate_limited",
  "model_unavailable", "model_response_invalid", "model_transport", "model_read_timeout", "model_idle",
])("renders the %s retry protocol reason as a phone notice", (reason) => {
  const blocks = applyEvent([], {
    thread_id: "thread", seq: 1, kind: "model_retry", created_at: "2026-01-01T00:00:00Z",
    text: JSON.stringify({ reason }),
  })
  expect(blocks).toHaveLength(1)
  expect(blocks[0].kind).toBe("notice")
  expect(blocks[0].text).not.toContain(reason)
})

it.each([
  '{"reason":"future_reason"}', '{"attempt":1}', '{"reason":', '{"reason":5}', "null", "legacy retry envelope",
])("keeps an invisible retry envelope out of the phone transcript: %s", (text) => {
  expect(applyEvent([], {
    thread_id: "thread", seq: 1, kind: "model_retry", created_at: "2026-01-01T00:00:00Z", text,
  })).toEqual([])
})

it("continues from the failed step without dropping the earlier phone blocks", () => {
  const failed = applyEvent(applyEvent([], {
    thread_id: "thread", turn_id: "turn", seq: 1, kind: "user_message", text: "Inspect the assigned work.", created_at: "2026-01-01T00:00:00Z",
  }), {
    thread_id: "thread", turn_id: "turn", seq: 2, kind: "error", err: "The service refused the request.", text: "", created_at: "2026-01-01T00:00:01Z",
  })
  const blocks = applyEvent(failed, {
    thread_id: "thread", turn_id: "turn", seq: 3, kind: "failure_continued", text: "Continuing from the failed step.", created_at: "2026-01-01T00:00:02Z",
  })
  expect(blocks.some((block) => block.kind === "error")).toBe(false)
  expect(blocks.some((block) => block.kind === "user" && block.text === "Inspect the assigned work.")).toBe(true)
  expect(blocks.some((block) => block.kind === "notice" && block.text === "Continuing from the failed step." && block.turnId === "turn")).toBe(true)
  expect(blocks.some((block) => block.kind === "turn_end")).toBe(true)
})

it("replaces prior phone error and continue traces instead of stacking them", () => {
  const continued = "Continuing from the failed step."
  let blocks = applyEvent([], {
    thread_id: "thread", turn_id: "turn", seq: 1, kind: "user_message", text: "Inspect the assigned work.", created_at: "2026-01-01T00:00:00Z",
  })
  blocks = applyEvent(blocks, {
    thread_id: "thread", turn_id: "turn", seq: 2, kind: "error", err: "first failure", text: "", created_at: "2026-01-01T00:00:01Z",
  })
  blocks = applyEvent(blocks, {
    thread_id: "thread", turn_id: "turn", seq: 3, kind: "failure_continued", text: continued, created_at: "2026-01-01T00:00:02Z",
  })
  blocks = applyEvent(blocks, {
    thread_id: "thread", turn_id: "turn", seq: 4, kind: "error", err: "second failure", text: "", created_at: "2026-01-01T00:00:03Z",
  })
  blocks = applyEvent(blocks, {
    thread_id: "thread", turn_id: "turn", seq: 5, kind: "failure_continued", text: continued, created_at: "2026-01-01T00:00:04Z",
  })
  expect(blocks.filter((block) => block.kind === "error")).toHaveLength(0)
  expect(blocks.filter((block) => block.kind === "notice" && block.text === continued)).toHaveLength(1)
  expect(blocks.some((block) => block.kind === "user" && block.text === "Inspect the assigned work.")).toBe(true)
})

it("removes the entire retry trail without moving a worker receipt or leaving stale rows", () => {
  const base = { thread_id: "thread", turn_id: "turn", created_at: "2026-01-01T00:00:00Z", text: "" }
  const blocks = [
    { kind: "model_retry", text: JSON.stringify({ reason: "model_unavailable" }) },
    { kind: "model_backoff", text: JSON.stringify({ wait_ms: 5000 }) },
    { kind: "agent_message", agent_id: "worker", text: "Saved." },
    { kind: "generation_interrupted", text: JSON.stringify({ reason: "model_error" }) },
    { kind: "error", err: "HTTP 502 Bad Gateway" },
    { kind: "failure_continued", text: "Continuing from the failed step." },
  ].map((row, i) => ({ ...base, ...row, seq: i + 1 })).reduce(applyEvent, [])
  expect(blocks.map(b => b.sourceSeq)).toEqual([3, 5, 6])
  expect(blocks[0].agentId).toBe("worker")
})
