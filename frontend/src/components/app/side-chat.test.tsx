import { act, cleanup, fireEvent, render, screen } from "@testing-library/react"
import userEvent from "@testing-library/user-event"
import { afterEach, beforeEach, expect, it, vi } from "vitest"

import { SideChat } from "./side-chat"
import { api } from "@/lib/api"
import { useApp } from "@/store/app"
import { useSideChat } from "@/store/app-side-chat"

beforeEach(() => {
  vi.spyOn(api, "sideChat").mockResolvedValue([])
})

afterEach(() => {
  cleanup()
  useSideChat.getState().reset()
  useApp.setState({ locale: "en", palette: "zwai", meta: undefined, models: [] })
  vi.restoreAllMocks()
})

it("cancels a side request without losing the question and permits retry after an error", async () => {
  useApp.setState({ locale: "en" })
  const chat = useSideChat.getState()
  chat.open("task", { question: "Which part was checked?", quote: "Selected context" })
  let finish!: (value: { answer: string }) => void
  const pending = new Promise<{ answer: string }>((resolve) => { finish = resolve })
  const ask = vi.spyOn(api, "askSideChat")
    .mockReturnValueOnce(pending)
    .mockRejectedValueOnce(new Error("Model unavailable"))
    .mockResolvedValueOnce({ answer: "The first part." })
  const onClose = vi.fn()
  render(<SideChat threadId="task" onClose={onClose} />)
  const question = screen.getByRole("textbox", { name: "Side chat question" })

  fireEvent.keyDown(question, { key: "Escape", isComposing: true })
  fireEvent.compositionStart(question)
  fireEvent.keyDown(question, { key: "Escape" })
  fireEvent.keyDown(question, { key: "Enter" })
  expect(ask).not.toHaveBeenCalled()
  fireEvent.compositionEnd(question)
  fireEvent.keyDown(question, { key: "Escape" })
  expect(onClose).not.toHaveBeenCalled()
  expect(question).toHaveValue("Which part was checked?")
  fireEvent.click(screen.getByRole("button", { name: "Send side question" }))
  fireEvent.click(screen.getByRole("button", { name: "Cancel side question" }))
  expect(ask.mock.calls[0][2].aborted).toBe(true)
  expect(question).toHaveValue("Which part was checked?")
  await act(async () => {
    ask.mock.calls[0][3]("Late partial answer")
    finish({ answer: "Cancelled answer" })
    await pending
  })
  expect(screen.queryByText("Cancelled answer")).toBeNull()
  expect(screen.queryByText("Late partial answer")).toBeNull()
  expect(question).toHaveFocus()

  fireEvent.click(screen.getByRole("button", { name: "Send side question" }))
  expect(await screen.findByRole("alert")).toHaveTextContent("Model unavailable")
  expect(question).toHaveValue("Which part was checked?")
  fireEvent.click(screen.getByRole("button", { name: "Send side question" }))
  expect(await screen.findByText("The first part.")).toBeInTheDocument()
  expect(question).toHaveValue("")
  expect(screen.queryByRole("alert")).toBeNull()
  expect(ask.mock.calls.map(([id, body]) => ({ id, body }))).toEqual(Array.from({ length: 3 }, () => ({
    id: "task", body: { question: "Which part was checked?", quote: "Selected context", history: [] },
  })))
})

it("renders streaming Markdown and keeps only the final Markdown source in history", async () => {
  useApp.setState({ locale: "en" })
  useSideChat.getState().open("task", { question: "What did you find?" })
  let stream!: ReadableStreamDefaultController<Uint8Array>
  const body = new ReadableStream<Uint8Array>({ start: (controller) => { stream = controller } })
  const fetch = vi.spyOn(globalThis, "fetch").mockResolvedValue(new Response(body, {
    headers: { "Content-Type": "text/event-stream" },
  }))
  const encoder = new TextEncoder()
  render(<SideChat threadId="task" onClose={vi.fn()} />)
  fireEvent.click(screen.getByRole("button", { name: "Send side question" }))
  expect(fetch.mock.calls[0][1]?.headers).toMatchObject({ Accept: "text/event-stream" })
  stream.enqueue(encoder.encode('event: delta\ndata: {"text":"**Found the first result"}\n\n'))
  expect(await screen.findByRole("strong")).toHaveTextContent("Found the first result")
  expect(screen.getByRole("button", { name: "Side chat model" })).toBeDisabled()
  expect(useSideChat.getState().session?.exchanges).toEqual([])

  const answer = "| Check |\n| --- |\n| Done |\n\n```text\nresult\n```"
  stream.enqueue(encoder.encode(`event: done\ndata: ${JSON.stringify({ answer })}\n\n`))
  stream.close()
  expect(await screen.findByRole("cell", { name: "Done" })).toBeInTheDocument()
  expect(screen.getByRole("log").querySelector("pre")).toHaveTextContent("result")
  expect(screen.queryByText("Found the first result")).toBeNull()
  expect(useSideChat.getState().session?.exchanges).toEqual([
    { question: "What did you find?", answer },
  ])
})

it("limits requests by UTF-8 size and retains only the four most recent pairs in model context", async () => {
  const ask = vi.spyOn(api, "askSideChat").mockResolvedValue({ answer: "Reply" })
  const chat = useSideChat.getState()
  chat.open("task", { quote: "🐈".repeat(2000) })
  chat.edit("界".repeat(1400))
  await chat.ask()
  expect(ask).not.toHaveBeenCalled()

  for (let i = 1; i <= 6; i++) {
    chat.edit(`Question ${i}`)
    await chat.ask()
  }
  const [, request] = ask.mock.calls[5]
  expect(request.quote).toBe("🐈".repeat(1023) + "…")
  expect(new TextEncoder().encode(request.quote).length).toBeLessThanOrEqual(4096)
  expect(request.history?.map(({ question }) => question)).toEqual(["Question 2", "Question 3", "Question 4", "Question 5"])
  expect(useSideChat.getState().session?.exchanges).toHaveLength(6)
})

it("dismisses the focused read-only hint before closing side chat on a second Escape", async () => {
  const user = userEvent.setup()
  const onClose = vi.fn()
  useApp.setState({ locale: "en" })
  useSideChat.getState().open("task", { question: "Draft" })
  render(<SideChat threadId="task" onClose={onClose} />)
  const input = screen.getByRole("textbox", { name: "Side chat question" })
  expect(input).toHaveFocus()
  await user.tab()
  const badge = screen.getByText("Read-only").closest('[data-slot="side-chat-readonly"]')
  expect(badge).toHaveFocus()
  expect(screen.getByText(/Side chat only reads this task/)).toBeVisible()
  await user.keyboard("{Escape}")
  expect(screen.queryByText(/Side chat only reads this task/)).toBeNull()
  expect(onClose).not.toHaveBeenCalled()
  expect(badge).toHaveFocus()
  expect(input).toHaveValue("Draft")
  await user.keyboard("{Escape}")
  expect(onClose).toHaveBeenCalledTimes(1)
})

it("shares the main composer shell, embeds quotes, honors palette/model policy, and closes the model menu before the panel on Escape", () => {
  const onClose = vi.fn()
  type AppMeta = ReturnType<typeof useApp.getState>["meta"]
  useApp.setState({
    locale: "zh",
    palette: "fofa",
    meta: { product_mode: "fofa" } as unknown as AppMeta,
    models: [{ id: "m1", provider_id: "p1", provider_label: "Provider", model: "demo", label: "Demo Model", ready: true }],
  })
  useSideChat.getState().open("task", { quote: "Selected finding" })
  const { container, rerender } = render(<SideChat threadId="task" onClose={onClose} />)

  const box = container.querySelector("[data-composer-box]")
  expect(box).toBeTruthy()
  expect(box?.contains(screen.getByTestId("side-chat-quote"))).toBe(true)
  expect(container.querySelector("form")?.className).not.toContain("border-t")
  expect(screen.getByText("仅只读").closest("[data-slot='side-chat-readonly']")).toHaveAttribute("tabindex", "0")
  expect(screen.queryByRole("button", { name: "侧聊模型" })).toBeNull()
  const send = screen.getByRole("button", { name: "发送侧聊问题" })
  expect(send).toHaveClass("wb-submit")
  expect(send.querySelector(".wb-submit-icon")).toBeTruthy()

  // Configurable models show the picker and Escape closes the open menu without closing side chat.
  act(() => {
    useApp.setState({
      palette: "zwai",
      meta: { product_mode: "zwai", model_policy: { mode: "local", configurable: true } } as unknown as AppMeta,
    })
  })
  rerender(<SideChat threadId="task" onClose={onClose} />)
  const picker = screen.getByRole("button", { name: "侧聊模型" })
  fireEvent.click(picker)
  expect(box).toHaveAttribute("data-menu-open", "model")
  fireEvent.keyDown(screen.getByRole("textbox", { name: "侧聊问题" }), { key: "Escape" })
  expect(onClose).not.toHaveBeenCalled()
  expect(box).not.toHaveAttribute("data-menu-open")
  fireEvent.keyDown(screen.getByRole("textbox", { name: "侧聊问题" }), { key: "Escape" })
  expect(onClose).toHaveBeenCalledTimes(1)
})
