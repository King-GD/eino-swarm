import { describe, expect, it } from "vitest"
import { collapseLiveEvents, emptyTranscript, reduceEvent, reduceEvents, type TranscriptState } from "./transcript"
import type { SwarmEvent } from "./types"

function event(partial: Partial<SwarmEvent> & Pick<SwarmEvent, "kind" | "seq">): SwarmEvent {
  return {
    thread_id: "thread",
    turn_id: "turn",
    agent_id: "manager",
    text: "",
    created_at: new Date(1700000000000 + partial.seq * 1000).toISOString(),
    ...partial,
  }
}

function fold(events: SwarmEvent[]): TranscriptState {
  return events.reduce((state, ev) => reduceEvent(state, ev), emptyTranscript())
}

function cloud(seq: number, id: string, status: string): SwarmEvent {
  return event({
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

describe("hosted-tool thinking segments", () => {
  // Collapse, reload and a second device all replay the stored rows. Those
  // rows share one output identity, so the segment is what keeps later
  // thinking from folding back into the first thought.
  it("keeps thinking, each hosted-tool batch and the answer in causal order", () => {
    const live = [
      event({ kind: "reasoning_delta", seq: 0, message_id: "output", reasoning_segment: 0, text: "Need the first lookup." }),
      event({ kind: "reasoning", seq: 2, message_id: "output", reasoning_segment: 0, text: "Need the first lookup." }),
      cloud(3, "lookup-a", "started"),
      cloud(4, "lookup-a", "completed"),
      event({ kind: "reasoning_delta", seq: 0, message_id: "output", reasoning_segment: 1, text: "Need a second lookup." }),
      event({ kind: "reasoning", seq: 6, message_id: "output", reasoning_segment: 1, text: "Need a second lookup." }),
      cloud(7, "lookup-b", "started"),
      cloud(8, "lookup-b", "completed"),
      event({ kind: "reasoning_delta", seq: 0, message_id: "output", reasoning_segment: 2, text: "Ready to answer." }),
      event({ kind: "reasoning", seq: 10, message_id: "output", reasoning_segment: 2, text: "Ready to answer." }),
      event({ kind: "agent_message", seq: 11, message_id: "output", text: "The fixture is available." }),
    ]
    const history = live.filter((row) => row.seq > 0)
    for (const state of [fold(live), fold(history), reduceEvents(emptyTranscript(), collapseLiveEvents(live))]) {
      const blocks = state.agents.manager.blocks.filter((block) => !block.quiet && (block.kind === "reasoning" || block.kind === "notice" || block.kind === "answer"))
      expect(blocks.map((block) => [block.kind, block.text])).toEqual([
        ["reasoning", "Need the first lookup."],
        ["notice", expect.any(String)],
        ["reasoning", "Need a second lookup."],
        ["notice", expect.any(String)],
        ["reasoning", "Ready to answer."],
        ["answer", "The fixture is available."],
      ])
      expect(blocks.filter((block) => block.kind === "reasoning").map((block) => block.messageId)).toEqual(["output", "output", "output"])
    }
  })

  it("does not let a later hosted-tool thought rewrite the first collapsed block", () => {
    const state = fold([
      event({ kind: "reasoning", seq: 1, message_id: "output", reasoning_segment: 0, text: "Need the first lookup." }),
      cloud(2, "lookup-a", "started"),
      event({ kind: "reasoning_delta", seq: 0, message_id: "output", reasoning_segment: 1, text: "Need a second lookup." }),
    ])
    const thoughts = state.agents.manager.blocks.filter((block) => block.kind === "reasoning")
    expect(thoughts).toHaveLength(2)
    expect(thoughts[0]).toMatchObject({ text: "Need the first lookup.", streaming: false })
    expect(thoughts[1]).toMatchObject({ text: "Need a second lookup.", streaming: true })
  })

  it("still merges an unsegmented historical thought that reused one output identity", () => {
    const state = fold([
      event({ kind: "reasoning", seq: 1, message_id: "legacy", text: "Need the first lookup." }),
      cloud(2, "lookup-a", "started"),
      event({ kind: "reasoning", seq: 3, message_id: "legacy", text: "Need the first lookup.Need a second lookup." }),
    ])
    const thoughts = state.agents.manager.blocks.filter((block) => block.kind === "reasoning")
    expect(thoughts).toHaveLength(1)
    expect(thoughts[0].text).toBe("Need the first lookup.Need a second lookup.")
  })

  it("still extends one worker checkpoint across manager turns", () => {
    const state = fold([
      event({ kind: "reasoning", seq: 2, agent_id: "reader-1", message_id: "output-a", text: "Inspect" }),
      event({ kind: "reasoning_delta", seq: 0, agent_id: "reader-1", turn_id: "check-2", message_id: "output-a", text: "Inspect more" }),
    ])
    expect(state.agents["reader-1"].blocks).toHaveLength(1)
    expect(state.agents["reader-1"].blocks[0]).toMatchObject({ text: "Inspect more", streaming: true, seq: 2 })
  })

  it("replaces a later hosted-tool segment checkpoint without rewriting the first thought", () => {
    const state = fold([
      event({ kind: "reasoning", seq: 2, agent_id: "reader-1", message_id: "output", reasoning_segment: 0, text: "A" }),
      cloud(3, "lookup-a", "started"),
      event({ kind: "reasoning", seq: 4, agent_id: "reader-1", message_id: "output", reasoning_segment: 1, text: "B" }),
      event({ kind: "reasoning", seq: 6, agent_id: "reader-1", turn_id: "check-2", message_id: "output", reasoning_segment: 1, text: "BC" }),
    ])
    const thoughts = state.agents["reader-1"].blocks.filter((block) => block.kind === "reasoning")
    expect(thoughts.map((block) => [block.text, block.reasoningSegment])).toEqual([["A", 0], ["BC", 1]])
  })

  it("seals every thinking segment when that output is interrupted", () => {
    const state = fold([
      event({ kind: "reasoning", seq: 1, message_id: "output", reasoning_segment: 0, text: "Need the first lookup." }),
      cloud(2, "lookup-a", "started"),
      event({ kind: "reasoning_delta", seq: 0, message_id: "output", reasoning_segment: 1, text: "Need a second lookup." }),
      event({
        kind: "generation_interrupted",
        seq: 4,
        message_id: "output",
        text: JSON.stringify({ reason: "engine_restart", detail: "handoff", recovery: "pending" }),
      }),
    ])
    const thoughts = state.agents.manager.blocks.filter((block) => block.kind === "reasoning")
    expect(thoughts.map((block) => block.streaming)).toEqual([false, false])
  })
})
