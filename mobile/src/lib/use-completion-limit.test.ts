import { act, renderHook, waitFor } from "@testing-library/react"
import { describe, expect, it, vi } from "vitest"
import type { RemoteLink } from "./link"
import { positiveCompletionTokens, useCompletionLimit } from "./use-completion-limit"

function ok(max_completion_tokens = 16384) {
  return { v: 1, id: "r", ok: true, max_completion_tokens }
}
function link(rpc: RemoteLink["rpc"] = vi.fn(async () => ok())): RemoteLink {
  return { rpc, path: "relay", alive: () => true, close: vi.fn(), announceDevice: vi.fn() }
}

describe("positiveCompletionTokens", () => {
  it("accepts whole positive counts only", () => {
    expect(positiveCompletionTokens("64000")).toBe(64000)
    expect(positiveCompletionTokens("0")).toBeNull()
    expect(positiveCompletionTokens("-1")).toBeNull()
    expect(positiveCompletionTokens("1.5")).toBeNull()
    expect(positiveCompletionTokens("")).toBeNull()
  })
})

describe("useCompletionLimit", () => {
  it("loads and saves only an edited completion cap", async () => {
    const rpc = vi.fn()
      .mockResolvedValueOnce(ok(16384))
      .mockResolvedValueOnce(ok(64000))
    const target = link(rpc)
    const { result } = renderHook(() => useCompletionLimit(target))
    await waitFor(() => expect(result.current.loading).toBe(false))
    expect(result.current.draft).toBe("16384")
    await act(async () => { result.current.edit("64000") })
    expect(result.current.changed).toBe(true)
    await act(async () => { await result.current.save() })
    expect(rpc.mock.calls[1]).toEqual([
      { op: "set_completion_limit", max_completion_tokens: 64000 },
      { dropOnTimeout: false },
    ])
    expect(result.current.draft).toBe("64000")
    expect(result.current.saved).toBe(true)
  })

  it("marks an old host as unsupported without inventing a value", async () => {
    const target = link(vi.fn(async () => ({ v: 1, id: "r", ok: false, code: "unknown_op" })))
    const { result } = renderHook(() => useCompletionLimit(target))
    await waitFor(() => expect(result.current.unsupported).toBe(true))
    expect(result.current.value).toBeNull()
    expect(result.current.error).toMatch(/Update the PC/i)
  })
})
