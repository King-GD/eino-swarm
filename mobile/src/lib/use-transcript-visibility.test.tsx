import { act, renderHook, waitFor } from "@testing-library/react"
import { afterEach, describe, expect, it, vi } from "vitest"
import type { RemoteLink } from "./link"
import { OpWatchVisibility } from "./rpc"
import { useTranscriptVisibility } from "./use-transcript-visibility"

const native = vi.hoisted(() => ({ platform: vi.fn(() => false), addListener: vi.fn(), getState: vi.fn() }))
vi.mock("@capacitor/core", () => ({ Capacitor: { isNativePlatform: native.platform } }))
vi.mock("@capacitor/app", () => ({ App: { addListener: native.addListener, getState: native.getState } }))

function watch(watchId: string) {
  const rpc = vi.fn().mockResolvedValue({ ok: true })
  const target: RemoteLink = { path: "", alive: () => true, rpc, close: vi.fn(), announceDevice: vi.fn() }
  return { target, threadId: "thread", watchId, rpc }
}

const intent = (watchId: string, viewing: boolean) => ({
  op: OpWatchVisibility, thread_id: "thread", watch_id: watchId, viewing,
})

afterEach(() => {
  vi.restoreAllMocks()
  vi.useRealTimers()
  native.platform.mockReturnValue(false)
  native.addListener.mockReset()
  native.getState.mockReset()
})

describe("transcript visibility on a paired phone", () => {
  it("releases the original watch when the page hides, the chat is covered, or a new watch takes over", () => {
    const hidden = vi.spyOn(document, "hidden", "get").mockReturnValue(false)
    const first = watch("first")
    const next = watch("next")
    const { rerender, unmount } = renderHook(({ current, shown }) => useTranscriptVisibility(current, shown), {
      initialProps: { current: first, shown: true },
    })
    act(() => {
      hidden.mockReturnValue(true)
      document.dispatchEvent(new Event("visibilitychange"))
      document.dispatchEvent(new Event("visibilitychange"))
    })
    act(() => {
      hidden.mockReturnValue(false)
      document.dispatchEvent(new Event("visibilitychange"))
    })
    rerender({ current: first, shown: false })
    rerender({ current: next, shown: true })
    unmount()
    expect(first.rpc.mock.calls.map(([req]) => req)).toEqual([
      intent("first", true), intent("first", false), intent("first", true), intent("first", false),
    ])
    expect(next.rpc.mock.calls.map(([req]) => req)).toEqual([intent("next", true), intent("next", false)])
  })

  it("releases a native app that backgrounds while the WebView still reports visible", async () => {
    vi.spyOn(document, "hidden", "get").mockReturnValue(false)
    native.platform.mockReturnValue(true)
    const remove = vi.fn().mockResolvedValue(undefined)
    let appStateChanged: ((event: { isActive: boolean }) => void) | undefined
    native.addListener.mockImplementation((_name, listener) => {
      appStateChanged = listener
      return Promise.resolve({ remove })
    })
    native.getState.mockResolvedValue({ isActive: true })
    const current = watch("native")
    const { unmount } = renderHook(() => useTranscriptVisibility(current, true))
    await waitFor(() => expect(current.rpc).toHaveBeenCalledTimes(1))
    act(() => { appStateChanged?.({ isActive: false }) })
    expect(current.rpc.mock.calls.map(([req]) => req)).toEqual([intent("native", true), intent("native", false)])
    unmount()
    await waitFor(() => expect(remove).toHaveBeenCalledOnce())
  })

  it("renews only the current foreground transcript and stops refreshing when it hides", () => {
    vi.useFakeTimers()
    vi.spyOn(document, "hidden", "get").mockReturnValue(false)
    const current = watch("renewed")
    const { unmount } = renderHook(() => useTranscriptVisibility(current, true))
    act(() => { vi.advanceTimersByTime(30_000) })
    act(() => {
      window.dispatchEvent(new Event("pagehide"))
      vi.advanceTimersByTime(60_000)
    })
    unmount()
    expect(current.rpc.mock.calls.map(([req]) => req)).toEqual([
      intent("renewed", true), intent("renewed", true), intent("renewed", true), intent("renewed", false),
    ])
  })
})
