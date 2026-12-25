import { act, cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react"
import { afterEach, beforeEach, expect, it, vi } from "vitest"

import { resetSideChatMemory } from "@/lib/use-side-chat"

import { setLocale } from "@/lib/i18n"
import type { RemoteLink } from "@/lib/link"
import { OpSideChat, OpSideChatCancel, OpSideChatDelta, PROTOCOL_V, type RemoteResponse } from "@/lib/rpc"
import type { CompactBlock } from "@/lib/transcript"
import { ThreadScreen } from "./thread-screen"

beforeEach(() => {
  setLocale("en")
  resetSideChatMemory()
})

afterEach(() => {
  cleanup()
  resetSideChatMemory()
})

function fixture() {
  const jobs: { reply: (message: RemoteResponse) => void; requestId: string }[] = []
  const rpc = vi.fn<RemoteLink["rpc"]>((request, options) => {
    const base = { v: PROTOCOL_V, id: request.id ?? "", ok: true, thread_id: request.thread_id }
    if (request.op === "side_chat_history") return Promise.resolve({ ...base, op: request.op, side_chat_exchanges: [] })
    if (request.op !== OpSideChat) return Promise.resolve(base)
    return new Promise((resolve, reject) => {
      options?.signal?.addEventListener("abort", () => reject(new DOMException("Aborted", "AbortError")), { once: true })
      jobs.push({ requestId: base.id, reply: (message) => {
        if (message.op === OpSideChatDelta) options?.onSideChatDelta?.(message)
        else resolve(message)
      } })
    })
  })
  const link: RemoteLink = { path: "relay", alive: () => true, rpc, close: vi.fn(), announceDevice: vi.fn() }
  const handlers = { onBack: vi.fn(), onSend: vi.fn(), onStop: vi.fn(), onAnswer: vi.fn(), onAnswerStructured: vi.fn() }
  const blocks: CompactBlock[] = [{ id: "summary", kind: "answer", text: "The task evidence is ready." }]
  const detail = { id: "t1", title: "Original task", running: { thread_id: "t1", title: "Original task", turn_id: "run" } }
  const props = { detail, blocks, fileLink: link, sideChatOwnerKey: "pc-a", ...handlers }
  const advance = (index: number, op: string, text: string) => {
    const job = jobs[index]
    return act(async () => job.reply({ v: PROTOCOL_V, ok: true, op, id: job.requestId, thread_id: "t1", ...(
      op === OpSideChatDelta ? { side_chat_delta: text } : { side_chat_answer: text }
    ) }))
  }
  return { props, handlers, rpc, advance, jobs }
}

it("streams in the side panel and keeps the running task's draft and Stop", async () => {
  const { props, handlers, rpc, advance, jobs } = fixture()
  render(<ThreadScreen {...props} />)
  const mainBox = screen.getByRole("textbox", { name: "Message" })
  fireEvent.change(mainBox, { target: { value: "Main draft stays" } })
  const trigger = screen.getByRole("button", { name: "Task side chat" })
  fireEvent.click(trigger)
  const panel = screen.getByRole("dialog", { name: "Task side chat" })
  expect(screen.queryByRole("button", { name: "Stop" })).not.toBeInTheDocument()
  const question = within(panel).getByRole("textbox", { name: "Side question" })
  const ask = (text: string) => {
    fireEvent.change(question, { target: { value: text } })
    fireEvent.click(within(panel).getByRole("button", { name: "Send side question" }))
  }
  ask("Where is the **evidence**?")
  await advance(0, OpSideChatDelta, "**First streamed text**")
  expect(within(panel).getByRole("log")).toHaveTextContent("Where is the **evidence**?")
  expect(within(panel).getByRole("strong")).toHaveTextContent("First streamed text")
  const answer = "| Check |\n| --- |\n| Done |\n\n```text\nresult\n```"
  await advance(0, OpSideChat, answer)
  expect(within(panel).getByRole("cell", { name: "Done" })).toBeInTheDocument()
  expect(within(panel).getByRole("log").querySelector("pre")).toHaveTextContent("result")
  expect(within(panel).queryByTestId("side-chat-partial")).not.toBeInTheDocument()
  ask("Any other evidence?")
  expect(rpc).toHaveBeenCalledWith(expect.objectContaining({
    op: OpSideChat, thread_id: "t1", side_chat: { question: "Any other evidence?", history: [
      { question: "Where is the **evidence**?", answer },
    ] },
  }), expect.anything())
  await advance(1, OpSideChatDelta, "Draft side reply")
  fireEvent.click(within(panel).getByRole("button", { name: "Cancel side reply" }))
  await waitFor(() => expect(rpc).toHaveBeenLastCalledWith(expect.objectContaining({
    op: OpSideChatCancel, thread_id: "t1", call_id: jobs[1].requestId,
  }), expect.anything()))
  await advance(1, OpSideChat, "Late answer")
  expect(within(panel).getByRole("log")).not.toHaveTextContent("Draft side reply")
  expect(within(panel).getByRole("log")).not.toHaveTextContent("Late answer")
  expect(question).toHaveValue("Any other evidence?")
  act(() => { expect(window.__zwaiAndroidBack?.()).toBe(true) })
  expect(handlers.onBack).not.toHaveBeenCalled()
  expect(screen.queryByRole("dialog", { name: "Task side chat" })).not.toBeInTheDocument()
  expect(mainBox).toHaveValue("Main draft stays")
  expect(handlers.onSend).not.toHaveBeenCalled()
  expect(handlers.onStop).not.toHaveBeenCalled()
  await waitFor(() => expect(trigger).toHaveFocus())
  fireEvent.click(screen.getByRole("button", { name: "Stop" }))
  expect(handlers.onStop).toHaveBeenCalledOnce()
})

it("quotes the selected transcript into side chat without touching task input", async () => {
  const { props, rpc } = fixture()
  render(<ThreadScreen {...props} />)
  const main = screen.getByRole("textbox", { name: "Message" })
  fireEvent.change(main, { target: { value: "Keep working" } })
  const originalSelection = screen.getByText("The task evidence is ready.")
  const range = document.createRange()
  range.selectNodeContents(originalSelection)
  window.getSelection()?.removeAllRanges()
  window.getSelection()?.addRange(range)
  fireEvent(document, new Event("selectionchange"))
  const toolbar = screen.getByRole("toolbar", { name: "Selected text actions" })
  expect(within(toolbar).getByRole("button", { name: "Add to chat" })).toBeVisible()
  fireEvent.click(within(toolbar).getByRole("button", { name: "Quote in side chat" }))
  const panel = screen.getByRole("dialog", { name: "Task side chat" })
  expect(within(panel).getByTestId("side-chat-quote")).toHaveTextContent("The task evidence is ready.")
  const sideInput = within(panel).getByRole("textbox", { name: "Side question" })
  fireEvent.change(sideInput, { target: { value: "What supports this?" } })
  fireEvent.click(within(panel).getByRole("button", { name: "Send side question" }))
  expect(rpc).toHaveBeenCalledWith(expect.objectContaining({
    op: OpSideChat, thread_id: "t1", side_chat: expect.objectContaining({
      question: "What supports this?", quote: "The task evidence is ready.",
    }),
  }), expect.anything())
  fireEvent.click(within(panel).getByRole("button", { name: "Close side chat" }))
  expect(screen.queryByTestId("quote-draft")).not.toBeInTheDocument()
  expect(main).toHaveValue("Keep working")
})

it("can open while the task awaits input and rejects oversized UTF-8 side questions", () => {
  const { props, handlers, rpc } = fixture()
  render(<ThreadScreen {...props} detail={{ ...props.detail, running: { ...props.detail.running, ask_user: true } }} />)
  const answer = screen.getByRole("textbox", { name: "Your answer" })
  fireEvent.change(answer, { target: { value: "Unsubmitted main answer" } })
  fireEvent.click(screen.getByRole("button", { name: "Task side chat" }))
  const panel = screen.getByRole("dialog", { name: "Task side chat" })
  fireEvent.change(within(panel).getByRole("textbox", { name: "Side question" }), { target: { value: "问".repeat(2000) } })
  expect(within(panel).getByText("Shorten the side question before sending.")).toBeVisible()
  expect(within(panel).getByRole("button", { name: "Send side question" })).toBeDisabled()
  expect(rpc).not.toHaveBeenCalledWith(expect.objectContaining({ op: OpSideChat }), expect.anything())
  fireEvent.click(within(panel).getByRole("button", { name: "Close side chat" }))
  expect(answer).toHaveValue("Unsubmitted main answer")
  expect(handlers.onAnswer).not.toHaveBeenCalled()
  expect(handlers.onAnswerStructured).not.toHaveBeenCalled()
})

it("keeps the draft local until the replacement link's task data is ready", () => {
  const { props, rpc } = fixture()
  const view = render(<ThreadScreen {...props} sideChatTransportReady />)
  fireEvent.click(screen.getByRole("button", { name: "Task side chat" }))
  const panel = screen.getByRole("dialog", { name: "Task side chat" })
  const question = within(panel).getByRole("textbox", { name: "Side question" })
  fireEvent.change(question, { target: { value: "Retry when ready" } })
  const nextLink = { ...props.fileLink }
  view.rerender(<ThreadScreen {...props} fileLink={nextLink} sideChatTransportReady={false} />)
  expect(question).toHaveValue("Retry when ready")
  expect(within(panel).getByRole("button", { name: "Send side question" })).toBeDisabled()
  expect(rpc).not.toHaveBeenCalledWith(expect.objectContaining({ op: OpSideChat }), expect.anything())
  view.rerender(<ThreadScreen {...props} fileLink={nextLink} sideChatTransportReady />)
  expect(within(panel).getByRole("button", { name: "Send side question" })).toBeEnabled()
  expect(rpc).not.toHaveBeenCalledWith(expect.objectContaining({ op: OpSideChat }), expect.anything())
})

it("previews only completed file links and returns to the same side draft before leaving the task", async () => {
  const { props, handlers, advance } = fixture()
  render(<ThreadScreen {...props} />)
  fireEvent.click(screen.getByRole("button", { name: "Task side chat" }))
  const panel = screen.getByRole("dialog")
  const input = within(panel).getByRole("textbox", { name: "Side question" })
  fireEvent.change(input, { target: { value: "Where?" } })
  fireEvent.click(within(panel).getByRole("button", { name: "Send side question" }))
  await advance(0, OpSideChatDelta, "See `draft.txt`.")
  expect(within(panel).queryByRole("button", { name: "draft.txt" })).toBeNull()
  await advance(0, OpSideChat, "See `draft.txt`.")
  fireEvent.change(input, { target: { value: "Follow-up" } })
  const button = within(panel).getByRole("button", { name: "draft.txt" })
  fireEvent.click(button)
  expect(await screen.findByTestId("phone-file-browser")).toBeVisible()
  act(() => { expect(window.__zwaiAndroidBack?.()).toBe(true) })
  expect(screen.queryByTestId("phone-file-browser")).toBeNull()
  expect(button).toHaveFocus()
  expect(input).toHaveValue("Follow-up")
  act(() => { expect(window.__zwaiAndroidBack?.()).toBe(true) })
  expect(screen.queryByRole("dialog")).toBeNull()
  expect(handlers.onBack).not.toHaveBeenCalled()
})
