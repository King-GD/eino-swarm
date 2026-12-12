import { fireEvent, render, screen, within } from "@testing-library/react"
import { describe, expect, it } from "vitest"

import { emptyTranscript, reduceEvents } from "@/lib/transcript"
import type { SwarmEvent } from "@/lib/types"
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
