import { act, fireEvent, render, screen, within } from "@testing-library/react"
import { describe, expect, it, vi } from "vitest"

import { emptyTranscript, reduceEvents } from "@/lib/transcript"
import type { SwarmEvent } from "@/lib/types"
import { useApp } from "@/store/app"
import { Transcript } from "./transcript"
import { WorkspaceFileOpenProvider } from "./workspace-file-open"

function event(seq: number, turn: string, kind: string, text = ""): SwarmEvent {
  return {
    seq, thread_id: "thread", turn_id: turn, kind, text,
    agent_id: "manager", created_at: new Date(Date.UTC(2026, 0, 1, 0, 0, seq)).toISOString(),
  }
}

function history(session = false): SwarmEvent[] {
  return [
    event(1, "first", "user_message", "opening request"),
    ...(session ? [event(2, "first", "goal_session")] : []),
    event(3, "first", "agent_message", "original answer"),
    event(4, "first", "done", "original answer"),
    event(5, "next", "user_message", "follow up"),
    event(6, "next", "agent_message", "latest answer"),
    event(7, "next", "done", "latest answer"),
  ]
}

function transcript(events: SwarmEvent[]) {
  return <Transcript state={reduceEvents(emptyTranscript(), events)} loaded onSelectAgent={() => {}} />
}

describe("late post-turn events", () => {
  it.each([false, true])("keeps the original completion before late review feedback (goal=%s)", (session) => {
    const before = history(session)
    const late = [
      event(8, "first", "session_memory", "internal briefing"),
      event(9, "first", "memory_review", JSON.stringify({ changed: false, err: "review fixture failed" })),
    ]
    const view = render(transcript(before))
    view.rerender(transcript([...before, ...late]))
    const footers = screen.getAllByTestId("turn-boundary")
    expect(footers).toHaveLength(2)
    expect(footers.map((row) => row.querySelector("time")?.dateTime)).toEqual([
      before.find((row) => row.seq === 4)?.created_at,
      before.find((row) => row.seq === 7)?.created_at,
    ])
    const failure = screen.getByText(/Memory review failed/)
    expect(failure).toBeVisible()
    expect(footers[1].compareDocumentPosition(failure) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy()
    expect(screen.queryByText("internal briefing")).toBeNull()
    expect(screen.getByText("original answer")).toBeVisible()
    expect(screen.getByText("latest answer")).toBeVisible()
  })

  it("does not manufacture a footer from a metadata-only history tail", () => {
    const events = [
      ...history(),
      event(8, "first", "session_memory", "internal briefing"),
      event(9, "first", "title", "generated title"),
    ]
    const state = reduceEvents(emptyTranscript(), events)
    state.agents.manager.blocks = state.agents.manager.blocks.filter((row) => row.seq >= 8)
    const view = render(<Transcript state={state} loaded onSelectAgent={() => {}} />)
    expect(screen.queryAllByTestId("turn-boundary")).toHaveLength(0)
    view.rerender(transcript(events))
    expect(screen.getAllByTestId("turn-boundary")).toHaveLength(2)
    expect(screen.getByText("original answer")).toBeVisible()
  })

  it("does not fold a review that arrives immediately after its goal turn", () => {
    const events = history(true).filter((row) => row.turn_id === "first")
    events.push(event(8, "first", "memory_review", JSON.stringify({ changed: false, err: "late review failed" })))
    render(transcript(events))
    const footer = screen.getByTestId("turn-boundary")
    const failure = screen.getByText(/Memory review failed/)
    expect(failure).toBeVisible()
    expect(footer.compareDocumentPosition(failure) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy()
    expect(screen.queryByTestId("goal-session")).not.toBeInTheDocument()
    expect(screen.getByText("original answer")).toBeVisible()
  })

  it("keeps the expanded process mounted when its earlier user message is paged in", () => {
    const work = [event(2, "turn", "reasoning", "checking"), event(3, "turn", "agent_message", "answer"),
      event(4, "turn", "done", "answer")]
    const view = render(transcript(work))
    fireEvent.click(screen.getByTestId("turn-process"))
    const thought = screen.getByTestId("thought-toggle")
    view.rerender(transcript([event(1, "turn", "user_message", "request"), ...work]))
    expect(screen.getByTestId("thought-toggle")).toBe(thought)
  })

  it("collapses inspected failure details when the continued turn finishes", () => {
    const events = [
      event(1, "turn", "user_message", "request"),
      event(2, "turn", "reasoning", "checking"),
      { ...event(3, "turn", "error"), err: "request failed" },
    ]
    const view = render(transcript(events))
    fireEvent.click(screen.getByTestId("turn-process"))
    expect(screen.getByTestId("thought-toggle")).toBeVisible()

    events.push(event(4, "turn", "failure_continued"),
      event(5, "turn", "agent_message", "progress report"),
      { ...event(6, "turn", "tool_call", 'read({"file_path":"notes.txt"})'), tool_call_id: "read" })
    view.rerender(transcript(events))
    expect(screen.getByText("progress report")).toBeVisible()

    events.push({ ...event(7, "turn", "tool_result", "notes"), tool_call_id: "read" },
      event(8, "turn", "agent_message", "final report"), event(9, "turn", "done", "final report"))
    view.rerender(transcript(events))
    const process = screen.getByTestId("turn-process")
    expect(process).toHaveAttribute("aria-expanded", "false")
    expect(screen.queryByTestId("thought-toggle")).toBeNull()
    expect(screen.queryByText("progress report")).toBeNull()
    expect(screen.getByText("final report")).toBeVisible()

    fireEvent.click(process)
    view.rerender(transcript([...events, event(10, "turn", "composer_prediction", '["next"]')]))
    expect(process).toHaveAttribute("aria-expanded", "true")
    expect(screen.getByText("progress report")).toBeVisible()
  })

  it("keeps live work inline when another turn's review separates it, then folds on completion", () => {
    const events = history().filter((row) => row.seq <= 5)
    events.push({ ...event(6, "next", "tool_call", 'read({"file_path":"first.txt"})'), tool_call_id: "one" })
    const view = render(transcript(events))
    expect(screen.queryByTestId("work-fold")).toBeNull()
    expect(screen.getAllByTestId("single-work")).toHaveLength(1)
    events.push(event(7, "first", "memory_review", JSON.stringify({ changed: false, err: "late review" })),
      { ...event(8, "next", "tool_call", 'read({"file_path":"second.txt"})'), tool_call_id: "two" })
    view.rerender(transcript(events))
    expect(screen.getAllByTestId("single-work")).toHaveLength(2)
    expect(screen.getByText(/Memory review failed/)).toBeVisible()
    view.rerender(transcript([...events, event(9, "next", "agent_message", "final result"), event(10, "next", "done", "final result")]))
    const finished = screen.getByTestId("turn-process")
    expect(finished).toHaveAttribute("aria-expanded", "false")
    expect(finished).toHaveTextContent("Took 5s")
    expect(screen.getByText("final result")).toBeVisible()
    fireEvent.click(finished)
    expect(screen.getAllByTestId("single-work")).toHaveLength(2)
  })

  it.each(["click", "End"])("holds both slices when only the later one is visible, then closes both on %s", (action) => {
    const events = [
      ...history().filter((row) => row.seq <= 5),
      { ...event(6, "next", "tool_call", 'read({"file_path":"first.txt"})'), tool_call_id: "one" },
      event(7, "first", "memory_review", JSON.stringify({ changed: false, err: "late review" })),
      { ...event(8, "next", "tool_call", 'read({"file_path":"second.txt"})'), tool_call_id: "two" },
    ]
    const view = render(transcript(events))
    const scroller = screen.getByTestId("transcript")
    const rows = scroller.querySelectorAll("[data-slot=process-rows]")
    expect(rows).toHaveLength(2)
    scroller.getBoundingClientRect = () => new DOMRect(0, 0, 400, 300)
    rows[0].getBoundingClientRect = () => new DOMRect(0, -150, 400, 100)
    rows[1].getBoundingClientRect = () => new DOMRect(0, 50, 400, 100)
    fireEvent.wheel(scroller, { deltaY: -100 })
    view.rerender(transcript([...events, event(9, "next", "agent_message", "result"), event(10, "next", "done", "result")]))

    const heading = screen.getByTestId("turn-process")
    expect(heading).toHaveAttribute("aria-expanded", "true")
    expect(screen.getAllByTestId("single-work")).toHaveLength(2)
    if (action === "click") fireEvent.click(heading)
    else fireEvent.keyDown(scroller, { key: "End" })
    expect(heading).toHaveAttribute("aria-expanded", "false")
    expect(screen.queryAllByTestId("single-work")).toHaveLength(0)
  })

  it("keeps one successful duration if the last process record follows a late review", () => {
    const events = history().filter((row) => row.seq <= 5)
    events.push(event(6, "next", "agent_message", "latest answer"),
      event(7, "first", "memory_review", JSON.stringify({ changed: false, err: "late review" })),
      event(8, "next", "reasoning", "checking the result"),
      event(9, "next", "done"))
    render(transcript(events))
    expect(screen.getByText("latest answer")).toBeVisible()
    expect(screen.getByTestId("turn-process")).toHaveTextContent("Took 4s")
    const footers = screen.getAllByTestId("turn-boundary")
    expect(footers).toHaveLength(2)
    expect(footers[1]).not.toHaveTextContent("Worked for")
  })

  it.each(["user", "developer"] as const)("retains final answer controls across earlier review feedback (%s)", (mode) => {
    useApp.setState({ transcriptMode: mode })
    const answer = "The final report is ready.\n\nOpen `notes/out.md`."
    const events = [
      ...history().filter((row) => row.seq <= 5),
      event(6, "next", "agent_message", answer),
      event(7, "first", "memory_review", JSON.stringify({ changed: false, err: "late review" })),
      event(8, "next", "reasoning", "checking the result"),
      event(9, "next", "done", answer),
    ]
    const measure: Array<() => void> = []
    vi.stubGlobal("ResizeObserver", class {
      constructor(callback: () => void) { measure.push(callback) }
      observe() {}
      unobserve() {}
      disconnect() {}
    })
    try {
      render(<WorkspaceFileOpenProvider open={vi.fn().mockResolvedValue(undefined)}>{transcript(events)}</WorkspaceFileOpenProvider>)
      const answerRow = screen.getByText("The final report is ready.").closest<HTMLElement>("[data-testid=assistant-message]")!
      const failure = screen.getByText(/Memory review failed/)
      const footers = screen.getAllByTestId("turn-boundary")
      expect(footers).toHaveLength(2)
      expect(footers[1].querySelector("time")).toHaveAttribute("datetime", events.at(-1)?.created_at)
      expect(answerRow.compareDocumentPosition(failure) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy()
      expect(failure.compareDocumentPosition(footers[1]) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy()
      if (mode === "user") expect(screen.getByTestId("turn-process")).toHaveAttribute("aria-expanded", "false")

      Object.defineProperty(screen.getByTestId("transcript"), "clientHeight", { value: 350 })
      Object.defineProperty(answerRow, "offsetHeight", { value: 900 })
      act(() => measure.forEach((callback) => callback()))
      expect({
        file: within(answerRow).getByRole("button", { name: "Preview notes/out.md" }).getAttribute("data-path"),
        canReturn: Boolean(within(answerRow).queryByRole("button", { name: "Start of answer" })),
      }).toEqual({ file: "notes/out.md", canReturn: true })
    } finally {
      vi.unstubAllGlobals()
    }
  })

  it("keeps the running turn's progress visible when an older review arrives", () => {
    const events = history().filter((row) => row.seq <= 5)
    events.push(
      { ...event(6, "next", "tool_call", 'exec({"command":"printf check"})'), tool_call_id: "call" },
      { ...event(7, "next", "tool_result", '{"stdout":"checked","exit_code":0}'), tool_call_id: "call" },
      event(8, "next", "agent_message", "current progress"),
    )
    const view = render(transcript(events))
    expect(screen.getByTestId("live-activity")).toHaveTextContent("Planning next moves")
    view.rerender(transcript([...events,
      event(9, "first", "memory_review", JSON.stringify({ changed: false, err: "review failed" })),
    ]))
    expect(screen.getByTestId("live-activity")).toHaveTextContent("Planning next moves")
    expect(screen.getAllByTestId("turn-boundary")).toHaveLength(1)
    expect(screen.getByText(/Memory review failed/)).toBeVisible()
  })
})
