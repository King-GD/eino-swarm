import { useSyncExternalStore } from "react"

export interface ComposerPrediction {
  /** 1-3 ranked suggestions. Order is the server's own ranking. */
  items: string[]
  /** items[0]. Kept for the composer's Tab shortcut, which only ever offers
   *  the top suggestion. */
  text: string
  turnId: string
}

const CLEAR_KINDS = new Set([
  "user_message",
  "goal_continued",
  "plan_implemented",
  "schedule_fired",
  "resumed",
  "failure_continued",
  "restart_resumed",
  "compacted",
])

const MAX_SUGGESTIONS = 3

/** A terminal event older than this was replayed from history, not produced by
 *  a turn that just ended. Arming the pending marker there would promise a
 *  suggestion nobody asked the engine for. */
const PREDICTING_FRESH_MS = 2 * 60 * 1000
const PREDICTING_FUTURE_SKEW_MS = 30 * 1000

let dismissedTurn: string | undefined
const dismissedListeners = new Set<() => void>()

export function dismissPrediction(turnId: string | undefined): void {
  if (dismissedTurn === turnId) return
  dismissedTurn = turnId
  dismissedListeners.forEach((listener) => listener())
}

function subscribeDismissed(listener: () => void): () => void {
  dismissedListeners.add(listener)
  return () => { dismissedListeners.delete(listener) }
}

export function useDismissedPredictionTurn(): string | undefined {
  return useSyncExternalStore(subscribeDismissed, () => dismissedTurn)
}

/** What the strip under the latest answer should show. */
export type NextStepView =
  | { kind: "chips"; items: string[] }
  | { kind: "loading" }
  | { kind: "none" }

/** Missing means on. Only an explicit false stops suggestions. */
export function predictionsEnabled(value: boolean | undefined): boolean {
  return value !== false
}

/** The wire payload is a JSON array of up to 3 strings. Every row recorded
 *  before this shipped is plain text, so a payload that is not a JSON array
 *  (or fails to parse) is that one old suggestion, not an empty result —
 *  history keeps showing exactly what it always did. Blank entries and
 *  exact duplicates (case-insensitive) are dropped either way. */
export function parsePredictionItems(raw: string | undefined): string[] {
  const trimmed = (raw ?? "").trim()
  if (!trimmed) return []
  let parsed: unknown
  if (trimmed.startsWith("[")) {
    try {
      parsed = JSON.parse(trimmed)
    } catch {
      parsed = undefined
    }
  }
  const candidates = Array.isArray(parsed) && parsed.every((x): x is string => typeof x === "string")
    ? parsed
    : [trimmed]
  const seen = new Set<string>()
  const out: string[] = []
  for (const candidate of candidates) {
    const item = candidate.trim()
    if (!item) continue
    const key = item.toLowerCase()
    if (seen.has(key)) continue
    seen.add(key)
    out.push(item)
    if (out.length === MAX_SUGGESTIONS) break
  }
  return out
}

/** The latest completed turn owns the placeholder. An older call must not
 *  replace it, and a decline of this turn removes whatever was showing. */
export function nextComposerPrediction(
  turns: { id: string }[],
  current: ComposerPrediction | undefined,
  ev: { turn_id: string; text?: string; err?: string },
): ComposerPrediction | undefined {
  const latest = turns[turns.length - 1]?.id
  if (!ev.turn_id || ev.turn_id !== latest) return current
  if (ev.err) return undefined
  const items = parsePredictionItems(ev.text)
  if (items.length === 0) return undefined
  return { items, text: items[0], turnId: ev.turn_id }
}

/** Suggestions belong to the turn that produced them. Only that turn's row
 *  stays clickable; a newer turn clears both the chips and the marker, so an
 *  older row cannot be sent against the wrong context. */
export function nextStepView(
  state: { prediction?: ComposerPrediction; predictingTurn?: string },
  turnId: string,
  enabled: boolean,
): NextStepView {
  if (!enabled || !turnId) return { kind: "none" }
  const prediction = state.prediction
  if (prediction?.turnId === turnId && prediction.items.length > 0) {
    return { kind: "chips", items: prediction.items }
  }
  if (state.predictingTurn === turnId) return { kind: "loading" }
  return { kind: "none" }
}

/** True when a freshly finished turn may still be waiting for its suggestion.
 *  The engine always settles one (accepted or NONE), so a replayed terminal
 *  event from history must not arm this. */
export function armsPredicting(createdAt: string | undefined, now = Date.now()): boolean {
  const at = Date.parse(createdAt ?? "")
  if (!Number.isFinite(at)) return false
  const age = now - at
  return age >= -PREDICTING_FUTURE_SKEW_MS && age < PREDICTING_FRESH_MS
}

export function applyComposerPredictionEvent(
  state: { turns: { id: string }[]; prediction?: ComposerPrediction; predictingTurn?: string },
  ev: { kind: string; turn_id: string; text?: string; err?: string },
): void {
  if (CLEAR_KINDS.has(ev.kind)) {
    delete state.prediction
    delete state.predictingTurn
    return
  }
  if (ev.kind !== "composer_prediction") return
  // The engine settles every suggestion — accepted or NONE — so the pending
  // marker is spent the moment its answer for that turn arrives, even when
  // that answer is a decline.
  if (state.predictingTurn && state.predictingTurn === ev.turn_id) delete state.predictingTurn
  const accepted = nextComposerPrediction(state.turns, state.prediction, ev)
  if (accepted) state.prediction = accepted
  else delete state.prediction
}

/** Tab inserts only while the composer is empty. A typed draft wins. */
export function predictionToInsert(text: string, prediction: string | undefined): string | null {
  const next = prediction?.trim() ?? ""
  if (!next || text.trim() !== "") return null
  return next
}
