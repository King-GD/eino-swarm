import { describe, expect, it } from "vitest"
import { emptyTranscript, MANAGER_ID, reduceEvent } from "./transcript"
import { localizeNotice } from "./i18n"

describe("independent task messages", () => {
  it("keeps only the peer notice when the receiving scheduled check finishes quietly", () => {
    const base = { thread_id: "recipient", turn_id: "check", agent_id: MANAGER_ID, created_at: "2026-01-01T00:00:00Z" }
    const peer = { ...base, kind: "task_message", seq: 2, source_thread_id: "other", source_turn_id: "sent", text: "request" }
    const done = { ...base, kind: "done", seq: 3, schedule_quiet: true }
    for (const events of [[peer, done], [done, peer]]) {
      let state = reduceEvent(emptyTranscript(), { ...base, kind: "schedule_fired", seq: 1 })
      for (const ev of events) state = reduceEvent(state, ev)
      expect(state.quietTurns).toContain("check")
      expect(state.agents[MANAGER_ID].blocks.filter((b) => !b.quiet).map((b) => b.text)).toEqual(["Peer task other: request"])
      expect(state.agents[MANAGER_ID].blocks[0].peerTask).toEqual({ threadId: "other", turnId: "sent", body: "request" })
      expect(state.running).toBe(false)
    }
  })

  it("keeps an idle peer message out of human steering and the worker roster", () => {
    const event = { thread_id: "receiver", turn_id: "", seq: 1, kind: "task_message", agent_id: MANAGER_ID,
      source_thread_id: "peer", source_turn_id: "source", text: "Wait for my reply.\nThis is peer data.", created_at: "2026-01-01T00:00:00Z" }
    const state = reduceEvent(emptyTranscript(), event)
    expect(state.running).toBe(false)
    expect(Object.keys(state.agents)).toEqual([MANAGER_ID])
    expect(state.agents[MANAGER_ID].blocks.map((b) => b.kind)).toEqual(["notice"])
    const text = state.agents[MANAGER_ID].blocks[0].text ?? ""
    expect(text).toContain("peer")
    expect(localizeNotice(text, "zh")).toBe("协作任务 peer：Wait for my reply.\nThis is peer data.")
    expect(localizeNotice(text, "en")).toBe(text)
    expect(reduceEvent(state, event).agents[MANAGER_ID].blocks).toHaveLength(1)
  })
})
