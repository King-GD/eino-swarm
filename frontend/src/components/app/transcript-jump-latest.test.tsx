import { act, fireEvent, render, screen, waitFor } from "@testing-library/react"
import { afterEach, beforeEach, describe, expect, it, onTestFinished, vi } from "vitest"

import { Transcript } from "./transcript"
import { emptyTranscript, reduceEvents, type TranscriptState } from "@/lib/transcript"
import { useApp } from "@/store/app"
import {
  answer,
  goalView,
  followView,
  paint,
  resetScrollApp,
  setScrollBox,
  transcript,
} from "./transcript-follow-test-helpers"

async function streamView(
  initial: TranscriptState = emptyTranscript(),
  opts: {
    scrollHeight?: number
  } = {},
) {
  let state = initial
  let seq = Math.max(0, ...(initial.agents.manager?.blocks.map((b) => b.seq) ?? []))
  const view = render(<Transcript state={state} loaded onSelectAgent={() => {}} />)
  const root = screen.getByTestId("transcript")
  setScrollBox(root, { clientHeight: 400, scrollHeight: opts.scrollHeight ?? 2400 })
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
  return { root, emit }
}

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

  it("preserves reader scroll-up and explicit return across mid-turn tool and thinking", async () => {
    const { root, emit } = await goalView()
    emit([{ kind: "agent_message", message_id: "m1", text: "First answer" }])
    await paint()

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
    await waitFor(() => expect(root.scrollTop).toBeGreaterThanOrEqual(3000))
    emit([{ kind: "done", text: "Second answer" }])
    await waitFor(() => expect(root.scrollTop).toBeGreaterThanOrEqual(3000))
    expect(screen.queryByTestId("jump-to-latest")).toBeNull()
  })

  it.each(["scroll", "button"] as const)("restores normal follow when returning during thinking for the next answer (%s)", async (mode) => {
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
    await waitFor(() => expect(root.scrollTop).toBeGreaterThanOrEqual(1400))
    expect(screen.queryByTestId("jump-to-latest")).toBeNull()
  })

  it.each(["click", "bottom"])("holds both slices when only the second is visible and releases on %s", async (action) => {
    const { root, emit } = await streamView()
    emit([
      { kind: "user_message", text: "A" },
      { kind: "reasoning", text: "First step" },
      { turn_id: "b", kind: "agent_message", text: "Other turn" },
      { kind: "reasoning_delta", text: "Second step" },
    ])
    const rows = root.querySelectorAll<HTMLElement>("[data-slot=process-rows]")
    expect(rows).toHaveLength(2)
    vi.spyOn(root, "getBoundingClientRect").mockReturnValue(new DOMRect(0, 0, 500, 400))
    vi.spyOn(rows[0], "getBoundingClientRect").mockReturnValue(new DOMRect(0, -100, 500, 50))
    vi.spyOn(rows[1], "getBoundingClientRect").mockReturnValue(new DOMRect(0, 40, 500, 120))
    fireEvent.wheel(root, { deltaY: -120 })
    root.scrollTop = 1200
    fireEvent.scroll(root)
    emit([{ kind: "reasoning", text: "Second step" }, { kind: "agent_message", text: "Result" }, { kind: "done" }])
    await paint()
    const heading = screen.getByTestId("turn-process")
    expect(heading).toHaveAttribute("aria-expanded", "true")
    expect(screen.getAllByTestId("thought-toggle")).toHaveLength(2)
    if (action === "click") fireEvent.click(heading)
    else {
      root.scrollTop = 2000
      fireEvent.scroll(root)
    }
    expect(heading).toHaveAttribute("aria-expanded", "false")
    expect(screen.queryByTestId("thought-toggle")).toBeNull()
  })

  it("keeps a reduced-motion reader in history through completion and auto-continuation", async () => {
    const { root, send } = await goalView()
    vi.stubGlobal("matchMedia", (query: string) => ({ matches: query.includes("prefers-reduced-motion") }))
    onTestFinished(() => { vi.unstubAllGlobals() })
    send("first", "agent_message", "goal_idle", "done")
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

  it.each(["resize-first", "scroll-first"] as const)("distinguishes process shrink from reading when %s", async (order) => {
    const { root, send } = await goalView()
    send("first", "reasoning_delta")
    await waitFor(() => expect(root.scrollTop).toBeGreaterThanOrEqual(1400))
    root.scrollTop = 1400
    fireEvent.scroll(root)
    setScrollBox(root, { scrollHeight: 1500 })
    root.scrollTop = 1100
    if (order === "scroll-first") fireEvent.scroll(root)
    send("first", "reasoning", "agent_message", "done")
    if (order === "resize-first") fireEvent.scroll(root)
    setScrollBox(root, { scrollHeight: 2100 })
    send("second", "goal_continued", "reasoning_delta")
    await waitFor(() => expect(root.scrollTop).toBeGreaterThanOrEqual(1700))
    expect(screen.queryByTestId("jump-to-latest")).toBeNull()
  })

  it("does not mask a keyboard scroll when growth precedes the queued scroll event", async () => {
    const { root, update } = await followView()
    update("First")
    await waitFor(() => expect(root.scrollTop).toBeGreaterThanOrEqual(1400))
    root.scrollTop = 1400
    fireEvent.scroll(root)
    fireEvent.keyDown(window, { key: "PageUp" })
    root.scrollTop = 900
    fireEvent.keyUp(window, { key: "PageUp" })
    setScrollBox(root, { scrollHeight: 2200 })
    update("More content")
    fireEvent.scroll(root)
    await paint()
    expect(root.scrollTop).toBe(900)
    expect(screen.getByTestId("jump-to-latest")).toBeInTheDocument()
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
    "replays missed growth after a non-scrolling %s hold ends",
    async (gesture) => {
      const { root, show } = await followView()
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
      setScrollBox(root, { scrollHeight: 2200 })
      show(finalState)
      await paint()
      expect(root.scrollTop).toBeGreaterThanOrEqual(1400)

      if (gesture === "pointer") fireEvent.pointerUp(window)
      else if (gesture === "pointercancel") fireEvent.pointerCancel(window)
      else if (gesture === "touch") fireEvent.touchEnd(window)
      else if (gesture === "touchcancel") fireEvent.touchCancel(window)
      else if (gesture === "keyboard") fireEvent.keyUp(window, { key: "PageDown" })
      else fireEvent.blur(window)

      await waitFor(() => expect(root.scrollTop).toBeGreaterThanOrEqual(1800))
      expect(screen.queryByTestId("jump-to-latest")).toBeNull()
    },
  )

  it("does not pull back when a delayed scroll event arrives after gesture release", async () => {
    const { root, show } = await followView()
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

    fireEvent.click(screen.getByTestId("jump-to-latest"))
    await waitFor(() => expect(root.scrollTop).toBeGreaterThanOrEqual(1400))
    // JSDOM does not clamp scrollTop writes to the scrollable range.
    root.scrollTop = 1400
    fireEvent.scroll(root)
    setScrollBox(root, { scrollHeight: 2200 })
    fireEvent.pointerDown(root)
    root.scrollTop = 1800
    show(transcript([{ ...answer("a"), text: "Long answer updated" }]))
    fireEvent.pointerUp(window)
    await paint()
    expect(root.scrollTop).toBe(1800)
    fireEvent.scroll(root)
    await paint()
    expect(root.scrollTop).toBeGreaterThanOrEqual(1800)
    expect(screen.queryByTestId("jump-to-latest")).toBeNull()
  })

  it("does not pull back on pointerup when the reader selected text inside the transcript", async () => {
    const { root, show } = await followView()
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
    const { root, update } = await followView()
    update("First line")
    await waitFor(() => expect(root.scrollTop).toBeGreaterThanOrEqual(1400))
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
    fireEvent.wheel(root, { deltaY: 2000 })
    root.scrollTop = 1400
    fireEvent.scroll(root)
    expect(screen.queryByTestId("jump-to-latest")).toBeNull()
    setScrollBox(root, { scrollHeight: 400 })
    root.scrollTop = 0
    fireEvent.scroll(root)
    fireEvent.wheel(root, { deltaY: -20 })
    update("More text while reading")
    expect(screen.getByTestId("jump-to-latest")).toBeInTheDocument()
    fireEvent.wheel(root, { deltaY: 20 })
    expect(screen.queryByTestId("jump-to-latest")).toBeNull()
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

  it.each([
    { source: "remount", top: 900, expected: 1200 },
    { source: "wheel", top: 900, expected: 900 },
    { source: "wheel-at-top", top: 0, expected: 0 },
  ])("preserves the reading position across a transient layout clamp or a queued $source", async ({ source, top, expected }) => {
    const { root, update } = await followView()
    update("First")
    await waitFor(() => expect(root.scrollTop).toBeGreaterThanOrEqual(1400))
    fireEvent.wheel(root, { deltaY: -200 })
    root.scrollTop = 1200
    fireEvent.scroll(root)
    // WebKit can deliver the wheel at zero and prepend history before scroll.
    if (source === "wheel-at-top") root.scrollTop = top
    if (source !== "remount") fireEvent.wheel(root, { deltaY: -300 })
    root.scrollTop = top
    setScrollBox(root, { scrollHeight: 2200 })
    update("First and more")
    fireEvent.scroll(root)
    await paint()
    expect(root.scrollTop).toBe(expected)
    expect(screen.getByTestId("jump-to-latest")).toBeInTheDocument()
  })

  it("keeps the visible interim reply when another step turns it into process history", async () => {
    const { root, emit } = await streamView()
    emit([
      { kind: "user_message", text: "Review" },
      { kind: "agent_message", text: "Interim reply" },
      { kind: "tool_call", tool_call_id: "lookup", text: "exec {}" },
    ])
    vi.spyOn(root, "getBoundingClientRect").mockReturnValue(new DOMRect(0, 0, 500, 400))
    vi.spyOn(screen.getByTestId("assistant-message"), "getBoundingClientRect").mockReturnValue(new DOMRect(0, -200, 500, 550))
    const process = root.querySelector<HTMLElement>("[data-slot=process-rows]")!
    vi.spyOn(process, "getBoundingClientRect").mockReturnValue(new DOMRect(0, 460, 500, 32))
    fireEvent.wheel(root, { deltaY: -100 })
    root.scrollTop = 800
    fireEvent.scroll(root)
    emit([{ kind: "tool_result", tool_call_id: "lookup", text: "ok" }, { kind: "agent_message", text: "Final reply" }, { kind: "done" }])
    await paint()
    expect(screen.getByText("Interim reply")).toBeVisible()
    fireEvent.click(screen.getByTestId("jump-to-latest"))
    await waitFor(() => expect(screen.queryByText("Interim reply")).toBeNull())
  })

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

    // When the user bubble arrives, TurnNav must land on it.
    setScrollBox(root, { scrollHeight: 1211, clientHeight: 858 })
    const origGetRect = HTMLElement.prototype.getBoundingClientRect
    const rectSpy = vi.spyOn(HTMLElement.prototype, "getBoundingClientRect").mockImplementation(function (this: HTMLElement) {
      if (this === root) return { top: 0, bottom: 858, left: 0, right: 800, width: 800, height: 858, x: 0, y: 0, toJSON: () => ({}) } as DOMRect
      if (this.dataset.turnNav === "t2") return { top: 42 - root.scrollTop, bottom: 90 - root.scrollTop, left: 0, right: 800, width: 800, height: 48, x: 0, y: 42 - root.scrollTop, toJSON: () => ({}) } as DOMRect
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

})
