import { fireEvent, render, screen, waitFor } from "@testing-library/react"
import { describe, expect, it, vi } from "vitest"

import { api } from "@/lib/api"
import { emptyTranscript, reduceEvents } from "@/lib/transcript"
import type { SwarmEvent, Turn } from "@/lib/types"
import { useApp } from "@/store/app"
import { TraceTab } from "./trace-tab"
import { Transcript } from "./transcript"

const RAW_ARGS = '{"sql":"SELECT id FROM messages WHERE content LIKE ?","params":["%needle%"]}'
const MODEL_REJECTION = '{"request_id":"45267f457e8b85f76697b3679012ce1e","http_status":503,"code":"response_state_unavailable","phase":"response_commit","action":"stop"}'

function event(seq: number, kind: string, extra: Partial<SwarmEvent> = {}): SwarmEvent {
  return {
    seq, thread_id: "thread", turn_id: "turn", kind, text: "",
    agent_id: "manager", created_at: new Date(Date.UTC(2026, 0, 1, 0, 0, seq)).toISOString(), ...extra,
  }
}

// A history read records its raw SQL before the reader runs. That receipt is
// engine evidence: shown in chat it read as a stray card of tool arguments
// between the work fold and the answer, duplicating the tool row itself.
const events: SwarmEvent[] = [
  event(1, "user_message", { text: "map the running services" }),
  event(2, "history_report_requested"),
  event(3, "tool_call", { text: `query_history(${RAW_ARGS})`, tool_call_id: "read" }),
  event(4, "history_read_started", { agent_id: "", text: RAW_ARGS, tool_call_id: "read" }),
  event(5, "tool_result", { text: '{"ok":true}', tool_call_id: "read" }),
  event(6, "history_registry_inherited", { agent_id: "" }),
  event(7, "agent_message", { text: "the answer" }),
  event(8, "mcp_catalog", { text: '{"mode":"direct","percent":5}' }),
  event(9, "model_attempt_rejected", { text: MODEL_REJECTION }),
  event(10, "scheduled_tool_prose_rejected", { message_id: "output-1" }),
  event(11, "done", { text: "the answer" }),
]

describe("engine history receipts", () => {
  it.each(["user", "developer"] as const)("never become chat rows (%s mode)", (mode) => {
    useApp.setState({ transcriptMode: mode })
    const state = reduceEvents(emptyTranscript(), events)
    const { container } = render(<Transcript state={state} loaded onSelectAgent={() => {}} />)
    expect(screen.getByText("the answer")).toBeVisible()
    expect(container.textContent).not.toContain("history_read_started")
    expect(container.textContent).not.toContain("history_report_requested")
    expect(container.textContent).not.toContain("history_registry_inherited")
    expect(container.textContent).not.toContain("mcp_catalog")
    expect(container.textContent).not.toContain('"mode":"direct"')
    expect(container.textContent).not.toContain("response_state_unavailable")
    expect(container.textContent).not.toContain("scheduled_tool_prose_rejected")
    expect(screen.queryByTestId("rejected-tool-output")).not.toBeInTheDocument()
    expect(screen.queryAllByTestId("memory-notice")).toHaveLength(0)
    expect(state.agentOrder).toEqual(["manager"])
  })

  it("stay in the Trace Full log under their stored kind", () => {
    const state = reduceEvents(emptyTranscript(), events)
    render(<TraceTab turns={[]} transcript={state} />)
    fireEvent.click(screen.getByTestId("trace-log-toggle"))
    const log = screen.getByTestId("trace-log")
    expect(log).toHaveTextContent("history_read_started")
    expect(log).toHaveTextContent("history_report_requested")
    expect(log).toHaveTextContent("history_registry_inherited")
    expect(log).toHaveTextContent("mcp_catalog")
    expect(log).toHaveTextContent('"mode":"direct"')
    expect(log).toHaveTextContent("%needle%")
    expect(log).toHaveTextContent("model_attempt_rejected")
    expect(log).toHaveTextContent(MODEL_REJECTION)
  })

  it("loads the original text only for the expanded rejection in Trace", async () => {
    const raw = "<function=probe>\n<parameter=target>" + "a".repeat(5000) + "</parameter>\n</function>"
    const record = event(10, "scheduled_tool_prose_rejected", { message_id: "output-1", text: raw })
    const unrelated = [
      { ...record, seq: 9, text: "earlier output" }, { ...record, turn_id: "other", text: "other turn" },
      { ...record, kind: "agent_message", text: "ordinary output" }, { ...record, message_id: "other", text: "wrong output" },
    ]
    const trace = { turn: { id: "turn" } as Turn, llm_calls: [], events: unrelated }
    const read = vi.spyOn(api, "trace").mockResolvedValueOnce(trace).mockResolvedValueOnce({ ...trace, events: [...unrelated, record] })
    try {
      const state = reduceEvents(emptyTranscript(), events)
      render(<TraceTab turns={[]} transcript={state} />)
      fireEvent.click(screen.getByTestId("trace-log-toggle"))
      const details = screen.getByTestId("rejected-tool-output")
      const summary = details.querySelector("summary")!
      expect(read).not.toHaveBeenCalled()
      fireEvent.click(summary)
      await waitFor(() => expect(screen.getByRole("status")).toHaveTextContent("unavailable"))
      expect(details.querySelector("pre")).toBeNull()
      fireEvent.click(summary)
      await waitFor(() => expect(details).not.toHaveAttribute("open"))
      fireEvent.click(summary)
      await waitFor(() => expect(details.querySelector("pre")?.textContent).toBe(raw))
      expect(read).toHaveBeenCalledTimes(2)
      expect(read).toHaveBeenCalledWith("turn")
    } finally {
      read.mockRestore()
    }
  })
})

it("loads only recorded call metadata for the selected turn when requested", async () => {
  const call = { thread_id: "thread", turn_id: "turn", agent_id: "manager", model: "fixture", finish_reason: "stop", tool_call_signal: "none", err: "unrequested" }
  const trace = {
    turn: { id: "turn", thread_id: "thread" } as Turn, events: [],
    llm_calls: [call, { ...call, turn_id: "elsewhere", finish_reason: "wrong-turn" },
      { ...call, thread_id: "foreign", finish_reason: "wrong-owner" },
      { ...call, finish_reason: "max_output_tokens", response_status: "incomplete", request_id: "identity", tool_call_signal: "unparsed" }],
  }
  const read = vi.spyOn(api, "trace").mockResolvedValueOnce({ ...trace, turn: { ...trace.turn, id: "other" } })
    .mockResolvedValueOnce(trace).mockResolvedValueOnce({ ...trace, llm_calls: [{ thread_id: "thread", turn_id: "turn" }] })
  try {
    render(<TraceTab turns={[]} transcript={reduceEvents(emptyTranscript(), events)} />)
    fireEvent.click(screen.getByTestId("trace-log-toggle"))
    const details = screen.getByTestId("trace-model-calls")
    const summary = details.querySelector("summary")!
    expect(read).not.toHaveBeenCalled()
    fireEvent.click(summary)
    await waitFor(() => expect(details).toHaveTextContent("unavailable"))
    async function reopen() {
      fireEvent.click(summary)
      await waitFor(() => expect(details).not.toHaveAttribute("open"))
      fireEvent.click(summary)
    }
    await reopen()
    await waitFor(() => expect(details).toHaveTextContent("finish_reason=stop"))
    expect(details).toHaveTextContent("response_status=incomplete")
    expect(details).toHaveTextContent("request_id=identity")
    expect(details).toHaveTextContent("tool_call_signal=unparsed")
    expect(details).not.toHaveTextContent(/wrong-|unrequested/)
    await reopen()
    await waitFor(() => expect(details).toHaveTextContent("No finish details recorded"))
    expect(read).toHaveBeenCalledTimes(3)
    expect(read).toHaveBeenCalledWith("turn")
  } finally {
    read.mockRestore()
  }
})
