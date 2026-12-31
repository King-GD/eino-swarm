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

describe("Transcript reopened running turn with active tool (r5105839479) and combinations", () => {
  beforeEach(() => {
    resetThreadHistory()
    resetScrollApp(THREAD)
  })
  afterEach(() => {
    resetThreadHistory()
    resetScrollApp(undefined)
  })

  it.each([
    "tool-done-no-older-page",
    "tool-done-older-before-done",
    "tool-done-older-before-done-no-msg-id",
    "tool-done-older-after-done",
    "consecutive-tools-done",
    "tool-cancelled",
    "tool-done-new-answer-no-older-page",
    "tool-done-new-answer-with-older-page",
    "multi-answer-done-no-new",
    "multi-answer-done-new-m3",
  ] as const)("keeps settled reopened answer at bottom across tool completion while anchoring genuinely new answers (%s)", async (mode) => {
    const withMsgId = mode !== "tool-done-older-before-done-no-msg-id"
    const isMulti = mode === "multi-answer-done-no-new" || mode === "multi-answer-done-new-m3"
    const m1Extra = withMsgId ? { message_id: "m1" } : {}
    const initialEvents: SwarmEvent[] = isMulti
      ? [
          ev("t1", 40, "user_message", { text: "Run multi-step" }),
          ev("t1", 41, "agent_message", { message_id: "m1", text: "First interim answer" }),
          ev("t1", 42, "tool_call", { tool_call_id: "tc1", text: 'read({"file_path":"a.ts"})' }),
          ev("t1", 43, "tool_result", { tool_call_id: "tc1", text: "ok" }),
          ev("t1", 44, "agent_message", { message_id: "m2", text: "Second overflowing answer" }),
          ev("t1", 45, "tool_call", { tool_call_id: "tc2", text: 'read({"file_path":"b.ts"})' }),
        ]
      : [
          ev("t1", 40, "user_message", { text: "Run check" }),
          ev("t1", 41, "agent_message", { ...m1Extra, text: "First overflowing answer" }),
          ev("t1", 42, "tool_call", { tool_call_id: "tc1", text: 'read({"file_path":"a.ts"})' }),
        ]

    const hasMore = mode.includes("older")
    let state = applyTail(THREAD, initialEvents, [], {
      events: [],
      has_more: hasMore,
      before: 40,
      seq: isMulti ? 45 : 42,
    })
    const view = render(<Transcript state={state} loaded onSelectAgent={() => {}} />)
    const root = screen.getByTestId("transcript")
    let m1Top = 500
    let m2Top = 1800
    let m3Top = 3200
    let boxHeight = isMulti ? 3200 : 2200
    setScrollBox(root, { clientHeight: 400, scrollHeight: boxHeight })
    mockAssistantRects(root, (el) => {
      if (el.textContent?.includes("Third brand new answer")) return { top: m3Top, height: 1200 }
      if (el.textContent?.includes("Second overflowing answer") || el.textContent?.includes("New long answer")) {
        return { top: m2Top, height: 1200 }
      }
      if (el.textContent?.includes("Older reply")) return { top: 100, height: 300 }
      return { top: m1Top, height: 1200 }
    })

    const pushLive = (events: SwarmEvent[], nextHeight?: number) => {
      for (const item of events) {
        if (item.seq > 0) rememberStored(THREAD, item)
      }
      if (nextHeight) {
        boxHeight = nextHeight
        setScrollBox(root, { clientHeight: 400, scrollHeight: boxHeight })
      }
      state = reduceEvents(state, events)
      view.rerender(<Transcript state={state} loaded onSelectAgent={() => {}} />)
    }
    const loadOlder = () => {
      m1Top += 600
      m2Top += 600
      m3Top += 600
      boxHeight += 600
      setScrollBox(root, { clientHeight: 400, scrollHeight: boxHeight })
      const rebuilt = prependOlder(
        THREAD,
        [
          ev("t0", 1, "user_message", { text: "Earlier" }),
          ev("t0", 2, "agent_message", { message_id: "m0", text: "Older reply" }),
          ev("t0", 3, "done", { text: "Older reply" }),
        ],
        state,
        { events: [], has_more: false, before: 1, seq: isMulti ? 45 : 42 },
      )
      expect(rebuilt).toBeDefined()
      state = rebuilt!
      view.rerender(<Transcript state={state} loaded onSelectAgent={() => {}} />)
    }

    await paint()
    expect(root.scrollTop).toBeGreaterThanOrEqual(boxHeight - 400)
    expect(screen.queryByTestId("jump-to-latest")).toBeNull()

    if (mode === "tool-done-older-before-done" || mode === "tool-done-older-before-done-no-msg-id" || mode === "tool-done-new-answer-with-older-page") {
      loadOlder()
      await paint()
      expect(state.agents.manager.blocks.some((b) => b.text === "Older reply")).toBe(true)
      await waitFor(() => expect(root.scrollTop).toBeGreaterThanOrEqual(boxHeight - 400))
    }

    if (mode === "consecutive-tools-done") {
      pushLive([
        ev("t1", 43, "tool_result", { tool_call_id: "tc1", text: "ok1" }),
        ev("t1", 44, "tool_call", { tool_call_id: "tc2", text: 'read({"file_path":"b.ts"})' }),
      ], boxHeight + 100)
      await waitFor(() => expect(root.scrollTop).toBeGreaterThanOrEqual(boxHeight - 400))
      pushLive([
        ev("t1", 45, "tool_result", { tool_call_id: "tc2", text: "ok2" }),
        ev("t1", 46, "done", { text: "First overflowing answer" }),
      ])
      await paint()
      expect(root.scrollTop).toBeGreaterThanOrEqual(boxHeight - 400)
      expect(screen.queryByTestId("jump-to-latest")).toBeNull()
      return
    }

    if (mode === "tool-cancelled") {
      pushLive([
        ev("t1", 43, "tool_result", { tool_call_id: "tc1", text: "aborted" }),
        ev("t1", 44, "cancelled", { text: "cancelled" }),
      ])
      await paint()
      expect(root.scrollTop).toBeGreaterThanOrEqual(boxHeight - 400)
      expect(screen.queryByTestId("jump-to-latest")).toBeNull()
      return
    }

    if (mode === "tool-done-new-answer-no-older-page" || mode === "tool-done-new-answer-with-older-page") {
      m2Top = boxHeight - 200
      pushLive([
        ev("t1", 43, "tool_result", { tool_call_id: "tc1", text: "ok" }),
        ev("t1", 44, "agent_message", { message_id: "m2", text: "New long answer" }),
        ev("t1", 45, "done", { text: "New long answer" }),
      ], boxHeight + 1200)
      await paint()
      expect(root.scrollTop).toBe(m2Top)
      expect(screen.getByTestId("jump-to-latest")).toBeInTheDocument()
      return
    }

    if (mode === "multi-answer-done-new-m3") {
      m3Top = boxHeight - 200
      pushLive([
        ev("t1", 46, "tool_result", { tool_call_id: "tc2", text: "ok" }),
        ev("t1", 47, "agent_message", { message_id: "m3", text: "Third brand new answer" }),
        ev("t1", 48, "done", { text: "Third brand new answer" }),
      ], boxHeight + 1200)
      await paint()
      expect(root.scrollTop).toBe(m3Top)
      expect(screen.getByTestId("jump-to-latest")).toBeInTheDocument()
      return
    }

    if (mode === "multi-answer-done-no-new") {
      pushLive([
        ev("t1", 46, "tool_result", { tool_call_id: "tc2", text: "ok" }),
        ev("t1", 47, "done", { text: "Second overflowing answer" }),
      ])
      await paint()
      expect(root.scrollTop).toBeGreaterThanOrEqual(boxHeight - 400)
      expect(screen.queryByTestId("jump-to-latest")).toBeNull()
      return
    }

    pushLive([
      ev("t1", 43, "tool_result", { tool_call_id: "tc1", text: "ok" }),
      ev("t1", 44, "done", { text: "First overflowing answer" }),
    ])
    await paint()
    expect(root.scrollTop).toBeGreaterThanOrEqual(boxHeight - 400)
    expect(screen.queryByTestId("jump-to-latest")).toBeNull()

    if (mode === "tool-done-older-after-done") {
      loadOlder()
      expect(state.agents.manager.blocks.some((b) => b.text === "Older reply")).toBe(true)
      await waitFor(() => expect(root.scrollTop).toBeGreaterThanOrEqual(boxHeight - 400))
      expect(screen.queryByTestId("jump-to-latest")).toBeNull()
    }
  })

  it("re-anchors a reopened short streaming answer on overflow and anchors a retry new answer after a reopened priorAttempt", async () => {
    // Part A: reopened short streaming answer growing past viewport
    let state = applyTail(THREAD, [
      ev("t1", 1, "user_message", { text: "Stream short" }),
      ev("t1", 0, "delta", { message_id: "m1", text: "Short opening" }),
    ], [], { events: [], has_more: false, before: 1, seq: 1 })
    const view = render(<Transcript state={state} loaded onSelectAgent={() => {}} />)
    const root = screen.getByTestId("transcript")
    let height = 120
    setScrollBox(root, { clientHeight: 400, scrollHeight: 500 })
    mockAssistantRects(root, (el) => {
      if (el.textContent?.includes("Retry fresh answer")) return { top: 2000, height: 1200 }
      return { top: 300, height }
    })

    await paint()
    height = 1200
    setScrollBox(root, { clientHeight: 400, scrollHeight: 1600 })
    state = reduceEvents(state, [
      ev("t1", 0, "delta", { message_id: "m1", text: " now overflowing across the pane" }),
      ev("t1", 2, "agent_message", { message_id: "m1", text: "Short opening now overflowing across the pane" }),
      ev("t1", 3, "done", { text: "Short opening now overflowing across the pane" }),
    ])
    view.rerender(<Transcript state={state} loaded onSelectAgent={() => {}} />)
    await paint()
    expect(root.scrollTop).toBe(300)
    expect(screen.getByTestId("jump-to-latest")).toBeInTheDocument()

    // Part B: reopen failed turn after failure_continued (priorAttempt overflowing m1) -> retry emits new m2
    const threadB = "reopen-retry-test"
    resetScrollApp(threadB)
    let stateB = applyTail(threadB, [
      ev("t2", 10, "user_message", { thread_id: threadB, text: "Retry me" }),
      ev("t2", 11, "agent_message", { thread_id: threadB, message_id: "m_old", text: "Old failed overflowing answer" }),
      ev("t2", 12, "error", { thread_id: threadB, text: "network timeout" }),
      ev("t2", 13, "failure_continued", { thread_id: threadB, text: "" }),
    ], [], { events: [], has_more: false, before: 10, seq: 13 })
    setScrollBox(root, { clientHeight: 400, scrollHeight: 1800 })
    view.rerender(<Transcript state={stateB} loaded onSelectAgent={() => {}} />)
    await paint()
    expect(root.scrollTop).toBeGreaterThanOrEqual(1400)

    setScrollBox(root, { clientHeight: 400, scrollHeight: 3400 })
    stateB = reduceEvents(stateB, [
      ev("t2", 14, "agent_message", { thread_id: threadB, message_id: "m_retry", text: "Retry fresh answer" }),
      ev("t2", 15, "done", { thread_id: threadB, text: "Retry fresh answer" }),
    ])
    view.rerender(<Transcript state={stateB} loaded onSelectAgent={() => {}} />)
    await paint()
    expect(root.scrollTop).toBe(2000)
    expect(screen.getByTestId("jump-to-latest")).toBeInTheDocument()
  })

  it("preserves reader position while collapsing on completion and prevents stale openingRaf from leaking across rapid thread switches", async () => {
    // Part A: reading up during live collapse keeps reader position
    let stateA = applyTail(THREAD, [
      ev("t1", 1, "user_message", { text: "Read while folding" }),
      ev("t1", 2, "agent_message", { message_id: "m1", text: "Long reading answer" }),
      ev("t1", 3, "tool_call", { tool_call_id: "tc1", text: 'read({"file_path":"a.ts"})' }),
    ], [], { events: [], has_more: false, before: 1, seq: 3 })
    const view = render(<Transcript state={stateA} loaded onSelectAgent={() => {}} />)
    const root = screen.getByTestId("transcript")
    setScrollBox(root, { clientHeight: 400, scrollHeight: 2200 })
    mockAssistantRects(root, (el) => {
      if (el.textContent?.includes("Thread B fresh answer")) return { top: 600, height: 1200 }
      return { top: 500, height: 1200 }
    })
    await paint()

    fireEvent.wheel(root, { deltaY: -120 })
    root.scrollTop = 900
    fireEvent.scroll(root)
    stateA = reduceEvents(stateA, [
      ev("t1", 4, "tool_result", { tool_call_id: "tc1", text: "ok" }),
      ev("t1", 5, "done", { text: "Long reading answer" }),
    ])
    view.rerender(<Transcript state={stateA} loaded onSelectAgent={() => {}} />)
    await paint()
    expect(root.scrollTop).toBe(900)

    // Part B: rapid thread switch before thread X's openingRaf fires must not pollute thread Y
    const threadX = "rapid-switch-x"
    const threadY = "rapid-switch-y"
    resetScrollApp(threadX)
    const stateX = applyTail(threadX, [
      ev("tx", 1, "user_message", { thread_id: threadX, text: "X" }),
      ev("tx", 2, "agent_message", { thread_id: threadX, message_id: "mx", text: "Long answer X" }),
      ev("tx", 3, "tool_call", { thread_id: threadX, tool_call_id: "tcx", text: 'read({"file_path":"x.ts"})' }),
    ], [], { events: [], has_more: false, before: 1, seq: 3 })
    view.rerender(<Transcript state={stateX} loaded onSelectAgent={() => {}} />)
    // Switch immediately BEFORE awaiting paint() so threadX's openingRaf is still queued
    resetScrollApp(threadY)
    let stateY = applyTail(threadY, [
      ev("ty", 1, "user_message", { thread_id: threadY, text: "Y" }),
    ], [], { events: [], has_more: false, before: 1, seq: 1 })
    setScrollBox(root, { clientHeight: 400, scrollHeight: 1800 })
    view.rerender(<Transcript state={stateY} loaded onSelectAgent={() => {}} />)
    await paint()

    stateY = reduceEvents(stateY, [
      ev("ty", 2, "agent_message", { thread_id: threadY, message_id: "my", text: "Thread B fresh answer" }),
      ev("ty", 3, "done", { thread_id: threadY, text: "Thread B fresh answer" }),
    ])
    view.rerender(<Transcript state={stateY} loaded onSelectAgent={() => {}} />)
    await paint()
    expect(root.scrollTop).toBe(600)
    expect(screen.getByTestId("jump-to-latest")).toBeInTheDocument()
  })

  it("reconciles settled unidentified delta identity across prependOlder while a tool suppresses openingAnswerId, and preserves short streaming answer growth", async () => {
    // Part A: live unidentified delta -> explicit bottom -> tool starts -> agent_message(seq:41) + prependOlder while tool still running -> tool done
    let state = applyTail(THREAD, [ev("t1", 40, "user_message", { text: "Stream then tool" })], [], {
      events: [],
      has_more: true,
      before: 40,
      seq: 40,
    })
    const view = render(<Transcript state={state} loaded onSelectAgent={() => {}} />)
    const root = screen.getByTestId("transcript")
    let m1Top = 500
    let boxHeight = 2200
    setScrollBox(root, { clientHeight: 400, scrollHeight: boxHeight })
    mockAssistantRects(root, (el) => {
      if (el.textContent?.includes("Older reply")) return { top: 100, height: 300 }
      return { top: m1Top, height: 1200 }
    })
    const push = (events: SwarmEvent[]) => {
      for (const item of events) if (item.seq > 0) rememberStored(THREAD, item)
      state = reduceEvents(state, events)
      view.rerender(<Transcript state={state} loaded onSelectAgent={() => {}} />)
    }

    await paint()
    push([ev("t1", 0, "delta", { text: "Unidentified long answer", created_at: "2026-12-31T03:00:41.100Z" })])
    await paint()
    expect(root.scrollTop).toBe(500)
    fireEvent.click(screen.getByTestId("jump-to-latest"))
    await waitFor(() => expect(root.scrollTop).toBeGreaterThanOrEqual(1800))

    // Tool starts before agent_message commits seq 41, then prependOlder rebuilds while tool still runs
    push([
      ev("t1", 41, "agent_message", { text: "Unidentified long answer", created_at: "2026-12-31T03:00:41.500Z" }),
      ev("t1", 42, "tool_call", { tool_call_id: "tc1", text: 'read({"file_path":"a.ts"})' }),
    ])
    await paint()
    const beforeId = state.agents.manager.blocks.find((b) => b.kind === "answer")?.id
    m1Top = 1100
    boxHeight = 2800
    setScrollBox(root, { clientHeight: 400, scrollHeight: boxHeight })
    const rebuilt = prependOlder(
      THREAD,
      [
        ev("t0", 1, "user_message", { text: "Earlier" }),
        ev("t0", 2, "agent_message", { message_id: "m0", text: "Older reply" }),
        ev("t0", 3, "done", { text: "Older reply" }),
      ],
      state,
      { events: [], has_more: false, before: 1, seq: 42 },
    )
    expect(rebuilt).toBeDefined()
    state = rebuilt!
    view.rerender(<Transcript state={state} loaded onSelectAgent={() => {}} />)
    await waitFor(() => expect(root.scrollTop).toBeGreaterThanOrEqual(2400))
    const afterId = state.agents.manager.blocks.find((b) => b.kind === "answer" && b.text === "Unidentified long answer")?.id
    expect(afterId).not.toBe(beforeId)

    push([
      ev("t1", 43, "tool_result", { tool_call_id: "tc1", text: "ok" }),
      ev("t1", 44, "done", { text: "Unidentified long answer" }),
    ])
    await paint()
    expect(root.scrollTop).toBeGreaterThanOrEqual(2400)
    expect(screen.queryByTestId("jump-to-latest")).toBeNull()
  })
})
