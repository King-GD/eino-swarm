import { act, renderHook } from "@testing-library/react"
import { afterEach, expect, it, vi } from "vitest"
import { emptyInbox } from "./inbox-window"
import type { RemoteLink } from "./link"
import { readPCUnread, usePCUnread } from "./pc-unread"
import type { RemoteResponse } from "./rpc"
import type { SavedLink } from "./store"

const pc = (fingerprint: string): SavedLink => ({ fingerprint, ticket: fingerprint, sessionID: fingerprint,
  hostPub: fingerprint, hubURL: "https://hub.invalid" })
const row = (id: string) => ({ id, title: "same", last_active_at: "", running: false, unread: true })
const reply = (attention_count: number) => ({ v: 1, id: "r", ok: true, attention_count })
const link = (rpc: RemoteLink["rpc"]): RemoteLink => ({ alive: () => true, path: "relay", rpc, close: vi.fn(), announceDevice: vi.fn() })
const tick = async () => act(async () => { await vi.advanceTimersByTimeAsync(2000) })
afterEach(() => { vi.useRealTimers(); vi.restoreAllMocks() })

it("uses every legacy attention page once and counts idle unread identities only", async () => {
  const rpc = vi.fn().mockResolvedValueOnce({ ok: true, attention_more: true, attention_cursor: "anchor",
    attention: [row("a"), { ...row("b"), waiting: true }, row("c")] })
    .mockResolvedValueOnce({ ok: true, running: [{ thread_id: "c" }], attention: [
      row("a"), { ...row("d"), running: true }, { ...row("e"), unread: false }, row("f")] })
  const signal = new AbortController().signal
  expect(await readPCUnread(link(rpc), signal)).toBe(2)
  expect(rpc.mock.calls).toEqual([
    [{ op: "more", group: "attention", count_only: true }, { signal, dropOnTimeout: false }],
    [{ op: "more", group: "attention", cursor: "anchor" }, { signal, dropOnTimeout: false }],
  ])
})

it("does not publish a malformed total, repeated cursor or failed continuation", async () => {
  const first = { ok: true, attention: [row("a")], attention_more: true, attention_cursor: "anchor" }
  for (const last of [first, { ok: false }, { ...first, attention_cursor: "" }]) {
    const rpc = vi.fn().mockResolvedValueOnce(first).mockResolvedValueOnce(last)
    expect(await readPCUnread(link(rpc), new AbortController().signal)).toBeUndefined()
    expect(rpc).toHaveBeenCalledTimes(2)
  }
  for (const value of [-1, 0.5, Infinity]) {
    expect(await readPCUnread(link(async () => reply(value)), new AbortController().signal)).toBeUndefined()
  }
})

it("polls independent retained links, skips hidden ticks and disallows an old reply after a visible read", async () => {
  vi.useFakeTimers()
  const hosts = ["a", "b", "c"].map(pc)
  const hidden = vi.spyOn(document, "hidden", "get").mockReturnValue(true)
  let resolve!: (r: RemoteResponse) => void
  const slow = vi.fn(() => new Promise<RemoteResponse>(done => { resolve = done }))
  const fast = vi.fn().mockResolvedValueOnce(reply(4)).mockRejectedValueOnce(new Error("timeout")).mockResolvedValue(reply(0))
  const a = link(vi.fn()), b = link(slow), c = link(fast)
  const lookup = (host: SavedLink) => new Map([["a", a], ["b", b], ["c", c]]).get(host.fingerprint)
  const view = renderHook(() => usePCUnread(hosts, lookup, a))
  await tick()
  expect(fast).not.toHaveBeenCalled()
  hidden.mockReturnValue(false)
  await act(async () => { document.dispatchEvent(new Event("visibilitychange")) })
  expect([...view.result.current.badges]).toEqual([["c", 4]])
  await tick()
  expect(view.result.current.badges.get("c")).toBe(4)
  expect(a.rpc).not.toHaveBeenCalled()
  expect(slow).toHaveBeenCalledOnce()
  act(() => view.result.current.observeInbox(b, { ...emptyInbox(), attention: [row("task")] }))
  expect(view.result.current.badges.get("b")).toBe(1)
  act(() => view.result.current.observeInbox(b, emptyInbox(), true))
  await act(async () => resolve(reply(2)))
  expect(view.result.current.badges.has("b")).toBe(false)
  await tick()
  expect(view.result.current.badges.size).toBe(0)
  expect(c.close).not.toHaveBeenCalled()
  view.unmount()
})

it("drops results on credential change, even with the same fingerprint and a late old response", async () => {
  vi.useFakeTimers()
  const old = pc("shared"), next = { ...old, ticket: "rotated" }
  let resolve!: (r: RemoteResponse) => void
  const first = link(vi.fn().mockResolvedValueOnce(reply(3)).mockImplementation(() => new Promise(done => { resolve = done })))
  const second = link(async () => reply(1))
  let current = first
  const lookup = () => current
  const view = renderHook(host => usePCUnread([host], lookup, null), { initialProps: old })
  await tick()
  expect(view.result.current.badges.get(old.fingerprint)).toBe(3)
  current = second
  view.rerender(next)
  expect(view.result.current.badges.size).toBe(0)
  await tick()
  await act(async () => resolve(reply(9)))
  expect(view.result.current.badges.get(next.fingerprint)).toBe(1)
})
