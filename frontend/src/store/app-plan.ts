import { api } from "@/lib/api"
import { setThreadRunning } from "@/lib/thread-title"
import type { Thread, ThreadStatus } from "@/lib/types"

/** /plan and ask_user actions. Kept out of app.ts so that file stays under
 *  1000 lines — the store object would otherwise grow with every slash. */

export type PlanAskSlice = {
  setPlan: (text: string, threadId?: string) => Promise<boolean>
  savePlan: (text: string) => Promise<void>
  leavePlan: () => Promise<void>
  implementPlan: () => Promise<void>
  answerAsk: (
    callId: string,
    answers: Record<string, { answers: string[] }>,
  ) => Promise<void>
}

type PlanHost = {
  activeId?: string
  status: ThreadStatus
  threads: Thread[]
  newThread: (projectId?: string) => Promise<string | undefined>
  send: (text: string, images?: undefined, opts?: { threadId?: string; command?: "goal" | "plan" }) => Promise<boolean | void>
}

type SetPlan = (
  partial:
    | Partial<{ threads: Thread[]; error?: string; status: ThreadStatus }>
    | ((s: PlanHost) => Partial<{ threads: Thread[]; error?: string; status: ThreadStatus }>),
) => void

export function planAskActions(
  set: SetPlan,
  get: () => PlanHost,
  deps: {
    currentThread: () => Promise<string | undefined>
    fail: (e: unknown) => string
    withRunningClock: (
      status: ThreadStatus,
      extra?: Partial<ThreadStatus>,
    ) => ThreadStatus
  },
): PlanAskSlice {
  const patchThreads = (id: string, updated: Thread) =>
    set((s) => ({
      threads: s.threads.map((t) => (t.id === id ? { ...t, ...updated } : t)),
      error: undefined,
    }))

  return {
    setPlan: async (text, threadId) => {
      let id = threadId ?? await deps.currentThread()
      if (!id) {
        id = await get().newThread()
        if (!id) return false
      }
      try {
        const running = id === get().activeId ? get().status.running : (await api.thread(id)).status.running
        const arg = text.trim()
        if (arg && !running) {
          // Preserve the command through transport so its argument is not dispatched again.
          set({ error: undefined })
          return (await get().send(`/plan ${arg}`, undefined, { threadId: id, command: "plan" })) !== false
        }
        const updated = await api.patchThread(id, { plan_mode: true })
        patchThreads(id, updated)
        return true
      } catch (e) {
        set({ error: deps.fail(e) })
        return false
      }
    },

    savePlan: async (text) => {
      const id = get().activeId
      if (!id) return
      try {
        const updated = await api.patchThread(id, { plan_markdown: text })
        patchThreads(id, updated)
      } catch (e) {
        set({ error: deps.fail(e) })
      }
    },

    leavePlan: async () => {
      const id = get().activeId
      if (!id) return
      try {
        const updated = await api.patchThread(id, { plan_mode: false })
        patchThreads(id, updated)
      } catch (e) {
        set({ error: deps.fail(e) })
      }
    },

    implementPlan: async () => {
      const id = get().activeId
      if (!id) return
      try {
        const got = await api.implementPlan(id)
        set((s) => ({
          threads: setThreadRunning(
            s.threads.map((t) =>
              t.id === id ? { ...t, plan_mode: false } : t,
            ),
            id,
            true,
          ),
          status: deps.withRunningClock(s.status, {
            turn_id: got.turn?.id,
            started_at: got.turn?.started_at,
          }),
          error: undefined,
        }))
      } catch (e) {
        set({ error: deps.fail(e) })
      }
    },

    answerAsk: async (callId, answers) => {
      const { activeId: id, status } = get()
      if (!id) return
      set({ error: undefined })
      try {
        await api.answerTurn(id, { call_id: callId, answers })
        // The receipt can arrive after navigation or a new ask on the same turn.
        // In that case the newer stream state already owns the composer.
        if (get().activeId !== id || get().status !== status) return
        set((s) => ({
          status: { ...s.status, awaiting_answer: false },
          threads: setThreadRunning(s.threads, id, s.status.running, false),
        }))
      } catch (e) {
        if (get().activeId === id && get().status.turn_id === status.turn_id) set({ error: deps.fail(e) })
      }
    },
  }
}
