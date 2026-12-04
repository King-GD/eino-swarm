import { act, cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react"
import { afterEach, expect, it, vi } from "vitest"
import { setLocale } from "@/lib/i18n"
import type { RemoteLink } from "@/lib/link"
import { OpGraph, OpGraphCancel, OpGraphMerge, type RemoteResponse } from "@/lib/rpc"
import { GRAPH_POLL_IDLE_MS, GRAPH_POLL_RUNNING_MS } from "./work-records"
import { ThreadScreen } from "./thread-screen"

// jsdom has no canvas; the board's drawing is covered by the desktop suite.
vi.mock("../../../frontend/src/components/app/graph/graph-view", () => ({
  GraphView: ({ nodes }: { nodes: { label: string }[] }) => <ul aria-label="drawn graph">{nodes.map((node) => <li key={node.label}>{node.label}</li>)}</ul>,
}))

afterEach(() => { cleanup(); vi.useRealTimers() })

const subject = { id: "s1", kind: "company", name: "Example Org", attrs: {}, status: "confirmed" as const, version: 1, updated_at: "2026-11-24T00:00:00Z" }
const domain = { ...subject, id: "s2", kind: "domain", name: "example.test" }
const reply = (graph: NonNullable<RemoteResponse["graph"]>): RemoteResponse => ({ v: 1, id: "", ok: true, data_generation: 1, graph })

function setup(rpc: ReturnType<typeof vi.fn<RemoteLink["rpc"]>>, project_id?: string) {
  setLocale("en")
  const fileLink: RemoteLink = { rpc, alive: () => true, path: "relay", close: vi.fn(), announceDevice: vi.fn() }
  const props = {
    detail: { id: "thread", title: "Conversation", project_id }, blocks: [], fileLink, panelOwnerKey: "pc-1:1",
    onBack: vi.fn(), onSend: vi.fn(), onStop: vi.fn(), onAnswer: vi.fn(), onAnswerStructured: vi.fn(),
  }
  return { props, view: render(<ThreadScreen {...props} workRecordsGeneration={1} />) }
}

it("hides work records and discards a late PC reply after the setting is turned off", async () => {
  let finishRead!: (value: RemoteResponse) => void
  let requestSignal: AbortSignal | undefined
  const rpc = vi.fn<RemoteLink["rpc"]>(async (request, options) => {
    if (request.op !== OpGraph) return { v: 1, id: "", ok: false, code: "unknown_op" }
    requestSignal = options?.signal
    return new Promise((resolve) => { finishRead = resolve })
  })
  const { props, view } = setup(rpc)
  view.rerender(<ThreadScreen {...props} />)
  expect(screen.queryByRole("button", { name: "Work records" })).toBeNull()
  view.rerender(<ThreadScreen {...props} workRecordsGeneration={1} />)
  expect(rpc.mock.calls.some(([request]) => request.op === OpGraph)).toBe(false)
  fireEvent.click(screen.getByRole("button", { name: "Work records" }))
  expect(await screen.findByRole("heading", { name: "Work records" })).toBeVisible()
  expect(requestSignal?.aborted).toBe(false)
  view.rerender(<ThreadScreen {...props} />)
  expect(requestSignal?.aborted).toBe(true)
  await act(async () => finishRead(reply({ revision: 1 })))
  expect(screen.queryByRole("heading", { name: "Work records" })).toBeNull()
  expect(screen.getByRole("heading", { name: "Conversation" })).toBeVisible()
})

// Polling is how the phone follows a running task; it must send the revision it
// holds so an idle graph costs one small frame, and keep the picture on a miss.
it("polls with the held revision and keeps the picture when a poll fails", async () => {
  vi.useFakeTimers()
  const seen: { since: number; owner?: string }[] = []
  let mode: "full" | "unchanged" | "fail" = "full"
  const rpc = vi.fn<RemoteLink["rpc"]>(async (request) => {
    if (request.op !== OpGraph) return { v: 1, id: "", ok: false, code: "unknown_op" }
    seen.push({ since: request.since ?? -1, owner: request.graph_owner })
    if (mode === "fail") throw new Error("offline")
    if (mode === "unchanged") return reply({ owner: "thread", revision: 4, unchanged: true })
    return reply({
      owner: "thread", revision: 4, subjects: [subject, domain],
      links: [{ id: "l1", from: "s1", to: "s2", rel: "owns" }], total: 2,
    })
  })
  setup(rpc)
  fireEvent.click(screen.getByRole("button", { name: "Work records" }))
  await act(async () => { await vi.advanceTimersByTimeAsync(0) })
  expect(screen.getByRole("list", { name: "drawn graph" })).toHaveTextContent("Example Org")
  mode = "unchanged"
  await act(async () => { await vi.advanceTimersByTimeAsync(20_000) })
  mode = "fail"
  await act(async () => { await vi.advanceTimersByTimeAsync(20_000) })
  expect(screen.getByRole("list", { name: "drawn graph" })).toHaveTextContent("Example Org")
  expect(screen.queryByRole("alert")).toBeNull()
  expect(seen[0]).toEqual({ since: 0, owner: undefined })
  expect(seen.slice(1).every((item) => item.since === 4 && item.owner === "thread")).toBe(true)
  expect(GRAPH_POLL_RUNNING_MS).toBeGreaterThan(0)
})

it("stops showing active work when the phone receives a different running turn", async () => {
  const rpc = vi.fn<RemoteLink["rpc"]>(async (request) => {
    if (request.op !== OpGraph) return { v: 1, id: "", ok: false, code: "unknown_op" }
    return reply({ owner: "thread", revision: 1, todos: [
      { id: "todo", title: "Check the publication", status: "doing", updated_turn_id: "inspection", position: 0, version: 1 },
    ] })
  })
  const { props, view } = setup(rpc)
  const showTurn = (turn_id: string) => view.rerender(<ThreadScreen {...props} workRecordsGeneration={1}
    detail={{ ...props.detail, running: { thread_id: "thread", title: "Conversation", turn_id } }} />)
  showTurn("inspection")
  fireEvent.click(screen.getByRole("button", { name: "Work records" }))
  expect(await screen.findByText("In progress", { exact: true })).toBeVisible()
  showTurn("later")
  expect(screen.queryByText("In progress", { exact: true })).toBeNull()
  expect(screen.getByText("Open", { exact: true })).toBeVisible()
})

it("keeps revisions scoped to the selected graph and merges from the task view", async () => {
  vi.useFakeTimers()
  const revision = 4
  const rpc = vi.fn<RemoteLink["rpc"]>(async (request) => {
    if (request.op === OpGraphMerge) return { v: 1, id: "", ok: true }
    if (request.op !== OpGraph) return { v: 1, id: "", ok: false, code: "unknown_op" }
    const owner = request.project_id ?? request.thread_id!
    if (request.since === revision && request.graph_owner === owner) return reply({ owner, revision, unchanged: true })
    const title = owner === "thread" ? "Review current task findings" : "Review project findings"
    return reply({ owner, revision, todos: [{ id: owner, title, status: "open", position: 0, version: 1 }] })
  })
  setup(rpc, "project")
  fireEvent.click(screen.getByRole("button", { name: "Work records" }))
  await act(async () => { await vi.advanceTimersByTimeAsync(0) })
  expect(screen.getByText("Review current task findings")).toBeVisible()
  fireEvent.click(screen.getByRole("button", { name: "Merge into project" }))
  await act(async () => { await vi.advanceTimersByTimeAsync(0) })
  expect(screen.getByText("Task graph merged into the project.")).toBeVisible()
  expect(rpc.mock.calls.find(([request]) => request.op === OpGraphMerge)?.[0]).toMatchObject({
    thread_id: "thread", project_id: "project",
  })
  const scope = screen.getByRole("combobox", { name: "Graph scope" })
  expect(scope).toHaveValue("task")
  expect(rpc.mock.calls.some(([request]) => request.op === OpGraph && request.project_id === "project")).toBe(false)

  fireEvent.change(scope, { target: { value: "project" } })
  await act(async () => { await vi.advanceTimersByTimeAsync(0) })
  expect(screen.queryByText("Review current task findings")).toBeNull()
  expect(screen.getByText("Review project findings")).toBeVisible()
  await act(async () => { await vi.advanceTimersByTimeAsync(GRAPH_POLL_IDLE_MS) })
  expect(rpc.mock.calls.filter(([request]) => request.op === OpGraph).map(([request]) => request)).toEqual([
    expect.objectContaining({ thread_id: "thread", since: 0 }),
    expect.objectContaining({ project_id: "project", since: 0 }),
    expect.objectContaining({ project_id: "project", since: revision, graph_owner: "project" }),
  ])
})

it("offers an update and stops polling after an older PC refuses a single-frame graph", async () => {
  vi.useFakeTimers()
  const rpc = vi.fn<RemoteLink["rpc"]>(async (request) => ({ v: 1, id: "", ok: false, code: request.op === OpGraph ? "graph_too_large" : "unknown_op" }))
  setup(rpc)
  fireEvent.click(screen.getByRole("button", { name: "Work records" }))
  await act(async () => { await vi.advanceTimersByTimeAsync(0) })
  expect(screen.getByRole("alert")).toHaveTextContent("Update the PC app")
  const reads = () => rpc.mock.calls.filter(([request]) => request.op === OpGraph).length
  expect(reads()).toBe(1)
  await act(async () => { await vi.advanceTimersByTimeAsync(60_000) })
  expect(reads()).toBe(1)
})

it.each([false, true])("only displays complete graph bytes with an unchanged identity (different generation: %s)", async (changedGeneration) => {
  const snapshot = {
    owner: "thread", revision: 9,
    todos: [{ id: "t", title: "Long evidence", result: "结".repeat(13000) + "Verified tail", status: "failed", position: 0, version: 1 }],
  }
  const bytes = new TextEncoder().encode(JSON.stringify(snapshot))
  const chunkBytes = 36 << 10
  const part = (offset: number) => {
    const end = Math.min(bytes.length, offset + chunkBytes)
    return reply({ owner: snapshot.owner, revision: snapshot.revision, chunk: {
      id: "graph-bytes", size: bytes.length, offset, next_offset: end,
      data: btoa(String.fromCharCode(...bytes.subarray(offset, end))),
    } })
  }
  let finish!: (payload: RemoteResponse) => void
  const rpc = vi.fn<RemoteLink["rpc"]>(async (request) => {
    if (request.op !== OpGraph) return { v: 1, id: "", ok: true }
    if (!request.graph_transfer_id) return part(0)
    return new Promise((resolve) => { finish = resolve })
  })
  setup(rpc)
  fireEvent.click(screen.getByRole("button", { name: "Work records" }))
  await waitFor(() => expect(rpc.mock.calls.some(([request]) => request.graph_transfer_id === "graph-bytes")).toBe(true))
  expect(screen.queryByTestId("graph-panel")).toBeNull()
  await act(async () => finish({ ...part(chunkBytes), data_generation: changedGeneration ? 2 : 1 }))
  if (changedGeneration) {
    expect(screen.queryByTestId("graph-panel")).toBeNull()
    expect(screen.getByRole("alert")).toHaveTextContent("Could not load work records")
    expect(rpc.mock.calls.some(([request]) => request.op === OpGraphCancel && request.graph_transfer_id === "graph-bytes")).toBe(true)
  } else {
    expect(screen.getByTestId("graph-panel")).toHaveTextContent("Verified tail")
  }
})
