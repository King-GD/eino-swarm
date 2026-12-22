import { ApiError, api } from "@/lib/api"
import { resolveLocale, t, type LocalePref } from "@/lib/i18n"
import { askStatusFromTranscript, completeAskAnswers } from "@/lib/transcript-ask"
import { MANAGER_ID, type TranscriptState } from "@/lib/transcript"
import { mergeThreadPatch, setThreadRunning } from "@/lib/thread-title"
import type { Meta, Thread, ThreadStatus } from "@/lib/types"
import { applyAcceptedAsks, finishAskSubmission, trackAskSubmission } from "./thread-history"

/** /plan and ask_user actions. Kept out of app.ts so that file stays under
 *  1000 lines — the store object would otherwise grow with every slash. */

export type PlanAskSlice = {
  setPlan: (text: string, threadId?: string) => Promise<boolean>
  savePlan: (text: string, threadId: string, original: string) => Promise<boolean>
  leavePlan: () => Promise<void>
  implementPlan: (reviewed: Pick<Thread, "id" | "plan_markdown">) => Promise<void>
  answerAsk: (
    callId: string,
    answers: Record<string, { answers: string[] }>,
    expectedTurnId?: string,
  ) => Promise<void>
}

type PlanHost = {
  activeId?: string
  locale: LocalePref
  meta?: Meta
  transcript: TranscriptState
  status: ThreadStatus
  threads: Thread[]
  newThread: (projectId?: string) => Promise<string | undefined>
  send: (text: string, images?: undefined, opts?: { threadId?: string; command?: "goal" | "plan" }) => Promise<boolean | void>
}

type SetPlan = (
  partial:
    | Partial<{ threads: Thread[]; error?: string; status: ThreadStatus; transcript: TranscriptState }>
    | ((s: PlanHost) => Partial<{ threads: Thread[]; error?: string; status: ThreadStatus; transcript: TranscriptState }>),
) => void

export function planAskActions(
  set: SetPlan,
  get: () => PlanHost,
  deps: {
    currentThread: () => Promise<string | undefined>
    openGeneration: () => number
    fail: (e: unknown) => string
    withRunningClock: (
      status: ThreadStatus,
      extra?: Partial<ThreadStatus>,
    ) => ThreadStatus
  },
): PlanAskSlice {
  const planError = (e: unknown) => {
    if (e instanceof ApiError && e.code === "plan_too_long" && typeof e.details?.limit === "number") {
      return t(resolveLocale(get().locale), "plan.tooLong", { limit: e.details.limit })
    }
    return deps.fail(e)
  }
  const handlePlanFailure = async (
    e: unknown, id: string, original: string, ownsView: () => boolean, action: "edit" | "approve",
  ) => {
    if (!ownsView()) return
    if (!(e instanceof ApiError && e.code === "plan_changed")) {
      set({ error: planError(e) })
      return
    }
    // Only refresh the revision this action referred to. A newer update
    // or a switch to a different conversation owns its own state.
    try {
      const { thread } = await api.thread(id)
      if (!ownsView()) return
      set((s) => ({
        threads: s.threads.map((row) => row.id === id && row.plan_mode && (row.plan_markdown ?? "") === original
          ? { ...row, plan_mode: thread.plan_mode, plan_markdown: thread.plan_markdown } : row),
        error: t(resolveLocale(s.locale), action === "edit" ? "plan.editChanged" : "plan.changed"),
      }))
    } catch {
      if (ownsView()) set({ error: t(resolveLocale(get().locale), "plan.refreshFailed") })
    }
  }
  const patchThreads = (id: string, updated: Thread) =>
    set((s) => ({
      threads: s.threads.map((t) => (t.id === id ? mergeThreadPatch(t, updated) : t)),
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

    savePlan: async (text, id, original) => {
      if (!id || id !== get().activeId) return false
      const generation = deps.openGeneration()
      const epoch = get().meta?.data_generation
      const ownsView = () => get().activeId === id && deps.openGeneration() === generation &&
        get().meta?.data_generation === epoch
      try {
        const updated = await api.patchThread(id, { plan_markdown: text, expected_plan_markdown: original })
        if (!ownsView()) return false
        set((s) => ({
          threads: s.threads.map((row) => row.id === id && row.plan_mode && (row.plan_markdown ?? "") === original
            ? { ...row, plan_markdown: updated.plan_markdown } : row),
          error: undefined,
        }))
        return true
      } catch (e) {
        await handlePlanFailure(e, id, original, ownsView, "edit")
        return false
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

    implementPlan: async (reviewed) => {
      const { activeId: id, meta, status: before } = get()
      if (!id || reviewed.id !== id || !reviewed.plan_markdown?.trim()) return
      const generation = deps.openGeneration()
      const ownsView = () => get().activeId === id && deps.openGeneration() === generation &&
        get().meta?.data_generation === meta?.data_generation
      try {
        const { turn } = await api.implementPlan(id, reviewed.plan_markdown)
        if (!ownsView()) return
        set((s) => {
          const current = s.status.turn_id
          // The action starts a new turn. Its receipt cannot restart that
          // turn after the stream has settled it or another turn owns the view.
          if (current !== before.turn_id && current !== turn.id ||
              !s.status.running && current === turn.id ||
              s.transcript.turns.some((row) => row.id === turn.id && row.status !== "running")) return {}
          return {
            threads: setThreadRunning(
              s.threads.map((t) => t.id === id ? { ...t, plan_mode: false } : t),
              id,
              true,
            ),
            status: deps.withRunningClock(s.status, { turn_id: turn.id, started_at: turn.started_at }),
            error: undefined,
          }
        })
      } catch (e) {
        await handlePlanFailure(e, id, reviewed.plan_markdown, ownsView, "approve")
      }
    },

    answerAsk: async (callId, answers, expectedTurnId) => {
      const { activeId: id, meta, status, transcript } = get()
      if (!id) return
      const turnId = expectedTurnId ?? status.turn_id
      const ownsView = () => get().activeId === id && get().status.turn_id === turnId &&
        get().meta?.data_generation === meta?.data_generation
      const pendingAsk = (state: TranscriptState) => state.agents[MANAGER_ID]?.blocks.find((row) =>
        row.question?.pending && row.question.callId === callId && (!turnId || row.turnId === turnId))
      const request = pendingAsk(transcript)
      const card = request?.question
      const normalized = card && Object.fromEntries(card.questions.map((q) => [q.id, answers[q.id]?.answers[0]?.trim() ?? ""]))
      const submission = request && card?.waitSeq && normalized && completeAskAnswers(card.questions, normalized)
        ? { turnId: request.turnId, callId, waitSeq: card.waitSeq, answers: normalized }
        : undefined
      if (submission) trackAskSubmission(id, submission)
      if (ownsView()) set({ error: undefined })
      try {
        const planning = get().threads.find((row) => row.id === id)?.plan_mode
        const { answered } = await api.answerTurn(id, { call_id: callId, answers, ...(turnId ? { expected_turn_id: turnId } : {}), ...(planning ? { planning_only: true } : {}) })
        const accepted = answered && get().meta?.data_generation === meta?.data_generation
        if (!submission || !finishAskSubmission(id, submission, accepted) || !accepted) return
        set((s) => {
          if (s.activeId !== id) return {}
          const transcript = applyAcceptedAsks(id, s.transcript)
          if (!s.status.running || (s.status.turn_id && s.status.turn_id !== submission.turnId)) return { transcript }
          const status = askStatusFromTranscript(transcript, s.status)
          return { transcript, status, threads: setThreadRunning(s.threads, id, status.running, Boolean(status.awaiting_answer)) }
        })
      } catch (e) {
        const pending = !submission || finishAskSubmission(id, submission, false)
        if (pending && ownsView() && (!request || pendingAsk(get().transcript))) set({ error: deps.fail(e) })
      }
    },
  }
}
