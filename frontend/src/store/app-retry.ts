import type { StoreApi } from "zustand"

import { api } from "@/lib/api"
import { dataGenerationChanged } from "@/lib/data-generation"
import { setThreadRunning } from "@/lib/thread-title"
import { resumeFailedTurnTranscript } from "@/lib/transcript"
import type { AppState } from "./app"
import { withRunningClock } from "./app-stream"

export function continueFailedAction(
  set: StoreApi<AppState>["setState"],
  get: StoreApi<AppState>["getState"],
  visit: () => number,
  message: (error: unknown) => string,
): AppState["continueFailed"] {
  return async (turnId) => {
    const { activeId: id, meta, status: before, transcript } = get()
    if (meta?.startup === "restoring" || !id || !turnId) return false
    const generation = visit()
    const failed = transcript.turns.find((turn) => turn.id === turnId)
    const sameVisit = () => visit() === generation &&
      !dataGenerationChanged(meta?.data_generation, get().meta?.data_generation)

    try {
      await api.continueFailedTurn(id, turnId)
      if (!sameVisit()) return true
      set((s) => {
        if (s.activeId !== id) return { threads: setThreadRunning(s.threads, id, true) }

        // Retry retains the turn ID. A subsequent terminal receipt settles
        // this attempt, and a rewind may remove that very receipt and turn.
        const current = s.transcript.turns.find((turn) => turn.id === turnId)
        const live = s.status
        if ((failed && !current) ||
            (current?.completedSeq !== undefined && current.completedSeq !== failed?.completedSeq) ||
            (live.turn_id !== before.turn_id && live.turn_id !== turnId)) return {}

        const elapsed = Math.max(0, s.turns.find((turn) => turn.id === turnId)?.duration_ms ?? 0)
        const started = new Date(Date.now() - elapsed).toISOString()
        // Once the stream owns this attempt, it can already be waiting for a
        // new human decision. The admission response carries no such state.
        const status = live.turn_id === turnId && live.running
          ? withRunningClock(live, { started_at: live.started_at ?? started })
          : withRunningClock(live, { turn_id: turnId, started_at: started, awaiting_continue: false })
        return {
          threads: setThreadRunning(s.threads, id, true, Boolean(status.awaiting_answer)),
          error: undefined,
          status,
          transcript: resumeFailedTurnTranscript(s.transcript, turnId),
        }
      })
      return true
    } catch (error) {
      if (get().activeId === id && sameVisit()) set({ error: message(error) })
      return false
    }
  }
}
