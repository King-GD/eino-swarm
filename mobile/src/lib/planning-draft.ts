// A PC refusal may reach us after Watch removed the planning badge.
// Carry the obligation back to the composer independently of error copy.
export class PlanningDraftError extends Error {}

export function draftFailure(error: unknown, planning: boolean) {
  if (!planning || error instanceof PlanningDraftError) return error
  return new PlanningDraftError(error instanceof Error ? error.message : String(error), { cause: error })
}

type Draft = { text: string; attached: File[]; planningOnly: boolean }

// The thread screen owns this in-memory draft. The composer unmounts on
// the roster and files pages, and a refusal can arrive while it's away.
// Subscribe only the input so typing doesn't render the whole transcript.
export function createPhoneDraft() {
  let state: Draft = { text: "", attached: [], planningOnly: false }
  const listeners = new Set<() => void>()
  const update = (patch: Partial<Draft>) => {
    state = { ...state, ...patch }
    for (const notify of listeners) notify()
  }
  return {
    snapshot: () => state,
    subscribe(notify: () => void) {
      listeners.add(notify)
      return () => { listeners.delete(notify) }
    },
    update,
    setText(value: string | ((text: string) => string)) {
      update({ text: typeof value === "function" ? value(state.text) : value })
    },
    setAttached(change: (files: File[]) => File[]) {
      update({ attached: change(state.attached) })
    },
  }
}
