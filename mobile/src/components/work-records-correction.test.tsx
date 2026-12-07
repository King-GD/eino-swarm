import { act, cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react"
import { afterEach, expect, it, vi } from "vitest"
import { setLocale } from "@/lib/i18n"
import type { RemoteLink } from "@/lib/link"
import { OpGraph, OpGraphCorrect, type RemoteEvent, type RemoteResponse } from "@/lib/rpc"
import { applyEvent, type CompactBlock } from "@/lib/transcript"
import { ThreadScreen } from "./thread-screen"

vi.mock("../../../frontend/src/components/app/graph/graph-view", () => ({
  GraphView: ({ nodes, onSelect, highlighted }: {
    nodes: { id: string; label: string }[]; onSelect: (id: string) => void; highlighted: Set<string>,
  }) => <div>{nodes.map(({ id, label }) => <button key={id} data-highlighted={highlighted.has(id)}
    onClick={() => onSelect(id)}>{label}</button>)}</div>,
}))

afterEach(() => {
  cleanup()
  window.getSelection()?.removeAllRanges()
})

const generation = 4
const task = "inventory"
const turn = "original"
const updated_at = "2026-11-24T00:00:00Z"
const subjects = [
  { id: "sample", kind: "other", name: "Sample", attrs: {}, status: "confirmed" as const, version: 1, updated_at },
  { id: "cabinet", kind: "other", name: "Cabinet", attrs: {}, status: "confirmed" as const, version: 1, updated_at },
]
const durable = { id: "stored", version: 3, from: "sample", to: "cabinet", rel: "stored_in", status: "current" as const }

const graph = (owner = task, revision = 7): RemoteResponse => ({
  v: 1, id: "read", ok: true, data_generation: generation,
  graph: { owner, revision, subjects, links: [durable], total: subjects.length },
})

function saved(revision = 8): RemoteResponse {
  return { v: 1, id: "save", ok: true, thread_id: task, data_generation: generation,
    graph_correction: { revision, link_id: durable.id, link_version: durable.version + 1 } }
}

function fixture(rpc: RemoteLink["rpc"], blocks: CompactBlock[] = [], correctionAvailable = true) {
  setLocale("en")
  const fileLink: RemoteLink = { rpc, alive: () => true, path: "relay", close: vi.fn(), announceDevice: vi.fn() }
  const props = {
    detail: { id: task, title: "Inventory", project_id: "collection" }, blocks, fileLink, panelOwnerKey: "pc",
    onBack: vi.fn(), onSend: vi.fn(), onStop: vi.fn(), onAnswer: vi.fn(), onAnswerStructured: vi.fn(),
    workRecordsGeneration: generation, graphCorrectionAvailable: correctionAvailable,
  }
  return { props, ui: render(<ThreadScreen {...props} />) }
}

async function openManual() {
  fireEvent.click(screen.getByRole("button", { name: "Work records" }))
  const add = await screen.findByRole("button", { name: "Add a relationship" })
  await waitFor(() => expect(add).toBeEnabled())
  fireEvent.click(add)
  return screen.getByRole("dialog", { name: "Update work records" })
}

function fillManual(dialog: HTMLElement) {
  const editor = within(dialog)
  fireEvent.change(editor.getByRole("combobox", { name: "Subject" }), { target: { value: "sample" } })
  fireEvent.change(editor.getByRole("combobox", { name: "Object" }), { target: { value: "cabinet" } })
  fireEvent.change(editor.getByRole("textbox", { name: "Relationship" }), { target: { value: "labeled" } })
}

function select(first: Node, last?: Node) {
  const range = document.createRange()
  if (last) {
    range.setStart(first, 0)
    range.setEnd(last, last.textContent?.length ?? 0)
  } else range.selectNodeContents(first)
  window.getSelection()?.removeAllRanges()
  window.getSelection()?.addRange(range)
  fireEvent(document, new Event("selectionchange"))
}

function transcript(events: Partial<RemoteEvent>[]) {
  return events.reduce<CompactBlock[]>((blocks, event, index) => applyEvent(blocks, {
    thread_id: task, turn_id: turn, created_at: updated_at, seq: index + 1, kind: "user_message", text: "", ...event,
  }), [])
}

it("adds a manual relationship to the current task, rereads, offers undo and keeps project scope read-only", async () => {
  let revision = 7
  const rpc = vi.fn<RemoteLink["rpc"]>(async (req) => {
    if (req.op === OpGraph) return graph(req.project_id ?? task, revision)
    if (req.op === OpGraphCorrect) return saved(++revision)
    return { v: 1, id: "", ok: false, code: "unknown_op" }
  })
  fixture(rpc)
  const dialog = await openManual()
  expect(within(dialog).getByText("Manually recorded · No chat excerpt")).toBeVisible()
  fillManual(dialog)
  expect(rpc.mock.calls.filter(([req]) => req.op === OpGraphCorrect)).toHaveLength(0)
  fireEvent.click(within(dialog).getByRole("button", { name: "Save" }))
  await screen.findByText("Work records updated.")
  const mutations = () => rpc.mock.calls.map(([req]) => req).filter((req) => req.op === OpGraphCorrect)
  expect(mutations()[0]).toMatchObject({
    thread_id: task, graph_owner: task, data_generation: generation,
    graph_correction: { request_id: expect.any(String), action: "add", from: { id: "sample" }, to: { id: "cabinet" }, rel: "labeled" },
  })
  expect(mutations()[0].graph_correction?.source).toBeUndefined()
  expect(rpc.mock.calls.filter(([req]) => req.op === OpGraph && req.since === 0)).toHaveLength(2)
  expect(screen.getByRole("button", { name: /^Sample$/ })).toHaveAttribute("data-highlighted", "true")
  expect(screen.getByRole("button", { name: /^Cabinet$/ })).toHaveAttribute("data-highlighted", "true")
  fireEvent.click(screen.getByRole("button", { name: /^Undo$/ }))
  await screen.findByText("Work record change undone.")
  expect(mutations()[1]).toMatchObject({ thread_id: task, graph_owner: task, data_generation: generation,
    graph_correction: { action: "undo", undo_revision: 8 } })
  expect(mutations()[0].graph_correction?.request_id).not.toBe(mutations()[1].graph_correction?.request_id)
  fireEvent.change(screen.getByRole("combobox", { name: "Graph scope" }), { target: { value: "project" } })
  await waitFor(() => expect(rpc.mock.calls.some(([req]) => req.op === OpGraph && req.project_id === "collection")).toBe(true))
  expect(screen.queryByRole("button", { name: "Add a relationship" })).toBeNull()
  expect(mutations()).toHaveLength(2)
})

it("binds the second matching excerpt in a durable assistant message and withdraws the chosen relationship", async () => {
  const quote = "The sample moved."
  const text = `${quote} 记录：${quote}`
  const blocks = transcript([{ seq: 0, kind: "delta", text }, { seq: 5, kind: "agent_message", text, graph_source: true }])
  const rpc = vi.fn<RemoteLink["rpc"]>(async (req) => req.op === OpGraph ? graph() : saved())
  const { props } = fixture(rpc, blocks)
  const message = screen.getByText(text).firstChild!
  const range = document.createRange()
  range.setStart(message, text.lastIndexOf(quote))
  range.setEnd(message, text.length)
  window.getSelection()?.addRange(range)
  fireEvent(document, new Event("selectionchange"))
  expect(screen.getByRole("button", { name: "Add to chat" })).toBeVisible()
  expect(screen.getByRole("button", { name: "Quote in side chat" })).toBeVisible()
  fireEvent.click(screen.getByRole("button", { name: "Fix graph" }))
  const editor = within(await screen.findByRole("dialog", { name: "Update work records" }))
  expect(editor.getByText(quote)).toBeVisible()
  expect(rpc.mock.calls.filter(([req]) => req.op === OpGraphCorrect)).toHaveLength(0)
  fireEvent.change(editor.getByRole("combobox", { name: "Relationship to update" }), { target: { value: durable.id } })
  fireEvent.change(editor.getByRole("combobox", { name: "Change" }), { target: { value: "withdraw" } })
  fireEvent.change(editor.getByRole("textbox", { name: "Reason for withdrawal" }), { target: { value: "The item moved." } })
  fireEvent.click(editor.getByRole("button", { name: "Save" }))
  await screen.findByText("Work records updated.")
  expect(rpc.mock.calls.find(([req]) => req.op === OpGraphCorrect)?.[0]).toMatchObject({
    thread_id: task, graph_owner: task, data_generation: generation,
    graph_correction: {
      action: "withdraw", link_id: durable.id, link_version: durable.version, reason: "The item moved.",
      source: { turn_id: turn, seq: 5, quote, start_byte: 27, end_byte: 44, event_sha256: expect.stringMatching(/^[a-f0-9]{64}$/) },
    },
  })
  expect(props.onSend).not.toHaveBeenCalled()
})

it("keeps ordinary quote actions for mixed, clipped or unsupported messages", () => {
  const blocks = transcript([
    { text: "First original event", graph_source: true },
    { text: "Second original event", kind: "agent_message", graph_source: true },
    { text: "Partial message…" },
  ])
  const rpc = vi.fn<RemoteLink["rpc"]>()
  const { props, ui } = fixture(rpc, blocks)
  const correct = () => screen.queryByRole("button", { name: "Fix graph" })
  select(screen.getByText("First original event").firstChild!, screen.getByText("Second original event").firstChild!)
  expect(screen.getByRole("button", { name: "Add to chat" })).toBeVisible()
  expect(correct()).toBeNull()
  select(screen.getByText("Partial message…"))
  expect(screen.getByRole("button", { name: "Add to chat" })).toBeVisible()
  expect(correct()).toBeNull()
  ui.rerender(<ThreadScreen {...props} graphCorrectionAvailable={false} />)
  select(screen.getByText("First original event"))
  expect(screen.getByRole("button", { name: "Add to chat" })).toBeVisible()
  expect(correct()).toBeNull()
  expect(rpc.mock.calls.some(([req]) => req.op === OpGraphCorrect)).toBe(false)
})

it("disowns a pending edit when the host generation changes without retargeting its retry or reply", async () => {
  let finish!: (value: RemoteResponse) => void
  let signal: AbortSignal | undefined
  const rpc = vi.fn<RemoteLink["rpc"]>(async (req, options) => {
    if (req.op === OpGraph) return graph()
    signal = options?.signal
    return new Promise((resolve) => { finish = resolve })
  })
  const { ui, props } = fixture(rpc)
  const dialog = await openManual()
  fillManual(dialog)
  fireEvent.click(within(dialog).getByRole("button", { name: "Save" }))
  const sent = () => rpc.mock.calls.filter(([req]) => req.op === OpGraphCorrect)
  await waitFor(() => expect(sent()).toHaveLength(1))
  expect(sent()[0][0].data_generation).toBe(generation)
  ui.rerender(<ThreadScreen {...props} workRecordsGeneration={generation + 1} />)
  expect(signal?.aborted).toBe(true)
  await act(async () => finish(saved()))
  expect(screen.queryByRole("dialog", { name: "Update work records" })).toBeNull()
  expect(screen.queryByText("Work records updated.")).toBeNull()
  expect(sent()).toHaveLength(1)
})
