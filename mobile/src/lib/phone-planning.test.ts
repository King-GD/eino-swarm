import { describe, expect, it, vi } from "vitest"

import { t } from "./i18n"
import { PlanningDraftError } from "./planning-draft"
import type { RemoteLink } from "./link"
import { answerPhoneQuestion, deliverPhoneFollowup, sendPhoneQueue, sendPhoneTurn } from "./phone-turn"
import { OpAnswer, OpDeliver, OpFollowupDrop, OpFollowupSteer, OpMeta, OpPut, OpSend, OpSteer, type RemoteRequest, type RemoteResponse } from "./rpc"
import { emptyView, type PhoneView } from "./session"

type Input = Omit<RemoteRequest, "v" | "id">

function fixture(code = "plan_changed") {
  let view: PhoneView = { ...emptyView(), threadId: "t", detail: { id: "t", title: "Sample", plan_on: true }, followups: [{ id: "q", seq: 1, text: "pending" }] }
  const exit = () => { view = { ...view, detail: { ...view.detail!, plan_on: false } } }
  const rpc = vi.fn(async (req: Input): Promise<RemoteResponse> => {
    if (req.op === OpMeta || req.op === OpPut) {
      exit()
      return { v: 1, id: "staged", ok: true, web_execution_supported: true }
    }
    return { v: 1, id: "refused", ok: false, code }
  })
  const link = { alive: () => true, rpc, webExecutionSupported: true } as unknown as RemoteLink
  const deps = {
    link: () => link, view: () => view, commit: vi.fn((next: PhoneView) => { view = next }),
    fail: vi.fn(), setError: vi.fn(), setPending: vi.fn(),
  }
  return { rpc, deps, exit, link }
}

describe("planning submissions over an existing phone link", () => {
  for (const op of [OpSend, OpSteer, OpDeliver]) {
    it(`binds ${op} before the attachment upload can change the current view`, async () => {
      const { deps, rpc } = fixture()
      const bytes = new TextEncoder().encode("evidence")
      const file = new File([bytes], "sample.txt", { type: "text/plain" })
      // This DOM test host lacks File.arrayBuffer. Exercise actual framing with the same bytes.
      file.arrayBuffer = async () => bytes.buffer
      await expect(sendPhoneTurn(deps, op, "t", "Review", { files: [file], images: [], providerId: "", model: "", reasoning: "" })).rejects.toThrow("refused")
      expect(rpc).toHaveBeenCalledTimes(2)
      const [put, send] = rpc.mock.calls.map(([req]) => req)
      expect(put.op).toBe(OpPut)
      expect(send).toMatchObject({ op: "planning_input", planning_action: op, thread_id: "t", puts: [put.put_id] })
      expect(deps.commit).not.toHaveBeenCalled()
      expect(deps.fail).not.toHaveBeenCalled()
      expect(deps.setError).toHaveBeenCalledWith(t("delivery.planChanged"))
    })
  }

  it("retains the obligation before capability discovery and prevents legacy resubmission", async () => {
    const { deps, link, rpc } = fixture("unknown_op")
    link.webExecutionSupported = undefined
    await expect(sendPhoneTurn(deps, OpDeliver, "t", "Check")).rejects.toThrow("refused")
    expect(rpc.mock.calls.map(([req]) => req.op)).toEqual([OpMeta, "planning_input"])
    expect(deps.setError).toHaveBeenCalledWith(t("delivery.updatePC"))
  })

  it("keeps the old PC fallback for an ordinary unguarded message", async () => {
    const { deps, rpc, exit } = fixture("unknown_op")
    exit()
    await expect(sendPhoneTurn(deps, OpDeliver, "t", "Check")).rejects.toThrow("refused")
    expect(rpc.mock.calls.map(([req]) => req.op)).toEqual([OpDeliver, OpSend])
  })

  it("checks every selected revision and requires planning only for delivery", async () => {
    const { deps, rpc } = fixture()
    await deliverPhoneFollowup(deps, "t", { id: "q", seq: 1 }, "interrupt", "active")
    await sendPhoneQueue(deps, OpFollowupSteer, "t", { id: "q", seq: 1 })
    await sendPhoneQueue(deps, OpFollowupDrop, "t", { id: "q", seq: 1 })
    expect(rpc.mock.calls.map(([req]) => req)).toEqual([
      { op: "followup_selection", selection: { action: OpDeliver, seq: 1, planning_only: true }, thread_id: "t", followup_id: "q", expected_turn_id: "active", mode: "interrupt" },
      { op: "followup_selection", selection: { action: OpFollowupSteer, seq: 1, planning_only: true }, thread_id: "t", followup_id: "q" },
      { op: "followup_selection", selection: { action: OpFollowupDrop, seq: 1 }, thread_id: "t", followup_id: "q" },
    ])
    expect(deps.view().followups).toHaveLength(1)
  })

  it("keeps both answer forms bound to their original question", async () => {
    const { deps, rpc } = fixture()
    for (const value of [{ text: "response" }, { answers: { sample: { answers: ["one"] } } }]) {
      const answer = { ...value, expected_turn_id: "active", call_id: "ask" }
      await expect(answerPhoneQuestion(deps, "t", answer)).rejects.toThrow(t("delivery.planChanged"))
      expect(rpc).toHaveBeenLastCalledWith({ op: "planning_input", planning_action: OpAnswer, thread_id: "t", ...answer })
    }
    expect(deps.setError).toHaveBeenCalledTimes(1)
  })
})

it("uses the mode on the displayed conversation if Watch advanced just before the tap", async () => {
  const { deps, exit, rpc } = fixture()
  exit()
  const displayed = { ...deps, planningThread: "t" }
  await expect(sendPhoneTurn(displayed, OpSend, "t", "Inspect")).rejects.toThrow("refused")
  expect(rpc).toHaveBeenLastCalledWith(expect.objectContaining({ op: "planning_input", planning_action: OpSend }))
  await expect(sendPhoneTurn(displayed, OpSend, "other", "Inspect")).rejects.toThrow("refused")
  expect(rpc).toHaveBeenLastCalledWith(expect.objectContaining({ op: OpSend, thread_id: "other" }))
})

it("returns the PC planning refusal to an older screen without restricting an ordinary refusal", async () => {
  for (const code of ["plan_changed", "invalid_input"]) {
    const { deps, exit } = fixture(code)
    exit()
    for (const submit of [
      () => sendPhoneTurn(deps, OpDeliver, "t", "Review"),
      () => answerPhoneQuestion(deps, "t", { text: "Review", call_id: "other" }),
    ]) {
      if (code === "plan_changed") await expect(submit()).rejects.toBeInstanceOf(PlanningDraftError)
      else await expect(submit()).rejects.not.toBeInstanceOf(PlanningDraftError)
    }
  }
})

it("retains planning on a disconnected link or a disconnected request", async () => {
  for (const offline of [true, false]) {
    const { deps, link, rpc } = fixture()
    const cause = new Error("unreachable")
    rpc.mockRejectedValue(cause)
    const network = { ...deps, link: () => offline ? null : link }
    await expect(sendPhoneTurn(network, OpDeliver, "t", "Check")).rejects.toBeInstanceOf(PlanningDraftError)
    await expect(answerPhoneQuestion(network, "t", { text: "Check" })).rejects.toBeInstanceOf(PlanningDraftError)
    if (offline) expect(deps.fail).not.toHaveBeenCalled()
    else expect(deps.fail).toHaveBeenCalledWith(cause)
  }
})
