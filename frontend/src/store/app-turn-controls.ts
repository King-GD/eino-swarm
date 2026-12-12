import { api, ApiError } from "@/lib/api"
import type { AppState } from "./app"

export function stopIsPending(state: AppState): boolean {
  const request = state.pendingStop
  return Boolean(state.activeId && request && (!request.turnId || request.turnId === state.status.turn_id))
}

export function turnControlActions(
  set: (patch: Partial<AppState>) => void,
  get: () => AppState,
  visit: () => number,
  reconnect: () => void,
  message: (error: unknown) => string,
): Pick<AppState, "interrupt" | "extendTurn"> {
  return {
    interrupt: async () => {
      const state = get()
      const id = state.activeId
      if (!id || stopIsPending(state)) return
      const generation = visit()
      const request = { turnId: state.status.turn_id }
      const current = () => get().activeId === id && visit() === generation && get().pendingStop === request
      set({ pendingStop: request })
      try {
        await api.interrupt(id)
      } catch (error) {
        // The turn can already be idle on the engine while this view looks live.
        if (!(error instanceof ApiError && error.code === "idle")) {
          if (current()) set({ error: message(error), pendingStop: undefined })
          return
        }
      }
      if (!current()) return
      // A Stop acknowledgement can arrive even when the event stream has stalled.
      if (get().status.running && stopIsPending(get())) reconnect()
      set({ pendingStop: undefined })
    },
    extendTurn: async (proceed, target) => {
      const { activeId: id, status } = get()
      if (!id || status.continue_pause_id && !target || target && status.turn_id && status.turn_id !== target.turnId) return
      const generation = visit()
      try {
        await api.continueTurn(id, proceed, target)
      } catch (error) {
        if (get().activeId === id && visit() === generation && !(error instanceof ApiError && error.code === "idle")) {
          set({ error: message(error) })
        }
      }
    },
  }
}
