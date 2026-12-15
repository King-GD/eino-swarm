import { ApiError, api } from "@/lib/api"
import { resolveLocale, t, type LocalePref } from "@/lib/i18n"
import type { Followup, Thread } from "@/lib/types"
import type { InsertMode } from "@/lib/delivery-mode"
import { bumpFollowups, isFollowupGeneration } from "./followup-sync"

type FollowupHost = {
  activeId?: string
  locale: LocalePref
  followups: Followup[]
  threads: Thread[]
  error?: string
}

type FollowupPatch = Partial<Pick<FollowupHost, "followups" | "error">>
type SetFollowups = (patch: FollowupPatch | ((s: FollowupHost) => FollowupPatch)) => void

export function followupActions(
  set: SetFollowups,
  get: () => FollowupHost & { deleteFollowup: (id: string, expectedSeq?: number) => Promise<boolean> },
  fail: (error: unknown) => string,
) {
  const injecting = new Set<string>()
  const unavailable = (error: unknown) =>
    error instanceof ApiError && error.status === 404 &&
    (!error.code || error.code === "followup_unavailable")

  const refresh = async (id: string) => {
    const token = bumpFollowups()
    try {
      const list = await api.followups(id)
      if (!isFollowupGeneration(token) || get().activeId !== id) return false
      set({ followups: list })
      return true
    } catch (error) {
      if (!isFollowupGeneration(token) || get().activeId !== id) return false
      throw error
    }
  }

  const changed = (id: string, error: unknown) => {
    if (!(error instanceof ApiError) || error.code !== "draft_followup_changed") return false
    set({ error: t(resolveLocale(get().locale), "queue.changed") })
    void refresh(id).catch(() => undefined)
    return true
  }

  return {
    refreshFollowups: async () => {
      const id = get().activeId
      if (!id) {
        set({ followups: [] })
        return
      }
      try {
        await refresh(id)
      } catch (error) {
        if (get().activeId === id) set({ error: fail(error) })
      }
    },

    steerFollowup: async (fid: string, mode?: InsertMode, expectedTurnId?: string, expectedSeq?: number) => {
      const id = get().activeId
      if (!id) return
      const key = JSON.stringify([id, fid])
      if (injecting.has(key)) return
      injecting.add(key)
      const previousError = get().error
      try {
        const planning = get().threads.find((row) => row.id === id)?.plan_mode || undefined
        await api.steerFollowup(id, fid, mode, expectedTurnId, planning, expectedSeq)
        if (get().activeId !== id) return
        bumpFollowups()
        set((s) => ({
          followups: s.followups.filter((f) => f.id !== fid),
          error: s.error === previousError ? undefined : s.error,
        }))
      } catch (error) {
        if (get().activeId !== id) return
        if (changed(id, error)) return
        if (error instanceof ApiError && error.code === "followup_planning_required") {
          set({ error: t(resolveLocale(get().locale), "queue.planningRequired") })
          return
        }
        if (!unavailable(error)) {
          if (!(error instanceof ApiError && error.code === "idle")) {
            set({ error: fail(error) })
          }
          return
        }
        // A missing queue identity must never be retried using its old text:
        // another client or the finishing turn may already have delivered it.
        bumpFollowups()
        set((s) => ({ followups: s.followups.filter((f) => f.id !== fid) }))
        let refreshed: boolean
        try {
          refreshed = await refresh(id)
        } catch {
          if (get().activeId === id) {
            set({ error: t(resolveLocale(get().locale), "queue.unavailableRefreshFailed") })
          }
          return
        }
        if (refreshed && get().activeId === id) {
          set({ error: t(resolveLocale(get().locale), "queue.unavailableRefreshed") })
        }
      } finally {
        injecting.delete(key)
      }
    },

    deleteFollowup: async (fid: string, expectedSeq?: number) => {
      const id = get().activeId
      if (!id) return false
      try {
        if (expectedSeq === undefined) await api.deleteFollowup(id, fid)
        else await api.deleteFollowup(id, fid, expectedSeq)
        if (get().activeId !== id) return false
        bumpFollowups()
        set((s) => ({ followups: s.followups.filter((f) => f.id !== fid) }))
        return true
      } catch (error) {
        if (get().activeId !== id || changed(id, error)) return false
        void refresh(id).catch(() => undefined)
        // A missing versioned row may already have been sent.
        if (expectedSeq === undefined && error instanceof ApiError && error.status === 404 && error.code !== "thread_not_found") return true
        set({ error: fail(error) })
        return false
      }
    },

    requeueFollowup: async (fid: string, text: string) => {
      const id = get().activeId
      if (!id) return
      try {
        const planning = get().threads.find((row) => row.id === id)?.plan_mode || undefined
        const item = await api.requeueFollowup(id, fid, text, planning)
        if (get().activeId !== id) return
        bumpFollowups()
        set((s) => ({ followups: [...s.followups.filter((f) => f.id !== fid), item] }))
      } catch (error) {
        if (get().activeId !== id) return
        void refresh(id).catch(() => undefined)
        set({ error: fail(error) })
      }
    },

    clearFollowups: async (items = get().followups) => {
      const id = get().activeId
      await Promise.all(items.filter(f => f.thread_id === id).map(f => get().deleteFollowup(f.id, f.seq)))
    },
  }
}
