import { act, cleanup, fireEvent, render, screen } from "@testing-library/react"
import { afterEach, expect, it, vi } from "vitest"
import { IterationLimitCard } from "./iteration-limit-card"
import { setLocale } from "@/lib/i18n"
import { ThreadLog } from "./thread-blocks"
import { ThreadScreen } from "./thread-screen"
import { applyEvent, type CompactBlock } from "@/lib/transcript"
import { continuePhoneTurn } from "@/lib/phone-turn"
import type { RemoteLink } from "@/lib/link"
import { applyPush, openView } from "@/lib/session"

afterEach(() => { cleanup(); setLocale("en") })
const block: CompactBlock = { id: "cap", kind: "notice", text: "", turnId: "turn", confirm: { limit: 7, extendBy: 30, pending: true } }

it("coalesces clicks until the PC confirms continuation", async () => {
  setLocale("en")
  let finish!: () => void
  const onContinue = vi.fn(() => new Promise<void>((resolve) => { finish = resolve }))
  render(<IterationLimitCard pause={block.confirm} onContinue={onContinue} />)
  expect(screen.getByTestId("iteration-limit")).toHaveTextContent("Settings → Swarm → Manager tool rounds")
  fireEvent.click(screen.getByRole("button", { name: "Continue for more tool rounds" }))
  fireEvent.click(screen.getByRole("button", { name: "Stop at the tool-round limit" }))
  expect(onContinue.mock.calls).toEqual([[true]])
  expect(screen.getByRole("button", { name: "Continue for more tool rounds" })).toBeDisabled()
  await act(async () => finish())
  expect(screen.getByRole("button", { name: "Continue for more tool rounds" })).toBeDisabled()
})

it("does not send a deferred answer check to the manager round setting", () => {
  setLocale("zh")
  render(<IterationLimitCard pause={{ limit: 80, extendBy: 2000, pending: true, reason: "classification_deferred" }} onContinue={vi.fn()} />)
  const card = screen.getByTestId("iteration-limit")
  expect(card).toHaveTextContent("答复核对已暂缓")
  expect(card).toHaveTextContent("主管工具回合上限仍是 2000")
  expect(card).not.toHaveTextContent("已到主管工具回合上限")
  expect(card).not.toHaveTextContent("主管工具回合即可修改")
})

it("retains a refused pause with a visible error and permits another decision", async () => {
  setLocale("en")
  const onContinue = vi.fn().mockRejectedValueOnce(new Error("PC refused")).mockResolvedValueOnce(undefined)
  render(<IterationLimitCard pause={block.confirm} onContinue={onContinue} />)
  await act(async () => fireEvent.click(screen.getByRole("button", { name: "Continue for more tool rounds" })))
  expect(screen.getByRole("alert")).toHaveTextContent("PC refused")
  await act(async () => fireEvent.click(screen.getByRole("button", { name: "Stop at the tool-round limit" })))
  expect(onContinue.mock.calls).toEqual([[true], [false]])
})

it("never offers old, stopped or restoring turns an active limit control", () => {
  setLocale("en")
  const onContinue = vi.fn()
  const { rerender } = render(<ThreadLog blocks={[block]} running onContinue={onContinue} activeTurnId="other" />)
  expect(screen.queryByRole("button", { name: "Continue for more tool rounds" })).toBeNull()
  rerender(<ThreadLog blocks={[block]} onContinue={onContinue} activeTurnId="turn" />)
  expect(screen.queryByRole("button", { name: "Continue for more tool rounds" })).toBeNull()
  rerender(<ThreadLog blocks={[block]} running onContinue={onContinue} activeTurnId="turn" continueDisabled />)
  expect(screen.getByRole("button", { name: "Continue for more tool rounds" })).toBeDisabled()
})

it("offers a snapshot-only pause even before its historical cap is loaded", async () => {
  setLocale("en")
  const onContinue = vi.fn().mockResolvedValue(undefined)
  render(<ThreadScreen detail={{ id: "thread", title: "Task", running: {
    thread_id: "thread", title: "Task", turn_id: "turn", awaiting_continue: true,
  } }} blocks={[]} onBack={vi.fn()} onSend={vi.fn()} onInsert={vi.fn()} onStop={vi.fn()}
    onAnswer={vi.fn()} onAnswerStructured={vi.fn()} onContinue={onContinue} />)
  expect(screen.getByTestId("iteration-limit")).toHaveTextContent("The manager is paused")
  expect(screen.getByTestId("iteration-limit")).not.toHaveTextContent("Manager tool rounds")
  await act(async () => fireEvent.click(screen.getByRole("button", { name: "Continue this turn" })))
  expect(onContinue).toHaveBeenCalledWith(true)
})

it("submits the live card's exact pause and ignores another card for the same turn", async () => {
  setLocale("en")
  const rpc = vi.fn().mockResolvedValue({ ok: true })
  const link = { alive: () => true, rpc } as unknown as RemoteLink
  const pause = (seq: number, pauseId: string) => ({
    seq, thread_id: "thread", turn_id: "turn", created_at: "2026-12-10T00:00:00Z", agent_id: "manager",
    kind: "max_iterations", text: JSON.stringify({ limit: seq, extend_by: 30, continue_pause_id: pauseId }),
  })
  const blocks = applyEvent(applyEvent([], pause(1, "old-pause")), pause(2, "current-pause"))
  render(<ThreadScreen detail={{ id: "thread", title: "Task", running: {
    thread_id: "thread", title: "Task", turn_id: "turn", awaiting_continue: true, continue_pause_id: "current-pause",
  } }} blocks={blocks} onBack={vi.fn()} onSend={vi.fn()} onStop={vi.fn()} onAnswer={vi.fn()} onAnswerStructured={vi.fn()}
    onContinue={(proceed, target) => continuePhoneTurn(link, "thread", proceed, target)} />)
  expect(screen.getAllByTestId("iteration-limit")).toHaveLength(2)
  const stop = screen.getByRole("button", { name: "Stop at the tool-round limit" })
  await act(async () => fireEvent.click(stop))
  expect(rpc.mock.calls).toEqual([[{
    op: "continue", thread_id: "thread", continue: false, expected_turn_id: "turn", continue_pause_id: "current-pause",
  }]])
})

it("uses the snapshot identity when the current pause event has not arrived", async () => {
  setLocale("en")
  const rpc = vi.fn().mockResolvedValue({ ok: true })
  const link = { alive: () => true, rpc } as unknown as RemoteLink
  render(<ThreadScreen detail={{ id: "thread", title: "Task", running: {
    thread_id: "thread", title: "Task", turn_id: "turn", awaiting_continue: true, continue_pause_id: "live-pause",
  } }} blocks={[block]} onBack={vi.fn()} onSend={vi.fn()} onStop={vi.fn()} onAnswer={vi.fn()} onAnswerStructured={vi.fn()}
    onContinue={(proceed, target) => continuePhoneTurn(link, "thread", proceed, target)} />)
  expect(screen.queryByRole("button", { name: "Continue for more tool rounds" })).toBeNull()
  await act(async () => fireEvent.click(screen.getByRole("button", { name: "Continue this turn" })))
  expect(rpc.mock.calls).toEqual([[{
    op: "continue", thread_id: "thread", continue: true, expected_turn_id: "turn", continue_pause_id: "live-pause",
  }]])
})

it("targets the worker wait when its live pause is delivered without a status snapshot", async () => {
  setLocale("en")
  const rpc = vi.fn().mockResolvedValue({ ok: true })
  const link = { alive: () => true, rpc } as unknown as RemoteLink
  const initial = applyPush(openView({ id: "thread", title: "Task" }), {
    v: 1, id: "watch", ok: true, op: "ready", thread_id: "thread", seq: 0,
    status: { running: true, turn_id: "turn" },
  })
  const view = applyPush(initial, {
    v: 1, id: "wait", ok: true, op: "event", thread_id: "thread", event: {
      seq: 1, thread_id: "thread", turn_id: "turn", agent_id: "manager", created_at: "2026-12-10T00:00:00Z",
      kind: "max_iterations", text: JSON.stringify({
        reason: "workers_uncollected", automatic_resume: false, wait_id: "worker-wait",
      }),
    },
  })
  render(<ThreadScreen detail={view.detail!} blocks={view.blocks} onBack={vi.fn()} onSend={vi.fn()}
    onStop={vi.fn()} onAnswer={vi.fn()} onAnswerStructured={vi.fn()}
    onContinue={(proceed, target) => continuePhoneTurn(link, "thread", proceed, target)} />)
  await act(async () => fireEvent.click(screen.getByRole("button", { name: "Continue this turn" })))
  expect(rpc.mock.calls).toEqual([[{
    op: "continue", thread_id: "thread", continue: true, expected_turn_id: "turn", continue_pause_id: "worker-wait",
  }]])
})
