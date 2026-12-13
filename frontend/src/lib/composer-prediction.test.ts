import { describe, expect, it } from "vitest"

import {
  applyComposerPredictionEvent,
  armsPredicting,
  nextComposerPrediction,
  nextStepView,
  parsePredictionItems,
  predictionToInsert,
  predictionsEnabled,
  type ComposerPrediction,
} from "./composer-prediction"
import { MANAGER_ID, emptyTranscript, placePendingEdit, reduceEvent, rewindTranscript } from "./transcript"
import type { SwarmEvent } from "./types"

function ev(partial: Partial<SwarmEvent> & { kind: string; seq: number }): SwarmEvent {
  return {
    thread_id: "th_1",
    turn_id: "tn_1",
    agent_id: MANAGER_ID,
    created_at: "2026-11-03T00:00:00Z",
    ...partial,
  }
}

describe("prediction payloads", () => {
  it("reads the JSON array the engine records now", () => {
    expect(parsePredictionItems('["a","b","c","d"]')).toEqual(["a", "b", "c"])
  })

  it("keeps a pre-upgrade plain-text row as the single suggestion it was", () => {
    expect(parsePredictionItems("Continue from the latest reply")).toEqual(["Continue from the latest reply"])
    // Not JSON but starts like an array: a broken payload is still one line,
    // not an empty result that would silently hide a recorded suggestion.
    expect(parsePredictionItems("[not json")).toEqual(["[not json"])
    // A bracketed non-string JSON array (e.g. legacy plain text "[1, 2, 3]")
    // stays intact rather than being silently dropped.
    expect(parsePredictionItems("[1, 2, 3]")).toEqual(["[1, 2, 3]"])
  })

  it("drops blanks and exact duplicates without reordering", () => {
    expect(parsePredictionItems('["  a  ","", "A" ,"b"]')).toEqual(["a", "b"])
    expect(parsePredictionItems("   ")).toEqual([])
    expect(parsePredictionItems(undefined)).toEqual([])
  })
})

describe("next-step suggestions", () => {
  it("keeps a suggestion for the latest idle turn and drops the rest", () => {
    expect(predictionsEnabled(undefined)).toBe(true)
    expect(predictionsEnabled(false)).toBe(false)
    expect(predictionToInsert("", "  next  ")).toBe("next")
    expect(predictionToInsert("typed", "next")).toBeNull()
    expect(predictionToInsert(" \n\t", "next")).toBeNull()
    expect(predictionToInsert("", "  ")).toBeNull()

    const current: ComposerPrediction = { items: ["older"], text: "older", turnId: "tn_0" }
    expect(nextComposerPrediction([{ id: "tn_1" }], current, { turn_id: "tn_0", text: "stale" })).toEqual(current)
    expect(nextComposerPrediction([{ id: "tn_1" }], current, { turn_id: "tn_1", text: '["next","also"]' })).toEqual({
      items: ["next", "also"],
      text: "next",
      turnId: "tn_1",
    })
    expect(nextComposerPrediction([{ id: "tn_1" }], current, { turn_id: "tn_1", err: "no suggestion" })).toBeUndefined()
  })

  it("shows the suggestion from history without a chat row", () => {
    let state = emptyTranscript()
    state = reduceEvent(state, ev({ kind: "user_message", seq: 1, text: "hello" }))
    state = reduceEvent(state, ev({ kind: "done", seq: 2, text: "finished" }))
    state = reduceEvent(state, ev({
      kind: "composer_prediction",
      seq: 3,
      agent_id: "composer-prediction",
      text: '["Continue from the latest reply"]',
    }))
    expect(state.prediction).toEqual({
      items: ["Continue from the latest reply"],
      text: "Continue from the latest reply",
      turnId: "tn_1",
    })
    expect(state.agents["composer-prediction"]).toBeUndefined()
    const blocks = state.agents[MANAGER_ID]?.blocks ?? []
    expect(blocks.some((block) => block.kind !== "trace" && block.text?.includes("Continue from the latest reply"))).toBe(false)
    expect(blocks.some((block) => block.kind === "trace" && block.quiet && block.traceKind === "composer_prediction")).toBe(true)

    state = reduceEvent(state, ev({ kind: "user_message", seq: 4, turn_id: "tn_2", text: "again" }))
    expect(state.prediction).toBeUndefined()
  })

  it("clears a suggestion when the conversation moves or the turn declines", () => {
    const seeded = {
      ...emptyTranscript(),
      prediction: { items: ["next"], text: "next", turnId: "tn_1" },
    }
    expect(reduceEvent(seeded, ev({ kind: "schedule_fired", seq: 2, text: "check" })).prediction).toBeUndefined()
    expect(reduceEvent(seeded, ev({ kind: "goal_continued", seq: 2 })).prediction).toBeUndefined()
    expect(reduceEvent(seeded, ev({ kind: "resumed", seq: 2 })).prediction).toBeUndefined()
    expect(rewindTranscript(seeded, 1).prediction).toBeUndefined()
    expect(placePendingEdit(seeded, "edited").prediction).toBeUndefined()

    let state = emptyTranscript()
    state = reduceEvent(state, ev({ kind: "user_message", seq: 1, text: "hello" }))
    state = reduceEvent(state, ev({ kind: "done", seq: 2, text: "finished" }))
    state = reduceEvent(state, ev({ kind: "composer_prediction", seq: 3, text: "next" }))
    state = reduceEvent(state, ev({ kind: "composer_prediction", seq: 4, err: "no suggestion" }))
    expect(state.prediction).toBeUndefined()
  })

  it("leaves an unrelated event's suggestion in place", () => {
    const state = {
      ...emptyTranscript(),
      turns: [{ id: "tn_1", userText: "", status: "done" as const }],
      prediction: { items: ["next"], text: "next", turnId: "tn_1" },
    }
    applyComposerPredictionEvent(state, { kind: "usage", turn_id: "tn_1" })
    expect(state.prediction?.text).toBe("next")
  })
})

describe("the pending placeholder", () => {
  it("arms only for a turn that just finished, not for replayed history", () => {
    const now = Date.parse("2026-12-02T12:00:00Z")
    expect(armsPredicting(new Date(now - 5_000).toISOString(), now)).toBe(true)
    expect(armsPredicting(new Date(now + 10_000).toISOString(), now)).toBe(true)
    expect(armsPredicting(new Date(now + 60_000).toISOString(), now)).toBe(false)
    expect(armsPredicting(new Date(now - 10 * 60_000).toISOString(), now)).toBe(false)
    expect(armsPredicting(undefined, now)).toBe(false)
    expect(armsPredicting("not a date", now)).toBe(false)
  })

  it("arms on a fresh manager finish and is spent by the answer, accepted or declined", () => {
    const fresh = new Date().toISOString()
    let state = emptyTranscript()
    state = reduceEvent(state, ev({ kind: "user_message", seq: 1, text: "hello", created_at: fresh }))
    state = reduceEvent(state, ev({ kind: "done", seq: 2, text: "finished", created_at: fresh }))
    expect(state.predictingTurn).toBe("tn_1")

    const accepted = reduceEvent(state, ev({ kind: "composer_prediction", seq: 3, text: '["next"]', created_at: fresh }))
    expect(accepted.predictingTurn).toBeUndefined()
    expect(accepted.prediction?.items).toEqual(["next"])

    const declined = reduceEvent(state, ev({ kind: "composer_prediction", seq: 3, err: "no suggestion", created_at: fresh }))
    expect(declined.predictingTurn).toBeUndefined()
    expect(declined.prediction).toBeUndefined()
  })

  it("does not arm for a failed turn, empty final, or a worker's terminal event", () => {
    const fresh = new Date().toISOString()
    const failed = reduceEvent(emptyTranscript(), ev({ kind: "error", seq: 2, err: "boom", created_at: fresh }))
    expect(failed.predictingTurn).toBeUndefined()

    const emptyFinal = reduceEvent(emptyTranscript(), ev({ kind: "done", seq: 2, text: "   ", created_at: fresh }))
    expect(emptyFinal.predictingTurn).toBeUndefined()

    const worker = reduceEvent(emptyTranscript(), ev({ kind: "done", seq: 2, agent_id: "worker-1", text: "ok", created_at: fresh }))
    expect(worker.predictingTurn).toBeUndefined()
  })

  it("is cleared when the conversation moves on", () => {
    const seeded = { ...emptyTranscript(), predictingTurn: "tn_1" }
    expect(reduceEvent(seeded, ev({ kind: "user_message", seq: 3, turn_id: "tn_2", text: "again" })).predictingTurn).toBeUndefined()
    expect(rewindTranscript(seeded, 1).predictingTurn).toBeUndefined()
    expect(placePendingEdit(seeded, "edited").predictingTurn).toBeUndefined()
  })
})

describe("nextStepView", () => {
  const prediction: ComposerPrediction = { items: ["a", "b"], text: "a", turnId: "tn_1" }

  it("gives chips to the turn that owns them and nothing to any other", () => {
    expect(nextStepView({ prediction }, "tn_1", true)).toEqual({ kind: "chips", items: ["a", "b"] })
    expect(nextStepView({ prediction }, "tn_0", true)).toEqual({ kind: "none" })
  })

  it("shows the placeholder only while that turn is still waiting", () => {
    expect(nextStepView({ predictingTurn: "tn_1" }, "tn_1", true)).toEqual({ kind: "loading" })
    expect(nextStepView({ predictingTurn: "tn_2" }, "tn_1", true)).toEqual({ kind: "none" })
  })

  it("shows neither when the feature is off", () => {
    expect(nextStepView({ prediction, predictingTurn: "tn_1" }, "tn_1", false)).toEqual({ kind: "none" })
  })
})
