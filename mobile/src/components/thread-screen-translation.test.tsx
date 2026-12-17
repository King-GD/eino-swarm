import { act, fireEvent, render, screen } from "@testing-library/react"
import { expect, it, vi } from "vitest"

import { setLocale } from "@/lib/i18n"
import type { RemoteLink } from "@/lib/link"
import { publishPairedCapabilities } from "@/lib/paired-capabilities"
import { ThreadScreen } from "./thread-screen"

it("translates the highlighted occurrence, drops the old meaning and quotes only the word", async () => {
  setLocale("zh")
  let finishFirst!: (response: unknown) => void
  const translation = "此处作动词，表示密封。\n其他含义包括海豹。\nPlease seal the jar. 请密封罐子。"
  const rpc = vi.fn().mockImplementationOnce(() => new Promise(resolve => { finishFirst = resolve }))
    .mockResolvedValue({ ok: true, translation })
  const link = { rpc, alive: () => true } as unknown as RemoteLink
  publishPairedCapabilities(link, { mode: "local", configurable: true, ready: true, scope: "fixture" })
  render(<ThreadScreen detail={{ id: "thread", title: "Reading" }} fileLink={link}
    blocks={[{ id: "first", kind: "answer", text: "A **seal** swims." },
      { id: "second", kind: "answer", text: "Please **seal** the envelope." }]}
    onBack={vi.fn()} onSend={vi.fn()} onStop={vi.fn()} onAnswer={vi.fn()} onAnswerStructured={vi.fn()} />)
  const occurrences = screen.getAllByText("seal")
  function highlight(index: number) {
    const range = document.createRange()
    range.selectNodeContents(occurrences[index])
    range.getBoundingClientRect = () => ({ bottom: 0 } as DOMRect)
    window.getSelection()?.removeAllRanges()
    window.getSelection()?.addRange(range)
    fireEvent(document, new Event("selectionchange"))
  }
  const translate = () => fireEvent.click(screen.getByRole("button", { name: "翻译" }))
  highlight(0)
  translate()
  const [first, options] = rpc.mock.calls[0]
  expect(first).toMatchObject({ op: "translate_selection", text: "seal" })
  expect(first.context).toEqual({ before: "A ", after: " swims." })

  highlight(1)
  expect(options.signal.aborted).toBe(true)
  expect(rpc).toHaveBeenLastCalledWith({ op: "cancel_translation", call_id: first.id }, expect.anything())
  translate()
  const [second] = rpc.mock.calls[2]
  expect(second).toMatchObject({ op: "translate_selection", text: "seal" })
  expect(second.context).toEqual({ before: "Please ", after: " the envelope." })
  await act(async () => finishFirst({ ok: true, translation: "stale" }))
  expect(screen.getByRole("region", { name: "译文" }).textContent).toBe(translation)
  highlight(0)
  expect(screen.queryByRole("region", { name: "译文" })).toBeNull()
  fireEvent.click(screen.getByRole("button", { name: "加入对话" }))
  expect(screen.getByTestId("quote-comment-sheet")).toHaveTextContent("seal")
  fireEvent.click(screen.getByRole("button", { name: "保存" }))
  fireEvent.click(screen.getByTestId("quote-chip"))
  expect(screen.getByTestId("quote-details")).toHaveTextContent("seal")
})
