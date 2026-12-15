import { act, fireEvent, render, screen } from "@testing-library/react"
import { expect, it, vi } from "vitest"

import { installAndroidBack } from "@/lib/android-back"
import { setLocale } from "@/lib/i18n"
import type { RemoteLink } from "@/lib/link"
import { formatQuotedMessage } from "@/lib/quote"
import type { RemoteResponse } from "@/lib/rpc"
import { HistoryInputEditor } from "./history-input-editor"
import { ThreadLog } from "./thread-blocks"

it("resends the original quotation once and closes only this editor on Back", async () => {
  setLocale("en")
  let reply: (response: RemoteResponse) => void = () => {}
  const rpc = vi.fn<RemoteLink["rpc"]>().mockResolvedValueOnce({
    v: 1, id: "read", ok: true,
    event: { kind: "user_message", seq: 7, thread_id: "thread", created_at: "", text: formatQuotedMessage(["Original evidence"], "Old request") },
  }).mockImplementationOnce(() => new Promise((resolve) => { reply = resolve }))
  const returnFromThread = vi.fn(() => true)
  const remove = installAndroidBack(returnFromThread)
  try {
    const close = vi.fn()
    const view = render(<HistoryInputEditor owner={{
      link: { rpc, path: "local", alive: () => true, close: vi.fn(), announceDevice: vi.fn() },
      threadId: "thread",
    }} seq={7} onClose={close} />)
    const input = await screen.findByRole("textbox", { name: "Edit message" })
    expect(input).toHaveValue("Old request")
    expect(screen.getByText("Selected text: Original evidence")).toBeVisible()
    expect(window.__zwaiAndroidBack?.()).toBe(true)
    expect(close).toHaveBeenCalledTimes(1)
    expect(returnFromThread).not.toHaveBeenCalled()
    close.mockClear()

    fireEvent.change(input, { target: { value: "New request" } })
    const form = screen.getByRole("form", { name: "Edit message" })
    fireEvent.submit(form)
    fireEvent.submit(form)
    expect(window.__zwaiAndroidBack?.()).toBe(true)
    expect(close).not.toHaveBeenCalled()
    expect(rpc).toHaveBeenCalledTimes(2)
    expect(rpc.mock.calls[1][0]).toMatchObject({
      op: "edit_input", thread_id: "thread", from_event_seq: 7,
      replacement: formatQuotedMessage(["Original evidence"], "New request"),
    })
    await act(async () => { reply({ v: 1, id: "edit", ok: true }) })
    expect(close).toHaveBeenCalledTimes(1)
    view.unmount()
    expect(window.__zwaiAndroidBack?.()).toBe(true)
    expect(returnFromThread).toHaveBeenCalledTimes(1)
  } finally {
    remove()
  }
})

it.each([true, false])("keeps planning on the editor across a mode change from %s", async (initial) => {
  setLocale("en")
  const rpc = vi.fn<RemoteLink["rpc"]>().mockResolvedValueOnce({
    v: 1, id: "read", ok: true,
    event: { kind: "user_message", seq: 7, thread_id: "thread", created_at: "", text: "Check the source" },
  }).mockResolvedValueOnce({ v: 1, id: "stale", ok: false, code: "plan_changed" })
  const link = { rpc, path: "local", alive: () => true, close: vi.fn(), announceDevice: vi.fn() } as RemoteLink
  const owner = { link, threadId: "thread" }
  const blocks = [{ kind: "user" as const, id: "u", sourceSeq: 7, text: "Check the source" }]
  const renderLog = (on: boolean) => <ThreadLog blocks={blocks} imageOwner={owner} planning={on} allowInputEdit />
  const ui = render(renderLog(initial))
  fireEvent.click(screen.getByRole("button", { name: "Edit message" }))
  const input = await screen.findByRole("textbox", { name: "Edit message" })
  expect(rpc.mock.calls[0][0]).toMatchObject({ op: "edit_input", from_event_seq: 7 })
  fireEvent.change(input, { target: { value: "Review another source" } })
  ui.rerender(renderLog(!initial))
  fireEvent.click(screen.getByRole("button", { name: "Resend" }))
  expect(await screen.findByRole("alert")).toHaveTextContent("Planning changed")
  expect(rpc.mock.calls[1][0]).toMatchObject({ op: "planning_input", planning_action: "edit_input",
    thread_id: "thread", from_event_seq: 7, replacement: "Review another source" })
  expect(input).toHaveValue("Review another source")
})
