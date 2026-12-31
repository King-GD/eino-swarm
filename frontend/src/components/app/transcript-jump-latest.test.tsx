import { act, fireEvent, render, screen, waitFor } from "@testing-library/react"
import { afterEach, beforeEach, describe, expect, it, onTestFinished, vi } from "vitest"

import { Transcript } from "./transcript"
import { emptyTranscript, reduceEvents, type Block } from "@/lib/transcript"
import { useApp } from "@/store/app"
import {
  answer,
  goalView,
  longAnswerView,
  mockAssistantRects,
  paint,
  resetScrollApp,
  setScrollBox,
  transcript,
} from "./transcript-follow-test-helpers"

describe("Transcript returning to the live edge", () => {
  beforeEach(() => resetScrollApp("scroll-test"))
  afterEach(() => resetScrollApp(undefined))

  it("holds live process rows open while reading and folds them on return", async () => {
    const { root, send } = await goalView()
    send("first", "reasoning_delta")
    const first = screen.getByTestId("thought-scroll")
    fireEvent.wheel(root, { deltaY: -100 })
    send("first", "reasoning", "agent_message", "done")
    send("second", "goal_continued", "reasoning_delta", "reasoning", "agent_message", "done")
    expect(first.isConnected).toBe(true)
    fireEvent.click(screen.getByTestId("jump-to-latest"))
    await waitFor(() => expect(screen.queryByTestId("thought-scroll")).toBeNull())
  })

  it("keeps the live answer anchored through a separate goal_complete", async () => {
    const { root, send } = await goalView()
    send("first", "agent_message")
    const opening = screen.getByTestId("assistant-message")
    for (const event of ["goal_complete", "done"]) {
      send("first", event)
      await paint()
      expect(root.scrollTop).toBe(600)
      expect(screen.getByTestId("assistant-message")).toBe(opening)
      expect(screen.getByTestId("jump-to-latest")).toBeInTheDocument()
    }
  })

  it("follows a live tool after long commentary and re-anchors if the turn ends without a newer answer", async () => {
    const { root, send } = await goalView()
    send("first", "agent_message")
    const opening = screen.getByTestId("assistant-message")
    expect(root.scrollTop).toBe(600)
    expect(screen.getByTestId("jump-to-latest")).toBeInTheDocument()
    for (const event of ["tool_call", "tool_result"]) {
      send("first", event)
      await waitFor(() => expect(root.scrollTop).toBeGreaterThanOrEqual(1400))
      expect(screen.getByTestId("assistant-message")).toBe(opening)
      expect(screen.queryByTestId("jump-to-latest")).toBeNull()
    }
    send("first", "done")
    await paint()
    expect(root.scrollTop).toBe(600)
    expect(screen.getByTestId("assistant-message")).toBe(opening)
    expect(screen.getByTestId("jump-to-latest")).toBeInTheDocument()
  })

  it.each(["async", "batched"] as const)("follows tool and thinking after long commentary, then anchors the final long answer (%s)", async (delivery) => {
    const { root, emit } = await goalView()
    emit([{ kind: "agent_message", message_id: "m1", text: "First answer" }])
    await paint()
    expect(root.scrollTop).toBe(600)
    expect(screen.getByTestId("jump-to-latest")).toBeInTheDocument()

    Object.defineProperty(root, "scrollHeight", { configurable: true, value: 2200 })
    const continuation = [
      { kind: "tool_call", tool_call_id: "tc1", text: "exec {}" },
      { kind: "tool_result", tool_call_id: "tc1", text: "ok" },
      { kind: "reasoning_delta", message_id: "m2", text: "Next thought" },
    ]
    if (delivery === "async") {
      for (const ev of continuation) {
        emit([ev])
        await waitFor(() => expect(root.scrollTop).toBeGreaterThanOrEqual(1800))
        expect(screen.queryByTestId("jump-to-latest")).toBeNull()
      }
    } else {
      emit(continuation)
      await waitFor(() => expect(root.scrollTop).toBeGreaterThanOrEqual(1800))
      expect(screen.queryByTestId("jump-to-latest")).toBeNull()
    }

    Object.defineProperty(root, "scrollHeight", { configurable: true, value: 3400 })
    emit([
      { kind: "reasoning", message_id: "m2", text: "Next thought" },
      { kind: "agent_message", message_id: "m2", text: "Second answer" },
      { kind: "done", text: "Second answer" },
    ])
    await paint()
    expect(root.scrollTop).toBe(2100)
    expect(screen.getByTestId("jump-to-latest")).toBeInTheDocument()
  })

  it("preserves reader scroll-up and explicit return across mid-turn tool and thinking", async () => {
    const { root, emit } = await goalView()
    emit([{ kind: "agent_message", message_id: "m1", text: "First answer" }])
    await paint()
    expect(root.scrollTop).toBe(600)

    fireEvent.wheel(root, { deltaY: -300 })
    root.scrollTop = 300
    fireEvent.scroll(root)
    Object.defineProperty(root, "scrollHeight", { configurable: true, value: 2200 })
    emit([
      { kind: "tool_call", tool_call_id: "tc1", text: "exec {}" },
      { kind: "tool_result", tool_call_id: "tc1", text: "ok" },
      { kind: "reasoning_delta", message_id: "m2", text: "Next thought" },
    ])
    await paint()
    expect(root.scrollTop).toBe(300)
    expect(screen.getByTestId("jump-to-latest")).toBeInTheDocument()

    fireEvent.click(screen.getByTestId("jump-to-latest"))
    await waitFor(() => expect(root.scrollTop).toBeGreaterThanOrEqual(1800))
    Object.defineProperty(root, "scrollHeight", { configurable: true, value: 3400 })
    emit([
      { kind: "reasoning", message_id: "m2", text: "Next thought" },
      { kind: "agent_message", message_id: "m2", text: "Second answer" },
    ])
    await paint()
    expect(root.scrollTop).toBe(2100)
    expect(screen.getByTestId("jump-to-latest")).toBeInTheDocument()

    fireEvent.click(screen.getByTestId("jump-to-latest"))
    await waitFor(() => expect(root.scrollTop).toBeGreaterThanOrEqual(3000))
    emit([{ kind: "done", text: "Second answer" }])
    await waitFor(() => expect(root.scrollTop).toBeGreaterThanOrEqual(3000))
    expect(screen.queryByTestId("jump-to-latest")).toBeNull()
  })

  it.each(["scroll", "button"] as const)("restores normal follow when returning during thinking so a later long answer still anchors (%s)", async (mode) => {
    const { root, emit } = await goalView()
    emit([{ kind: "reasoning_delta", message_id: "m1", text: "Thinking through steps" }])
    await paint()
    fireEvent.wheel(root, { deltaY: -300 })
    root.scrollTop = 900
    fireEvent.scroll(root)
    emit([{ kind: "reasoning_delta", message_id: "m1", text: "Thinking through more steps" }])
    await paint()
    if (mode === "button") {
      fireEvent.click(screen.getByTestId("jump-to-latest"))
    } else {
      root.scrollTop = 1400
      fireEvent.scroll(root)
    }
    await waitFor(() => expect(root.scrollTop).toBeGreaterThanOrEqual(1400))
    expect(screen.queryByTestId("jump-to-latest")).toBeNull()

    emit([
      { kind: "reasoning", message_id: "m1", text: "Thinking through more steps" },
      { kind: "agent_message", message_id: "m1", text: "First answer" },
      { kind: "done", text: "First answer" },
    ])
    await paint()
    expect(root.scrollTop).toBe(600)
    expect(screen.getByTestId("jump-to-latest")).toBeInTheDocument()
  })

  it("does not let explicit bottom on an earlier long commentary pollute a later long answer in the same turn", async () => {
    const { root, emit } = await goalView()
    emit([{ kind: "agent_message", message_id: "m1", text: "First answer" }])
    await paint()
    expect(root.scrollTop).toBe(600)

    fireEvent.click(screen.getByTestId("jump-to-latest"))
    await waitFor(() => expect(root.scrollTop).toBeGreaterThanOrEqual(1400))
    expect(screen.queryByTestId("jump-to-latest")).toBeNull()

    Object.defineProperty(root, "scrollHeight", { configurable: true, value: 3400 })
    emit([
      { kind: "tool_call", tool_call_id: "tc1", text: "exec {}" },
      { kind: "tool_result", tool_call_id: "tc1", text: "ok" },
      { kind: "reasoning", message_id: "m2", text: "Checking final output" },
      { kind: "agent_message", message_id: "m2", text: "Second answer" },
      { kind: "done", text: "Second answer" },
    ])
    await paint()
    expect(root.scrollTop).toBe(2100)
    expect(screen.getByTestId("jump-to-latest")).toBeInTheDocument()
  })

  it("does not skip long-answer opening after a small scroll nudge while the answer is still short", async () => {
    const view = render(<Transcript state={emptyTranscript()} loaded onSelectAgent={() => {}} />)
    const root = screen.getByTestId("transcript")
    Object.defineProperty(root, "clientHeight", { configurable: true, value: 400 })
    Object.defineProperty(root, "scrollHeight", { configurable: true, value: 1800 })
    let answerHeight = 120
    const rect = HTMLElement.prototype.getBoundingClientRect
    const measure = vi.spyOn(HTMLElement.prototype, "getBoundingClientRect").mockImplementation(function (this: HTMLElement) {
      if (this.dataset.slot === "assistant-message") {
        return new DOMRect(0, 1200 - root.scrollTop, 500, answerHeight)
      }
      return rect.call(this)
    })
    onTestFinished(() => measure.mockRestore())
    await paint()

    let state = reduceEvents(emptyTranscript(), [
      { thread_id: "scroll-test", turn_id: "first", agent_id: "manager", kind: "user_message", seq: 1, text: "Ask", created_at: "2026-11-02T00:00:00Z" },
      { thread_id: "scroll-test", turn_id: "first", agent_id: "manager", kind: "delta", message_id: "m1", seq: 0, text: "Short start", created_at: "2026-11-02T00:00:00Z" },
    ])
    view.rerender(<Transcript state={state} loaded onSelectAgent={() => {}} />)
    await waitFor(() => expect(root.scrollTop).toBeGreaterThanOrEqual(1400))

    // Small scroll nudge near bottom while answer is still shorter than viewport
    root.scrollTop = 1390
    fireEvent.scroll(root)
    root.scrollTop = 1400
    fireEvent.scroll(root)

    // Answer then grows taller than viewport and finishes
    answerHeight = 900
    Object.defineProperty(root, "scrollHeight", { configurable: true, value: 2400 })
    state = reduceEvents(state, [
      { thread_id: "scroll-test", turn_id: "first", agent_id: "manager", kind: "agent_message", message_id: "m1", seq: 2, text: "Long final answer", created_at: "2026-11-02T00:00:00Z" },
      { thread_id: "scroll-test", turn_id: "first", agent_id: "manager", kind: "done", seq: 3, text: "Long final answer", created_at: "2026-11-02T00:00:00Z" },
    ])
    view.rerender(<Transcript state={state} loaded onSelectAgent={() => {}} />)
    await paint()
    expect(root.scrollTop).toBe(1200)
    expect(screen.getByTestId("jump-to-latest")).toBeInTheDocument()
  })

  it("anchors at opening when a long answer arrives mid-return after clicking jump during thinking", async () => {
    const view = render(<Transcript state={emptyTranscript()} loaded onSelectAgent={() => {}} />)
    const root = screen.getByTestId("transcript")
    Object.defineProperty(root, "clientHeight", { configurable: true, value: 400 })
    Object.defineProperty(root, "scrollHeight", { configurable: true, value: 2400 })
    const rect = HTMLElement.prototype.getBoundingClientRect
    const measure = vi.spyOn(HTMLElement.prototype, "getBoundingClientRect").mockImplementation(function (this: HTMLElement) {
      if (this.dataset.slot === "assistant-message") {
        return new DOMRect(0, 1400 - root.scrollTop, 500, 900)
      }
      return rect.call(this)
    })
    onTestFinished(() => measure.mockRestore())
    await paint()

    let state = reduceEvents(emptyTranscript(), [
      { thread_id: "scroll-test", turn_id: "first", agent_id: "manager", kind: "user_message", seq: 1, text: "Ask", created_at: "2026-11-02T00:00:00Z" },
      { thread_id: "scroll-test", turn_id: "first", agent_id: "manager", kind: "reasoning_delta", message_id: "m1", seq: 0, text: "Thinking line 1", created_at: "2026-11-02T00:00:00Z" },
    ])
    view.rerender(<Transcript state={state} loaded onSelectAgent={() => {}} />)
    await waitFor(() => expect(root.scrollTop).toBeGreaterThanOrEqual(2000))

    // Reader scrolls up during thinking and receives more thinking so Jump to latest appears
    fireEvent.wheel(root, { deltaY: -300 })
    root.scrollTop = 1200
    fireEvent.scroll(root)
    state = reduceEvents(state, [
      { thread_id: "scroll-test", turn_id: "first", agent_id: "manager", kind: "reasoning_delta", message_id: "m1", seq: 0, text: "Thinking line 1\nThinking line 2", created_at: "2026-11-02T00:00:00Z" },
    ])
    view.rerender(<Transcript state={state} loaded onSelectAgent={() => {}} />)
    await paint()

    // Click Jump to latest while thinking is active (return animation in flight)
    fireEvent.click(screen.getByTestId("jump-to-latest"))
    // Before return finishes, the overflowing final answer arrives
    Object.defineProperty(root, "scrollHeight", { configurable: true, value: 2600 })
    state = reduceEvents(state, [
      { thread_id: "scroll-test", turn_id: "first", agent_id: "manager", kind: "reasoning", message_id: "m1", seq: 2, text: "Thinking line 1\nThinking line 2", created_at: "2026-11-02T00:00:00Z" },
      { thread_id: "scroll-test", turn_id: "first", agent_id: "manager", kind: "agent_message", message_id: "m1", seq: 3, text: "Long final answer", created_at: "2026-11-02T00:00:00Z" },
      { thread_id: "scroll-test", turn_id: "first", agent_id: "manager", kind: "done", seq: 4, text: "Long final answer", created_at: "2026-11-02T00:00:00Z" },
    ])
    view.rerender(<Transcript state={state} loaded onSelectAgent={() => {}} />)
    await paint()
    expect(root.scrollTop).toBe(1400)
    expect(screen.getByTestId("jump-to-latest")).toBeInTheDocument()
  })

  it("moves the opening to the next answer in the same turn", async () => {
    const { root, show } = await longAnswerView()
    const first = answer("a")
    show(transcript([first]))
    expect(root.scrollTop).toBe(600)
    Object.defineProperty(root, "scrollHeight", { configurable: true, value: 3400 })
    show(transcript([first, { ...answer("b"), text: "Second answer" }]))
    expect(root.scrollTop).toBe(2100)
  })

  it.each(["goal_idle", "goal_capped"])("keeps the answer across a separate %s slice", async (kind) => {
    const { root, send } = await goalView()
    send("first", "agent_message", "done")
    expect(root.scrollTop).toBe(600)
    send("first", kind)
    await paint()
    expect(root.scrollTop).toBe(600)
    expect(screen.getByTestId("jump-to-latest")).toBeInTheDocument()
  })

  it("keeps a reduced-motion reader in history through completion and auto-continuation", async () => {
    const { root, send } = await goalView()
    vi.stubGlobal("matchMedia", (query: string) => ({ matches: query.includes("prefers-reduced-motion") }))
    onTestFinished(() => { vi.unstubAllGlobals() })
    send("first", "agent_message", "goal_idle", "done")
    expect(root.scrollTop).toBe(600)
    fireEvent.click(screen.getByTestId("jump-to-latest"))
    expect(root.scrollTop).toBeGreaterThanOrEqual(1400)
    fireEvent.wheel(root, { deltaY: -300 })
    root.scrollTop = 1100
    fireEvent.scroll(root)
    send("second", "goal_continued", "agent_message", "done")
    expect(root.scrollTop).toBe(1100)
    expect(screen.getByTestId("jump-to-latest")).toBeInTheDocument()
  })

  it("does not unpin when a passive shrink-then-grow clamp precedes the async scroll event", async () => {
    const view = render(<Transcript state={transcript()} loaded onSelectAgent={() => {}} />)
    const root = screen.getByTestId("transcript")
    Object.defineProperty(root, "clientHeight", { configurable: true, value: 400 })
    Object.defineProperty(root, "scrollHeight", { configurable: true, value: 1680 })
    await paint()
    await waitFor(() => expect(root.scrollTop).toBeGreaterThanOrEqual(1280))
    // Simulate composer/placeholder shrink clamping scrollTop down by 35px right
    // before new content grows scrollHeight and the browser fires the async scroll.
    root.scrollTop = 1245
    Object.defineProperty(root, "scrollHeight", { configurable: true, value: 1800 })
    view.rerender(<Transcript state={transcript([{ ...answer("t"), kind: "reasoning", text: "Thinking", streaming: true }])} loaded onSelectAgent={() => {}} />)
    fireEvent.scroll(root)
    await waitFor(() => expect(root.scrollTop).toBeGreaterThanOrEqual(1400))
    expect(screen.queryByTestId("jump-to-latest")).toBeNull()
  })

  it.each(["pointer", "touch", "keyboard"] as const)("preserves active %s scroll-up takeover during live growth", async (gesture) => {
    const view = render(<Transcript state={transcript()} loaded onSelectAgent={() => {}} />)
    const root = screen.getByTestId("transcript")
    Object.defineProperty(root, "clientHeight", { configurable: true, value: 400 })
    Object.defineProperty(root, "scrollHeight", { configurable: true, value: 1800 })
    await paint()
    await waitFor(() => expect(root.scrollTop).toBeGreaterThanOrEqual(1400))
    if (gesture === "pointer") fireEvent.pointerDown(root)
    else if (gesture === "touch") fireEvent.touchStart(root)
    else fireEvent.keyDown(window, { key: "PageUp" })
    root.scrollTop = 900
    Object.defineProperty(root, "scrollHeight", { configurable: true, value: 2000 })
    view.rerender(<Transcript state={transcript([{ ...answer("t"), kind: "reasoning", text: "Growing", streaming: true }])} loaded onSelectAgent={() => {}} />)
    fireEvent.scroll(root)
    if (gesture === "pointer") fireEvent.pointerUp(window)
    else if (gesture === "touch") fireEvent.touchEnd(window)
    else fireEvent.keyUp(window, { key: "PageUp" })
    Object.defineProperty(root, "scrollHeight", { configurable: true, value: 2200 })
    view.rerender(<Transcript state={transcript([{ ...answer("t"), kind: "reasoning", text: "Growing more", streaming: true }])} loaded onSelectAgent={() => {}} />)
    await paint()
    expect(root.scrollTop).toBe(900)
    expect(screen.getByTestId("jump-to-latest")).toBeInTheDocument()
  })

  it.each(["pointer", "pointercancel", "touch", "touchcancel", "keyboard", "blur"] as const)(
    "replays a missed long-answer opening after a non-scrolling %s hold ends",
    async (gesture) => {
      const { root, show } = await longAnswerView()
      show(transcript([{ ...answer("t"), kind: "reasoning", text: "Long thinking", streaming: true }]))
      await waitFor(() => expect(root.scrollTop).toBeGreaterThanOrEqual(1400))

      if (gesture === "pointer" || gesture === "pointercancel" || gesture === "blur") fireEvent.pointerDown(root)
      else if (gesture === "touch" || gesture === "touchcancel") fireEvent.touchStart(root)
      else fireEvent.keyDown(window, { key: "PageDown" })

      // Final batch arrives while held without moving or scrolling.
      const finalState = transcript([
        { ...answer("t"), kind: "reasoning", text: "Long thinking", streaming: false },
        { ...answer("a"), text: "Long final answer" },
      ])
      finalState.turns = [{ id: "current", userText: "Current request", agentIds: [], status: "done", endedAt: "2026-11-02T00:00:05Z" }]
      show(finalState)
      await paint()
      expect(root.scrollTop).toBeGreaterThanOrEqual(1400)

      if (gesture === "pointer") fireEvent.pointerUp(window)
      else if (gesture === "pointercancel") fireEvent.pointerCancel(window)
      else if (gesture === "touch") fireEvent.touchEnd(window)
      else if (gesture === "touchcancel") fireEvent.touchCancel(window)
      else if (gesture === "keyboard") fireEvent.keyUp(window, { key: "PageDown" })
      else fireEvent.blur(window)

      await paint()
      expect(root.scrollTop).toBe(600)
      expect(screen.getByTestId("jump-to-latest")).toBeInTheDocument()
    },
  )

  it("does not pull back when a delayed scroll event arrives after gesture release", async () => {
    const { root, show } = await longAnswerView()
    show(transcript([{ ...answer("t"), kind: "reasoning", text: "Thinking", streaming: true }]))
    await waitFor(() => expect(root.scrollTop).toBeGreaterThanOrEqual(1400))

    // Upward scroll with scroll event delayed past keyUp must stay where the reader moved.
    fireEvent.keyDown(window, { key: "PageUp" })
    root.scrollTop = 900
    show(transcript([{ ...answer("t"), kind: "reasoning", text: "Thinking more", streaming: true }]))
    fireEvent.keyUp(window, { key: "PageUp" })
    await paint()
    expect(root.scrollTop).toBe(900)
    fireEvent.scroll(root)
    show(transcript([{ ...answer("t"), kind: "reasoning", text: "Thinking even more", streaming: true }]))
    await paint()
    expect(root.scrollTop).toBe(900)

    // Downward scroll from an anchored long answer to bottom with scroll event delayed past pointerUp.
    fireEvent.click(screen.getByTestId("jump-to-latest"))
    await waitFor(() => expect(root.scrollTop).toBeGreaterThanOrEqual(1400))
    show(transcript([answer("a")]))
    await paint()
    expect(root.scrollTop).toBe(600)
    fireEvent.pointerDown(root)
    root.scrollTop = 1400
    show(transcript([{ ...answer("a"), text: "Long answer updated" }]))
    fireEvent.pointerUp(window)
    await paint()
    expect(root.scrollTop).toBe(1400)
    fireEvent.scroll(root)
    await paint()
    expect(root.scrollTop).toBe(1400)
    expect(screen.queryByTestId("jump-to-latest")).toBeNull()
  })

  it("does not pull back on pointerup when the reader selected text inside the transcript", async () => {
    const { root, show } = await longAnswerView()
    show(transcript([{ ...answer("t"), kind: "reasoning", text: "Thinking", streaming: true }]))
    await waitFor(() => expect(root.scrollTop).toBeGreaterThanOrEqual(1400))

    fireEvent.pointerDown(root)
    const range = document.createRange()
    range.selectNodeContents(root.firstElementChild ?? root)
    const selSpy = vi.spyOn(window, "getSelection").mockReturnValue({
      isCollapsed: false,
      rangeCount: 1,
      getRangeAt: () => range,
    } as unknown as Selection)
    onTestFinished(() => selSpy.mockRestore())

    show(transcript([answer("a")]))
    fireEvent.pointerUp(window)
    await paint()
    expect(root.scrollTop).toBeGreaterThanOrEqual(1400)
  })

  it("unpins and keeps position when expanding a collapsed thought during a running turn, even if an update arrives between pointerdown and click", async () => {
    const view = render(<Transcript state={emptyTranscript()} loaded onSelectAgent={() => {}} />)
    const root = screen.getByTestId("transcript")
    Object.defineProperty(root, "clientHeight", { configurable: true, value: 400 })
    Object.defineProperty(root, "scrollHeight", { configurable: true, value: 1800 })
    await paint()

    let state = reduceEvents(emptyTranscript(), [
      { thread_id: "scroll-test", turn_id: "first", agent_id: "manager", kind: "user_message", seq: 1, text: "Inspect", created_at: "2026-11-02T00:00:00Z" },
      { thread_id: "scroll-test", turn_id: "first", agent_id: "manager", kind: "reasoning", message_id: "m1", seq: 2, text: "Detailed thought\nLine 2", created_at: "2026-11-02T00:00:00Z" },
      { thread_id: "scroll-test", turn_id: "first", agent_id: "manager", kind: "tool_call", tool_call_id: "tc1", seq: 3, text: 'exec({"command":"ls"})', created_at: "2026-11-02T00:00:00Z" },
    ])
    view.rerender(<Transcript state={state} loaded onSelectAgent={() => {}} />)
    await waitFor(() => expect(root.scrollTop).toBeGreaterThanOrEqual(1400))
    const pinnedTop = root.scrollTop

    const toggle = screen.getByTestId("thought-toggle")
    expect(toggle).toHaveAttribute("aria-expanded", "false")
    // Simulate pointerdown -> concurrent live update -> pointerup -> click
    fireEvent.pointerDown(toggle)
    Object.defineProperty(root, "scrollHeight", { configurable: true, value: 1900 })
    state = reduceEvents(state, [
      { thread_id: "scroll-test", turn_id: "first", agent_id: "manager", kind: "tool_result", tool_call_id: "tc1", seq: 4, text: "ok", created_at: "2026-11-02T00:00:00Z" },
    ])
    view.rerender(<Transcript state={state} loaded onSelectAgent={() => {}} />)
    fireEvent.pointerUp(window)
    fireEvent.click(toggle)

    // Expanding the long thought grows scrollHeight dramatically; viewport must not chase the bottom.
    Object.defineProperty(root, "scrollHeight", { configurable: true, value: 3600 })
    state = reduceEvents(state, [
      { thread_id: "scroll-test", turn_id: "first", agent_id: "manager", kind: "tool_call", tool_call_id: "tc2", seq: 5, text: 'exec({"command":"pwd"})', created_at: "2026-11-02T00:00:00Z" },
    ])
    view.rerender(<Transcript state={state} loaded onSelectAgent={() => {}} />)
    await paint()

    expect(toggle).toHaveAttribute("aria-expanded", "true")
    expect(root.scrollTop).toBe(pinnedTop)
    expect(screen.getByTestId("jump-to-latest")).toBeInTheDocument()
  })

  it("does not resume follow when shrinking content clamps a reader to the bottom", async () => {
    const { root, update } = await longAnswerView()
    update("First line")
    root.scrollTop = 400
    fireEvent.scroll(root)
    Object.defineProperty(root, "scrollHeight", { configurable: true, value: 400 })
    root.scrollTop = 0
    fireEvent.scroll(root)
    Object.defineProperty(root, "scrollHeight", { configurable: true, value: 1800 })
    update("First line and more")
    await paint()
    expect(root.scrollTop).toBe(0)
    expect(screen.getByTestId("jump-to-latest")).toBeInTheDocument()
  })

  it.each(["button", "scroll"])("limits the explicit %s return to its own goal turn", async (mode) => {
    const { root, send } = await goalView()
    send("first", "delta")
    if (mode === "button") fireEvent.click(screen.getByTestId("jump-to-latest"))
    else {
      root.scrollTop = 1400
      fireEvent.scroll(root)
    }
    send("first", "agent_message", "done", "goal_idle")
    await waitFor(() => expect(root.scrollTop).toBeGreaterThanOrEqual(1400))
    Object.defineProperty(root, "scrollHeight", { configurable: true, value: 3300 })
    send("second", "goal_continued", "agent_message", "done")
    expect(root.scrollTop).toBe(2100)
    send("first", "goal_capped")
    await paint()
    expect(root.scrollTop).toBe(2100)
    expect(screen.getByTestId("jump-to-latest")).toBeInTheDocument()
  })

  it("finishes returning to the live edge when an already-overflowing answer updates during the jump", async () => {
    const { root, update } = await longAnswerView()
    update("First line")
    await paint()
    expect(root.scrollTop).toBe(600)
    fireEvent.click(screen.getByTestId("jump-to-latest"))
    update("First line and more")
    await waitFor(() => expect(root.scrollTop).toBeGreaterThanOrEqual(1400))
    expect(screen.queryByTestId("jump-to-latest")).toBeNull()
  })

  it.each(["tool", "goal"])("anchors the completed answer before a trailing %s", async (mode) => {
    const { root, show, update } = await longAnswerView()
    if (mode === "goal") {
      update("First line")
      await paint()
      expect(root.scrollTop).toBe(600)
    }
    const end: Block = mode === "tool"
      ? { ...answer("tool"), kind: "tool", tool: { callId: "step", name: "exec", args: "{}", result: "ok", pending: false } }
      : { ...answer("goal"), kind: "notice", text: "Standing objective completed." }
    const state = transcript([answer("a"), end])
    state.turns = [{ id: "current", userText: "Current request", agentIds: [], status: "done", endedAt: end.at }]
    show(state)
    await paint()
    expect(screen.getByTestId("jump-to-latest")).toBeInTheDocument()
    expect(root.scrollTop).toBe(600)
  })

  it.each(["button", "scroll"])("keeps the opening readable until the reader returns by %s", async (mode) => {
    const { root, update } = await longAnswerView()
    update("First line")
    await paint()
    expect(root.scrollTop).toBeGreaterThan(400)
    expect(root.scrollTop).toBeLessThanOrEqual(600)
    update("First line and more")
    await paint()
    expect(root.scrollTop).toBeLessThanOrEqual(600)
    if (mode === "button") fireEvent.click(screen.getByTestId("jump-to-latest"))
    else {
      root.scrollTop = 1400
      fireEvent.scroll(root)
    }
    await waitFor(() => expect(root.scrollTop).toBeGreaterThanOrEqual(1400))
    expect(screen.queryByTestId("jump-to-latest")).toBeNull()
    Object.defineProperty(root, "scrollHeight", { configurable: true, value: 2600 })
    update("First line and more details")
    await waitFor(() => expect(root.scrollTop).toBeGreaterThanOrEqual(2200))
  })

  // The real hooks must agree about who owns the viewport. A rail target
  // used to remain active after following resumed and reclaim it on growth.
  it.each(["button", "scroll", "send"] as const)(
    "keeps following after returning by %s, even when an old navigation target exists",
    async (mode) => {
      const view = render(<Transcript state={transcript()} loaded onSelectAgent={() => {}} />)
      const root = screen.getByTestId("transcript")
      Object.defineProperty(root, "scrollHeight", { configurable: true, value: 2400 })
      Object.defineProperty(root, "clientHeight", { configurable: true, value: 400 })
      await paint()
      fireEvent.click(screen.getByRole("button", { name: "Earlier request" }))
      expect(root.scrollTop).toBe(0)
      const blocks = [answer("First update")]
      view.rerender(<Transcript state={transcript(blocks)} loaded onSelectAgent={() => {}} />)
      await paint()
      expect(screen.getByTestId("jump-to-latest")).toBeInTheDocument()

      if (mode === "button") {
        fireEvent.click(screen.getByTestId("jump-to-latest"))
      } else if (mode === "scroll") {
        root.scrollTop = 2000
        fireEvent.scroll(root)
      } else {
        blocks.push({ ...answer("New request"), kind: "user", turnId: "next" })
        view.rerender(<Transcript state={transcript(blocks)} loaded onSelectAgent={() => {}} />)
      }
      await paint()
      expect(screen.queryByTestId("jump-to-latest")).not.toBeInTheDocument()

      // Metadata arriving later also retries rail navigation, even without
      // a new token to trigger the transcript's follow effect.
      act(() => useApp.setState({ historyLoading: true }))
      await paint()
      await waitFor(() => expect(root.scrollTop).toBeGreaterThanOrEqual(2000))
      blocks.push(answer("Later update"))
      view.rerender(<Transcript state={transcript(blocks)} loaded onSelectAgent={() => {}} />)
      await paint()
      expect(root.scrollTop).toBeGreaterThanOrEqual(2000)
      expect(screen.queryByTestId("jump-to-latest")).not.toBeInTheDocument()
    },
  )

  it.each(["scroll-down-past", "scroll-up-to-older"] as const)(
    "preserves a held live process above the viewport while reading its answer and releases only when it is below (%s)",
    async (mode) => {
      let procTop = 50
      let procBottom = 650
      let state = reduceEvents(emptyTranscript(), [
        { thread_id: "scroll-test", turn_id: "t1", agent_id: "manager", seq: 1, kind: "user_message", text: "Prompt", created_at: "2026-12-30T00:00:01Z" },
        { thread_id: "scroll-test", turn_id: "t1", agent_id: "manager", seq: 0, kind: "reasoning_delta", text: "Long thinking", created_at: "2026-12-30T00:00:02Z" },
      ])
      const view = render(<Transcript state={state} loaded onSelectAgent={() => {}} />)
      const root = screen.getByTestId("transcript")
      setScrollBox(root, { clientHeight: 400, scrollHeight: 1600 })
      const emptyRect = { top: 0, bottom: 0, left: 0, right: 0, width: 0, height: 0, x: 0, y: 0, toJSON: () => ({}) } as DOMRect
      const rectSpy = vi.spyOn(HTMLElement.prototype, "getBoundingClientRect").mockImplementation(function (this: HTMLElement) {
        if (this === root) return { top: 0, bottom: 400, left: 0, right: 800, width: 800, height: 400, x: 0, y: 0, toJSON: () => ({}) } as DOMRect
        if (this.dataset.slot === "process-rows" && this.closest("[data-live=true]")) {
          return { top: procTop, bottom: procBottom, left: 0, right: 800, width: 800, height: procBottom - procTop, x: 0, y: procTop, toJSON: () => ({}) } as DOMRect
        }
        return emptyRect
      })
      const push = (events: Array<Record<string, unknown>>) => {
        state = reduceEvents(state, events.map((ev) => ({
          thread_id: "scroll-test", turn_id: "t1", agent_id: "manager", created_at: "2026-12-30T00:00:05Z", ...ev,
        })) as Parameters<typeof reduceEvents>[1])
        view.rerender(<Transcript state={state} loaded onSelectAgent={() => {}} />)
      }
      try {
        await paint()
        fireEvent.wheel(root, { deltaY: -120 })
        root.scrollTop = 420
        fireEvent.scroll(root)
        await paint()

        setScrollBox(root, { scrollHeight: 3600 })
        push([
          { seq: 2, kind: "reasoning", text: "Long thinking" },
          { seq: 0, kind: "delta", message_id: "m1", text: "Long streaming answer" },
        ])
        await paint()

        if (mode === "scroll-down-past") {
          procTop = -700
          procBottom = -100
          root.scrollTop = 1220
          fireEvent.scroll(root)
          await paint()
          expect(screen.getByTestId("thought-scroll")).toBeVisible()
          push([{ seq: 0, kind: "delta", message_id: "m1", text: "Long streaming answer\nmore" }])
          await paint()
          expect(screen.getByTestId("thought-scroll")).toBeVisible()
          push([
            { seq: 3, kind: "agent_message", message_id: "m1", text: "Long streaming answer\nmore" },
            { seq: 4, kind: "done", text: "Long streaming answer\nmore" },
          ])
          await paint()
          expect(screen.getByTestId("thought-scroll")).toBeVisible()
          fireEvent.click(screen.getByTestId("jump-to-latest"))
          await waitFor(() => expect(screen.getByTestId("turn-process")).toHaveAttribute("aria-expanded", "false"))
        } else {
          procTop = 900
          procBottom = 1500
          root.scrollTop = 0
          fireEvent.scroll(root)
          await paint()
          push([
            { seq: 3, kind: "agent_message", message_id: "m1", text: "Long streaming answer" },
            { seq: 4, kind: "done", text: "Long streaming answer" },
          ])
          await paint()
          expect(screen.getByTestId("turn-process")).toHaveAttribute("aria-expanded", "false")
          expect(screen.queryByTestId("thought-scroll")).toBeNull()
        }
      } finally {
        rectSpy.mockRestore()
      }
    },
  )

  it.each(["wheel-same", "button-same", "wheel-new-answer", "autofollow-same", "wheel-during-short"] as const)(
    "handles explicit bottom return during a trailing tool by answer identity (%s)",
    async (mode) => {
      let m1Height = mode === "wheel-during-short" ? 120 : 1200
      let state = reduceEvents(emptyTranscript(), [
        { thread_id: "scroll-test", turn_id: "t1", agent_id: "manager", seq: 1, kind: "user_message", text: "Run check", created_at: "2026-12-30T00:00:01Z" },
      ])
      const view = render(<Transcript state={state} loaded onSelectAgent={() => {}} />)
      const root = screen.getByTestId("transcript")
      setScrollBox(root, { clientHeight: 400, scrollHeight: 2400 })
      mockAssistantRects(root, (el) => {
        if (el.textContent?.includes("Answer two")) return { top: 1500, height: 1200 }
        return { top: 600, height: m1Height }
      })
      const push = (events: Array<Record<string, unknown>>) => {
        state = reduceEvents(state, events.map((ev) => ({
          thread_id: "scroll-test", turn_id: "t1", agent_id: "manager", created_at: "2026-12-30T00:00:05Z", ...ev,
        })) as Parameters<typeof reduceEvents>[1])
        view.rerender(<Transcript state={state} loaded onSelectAgent={() => {}} />)
      }
      await paint()
      push([
        { seq: 2, kind: "agent_message", message_id: "m1", text: "Answer one" },
        { seq: 3, kind: "tool_call", call_id: "tc1", tool: "read_file", text: '{"path":"a.txt"}' },
      ])
      await paint()

      if (mode !== "autofollow-same") {
        fireEvent.wheel(root, { deltaY: -120 })
        root.scrollTop = 1600
        fireEvent.scroll(root)
        await paint()
        push([{ seq: 4, kind: "tool_result", call_id: "tc1", tool: "read_file", text: "ok" }])
        await paint()
        if (mode === "button-same") {
          fireEvent.click(screen.getByTestId("jump-to-latest"))
        } else {
          root.scrollTop = 2000
          fireEvent.scroll(root)
        }
        await waitFor(() => expect(root.scrollTop).toBeGreaterThanOrEqual(2000))
      } else {
        push([{ seq: 4, kind: "tool_result", call_id: "tc1", tool: "read_file", text: "ok" }])
        await paint()
      }

      if (mode === "wheel-new-answer") {
        setScrollBox(root, { scrollHeight: 3400 })
        push([
          { seq: 5, kind: "agent_message", message_id: "m2", text: "Answer two" },
          { seq: 6, kind: "done", text: "Answer two" },
        ])
        await paint()
        expect(root.scrollTop).toBe(1500)
        expect(screen.getByTestId("jump-to-latest")).toBeInTheDocument()
      } else if (mode === "wheel-during-short") {
        m1Height = 1200
        push([
          { seq: 5, kind: "agent_message", message_id: "m1", text: "Answer one expanded" },
          { seq: 6, kind: "done", text: "Answer one expanded" },
        ])
        await paint()
        expect(root.scrollTop).toBe(600)
        expect(screen.getByTestId("jump-to-latest")).toBeInTheDocument()
      } else if (mode === "autofollow-same") {
        push([{ seq: 5, kind: "done", text: "Answer one" }])
        await paint()
        expect(root.scrollTop).toBe(600)
        expect(screen.getByTestId("jump-to-latest")).toBeInTheDocument()
      } else {
        push([{ seq: 5, kind: "done", text: "Answer one" }])
        await paint()
        expect(root.scrollTop).toBeGreaterThanOrEqual(2000)
        expect(screen.queryByTestId("jump-to-latest")).toBeNull()
      }
    },
  )

  it.each(["image-at-tail", "new-answer-after-image", "manual-up-then-return"] as const)(
    "keeps a generated image at the tail visible instead of jumping back to an earlier long answer (%s)",
    async (mode) => {
      let state = reduceEvents(emptyTranscript(), [
        { thread_id: "scroll-test", turn_id: "t1", agent_id: "manager", seq: 1, kind: "user_message", text: "Explain and draw", created_at: "2026-12-30T00:00:01Z" },
      ])
      const view = render(<Transcript state={state} loaded onSelectAgent={() => {}} />)
      const root = screen.getByTestId("transcript")
      setScrollBox(root, { clientHeight: 400, scrollHeight: 2400 })
      mockAssistantRects(root, (el) => {
        if (el.textContent?.includes("Summary after image")) return { top: 2100, height: 1200 }
        return { top: 600, height: 1200 }
      })
      const push = (events: Array<Record<string, unknown>>) => {
        state = reduceEvents(state, events.map((ev) => ({
          thread_id: "scroll-test", turn_id: "t1", agent_id: "manager", created_at: "2026-12-30T00:00:05Z", ...ev,
        })) as Parameters<typeof reduceEvents>[1])
        view.rerender(<Transcript state={state} loaded onSelectAgent={() => {}} />)
      }
      await paint()
      push([
        { seq: 2, kind: "agent_message", message_id: "m1", text: "Long commentary before image" },
        { seq: 3, kind: "tool_call", tool_call_id: "img1", text: 'generate_image({"prompt":"arch"})' },
        { seq: 4, kind: "image_generation", tool_call_id: "img1", text: "running" },
      ])
      await waitFor(() => expect(root.scrollTop).toBeGreaterThanOrEqual(2000))

      if (mode === "manual-up-then-return") {
        fireEvent.wheel(root, { deltaY: -120 })
        root.scrollTop = 900
        fireEvent.scroll(root)
        await paint()
      }

      setScrollBox(root, { scrollHeight: 2800 })
      push([
        { seq: 5, kind: "tool_result", tool_call_id: "img1", text: '{"ok":true}' },
        { seq: 6, kind: "image_generation", tool_call_id: "img1", text: "completed", images: [{ id: "m_img1", name: "arch.png", mime: "image/png" }] },
      ])
      await paint()

      if (mode === "image-at-tail") {
        expect(root.scrollTop).toBeGreaterThanOrEqual(2400)
        expect(screen.queryByTestId("jump-to-latest")).toBeNull()
        push([{ seq: 7, kind: "done", text: "Long commentary before image" }])
        await paint()
        expect(root.scrollTop).toBeGreaterThanOrEqual(2400)
        expect(screen.queryByTestId("jump-to-latest")).toBeNull()
      } else if (mode === "new-answer-after-image") {
        setScrollBox(root, { scrollHeight: 3800 })
        push([
          { seq: 7, kind: "agent_message", message_id: "m2", text: "Summary after image" },
          { seq: 8, kind: "done", text: "Summary after image" },
        ])
        await paint()
        expect(root.scrollTop).toBe(2100)
        expect(screen.getByTestId("jump-to-latest")).toBeInTheDocument()
      } else {
        push([{ seq: 7, kind: "done", text: "Long commentary before image" }])
        await paint()
        expect(root.scrollTop).toBe(900)
        expect(screen.getByTestId("jump-to-latest")).toBeInTheDocument()
        fireEvent.click(screen.getByTestId("jump-to-latest"))
        await waitFor(() => expect(root.scrollTop).toBeGreaterThanOrEqual(2400))
        expect(screen.queryByTestId("jump-to-latest")).toBeNull()
      }
    },
  )

  it.each([
    "normal-stop",
    "length-truncated",
    "recovered",
    "new-answer-after-old",
    "manual-up-then-jump",
    "ordinary-notice",
    "non-target-cancelled",
  ] as const)(
    "keeps unrecovered output-limit truncation notice visible while preserving recovery, newer answers, ordinary notices, non-target receipts, and manual reading (%s)",
    async (mode) => {
      useApp.setState({ locale: "en" })
      let state = reduceEvents(emptyTranscript(), [
        { thread_id: "scroll-test", turn_id: "t1", agent_id: "manager", seq: 1, kind: "user_message", text: "Write long report", created_at: "2026-12-30T00:00:01Z" },
      ])
      const view = render(<Transcript state={state} loaded onSelectAgent={() => {}} />)
      const root = screen.getByTestId("transcript")
      setScrollBox(root, { clientHeight: 400, scrollHeight: 2400 })
      mockAssistantRects(root, (el) => {
        if (el.textContent?.includes("New full answer")) return { top: 2100, height: 1200 }
        return { top: 600, height: 1200 }
      })
      const push = (events: Array<Record<string, unknown>>) => {
        state = reduceEvents(state, events.map((ev) => ({
          thread_id: "scroll-test", turn_id: "t1", agent_id: "manager", created_at: "2026-12-30T00:00:05Z", ...ev,
        })) as Parameters<typeof reduceEvents>[1])
        view.rerender(<Transcript state={state} loaded onSelectAgent={() => {}} />)
      }
      await paint()
      push([{ seq: 0, kind: "delta", message_id: "m1", text: "Long streamed answer" }])
      await paint()
      expect(root.scrollTop).toBe(600)

      const truncNone = JSON.stringify({ reason: "output_limit", detail: "output budget reached", recovery: "none" })
      const truncPending = JSON.stringify({ reason: "output_limit", detail: "output budget reached", recovery: "pending" })
      const truncRecovered = JSON.stringify({ reason: "output_limit", detail: "output budget reached", recovery: "recovered" })

      if (mode === "normal-stop") {
        push([
          { seq: 2, kind: "agent_message", message_id: "m1", text: "Long streamed answer" },
          { seq: 3, kind: "done", text: "Long streamed answer" },
        ])
        await paint()
        expect(root.scrollTop).toBe(600)
        expect(screen.getByTestId("jump-to-latest")).toBeInTheDocument()
      } else if (mode === "length-truncated") {
        push([
          { seq: 2, kind: "generation_interrupted", message_id: "m1", text: truncNone },
          { seq: 3, kind: "agent_message", message_id: "m1", text: "Long streamed answer" },
          { seq: 4, kind: "done", text: "Long streamed answer" },
        ])
        await waitFor(() => expect(root.scrollTop).toBeGreaterThanOrEqual(2000))
        expect(screen.getByTestId("generation-notice")).toBeInTheDocument()
        expect(screen.getByRole("button", { name: "Max completion tokens" })).toBeInTheDocument()
        expect(screen.queryByTestId("jump-to-latest")).toBeNull()
      } else if (mode === "recovered") {
        push([{ seq: 2, kind: "generation_interrupted", message_id: "m1", text: truncPending }])
        await waitFor(() => expect(root.scrollTop).toBeGreaterThanOrEqual(2000))
        push([
          { seq: 3, kind: "generation_recovered", message_id: "m1", text: truncRecovered },
          { seq: 4, kind: "agent_message", message_id: "m1", text: "Long streamed answer" },
          { seq: 5, kind: "done", text: "Long streamed answer" },
        ])
        await paint()
        expect(root.scrollTop).toBe(600)
        expect(screen.getByTestId("jump-to-latest")).toBeInTheDocument()
      } else if (mode === "new-answer-after-old") {
        push([
          { seq: 2, kind: "generation_interrupted", message_id: "m1", text: truncNone },
          { seq: 3, kind: "agent_message", message_id: "m1", text: "Long streamed answer" },
        ])
        await waitFor(() => expect(root.scrollTop).toBeGreaterThanOrEqual(2000))
        setScrollBox(root, { scrollHeight: 3800 })
        push([
          { seq: 4, kind: "agent_message", message_id: "m2", text: "New full answer" },
          { seq: 5, kind: "done", text: "New full answer" },
        ])
        await paint()
        expect(root.scrollTop).toBe(2100)
        expect(screen.getByTestId("jump-to-latest")).toBeInTheDocument()
      } else if (mode === "manual-up-then-jump") {
        fireEvent.wheel(root, { deltaY: -120 })
        root.scrollTop = 300
        fireEvent.scroll(root)
        await paint()
        push([
          { seq: 2, kind: "generation_interrupted", message_id: "m1", text: truncNone },
          { seq: 3, kind: "agent_message", message_id: "m1", text: "Long streamed answer" },
          { seq: 4, kind: "done", text: "Long streamed answer" },
        ])
        await paint()
        expect(root.scrollTop).toBe(300)
        expect(screen.getByTestId("jump-to-latest")).toBeInTheDocument()
        fireEvent.click(screen.getByTestId("jump-to-latest"))
        await waitFor(() => expect(root.scrollTop).toBeGreaterThanOrEqual(2000))
        expect(screen.getByRole("button", { name: "Max completion tokens" })).toBeInTheDocument()
        expect(screen.queryByTestId("jump-to-latest")).toBeNull()
      } else if (mode === "ordinary-notice") {
        push([
          { seq: 2, kind: "agent_message", message_id: "m1", text: "Long streamed answer" },
          { seq: 3, kind: "goal_edited", text: "" },
          { seq: 4, kind: "done", text: "Long streamed answer" },
        ])
        await paint()
        expect(root.scrollTop).toBe(600)
        expect(screen.getByTestId("jump-to-latest")).toBeInTheDocument()
      } else {
        push([
          { seq: 2, kind: "generation_interrupted", message_id: "m1", text: JSON.stringify({ reason: "cancelled", detail: "stopped", recovery: "none" }) },
          { seq: 3, kind: "error", err: "interrupted" },
        ])
        await paint()
        expect(root.scrollTop).toBe(600)
        expect(screen.getByTestId("jump-to-latest")).toBeInTheDocument()
      }
    },
  )

  it.each(["resize-before-scroll", "scroll-only-after-clamp", "user-up-before-scroll", "user-down-to-bottom"] as const)(
    "re-anchors opening after passive process-collapse clamp without overriding real user scrolls (%s)",
    async (mode) => {
      let state = reduceEvents(emptyTranscript(), [
        { thread_id: "scroll-test", turn_id: "t1", agent_id: "manager", seq: 1, kind: "user_message", text: "Explain", created_at: "2026-12-31T00:00:01Z" },
      ])
      const view = render(<Transcript state={state} loaded onSelectAgent={() => {}} />)
      const root = screen.getByTestId("transcript")
      let answerTop = 900
      setScrollBox(root, { clientHeight: 500, scrollHeight: 1600 })
      mockAssistantRects(root, () => ({ top: answerTop, height: 700 }))
      const push = (events: Array<Record<string, unknown>>) => {
        state = reduceEvents(state, events.map((ev) => ({ thread_id: "scroll-test", turn_id: "t1", agent_id: "manager", created_at: "2026-12-31T00:00:05Z", ...ev })) as Parameters<typeof reduceEvents>[1])
        view.rerender(<Transcript state={state} loaded onSelectAgent={() => {}} />)
      }
      await paint()
      push([{ seq: 2, kind: "reasoning", message_id: "m1", text: "Checking" }, { seq: 0, kind: "delta", message_id: "m1", text: "Long streamed answer" }])
      await paint()
      expect(root.scrollTop).toBe(900)
      const done = [{ seq: 3, kind: "agent_message", message_id: "m1", text: "Long streamed answer" }, { seq: 4, kind: "done", text: "Long streamed answer" }]
      if (mode === "resize-before-scroll" || mode === "scroll-only-after-clamp") {
        answerTop = 500
        setScrollBox(root, { clientHeight: 500, scrollHeight: 1200 })
        root.scrollTop = 700
        if (mode === "resize-before-scroll") push(done)
        fireEvent.scroll(root)
        await paint()
        expect(root.scrollTop).toBe(500)
        expect(screen.getByTestId("jump-to-latest")).toBeInTheDocument()
      } else {
        root.scrollTop = mode === "user-up-before-scroll" ? 700 : 1100
        push(done)
        fireEvent.scroll(root)
        await paint()
        expect(root.scrollTop).toBe(mode === "user-up-before-scroll" ? 700 : 1100)
        expect(Boolean(screen.queryByTestId("jump-to-latest"))).toBe(mode === "user-up-before-scroll")
      }
    },
  )
})
