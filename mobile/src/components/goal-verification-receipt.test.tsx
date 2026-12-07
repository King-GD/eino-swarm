import { act, fireEvent, render, screen, waitFor, within } from "@testing-library/react"
import { afterEach, expect, it, vi } from "vitest"

import { getLocale, setLocale } from "@/lib/i18n"
import type { RemoteLink } from "@/lib/link"
import type { RemoteEvent, RemoteResponse } from "@/lib/rpc"
import { applyPush, openView, prependOlder } from "@/lib/session"
import { ThreadLog } from "./thread-blocks"

const initialLocale = getLocale()
afterEach(() => setLocale(initialLocale))

const completed: RemoteEvent = {
  thread_id: "scope", turn_id: "turn", seq: 29, kind: "goal_complete", agent_id: "manager",
  text: '{"verification_call_id":"exec-check","verification_seq":12}',
  created_at: "2026-11-30T01:00:00Z",
}
const thread = { id: completed.thread_id, title: "Evidence" }
const ready: RemoteResponse = { v: 1, id: "", ok: true, op: "ready", thread_id: thread.id, seq: 29, events: [] }
const requestIdentity = {
  op: "goal_verification_receipt", thread_id: thread.id,
  expected_turn_id: completed.turn_id, from_event_seq: completed.seq, before: 0,
}
const command = "printf evidence"
const stdout = "Evidence from saved exec, not a summary"
const stderr = "Tool warning"

function response(overrides: Record<string, unknown> = {}): RemoteResponse {
  const data = JSON.stringify({
    command, stdout, stderr, exit_code: 0, call_id: "exec-check", result_seq: 12, ...overrides,
  })
  return { v: 1, id: "request", ok: true, file_chunk: {
    path: "turn:29", name: "receipt.json", size: data.length, mime: "application/json",
    offset: 0, next_offset: data.length, data: btoa(data), more: false,
  } }
}

function link(rpc: RemoteLink["rpc"]): RemoteLink {
  return { rpc, path: "relay", alive: () => true, close: vi.fn(), announceDevice: vi.fn() }
}

function expand() {
  const row = screen.getByTestId("goal-verification-details") as HTMLDetailsElement
  row.open = true
  fireEvent(row, new Event("toggle"))
  return within(row)
}

it.each(["live", "cold", "paged"] as const)("only reads the matching stored result on deliberate expansion (%s)", async (mode) => {
  setLocale("en")
  const base = applyPush(openView(thread), ready)
  const view = mode === "live" ? applyPush(base, { ...ready, op: "event", event: completed })
    : mode === "cold" ? applyPush(openView(thread), { ...ready, events: [completed] })
    : prependOlder(base, [completed], false)
  const rpc = vi.fn().mockResolvedValue(response())
  const remote = link(rpc)
  render(<ThreadLog blocks={view.blocks} hostLink={remote} imageOwner={{ link: remote, threadId: thread.id }} />)
  expect(rpc).not.toHaveBeenCalled()
  expect(screen.queryByText(stdout)).not.toBeInTheDocument()
  const row = expand()
  await waitFor(() => expect(rpc).toHaveBeenCalledExactlyOnceWith(requestIdentity, expect.objectContaining({ signal: expect.any(AbortSignal) })))
  expect(await row.findByText(command)).toBeVisible()
  expect(row.getByText(stdout)).toBeVisible()
  expect(row.getByText(stderr)).toBeVisible()
})

it("keeps a verified completion visible when the host cannot read that exact result and lets the user retry", async () => {
  setLocale("en")
  const view = applyPush(openView(thread), { ...ready, events: [completed] })
  const rpc = vi.fn().mockResolvedValueOnce(response({ result_seq: 13 })).mockResolvedValueOnce(response())
  const remote = link(rpc)
  render(<ThreadLog blocks={view.blocks} hostLink={remote} imageOwner={{ link: remote, threadId: thread.id }} />)
  const row = expand()
  expect(await row.findByRole("alert")).toHaveTextContent("The original tool result is unavailable")
  expect(row.queryByText(stdout)).not.toBeInTheDocument()
  expect(row.getByText(/Verification command passed/)).toBeVisible()
  fireEvent.click(row.getByRole("button", { name: "Retry" }))
  expect(await row.findByText(stdout)).toBeVisible()
  expect(rpc.mock.calls.map(([req]) => req)).toEqual([requestIdentity, requestIdentity])
})

it("discards a late result when the conversation link changes", async () => {
  setLocale("en")
  const view = applyPush(openView(thread), { ...ready, events: [completed] })
  let complete!: (reply: RemoteResponse) => void
  const rpc = vi.fn().mockImplementation(() => new Promise<RemoteResponse>((resolve) => { complete = resolve }))
  const previous = link(rpc)
  const nextRPC = vi.fn().mockResolvedValue(response())
  const next = link(nextRPC)
  const { rerender } = render(<ThreadLog blocks={view.blocks} hostLink={previous} imageOwner={{ link: previous, threadId: thread.id }} />)
  expand()
  await waitFor(() => expect(rpc).toHaveBeenCalledTimes(1))
  rerender(<ThreadLog blocks={view.blocks} hostLink={next} imageOwner={{ link: next, threadId: thread.id }} />)
  await act(async () => complete(response({ stdout: "stale result" })))
  expect(rpc.mock.calls[0][1].signal.aborted).toBe(true)
  expect(nextRPC).not.toHaveBeenCalled()
  expect(screen.queryByText("stale result")).not.toBeInTheDocument()
})
