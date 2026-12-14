import { describe, expect, it } from "vitest"

import { goalPauseKey, goalPauseReasonKey, goalProgress } from "./goal-progress"

describe("goal checklist observations", () => {
  const event = { agent_id: "manager", turn_id: "t", seq: 6 }
  const item = { criterion: "Review outputs", observed: 4, expected: 3, evidence: "Four reviewed.", done: true }
  const read = (data: unknown) => goalProgress({ ...event, text: JSON.stringify(data) })

  it("distinguishes a minimum from a frozen exact target", () => {
    expect(read({ items: [item], ready: true })).toBeUndefined()
    expect(read({ items: [{ ...item, at_least: true }], ready: true })).toMatchObject({ passed: 1, total: 1 })
    for (const value of [
      { ...item, observed: 2, at_least: true }, { ...item, at_least: "true" },
      { ...item, observed: 3, evidence: "" }, { ...item, observed: 3, criterion: " " },
      { ...item, expected: 0, observed: 0 }, { ...item, observed: Number.MAX_SAFE_INTEGER + 1 },
    ]) expect(read({ items: [value], ready: true })).toBeUndefined()
    const met = { ...item, observed: 3 }
    expect(read({ items: [met, met], ready: true })).toBeUndefined()
    expect(read({ items: [met], ready: false, next_step: "Proceed" })).toBeUndefined()
    expect(read({ items: [{ ...met, done: false }], ready: false })).toBeUndefined()
  })

  it("keeps clipped snapshots distinct from final completion", () => {
    expect(read({ clipped: true, passed: 1, total: 2, next_step: "Continue" }))
      .toEqual({ clipped: true, items: [], passed: 1, total: 2, nextStep: "Continue" })
    for (const data of [{ passed: 3, total: 2 }, { passed: 1, total: 33 }, { total: -1 }, { passed: 0, total: 0 }]) {
      expect(read({ clipped: true, ...data })).toBeUndefined()
    }
  })

  it("explains failed recovery without displaying raw internal errors", () => {
    expect(goalPauseKey('{"reason":"unchanged_results"}')).toBe("notice.goalUnchanged")
    expect(goalPauseKey('{"reason":"model_retry_exhausted"}')).toBe("notice.goalModelExhausted")
    expect(goalPauseKey('{"reason":"model_retry_state_unavailable"}')).toBe("notice.goalProgressUnavailable")
    expect(goalPauseReasonKey("goal_progress_unavailable")).toBe("goal.unavailableReason")
    expect(goalPauseReasonKey("schedule_claim_unverified")).toBe("goal.unverifiedReason")
    expect(goalPauseKey("legacy")).toBeUndefined()
    expect(goalPauseReasonKey("unknown")).toBeUndefined()
  })
})
