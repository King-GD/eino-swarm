import { expect, it } from "vitest"
import { setLocale } from "./i18n"
import { applyEvent, managerBlocks, phoneAgents } from "./transcript"

it("keeps an external message when a quiet check hides its own activity", () => {
  setLocale("en")
  const base = { thread_id: "receiver", turn_id: "check", agent_id: "manager", created_at: "2026-01-01T00:00:00Z" }
  const peer = { ...base, kind: "task_message", seq: 2, source_thread_id: "other", source_turn_id: "sent", text: "request" }
  const done = { ...base, kind: "done", seq: 3, text: "", schedule_quiet: true }
  for (const events of [[peer, done], [done, peer]]) {
    let blocks = applyEvent([], { ...base, kind: "schedule_fired", seq: 1, text: "" })
    for (const ev of events) blocks = applyEvent(blocks, ev)
    expect(managerBlocks(blocks).map((b) => b.text)).toEqual(["Peer task other: request"])
    expect(managerBlocks(blocks)[0].peerTask).toEqual({ threadId: "other", turnId: "sent", body: "request" })
    expect(phoneAgents(blocks)).toEqual([])
  }
})

it("shows a peer notice with its source without making a human message or worker", () => {
  setLocale("zh")
  const blocks = applyEvent([], { thread_id: "receiver", seq: 1, kind: "task_message", agent_id: "manager",
    source_thread_id: "peer", source_turn_id: "source", text: "等待回复", created_at: "2026-01-01T00:00:00Z" })
  expect(blocks.map((b) => b.kind)).toEqual(["notice"])
  expect(blocks[0].text).toBe("协作任务 peer：等待回复")
  expect(phoneAgents(blocks)).toEqual([])
  expect(applyEvent(blocks, { thread_id: "receiver", seq: 1, kind: "task_message", agent_id: "manager", source_thread_id: "peer", text: "等待回复", created_at: "2026-01-01T00:00:00Z" })).toHaveLength(1)
  setLocale("en")
})
