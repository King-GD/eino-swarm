import { ApiError, api } from "@/lib/api"
import { closeClient } from "@/lib/client-open"
import { setDeskDest } from "@/lib/desk-nav"
import { resolveLocale, t, type LocalePref } from "@/lib/i18n"
import { setThreadRunning } from "@/lib/thread-title"
import type {
  Meta,
  Schedule,
  ScheduleCreate,
  SchedulePatch,
  Thread,
  ThreadStatus,
  Turn,
} from "@/lib/types"
import {
  activeWake,
  applyCancelledSchedule,
  keepArmedWakes,
} from "@/lib/schedule-view"
import { withRunningClock } from "./app-stream"
import { useScheduleInboxUI } from "./schedule-inbox-ui"

export { activeWake } from "@/lib/schedule-view"

/** Conversations whose next turn is a parked wait, not a live tool call.
 *  Standalone jobs mint their own thread on fire; they do not mark origin.
 *  Listing `waiting` covers a wake the schedule list has not caught yet. */
export function waitingThreadIds(
  schedules: Schedule[] | undefined,
  threads?: Array<{ id: string; waiting?: boolean }>,
): Set<string> {
  const ids = new Set<string>()
  for (const row of schedules ?? []) {
    if (row.kind !== "thread" || row.status !== "active" || !row.thread_id) continue
    ids.add(row.thread_id)
  }
  for (const thread of threads ?? []) {
    if (thread.waiting && thread.id) ids.add(thread.id)
  }
  return ids
}

/** Run now on this conversation must paint Working before the first SSE. */
export function wakeTargetsOpenThread(
  row: Schedule | undefined,
  threadId: string | undefined,
): boolean {
  return Boolean(
    row && row.kind === "thread" && threadId && row.thread_id === threadId,
  )
}

export type ScheduleSlice = {
  schedules: Schedule[]
  scheduleListStatus: "loading" | "ready" | "failed"
  scheduleUnread: number
  scheduleInboxOpen: boolean
  pendingToggleIds: ReadonlySet<string>
  runningNowIds: ReadonlySet<string>
  refreshSchedules: (opts?: { silent?: boolean }) => Promise<void>
  createSchedule: (body: ScheduleCreate) => Promise<boolean>
  patchSchedule: (id: string, patch: SchedulePatch) => Promise<boolean>
  deleteSchedule: (id: string) => Promise<void>
  runScheduleNow: (id: string) => Promise<Turn | undefined>
  setScheduleEnabled: (id: string, checked: boolean) => Promise<void>
  readScheduleRun: (rid: string) => Promise<void>
  openScheduleInbox: () => void
  openScheduleDetails: (id: string) => Promise<void>
  closeScheduleInbox: () => void
}

type ScheduleHost = {
  meta?: Meta
  locale: LocalePref
  error?: string
  activeId?: string
  status: ThreadStatus
  threads: Thread[]
  refreshThreads: () => Promise<void>
}

type ScheduleStatePatch = Partial<ScheduleSlice> &
  Partial<Pick<ScheduleHost, "error" | "status" | "threads">>

type SetSchedule = (
  partial: ScheduleStatePatch | ((s: ScheduleSlice & ScheduleHost) => ScheduleStatePatch),
) => void

/** Scheduled-page actions. Kept out of app.ts so that file stays under 1000 lines. */
export function scheduleActions(
  set: SetSchedule,
  get: () => ScheduleSlice & ScheduleHost,
  deps: { fail: (e: unknown) => string },
): ScheduleSlice {
  let scheduleFetch = 0
  const unlockRunNow = (id: string) => {
    set((s) => {
      const ids = new Set(s.runningNowIds)
      ids.delete(id)
      return { runningNowIds: ids }
    })
  }

  return {
    schedules: [],
    scheduleListStatus: "loading",
    scheduleUnread: 0,
    scheduleInboxOpen: false,
    pendingToggleIds: new Set(),
    runningNowIds: new Set(),

    refreshSchedules: async (opts) => {
      const n = ++scheduleFetch
      if (!opts?.silent && get().scheduleListStatus === "failed") set({ scheduleListStatus: "loading" })
      try {
        const got = await api.schedules()
        if (n !== scheduleFetch) return
        const incoming = got.schedules ?? []
        set((s) => {
          const schedules = keepArmedWakes(s.schedules, incoming, {
            waiting: Boolean(s.status.waiting),
            threadId: s.activeId,
          })
          return {
            schedules,
            scheduleListStatus: "ready",
            scheduleUnread: got.unread ?? 0,
            status: {
              ...s.status,
              waiting: Boolean(activeWake(schedules, s.activeId)),
            },
          }
        })
      } catch (e) {
        if (n !== scheduleFetch) return
        // The sidebar tick is not a user action; a dropped GET must not toast.
        set((s) => ({
          scheduleListStatus: s.scheduleListStatus === "ready" ? "ready" : "failed",
          ...(!opts?.silent && { error: deps.fail(e) }),
        }))
      }
    },

    createSchedule: async (body) => {
      if (get().meta?.startup === "restoring") return false
      set({ error: undefined })
      try {
        await api.createSchedule(body)
        await get().refreshSchedules()
        return true
      } catch (e) {
        set({ error: deps.fail(e) })
        return false
      }
    },

    patchSchedule: async (id, patch) => {
      if (get().meta?.startup === "restoring") return false
      set({ error: undefined })
      try {
        await api.patchSchedule(id, patch)
        await get().refreshSchedules()
        return true
      } catch (e) {
        set({ error: deps.fail(e) })
        return false
      }
    },

    setScheduleEnabled: async (id, checked) => {
      const { meta, pendingToggleIds, runningNowIds, schedules, patchSchedule } = get()
      const row = schedules.find((schedule) => schedule.id === id)
      if (meta?.startup === "restoring" || pendingToggleIds.has(id) ||
        !row || (row.status !== "active" && row.status !== "paused") ||
        runningNowIds.has(id) || row.running === true) return
      set({ pendingToggleIds: new Set(pendingToggleIds).add(id) })
      try {
        await patchSchedule(id, { status: checked ? "active" : "paused" })
      } finally {
        set((s) => ({ pendingToggleIds: new Set([...s.pendingToggleIds].filter((pending) => pending !== id)) }))
      }
    },

    deleteSchedule: async (id) => {
      if (get().meta?.startup === "restoring") return
      set({ error: undefined })
      try {
        await api.deleteSchedule(id)
        set((s) => {
          const schedules = applyCancelledSchedule(s.schedules, id)
          return {
            schedules,
            status: { ...s.status, waiting: Boolean(activeWake(schedules, s.activeId)) },
          }
        })
        await get().refreshSchedules()
      } catch (e) {
        set({ error: deps.fail(e) })
      }
    },

    runScheduleNow: async (id) => {
      const { meta, runningNowIds } = get()
      if (meta?.startup === "restoring" || runningNowIds.has(id)) return
      set({ runningNowIds: new Set(runningNowIds).add(id), error: undefined })
      let activeId: string | undefined
      let painted = false
      try {
        let row = get().schedules.find((schedule) => schedule.id === id)
        if (!row) {
          const detail = await api.schedule(id)
          row = detail.schedule
        }
        if (!row || row.status !== "active" || row.running === true) return
        activeId = get().activeId
        const already = get().status.running
        painted = wakeTargetsOpenThread(row, activeId) && !already
        if (painted && activeId) {
          set((s) => ({
            status: withRunningClock(s.status),
            threads: setThreadRunning(s.threads, activeId!, true),
            error: undefined,
          }))
        }
        const turn = await api.runSchedule(id)
        void get().refreshSchedules()
        void get().refreshThreads()
        return turn
      } catch (e) {
        const busy = e instanceof ApiError && e.code === "skipped_busy"
        if (painted && !busy && activeId) {
          set((s) => ({
            status: s.activeId === activeId
              ? { running: false, goal_verification: s.status.goal_verification }
              : s.status,
            threads: setThreadRunning(s.threads, activeId!, false),
          }))
        }
        if (busy) {
          set({
            error: t(resolveLocale(get().locale), "schedule.skippedBusy"),
          })
          return
        }
        set({ error: deps.fail(e) })
      } finally { unlockRunNow(id) }
    },

    readScheduleRun: async (rid) => {
      try {
        await api.markScheduleRunRead(rid)
        await get().refreshSchedules()
      } catch (e) {
        set({ error: deps.fail(e) })
      }
    },

    openScheduleInbox: () => {
      set({ scheduleInboxOpen: true })
      void get().refreshSchedules()
    },

    openScheduleDetails: async (id) => {
      try {
        const row = get().schedules.find((schedule) => schedule.id === id) ?? (await api.schedule(id)).schedule
        setDeskDest("scheduled")
        closeClient()
        useScheduleInboxUI.getState().openEdit(row)
        get().openScheduleInbox()
      } catch (e) {
        set({ error: deps.fail(e) })
      }
    },

    closeScheduleInbox: () => {
      useScheduleInboxUI.getState().closeDrawer()
      set({ scheduleInboxOpen: false, error: undefined })
    },
  }
}
