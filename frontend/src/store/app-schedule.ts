import { ApiError, api } from "@/lib/api"
import { closeClient } from "@/lib/client-open"
import { dataGenerationChanged } from "@/lib/data-generation"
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
  isScheduleRunning,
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
  resetScheduleLaunches: () => void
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

/** Inbox actions. Kept out of app.ts so that file stays under 1000 lines. */
export function scheduleActions(
  set: SetSchedule,
  get: () => ScheduleSlice & ScheduleHost,
  deps: { fail: (e: unknown) => string },
): ScheduleSlice {
  let scheduleFetch = 0
  let launchGeneration = 0
  const launches = new Map<string, {
    turnId: string
    afterFetch: number
    generation: number
    dataGeneration?: number
    checking?: boolean
  }>()

  const unlockRunNow = (id: string) => {
    launches.delete(id)
    set((s) => {
      if (!s.runningNowIds.has(id)) return {}
      const ids = new Set(s.runningNowIds)
      ids.delete(id)
      return { runningNowIds: ids }
    })
  }

  const resetScheduleLaunches = () => {
    launchGeneration++
    scheduleFetch++
    launches.clear()
    set((s) => (s.runningNowIds.size === 0 ? {} : { runningNowIds: new Set() }))
  }

  const reconcileLaunches = (rows: Schedule[], fetch: number) => {
    const currentDataGen = get().meta?.data_generation
    for (const [id, launch] of launches) {
      if (dataGenerationChanged(launch.dataGeneration, currentDataGen)) {
        unlockRunNow(id)
        continue
      }
      if (fetch <= launch.afterFetch) continue
      const row = rows.find((item) => item.id === id)
      if (!row || row.status === "cancelled" || row.running === false) {
        unlockRunNow(id)
      } else if (row.running === undefined && !launch.checking) {
        // The legacy list does not report activity. Use the acknowledged
        // turn's durable run so an idle or missing sidebar row cannot unlock it.
        const generation = launchGeneration
        launch.checking = true
        void api.schedule(id).then(({ runs }) => {
          if (generation !== launchGeneration || launches.get(id) !== launch) return
          if (dataGenerationChanged(launch.dataGeneration, get().meta?.data_generation)) {
            unlockRunNow(id)
            return
          }
          const run = runs.find((item) => item.turn_id === launch.turnId)
          if (run && run.status !== "running") unlockRunNow(id)
        }).catch(() => {
          // Keep the lock when the check fails. The next list refresh retries.
        }).finally(() => {
          if (generation === launchGeneration && launches.get(id) === launch) {
            launch.checking = false
          }
        })
      }
    }
  }

  const updateSchedules = (update: (rows: Schedule[]) => Schedule[]) => {
    // Invalidate a list request started before the confirmed mutation.
    scheduleFetch++
    set((s) => {
      const schedules = update(s.schedules)
      return { schedules, status: { ...s.status, waiting: Boolean(activeWake(schedules, s.activeId)) } }
    })
  }

  const applySchedule = (row: Schedule) => updateSchedules((rows) =>
    rows.some((item) => item.id === row.id)
      ? rows.map((item) => item.id === row.id ? row : item)
      : [...rows, row],
  )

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
        reconcileLaunches(incoming, n)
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
        applySchedule(await api.patchSchedule(id, patch))
        await get().refreshSchedules()
        return true
      } catch (e) {
        set({ error: deps.fail(e) })
        return false
      }
    },

    setScheduleEnabled: async (id, checked) => {
      const { meta, pendingToggleIds, runningNowIds, schedules, threads, patchSchedule } = get()
      const row = schedules.find((schedule) => schedule.id === id)
      if (meta?.startup === "restoring" || pendingToggleIds.has(id) ||
        !row || (row.status !== "active" && row.status !== "paused") ||
        isScheduleRunning(row, runningNowIds, threads)) return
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
        // Legacy engines can return 204 for a one-shot that finished just
        // before cancellation reached the server. Check its persisted state.
        const confirmed = await api.schedule(id).then(
          ({ schedule }) => schedule,
          (error: unknown) => {
            if (!(error instanceof ApiError && error.status === 404)) throw error
            return undefined
          },
        )
        if (confirmed && confirmed.status !== "cancelled") {
          applySchedule(confirmed)
          set({ error: t(resolveLocale(get().locale), confirmed.status === "done"
            ? "schedule.deleteCompletedUnavailable"
            : "schedule.deleteUnavailable") })
          return
        }

        updateSchedules((rows) => applyCancelledSchedule(rows, id))
        await get().refreshSchedules()
      } catch (e) {
        set({ error: deps.fail(e) })
      }
    },

    runScheduleNow: async (id) => {
      const { meta, runningNowIds } = get()
      if (meta?.startup === "restoring" || runningNowIds.has(id)) return
      const generation = launchGeneration
      const dataGeneration = meta?.data_generation
      set({ runningNowIds: new Set(runningNowIds).add(id), error: undefined })
      const row = get().schedules.find((s) => s.id === id)
      const activeId = get().activeId
      const already = get().status.running
      const painted = wakeTargetsOpenThread(row, activeId) && !already
      let accepted = false
      try {
        if (painted && activeId) {
          set((s) => ({
            status: withRunningClock(s.status),
            threads: setThreadRunning(s.threads, activeId, true),
            error: undefined,
          }))
        }
        const turn = await api.runSchedule(id)
        if (generation !== launchGeneration || dataGenerationChanged(dataGeneration, get().meta?.data_generation)) {
          return undefined
        }
        if (turn?.id && turn.thread_id) {
          launches.set(id, { turnId: turn.id, afterFetch: scheduleFetch, generation, dataGeneration })
          accepted = true
        }
        void get().refreshThreads()
        return turn
      } catch (e) {
        if (generation !== launchGeneration || dataGenerationChanged(dataGeneration, get().meta?.data_generation)) {
          return
        }
        const busy = e instanceof ApiError && e.code === "skipped_busy"
        if (painted && !busy && activeId) {
          set((s) => ({
            status: s.activeId === activeId
              ? { running: false, goal_verification: s.status.goal_verification }
              : s.status,
            threads: setThreadRunning(s.threads, activeId, false),
          }))
        }
        if (busy) {
          set({
            error: t(resolveLocale(get().locale), "schedule.skippedBusy"),
          })
          return
        }
        set({ error: deps.fail(e) })
      } finally {
        if (!accepted && generation === launchGeneration) unlockRunNow(id)
      }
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

    resetScheduleLaunches,
  }
}
