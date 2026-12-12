import { fireEvent, render, screen, within } from "@testing-library/react"
import { describe, expect, it } from "vitest"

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

  it("keeps the active tool and clock visible when a parallel call schedules a future wake", () => {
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
    expect(screen.getByTestId("live-elapsed")).toHaveTextContent("Working for 9s")
    expect(screen.queryByTestId("heartbeat")).toBeNull()
    events.push(event(6, "tool_result", "done", "report"), event(7, "agent_message", "Reviewed"), event(8, "done", "Reviewed"))
    view.rerender(transcript(events))
    expect(screen.queryByTestId("live-elapsed")).toBeNull()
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

  it("shows the latest receipt even if the first parallel call finishes last", () => {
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
    expect(screen.getByTestId("swap-line")).toHaveTextContent(/read · failed/i)
    const blocks = reduceEvents(emptyTranscript(), events).agents.manager.blocks
    expect(blocks.filter(block => block.tool).map(block => block.seq)).toEqual([2, 3])
  })

  it("shows the last cloud receipt without moving the original calls", () => {
    const events = [
      event(1, "user_message", "Review"),
      receipt(2, "first", "started"), receipt(3, "second", "started"),
      receipt(4, "second", "completed"), receipt(5, "first", "failed"),
    ]
    render(transcript(events))
    expect(screen.getByTestId("swap-line")).toHaveTextContent(/Record review · failed/i)
    const blocks = reduceEvents(emptyTranscript(), events).agents.manager.blocks
    expect(blocks.filter(block => block.cloudTool).map(block => block.seq)).toEqual([2, 3])
  })

  it("tracks reverse-order child receipts while the cloud parent is still using tools", () => {
    const events = [
      event(1, "user_message", "Review"),
      event(2, "builtin_tool", JSON.stringify({
        type: "aigateway.tool", request_id: "batch", id: "review", agent: true,
        tool_name: "Record review", status: "running", stage: "using_tools",
      })),
      receipt(3, "first", "started", "review"), receipt(4, "second", "started", "review"),
      receipt(5, "second", "completed", "review"), receipt(6, "first", "failed", "review"),
    ]
    render(transcript(events))
    expect(screen.getByTestId("swap-line")).toHaveTextContent(/Record lookup · failed/i)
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
    expect(screen.getByTestId("heartbeat")).toHaveTextContent("Working for 9s")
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
    expect(first).toHaveTextContent("2 tools")
    const progress = screen.getByText("differences")
    events.push(event(8, "reasoning", "second draft"), event(9, "tool_call", 'read({"file_path":"summary.csv"})', "read"))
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
    events.push(event(10, "tool_result", "private body", "read"))
    view.rerender(transcript(events))
    expect(groups[1]).toHaveTextContent(/read.*(returned|completed)/i)
    expect(first).toHaveAttribute("aria-expanded", "true")
    expect(view.container).not.toHaveTextContent(/second draft|private body/)
    events.push(event(0, "delta", "Final result"))
    view.rerender(transcript(events))
    expect(screen.getByText("differences")).toBe(progress)
    expect(screen.getByText("Final result")).toBeVisible()
    expect(screen.queryByTestId("turn-process")).toBeNull()
    events.push(event(11, "agent_message", "Final result"), event(12, "done", "Final result"))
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
      event(5, "reasoning", "draft"), event(6, "tool_call", "read({})", "read"),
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
