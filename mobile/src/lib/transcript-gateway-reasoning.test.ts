import { describe, expect, it } from "vitest"

import { applyEvent, foldPhoneItems, type CompactBlock } from "./transcript"
import type { RemoteEvent } from "./rpc"

function ev(partial: Partial<RemoteEvent> & Pick<RemoteEvent, "kind" | "seq">): RemoteEvent {
  return {
    thread_id: "thread",
    turn_id: "turn",
    text: "",
    created_at: "2026-01-01T00:00:00Z",
    ...partial,
  }
}

function cloud(seq: number, id: string, status: string): RemoteEvent {
  return ev({
    kind: "builtin_tool",
    seq,
    text: JSON.stringify({
      type: "aigateway.tool",
      request_id: "req",
      id,
      tool_name: "inventory_lookup",
      status,
    }),
  })
}

function fold(events: RemoteEvent[]): CompactBlock[] {
  return events.reduce<CompactBlock[]>(applyEvent, [])
}

describe("phone hosted-tool thinking segments", () => {
  it("replays thinking between hosted-tool batches on live and stored history", () => {
    const live = [
      ev({ kind: "reasoning_delta", seq: 0, message_id: "output", reasoning_segment: 0, text: "Need the first lookup." }),
      ev({ kind: "reasoning", seq: 2, message_id: "output", reasoning_segment: 0, text: "Need the first lookup." }),
      cloud(3, "lookup-a", "started"),
      cloud(4, "lookup-a", "completed"),
      ev({ kind: "reasoning_delta", seq: 0, message_id: "output", reasoning_segment: 1, text: "Need a second lookup." }),
      ev({ kind: "reasoning", seq: 6, message_id: "output", reasoning_segment: 1, text: "Need a second lookup." }),
      cloud(7, "lookup-b", "started"),
      cloud(8, "lookup-b", "completed"),
      ev({ kind: "reasoning", seq: 10, message_id: "output", reasoning_segment: 2, text: "Ready to answer." }),
      ev({ kind: "agent_message", seq: 11, message_id: "output", text: "The fixture is available." }),
    ]
    for (const events of [live, live.filter((row) => row.seq > 0)]) {
      const rows = foldPhoneItems(fold(events)).flatMap((item) => item.type === "work" ? item.blocks : [item.block])
      expect(rows.map((row) => [row.kind, row.kind === "tool" ? row.toolName : row.text])).toEqual([
        ["reasoning", "Need the first lookup."],
        ["tool", "inventory_lookup"],
        ["reasoning", "Need a second lookup."],
        ["tool", "inventory_lookup"],
        ["reasoning", "Ready to answer."],
        ["answer", "The fixture is available."],
      ])
    }
  })

  it("keeps an older unsegmented hosted-tool thought as one block", () => {
    const rows = fold([
      ev({ kind: "reasoning", seq: 1, message_id: "legacy", text: "Need the first lookup." }),
      cloud(2, "lookup-a", "started"),
      ev({ kind: "reasoning", seq: 3, message_id: "legacy", text: "Need the first lookup.Need a second lookup." }),
    ])
    expect(rows.filter((row) => row.kind === "reasoning").map((row) => row.text)).toEqual([
      "Need the first lookup.Need a second lookup.",
    ])
  })

  it("still updates one worker checkpoint that kept its output identity", () => {
    const rows = fold([
      ev({ kind: "reasoning", seq: 2, agent_id: "worker", message_id: "output-a", text: "Inspect" }),
      ev({ kind: "reasoning_delta", seq: 0, agent_id: "worker", message_id: "output-a", text: "Inspect more" }),
    ])
    expect(rows.filter((row) => row.kind === "reasoning")).toHaveLength(1)
    expect(rows.find((row) => row.kind === "reasoning")).toMatchObject({ text: "Inspect more", streaming: true })
  })

  it("replaces a later hosted-tool segment checkpoint without rewriting the first thought", () => {
    const rows = fold([
      ev({ kind: "reasoning", seq: 2, agent_id: "worker", message_id: "output", reasoning_segment: 0, text: "A" }),
      cloud(3, "lookup-a", "started"),
      ev({ kind: "reasoning", seq: 4, agent_id: "worker", message_id: "output", reasoning_segment: 1, text: "B" }),
      ev({ kind: "reasoning", seq: 6, agent_id: "worker", turn_id: "check-2", message_id: "output", reasoning_segment: 1, text: "BC" }),
    ])
    expect(rows.filter((row) => row.kind === "reasoning").map((row) => [row.text, row.reasoningSegment])).toEqual([["A", 0], ["BC", 1]])
  })
})
