import { act, cleanup, renderHook } from "@testing-library/react"
import { afterEach, expect, it, vi } from "vitest"

import type { RPCOptions } from "./client"
import { SEALED_OVERHEAD } from "./crypto"
import { MAX_PAYLOAD } from "./frame"
import { t } from "./i18n"
import type { RemoteLink } from "./link"
import { clipSideChatQuote, requestSideChat } from "./remote-side-chat"
import { encodeRequest, OpSideChatCancel, OpSideChatDelta, PROTOCOL_V, type RemoteRequest, type RemoteResponse } from "./rpc"
import { resetSideChatMemory, useSideChat } from "./use-side-chat"

afterEach(() => {
  cleanup()
  resetSideChatMemory()
})

function scriptedLink() {
  type Request = Omit<RemoteRequest, "v" | "id"> & { id?: string }
  const calls: { request: Request; options?: RPCOptions; finish: (body: Partial<RemoteResponse>) => void }[] = []
  const rpc = vi.fn((request: Request, options?: RPCOptions) => new Promise<RemoteResponse>((resolve) => {
    const finish = (body: Partial<RemoteResponse>) => resolve({
      v: PROTOCOL_V, id: request.id ?? "", ok: true, op: request.op, thread_id: request.thread_id, ...body,
    })
    if (request.op === OpSideChatCancel) finish({})
    else if (request.op === "side_chat_history") finish({ side_chat_exchanges: [] })
    else calls.push({ request, options, finish })
  }))
  const link = { rpc, alive: vi.fn(() => true), path: "relay", close: vi.fn(), announceDevice: vi.fn() } satisfies RemoteLink
  return { link, calls }
}

it("only commits an owned terminal answer and includes it in the next question", async () => {
  const { link, calls } = scriptedLink()
  const { result } = renderHook(() => useSideChat(link, "task", "pc"))
  act(() => result.current.open("Selected evidence"))
  act(() => result.current.edit(" First question "))
  let pending!: Promise<void>
  act(() => { pending = result.current.ask(); void result.current.ask() })
  expect(calls).toHaveLength(1)
  const { request, options, finish } = calls[0]
  expect(request.side_chat).toEqual({ question: "First question", quote: "Selected evidence", history: [] })
  expect(options?.dropOnTimeout).toBe(false)
  const delta = { v: PROTOCOL_V, id: request.id!, ok: true, op: OpSideChatDelta, thread_id: "task", side_chat_delta: "Preview" }
  act(() => {
    options?.onSideChatDelta?.({ ...delta, thread_id: "other" })
    options?.onSideChatDelta?.({ ...delta, id: "stale" })
    options?.onSideChatDelta?.(delta)
  })
  expect(result.current.session).toMatchObject({ partial: "Preview", exchanges: [], pending: true })
  // A replacement belongs to the same request and task as an ordinary delta.
  const replacement = { ...delta, side_chat_delta: "Grounded", side_chat_replace: true }
  act(() => {
    options?.onSideChatDelta?.({ ...replacement, thread_id: "other" })
    options?.onSideChatDelta?.({ ...replacement, id: "stale" })
  })
  expect(result.current.session).toMatchObject({ partial: "Preview", exchanges: [], pending: true })
  act(() => options?.onSideChatDelta?.(replacement))
  expect(result.current.session).toMatchObject({ partial: "Grounded", exchanges: [], pending: true })
  act(() => options?.onSideChatDelta?.({ ...delta, side_chat_delta: " answer" }))
  expect(result.current.session).toMatchObject({ partial: "Grounded answer", exchanges: [], pending: true })
  await act(async () => { finish({ side_chat_answer: "Canonical answer" }); await pending })
  expect(result.current.session).toMatchObject({ partial: "", question: "", exchanges: [{ question: "First question", answer: "Canonical answer" }] })
  act(() => result.current.clearQuote())
  act(() => result.current.edit("Follow-up"))
  act(() => { pending = result.current.ask() })
  expect(calls[1].request.side_chat).toEqual({ question: "Follow-up", quote: undefined, history: [{ question: "First question", answer: "Canonical answer" }] })
  await act(async () => { calls[1].finish({ thread_id: "other", side_chat_answer: "Foreign" }); await pending })
  expect(result.current.session).toMatchObject({ question: "Follow-up", error: t("sideChat.failed"), exchanges: [{ answer: "Canonical answer" }] })
})

it("keeps completed exchanges through reconnect and fences cancel, old links and changing authorities", async () => {
  const old = scriptedLink(), next = scriptedLink()
  const { result, rerender, unmount } = renderHook(({ link, scope }) => useSideChat(link, "task", scope), {
    initialProps: { link: old.link, scope: "pc/1" },
  })
  const ask = (question: string) => {
    act(() => result.current.edit(question))
    let pending!: Promise<void>
    act(() => { pending = result.current.ask() })
    return pending
  }
  act(() => result.current.open())
  const first = ask("First")
  await act(async () => { old.calls[0].finish({ side_chat_answer: "Committed" }); await first })
  const second = ask("Interrupted")
  rerender({ link: next.link, scope: "pc/1" })
  expect(old.calls[1].options?.signal?.aborted).toBe(true)
  expect(result.current.session).toMatchObject({ question: "Interrupted", error: t("sideChat.interrupted"), exchanges: [{ answer: "Committed" }] })
  expect(next.link.rpc).not.toHaveBeenCalled()
  const third = ask("Retry explicitly")
  await act(async () => { old.calls[1].finish({ side_chat_answer: "Late result" }); await second })
  expect(old.link.rpc).toHaveBeenLastCalledWith({ op: OpSideChatCancel, thread_id: "task", call_id: old.calls[1].request.id }, { dropOnTimeout: false })
  expect(result.current.session?.pending).toBe(true)
  act(() => result.current.cancel())
  await act(async () => { next.calls[0].finish({ side_chat_answer: "Also late" }); await third })
  expect(result.current.session).toMatchObject({ question: "Retry explicitly", pending: false, exchanges: [{ answer: "Committed" }] })
  expect(next.link.rpc).toHaveBeenLastCalledWith({ op: OpSideChatCancel, thread_id: "task", call_id: next.calls[0].request.id }, { dropOnTimeout: false })
  const fourth = ask("Changed authority")
  rerender({ link: next.link, scope: "pc/2" })
  expect(result.current.session).toBeNull()
  await act(async () => { next.calls[1].finish({ side_chat_answer: "Old authority" }); await fourth })
  act(() => result.current.open())
  expect(result.current.session?.exchanges).toEqual([])
  const fifth = ask("Unmounted")
  unmount()
  expect(next.calls[2].options?.signal?.aborted).toBe(true)
  next.calls[2].finish({ side_chat_answer: "Unmounted result" })
  await fifth
})

it("loads saved exchanges from the paired computer after the in-memory panel is gone", async () => {
  const { link } = scriptedLink()
  link.rpc.mockImplementation((request: Omit<RemoteRequest, "v" | "id"> & { id?: string }) => Promise.resolve({
    v: PROTOCOL_V, id: request.id ?? "", ok: true, op: request.op, thread_id: request.thread_id,
    side_chat_exchanges: request.op === "side_chat_history"
      ? [{ question: "What remains?", answer: "The recorded finding." }]
      : undefined,
  }))
  const { result } = renderHook(() => useSideChat(link, "task", "pc"))
  act(() => result.current.open())
  await vi.waitFor(() => {
    expect(result.current.session?.exchanges).toEqual([
      { question: "What remains?", answer: "The recorded finding." },
    ])
  })
})

it("does not apply a late history reply after the owner or thread changes", async () => {
  const pending: Array<(exchanges: { question: string; answer: string }[]) => void> = []
  const rpc = vi.fn((request: Omit<RemoteRequest, "v" | "id"> & { id?: string }) => {
    if (request.op === "side_chat_history") {
      return new Promise<RemoteResponse>((resolve) => {
        pending.push((exchanges) => resolve({
          v: PROTOCOL_V, id: request.id ?? "", ok: true, op: request.op, thread_id: request.thread_id,
          side_chat_exchanges: exchanges,
        }))
      })
    }
    return Promise.resolve({
      v: PROTOCOL_V, id: request.id ?? "", ok: true, op: request.op, thread_id: request.thread_id,
    })
  })
  const link = { rpc, alive: vi.fn(() => true), path: "relay", close: vi.fn(), announceDevice: vi.fn() } satisfies RemoteLink
  const { result, rerender } = renderHook(
    ({ threadId, owner }) => useSideChat(link, threadId, owner),
    { initialProps: { threadId: "task-a", owner: "pc/1" } },
  )
  act(() => result.current.open())
  expect(pending).toHaveLength(1)
  rerender({ threadId: "task-b", owner: "pc/2" })
  act(() => result.current.open())
  expect(pending).toHaveLength(2)
  await act(async () => { pending[0]([{ question: "Old owner?", answer: "Stale history." }]) })
  expect(result.current.session?.exchanges).toEqual([])
  await act(async () => { pending[1]([{ question: "Current?", answer: "Owned history." }]) })
  expect(result.current.session?.exchanges).toEqual([
    { question: "Current?", answer: "Owned history." },
  ])
})

it("restores a closed side chat for the same task instead of starting blank", async () => {
  const { link, calls } = scriptedLink()
  const { result } = renderHook(() => useSideChat(link, "task", "pc"))
  act(() => result.current.open())
  act(() => result.current.edit("First"))
  let pending!: Promise<void>
  act(() => { pending = result.current.ask() })
  await act(async () => { calls[0].finish({ side_chat_answer: "Kept" }); await pending })
  act(() => result.current.close())
  expect(result.current.session).toBeNull()
  act(() => result.current.open())
  expect(result.current.session?.exchanges).toEqual([{ question: "First", answer: "Kept" }])
})

it("removes oldest exchanges until the escaped request fits a sealed Pairlink frame", async () => {
  const { link, calls } = scriptedLink()
  const history = Array.from({ length: 5 }, (_, index) => ({
    question: `${index}${"\u0001".repeat(4095)}`, answer: "\u0001".repeat(8192),
  }))
  const quote = clipSideChatQuote("中🙂".repeat(1000))
  expect(new TextEncoder().encode(quote).length).toBeLessThanOrEqual(4096)
  expect(quote).not.toContain("�")
  const pending = requestSideChat(link, "task", "question", quote, history, new AbortController().signal, vi.fn())
  const request = calls[0].request as RemoteRequest
  expect(request.side_chat?.history).toEqual([])
  expect(encodeRequest({ ...request, v: PROTOCOL_V }).length + SEALED_OVERHEAD).toBeLessThanOrEqual(MAX_PAYLOAD)
  calls[0].finish({ ok: false, code: "unknown_op" })
  await expect(pending).rejects.toThrow("unknown_op")
  expect(link.rpc).toHaveBeenCalledOnce()
})
