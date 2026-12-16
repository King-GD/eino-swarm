import { describe, expect, it, vi } from "vitest"

import type { RemoteLink } from "./link"
import { t } from "./i18n"
import { answerPhoneQuestion, deliverPhoneFollowup, sendPhoneQueue } from "./phone-turn"
import { OpAnswer, OpDeliver, OpEvent, OpFollowupDrop, OpFollowupSteer, OpReady, type RemoteResponse, type WatchStatus } from "./rpc"
import { applyPush, emptyView, type PhoneView } from "./session"

describe("answerPhoneQuestion", () => {
  it("shows a rejected structured answer instead of silently leaving the question waiting", async () => {
    const rpc = vi.fn(async (): Promise<RemoteResponse> => ({
      v: 1, id: "a", ok: false, code: "bad_request", error: 'ask_user: missing an answer for "test_window"',
    }))
    const setError = vi.fn()
    const setPending = vi.fn()
    await expect(answerPhoneQuestion({
      view: emptyView,
      link: () => ({ alive: () => true, rpc }) as unknown as RemoteLink,
      setError,
      setPending,
    }, "thread", { call_id: "call", answers: { test_window: { answers: ["After review"] } } }))
      .rejects.toThrow("test_window")
    expect(rpc).toHaveBeenCalledWith({
      op: OpAnswer, thread_id: "thread", call_id: "call",
      answers: { test_window: { answers: ["After review"] } },
    })
    expect(setError).not.toHaveBeenCalled()
    expect(setPending.mock.calls.map(([pending]) => pending)).toEqual([true, false])
  })

  it("reports a rejected composer answer because it has no question-card alert", async () => {
    const rpc = vi.fn(async (): Promise<RemoteResponse> => ({
      v: 1, id: "a", ok: false, error: "answer no longer awaited",
    }))
    const setError = vi.fn()
    await expect(answerPhoneQuestion({
      view: emptyView,
      link: () => ({ alive: () => true, rpc }) as unknown as RemoteLink,
      setError,
      setPending: vi.fn(),
    }, "thread", { text: "After review" })).rejects.toThrow("answer no longer awaited")
    expect(setError).toHaveBeenCalledWith(expect.stringContaining("answer no longer awaited"))
  })
})

describe("deliverPhoneFollowup", () => {
  function fixture(rpc: RemoteLink["rpc"]) {
    const link = { alive: () => true, rpc } as unknown as RemoteLink
    let view: PhoneView = { ...emptyView(), threadId: "thread", caughtUp: true, followups: [
      { id: "first", seq: 1, text: "later" }, { id: "second", seq: 2, text: "change course" },
    ] }
    return {
      link: () => link, view: () => view,
      commit: vi.fn((next: typeof view) => { view = next }),
      fail: vi.fn(), setError: vi.fn(), setPending: vi.fn(),
    }
  }

  for (const mode of ["steer", "interrupt"] as const) {
    it(`sends the selected queue row and exact turn in a single ${mode} request`, async () => {
      const first = { id: "first", seq: 1, text: "later" }
      const rpc = vi.fn(async (): Promise<RemoteResponse> => ({ v: 1, id: "1", ok: true, followups: [first] }))
      const deps = fixture(rpc)
      await deliverPhoneFollowup(deps, "thread", other, mode, "turn-a")
      expect(rpc).toHaveBeenCalledTimes(1)
      expect(rpc).toHaveBeenCalledWith({
        op: "followup_selection", selection: { action: OpDeliver, seq: 2 }, thread_id: "thread", followup_id: "second", mode, expected_turn_id: "turn-a",
      })
      expect(deps.view().followups).toEqual([first])
    })
  }

  it.each(["idle", "steer", "interrupt"] as const)("keeps planning work on a mode conflict (%s)", async (mode) => {
    const deps = fixture(vi.fn(async () => ({ v: 1, id: "1", ok: false, code: "followup_planning_required" })))
    if (mode === "idle") await sendPhoneQueue(deps, OpFollowupSteer, "thread", other)
    else await deliverPhoneFollowup(deps, "thread", other, mode, "turn-a")
    expect(deps.commit).not.toHaveBeenCalled()
    expect(deps.setError).toHaveBeenCalledWith(t("delivery.planningRequired"))
  })

  it("keeps the row when the target finishes before the request arrives", async () => {
    const deps = fixture(vi.fn(async () => ({ v: 1, id: "1", ok: false, code: "delivery_turn_changed" })))
    await deliverPhoneFollowup(deps, "thread", other, "interrupt", "turn-a")
    expect(deps.commit).not.toHaveBeenCalled()
    expect(deps.setError).toHaveBeenCalledOnce()
  })

  it("ignores a queue acknowledgement after navigation", async () => {
    const deps = fixture(vi.fn(async () => ({ v: 1, id: "1", ok: true, followups: [] })))
    await deliverPhoneFollowup({ ...deps, view: emptyView }, "thread", other, "steer", "turn-a")
    expect(deps.commit).not.toHaveBeenCalled()
  })

  const other = { id: "second", seq: 2, text: "change course" }
  const watch = (view: PhoneView, status: WatchStatus) => applyPush(view, {
    v: 1, id: "", ok: true, op: OpEvent, thread_id: "thread", status,
    event: { thread_id: "thread", seq: 3, kind: "done", text: "", created_at: "2026-12-01T00:00:00Z" },
  })

  it.each([OpFollowupDrop, OpFollowupSteer] as const)("never replays %s by ID on an older PC", async (op) => {
    const rpc = vi.fn(async () => ({ v: 1, id: "a", ok: false, code: "unknown_op" }))
    const deps = fixture(rpc)
    await sendPhoneQueue(deps, op, "thread", other)
    expect(rpc).toHaveBeenCalledExactlyOnceWith({
      op: "followup_selection", selection: { action: op, seq: 2 }, thread_id: "thread", followup_id: other.id,
    })
    expect(deps.commit).not.toHaveBeenCalled()
    expect(deps.setError).toHaveBeenCalledWith(t("delivery.updatePC"))
  })

  it.each([false, true])("shows a changed revision without overwriting a later Watch (newer=%s)", async (newer) => {
    const updated = { ...other, seq: 3, text: "changed on the PC" }
    const live = { ...other, seq: 4, text: "edited again" }
    const deps = fixture(async () => ({
      v: 1, id: "a", ok: false, code: "followup_changed", followups: [updated], followup_snapshot: { epoch: "engine", seq: 3 },
    }))
    const applied = deliverPhoneFollowup(deps, "thread", other, "interrupt", "turn-a")
    if (newer) deps.commit(watch(deps.view(), { followups: [live], followup_snapshot: { epoch: "engine", seq: 4 } }))
    await applied
    expect(deps.view().followups).toEqual([newer ? live : updated])
    expect(deps.setError).toHaveBeenCalledWith(t("delivery.queueChanged"))
  })

  it("keeps a subsequent edit when a success arrives without a snapshot", async () => {
    const deps = fixture(async () => ({ v: 1, id: "a", ok: true }))
    const applied = sendPhoneQueue(deps, OpFollowupDrop, "thread", other)
    const updated = { ...other, seq: 3, text: "revised" }
    deps.commit(watch(deps.view(), { followups: [updated] }))
    await applied
    expect(deps.view().followups).toEqual([updated])
  })

  it.each([true, false])("keeps a newer Watch queue when the old drop reply arrives (snapshot support: %s)", async (cursor) => {
    let reply!: (value: RemoteResponse) => void
    const pending = new Promise<RemoteResponse>((resolve) => { reply = resolve })
    const deps = fixture(() => pending)
    const dropped = sendPhoneQueue(deps, OpFollowupDrop, "thread", { id: "first", seq: 1 })
    deps.commit(watch(deps.view(), {
      followups: [], ...(cursor ? { followup_snapshot: { epoch: "engine", seq: 2 } } : {}),
    }))
    reply({
      v: 1, id: "drop", ok: true, followups: [other],
      ...(cursor ? { followup_snapshot: { epoch: "engine", seq: 1 } } : {}),
    })
    await dropped

    expect(deps.view().followups).toEqual([])
  })

  it("keeps a newer drop snapshot when a sampled watch push arrives late", async () => {
    const deps = fixture(async () => ({
      v: 1, id: "drop", ok: true, followups: [], followup_snapshot: { epoch: "engine", seq: 2 },
    }))
    await sendPhoneQueue(deps, OpFollowupDrop, "thread", { id: "first", seq: 1 })
    deps.commit(watch(deps.view(), { followups: [other], followup_snapshot: { epoch: "engine", seq: 1 } }))

    expect(deps.view().lastSeq).toBe(3)
    expect(deps.view().followups).toEqual([])
  })

  it("takes a replacement engine queue from Watch ready before accepting its live snapshots", async () => {
    const deps = fixture(async () => ({
      v: 1, id: "drop", ok: true, followups: [], followup_snapshot: { epoch: "old-engine", seq: 20 },
    }))
    await sendPhoneQueue(deps, OpFollowupDrop, "thread", { id: "first", seq: 1 })
    // A receipt from a different engine is not evidence that a watch switched.
    const newQueue = { followups: [other], followup_snapshot: { epoch: "replacement", seq: 1 } }
    deps.commit(watch(deps.view(), newQueue))
    expect(deps.view().followups).toEqual([])

    deps.commit(applyPush(deps.view(), { v: 1, id: "", ok: true, op: OpReady, thread_id: "thread", status: newQueue }))
    expect(deps.view().followups).toEqual([other])
    expect(deps.view().followupSnapshot).toEqual(newQueue.followup_snapshot)
  })
})
