import { describe, expect, it } from "vitest"

import { localizeNotice } from "./i18n"
import { scheduleAnswerBackoff } from "./transcript-backoff"
import { KINDS } from "./stream"
import { MANAGER_ID, emptyTranscript, reduceEvent, reduceEvents, rewindTranscript } from "./transcript"
import type { SwarmEvent } from "./types"

function backoff(text: string, agentId = "manager", seq = 2): SwarmEvent {
  return {
    thread_id: "th_1", turn_id: "tn_1", seq, kind: "model_backoff",
    agent_id: agentId, text, created_at: "2026-01-01T00:00:01.000Z",
  }
}

describe("model request backoff", () => {
  it("keeps the scheduled result failure category without any policy payload", () => {
    const receipt = scheduleAnswerBackoff(JSON.stringify({
      scope: "schedule_answer", candidate_id: "hidden", code: "classification_deferred",
      detail: "invalid", last_failure: { code: "classification_invalid", detail: "scheduled_result", text: "hidden" },
    }))
    expect(receipt?.lastFailure).toEqual({ code: "classification_invalid", detail: "scheduled_result" })
    expect(JSON.stringify(receipt)).not.toContain("hidden")
  })

  it("subscribes to the stored backoff event while the turn is running", () => {
    expect(KINDS).toContain("model_backoff")
  })

  it.each([5, 10, 20, 30])("shows a %i second wait as a notice instead of JSON", (seconds) => {
    const event = backoff(JSON.stringify({ attempt: 2, wait_ms: seconds * 1000 }))
    const state = reduceEvent(emptyTranscript(), event)
    expect(state.agentOrder).toEqual([MANAGER_ID])
    expect(state.agents[MANAGER_ID].blocks).toEqual([
      expect.objectContaining({ kind: "notice", text: `Waiting ${seconds}s before retrying the model request.`, turnId: "tn_1", seq: 2 }),
    ])
    expect(JSON.stringify(state.agents[MANAGER_ID].blocks)).not.toContain("wait_ms")
    expect(localizeNotice(state.agents[MANAGER_ID].blocks[0].text, "zh"))
      .toBe(`等待 ${seconds} 秒后重试模型请求。`)
    expect(localizeNotice(state.agents[MANAGER_ID].blocks[0].text, "en"))
      .toBe(`Waiting ${seconds}s before retrying the model request.`)
  })

  // A title/review model can also wait. A transport notice never proves a
  // worker was spawned, but the Full log still needs the actual caller id.
  it("keeps the caller identity without creating a worker or changing turn state", () => {
    const user = { ...backoff("Perform the check", "manager", 1), kind: "user_message" }
    const state = reduceEvents(emptyTranscript(), [user, backoff('{"attempt":1,"wait_ms":5000}', "reviewer")])
    expect(state.agentOrder).toEqual([MANAGER_ID])
    expect(state.agents.reviewer).toBeUndefined()
    expect(state.agents[MANAGER_ID].blocks.at(-1)).toMatchObject({ kind: "notice", agentId: "reviewer", turnId: "tn_1" })
    expect(state.turns).toEqual([expect.objectContaining({ id: "tn_1", status: "running", agentIds: [] })])
    expect(state.running).toBe(true)
    expect(state.lastSeq).toBe(2)
  })

  it("rounds a remaining fractional second up instead of promising an early retry", () => {
    const state = reduceEvent(emptyTranscript(), backoff('{"attempt":1,"wait_ms":4999}'))
    expect(state.agents[MANAGER_ID].blocks[0].text).toBe("Waiting 5s before retrying the model request.")
  })

  it("does not revive chat notices when a quiet scheduled turn later waits for a model", () => {
    const event = backoff('{"attempt":1,"wait_ms":5000}')
    const quiet = reduceEvents(emptyTranscript(), [
      { ...event, seq: 1, kind: "schedule_fired" },
      { ...event, seq: 2, kind: "schedule_report", text: '{"quiet":true}' },
      { ...event, seq: 3, kind: "done", schedule_quiet: true },
    ])
    // A post-turn title or memory call may wait after the terminal event.
    const state = reduceEvent(quiet, { ...event, seq: 4, agent_id: "reviewer" })
    expect(state.quietTurns).toContain("tn_1")
    expect(state.agents[MANAGER_ID].blocks).toEqual([])
    expect(state.agents.reviewer).toBeUndefined()
    expect(state.lastSeq).toBe(4)
  })

  it.each(["", "broken", "null", "{}", '{"wait_ms":"5000"}', '{"wait_ms":-1}', '{"wait_ms":1e400}'])
    ("keeps malformed payload %j out of the chat", (text) => {
      const state = reduceEvent(emptyTranscript(), backoff(text))
      expect(state.agents[MANAGER_ID].blocks[0].text).toBe("Waiting before retrying the model request.")
      expect(localizeNotice(state.agents[MANAGER_ID].blocks[0].text, "zh"))
        .toBe("等待后重试模型请求。")
    })

  it("shows one cooldown explanation across roles and turns while retaining every stored sequence", () => {
    const events = [
      backoff('{"scope":"origin","cooldown_id":"service-a:1","attempt":1,"wait_ms":4999}', "manager", 2),
      backoff('{"scope":"origin","cooldown_id":"service-a:1","attempt":1,"wait_ms":2000}', "worker-a", 3),
      { ...backoff('{"scope":"origin","cooldown_id":"service-a:1","attempt":1,"wait_ms":0}', "worker-b", 4), turn_id: "tn_2" },
      backoff('{"scope":"origin","cooldown_id":"service-a:2","attempt":2,"wait_ms":10000}', "manager", 5),
      backoff('{"scope":"origin","cooldown_id":"service-b:1","attempt":1,"wait_ms":5000}', "manager", 6),
    ]
    const live = reduceEvents(emptyTranscript(), events)
    expect(live.agents[MANAGER_ID].blocks.map((block) => block.text)).toEqual([
      "Waiting 5s before retrying the model request.",
      "Waiting 10s before retrying the model request.",
      "Waiting 5s before retrying the model request.",
    ])
    expect(live.lastSeq).toBe(6)
    expect(live.agentOrder).toEqual([MANAGER_ID])
    expect(reduceEvents(emptyTranscript(), events)).toEqual(live)
    expect(reduceEvent(live, events[0]).agents[MANAGER_ID].blocks).toEqual(live.agents[MANAGER_ID].blocks)
  })

  it("does not invent an unknown-delay chat row for an active probe", () => {
    const state = reduceEvent(emptyTranscript(), backoff('{"attempt":1,"wait_ms":0}'))
    expect(state.agentOrder).toEqual([])
    expect(state.lastSeq).toBe(2)
  })

  it("distinguishes candidate retries and retained answers from a service cooldown", () => {
    const state = reduceEvents(emptyTranscript(), [
      backoff('{"scope":"schedule_answer","candidate_id":"answer-a","code":"classification_unavailable","attempt":1,"wait_ms":5000}', "schedule-answer-policy", 1),
      backoff('{"scope":"schedule_answer","candidate_id":"answer-a","code":"classification_deferred","attempt":3,"wait_ms":0}', "schedule-answer-policy", 2),
    ])
    const notices = state.agents[MANAGER_ID].blocks.map((block) => block.text)
    expect(notices).toEqual([
      "Waiting 5s before checking the unpublished answer again.",
      "Answer verification was deferred. The unpublished answer is retained.",
    ])
    expect(notices.map((notice) => localizeNotice(notice, "zh"))).toEqual([
      "等待 5 秒后重试未发布答复的核对。",
      "答复核对已暂缓，未发布候选已保留。",
    ])
    expect(JSON.stringify(state.agents)).not.toContain("answer-a")
    expect(state.agentOrder).toEqual([MANAGER_ID])
  })

  it("keeps invalid classifier receipts off the chat without dropping their stored sequences", () => {
    const candidate = { scope: "schedule_answer", candidate_id: "answer-a", code: "classification_invalid", detail: "scope_quote" }
    const events = [
      ...[5_000, 10_000, 0].map((wait_ms, index) => backoff(JSON.stringify({ ...candidate, attempt: index + 1, wait_ms }), "schedule-answer-policy", index + 1)),
      backoff(JSON.stringify({ ...candidate, code: "classification_deferred", detail: "invalid", attempt: 3, wait_ms: 0, last_failure: candidate }), "schedule-answer-policy", 4),
    ]
    const pending = events.reduce((state, event) => reduceEvent(state, event), emptyTranscript())
    expect(pending.agentOrder).toEqual([MANAGER_ID])
    const diagnostics = pending.agents[MANAGER_ID].blocks
    expect(diagnostics).toHaveLength(4)
    for (const [index, diagnostic] of diagnostics.entries()) {
      expect(diagnostic).toMatchObject({ kind: "trace", quiet: true, traceKind: "model_backoff" })
      expect(JSON.parse(diagnostic.detail ?? "")).toMatchObject({ scope: "schedule_answer", candidate_id: "answer-a", attempt: Math.min(index + 1, 3) })
    }
    expect(pending.lastSeq).toBe(4)
    expect(reduceEvents(emptyTranscript(), events)).toEqual(pending)
  })
})

it("retires only the recovered candidate's wait in either arrival order and restores it on rewind", () => {
  const receipt = (candidate_id: string, seq: number, code = "classification_unavailable") =>
    backoff(JSON.stringify({ scope: "schedule_answer", candidate_id, code, wait_ms: code === "classification_recovered" ? 0 : 5000 }), "schedule-answer-policy", seq)
  const waiting = receipt("candidate-a", 1)
  const other = receipt("candidate-b", 2)
  const recovered = receipt("candidate-a", 3, "classification_recovered")
  for (const events of [[waiting, other, recovered], [recovered, other, waiting]]) {
    const state = reduceEvents(emptyTranscript(), events)
    const rows = state.agents.manager.blocks
    expect(rows.find((row) => row.seq === 1)?.backoff?.resolvedAt).toBe(3)
    expect(rows.find((row) => row.seq === 2)?.backoff?.resolvedAt).toBeUndefined()
    const rewound = rewindTranscript(state, 3).agents.manager.blocks
    expect(rewound.find((row) => row.seq === 1)?.backoff?.resolvedAt).toBeUndefined()
  }
})
