import { fireEvent, render, screen, waitFor } from "@testing-library/react"
import { afterEach, beforeEach, describe, expect, it } from "vitest"

import { Transcript } from "./transcript"
import { mockAssistantRects, paint, resetScrollApp, setScrollBox } from "./transcript-follow-test-helpers"
import { reduceEvents } from "@/lib/transcript"
import type { SwarmEvent } from "@/lib/types"
import { applyTail, prependOlder, rememberStored, resetThreadHistory } from "@/store/thread-history"

const THREAD = "history-identity-test"

function ev(turnId: string, seq: number, kind: string, extra: Partial<SwarmEvent> = {}): SwarmEvent {
  return {
    thread_id: THREAD,
    turn_id: turnId,
    agent_id: "manager",
    seq,
    kind,
    text: "",
    created_at: `2026-12-31T03:00:${String(seq).padStart(2, "0")}Z`,
    ...extra,
  }
}

describe("Transcript bottom override across prependOlder rebuilds", () => {
  beforeEach(() => {
    resetThreadHistory()
    resetScrollApp(THREAD)
  })
  afterEach(() => {
    resetThreadHistory()
    resetScrollApp(undefined)
  })

  it.each([
    "bottom-then-prepend-identified",
    "bottom-then-prepend-no-message-id",
    "bottom-during-delta-no-message-id",
    "prepend-then-bottom",
    "same-turn-new-answer",
    "same-turn-new-unidentified-answer",
  ] as const)("preserves explicit bottom for the same rebuilt answer while anchoring genuinely new answers (%s)", async (mode) => {
    const withMsgId = mode !== "bottom-then-prepend-no-message-id" && mode !== "bottom-during-delta-no-message-id" && mode !== "same-turn-new-unidentified-answer"
    const msgExtra = withMsgId ? { message_id: "m1" } : {}
    let state = applyTail(THREAD, [ev("t1", 40, "user_message", { text: "Explain" })], [], {
      events: [],
      has_more: true,
      before: 40,
      seq: 40,
    })
    const view = render(<Transcript state={state} loaded onSelectAgent={() => {}} />)
    const root = screen.getByTestId("transcript")
    let m1Top = 600
    let m2Top = 2600
    setScrollBox(root, { clientHeight: 400, scrollHeight: 2400 })
    mockAssistantRects(root, (el) => {
      if (el.textContent?.includes("Second long answer")) return { top: m2Top, height: 1200 }
      if (el.textContent?.includes("Older reply")) return { top: 100, height: 300 }
      return { top: m1Top, height: 1200 }
    })

    const pushLive = (events: SwarmEvent[]) => {
      for (const item of events) {
        if (item.seq > 0) rememberStored(THREAD, item)
      }
      state = reduceEvents(state, events)
      view.rerender(<Transcript state={state} loaded onSelectAgent={() => {}} />)
    }
    const loadOlder = () => {
      m1Top = 1200
      setScrollBox(root, { clientHeight: 400, scrollHeight: 3000 })
      const rebuilt = prependOlder(
        THREAD,
        [
          ev("t0", 1, "user_message", { text: "Earlier" }),
          ev("t0", 2, "agent_message", { message_id: "m0", text: "Older reply" }),
          ev("t0", 3, "done", { text: "Older reply" }),
        ],
        state,
        { events: [], has_more: false, before: 1, seq: 40 },
      )
      expect(rebuilt).toBeDefined()
      state = rebuilt!
      view.rerender(<Transcript state={state} loaded onSelectAgent={() => {}} />)
    }

    await paint()
    pushLive([ev("t1", 0, "delta", { ...msgExtra, text: "First long answer", created_at: "2026-12-31T03:00:41.100Z" })])
    await paint()
    expect(root.scrollTop).toBe(600)

    if (mode === "bottom-during-delta-no-message-id") {
      fireEvent.click(screen.getByTestId("jump-to-latest"))
      await waitFor(() => expect(root.scrollTop).toBeGreaterThanOrEqual(2000))
      expect(screen.queryByTestId("jump-to-latest")).toBeNull()
    }

    pushLive([
      ev("t1", 41, "agent_message", { ...msgExtra, text: "First long answer", created_at: "2026-12-31T03:00:41.500Z" }),
      ...(mode === "same-turn-new-answer" || mode === "same-turn-new-unidentified-answer"
        ? []
        : [ev("t1", 42, "done", { text: "First long answer" })]),
    ])
    await paint()

    const beforeBlockId = state.agents.manager.blocks.find((b) => b.kind === "answer" && b.text === "First long answer")?.id

    if (mode === "prepend-then-bottom") {
      loadOlder()
      await paint()
      const afterBlockId = state.agents.manager.blocks.find((b) => b.kind === "answer" && b.text === "First long answer")?.id
      expect(afterBlockId).not.toBe(beforeBlockId)
      expect(root.scrollTop).toBe(1200)
      fireEvent.click(screen.getByTestId("jump-to-latest"))
      await waitFor(() => expect(root.scrollTop).toBeGreaterThanOrEqual(2600))
      expect(screen.queryByTestId("jump-to-latest")).toBeNull()
      return
    }

    if (mode !== "bottom-during-delta-no-message-id") {
      fireEvent.click(screen.getByTestId("jump-to-latest"))
      await waitFor(() => expect(root.scrollTop).toBeGreaterThanOrEqual(2000))
      expect(screen.queryByTestId("jump-to-latest")).toBeNull()
    }

    loadOlder()
    await paint()
    const afterBlockId = state.agents.manager.blocks.find((b) => b.kind === "answer" && b.text === "First long answer")?.id
    expect(afterBlockId).not.toBe(beforeBlockId)
    await waitFor(() => expect(root.scrollTop).toBeGreaterThanOrEqual(2600))
    expect(screen.queryByTestId("jump-to-latest")).toBeNull()

    if (mode === "same-turn-new-answer" || mode === "same-turn-new-unidentified-answer") {
      m2Top = 2600
      setScrollBox(root, { clientHeight: 400, scrollHeight: 4200 })
      const nextExtra = mode === "same-turn-new-answer" ? { message_id: "m2" } : {}
      pushLive([
        ev("t1", 43, "tool_call", { tool_call_id: "tc1", text: 'read({"file_path":"a.ts"})' }),
        ev("t1", 44, "tool_result", { tool_call_id: "tc1", text: "ok" }),
        ev("t1", 45, "agent_message", { ...nextExtra, text: "Second long answer" }),
        ev("t1", 46, "done", { text: "Second long answer" }),
      ])
      await paint()
      expect(root.scrollTop).toBe(2600)
      expect(screen.getByTestId("jump-to-latest")).toBeInTheDocument()
    }
  })
})
