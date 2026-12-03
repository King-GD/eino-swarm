import { fireEvent, render, screen } from "@testing-library/react"
import { expect, it, vi } from "vitest"
import { setLocale } from "@/lib/i18n"
import type { CompactBlock } from "@/lib/transcript"
import { ThreadScreen } from "./thread-screen"

it("lets a replacement question use a previously submitted provider call ID", async () => {
  setLocale("en")
  const onAnswerStructured = vi.fn()
  const handlers = {
    onBack: vi.fn(), onSend: vi.fn(), onInsert: vi.fn(), onStop: vi.fn(), onAnswer: vi.fn(), onAnswerStructured,
  }
  const question = (turnId: string, waitSeq: number): CompactBlock => ({
    id: "question", kind: "question", text: "", pending: true, callId: "reused", turnId, waitSeq,
    questions: [{ id: "decision", prompt: "Which?", options: [{ id: "a", label: "A" }, { id: "b", label: "B" }] }],
  })
  const show = (turnId: string, waitSeq: number) => <ThreadScreen
    detail={{ id: "thread", title: "Task", running: { thread_id: "thread", title: "Task", turn_id: turnId } }}
    blocks={[question(turnId, waitSeq)]} {...handlers} />
  const view = render(show("original", 5))
  fireEvent.click(screen.getByRole("button", { name: "A" }))
  fireEvent.click(screen.getByTestId("ask-submit"))
  expect(await screen.findByRole("status")).toHaveTextContent("Submitted")
  view.rerender(show("next", 9))
  expect(screen.getByRole("button", { name: "B" })).toBeEnabled()
  fireEvent.click(screen.getByRole("button", { name: "B" }))
  fireEvent.click(screen.getByTestId("ask-submit"))
  expect(onAnswerStructured).toHaveBeenLastCalledWith("reused", { decision: { answers: ["B"] } }, "next")
})
