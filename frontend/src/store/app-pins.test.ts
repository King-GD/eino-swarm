import { fake } from "./app-test-fixture"
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest"

import { api } from "@/lib/api"
import type { Meta, Thread } from "@/lib/types"
import { useApp } from "./app"

const unpinned: Thread = {
  id: "th_old",
  title: "Initial",
  project_id: "",
  provider_id: "default",
  reasoning_effort: "",
  archived: false,
  created_at: "2026-12-22T07:00:00.000Z",
  last_active_at: "2026-12-22T07:00:00.000Z",
  running: false,
  pinned: false,
  pinned_at: undefined,
}
const pinned: Thread = { ...unpinned, pinned: true, pinned_at: "2026-12-22T07:00:01.000Z" }

function deferred<T>() {
  let resolve!: (value: T) => void
  const promise = new Promise<T>((done) => { resolve = done })
  return { promise, resolve }
}

const state = useApp.getState
const row = () => state().threads.find(({ id }) => id === unpinned.id)

beforeEach(() => {
  fake.metaBody = undefined
  fake.listedThreads = undefined
  fake.listedFail = false
  fake.reorderFail = false
  useApp.setState({ ...useApp.getInitialState(), threads: [unpinned] })
})
afterEach(() => { vi.restoreAllMocks() })

describe("sidebar pin writes", () => {
  it("rejects the intermediate pin in a refresh that spans a complete pin/unpin round trip", async () => {
    const stale = deferred<Thread[]>()
    vi.spyOn(api, "threads").mockReturnValueOnce(stale.promise)
    vi.spyOn(api, "patchThread").mockResolvedValueOnce(pinned).mockResolvedValueOnce(unpinned)

    const refresh = state().refreshThreads()
    await state().pinThread(unpinned.id, true)
    const intermediate = row()!
    expect(intermediate).toMatchObject({ pinned: true, pinned_at: pinned.pinned_at })
    await state().pinThread(unpinned.id, false)
    stale.resolve([{ ...intermediate, running: true }])
    await refresh

    expect(row()).toMatchObject({ pinned: false, pinned_at: undefined, running: true })
  })

  it.each([true, false])("applies the reorder rank without undoing a concurrent pin=%s", async (next) => {
    const before = next ? unpinned : pinned
    const saved = next ? pinned : unpinned
    useApp.setState({ threads: [before] })
    const stale = deferred<Thread[]>()
    vi.spyOn(api, "reorderThreads").mockReturnValueOnce(stale.promise)
    vi.spyOn(api, "patchThread").mockResolvedValueOnce(saved)

    const reorder = state().reorderThreads([before.id])
    await state().pinThread(before.id, next)
    stale.resolve([{ ...before, sort_rank: 5000 }])
    await reorder

    expect(row()).toMatchObject({ pinned: next, pinned_at: saved.pinned_at, sort_rank: 5000 })
  })

  it("applies only the latest pin request when the responses arrive in reverse order", async () => {
    const earlier = deferred<Thread>()
    const later = deferred<Thread>()
    const patch = vi.spyOn(api, "patchThread").mockReturnValueOnce(earlier.promise).mockReturnValueOnce(later.promise)

    const first = state().pinThread(unpinned.id, true)
    const second = state().pinThread(unpinned.id, false)
    expect(patch.mock.calls).toEqual([[unpinned.id, { pinned: true }], [unpinned.id, { pinned: false }]])
    later.resolve(unpinned)
    await second
    earlier.resolve(pinned)
    await first

    expect(row()).toMatchObject({ pinned: false, pinned_at: undefined })
  })

  it.each([true, false])("accepts a delayed rename without undoing a concurrent pin=%s", async (next) => {
    const before = next ? unpinned : pinned
    const saved = next ? pinned : unpinned
    useApp.setState({ threads: [before] })
    const stale = deferred<Thread>()
    vi.spyOn(api, "patchThread").mockReturnValueOnce(stale.promise).mockResolvedValueOnce(saved)

    const rename = state().renameThread(before.id, "Updated")
    await state().pinThread(before.id, next)
    stale.resolve({ ...before, title: "Updated", title_auto: false })
    await rename

    expect(row()).toMatchObject({ pinned: next, pinned_at: saved.pinned_at, title: "Updated", title_auto: false })
  })

  it("accepts a later listing after the current pin request fails", async () => {
    useApp.setState({ threads: [pinned] })
    vi.spyOn(api, "patchThread").mockRejectedValueOnce(new Error("failed to unpin"))
    const listing = deferred<Thread[]>()
    vi.spyOn(api, "threads").mockReturnValueOnce(listing.promise)
    const refresh = state().refreshThreads()
    await state().pinThread(pinned.id, false)
    expect(state().error).toBe("failed to unpin")
    listing.resolve([unpinned])
    await refresh
    expect(row()).toMatchObject({ pinned: false, pinned_at: undefined })
  })

  it("keeps the acknowledged pin while unpin is pending and a listing arrives", async () => {
    useApp.setState({ threads: [pinned] })
    const unpin = deferred<Thread>()
    vi.spyOn(api, "patchThread").mockReturnValueOnce(unpin.promise)
    vi.spyOn(api, "threads").mockResolvedValueOnce([{ ...unpinned, waiting: true }])

    const write = state().pinThread(pinned.id, false)
    await state().refreshThreads()
    expect(row()).toMatchObject({ pinned: true, pinned_at: pinned.pinned_at, waiting: true })
    unpin.resolve(unpinned)
    await write
    expect(row()).toMatchObject({ pinned: false, pinned_at: undefined, waiting: true })
  })

  it("ignores pin and refresh responses started before the library was replaced", async () => {
    useApp.setState({ meta: { data_generation: 1 } as Meta })
    const oldPin = deferred<Thread>()
    const oldList = deferred<Thread[]>()
    vi.spyOn(api, "patchThread").mockReturnValueOnce(oldPin.promise)
    vi.spyOn(api, "threads").mockReturnValueOnce(oldList.promise)
      .mockResolvedValueOnce([{ ...unpinned, title: "Restored" }])
    vi.spyOn(api, "meta").mockResolvedValueOnce({ data_generation: 2 } as Meta)

    const refresh = state().refreshThreads()
    const write = state().pinThread(unpinned.id, true)
    await state().syncThreads()
    oldPin.resolve(pinned)
    oldList.resolve([pinned])
    await Promise.all([write, refresh])

    expect(row()).toMatchObject({ pinned: false, pinned_at: undefined, title: "Restored" })
    expect(state().meta?.data_generation).toBe(2)
  })

  it("preserves the current pin when a delayed plan update returns an older thread", async () => {
    useApp.setState({ activeId: unpinned.id, threads: [{ ...unpinned, plan_mode: true }] })
    const stale = deferred<Thread>()
    vi.spyOn(api, "patchThread").mockReturnValueOnce(stale.promise).mockResolvedValueOnce(pinned)
    const leave = state().leavePlan()
    await state().pinThread(unpinned.id, true)
    stale.resolve({ ...unpinned, plan_mode: false })
    await leave
    expect(row()).toMatchObject({ pinned: true, pinned_at: pinned.pinned_at, plan_mode: false })
  })
})
