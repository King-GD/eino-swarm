import { fireEvent, render, screen } from "@testing-library/react"
import { expect, it, vi } from "vitest"

import { setLocale } from "@/lib/i18n"
import type { RemoteLink } from "@/lib/link"
import { OpEvent, OpReady, type RemoteEvent } from "@/lib/rpc"
import { applyPush, openView, prependOlder } from "@/lib/session"
import { managerBlocks, type CompactBlock } from "@/lib/transcript"
import { ThreadLog } from "./thread-blocks"

const thread = { id: "session", title: "Discussion" }
const wire = { v: 1, id: "", ok: true, thread_id: thread.id } as const
function event(seq: number, kind: string, text = "", tool_call_id?: string): RemoteEvent {
  return { thread_id: thread.id, turn_id: "one", agent_id: "manager", seq, kind, text, tool_call_id, created_at: "2026-01-01T00:00:00Z" }
}
const events = [
  event(1, "user_message", "Request"),
  event(2, "reasoning", "Initial thought"),
  event(3, "agent_message", "First update"),
  event(4, "tool_call", 'read({"file_path":"first.txt"})', "first"),
  event(5, "tool_result", "Read result", "first"),
  event(6, "steer", "Clarification"),
  event(7, "agent_message", "Second update"),
  event(8, "tool_call", "inspect({})", "second"),
  event(9, "tool_result", "Inspected", "second"),
  event(10, "agent_message", "Conclusion"),
  event(11, "done"),
]

it("folds all earlier assistant output only on completion, preserving the order around a steer", () => {
  setLocale("en")
  let view = applyPush(openView(thread), { ...wire, op: OpReady, seq: 0, status: { running: true, turn_id: "one" } })
  for (const row of events.slice(0, -1)) view = applyPush(view, { ...wire, op: OpEvent, seq: row.seq, event: row })
  const { rerender } = render(<ThreadLog running blocks={managerBlocks(view.blocks)} />)
  expect(screen.getByText("First update")).toBeVisible()
  expect(screen.getByText("Second update")).toBeVisible()
  fireEvent.click(screen.getByTestId("phone-thought-toggle"))
  fireEvent.click(screen.getAllByTestId("work-fold")[0])
  expect(screen.getByText("Initial thought")).toBeVisible()
  view = applyPush(view, { ...wire, op: OpEvent, seq: 11, event: events[10] })
  rerender(<ThreadLog blocks={managerBlocks(view.blocks)} />)
  for (const text of ["Request", "Clarification", "Conclusion"]) expect(screen.getByText(text)).toBeVisible()
  for (const text of ["Initial thought", "First update", "Second update", "read", "inspect"]) expect(screen.queryByText(text)).toBeNull()
  const button = screen.getByRole("button", { name: "Execution details" })
  expect(button).toHaveAttribute("aria-expanded", "false")
  fireEvent.click(button)
  expect(screen.getByTestId("phone-thought-toggle")).toHaveAttribute("aria-expanded", "false")
  const order = ["First update", "read", "Clarification", "Second update", "inspect", "Conclusion"]
  order.slice(1).forEach((text, i) => expect(screen.getByText(order[i]).compareDocumentPosition(screen.getByText(text))).toBe(Node.DOCUMENT_POSITION_FOLLOWING))
  fireEvent.click(button)
  expect(screen.queryByText("Second update")).toBeNull()
  expect(screen.getAllByText("Conclusion")).toHaveLength(1)
})

it("keeps deferred steps lazy and a turn's disclosure stable when earlier pages arrive", async () => {
  setLocale("en")
  const rpc = vi.fn().mockResolvedValue({ ...wire, seq: 5, events: events.slice(3, 5) })
  const imageOwner = { link: { rpc } as unknown as RemoteLink, threadId: thread.id }
  const tail = applyPush(openView(thread), { ...wire, op: OpReady, seq: 11, more: true,
    events: [events[6], ...events.slice(9)], history_work: [{ from: 8, through: 9 }] })
  const log = (view: typeof tail) => <ThreadLog blocks={managerBlocks(view.blocks)} historyWork={view.historyWork} imageOwner={imageOwner} />
  const { rerender } = render(log(tail))
  expect(screen.queryByText("Second update")).toBeNull()
  expect(screen.queryByText("Thinking and tools")).toBeNull()
  expect(screen.getByTestId("turn-process")).toHaveAttribute("data-phone-event-seq", "7")
  fireEvent.click(screen.getByTestId("turn-process"))
  expect(screen.getByText("Second update")).toBeVisible()
  const full = prependOlder(tail, [...events.slice(0, 3), events[5]], false, 1, [{ from: 4, through: 5 }])
  rerender(log(full))
  expect(screen.getByTestId("turn-process")).toHaveAttribute("aria-expanded", "true")
  expect(screen.getByText("First update")).toBeVisible()
  expect(rpc).not.toHaveBeenCalled()
  fireEvent.click(screen.getAllByText("Thinking and tools")[0])
  expect(await screen.findByText("read")).toBeVisible()
  expect(rpc).toHaveBeenCalledTimes(1)
  expect(rpc).toHaveBeenCalledWith(expect.objectContaining({ work_from: 4, work_through: 5 }))
})

it("keeps the last renderable answer per turn, late messages, notices and an unfinished turn visible", () => {
  setLocale("zh")
  const rows = (turnId: string): CompactBlock[] => [
    { id: turnId + "1", turnId, kind: "answer", text: turnId + " update" },
    { id: turnId + "2", turnId, kind: "notice", text: turnId + " notice" },
    { id: turnId + "3", turnId, kind: "answer", text: turnId + " result" },
    { id: turnId + "4", turnId, kind: "answer", text: "  " },
    { id: turnId + "5", turnId, kind: "turn_end", text: "" },
  ]
  render(<ThreadLog running blocks={[
    ...rows("A"), { id: "late", turnId: "A", kind: "answer", text: "Late output" },
    ...rows("B"), ...rows("C").slice(0, 3),
  ]} />)
  for (const text of ["A result", "B result", "A notice", "B notice", "Late output", "C update", "C result"]) expect(screen.getByText(text)).toBeVisible()
  const toggles = screen.getAllByRole("button", { name: "执行过程" })
  expect(toggles).toHaveLength(2)
  fireEvent.click(toggles[0])
  expect(screen.getByText("A update")).toBeVisible()
  expect(screen.queryByText("B update")).toBeNull()
})

it("uses the new completion after a retry of the same turn and keeps the retry action outside", () => {
  setLocale("en")
  const failed = [...events.slice(0, 7), { ...event(8, "error"), err: "Service unavailable" }]
  const ready = (rows: RemoteEvent[]) => managerBlocks(applyPush(openView(thread), {
    ...wire, op: OpReady, seq: rows.at(-1)?.seq, events: rows,
  }).blocks)
  const { rerender } = render(<ThreadLog blocks={ready(failed)} failureRetry={{ turnId: "one", submit: vi.fn() }} />)
  expect(screen.getByText("Service unavailable")).toBeVisible()
  expect(screen.getByRole("button", { name: "Retry" })).toBeVisible()
  fireEvent.click(screen.getByTestId("turn-process"))
  expect(screen.getByText("First update")).toBeVisible()
  rerender(<ThreadLog blocks={ready([...failed, event(9, "failure_continued", "Continuing"), ...events.slice(9)])} />)
  expect(screen.getByTestId("turn-process")).toHaveAttribute("aria-expanded", "false")
  expect(screen.queryByText("First update")).toBeNull()
  expect(screen.queryByText("Second update")).toBeNull()
  expect(screen.getByText("Conclusion")).toBeVisible()
  expect(screen.getByText("Continuing")).toBeVisible()
  fireEvent.click(screen.getByTestId("turn-process"))
  expect(screen.getByText("Second update")).toBeVisible()
})

it("closes an open single tool group on completion without adding a second disclosure", () => {
  const group: CompactBlock[] = [{ id: "read", kind: "tool", text: "Read result", toolName: "read" }]
  const { rerender } = render(<ThreadLog running blocks={group} />)
  fireEvent.click(screen.getByTestId("work-fold"))
  expect(screen.getByText("read")).toBeVisible()
  rerender(<ThreadLog blocks={[...group,
    { id: "reply", kind: "answer", text: "Complete" },
    { id: "end", kind: "turn_end", text: "" },
  ]} />)
  expect(screen.getByText("Complete")).toBeVisible()
  expect(screen.queryByTestId("turn-process")).toBeNull()
  expect(screen.getByTestId("work-fold")).toHaveAttribute("aria-expanded", "false")
  expect(screen.queryByText("read")).toBeNull()
})
