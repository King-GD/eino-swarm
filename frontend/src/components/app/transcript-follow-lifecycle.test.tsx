import { act, fireEvent, render, screen, waitFor } from "@testing-library/react"
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest"

import { Transcript } from "./transcript"
import { emptyTranscript, reduceEvents, resumeFailedTurnTranscript, type TranscriptState } from "@/lib/transcript"
import { useApp } from "@/store/app"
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

  it("keeps TurnNav unpinned when a queued smooth-follow scroll event lands near bottom, and keeps overflow-anchor disabled while reading", async () => {
    const tail = reduceEvents(emptyTranscript(), [
      { thread_id: "t", turn_id: "t2", agent_id: "manager", seq: 5, kind: "agent_message", message_id: "m2", text: "Long reloaded answer", created_at: "2026-12-30T00:00:05Z" },
      { thread_id: "t", turn_id: "t2", agent_id: "manager", seq: 6, kind: "done", text: "Long reloaded answer", created_at: "2026-12-30T00:00:06Z" },
    ])
    const full = reduceEvents(emptyTranscript(), [
      { thread_id: "t", turn_id: "t2", agent_id: "manager", seq: 4, kind: "user_message", text: "Explain markup", created_at: "2026-12-30T00:00:04Z" },
      { thread_id: "t", turn_id: "t2", agent_id: "manager", seq: 5, kind: "agent_message", message_id: "m2", text: "Long reloaded answer", created_at: "2026-12-30T00:00:05Z" },
      { thread_id: "t", turn_id: "t2", agent_id: "manager", seq: 6, kind: "done", text: "Long reloaded answer", created_at: "2026-12-30T00:00:06Z" },
    ])
    let resolveLoad: ((found: boolean) => void) | undefined
    const loadUntilTurn = vi.fn(() => new Promise<boolean>((resolve) => { resolveLoad = resolve }))
    act(() => useApp.setState({
      activeId: "t",
      turns: [
        { id: "t1", thread_id: "t", seq: 1, status: "done", user_text: "Earlier turn", final: "", provider_id: "mock", model: "mock", started_at: "2026-12-30T00:00:01Z", duration_ms: 10 },
        { id: "t2", thread_id: "t", seq: 4, status: "done", user_text: "Explain markup", final: "Long reloaded answer", provider_id: "mock", model: "mock", started_at: "2026-12-30T00:00:04Z", duration_ms: 10 },
      ],
      historyHasMore: true,
      historyLoading: false,
      loadUntilTurn,
    }))

    const view = render(<Transcript state={tail} loaded onSelectAgent={() => {}} />)
    const root = screen.getByTestId("transcript")
    setScrollBox(root, { scrollHeight: 1119, clientHeight: 858 })
    await paint()
    expect(root.scrollTop).toBeGreaterThanOrEqual(261)

    // Simulate a post-open chunk resize that nudges smooth followRaf near bottom:
    // JSDOM does not clamp scrollTop on write, so place it at the browser-clamped
    // bottom (261) and trigger growth so followRaf takes one partial step toward 277.
    root.scrollTop = 261
    setScrollBox(root, { scrollHeight: 1135, clientHeight: 858 })
    view.rerender(<Transcript state={reduceEvents(tail, [{ thread_id: "t", turn_id: "t2", agent_id: "manager", seq: 7, kind: "notice", text: "Late notice", created_at: "2026-12-30T00:00:07Z" }])} loaded onSelectAgent={() => {}} />)
    await new Promise((r) => window.requestAnimationFrame(r))
    const midTop = root.scrollTop
    expect(midTop).toBeGreaterThan(261)
    expect(1135 - midTop - 858).toBeLessThanOrEqual(24)

    // User clicks TurnNav while Turn 2's user row is still unloaded; queued scroll from
    // the in-flight followRaf write arrives at the exact same scrollTop immediately after.
    fireEvent.click(screen.getByTestId("turn-nav").querySelector('button[aria-label="Explain markup"]')!)
    fireEvent.scroll(root)
    await paint()

    // While reading with historyLoading=false, overflow-anchor must stay none so
    // browser scroll anchoring cannot double-compensate alongside useHistoryWindow.
    expect(root.className).toContain("[overflow-anchor:none]")

    // Turn 2's user bubble arrives; TurnNav must park at the user bubble (not m2's opening).
    setScrollBox(root, { scrollHeight: 1211, clientHeight: 858 })
    const origGetRect = HTMLElement.prototype.getBoundingClientRect
    const rectSpy = vi.spyOn(HTMLElement.prototype, "getBoundingClientRect").mockImplementation(function (this: HTMLElement) {
      if (this === root) return { top: 0, bottom: 858, left: 0, right: 800, width: 800, height: 858, x: 0, y: 0, toJSON: () => ({}) } as DOMRect
      if (this.dataset.turnNav === "t2") return { top: 42 - root.scrollTop, bottom: 90 - root.scrollTop, left: 0, right: 800, width: 800, height: 48, x: 0, y: 42 - root.scrollTop, toJSON: () => ({}) } as DOMRect
      if (this.dataset.slot === "assistant-message") return { top: 150 - root.scrollTop, bottom: 1150 - root.scrollTop, left: 0, right: 800, width: 800, height: 1000, x: 0, y: 150 - root.scrollTop, toJSON: () => ({}) } as DOMRect
      return origGetRect.call(this)
    })
    try {
      view.rerender(<Transcript state={full} loaded onSelectAgent={() => {}} />)
      await act(async () => {
        resolveLoad?.(true)
        await Promise.resolve()
      })
      await paint()
      expect(root.scrollTop).toBeLessThan(100)
      // Still genuinely unpinned (read mode, historyLoading=false): overflow-anchor stays none.
      expect(root.className).toContain("[overflow-anchor:none]")
      // Manual scroll back to the bottom still re-pins as expected.
      root.scrollTop = 1211 - 858
      fireEvent.scroll(root)
      await paint()
      expect(screen.queryByTestId("jump-to-latest")).toBeNull()
    } finally {
      rectSpy.mockRestore()
    }
  })

  it.each(["return-before-page", "page-before-return"] as const)(
    "preserves settled long answer at bottom when paging in its existing user row (%s), while honoring real sends and continuations",
    async (order) => {
      const tail = reduceEvents(emptyTranscript(), [
        { thread_id: "t", turn_id: "t2", agent_id: "manager", seq: 5, kind: "agent_message", message_id: "m2", text: "Long reopened answer", created_at: "2026-12-30T00:00:05Z" },
        { thread_id: "t", turn_id: "t2", agent_id: "manager", seq: 6, kind: "done", text: "Long reopened answer", created_at: "2026-12-30T00:00:06Z" },
      ])
      const paged = reduceEvents(emptyTranscript(), [
        { thread_id: "t", turn_id: "t2", agent_id: "manager", seq: 4, kind: "user_message", text: "Original question", created_at: "2026-12-30T00:00:04Z" },
        { thread_id: "t", turn_id: "t2", agent_id: "manager", seq: 5, kind: "agent_message", message_id: "m2", text: "Long reopened answer", created_at: "2026-12-30T00:00:05Z" },
        { thread_id: "t", turn_id: "t2", agent_id: "manager", seq: 6, kind: "done", text: "Long reopened answer", created_at: "2026-12-30T00:00:06Z" },
      ])
      const { root, show, emit } = await streamView(tail, {
        scrollHeight: 1800,
        resolveRect: (el) => ({ top: el.textContent?.includes("Continuation") ? 900 : 600, height: 1200 }),
      })
      expect(root.scrollTop).toBeGreaterThanOrEqual(1400)

      // Reader wheels up (starting history pagination for t2's user row).
      fireEvent.wheel(root, { deltaY: -120 })
      root.scrollTop = 900
      fireEvent.scroll(root)
      await paint()

      if (order === "return-before-page") {
        // Reader returns to bottom while history page is still in flight.
        root.scrollTop = 1400
        fireEvent.scroll(root)
        await paint()
        expect(screen.queryByTestId("jump-to-latest")).toBeNull()

        // Existing t2 user row arrives: turnId is still t2, so stay at bottom.
        show(paged)
        await paint()
        expect(root.scrollTop).toBeGreaterThanOrEqual(1400)
        expect(screen.queryByTestId("jump-to-latest")).toBeNull()
      } else {
        // Existing t2 user row arrives while still scrolled up: keep reading position.
        show(paged)
        await paint()
        expect(root.scrollTop).toBe(900)
        // Returning to bottom afterward stays at bottom.
        root.scrollTop = 1400
        fireEvent.scroll(root)
        await paint()
        expect(root.scrollTop).toBeGreaterThanOrEqual(1400)
        expect(screen.queryByTestId("jump-to-latest")).toBeNull()
      }

      // Auto-continuation without a human send (turnId changes, lastUserId unchanged):
      // while at bottom, releases settled m2 so t3's long answer anchors at its opening.
      setScrollBox(root, { scrollHeight: 2400 })
      emit([{ kind: "agent_message", message_id: "m3", text: "Continuation long answer" }], "t3")
      await paint()
      expect(root.scrollTop).toBe(900)
      expect(screen.getByTestId("jump-to-latest")).toBeInTheDocument()

      // Scrolling up during t3 and getting another continuation t4 preserves reading mode.
      fireEvent.wheel(root, { deltaY: -120 })
      root.scrollTop = 500
      fireEvent.scroll(root)
      await paint()
      emit([{ kind: "agent_message", message_id: "m4", text: "Continuation two" }], "t4")
      await paint()
      expect(root.scrollTop).toBe(500)
      expect(screen.getByTestId("jump-to-latest")).toBeInTheDocument()

      // A real new human send re-pins even from read mode.
      setScrollBox(root, { scrollHeight: 2600 })
      emit([{ kind: "user_message", text: "Fresh follow-up" }], "t5")
      await waitFor(() => expect(root.scrollTop).toBeGreaterThanOrEqual(2200))
      expect(screen.queryByTestId("jump-to-latest")).toBeNull()
    },
  )

  it("re-pins on a real new send even when the reopened thread's prior user row was never paged in", async () => {
    const tail = reduceEvents(emptyTranscript(), [
      { thread_id: "t", turn_id: "t2", agent_id: "manager", seq: 5, kind: "agent_message", message_id: "m2", text: "Long reopened answer", created_at: "2026-12-30T00:00:05Z" },
      { thread_id: "t", turn_id: "t2", agent_id: "manager", seq: 6, kind: "done", text: "Long reopened answer", created_at: "2026-12-30T00:00:06Z" },
    ])
    const { root, emit } = await streamView(tail, { scrollHeight: 1800 })
    fireEvent.wheel(root, { deltaY: -120 })
    root.scrollTop = 400
    fireEvent.scroll(root)
    await paint()

    setScrollBox(root, { scrollHeight: 2200 })
    emit([{ kind: "user_message", text: "New question before paging" }], "t3")
    await waitFor(() => expect(root.scrollTop).toBeGreaterThanOrEqual(1800))
    expect(screen.queryByTestId("jump-to-latest")).toBeNull()
  })

  it.each(["delta-before-scroll", "resize-before-scroll", "scroll-before-delta"] as const)(
    "honors downward wheel reading from an anchored long-answer opening (%s) without breaking bottom follow",
    async (order) => {
      const observers: Array<() => void> = []
      const OrigRO = globalThis.ResizeObserver
      globalThis.ResizeObserver = class {
        private cb: () => void
        constructor(cb: ResizeObserverCallback) { this.cb = () => cb([], this as unknown as ResizeObserver) }
        observe() { observers.push(this.cb) }
        unobserve() {}
        disconnect() {}
      } as unknown as typeof ResizeObserver
      try {
        const { root, emit } = await streamView(emptyTranscript(), {
          scrollHeight: 2000,
          resolveRect: () => ({ top: 600, height: 1200 }),
        })
        emit([
          { kind: "user_message", text: "Q1" },
          { kind: "delta", message_id: "m1", text: "Long streaming opening" },
        ], "t1")
        await paint()
        expect(root.scrollTop).toBe(600)
        expect(screen.getByTestId("jump-to-latest")).toBeInTheDocument()

        // Reader wheels downward to continue reading the answer.
        fireEvent.wheel(root, { deltaY: 120 })
        root.scrollTop = 720
        if (order === "delta-before-scroll") {
          setScrollBox(root, { scrollHeight: 2100 })
          emit([{ kind: "delta", message_id: "m1", text: "Long streaming opening\nmore tokens" }], "t1")
          expect(root.scrollTop).toBe(720)
          fireEvent.scroll(root)
        } else if (order === "resize-before-scroll") {
          setScrollBox(root, { scrollHeight: 2100 })
          act(() => { observers.forEach((cb) => cb()) })
          expect(root.scrollTop).toBe(720)
          fireEvent.scroll(root)
        } else {
          fireEvent.scroll(root)
          setScrollBox(root, { scrollHeight: 2100 })
          emit([{ kind: "delta", message_id: "m1", text: "Long streaming opening\nmore tokens" }], "t1")
        }
        await paint()
        expect(root.scrollTop).toBe(720)
        expect(screen.getByTestId("jump-to-latest")).toBeInTheDocument()

        // Reaching the actual bottom resumes live-edge following.
        fireEvent.wheel(root, { deltaY: 900 })
        root.scrollTop = 1700
        if (order === "delta-before-scroll") {
          emit([{ kind: "delta", message_id: "m1", text: "Long streaming opening\nmore tokens\neven more" }], "t1")
        }
        fireEvent.scroll(root)
        await paint()
        expect(screen.queryByTestId("jump-to-latest")).toBeNull()

        // Already at bottom: downward wheel with no displacement must NOT unpin follow.
        fireEvent.wheel(root, { deltaY: 120 })
        setScrollBox(root, { scrollHeight: 2300 })
        emit([{ kind: "delta", message_id: "m1", text: "Long streaming opening\nmore tokens\neven more\ntail" }], "t1")
        await waitFor(() => expect(root.scrollTop).toBeGreaterThanOrEqual(1900))
        expect(screen.queryByTestId("jump-to-latest")).toBeNull()

        // Upward wheel during jump-to-latest return interrupts the return cleanly.
        fireEvent.wheel(root, { deltaY: -120 })
        root.scrollTop = 800
        fireEvent.scroll(root)
        emit([{ kind: "delta", message_id: "m1", text: "Long streaming opening\nmore tokens\neven more\ntail\nmore" }], "t1")
        await paint()
        fireEvent.click(screen.getByTestId("jump-to-latest"))
        fireEvent.wheel(root, { deltaY: -120 })
        const stoppedAt = root.scrollTop
        await paint()
        expect(root.scrollTop).toBe(stoppedAt)
        expect(screen.getByTestId("jump-to-latest")).toBeInTheDocument()
      } finally {
        globalThis.ResizeObserver = OrigRO
      }
    },
  )

  it.each(["scroll-into-continuation", "stay-in-prior-turn"] as const)(
    "holds a continuation turn's live thinking open across done only when scrolled into view (%s), releasing on return",
    async (mode) => {
      const initial = reduceEvents(emptyTranscript(), [
        { thread_id: "t", turn_id: "t1", agent_id: "manager", seq: 1, kind: "user_message", text: "Turn 1", created_at: "2026-12-30T00:00:01Z" },
        { thread_id: "t", turn_id: "t1", agent_id: "manager", seq: 2, kind: "agent_message", message_id: "m1", text: "Long turn 1 answer", created_at: "2026-12-30T00:00:02Z" },
        { thread_id: "t", turn_id: "t1", agent_id: "manager", seq: 3, kind: "done", text: "Long turn 1 answer", created_at: "2026-12-30T00:00:03Z" },
      ])
      const { root, emit } = await streamView(initial, { scrollHeight: 1600 })
      let processTop = 900
      const emptyRect = { top: 0, bottom: 0, left: 0, right: 0, width: 0, height: 0, x: 0, y: 0, toJSON: () => ({}) } as DOMRect
      const rectSpy = vi.spyOn(HTMLElement.prototype, "getBoundingClientRect").mockImplementation(function (this: HTMLElement) {
        if (this === root) return { top: 0, bottom: 400, left: 0, right: 800, width: 800, height: 400, x: 0, y: 0, toJSON: () => ({}) } as DOMRect
        if (this.dataset.slot === "process-rows" && this.closest("[data-live=true]")) {
          return { top: processTop, bottom: processTop + 600, left: 0, right: 800, width: 800, height: 600, x: 0, y: processTop, toJSON: () => ({}) } as DOMRect
        }
        return emptyRect
      })
      try {
        // Leave live edge to read Turn 1.
        fireEvent.wheel(root, { deltaY: -120 })
        root.scrollTop = 100
        fireEvent.scroll(root)
        await paint()

        // Continuation Turn 2 starts below the viewport with live thinking.
        setScrollBox(root, { scrollHeight: 3200 })
        emit([
          { kind: "goal_continued", text: "Continue" },
          { kind: "reasoning_delta", text: "Deep continuation thinking" },
        ], "t2")
        await paint()

        if (mode === "scroll-into-continuation") {
          processTop = 50
          root.scrollTop = 1400
          fireEvent.scroll(root)
          await paint()
        }

        emit([
          { kind: "reasoning", text: "Deep continuation thinking" },
          { kind: "agent_message", message_id: "m2", text: "Short continuation reply" },
          { kind: "done", text: "Short continuation reply" },
        ], "t2")
        await paint()

        if (mode === "scroll-into-continuation") {
          expect(screen.getByTestId("thought-scroll")).toBeVisible()
          expect(screen.queryByTestId("turn-process")).toBeNull()
          // Returning to bottom releases the hold and collapses Turn 2.
          fireEvent.click(screen.getByTestId("jump-to-latest"))
          await waitFor(() => expect(screen.getByTestId("turn-process")).toHaveAttribute("aria-expanded", "false"))
        } else {
          expect(screen.getByTestId("turn-process")).toHaveAttribute("aria-expanded", "false")
          expect(screen.queryByTestId("thought-scroll")).toBeNull()
        }
      } finally {
        rectSpy.mockRestore()
      }
    },
  )

  it.each(["long-thought", "short-thought"] as const)(
    "unpins when expanding a collapsed thought whose intrinsic height overflows a short first turn (%s)",
    async (size) => {
      const initial = reduceEvents(emptyTranscript(), [
        { thread_id: "t", turn_id: "t1", agent_id: "manager", seq: 1, kind: "user_message", text: "Quick Q", created_at: "2026-12-30T00:00:01Z" },
        { thread_id: "t", turn_id: "t1", agent_id: "manager", seq: 2, kind: "reasoning", text: size === "long-thought" ? "Line\n".repeat(80) : "Short line", created_at: "2026-12-30T00:00:02Z" },
        { thread_id: "t", turn_id: "t1", agent_id: "manager", seq: 0, kind: "delta", message_id: "m1", text: "Short delta", created_at: "2026-12-30T00:00:03Z" },
      ])
      const { root, emit } = await streamView(initial, { scrollHeight: 400 })
      const inner = root.firstElementChild as HTMLElement
      Object.defineProperty(inner, "offsetHeight", { configurable: true, value: 180 })
      const origScrollHeight = Object.getOwnPropertyDescriptor(Element.prototype, "scrollHeight")
      const shSpy = vi.spyOn(Element.prototype, "scrollHeight", "get").mockImplementation(function (this: Element) {
        if (this === root) return origScrollHeight ? origScrollHeight.get!.call(this) : 400
        if (this.parentElement?.getAttribute("data-slot") === "thought-collapse") {
          return size === "long-thought" ? 1200 : 28
        }
        return origScrollHeight ? origScrollHeight.get!.call(this) : 0
      })
      try {
        root.scrollTop = 0
        // Simulate WAAPI starting at 0fr: root.scrollHeight is still <= clientHeight at click time.
        fireEvent.click(screen.getByTestId("thought-toggle"))
        await paint()

        // Now animation grows the scroller and another delta arrives.
        setScrollBox(root, { scrollHeight: size === "long-thought" ? 1600 : 700 })
        emit([{ kind: "delta", message_id: "m1", text: "Short delta\nmore output" }], "t1")
        if (size === "long-thought") {
          await paint()
          expect(root.scrollTop).toBe(0)
          expect(screen.getByTestId("jump-to-latest")).toBeInTheDocument()
        } else {
          await waitFor(() => expect(root.scrollTop).toBeGreaterThanOrEqual(300))
          expect(screen.queryByTestId("jump-to-latest")).toBeNull()
        }
      } finally {
        shSpy.mockRestore()
      }
    },
  )

  it.each(["read-turnnav", "follow-turnnav", "read-old-process", "read-hist-thought", "read-find"] as const)(
    "keeps manual scroll into a live continuation held after chrome actions (%s)",
    async (origin) => {
      const initial = reduceEvents(emptyTranscript(), [
        { thread_id: "scroll-test", turn_id: "t0", agent_id: "manager", seq: 1, kind: "user_message", text: "Turn 0", created_at: "2026-12-30T00:00:01Z" },
        { thread_id: "scroll-test", turn_id: "t0", agent_id: "manager", seq: 2, kind: "agent_message", message_id: "m0", text: "Short T0", created_at: "2026-12-30T00:00:02Z" },
        { thread_id: "scroll-test", turn_id: "t0", agent_id: "manager", seq: 3, kind: "done", text: "Short T0", created_at: "2026-12-30T00:00:03Z" },
        { thread_id: "scroll-test", turn_id: "t1", agent_id: "manager", seq: 4, kind: "user_message", text: "Turn 1", created_at: "2026-12-30T00:00:04Z" },
        { thread_id: "scroll-test", turn_id: "t1", agent_id: "manager", seq: 5, kind: "reasoning", text: "Old T1 thought", created_at: "2026-12-30T00:00:05Z" },
        { thread_id: "scroll-test", turn_id: "t1", agent_id: "manager", seq: 6, kind: "agent_message", message_id: "m1", text: "Long T1 answer", created_at: "2026-12-30T00:00:06Z" },
        { thread_id: "scroll-test", turn_id: "t1", agent_id: "manager", seq: 7, kind: "done", text: "Long T1 answer", created_at: "2026-12-30T00:00:07Z" },
      ])
      let liveTop = 900
      let findQuery = ""
      let state = initial
      const view = render(<Transcript state={state} loaded findQuery={findQuery} findIndex={0} onSelectAgent={() => {}} />)
      const root = screen.getByTestId("transcript")
      setScrollBox(root, { clientHeight: 400, scrollHeight: 2400 })
      const emptyRect = { top: 0, bottom: 0, left: 0, right: 0, width: 0, height: 0, x: 0, y: 0, toJSON: () => ({}) } as DOMRect
      const rectSpy = vi.spyOn(HTMLElement.prototype, "getBoundingClientRect").mockImplementation(function (this: HTMLElement) {
        if (this === root) return { top: 0, bottom: 400, left: 0, right: 800, width: 800, height: 400, x: 0, y: 0, toJSON: () => ({}) } as DOMRect
        if (this.dataset.slot === "process-rows" && this.closest("[data-live=true]")) {
          return { top: liveTop, bottom: liveTop + 600, left: 0, right: 800, width: 800, height: 600, x: 0, y: liveTop, toJSON: () => ({}) } as DOMRect
        }
        return emptyRect
      })
      const push = (events: Array<Record<string, unknown>>, nextQuery = findQuery) => {
        findQuery = nextQuery
        state = reduceEvents(state, events.map((ev, i) => ({
          thread_id: "scroll-test", turn_id: "t2", agent_id: "manager",
          seq: ev.kind === "reasoning_delta" ? 0 : 8 + i, created_at: "2026-12-30T00:01:00Z", ...ev,
        })) as Parameters<typeof reduceEvents>[1])
        view.rerender(<Transcript state={state} loaded findQuery={findQuery} findIndex={0} onSelectAgent={() => {}} />)
      }
      try {
        await paint()
        if (origin !== "follow-turnnav") {
          fireEvent.wheel(root, { deltaY: -120 })
          root.scrollTop = 200
          fireEvent.scroll(root)
          await paint()
        }
        if (origin === "read-hist-thought") {
          fireEvent.click(screen.getByTestId("turn-process"))
          await paint()
        }
        setScrollBox(root, { scrollHeight: 3600 })
        push([{ kind: "goal_continued", text: "Continue" }, { kind: "reasoning_delta", text: "Live T2 thinking" }])
        await paint()
        if (origin === "read-turnnav" || origin === "follow-turnnav") {
          fireEvent.click(screen.getByTestId("turn-nav").querySelector('[data-turn-nav-tick="t0"]')!)
          fireEvent.scroll(root)
        } else if (origin === "read-old-process") {
          fireEvent.click(screen.getByTestId("turn-process"))
        } else if (origin === "read-hist-thought") {
          fireEvent.click(screen.getAllByTestId("thought-toggle")[0])
        } else {
          push([], "Long T1 answer")
          await paint()
          push([], "")
        }
        await paint()
        liveTop = 50
        root.scrollTop = 1800
        fireEvent.scroll(root)
        await paint()
        push([
          { kind: "reasoning", seq: 9, text: "Live T2 thinking" },
          { kind: "agent_message", seq: 10, message_id: "m2", text: "Short T2 reply" },
          { kind: "done", seq: 11, text: "Short T2 reply" },
        ])
        await paint()
        expect(screen.getAllByTestId("thought-scroll").some((el) => el.textContent?.includes("Live T2 thinking"))).toBe(true)
        fireEvent.click(screen.getByTestId("jump-to-latest"))
        await waitFor(() => expect(screen.getAllByTestId("turn-process").at(-1)).toHaveAttribute("aria-expanded", "false"))
      } finally {
        rectSpy.mockRestore()
      }
    },
  )

  it.each(["turnnav-overlap-no-scroll", "turnnav-overlap-then-scroll", "hold-then-turnnav-away", "history-prepend-overlap"] as const)(
    "distinguishes programmatic navigation and history prepend from manual live-process reading (%s)",
    async (mode) => {
      const initial = reduceEvents(emptyTranscript(), [
        { thread_id: "scroll-test", turn_id: "t0", agent_id: "manager", seq: 1, kind: "user_message", text: "Turn 0", created_at: "2026-12-30T00:00:01Z" },
        { thread_id: "scroll-test", turn_id: "t0", agent_id: "manager", seq: 2, kind: "agent_message", message_id: "m0", text: "Short T0", created_at: "2026-12-30T00:00:02Z" },
        { thread_id: "scroll-test", turn_id: "t0", agent_id: "manager", seq: 3, kind: "done", text: "Short T0", created_at: "2026-12-30T00:00:03Z" },
        { thread_id: "scroll-test", turn_id: "t1", agent_id: "manager", seq: 4, kind: "user_message", text: "Turn 1", created_at: "2026-12-30T00:00:04Z" },
        { thread_id: "scroll-test", turn_id: "t1", agent_id: "manager", seq: 5, kind: "agent_message", message_id: "m1", text: "Short T1", created_at: "2026-12-30T00:00:05Z" },
        { thread_id: "scroll-test", turn_id: "t1", agent_id: "manager", seq: 6, kind: "done", text: "Short T1", created_at: "2026-12-30T00:00:06Z" },
      ])
      let liveTop = 260
      let navTop = 400
      let resolveOlder: (() => void) | undefined
      if (mode === "history-prepend-overlap") {
        act(() => useApp.setState({
          historyHasMore: true,
          historyLoading: false,
          loadOlder: vi.fn(() => new Promise<void>((r) => { resolveOlder = r })),
        }))
      }
      const { root, emit, show, getState } = await streamView(initial, { scrollHeight: 2400 })
      const emptyRect = { top: 0, bottom: 0, left: 0, right: 0, width: 0, height: 0, x: 0, y: 0, toJSON: () => ({}) } as DOMRect
      const rectSpy = vi.spyOn(HTMLElement.prototype, "getBoundingClientRect").mockImplementation(function (this: HTMLElement) {
        if (this === root) return { top: 0, bottom: 400, left: 0, right: 800, width: 800, height: 400, x: 0, y: 0, toJSON: () => ({}) } as DOMRect
        if (this.dataset.turnNav === "t1") return { top: navTop - root.scrollTop, bottom: navTop + 40 - root.scrollTop, left: 0, right: 800, width: 800, height: 40, x: 0, y: navTop - root.scrollTop, toJSON: () => ({}) } as DOMRect
        if (this.dataset.slot === "process-rows" && this.closest("[data-live=true]")) {
          return { top: liveTop, bottom: liveTop + 600, left: 0, right: 800, width: 800, height: 600, x: 0, y: liveTop, toJSON: () => ({}) } as DOMRect
        }
        return emptyRect
      })
      try {
        setScrollBox(root, { scrollHeight: 3600 })
        emit([{ kind: "goal_continued", text: "Continue" }, { kind: "reasoning_delta", text: "Live T2 thinking" }], "t2")
        await paint()
        if (mode === "hold-then-turnnav-away") {
          liveTop = 50
          fireEvent.wheel(root, { deltaY: -120 })
          root.scrollTop = 1800
          fireEvent.scroll(root)
          await paint()
          liveTop = 1200
          fireEvent.click(screen.getByTestId("turn-nav").querySelector('[data-turn-nav-tick="t0"]')!)
          fireEvent.scroll(root)
        } else if (mode === "history-prepend-overlap") {
          fireEvent.click(screen.getByTestId("turn-nav").querySelector('[data-turn-nav-tick="t1"]')!)
          fireEvent.scroll(root)
          await paint()
          // Move into sentinel trigger band via TurnNav-anchored top (>=48) without user scroll holding T2
          navTop = 60
          fireEvent.click(screen.getByTestId("turn-nav").querySelector('[data-turn-nav-tick="t1"]')!)
          fireEvent.scroll(root)
          await paint()
          act(() => useApp.setState({ historyLoading: true }))
          setScrollBox(root, { scrollHeight: 4200 })
          show(reduceEvents(getState(), [
            { thread_id: "scroll-test", turn_id: "t-1", agent_id: "manager", seq: 0, kind: "notice", text: "Older page", created_at: "2026-12-30T00:00:00Z" },
          ]))
          act(() => useApp.setState({ historyLoading: false, historyHasMore: false }))
          resolveOlder?.()
          fireEvent.scroll(root)
        } else {
          fireEvent.click(screen.getByTestId("turn-nav").querySelector('[data-turn-nav-tick="t1"]')!)
          await paint()
          fireEvent.scroll(root)
          await paint()
          if (mode === "turnnav-overlap-then-scroll") {
            root.scrollTop = 1400
            fireEvent.scroll(root)
          }
        }
        await paint()
        emit([
          { kind: "reasoning", text: "Live T2 thinking" },
          { kind: "agent_message", message_id: "m2", text: "Short T2 reply" },
          { kind: "done", text: "Short T2 reply" },
        ], "t2")
        await paint()
        if (mode === "turnnav-overlap-then-scroll") {
          expect(screen.getByTestId("thought-scroll")).toBeVisible()
        } else {
          expect(screen.getByTestId("turn-process")).toHaveAttribute("aria-expanded", "false")
          expect(screen.queryByTestId("thought-scroll")).toBeNull()
        }
      } finally {
        rectSpy.mockRestore()
      }
    },
  )
})
