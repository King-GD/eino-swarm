import { act, fireEvent, render, screen } from "@testing-library/react"
import { expect, it, vi } from "vitest"

import { Composer, type ComposerExtra } from "./composer"
import type { RemoteLink } from "@/lib/link"
import { answerPhoneQuestion, sendPhoneTurn } from "@/lib/phone-turn"
import { OpAnswer, OpDeliver, OpPlanningInput, type RemoteRequest, type RemoteResponse } from "@/lib/rpc"
import { createPhoneDraft } from "@/lib/planning-draft"
import { emptyView, type PhoneView } from "@/lib/session"

for (const action of [OpAnswer, OpDeliver]) {
  it(`keeps the planning obligation after a failed ${action} even when Watch saw planning first`, async () => {
    let view: PhoneView = { ...emptyView(), threadId: "current", detail: { id: "current", title: "Review", plan_on: true } }
    let refused = false
    const rpc = vi.fn(async (req: Omit<RemoteRequest, "v" | "id">): Promise<RemoteResponse> => {
      if (req.op === OpPlanningInput && !refused) {
        refused = true
        view = { ...view, detail: { ...view.detail!, plan_on: false } }
        return { v: 1, id: "stale", ok: false, code: "plan_changed" }
      }
      return { v: 1, id: "accepted", ok: true }
    })
    const link = { alive: () => true, webExecutionSupported: true, rpc } as unknown as RemoteLink
    const deps = { link: () => link, view: () => view, commit: vi.fn(), fail: vi.fn(), setError: vi.fn(), setPending: vi.fn() }
    const deliver = (text: string, extra?: ComposerExtra) => sendPhoneTurn(deps, OpDeliver, "current", text, extra)
    const submit = action === OpAnswer
      ? (text: string) => answerPhoneQuestion(deps, "current", { text, call_id: "ask", expected_turn_id: "turn" })
      : deliver
    const { rerender } = render(<Composer label="Message" sendLabel="Send" onSubmit={submit} />)
    const box = screen.getByLabelText("Message")
    fireEvent.change(box, { target: { value: "Compare both options." } })
    await act(async () => fireEvent.click(screen.getByRole("button", { name: "Send" })))
    expect(box).toHaveValue("Compare both options.")
    expect(rpc.mock.calls[0][0]).toMatchObject({ op: OpPlanningInput, planning_action: action })
    // After cancellation the same input now starts a turn, even for a former answer.
    rerender(<Composer label="Message" sendLabel="Send" onSubmit={deliver} />)
    fireEvent.change(box, { target: { value: "Compare all three options." } })
    await act(async () => { fireEvent.keyDown(box, { key: "Enter" }) })
    expect(rpc.mock.calls.map(([req]) => req.op)).toEqual([OpPlanningInput])
    expect(box).toHaveValue("Compare all three options.")
    expect(screen.getByRole("button", { name: "Send" })).toBeDisabled()

    view = { ...view, detail: { ...view.detail!, plan_on: true } }
    rerender(<Composer label="Message" sendLabel="Send" planning onSubmit={deliver} />)
    await act(async () => { fireEvent.click(screen.getByRole("button", { name: "Send" })) })
    expect(rpc).toHaveBeenCalledTimes(2)
    expect(rpc.mock.calls[1][0]).toMatchObject({ op: OpPlanningInput, planning_action: OpDeliver, text: "Compare all three options." })
    expect(box).toHaveValue("")

    view = { ...view, detail: { ...view.detail!, plan_on: false } }
    rerender(<Composer label="Message" sendLabel="Send" onSubmit={deliver} />)
    fireEvent.change(box, { target: { value: "A separate request." } })
    await act(async () => { fireEvent.keyDown(box, { key: "Enter" }) })
    expect(rpc.mock.calls[2][0]).toMatchObject({ op: OpDeliver, text: "A separate request." })
  })
}

it("retains an in-flight planning refusal when the composer was temporarily unmounted", async () => {
  const draft = createPhoneDraft()
  let refuse!: (reason: Error) => void
  const pending = new Promise<void>((_, reject) => { refuse = reject })
  const send = vi.fn(() => pending)
  const changed = vi.fn()
  const root = render(<Composer label="Message" sendLabel="Send" threadDraft={draft} planning
    quotes={["citation"]} onQuotesChange={changed} onSubmit={send} />)
  fireEvent.change(screen.getByLabelText("Message"), { target: { value: "Inspect" } })
  fireEvent.click(screen.getByRole("button", { name: "Send" }))
  expect(send).toHaveBeenCalledOnce()
  root.unmount()
  await act(async () => { refuse(new Error("interrupted")) })
  expect(changed).toHaveBeenLastCalledWith(["citation"])
  render(<Composer label="Message" sendLabel="Send" threadDraft={draft}
    quotes={["citation"]} onQuotesChange={changed} onSubmit={send} />)
  expect(screen.getByLabelText("Message")).toHaveValue("Inspect")
  expect(screen.getByRole("button", { name: "Send" })).toBeDisabled()
  fireEvent.click(screen.getByRole("button", { name: "Discard draft" }))
  expect(changed).toHaveBeenLastCalledWith([])
  expect(draft.snapshot()).toEqual({ attached: [], text: "", planningOnly: false })
})
