import { act, renderHook } from "@testing-library/react"
import { expect, it, vi } from "vitest"
import { setLocale } from "./i18n"
import type { RemoteLink } from "./link"
import { OpEvent, OpGraphEnrich, OpGraphExtract, type RemoteResponse } from "./rpc"
import { applyPush, openView } from "./session"
import { usePhoneGraphReplay } from "./use-phone-graph-replay"

const accepted = { v: 1, id: "rpc", ok: true, turn_id: "replay" }

function setup(basicAvailable = false) {
  let respond!: (reply: RemoteResponse) => void
  const rpc = vi.fn<RemoteLink["rpc"]>(async () => new Promise((resolve) => { respond = resolve }))
  const link: RemoteLink = { rpc, path: "relay", alive: () => true, close: vi.fn(), announceDevice: vi.fn() }
  let view = { ...openView({ id: "task", title: "Task" }), caughtUp: true }
  const commit = vi.fn((next: typeof view) => { view = next })
  const hook = renderHook(({ threadId }) => usePhoneGraphReplay({ link: () => link, view: () => view, commit }, link, threadId, basicAvailable),
    { initialProps: { threadId: "task" } })
  return {
    ...hook, rpc, commit, respond: (reply: RemoteResponse) => respond(reply), view: () => view,
    apply: (reply: RemoteResponse) => { view = applyPush(view, reply) },
  }
}

it("serializes replay and enrichment until the current task receives an admission receipt", async () => {
  const test = setup()
  let started!: ReturnType<typeof test.result.current.start>
  act(() => { started = test.result.current.start("local", "task") })
  expect(test.result.current.pending).toBe("local")
  test.rerender({ threadId: "different" })
  expect(test.result.current.pending).toBeUndefined()
  test.rerender({ threadId: "task" })
  expect(test.result.current.pending).toBe("local")
  await act(async () => { await test.result.current.start("semantic") })
  expect(test.rpc).toHaveBeenCalledExactlyOnceWith({
    op: OpGraphExtract, thread_id: "task", graph_clear: true, graph_owner: "task",
  }, { dropOnTimeout: false })
  await act(async () => { test.respond(accepted); await started })
  expect(test.view().detail?.running).toMatchObject({ turn_id: "replay", graph_replay_mode: "local" })
  expect(test.result.current.pending).toBeUndefined()
  await act(async () => { await test.result.current.start("semantic") })
  expect(test.rpc).toHaveBeenCalledTimes(1)
})

it.each([true, false])("selects subjects and links only when the host advertises it (%s)", async (basicAvailable) => {
  const test = setup(basicAvailable)
  let started!: ReturnType<typeof test.result.current.start>
  act(() => { started = test.result.current.start("semantic_basic") })
  const mode = basicAvailable ? "semantic_basic" : "semantic"
  expect(test.result.current.basicAvailable).toBe(basicAvailable)
  expect(test.result.current.pending).toBe(mode)
  expect(test.rpc.mock.calls[0]?.[0]).toEqual({ op: OpGraphEnrich, thread_id: "task",
    ...(basicAvailable ? { graph_enrichment_mode: "subjects_and_links" } : {}) })
  await act(async () => { test.respond(accepted); await started })
  expect(test.view().detail?.running?.graph_replay_mode).toBe(mode)
})

it("keeps a fast completed replay idle when its acknowledgement arrives after the terminal event", async () => {
  const test = setup()
  let started!: ReturnType<typeof test.result.current.start>
  act(() => { started = test.result.current.start("semantic") })
  expect(test.rpc.mock.calls[0]?.[0]).toEqual({ op: OpGraphEnrich, thread_id: "task" })
  test.apply({
    ...accepted, op: OpEvent, thread_id: "task",
    event: { thread_id: "task", turn_id: "replay", kind: "done", seq: 1, text: "", created_at: "2026-01-01T00:00:00Z" },
    status: { running: false },
  })
  await act(async () => { test.respond(accepted); await started })
  expect(test.commit).not.toHaveBeenCalled()
  expect(test.result.current.pending).toBeUndefined()
})

it("lets older paired hosts keep serving graph reads and offers an update when an action is requested", async () => {
  setLocale("en")
  const test = setup()
  let started!: ReturnType<typeof test.result.current.start>
  act(() => { started = test.result.current.start("local") })
  await act(async () => { test.respond({ v: 1, id: "rpc", ok: false, code: "unknown_op" }); await started })
  await expect(started).resolves.toBe("Update the paired PC to replay or enrich the graph.")
  expect(test.commit).not.toHaveBeenCalled()
  expect(test.result.current.pending).toBeUndefined()
})
