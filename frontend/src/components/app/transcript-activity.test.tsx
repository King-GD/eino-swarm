import { act, fireEvent, render, screen, within } from "@testing-library/react"
import { describe, expect, it, vi } from "vitest"

import { emptyTranscript, reduceEvents } from "@/lib/transcript"
import type { Meta, SwarmEvent } from "@/lib/types"
import { useApp } from "@/store/app"
import { Transcript } from "./transcript"

function event(seq: number, kind: string, text: string, tool_call_id?: string): SwarmEvent {
  return {
    seq, kind, text, tool_call_id, thread_id: "thread", turn_id: "turn", agent_id: "manager",
    created_at: new Date(Date.UTC(2026, 0, 1, 0, 0, seq)).toISOString(),
  }
}

function receipt(seq: number, id: string, status: string, parent?: string) {
  return event(seq, "builtin_tool", JSON.stringify({
    type: "aigateway.tool", request_id: "batch", id, parent_call_id: parent, agent: !parent,
    tool_name: parent ? "Record lookup" : "Record review", status, arguments: '{"token":"hidden parameter"}',
    error_message: status === "failed" ? "Unavailable record" : undefined,
  }))
}

function cloudText(seq: number, text: string, schema = "agent_output.v2", id = "review") {
  return event(seq, "builtin_tool", JSON.stringify({
    type: "aigateway.tool", request_id: "batch", id, agent: true, tool_name: "Record review",
    status: "running", schema, text, event_index: seq,
  }))
}

function transcript(events: SwarmEvent[], findQuery = "") {
  return <Transcript state={reduceEvents(emptyTranscript(), events)} loaded findQuery={findQuery} onSelectAgent={() => {}} />
}

describe("compact turn activity", () => {
  it("preserves an inspected group after commentary but separates work across a consumed steer", () => {
    const events = [
      event(1, "user_message", "Review"),
      event(2, "agent_message", "Comparing records"),
      { ...event(3, "steer", "Include adjustments"), role: "human" },
      event(4, "tool_call", "read({})", "first"),
      event(5, "tool_call", "read({})", "second"),
      { ...event(6, "steer", "Check dates"), role: "human" },
      event(7, "tool_call", "read({})", "third"),
      event(8, "tool_call", "read({})", "fourth"),
    ]
    const view = render(transcript(events))
    const group = screen.getByTestId("work-fold")
    group.focus()
    fireEvent.click(group)
    events.push(event(9, "steer_consumed", "3"), event(10, "steer_consumed", "6"))
    view.rerender(transcript(events))
    const groups = screen.getAllByTestId("work-fold")
    expect(groups).toHaveLength(2)
    expect(groups[0]).toHaveFocus()
    expect(groups[0]).toHaveAttribute("aria-expanded", "true")
    expect(groups[1]).toHaveAttribute("aria-expanded", "false")
    fireEvent.click(groups[1])
    expect(groups[0]).toHaveAttribute("aria-expanded", "true")
    expect(groups[1]).toHaveAttribute("aria-expanded", "true")
  })

  it("shows the active tool without a clock when a parallel call schedules a future wake", () => {
    const events = [
      event(1, "user_message", "Review"),
      event(2, "tool_call", "schedule_wake({})", "wake"),
      event(3, "tool_call", 'read({"file_path":"summary.csv"})', "report"),
      event(4, "schedule", '{"id":"sch_ab12","kind":"thread"}'),
      event(5, "tool_result", "scheduled", "wake"),
      event(0, "progress", '{"elapsed_ms":9000}'),
    ]
    const view = render(transcript(events))
    expect(screen.getByText("A wait is armed.")).toBeVisible()
    expect(screen.getByTestId("work-fold")).toHaveTextContent("Reading summary.csv")
    expect(screen.getByTestId("work-fold")).not.toHaveTextContent(/Working for|9s/)
    expect(screen.queryByTestId("turn-process")).toBeNull()
    expect(screen.queryByTestId("heartbeat")).toBeNull()
    events.push(event(6, "tool_result", "done", "report"), event(7, "agent_message", "Reviewed"), event(8, "done", "Reviewed"))
    view.rerender(transcript(events))
    expect(screen.getByTestId("turn-process")).toHaveTextContent("Took 7s")
    expect(screen.getByTestId("turn-process")).toHaveAttribute("aria-expanded", "false")
    expect(screen.getByText("A wait is armed.")).toBeVisible()
  })

  it("keeps an early keyboard expansion when the first child arrives and the spawn call finishes", () => {
    const events = [
      event(1, "user_message", "Review"),
      event(2, "tool_call_delta", "spawn_agent(64)", "registry"),
    ]
    const view = render(transcript(events))
    const fold = screen.getByTestId("work-fold")
    fold.focus()
    fireEvent.click(fold)
    events.push(event(3, "tool_call", "spawn_agent({})", "registry"))
    view.rerender(transcript(events))
    expect(fold).toHaveFocus()
    for (const next of [
      { ...event(4, "spawned", "Review changes"), agent_id: "worker_1", role: "Reviewer" },
      event(5, "tool_result", "started", "registry"),
    ]) {
      events.push(next)
      view.rerender(transcript(events))
      expect(screen.getByTestId("work-fold")).toHaveAttribute("aria-expanded", "true")
      expect(fold).toHaveFocus()
      expect(screen.getByRole("button", { name: /Reviewer/ })).toBeVisible()
    }
  })

  it.each(["spawn_agent", "close_agent"])("keeps focus and open details when %s bookkeeping disappears", (name) => {
    const events = [
      event(1, "user_message", "Review"),
      event(2, "tool_call", `${name}({})`, "registry"),
      event(3, "tool_call", 'read({"file_path":"summary.csv"})', "report"),
      event(4, "tool_call", 'read({"file_path":"changes.csv"})', "changes"),
    ]
    const view = render(transcript(events))
    const fold = screen.getByTestId("work-fold")
    fold.focus()
    fireEvent.click(fold)
    expect(fold).toHaveAttribute("aria-expanded", "true")
    expect(fold).toHaveFocus()
    events.push(event(5, "tool_result", "done", "registry"))
    view.rerender(transcript(events))
    expect(screen.getByTestId("work-fold")).toHaveAttribute("aria-expanded", "true")
    expect(fold).toHaveFocus()
    expect(screen.getByRole("button", { name: /summary\.csv/ })).toBeVisible()
    expect(screen.queryByText(name)).toBeNull()
    fireEvent.click(fold)
    expect(fold).toHaveAttribute("aria-expanded", "false")
  })

  it("marks a late local failure on its original group without repeating it below", () => {
    const events = [
      event(1, "user_message", "Review"),
      event(2, "tool_call", 'read({"file_path":"summary.csv"})', "first"),
      event(3, "tool_call", "exec({})", "second"),
      event(4, "tool_result", "done", "second"),
    ]
    const view = render(transcript(events))
    expect(screen.getByTestId("work-fold")).toHaveTextContent("Reading summary.csv")
    events.push({ ...event(5, "tool_result", "", "first"), err: "unavailable" })
    view.rerender(transcript(events))
    expect(screen.getByTestId("work-fold")).toHaveAttribute("aria-invalid", "true")
    expect(screen.queryByTestId("live-activity")).toBeNull()
    const blocks = reduceEvents(emptyTranscript(), events).agents.manager.blocks
    expect(blocks.filter(block => block.tool).map(block => block.seq)).toEqual([2, 3])
  })

  it("marks a late cloud failure without moving or repeating the original calls", () => {
    const events = [
      event(1, "user_message", "Review"),
      receipt(2, "first", "started"), receipt(3, "second", "started"),
      receipt(4, "second", "completed"), receipt(5, "first", "failed"),
    ]
    render(transcript(events))
    expect(screen.getByTestId("work-fold")).toHaveAttribute("aria-invalid", "true")
    expect(screen.queryByTestId("live-activity")).toBeNull()
    const blocks = reduceEvents(emptyTranscript(), events).agents.manager.blocks
    expect(blocks.filter(block => block.cloudTool).map(block => block.seq)).toEqual([2, 3])
  })

  it("seals each thought above the call and shows only new text below the tools", () => {
    const attempt = (seq: number, id: string, status: string, request = "batch") =>
      event(seq, "builtin_tool", JSON.stringify({
        type: "aigateway.tool", request_id: request, id, tool_name: "Lookup", status,
        error_message: status === "failed" ? "Record unavailable" : undefined,
      }))
    const thinking = (text: string) => ({ ...event(0, "reasoning_delta", text), message_id: "output" })
    const events = [event(1, "user_message", "Review"), thinking("Checking")]
    const view = render(transcript(events))
    const update = (...rows: SwarmEvent[]) => {
      events.push(...rows)
      view.rerender(transcript(events))
    }
    expect(screen.getByTestId("thought-live-preview")).toHaveTextContent("Checking")
    update(attempt(2, "first", "started"))
    const initial = screen.getByTestId("thought-toggle")
    expect(screen.queryByTestId("thought-live-preview")).toBeNull()
    const group = screen.getByTestId("work-fold")
    group.focus()
    for (const row of [attempt(3, "first", "failed"), attempt(4, "second", "started"), attempt(5, "second", "failed")]) {
      update(row)
      expect(screen.getByTestId("work-fold")).toBe(group)
      expect(group).toHaveFocus()
      expect(screen.queryByTestId("live-activity")).toBeNull()
    }
    expect(group).toHaveTextContent("2 calls completed")
    expect(group).toHaveAttribute("aria-invalid", "true")
    update(thinking("Checking"))
    expect(screen.queryByTestId("thought-live-preview")).toBeNull()
    update(thinking("Checking again"))
    const preview = screen.getByTestId("thought-live-preview")
    expect(preview).toHaveTextContent(/^again$/)
    expect(group.compareDocumentPosition(preview) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy()
    update(attempt(6, "first", "failed"))
    expect(screen.getByTestId("thought-live-preview")).toBe(preview)
    update(thinking("Checking again now"))
    expect(preview).toHaveTextContent(/^again now$/)
    fireEvent.click(initial)
    expect(screen.getByText("Checking")).toBeVisible()
    fireEvent.click(group)
    expect(screen.getAllByText("Record unavailable")).toHaveLength(2)
    update(attempt(7, "third", "started"))
    expect(screen.queryByTestId("thought-live-preview")).toBeNull()
    expect(group).toHaveAttribute("aria-expanded", "true")
    update(attempt(8, "third", "completed"), thinking("Checking again now. Done"))
    expect(screen.getByTestId("thought-live-preview")).toHaveTextContent(/^\. Done$/)
    expect(screen.getAllByTestId("work-fold")).toHaveLength(2)
    update({ ...event(9, "reasoning", "Checking again now. Done"), message_id: "output" })
    expect(screen.queryByTestId("thought-live-preview")).toBeNull()
    expect(screen.getAllByTestId("thought-toggle")).toHaveLength(3)
    expect(screen.getByText("Checking")).toBeVisible()
  })

  it("keeps each cloud progress message with its own batch without promoting thoughts or a nested report", () => {
    const events = [
      event(1, "user_message", "Review"), receipt(2, "review", "running"),
      cloudText(3, "Private reasoning", "agent_reasoning.v2"),
      cloudText(4, "Checking "), cloudText(5, "both records."),
    ]
    const view = render(transcript(events))
    const previews = () => screen.queryAllByTestId("cloud-progress").map(node => node.textContent)
    expect(previews()).toEqual([])
    events.push(receipt(6, "lookup", "started", "review"))
    view.rerender(transcript(events))
    expect(previews()).toEqual(["Checking both records."])
    expect(screen.queryByText("Private reasoning")).not.toBeInTheDocument()
    expect(screen.queryByTestId("assistant-message")).not.toBeInTheDocument()
    const toggle = screen.getByTestId("work-fold")
    const progress = screen.getByTestId("cloud-progress")
    fireEvent.click(toggle)
    expect(screen.getByTestId("cloud-progress")).toBe(progress)
    expect(screen.getByTestId("cloud-tool-notice")).toHaveTextContent("Record lookup")
    expect(screen.queryByTestId("thought-toggle")).toBeNull()
    expect(screen.getAllByText("Checking both records.")).toHaveLength(1)
    fireEvent.click(toggle)
    events.push(receipt(7, "lookup", "completed", "review"), cloudText(8, "Comparing dates."),
      receipt(9, "dates", "started", "review"), receipt(10, "dates", "completed", "review"))
    view.rerender(transcript(events))
    expect(previews()).toEqual(["Checking both records.", "Comparing dates."])
    expect(screen.getAllByTestId("work-fold")[0]).toBe(toggle)
    expect(toggle).toHaveTextContent("1 call completed")
    expect(within(toggle).queryByTestId("swap-line")).toBeNull()
    expect(screen.queryByTestId("live-activity")).toBeNull()
    events.push(cloudText(11, "Nested report"))
    view.rerender(transcript(events))
    expect(screen.queryByText("Nested report")).not.toBeInTheDocument()
    expect(previews()).toEqual(["Checking both records.", "Comparing dates."])
    events.push(receipt(12, "review", "completed"), event(13, "agent_message", "Main reply"), event(14, "done", "Main reply"))
    view.rerender(transcript(events))
    expect(previews()).toEqual([])
    expect(screen.getByTestId("assistant-message")).toHaveTextContent("Main reply")
    fireEvent.click(screen.getByTestId("turn-process"))
    expect(previews()).toEqual(["Checking both records.", "Comparing dates."])
    expect(screen.queryByTestId("swap-line")).toBeNull()
    const [first, second] = screen.getAllByTestId("work-fold")
    expect(first).toHaveTextContent("1 call completed")
    expect(second).toHaveTextContent("1 call completed")
    expect(screen.queryByText("Nested report")).toBeNull()
    fireEvent.click(second)
    expect(screen.getAllByTestId("cloud-tool-notice")).toHaveLength(1)
    expect(first).toHaveAttribute("aria-expanded", "false")
    expect(screen.getAllByText("Checking both records.")).toHaveLength(1)
    fireEvent.click(screen.getByTestId("cloud-step-details"))
    expect(screen.getByText("Nested report")).toBeVisible()
    expect(screen.getAllByText("Comparing dates.")).toHaveLength(1)
  })

  it("keeps a local call after a narrated cloud step in the same disclosure until the next thought", () => {
    const events = [
      event(1, "user_message", "Review"), receipt(2, "review", "running"),
      cloudText(3, "Checking updates."), receipt(4, "lookup", "failed", "review"),
      receipt(5, "review", "completed"),
    ]
    const view = render(transcript(events))
    const group = screen.getByTestId("work-fold")
    fireEvent.click(group)
    events.push(event(6, "tool_call", 'read({"file_path":"updates.csv"})', "read"))
    view.rerender(transcript(events))
    expect(screen.getByTestId("work-fold")).toBe(group)
    expect(group).toHaveTextContent("Reading updates.csv")
    events.push(event(7, "tool_result", "done", "read"), event(8, "reasoning", "Next step"),
      event(9, "tool_call", 'read({"file_path":"next.csv"})', "next"))
    view.rerender(transcript(events))
    expect(group).toHaveTextContent("2 calls completed")
    expect(group).toHaveAttribute("aria-invalid", "true")
    expect(group).toHaveAttribute("aria-expanded", "true")
    expect(screen.getByTestId("cloud-tool-notice")).toHaveTextContent("Unavailable record")
    expect(screen.getByRole("button", { name: /updates.csv/ })).toBeVisible()
    expect(screen.getByTestId("thought-toggle")).toBeVisible()
    expect(screen.getByRole("button", { name: /next.csv/ })).toBeVisible()
  })

  it("replays the original batches across commentary and keeps search independent of manual expansion", () => {
    const events = [
      event(1, "user_message", "Review"), event(2, "reasoning", "Manager draft"),
      event(3, "agent_message", "Reading both lists."),
      receipt(4, "review", "running"), cloudText(5, "Compare owners"),
      receipt(6, "first", "started", "review"), receipt(7, "second", "completed", "review"),
      cloudText(8, "Check dates"), receipt(9, "dates", "completed", "review"),
      receipt(10, "first", "failed", "review"), cloudText(11, "Internal report"),
      receipt(12, "review", "completed"), event(13, "agent_message", "Main reply"), event(14, "done", "Main reply"),
    ]
    const view = render(transcript(events))
    const elapsed = screen.getByTestId("turn-process")
    expect(screen.queryByTestId("cloud-progress")).toBeNull()
    fireEvent.click(elapsed)
    expect(screen.getByText("Reading both lists.")).toBeVisible()
    const progress = () => screen.queryAllByTestId("cloud-progress").map(row => row.textContent)
    expect(progress()).toEqual(["Compare owners", "Check dates"])
    const [first, second] = screen.getAllByTestId("work-fold")
    expect(first).toHaveTextContent("2 calls completed")
    expect(first).toHaveAttribute("aria-invalid", "true")
    expect(second).toHaveTextContent("1 call completed")
    expect(second).not.toHaveAttribute("aria-invalid")
    fireEvent.click(first)
    expect(screen.getAllByTestId("cloud-tool-notice")).toHaveLength(2)
    expect(screen.getByText("Unavailable record")).toBeVisible()
    expect(second).toHaveAttribute("aria-expanded", "false")
    view.rerender(transcript(events, "internal report"))
    expect(screen.getByText("Internal report")).toBeVisible()
    view.rerender(transcript(events))
    expect(progress()).toEqual(["Compare owners", "Check dates"])
    expect(first).toHaveAttribute("aria-expanded", "true")
    expect(second).toHaveAttribute("aria-expanded", "false")
    fireEvent.click(elapsed)
    expect(progress()).toEqual([])
    expect(screen.queryByText("Unavailable record")).toBeNull()
    expect(screen.getByText("Main reply")).toBeVisible()
  })

  it("keeps the counted call toggle when one cloud batch is the whole turn process", () => {
    const events = [
      event(1, "user_message", "Review"), receipt(2, "review", "running"),
      cloudText(3, "Compare records"), receipt(4, "lookup", "completed", "review"),
      receipt(5, "review", "completed"), event(6, "agent_message", "Main reply"), event(7, "done", "Main reply"),
    ]
    render(transcript(events))
    fireEvent.click(screen.getByTestId("turn-process"))
    expect(screen.getByTestId("cloud-progress")).toHaveTextContent("Compare records")
    expect(screen.queryByTestId("cloud-tool-notice")).toBeNull()
    fireEvent.click(screen.getByTestId("work-fold"))
    expect(screen.getAllByTestId("cloud-tool-notice")).toHaveLength(1)
    expect(screen.getByTestId("cloud-tool-notice")).toHaveTextContent("Record lookup")
  })

  it("opens only the five counted calls and leaves the progress line above the button", () => {
    const events = [
      event(1, "user_message", "Review"), event(2, "reasoning", "Manager draft"),
      receipt(3, "review", "running"), cloudText(4, "Agent draft", "agent_reasoning.v2"),
      cloudText(5, "Compare records"),
      ...Array.from({ length: 5 }, (_, index) => receipt(6 + index, `call-${index}`, index === 1 ? "failed" : "completed", "review")),
      cloudText(11, "Recheck totals"), receipt(12, "check", "started", "review"),
    ]
    const view = render(transcript(events))
    const [first, next] = screen.getAllByTestId("work-fold")
    const progress = screen.getByText("Compare records")
    const thought = screen.getByTestId("thought-toggle")
    expect(thought).toHaveAttribute("aria-expanded", "false")
    expect(thought.compareDocumentPosition(progress) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy()
    expect(first).toHaveTextContent("5 calls completed")
    expect(first).toHaveAttribute("aria-invalid", "true")
    first.focus()
    fireEvent.click(first)
    expect(first).toHaveFocus()
    expect(screen.getByText("Compare records")).toBe(progress)
    expect(progress.compareDocumentPosition(first) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy()
    expect(screen.getAllByTestId("cloud-tool-notice")).toHaveLength(5)
    expect(screen.getAllByTestId("thought-toggle")).toHaveLength(1)
    expect(screen.queryByTestId("gateway-agent-activity")).toBeNull()
    expect(screen.queryByTestId("assistant-message")).toBeNull()
    expect(screen.getByText("Unavailable record")).toBeVisible()
    expect(next).toHaveAttribute("aria-expanded", "false")
    fireEvent.click(first)
    expect(screen.queryByTestId("cloud-tool-notice")).toBeNull()
    view.rerender(transcript(events, "Agent draft"))
    expect(screen.getByTestId("gateway-agent-activity")).toHaveTextContent("Agent draft")
    view.rerender(transcript(events))
    expect(screen.queryByTestId("gateway-agent-activity")).toBeNull()
    expect(first).toHaveAttribute("aria-expanded", "false")
  })

  it("keeps parallel results with their own step across successive cloud agents and a late failure", () => {
    const events = [
      event(1, "user_message", "Review"), receipt(2, "review", "running"),
      cloudText(3, "First pass"), receipt(4, "alpha", "started", "review"),
      receipt(5, "beta", "started", "review"), receipt(6, "beta", "completed", "review"),
      cloudText(7, "Second pass"), receipt(8, "gamma", "started", "review"),
    ]
    const view = render(transcript(events))
    const [first, second] = screen.getAllByTestId("work-fold")
    // alpha is still started while beta completed: the earlier batch must
    // keep its live frame instead of claiming both calls are finished.
    expect(first).not.toHaveTextContent("2 calls completed")
    expect(within(first).getByTestId("swap-line")).toBeVisible()
    expect(within(second).getByTestId("swap-line")).toBeVisible()
    fireEvent.click(first)
    first.focus()
    events.push(receipt(9, "alpha", "failed", "review"), receipt(10, "gamma", "completed", "review"),
      cloudText(11, "Private report"), receipt(12, "review", "completed"),
      receipt(13, "other", "running"), cloudText(14, "Last pass", "agent_output.v2", "other"),
      receipt(15, "delta", "started", "other"))
    view.rerender(transcript(events))
    expect(first).toHaveFocus()
    expect(first).toHaveAttribute("aria-invalid", "true")
    expect(second).not.toHaveAttribute("aria-invalid")
    expect(screen.getAllByTestId("cloud-tool-notice")).toHaveLength(2)
    expect(screen.getByText("Unavailable record")).toBeVisible()
    expect(screen.queryByText("Private report")).toBeNull()
    fireEvent.click(first)
    expect(screen.getAllByTestId("cloud-progress").map(row => row.textContent)).toEqual(["First pass", "Second pass", "Last pass"])
    expect(screen.getAllByTestId("work-fold")).toHaveLength(3)
    expect(screen.getAllByTestId("swap-line")).toHaveLength(1)
  })

  it("shows a quiet cloud wait without a clock until the next real activity", () => {
    vi.useFakeTimers()
    vi.setSystemTime(new Date(event(6, "pulse", "").created_at))
    const events = [
      event(1, "user_message", "Review"), receipt(2, "review", "running"),
      cloudText(3, "Checking dates."), receipt(4, "lookup", "started", "review"),
      receipt(5, "lookup", "running", "review"), receipt(6, "lookup", "completed", "review"),
    ]
    const view = render(transcript(events))
    try {
      const active = () => screen.getByTestId("swap-line").lastElementChild
      expect(screen.queryByTestId("live-activity")).toBeNull()
      act(() => vi.advanceTimersByTime(4_999))
      expect(screen.queryByTestId("live-activity")).toBeNull()
      act(() => vi.advanceTimersByTime(1))
      expect(active()).toHaveTextContent(/^Waiting for cloud response$/)
      act(() => vi.advanceTimersByTime(77_000))
      expect(screen.getByTestId("work-fold")).toHaveTextContent("1 call completed")
      expect(screen.getByTestId("live-activity")).toHaveTextContent(/^Waiting for cloud response$/)
      expect(screen.queryByTestId("turn-process")).toBeNull()
      expect(screen.getByText("Checking dates.")).toBeVisible()
      events.push(cloudText(70, "Internal draft", "agent_reasoning.v2"))
      view.rerender(transcript(events))
      expect(active()).toHaveTextContent("Thinking")
      expect(screen.queryByText("Internal draft")).toBeNull()
      events.push(cloudText(71, "Next batch."), receipt(72, "next", "running", "review"))
      view.rerender(transcript(events))
      act(() => vi.advanceTimersByTime(60_000))
      expect(active()).toHaveTextContent("Record lookup · In progress")
      expect(screen.queryByText(/Waiting for cloud response/)).toBeNull()
    } finally {
      view.unmount()
      vi.useRealTimers()
    }
  })

  it("does not let a parallel call or a late result turn another agent's answer into progress", () => {
    const events = [
      event(1, "user_message", "Review"), receipt(2, "review", "running"),
      receipt(3, "lookup", "started", "review"), cloudText(4, "Unconfirmed output"),
      receipt(5, "other", "running"), receipt(6, "parallel", "started", "other"),
      receipt(7, "lookup", "completed", "review"),
    ]
    render(transcript(events))
    expect(screen.queryByTestId("cloud-progress")).not.toBeInTheDocument()
    expect(screen.queryByText("Unconfirmed output")).not.toBeInTheDocument()
  })

  it("keeps a delayed receipt in the group and cancels its wait hint on new work", () => {
    vi.useFakeTimers()
    vi.setSystemTime(new Date(event(60, "pulse", "").created_at))
    const events = [
      event(1, "user_message", "Review"), receipt(2, "review", "running"),
      receipt(3, "lookup", "completed", "review"),
    ]
    const view = render(transcript(events))
    try {
      const current = () => screen.getByTestId("swap-line").lastElementChild
      act(() => vi.advanceTimersByTime(500))
      expect(screen.queryByTestId("live-activity")).toBeNull()
      events.push(receipt(61, "next", "running", "review"))
      view.rerender(transcript(events))
      act(() => vi.advanceTimersByTime(6000))
      expect(current()).toHaveTextContent("Record lookup · In progress")
    } finally {
      view.unmount()
      vi.useRealTimers()
    }
  })

  it("shows each dispatched child update immediately while its parent is running", () => {
    const events = [event(1, "user_message", "Review"), receipt(2, "review", "running")]
    const view = render(transcript(events))
    const current = () => screen.getByTestId("swap-line").lastElementChild
    for (const [seq, status, label] of [[3, "started", "Started"], [4, "running", "In progress"]] as const) {
      events.push(receipt(seq, "lookup", status, "review"))
      view.rerender(transcript(events))
      expect(current()).toHaveTextContent(`Record lookup · ${label}`)
    }
    events.push(receipt(5, "lookup", "completed", "review"))
    view.rerender(transcript(events))
    expect(screen.queryByTestId("live-activity")).toBeNull()
    expect(screen.getByTestId("work-fold")).toHaveTextContent("2 calls completed")
    expect(screen.queryByText(/hidden parameter/)).toBeNull()
    events.push(receipt(6, "review", "completed"))
    view.rerender(transcript(events))
    expect(screen.queryByTestId("live-activity")).toBeNull()
    expect(screen.getByTestId("work-fold")).toHaveTextContent("2 calls completed")
  })

  it("keeps a fast child's failure in the group while the parent continues", () => {
    const events = [
      event(1, "user_message", "Review"), receipt(2, "review", "running"),
      receipt(3, "lookup", "started", "review"), receipt(4, "lookup", "failed", "review"),
    ]
    const view = render(transcript(events))
    const group = screen.getByTestId("work-fold")
    expect(group).toHaveAttribute("aria-invalid", "true")
    expect(group).toHaveTextContent("2 calls completed")
    expect(screen.queryByTestId("live-activity")).toBeNull()
    events.push(receipt(5, "review", "running"))
    view.rerender(transcript(events))
    expect(screen.getByTestId("swap-line").lastElementChild).toHaveTextContent(/^Record review · In progress$/)
  })

  it("tracks reverse-order child receipts while the cloud parent is still using tools", () => {
    const events = [
      event(1, "user_message", "Review"),
      event(2, "builtin_tool", JSON.stringify({
        type: "aigateway.tool", request_id: "batch", id: "review", agent: true,
        tool_name: "Record review", status: "running", stage: "using_tools",
      })),
      receipt(3, "first", "started", "review"), receipt(4, "second", "started", "review"),
      receipt(5, "second", "completed", "review"),
    ]
    const view = render(transcript(events))
    const current = () => screen.getByTestId("swap-line").lastElementChild
    expect(current()).toHaveTextContent("Record lookup · Completed · Record lookup · Started")
    events.push(receipt(6, "first", "failed", "review"))
    view.rerender(transcript(events))
    expect(screen.queryByTestId("live-activity")).toBeNull()
    expect(screen.getByTestId("work-fold")).toHaveAttribute("aria-invalid", "true")
  })

  it.each(["answer", "continue"])("resumes activity after a human %s before the next model message", (action) => {
    const asking = action === "answer"
    const events = [
      event(1, "user_message", "Review"),
      asking ? event(2, "ask_ready", JSON.stringify({ questions: [{
        id: "count", prompt: "Select quantity", options: [{ id: "one", label: "One" }, { id: "two", label: "Two" }],
      }] }), "question") : event(2, "max_iterations", '{"limit":10}'),
      event(0, "progress", '{"elapsed_ms":9000}'),
    ]
    const view = render(transcript(events))
    expect(screen.queryByTestId("heartbeat")).toBeNull()
    events.push(event(3, "plan_updated", "Updated plan"))
    view.rerender(transcript(events))
    expect(screen.queryByTestId("heartbeat")).toBeNull()
    events.push(asking ? event(4, "tool_result", '{"answers":{"count":{"answers":["Two"]}}}', "question")
      : event(4, "max_iterations_continued", "Continue"))
    if (asking) expect(reduceEvents(emptyTranscript(), events).agents.manager.blocks[1].question?.answers).toEqual({ count: "Two" })
    view.rerender(transcript(events))
    expect(screen.getByTestId("heartbeat")).toHaveTextContent(/^working…$/)
    events.push(event(0, "delta", "Continuing"))
    view.rerender(transcript(events))
    expect(screen.queryByTestId("heartbeat")).toBeNull()
  })

  it("retains copy and speech on published commentary without a premature clock", () => {
    const { meta } = useApp.getState()
    useApp.setState({ meta: { ...meta, speech: { output: { enabled: true, ready: true } } } as Meta })
    const events = [event(1, "user_message", "Review"), event(2, "agent_message", "Checking records")]
    const view = render(transcript(events))
    try {
      const note = within(screen.getByTestId("assistant-message"))
      expect(note.queryByTestId("assistant-message-time")).toBeNull()
      expect(note.getByRole("button", { name: "Copy" })).toBeEnabled()
      expect(note.getByRole("button", { name: "Read aloud" })).toBeEnabled()
      events.push(event(0, "delta", "Still writing"))
      view.rerender(transcript(events))
      expect(within(screen.getAllByTestId("assistant-message")[1]).queryByRole("button")).toBeNull()
    } finally {
      view.unmount()
      useApp.setState({ meta })
    }
  })

  it("updates one private-by-default line per run of work, preserving prose until completion and on replay", () => {
    const events = [
      event(1, "user_message", "Compare records"),
      event(2, "reasoning", "internal draft"),
      receipt(3, "review", "running"),
      receipt(4, "lookup", "started", "review"),
    ]
    const view = render(transcript(events))
    const first = screen.getByTestId("work-fold")
    expect(first).toHaveAttribute("aria-expanded", "false")
    expect(first).toHaveTextContent("Record lookup")
    expect(screen.queryByTestId("gateway-agent-activity")).toBeNull()
    expect(view.container).not.toHaveTextContent(/internal draft|hidden parameter/)
    events.push(receipt(5, "lookup", "failed", "review"), receipt(6, "review", "completed"),
      event(7, "agent_message", "Checking **differences**."))
    view.rerender(transcript(events))
    expect(first).toHaveAttribute("aria-invalid", "true")
    expect(first).toHaveTextContent("2 calls completed")
    const progress = screen.getByText("differences")
    events.push(
      event(8, "reasoning", "second draft"),
      event(9, "tool_call", 'grep({"pattern":"diff"})', "grep"),
      event(10, "tool_result", "match", "grep"),
      event(11, "tool_call", 'read({"file_path":"summary.csv"})', "read"),
    )
    view.rerender(transcript(events))
    const groups = screen.getAllByTestId("work-fold")
    expect(groups).toHaveLength(2)
    expect(groups[0]).toBe(first)
    expect(screen.getByText("differences")).toBe(progress)
    expect(groups[1]).toHaveTextContent("Reading summary.csv")
    expect(screen.getAllByTestId("swap-line")).toHaveLength(1)
    fireEvent.click(first)
    expect(screen.getAllByTestId("cloud-tool-notice")).toHaveLength(2)
    expect(screen.getByText("Unavailable record")).toBeVisible()
    events.push(event(12, "tool_result", "private body", "read"))
    view.rerender(transcript(events))
    expect(groups[1]).toHaveTextContent("2 calls completed")
    expect(screen.queryByTestId("live-activity")).toBeNull()
    expect(first).toHaveAttribute("aria-expanded", "true")
    expect(view.container).not.toHaveTextContent(/second draft|private body/)
    events.push(event(0, "delta", "Final result"))
    view.rerender(transcript(events))
    expect(screen.getByText("differences")).toBe(progress)
    expect(screen.getByText("Final result")).toBeVisible()
    expect(screen.queryByTestId("turn-process")).toBeNull()
    events.push(event(13, "agent_message", "Final result"), event(14, "done", "Final result"))
    view.rerender(transcript(events))
    const inspect = () => {
      const elapsed = screen.getByTestId("turn-process")
      expect(elapsed).toHaveAttribute("aria-expanded", "false")
      expect(screen.queryByTestId("work-fold")).toBeNull()
      expect(screen.queryByText("differences")).toBeNull()
      expect(screen.getByTestId("assistant-message")).toHaveTextContent("Final result")
      fireEvent.click(elapsed)
      expect(screen.getByText("differences")).toBeVisible()
      const [cloud, local] = screen.getAllByTestId("work-fold")
      expect(cloud).toHaveAttribute("aria-invalid", "true")
      expect(local).toHaveAttribute("aria-expanded", "false")
      fireEvent.click(cloud)
      expect(screen.getByText("Unavailable record")).toBeVisible()
      fireEvent.click(elapsed)
      expect(screen.queryByTestId("gateway-agent-activity")).toBeNull()
    }
    inspect()
    view.unmount()
    render(transcript(events))
    inspect()
  })

  it("reveals just the matching nested operation and restores the live choice after Find", () => {
    const events = [
      event(1, "user_message", "Review"),
      receipt(2, "review", "running"), receipt(3, "lookup", "failed", "review"),
      event(4, "agent_message", "Checking totals"),
      event(5, "reasoning", "draft"),
      event(6, "tool_call", 'grep({"pattern":"total"})', "grep"),
      event(7, "tool_result", "ok", "grep"),
      event(8, "tool_call", "read({})", "read"),
    ]
    const view = render(transcript(events, "unavailable record"))
    const [first, second] = screen.getAllByTestId("work-fold")
    expect(first).toHaveAttribute("aria-expanded", "true")
    expect(second).toHaveAttribute("aria-expanded", "false")
    expect(within(screen.getByTestId("gateway-agent-activity")).getByText("Unavailable record")).toBeVisible()
    view.rerender(transcript(events))
    expect(first).toHaveAttribute("aria-expanded", "false")
    expect(screen.queryByTestId("cloud-tool-notice")).toBeNull()
  })
})
