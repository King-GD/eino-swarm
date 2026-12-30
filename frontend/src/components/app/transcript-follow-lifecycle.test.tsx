import { fireEvent, render, screen, waitFor } from "@testing-library/react"
import { afterEach, beforeEach, describe, expect, it } from "vitest"

import { Transcript } from "./transcript"
import { emptyTranscript, reduceEvents, resumeFailedTurnTranscript, type TranscriptState } from "@/lib/transcript"
import {
  goalView,
  mockAssistantRects,
  paint,
  resetScrollApp,
  setScrollBox,
} from "./transcript-follow-test-helpers"

const cloud = (payload: Record<string, unknown>) => ({ kind: "builtin_tool", text: JSON.stringify(payload) })

async function streamView(
  initial: TranscriptState = emptyTranscript(),
  opts: {
    scrollHeight?: number
    resolveRect?: (el: HTMLElement) => { top: number; height: number } | undefined
  } = {},
) {
  let state = initial
  let seq = Math.max(0, ...(initial.agents.manager?.blocks.map((b) => b.seq) ?? []))
  const view = render(<Transcript state={state} loaded onSelectAgent={() => {}} />)
  const root = screen.getByTestId("transcript")
  setScrollBox(root, { clientHeight: 400, scrollHeight: opts.scrollHeight ?? 2400 })
  mockAssistantRects(root, opts.resolveRect ?? (() => ({ top: 600, height: 900 })))
  await paint()
  const show = (next: TranscriptState) => {
    state = next
    view.rerender(<Transcript state={state} loaded onSelectAgent={() => {}} />)
  }
  const emit = (events: Array<Record<string, unknown>>, turnId = "t1") => {
    show(reduceEvents(state, events.map((ev) => ({
      thread_id: "scroll-test",
      turn_id: (ev.turn_id as string | undefined) ?? turnId,
      agent_id: (ev.agent_id as string | undefined) ?? "manager",
      seq: ev.kind === "delta" || ev.kind === "reasoning_delta" ? 0 : ++seq,
      created_at: "2026-11-02T00:00:00Z",
      ...ev,
    })) as Parameters<typeof reduceEvents>[1]))
  }
  return { root, emit, show, getState: () => state }
}

describe("Transcript follow lifecycle (tools, errors, retries, reopen, cloud delegation)", () => {
  beforeEach(() => resetScrollApp("scroll-test"))
  afterEach(() => resetScrollApp(undefined))

  it("follows visible cloud tools after a long delta and anchors the later final answer without jumping back during tool completion", async () => {
    const { root, emit } = await streamView(emptyTranscript(), {
      resolveRect: (el) => ({ top: el.textContent?.includes("Final cloud answer") ? 2100 : 600, height: 900 }),
    })
    emit([
      { kind: "user_message", text: "Check cloud tool" },
      { kind: "reasoning_delta", message_id: "m1", text: "Thinking line 1" },
      { kind: "reasoning", message_id: "m1", text: "Thinking line 1" },
      { kind: "delta", message_id: "m1", text: "Long commentary before cloud tool" },
    ])
    await paint()
    expect(root.scrollTop).toBe(600)
    expect(screen.getByTestId("jump-to-latest")).toBeInTheDocument()

    setScrollBox(root, { scrollHeight: 2600 })
    emit([cloud({ type: "aigateway.tool", request_id: "r1", id: "ct1", name: "mcp_fofa_search", status: "started" })])
    await waitFor(() => expect(root.scrollTop).toBeGreaterThanOrEqual(2200))
    expect(screen.queryByTestId("jump-to-latest")).toBeNull()

    emit([cloud({ type: "aigateway.tool", request_id: "r1", id: "ct1", name: "mcp_fofa_search", status: "running" })])
    await paint()
    expect(root.scrollTop).toBeGreaterThanOrEqual(2200)
    emit([cloud({ type: "aigateway.tool", request_id: "r1", id: "ct1", name: "mcp_fofa_search", status: "completed" })])
    await paint()
    expect(root.scrollTop).toBeGreaterThanOrEqual(2200)

    setScrollBox(root, { scrollHeight: 3400 })
    emit([{ kind: "reasoning_delta", message_id: "m2", text: "Post-tool thinking" }])
    await waitFor(() => expect(root.scrollTop).toBeGreaterThanOrEqual(3000))
    emit([
      { kind: "reasoning", message_id: "m2", text: "Post-tool thinking" },
      { kind: "agent_message", message_id: "m2", text: "Final cloud answer" },
      { kind: "done", text: "Final cloud answer" },
    ])
    await paint()
    expect(root.scrollTop).toBe(2100)
    expect(screen.getByTestId("jump-to-latest")).toBeInTheDocument()
  })

  it("keeps the answer anchored on a late update for an earlier cloud tool and respects explicit bottom", async () => {
    const { root, emit } = await streamView()
    emit([
      { kind: "user_message", text: "Late cloud update" },
      cloud({ type: "aigateway.tool", request_id: "r0", id: "ct0", name: "mcp_precheck", status: "started" }),
      { kind: "agent_message", message_id: "m1", text: "Long answer after earlier tool" },
    ])
    await paint()
    expect(root.scrollTop).toBe(600)
    emit([cloud({ type: "aigateway.tool", request_id: "r0", id: "ct0", name: "mcp_precheck", status: "completed" })])
    await paint()
    expect(root.scrollTop).toBe(600)

    fireEvent.click(screen.getByTestId("jump-to-latest"))
    await waitFor(() => expect(root.scrollTop).toBeGreaterThanOrEqual(2000))
    setScrollBox(root, { scrollHeight: 2600 })
    emit([
      cloud({ type: "aigateway.tool", request_id: "r1", id: "ct1", name: "mcp_tail", status: "started" }),
      cloud({ type: "aigateway.tool", request_id: "r1", id: "ct1", name: "mcp_tail", status: "completed" }),
      { kind: "done", text: "Long answer after earlier tool" },
    ])
    await waitFor(() => expect(root.scrollTop).toBeGreaterThanOrEqual(2200))
    expect(screen.queryByTestId("jump-to-latest")).toBeNull()
  })

  it.each(["agent_output.v2", "agent_reasoning.v2"] as const)(
    "shows jump-to-latest on first visible cloud-delegation %s chunk while scrolled up, ignores duplicate and quiet events, and lights again on the next chunk",
    async (schema) => {
      const { root, emit } = await streamView(emptyTranscript(), { scrollHeight: 1400 })
      const baseTool = { type: "aigateway.tool", request_id: "req-1", id: "call-1", tool_name: "delegate", agent: true, status: "started" }
      emit([
        { kind: "user_message", text: "Delegate task" },
        cloud(baseTool),
      ])
      await waitFor(() => expect(root.scrollTop).toBeGreaterThanOrEqual(1000))

      // Scroll up into reading mode.
      root.scrollTop = 650
      fireEvent.wheel(root, { deltaY: -350 })
      await paint()
      expect(screen.queryByTestId("jump-to-latest")).toBeNull()

      // First nested visible chunk must light jump-to-latest without moving the reader.
      emit([cloud({ ...baseTool, schema, event_index: 0, text: "First nested chunk" })])
      await paint()
      expect(root.scrollTop).toBe(650)
      expect(screen.getByTestId("jump-to-latest")).toBeInTheDocument()

      // Return to bottom, then scroll up again.
      fireEvent.click(screen.getByTestId("jump-to-latest"))
      await waitFor(() => expect(root.scrollTop).toBeGreaterThanOrEqual(1000))
      expect(screen.queryByTestId("jump-to-latest")).toBeNull()
      root.scrollTop = 650
      fireEvent.wheel(root, { deltaY: -350 })
      await paint()
      expect(screen.queryByTestId("jump-to-latest")).toBeNull()

      // Duplicate chunk and quiet memory review must not light unread.
      emit([
        cloud({ ...baseTool, schema, event_index: 0, text: "First nested chunk" }),
        { agent_id: "memory-reviewer", kind: "memory_review", text: JSON.stringify({ changed: true, notes: { add: 1 }, notify: "off" }) },
      ])
      await paint()
      expect(root.scrollTop).toBe(650)
      expect(screen.queryByTestId("jump-to-latest")).toBeNull()

      // Second distinct chunk lights jump-to-latest again.
      emit([cloud({ ...baseTool, schema, event_index: 1, text: "Second nested chunk" })])
      await paint()
      expect(root.scrollTop).toBe(650)
      expect(screen.getByTestId("jump-to-latest")).toBeInTheDocument()
    },
  )

  it.each(["local-tool", "no-tool"] as const)("keeps the error tail visible instead of jumping back to an earlier long answer (%s)", async (mode) => {
    const { root, emit } = await streamView()
    emit([
      { kind: "user_message", text: "Run check" },
      { kind: "agent_message", message_id: "m1", text: "Long commentary" },
    ])
    await paint()
    expect(root.scrollTop).toBe(600)

    if (mode === "local-tool") {
      setScrollBox(root, { scrollHeight: 2600 })
      emit([
        { kind: "tool_call", tool_call_id: "tc1", text: 'exec({"command":"check"})' },
        { kind: "tool_result", tool_call_id: "tc1", text: "ok" },
      ])
      await waitFor(() => expect(root.scrollTop).toBeGreaterThanOrEqual(2200))
    }

    setScrollBox(root, { scrollHeight: 2700 })
    emit([{ kind: "error", err: "model service unavailable" }])
    await waitFor(() => expect(root.scrollTop).toBeGreaterThanOrEqual(2300))
    expect(screen.queryByTestId("jump-to-latest")).toBeNull()
  })

  it("reveals pending confirm/backoff tails after a long answer and distinguishes cancelled after tool from cancelled while reading", async () => {
    const { root, emit } = await streamView(emptyTranscript(), {
      resolveRect: (el) => ({ top: el.textContent?.includes("Recovered answer") ? 2100 : 600, height: 900 }),
    })

    emit([{ kind: "user_message", text: "Turn 1" }, { kind: "agent_message", message_id: "m1", text: "Long commentary" }], "t1")
    await paint()
    expect(root.scrollTop).toBe(600)
    setScrollBox(root, { scrollHeight: 2600 })
    emit([{ kind: "max_iterations", text: JSON.stringify({ limit: 8, extend_by: 4 }) }], "t1")
    await waitFor(() => expect(root.scrollTop).toBeGreaterThanOrEqual(2200))
    emit([{ kind: "max_iterations_continued", text: "Continue" }], "t1")
    await paint()
    expect(root.scrollTop).toBeGreaterThanOrEqual(2200)
    setScrollBox(root, { scrollHeight: 3400 })
    emit([
      { kind: "agent_message", message_id: "m2", text: "Recovered answer" },
      { kind: "done", text: "Recovered answer" },
    ], "t1")
    await paint()
    expect(root.scrollTop).toBe(2100)

    setScrollBox(root, { scrollHeight: 2400 })
    emit([{ kind: "user_message", text: "Turn 2" }, { kind: "delta", message_id: "m3", text: "Streaming answer" }], "t2")
    await paint()
    expect(root.scrollTop).toBe(600)
    emit([{ kind: "error", err: "interrupted" }], "t2")
    await paint()
    expect(root.scrollTop).toBe(600)

    emit([{ kind: "user_message", text: "Turn 3" }, { kind: "agent_message", message_id: "m4", text: "Pre-tool prose" }], "t3")
    await paint()
    expect(root.scrollTop).toBe(600)
    setScrollBox(root, { scrollHeight: 2600 })
    emit([{ kind: "tool_call", tool_call_id: "tc3", text: 'exec({"command":"ls"})' }], "t3")
    await waitFor(() => expect(root.scrollTop).toBeGreaterThanOrEqual(2200))
    emit([{ kind: "error", err: "interrupted" }], "t3")
    await paint()
    expect(root.scrollTop).toBeGreaterThanOrEqual(2200)
  })

  it.each(["http-first", "sse-first", "reload-wait"] as const)(
    "keeps bottom while waiting on retry (%s), stays at bottom if stopped before new output, and anchors a new answer",
    async (mode) => {
      let seq = 0
      let initial = reduceEvents(emptyTranscript(), [
        { thread_id: "t", turn_id: "t1", agent_id: "manager", seq: ++seq, kind: "user_message", text: "Q", created_at: "2026-12-30T00:00:01Z" },
        { thread_id: "t", turn_id: "t1", agent_id: "manager", seq: 0, kind: "delta", message_id: "m1", text: "Old long answer", created_at: "2026-12-30T00:00:02Z" },
        { thread_id: "t", turn_id: "t1", agent_id: "manager", seq: ++seq, kind: "generation_interrupted", message_id: "m1", text: JSON.stringify({ reason: "model_error", recovery: "none" }), created_at: "2026-12-30T00:00:03Z" },
        { thread_id: "t", turn_id: "t1", agent_id: "manager", seq: ++seq, kind: "error", err: "stream reset", created_at: "2026-12-30T00:00:04Z" },
      ])
      if (mode === "reload-wait") {
        initial = reduceEvents(initial, [
          { thread_id: "t", turn_id: "t1", agent_id: "manager", seq: ++seq, kind: "failure_continued", text: "Continuing from the failed step.", created_at: "2026-12-30T00:00:05Z" },
        ])
      }
      const { root, emit, show, getState } = await streamView(initial, {
        scrollHeight: 1800,
        resolveRect: (el) => ({ top: el.textContent?.includes("New recovered") ? 700 : 600, height: 1200 }),
      })
      expect(root.scrollTop).toBeGreaterThanOrEqual(1400)

      if (mode === "http-first") {
        show(resumeFailedTurnTranscript(getState(), "t1"))
        await paint()
        expect(root.scrollTop).toBeGreaterThanOrEqual(1400)
        expect(screen.queryByTestId("jump-to-latest")).toBeNull()
        emit([{ kind: "failure_continued", text: "Continuing from the failed step." }])
      } else if (mode === "sse-first") {
        emit([{ kind: "failure_continued", text: "Continuing from the failed step." }])
      } else {
        emit([{ agent_id: "memory-reviewer", kind: "memory_review", text: JSON.stringify({ changed: true, notes: { add: 1 }, notify: "on" }) }])
      }
      await paint()
      expect(root.scrollTop).toBeGreaterThanOrEqual(1400)
      expect(screen.queryByTestId("jump-to-latest")).toBeNull()

      // Stopping before new output arrives must stay at bottom instead of jumping back to m1.
      const beforeStop = getState()
      emit([{ kind: "error", err: "interrupted" }])
      await paint()
      expect(root.scrollTop).toBeGreaterThanOrEqual(1400)
      expect(screen.queryByTestId("jump-to-latest")).toBeNull()

      // Continuing to a new long answer m2 anchors its opening even if stopped after m2 starts.
      show(beforeStop)
      await paint()
      setScrollBox(root, { scrollHeight: 2600 })
      emit([
        { kind: "delta", message_id: "m2", text: "New recovered long answer" },
        { kind: "error", err: "interrupted" },
      ])
      await paint()
      expect(root.scrollTop).toBe(700)
      expect(screen.getByTestId("jump-to-latest")).toBeInTheDocument()
    },
  )

  it.each(["off", "on"] as const)(
    "keeps reopened completed thread at bottom on late memory_review (notify=%s) and quiet never lights unread in read mode",
    async (notify) => {
      const initial = reduceEvents(emptyTranscript(), [
        { thread_id: "t", turn_id: "t1", agent_id: "manager", seq: 1, kind: "user_message", text: "Q1", created_at: "2026-12-30T00:00:01Z" },
        { thread_id: "t", turn_id: "t1", agent_id: "manager", seq: 2, kind: "agent_message", message_id: "m1", text: "A1", created_at: "2026-12-30T00:00:02Z" },
        { thread_id: "t", turn_id: "t1", agent_id: "manager", seq: 3, kind: "done", text: "A1", created_at: "2026-12-30T00:00:03Z" },
        { thread_id: "t", turn_id: "t2", agent_id: "manager", seq: 4, kind: "user_message", text: "Q2", created_at: "2026-12-30T00:00:04Z" },
        { thread_id: "t", turn_id: "t2", agent_id: "manager", seq: 5, kind: "agent_message", message_id: "m2", text: "Long historical answer", created_at: "2026-12-30T00:00:05Z" },
        { thread_id: "t", turn_id: "t2", agent_id: "manager", seq: 6, kind: "done", text: "Long historical answer", created_at: "2026-12-30T00:00:06Z" },
      ])
      const { root, emit } = await streamView(initial, {
        scrollHeight: 1800,
        resolveRect: (el) => el.textContent?.includes("Long historical") ? { top: 600, height: 1200 } : undefined,
      })
      expect(root.scrollTop).toBeGreaterThanOrEqual(1400)
      expect(screen.queryByTestId("jump-to-latest")).toBeNull()

      emit([{ turn_id: "t1", agent_id: "memory-reviewer", kind: "memory_review", text: JSON.stringify({ changed: true, notes: { add: 1 }, notify }) }])
      await paint()
      expect(root.scrollTop).toBeGreaterThanOrEqual(1400)
      expect(screen.queryByTestId("jump-to-latest")).toBeNull()

      if (notify === "off") {
        fireEvent.wheel(root, { deltaY: -120 })
        await paint()
        expect(screen.queryByTestId("jump-to-latest")).toBeNull()
        emit([{ turn_id: "t2", agent_id: "memory-reviewer", kind: "memory_review", text: JSON.stringify({ changed: true, notes: { add: 1 }, notify: "off" }) }])
        await paint()
        expect(screen.queryByTestId("jump-to-latest")).toBeNull()
      }
    },
  )

  it("anchors a reopened short streaming answer once the same ID grows past the viewport", async () => {
    const initial = reduceEvents(emptyTranscript(), [
      { thread_id: "t", turn_id: "t1", agent_id: "manager", seq: 1, kind: "user_message", text: "Q", created_at: "2026-12-30T00:00:01Z" },
      { thread_id: "t", turn_id: "t1", agent_id: "manager", seq: 0, kind: "delta", message_id: "m1", text: "Short start", created_at: "2026-12-30T00:00:02Z" },
    ])
    let tall = false
    const { root, emit } = await streamView(initial, {
      scrollHeight: 800,
      resolveRect: () => ({ top: tall ? 600 : 500, height: tall ? 1200 : 80 }),
    })
    expect(root.scrollTop).toBeGreaterThanOrEqual(400)
    expect(screen.queryByTestId("jump-to-latest")).toBeNull()

    tall = true
    setScrollBox(root, { scrollHeight: 1800 })
    emit([{ kind: "delta", message_id: "m1", text: "Short start\n\nNow very long" }])
    await paint()
    expect(root.scrollTop).toBe(600)
    expect(screen.getByTestId("jump-to-latest")).toBeInTheDocument()
  })

  it("keeps a reopened already-overflowing streaming answer at bottom on further tokens", async () => {
    const initial = reduceEvents(emptyTranscript(), [
      { thread_id: "t", turn_id: "t1", agent_id: "manager", seq: 1, kind: "user_message", text: "Q", created_at: "2026-12-30T00:00:01Z" },
      { thread_id: "t", turn_id: "t1", agent_id: "manager", seq: 0, kind: "delta", message_id: "m1", text: "Already very long streaming answer", created_at: "2026-12-30T00:00:02Z" },
    ])
    const { root, emit } = await streamView(initial, {
      scrollHeight: 1800,
      resolveRect: () => ({ top: 600, height: 1200 }),
    })
    expect(root.scrollTop).toBeGreaterThanOrEqual(1400)

    setScrollBox(root, { scrollHeight: 2100 })
    emit([{ kind: "delta", message_id: "m1", text: "Already very long streaming answer\n\nMore tokens" }])
    await paint()
    expect(root.scrollTop).toBeGreaterThanOrEqual(1700)
    expect(screen.queryByTestId("jump-to-latest")).toBeNull()
  })

  it("respects explicit bottom across a trailing tool and normal done on the same answer", async () => {
    const { root, send } = await goalView()
    send("first", "agent_message")
    await paint()
    expect(root.scrollTop).toBe(600)
    fireEvent.click(screen.getByTestId("jump-to-latest"))
    await waitFor(() => expect(root.scrollTop).toBeGreaterThanOrEqual(1400))
    send("first", "tool_call")
    send("first", "tool_result")
    send("first", "done")
    await paint()
    expect(root.scrollTop).toBeGreaterThanOrEqual(1400)
    expect(screen.queryByTestId("jump-to-latest")).toBeNull()
  })

  it.each(["inspect-failed", "read-before-failure"] as const)(
    "collapses a continued turn on completion without keeping prior failure inspection held (%s)",
    async (origin) => {
      const initial = reduceEvents(emptyTranscript(), origin === "inspect-failed"
        ? [
            { thread_id: "t", turn_id: "t1", agent_id: "manager", seq: 1, kind: "user_message", text: "Q", created_at: "2026-12-30T00:00:01Z" },
            { thread_id: "t", turn_id: "t1", agent_id: "manager", seq: 2, kind: "reasoning", text: "prior check", created_at: "2026-12-30T00:00:02Z" },
            { thread_id: "t", turn_id: "t1", agent_id: "manager", seq: 3, kind: "error", err: "request failed", text: "", created_at: "2026-12-30T00:00:03Z" },
          ]
        : [
            { thread_id: "t", turn_id: "t1", agent_id: "manager", seq: 1, kind: "user_message", text: "Q", created_at: "2026-12-30T00:00:01Z" },
            { thread_id: "t", turn_id: "t1", agent_id: "manager", seq: 0, kind: "reasoning_delta", text: "prior check", created_at: "2026-12-30T00:00:02Z" },
          ])
      const { root, emit } = await streamView(initial, { scrollHeight: 1600 })
      if (origin === "inspect-failed") {
        fireEvent.click(screen.getByTestId("turn-process"))
        expect(screen.getByTestId("thought-toggle")).toBeVisible()
      } else {
        fireEvent.wheel(root, { deltaY: -120 })
        await paint()
        emit([
          { kind: "reasoning", text: "prior check" },
          { kind: "error", err: "request failed", text: "" },
        ])
        await paint()
        expect(screen.getByTestId("thought-scroll")).toBeVisible()
      }

      emit([
        { kind: "failure_continued", text: "" },
        { kind: "agent_message", message_id: "m1", text: "progress report" },
        { kind: "tool_call", tool_call_id: "tc1", text: 'read({"file_path":"notes.txt"})' },
      ])
      await paint()
      expect(screen.getByText("progress report")).toBeVisible()

      emit([
        { kind: "tool_result", tool_call_id: "tc1", text: "notes" },
        { kind: "agent_message", message_id: "m2", text: "final report" },
        { kind: "done", text: "final report" },
      ])
      await paint()
      const process = screen.getByTestId("turn-process")
      expect(process).toHaveAttribute("aria-expanded", "false")
      expect(screen.queryByTestId("thought-toggle")).toBeNull()
      expect(screen.queryByText("progress report")).toBeNull()
      expect(screen.getByText("final report")).toBeVisible()

      fireEvent.click(process)
      expect(process).toHaveAttribute("aria-expanded", "true")
      expect(screen.getByText("progress report")).toBeVisible()
    },
  )

  it("collapses a live turn on completion after closing Find instead of holding it open", async () => {
    const running = reduceEvents(emptyTranscript(), [
      { thread_id: "t", turn_id: "t1", agent_id: "manager", seq: 1, kind: "user_message", text: "Q", created_at: "2026-12-30T00:00:01Z" },
      { thread_id: "t", turn_id: "t1", agent_id: "manager", seq: 2, kind: "reasoning", text: "checking detail", created_at: "2026-12-30T00:00:02Z" },
      { thread_id: "t", turn_id: "t1", agent_id: "manager", seq: 3, kind: "agent_message", message_id: "m1", text: "progress note", created_at: "2026-12-30T00:00:03Z" },
    ])
    const view = render(<Transcript state={running} loaded findQuery="" findIndex={0} onSelectAgent={() => {}} />)
    await paint()
    view.rerender(<Transcript state={running} loaded findQuery="progress note" findIndex={0} onSelectAgent={() => {}} />)
    await paint()
    const done = reduceEvents(running, [
      { thread_id: "t", turn_id: "t1", agent_id: "manager", seq: 4, kind: "done", text: "progress note", created_at: "2026-12-30T00:00:04Z" },
    ])
    view.rerender(<Transcript state={done} loaded findQuery="" findIndex={0} onSelectAgent={() => {}} />)
    await paint()
    const process = screen.getByTestId("turn-process")
    expect(process).toHaveAttribute("aria-expanded", "false")
    expect(screen.queryByTestId("thought-toggle")).toBeNull()
  })
})
