import { publishPairedCapabilities, publishPairedSelectionTranslation } from "@/lib/paired-capabilities"
import { act, fireEvent, render, screen, waitFor } from "@testing-library/react"
import { beforeEach, expect, it, vi } from "vitest"
import { defaultSpeechSettings } from "../../../frontend/src/lib/speech-types"
import { setLocale } from "@/lib/i18n"
import type { RemoteLink } from "@/lib/link"
import { SelectionActions } from "./selection-actions"

const mocks = vi.hoisted(() => ({ play: vi.fn(), synthesize: vi.fn(), stop: vi.fn(), cancel: vi.fn(), speech: { outputReady: true, snapshot: { limits: { chunk_chars: 300 } } }, playback: { key: "", state: "idle" } }))
vi.mock("@/lib/phone-speech", () => ({ usePhoneSpeech: () => mocks.speech, cancelPhoneSpeech: mocks.cancel, synthesizePhoneSpeech: mocks.synthesize }))
vi.mock("../../../frontend/src/lib/speech-media", () => ({ speechPlayback: { subscribe: () => () => {}, getSnapshot: () => mocks.playback, play: mocks.play, stop: mocks.stop } }))
const props = () => ({ text: "Keep two hosts.", threadId: "t1", onAdd: vi.fn(), onDismiss: vi.fn(), onExpand: vi.fn() })
const link = (rpc = vi.fn().mockResolvedValue({ ok: true, translation: "保留两台主机。" })) => {
  const target = { alive: () => true, rpc } as unknown as RemoteLink
  publishPairedCapabilities(target, { mode: "local", configurable: true, ready: true, scope: "fixture" })
  return target
}
beforeEach(() => {
  vi.clearAllMocks()
  setLocale("zh")
  mocks.speech = { outputReady: true, snapshot: { limits: defaultSpeechSettings().limits } }
  mocks.playback = { key: "", state: "idle" }
  mocks.play.mockResolvedValue(undefined)
})

it("reads only the selected passage and stops owned playback on leaving", () => {
  const p = { ...props(), context: { before: "Start here. ", after: " Proceed." } }
  const view = render(<SelectionActions {...p} />)
  fireEvent.click(screen.getByRole("button", { name: "朗读" }))
  expect(mocks.cancel).toHaveBeenCalledOnce()
  expect(mocks.play).toHaveBeenCalledWith("phone-selection:t1", p.text, expect.objectContaining({ chunkChars: defaultSpeechSettings().limits.chunk_chars, synthesize: expect.any(Function) }))
  const signal = new AbortController().signal
  mocks.play.mock.calls[0][2].synthesize(p.text, signal, "en")
  expect(mocks.synthesize).toHaveBeenCalledWith(p.text, signal, undefined, "en")
  expect(p.onAdd).not.toHaveBeenCalled()
  mocks.playback = { key: "phone-selection:t1", state: "loading" }
  view.rerender(<SelectionActions {...p} />)
  fireEvent.click(screen.getByRole("button", { name: "停止朗读" }))
  expect(mocks.stop).toHaveBeenCalledOnce()
  view.unmount()
  expect(mocks.stop).toHaveBeenCalledTimes(2)
})

it("shows reading failures and hides reading for disabled speech or fenced code", async () => {
  const p = props()
  mocks.play.mockRejectedValue(new Error("failed"))
  const view = render(<SelectionActions {...p} />)
  fireEvent.click(screen.getByRole("button", { name: "朗读" }))
  expect(await screen.findByRole("alert")).toBeVisible()
  mocks.speech.outputReady = false
  view.rerender(<SelectionActions {...p} />)
  expect(screen.queryByRole("button", { name: "朗读" })).toBeNull()
  mocks.speech.outputReady = true
  view.rerender(<SelectionActions {...p} text={'```sh\nls\n```'} />)
  expect(screen.queryByRole("button", { name: "朗读" })).toBeNull()
})

it("keeps translations in the menu and suppresses duplicate requests while loading", async () => {
  let resolve!: (value: unknown) => void
  const rpc = vi.fn(() => new Promise((done) => { resolve = done }))
  const p = props()
  render(<SelectionActions {...p} link={link(rpc)} />)
  const button = screen.getByRole("button", { name: "翻译" })
  fireEvent.click(button)
  expect(button).toBeDisabled()
  fireEvent.click(button)
  expect(rpc).toHaveBeenCalledOnce()
  expect(rpc.mock.calls[0]).toEqual([
    { id: expect.any(String), op: "translate_selection", translation_stream: true, thread_id: p.threadId, text: p.text, translation_mode: "zh" }, expect.anything(),
  ])
  expect(screen.getByText("正在翻译…")).toBeVisible()
  await act(async () => resolve({ ok: true, translation: "保留两台主机。" }))
  expect(screen.getByRole("region", { name: "译文" })).toHaveTextContent("保留两台主机。")
  expect(p.onAdd).not.toHaveBeenCalled()
  expect(p.onExpand).toHaveBeenCalledOnce()
})

it.each(["link", "provider"])("releases a pending translation and clears old results on %s changes", async (change) => {
  let resolve!: (value: unknown) => void
  const rpc = vi.fn().mockImplementationOnce(() => new Promise((done) => { resolve = done }))
    .mockResolvedValue({ ok: true, translation: "fresh" })
  const original = link(rpc)
  const replacement = change === "link" ? link() : original
  const initial = { ...props(), link: original, providerID: "first" }
  const next = { ...initial, link: replacement, providerID: change === "provider" ? "second" : "first" }
  const view = render(<SelectionActions {...initial} />)
  const button = () => screen.getByRole("button", { name: "翻译" })
  fireEvent.click(button())
  view.rerender(<SelectionActions {...next} />)
  expect(rpc).toHaveBeenLastCalledWith({ op: "cancel_translation", call_id: rpc.mock.calls[0][0].id }, expect.anything())
  expect(button()).toBeEnabled()
  fireEvent.click(button())
  await act(async () => resolve({ ok: true, translation: "stale" }))
  expect(screen.queryByText("stale")).toBeNull()
  expect(screen.getByRole("region", { name: "译文" })).toHaveTextContent(change === "link" ? "保留两台主机。" : "fresh")
  view.rerender(<SelectionActions {...initial} />)
  expect(screen.queryByRole("region", { name: "译文" })).toBeNull()
})

it("cancels the exact translation request and ignores late results after closing", async () => {
  let resolve!: (value: unknown) => void
  const rpc = vi.fn((request: { op: string }) => request.op === "cancel_translation" ? Promise.resolve({ ok: true }) : new Promise((done) => { resolve = done }))
  const view = render(<SelectionActions {...props()} link={link(rpc)} />)
  fireEvent.click(screen.getByRole("button", { name: "翻译" }))
  const [{ id }, options] = rpc.mock.calls[0] as unknown as [{ id: string }, { signal: AbortSignal }]
  view.unmount()
  expect(options.signal.aborted).toBe(true)
  expect(rpc).toHaveBeenLastCalledWith({ op: "cancel_translation", call_id: id }, expect.anything())
  await act(async () => resolve({ ok: true, translation: "stale" }))
  expect(screen.queryByText("stale")).toBeNull()
})

it.each([
  [{ ok: false, code: "unknown_op" }, "请更新电脑端以使用选区翻译。"],
  [{ ok: false, code: "selection_translation_too_long" }, "选中文字过长，请缩短后重试。"],
  [{ ok: true, translation: " " }, "模型没有返回可用的译文"],
  [{ ok: false, code: "selection_translation_timeout", translation_failure: { reason: "idle", seconds: 9 } }, "连续 9 秒"],
  [{ ok: false, code: "selection_translation_unavailable", error: "private", translation_failure: { reason: "http", http_status: 429 } }, "限流（HTTP 429）"],
  [{ ok: false, code: "selection_translation_busy" }, "已有翻译正在进行"],
])("shows a recoverable translation error: %o", async (response, message) => {
  render(<SelectionActions {...props()} link={link(vi.fn().mockResolvedValue(response))} />)
  fireEvent.click(screen.getByRole("button", { name: "翻译" }))
  expect(await screen.findByRole("alert")).toHaveTextContent(message)
  expect(screen.getByRole("button", { name: "翻译" })).toBeEnabled()
})

it("cancels timed-out translation and permits explicit retry", async () => {
  const rpc = vi.fn().mockRejectedValue(new Error("rpc timeout"))
  render(<SelectionActions {...props()} link={link(rpc)} />)
  fireEvent.click(screen.getByRole("button", { name: "翻译" }))
  expect(await screen.findByRole("alert")).toHaveTextContent("配对电脑未及时回复")
  await waitFor(() => expect(rpc).toHaveBeenCalledTimes(2))
  expect(rpc.mock.calls[1][0].op).toBe("cancel_translation")
})

it("keeps the PC requirement and quote and close actions across locales", () => {
  const p = props()
  const remote = link()
  const view = render(<SelectionActions {...p} link={remote} />)
  expect(screen.getByRole("button", { name: "翻译" })).toBeVisible()
  fireEvent.click(screen.getByRole("button", { name: "加入对话" }))
  fireEvent.click(screen.getByRole("button", { name: "关闭选中文字操作" }))
  expect(p.onAdd).toHaveBeenCalledOnce()
  expect(p.onDismiss).toHaveBeenCalledOnce()
  view.rerender(<SelectionActions {...p} text="中文" link={remote} />)
  expect(screen.queryByRole("button", { name: "翻译" })).toBeNull()
  view.rerender(<SelectionActions {...p} />)
  expect(screen.queryByRole("button", { name: "翻译" })).toBeNull()
  act(() => setLocale("en"))
  view.rerender(<SelectionActions {...p} link={remote} />)
  expect(screen.getByRole("button", { name: "Translate" })).toBeVisible()
  view.rerender(<SelectionActions {...p} />)
  expect(screen.queryByRole("button", { name: "Translate" })).toBeNull()
})

it.each([["取件", "en"], ["pick up", "bilingual"]])("requests the phone's English UI mode for %s", async (text, mode) => {
  setLocale("en")
  const rpc = vi.fn().mockResolvedValue({ ok: true, translation: "A reading\n释义", translation_mode: mode })
  const p = { ...props(), text, context: { before: "前文 ", after: " next." } }
  render(<SelectionActions {...p} link={link(rpc)} />)
  fireEvent.click(screen.getByRole("button", { name: "Translate" }))
  expect(rpc).toHaveBeenCalledWith({
    id: expect.any(String), op: "translate_selection", translation_stream: true, thread_id: p.threadId, text, context: p.context, translation_mode: mode,
  }, expect.anything())
  await waitFor(() => expect(screen.getByRole("region", { name: "Translation" }).textContent).toBe("A reading\n释义"))
  expect(p.onAdd).not.toHaveBeenCalled()
})

it("asks for a PC update if an old host silently ignores the requested mode", async () => {
  setLocale("en")
  render(<SelectionActions {...props()} link={link()} />)
  fireEvent.click(screen.getByRole("button", { name: "Translate" }))
  expect(await screen.findByRole("alert")).toHaveTextContent("Update the PC app")
  expect(screen.queryByText("保留两台主机。")).toBeNull()
})

it("cancels on locale change even when both menus offer translation", async () => {
  setLocale("en")
  let finish!: (value: unknown) => void
  const rpc = vi.fn().mockImplementationOnce(() => new Promise(resolve => { finish = resolve })).mockResolvedValue({ ok: true })
  const p = { ...props(), link: link(rpc) }
  render(<SelectionActions {...p} />)
  fireEvent.click(screen.getByRole("button", { name: "Translate" }))
  act(() => setLocale("zh"))
  expect(rpc).toHaveBeenLastCalledWith({ op: "cancel_translation", call_id: rpc.mock.calls[0][0].id }, expect.anything())
  await act(async () => finish({ ok: true, translation: "stale", translation_mode: "bilingual" }))
  expect(screen.queryByRole("region", { name: "译文" })).toBeNull()
  expect(screen.getByRole("button", { name: "翻译" })).toBeEnabled()
})

it("dismisses and stops owned work when backgrounded", () => {
  const p = props()
  render(<SelectionActions {...p} />)
  Object.defineProperty(document, "hidden", { configurable: true, value: true })
  fireEvent(document, new Event("visibilitychange"))
  expect(p.onDismiss).toHaveBeenCalledOnce()
  Object.defineProperty(document, "hidden", { configurable: true, value: false })
})

it("removes and cancels selection translation when the paired PC switches it off", async () => {
  let resolve!: (value: unknown) => void
  const rpc = vi.fn((request: { op: string }) => request.op === "cancel_translation"
    ? Promise.resolve({ ok: true }) : new Promise(done => { resolve = done }))
  const target = link(rpc)
  render(<SelectionActions {...props()} link={target} />)
  fireEvent.click(screen.getByRole("button", { name: "翻译" }))
  act(() => publishPairedSelectionTranslation(target, false))
  expect(screen.queryByRole("button", { name: "翻译" })).toBeNull()
  expect(rpc).toHaveBeenLastCalledWith(expect.objectContaining({ op: "cancel_translation" }), expect.anything())
  await act(async () => resolve({ ok: true, translation: "stale" }))
  expect(screen.queryByRole("region", { name: "译文" })).toBeNull()
  act(() => publishPairedSelectionTranslation(target, true))
  expect(screen.getByRole("button", { name: "翻译" })).toBeVisible()
})

it("streams only this selection, replaces a correction and ignores a late delta", async () => {
  let finish!: (reply: unknown) => void
  const rpc = vi.fn().mockImplementation(() => new Promise(resolve => { finish = resolve }))
  render(<SelectionActions {...props()} link={link(rpc)} />)
  fireEvent.click(screen.getByRole("button", { name: "翻译" }))
  const [req, options] = rpc.mock.calls[0]
  const delta = { v: 1, id: req.id, op: "translation_delta", ok: true, thread_id: req.thread_id, translation_mode: "zh", translation_delta: { text: "暂译" } }
  const send = (patch = {}) => act(() => options.onTranslationDelta({ ...delta, ...patch }))
  send({ id: "other" })
  send({ thread_id: "other" })
  send({ translation_mode: "en" })
  const region = screen.getByRole("region", { name: "译文" })
  expect(region).not.toHaveTextContent("暂译")
  send()
  expect(region).toHaveTextContent("暂译")
  send({ translation_delta: { text: "保留", replace: true } })
  send({ translation_delta: { text: "两台主机。" } })
  expect(region.textContent).toBe("保留两台主机。")
  expect(region).toHaveAttribute("aria-busy", "true")
  const final = "保留两台主机。\n\nEnglish: Keep both hosts."
  await act(async () => finish({ ok: true, translation_mode: "zh", translation: final }))
  send()
  expect(region.textContent).toBe(final)
  expect(region).toHaveAttribute("aria-busy", "false")
})
