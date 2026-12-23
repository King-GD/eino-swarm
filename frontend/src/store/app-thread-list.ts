import { api } from "@/lib/api"
import { applyPinnedOrder } from "@/lib/reorder"
import { mergeThreadList, threadListOverlay, type ThreadPinVersion, type ThreadPinVersions } from "@/lib/thread-title"
import type { Thread } from "@/lib/types"

import type { AppState } from "./app"

export type ThreadPins = {
  generation: symbol
  versions: ThreadPinVersions
}

export function newThreadPins(): ThreadPins {
  return { generation: Symbol(), versions: new Map() }
}

type ThreadListing = Pick<AppState, "threads" | "threadPins" | "activeId" | "status">
type ListingBaseline = Pick<ThreadListing, "threads" | "threadPins">

export function applyThreadListing(state: ThreadListing, incoming: Thread[], baseline: ListingBaseline): Thread[] {
  if (state.threadPins.generation !== baseline.threadPins.generation) return state.threads
  return mergeThreadList(state.threads, incoming, threadListOverlay(state.activeId, state.status), baseline.threads, {
    before: baseline.threadPins.versions,
    current: state.threadPins.versions,
  })
}

type SetApp = (patch: Partial<AppState> | ((s: AppState) => Partial<AppState>)) => void

function updatePinVersion(pins: ThreadPins, id: string, version: ThreadPinVersion): ThreadPins {
  return { generation: pins.generation, versions: new Map(pins.versions).set(id, version) }
}

export function threadListActions(
  set: SetApp, get: () => AppState, fail: (error: unknown) => string,
): Pick<AppState, "refreshThreads" | "reorderThreads" | "renameThread" | "pinThread"> {
  return {
    refreshThreads: async () => {
      const baseline = get()
      try {
        const incoming = await api.threads()
        set((s) => ({ threads: applyThreadListing(s, incoming, baseline) }))
      } catch (error) {
        if (get().threadPins.generation === baseline.threadPins.generation) set({ error: fail(error) })
      }
      if (get().threadPins.generation === baseline.threadPins.generation) await get().refreshSchedules()
    },

    reorderThreads: async (ids) => {
      const baseline = get()
      set({ threads: applyPinnedOrder(baseline.threads, ids) })
      try {
        const incoming = await api.reorderThreads(ids)
        set((s) => ({ threads: applyThreadListing(s, incoming, baseline) }))
      } catch (error) {
        if (get().threadPins.generation !== baseline.threadPins.generation) return
        set({ error: fail(error) })
        await get().refreshThreads()
      }
    },

    renameThread: async (id, title) => {
      const { generation } = get().threadPins
      try {
        const updated = await api.patchThread(id, { title })
        if (get().threadPins.generation !== generation) return
        set((s) => ({
          threads: s.threads.map((row) => row.id === id
            ? { ...row, title: updated.title, title_auto: updated.title_auto }
            : row),
        }))
      } catch (error) {
        if (get().threadPins.generation === generation) set({ error: fail(error) })
      }
    },

    pinThread: async (id, pinned) => {
      const { threadPins } = get()
      const before = threadPins.versions.get(id)
      const request: ThreadPinVersion = {
        reqSeq: (before?.reqSeq ?? 0) + 1,
        committedPinVersion: before?.committedPinVersion ?? 0,
        pending: true,
      }
      set({ threadPins: updatePinVersion(threadPins, id, request) })
      // Keep the request identity as well as its sequence. A library reset can
      // start the sequence over while an earlier request is still in flight.
      const settle = (updated?: Thread, error?: string) => set((s) => {
        if (s.threadPins.versions.get(id) !== request) return s
        const pins = updatePinVersion(s.threadPins, id, {
          ...request,
          committedPinVersion: request.committedPinVersion + (updated ? 1 : 0),
          pending: false,
        })
        if (!updated) return { threadPins: pins, error }
        return {
          threadPins: pins,
          threads: s.threads.map((row) => row.id === id
            ? { ...row, pinned: updated.pinned, pinned_at: updated.pinned_at }
            : row),
        }
      })
      try {
        settle(await api.patchThread(id, { pinned }))
      } catch (error) {
        settle(undefined, fail(error))
      }
    },
  }
}
