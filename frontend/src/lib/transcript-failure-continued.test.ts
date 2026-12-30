import { describe, expect, it } from "vitest"

import { emptyTranscript, reduceEvents, resumeFailedTurnTranscript } from "./transcript"
import type { SwarmEvent } from "./types"

const continued = "Continuing from the failed step."

function event(seq: number, kind: string, extra: Partial<SwarmEvent> = {}): SwarmEvent {
  return {
    thread_id: "thread", turn_id: "turn", agent_id: "manager", seq, kind,
    created_at: `2026-01-01T00:00:${String(seq).padStart(2, "0")}Z`, ...extra,
  }
}

function generation(seq: number, messageId: string, detail: string): SwarmEvent {
  return event(seq, "generation_interrupted", {
    message_id: messageId,
    text: JSON.stringify({ reason: "model_error", detail, recovery: "recovered" }),
  })
}

describe("failure continuation", () => {
  it("hides that turn's error and keeps the tool progress already shown", () => {
    const before = reduceEvents(emptyTranscript(), [
      event(1, "error", { turn_id: "older", err: "An older failure." }),
      event(2, "user_message", { text: "Inspect the assigned work." }),
      event(3, "tool_call", { tool_call_id: "call-1", text: "exec({\"command\":\"printf ok\"})" }),
      event(4, "tool_result", { tool_call_id: "call-1", text: "committed receipt" }),
      event(5, "error", { err: "The service refused the request." }),
    ])
    const next = reduceEvents(before, [
      event(6, "failure_continued", { text: continued }),
    ])
    const blocks = next.agents.manager.blocks
    expect(blocks.some((block) => block.kind === "error" && block.turnId === "turn")).toBe(false)
    expect(blocks.some((block) => block.kind === "error" && block.text === "An older failure.")).toBe(true)
    expect(blocks.some((block) => block.kind === "tool" && block.tool?.result === "committed receipt" && block.tool.pending !== true)).toBe(true)
    expect(blocks.some((block) => block.kind === "user" && block.text === "Inspect the assigned work.")).toBe(true)
    expect(blocks.filter((block) => block.kind === "notice" && block.text === continued)).toHaveLength(1)
    expect(next.running).toBe(true)
    expect(next.turns.find((turn) => turn.id === "turn")?.status).toBe("running")
  })

  it("clears the model retries and cooldown only for the continued turn", () => {
    const retry = { text: JSON.stringify({ reason: "model_unavailable" }) }
    const before = reduceEvents(emptyTranscript(), [
      event(1, "model_retry", { ...retry, turn_id: "older" }),
      event(2, "model_retry", retry),
      event(3, "model_backoff", { text: JSON.stringify({ wait_ms: 5000 }) }),
      event(4, "error", { err: "HTTP 502 Bad Gateway" }),
    ])
    expect(before.agents.manager.blocks).toHaveLength(4)
    const after = reduceEvents(before, [event(5, "failure_continued", { text: continued })])
    expect(after.agents.manager.blocks.map(b => b.seq)).toEqual([1, 5])
  })

  it("keeps a new cooldown when the retry acknowledgement arrives after the stream", () => {
    const live = reduceEvents(emptyTranscript(), [
      event(1, "error", { err: "HTTP 502" }),
      event(2, "failure_continued", { text: continued }),
      event(3, "model_backoff", { text: JSON.stringify({ wait_ms: 5000 }) }),
    ])
    expect(resumeFailedTurnTranscript(live, "turn").agents.manager.blocks.map(b => b.seq)).toEqual([2, 3])
  })

  // Retry must replace the failed chat segment. Keeping prior error cards,
  // generation receipts and continue notices stacks a trail of the same
  // failure after each click (Issue #209).
  it("replaces prior error, generation and continue traces on each retry", () => {
    let state = reduceEvents(emptyTranscript(), [
      event(1, "user_message", { text: "Inspect the assigned work." }),
      event(2, "agent_message", { text: "Partial findings before the failure.", message_id: "answer-1" }),
      generation(3, "answer-1", "Gateway request logging is temporarily unavailable."),
      event(4, "error", { err: "Gateway request logging is temporarily unavailable. The request outcome is unknown." }),
    ])
    state = reduceEvents(state, [event(5, "failure_continued", { text: continued })])
    state = reduceEvents(state, [
      generation(6, "answer-2", "Gateway request logging is temporarily unavailable."),
      event(7, "error", { err: "Gateway request logging is temporarily unavailable. The request outcome is unknown." }),
    ])
    state = reduceEvents(state, [event(8, "failure_continued", { text: continued })])
    state = reduceEvents(state, [
      generation(9, "answer-3", "Gateway request logging is temporarily unavailable."),
      event(10, "error", { err: "Gateway request logging is temporarily unavailable. The request outcome is unknown." }),
    ])

    const blocks = state.agents.manager.blocks
    expect(blocks.filter((block) => block.kind === "error" && block.turnId === "turn")).toHaveLength(1)
    expect(blocks.filter((block) => block.kind === "notice" && block.text === continued)).toHaveLength(1)
    expect(blocks.filter((block) => block.generation && block.turnId === "turn")).toHaveLength(1)
    expect(blocks.some((block) => block.kind === "answer" && block.text === "Partial findings before the failure.")).toBe(true)

    const resumed = reduceEvents(state, [event(11, "failure_continued", { text: continued })])
    const after = resumed.agents.manager.blocks
    expect(after.some((block) => block.kind === "error" && block.turnId === "turn")).toBe(false)
    expect(after.filter((block) => block.kind === "notice" && block.text === continued)).toHaveLength(1)
    expect(after.some((block) => block.generation && block.turnId === "turn")).toBe(false)
    expect(after.some((block) => block.kind === "answer" && block.text === "Partial findings before the failure.")).toBe(true)
  })

  it("marks pre-retry answers as priorAttempt across HTTP-first, SSE-first, early new delta, duplicate and truncated replay without misclassifying new output", () => {
    const failed = reduceEvents(emptyTranscript(), [
      event(1, "user_message", { text: "Long analysis." }),
      event(0, "delta", { message_id: "m1", text: "Interrupted draft" }),
      generation(2, "m1", "stream reset"),
      event(3, "error", { err: "stream reset" }),
    ])

    // HTTP-first: resumeFailedTurnTranscript marks m1; even if new delta m2 arrives
    // before SSE failure_continued, m2 is not misclassified as priorAttempt.
    let httpFirst = resumeFailedTurnTranscript(failed, "turn")
    expect(httpFirst.agents.manager.blocks.find((b) => b.messageId === "m1")?.priorAttempt).toBe(true)
    httpFirst = reduceEvents(httpFirst, [
      event(0, "delta", { message_id: "m2", text: "Fresh retry answer" }),
      event(4, "failure_continued", { text: continued }),
    ])
    expect(httpFirst.agents.manager.blocks.find((b) => b.messageId === "m1")?.priorAttempt).toBe(true)
    expect(httpFirst.agents.manager.blocks.find((b) => b.messageId === "m2")?.priorAttempt).toBeUndefined()

    // SSE-first + new answer + late HTTP + duplicate failure_continued
    let sseFirst = reduceEvents(failed, [
      event(4, "failure_continued", { text: continued }),
      event(5, "agent_message", { message_id: "m2", text: "Recovered answer" }),
    ])
    sseFirst = resumeFailedTurnTranscript(sseFirst, "turn")
    sseFirst = reduceEvents(sseFirst, [event(4, "failure_continued", { text: continued })])
    expect(sseFirst.agents.manager.blocks.find((b) => b.messageId === "m1")?.priorAttempt).toBe(true)
    expect(sseFirst.agents.manager.blocks.find((b) => b.messageId === "m2")?.priorAttempt).toBeUndefined()

    // Truncated replay without the earlier error row still marks pre-continuation seq answers
    const truncated = reduceEvents(emptyTranscript(), [
      event(2, "agent_message", { message_id: "m1", text: "Old answer" }),
      event(5, "failure_continued", { text: continued }),
    ])
    expect(truncated.agents.manager.blocks.find((b) => b.messageId === "m1")?.priorAttempt).toBe(true)
  })
})
