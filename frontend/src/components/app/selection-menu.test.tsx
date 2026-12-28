import { act, fireEvent, render, screen, waitFor } from "@testing-library/react"
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest"

import { ApiError, api } from "@/lib/api"
import { defaultSpeechSettings, type SpeechSnapshot } from "@/lib/speech-types"
import * as speechAPI from "@/lib/speech-api"
import { speechPlayback } from "@/lib/speech-media"
import { TERMINAL_SELECTION_EVENT, type TerminalSelection } from "@/lib/terminal"
import type { Meta, Thread } from "@/lib/types"
import { useApp } from "@/store/app"
import { ACTIVE_HIGHLIGHT_KEY, SelectionMenu, selectionSpeechKey } from "./selection-menu"

function selectAll(el: HTMLElement) {
  const range = document.createRange()
  range.selectNodeContents(el)
  const sel = window.getSelection()
  sel?.removeAllRanges()
  sel?.addRange(range)
}

function speechReady(): SpeechSnapshot {
  const defaults = defaultSpeechSettings()
  return {
    execution: "pc_local",
    input: { ...defaults.input, enabled: false, ready: false, model: "", label: "" },
    output: { ...defaults.output, enabled: true, ready: true, model: "tts", label: "TTS" },
    limits: defaults.limits,
  }
}

describe("SelectionMenu", () => {
  it("uses the highlight name styled for the retained selection", () => {
    expect(ACTIVE_HIGHLIGHT_KEY).toBe("zwai-quote-active")
  })

  beforeEach(() => {
    useApp.setState({ locale: "en", meta: { product_mode: "local", model_policy: { mode: "local", configurable: true, ready: true, scope: "local" } } as Meta })
  })
  afterEach(() => {
    act(() => {
      speechPlayback.stop()
      useApp.setState({ locale: "en", meta: undefined })
    })
    vi.restoreAllMocks()
  })

  function terminalSelection(source: HTMLElement, text: string | null, clear = vi.fn(), translationText?: string) {
    act(() => document.dispatchEvent(new CustomEvent<TerminalSelection>(TERMINAL_SELECTION_EVENT, {
      detail: {
        source, clear,
        selection: text === null ? null : {
          text, translationText, rect: { top: 200, bottom: 220, left: 100, width: 40, height: 20 },
        },
      },
    })))
    return clear
  }

  it("shares one menu between terminal and transcript selections and clears the correct source", () => {
    const onAdd = vi.fn()
    render(<><div data-quote-source="">transcript</div><div data-testid="terminal" /><SelectionMenu onAdd={onAdd} /></>)
    selectAll(screen.getByText("transcript"))
    fireEvent.mouseUp(document)
    const terminal = screen.getByTestId("terminal")
    const clear = terminalSelection(terminal, "terminal provenance\noutput")
    expect(screen.getAllByRole("menuitem", { name: "Add to chat" })).toHaveLength(1)
    // Another hidden terminal's cleanup cannot dismiss this terminal's menu.
    terminalSelection(document.createElement("div"), null)
    fireEvent.click(screen.getByRole("menuitem", { name: "Add to chat" }))
    fireEvent.keyDown(screen.getByTestId("selection-note-input"), { key: "Enter" })
    expect(onAdd).toHaveBeenCalledTimes(1)
    expect(onAdd).toHaveBeenCalledWith("terminal provenance\noutput", "")
    expect(clear).toHaveBeenCalledOnce()
    expect(screen.queryByRole("menuitem")).toBeNull()

    terminalSelection(terminal, "old terminal selection")
    selectAll(screen.getByText("transcript"))
    fireEvent.mouseDown(screen.getByText("transcript"))
    fireEvent.mouseUp(screen.getByText("transcript"))
    fireEvent.click(screen.getByRole("menuitem", { name: "Add to chat" }))
    fireEvent.keyDown(screen.getByTestId("selection-note-input"), { key: "Enter" })
    expect(onAdd).toHaveBeenLastCalledWith("transcript", "")
  })

  it.each([
    ["zh", "翻译", "加入对话", "zh"],
    ["en", "Translate", "Add to chat", "bilingual"],
  ] as const)("leaves terminal provenance out of %s translation but retains it for Add to chat", async (locale, action, add, mode) => {
    useApp.setState({ locale })
    const translate = vi.spyOn(api, "translateSelection").mockResolvedValue({ text: "状态" })
    const onAdd = vi.fn()
    render(<><div data-testid="terminal" /><SelectionMenu threadId="th" onAdd={onAdd} /></>)
    const quote = "status\nInitial directory: 目录"
    terminalSelection(screen.getByTestId("terminal"), quote, vi.fn(), "status")
    fireEvent.click(screen.getByRole("menuitem", { name: action }))
    expect(translate).toHaveBeenCalledWith("th", { text: "status", translation_mode: mode }, expect.any(AbortSignal), expect.any(Function))
    expect(await screen.findByText("状态")).toBeVisible()
    fireEvent.click(screen.getByRole("menuitem", { name: add }))
    fireEvent.click(screen.getByTestId("selection-note-confirm"))
    expect(onAdd).toHaveBeenCalledWith(quote, "")
  })

  it("keeps terminal snapshots on programmatic scroll but dismisses on user movement or escape", () => {
    render(<><div data-testid="terminal" /><SelectionMenu onAdd={vi.fn()} /></>)
    const terminal = screen.getByTestId("terminal")
    fireEvent.mouseDown(terminal)
    terminalSelection(terminal, "output")
    expect(screen.queryByRole("menuitem")).toBeNull()
    fireEvent.mouseUp(terminal)
    expect(screen.getByRole("menuitem", { name: "Add to chat" })).toBeVisible()
    fireEvent.scroll(terminal)
    expect(screen.getByRole("menuitem", { name: "Add to chat" })).toBeVisible()
    fireEvent.scroll(document)
    expect(screen.getByRole("menuitem", { name: "Add to chat" })).toBeVisible()
    fireEvent.keyUp(terminal, { key: "Escape" })
    expect(screen.queryByRole("menuitem", { name: "Add to chat" })).toBeNull()
    for (const dismiss of [
      () => fireEvent.wheel(document),
      () => fireEvent.touchMove(document),
      () => fireEvent.resize(window),
      () => fireEvent.mouseUp(document),
      () => terminalSelection(terminal, null),
    ]) {
      terminalSelection(terminal, "output")
      expect(screen.getByRole("menuitem", { name: "Add to chat" })).toBeVisible()
      dismiss()
      expect(screen.queryByRole("menuitem", { name: "Add to chat" })).toBeNull()
    }
  })
  it("offers Add to chat after a selection inside a quote source", () => {
    const onAdd = vi.fn()
    render(
      <>
        <div data-quote-source="">alpha beta</div>
        <SelectionMenu onAdd={onAdd} />
      </>,
    )
    selectAll(screen.getByText("alpha beta"))
    fireEvent.mouseUp(document)
    expect(screen.getByRole("menuitem", { name: "Add to chat" })).toBeInTheDocument()
    expect(screen.queryByRole("menuitem", { name: "Read aloud" })).toBeNull()
    expect(screen.queryByRole("menuitem", { name: "Translate" })).toBeNull()

    fireEvent.click(screen.getByRole("menuitem", { name: "Add to chat" }))
    fireEvent.keyDown(screen.getByTestId("selection-note-input"), { key: "Enter" })
    expect(onAdd).toHaveBeenCalledWith("alpha beta", "")
    expect(screen.queryByRole("menuitem", { name: "Add to chat" })).toBeNull()
  })

  it("passes the settled transcript selection only to side chat", () => {
    const onAdd = vi.fn()
    const onAsk = vi.fn()
    render(
      <>
        <div data-quote-source="">progress note</div>
        <div data-testid="terminal" />
        <SelectionMenu onAdd={onAdd} onAsk={onAsk} />
      </>,
    )
    terminalSelection(screen.getByTestId("terminal"), "terminal output")
    expect(screen.queryByRole("menuitem", { name: "Ask in side chat" })).toBeNull()
    const note = screen.getByText("progress note")
    fireEvent.mouseDown(note)
    selectAll(note)
    fireEvent.mouseUp(note)
    window.getSelection()?.removeAllRanges()
    fireEvent(document, new Event("selectionchange"))
    fireEvent.click(screen.getByRole("menuitem", { name: "Ask in side chat" }))
    expect(onAsk.mock.calls).toEqual([["progress note", undefined]])
    expect(onAdd).not.toHaveBeenCalled()
    expect(screen.queryByRole("menu")).toBeNull()
  })

  // Streaming tokens replace text nodes and auto-follow scrolls. Both used
  // to look like "the selection is gone" and flash Add to chat then hide it.
  it("keeps Add to chat when a stream collapses the native selection", () => {
    render(
      <>
        <div data-quote-source="">alpha beta</div>
        <SelectionMenu onAdd={vi.fn()} />
      </>,
    )
    selectAll(screen.getByText("alpha beta"))
    fireEvent.mouseUp(document)
    expect(screen.getByRole("menuitem", { name: "Add to chat" })).toBeInTheDocument()

    window.getSelection()?.removeAllRanges()
    fireEvent(document, new Event("selectionchange"))
    fireEvent.scroll(document)
    expect(screen.getByRole("menuitem", { name: "Add to chat" })).toBeInTheDocument()
  })

  it("dismisses Add to chat on a wheel or a click away", () => {
    render(
      <>
        <div data-quote-source="">alpha beta</div>
        <SelectionMenu onAdd={vi.fn()} />
      </>,
    )
    selectAll(screen.getByText("alpha beta"))
    fireEvent.mouseUp(document)
    fireEvent.wheel(document, { deltaY: 40 })
    expect(screen.queryByRole("menuitem", { name: "Add to chat" })).toBeNull()

    selectAll(screen.getByText("alpha beta"))
    fireEvent.mouseUp(document)
    window.getSelection()?.removeAllRanges()
    fireEvent.mouseUp(document)
    expect(screen.queryByRole("menuitem", { name: "Add to chat" })).toBeNull()
  })

  // Chromium reports the previous range at mouseup when the click lands in
  // the quote source's empty area, and collapses it afterwards. That looks
  // like a stream wiping the native selection, which must not keep the menu.
  it("hides Add to chat when a click leaves the range unchanged", () => {
    render(
      <>
        <div data-quote-source="">alpha beta</div>
        <button type="button">elsewhere</button>
        <SelectionMenu onAdd={vi.fn()} />
      </>,
    )
    const text = screen.getByText("alpha beta")
    fireEvent.mouseDown(text, { clientX: 0, clientY: 0 })
    selectAll(text)
    fireEvent.mouseUp(text, { clientX: 24, clientY: 0, detail: 1 })
    expect(screen.getByRole("menuitem", { name: "Add to chat" })).toBeInTheDocument()

    const away = screen.getByRole("button", { name: "elsewhere" })
    fireEvent.mouseDown(away, { clientX: 8, clientY: 40 })
    fireEvent.mouseUp(away, { clientX: 36, clientY: 48, detail: 1 })
    expect(screen.queryByRole("menuitem", { name: "Add to chat" })).toBeNull()
    fireEvent(document, new Event("selectionchange"))
    expect(screen.queryByRole("menuitem", { name: "Add to chat" })).toBeNull()
    window.getSelection()?.removeAllRanges()
    fireEvent(document, new Event("selectionchange"))
    expect(screen.queryByRole("menuitem", { name: "Add to chat" })).toBeNull()
  })

  it("keeps Add to chat when the gesture that created the selection then loses it to a stream", () => {
    render(
      <>
        <div data-quote-source="">alpha beta</div>
        <SelectionMenu onAdd={vi.fn()} />
      </>,
    )
    const text = screen.getByText("alpha beta")
    fireEvent.mouseDown(text, { clientX: 0, clientY: 0 })
    selectAll(text)
    fireEvent.mouseUp(text, { clientX: 24, clientY: 0, detail: 1 })
    window.getSelection()?.removeAllRanges()
    fireEvent(document, new Event("selectionchange"))
    expect(screen.getByRole("menuitem", { name: "Add to chat" })).toBeInTheDocument()
  })

  it("shows Add to chat after a double click selects a word", () => {
    render(
      <>
        <div data-quote-source="">alpha beta</div>
        <SelectionMenu onAdd={vi.fn()} />
      </>,
    )
    const text = screen.getByText("alpha beta")
    selectAll(text)
    fireEvent.mouseDown(text, { clientX: 4, clientY: 4, detail: 2 })
    fireEvent.mouseUp(text, { clientX: 4, clientY: 4, detail: 2 })
    expect(screen.getByRole("menuitem", { name: "Add to chat" })).toBeInTheDocument()
  })

  it("does not appear for a selection outside a quote source", () => {
    render(
      <>
        <p>composer draft</p>
        <SelectionMenu onAdd={vi.fn()} />
      </>,
    )
    selectAll(screen.getByText("composer draft"))
    fireEvent.mouseUp(document)
    expect(screen.queryByRole("menuitem", { name: "Add to chat" })).toBeNull()
  })

  it("reads the selection with the speech model and keeps the menu open", async () => {
    const play = vi.spyOn(speechPlayback, "play").mockResolvedValue(undefined)
    const synthesize = vi.spyOn(speechAPI, "synthesizeSpeech").mockResolvedValue(new Blob(["audio"], { type: "audio/mpeg" }))
    const onAdd = vi.fn()
    useApp.setState({ meta: { speech: speechReady() } as Meta })
    render(<><div data-quote-source="">alpha beta</div><SelectionMenu onAdd={onAdd} /></>)
    selectAll(screen.getByText("alpha beta"))
    fireEvent.mouseUp(document)
    fireEvent.click(screen.getByRole("menuitem", { name: "Read aloud" }))
    expect(onAdd).not.toHaveBeenCalled()
    expect(play).toHaveBeenCalledWith(selectionSpeechKey, "alpha beta", expect.objectContaining({ chunkChars: 1000 }))
    await play.mock.calls[0][2].synthesize("alpha beta", new AbortController().signal, "en")
    expect(synthesize).toHaveBeenCalledWith("alpha beta", expect.any(AbortSignal), speechReady().limits.output_bytes, undefined, "en")
    expect(screen.getByRole("menuitem", { name: "Add to chat" })).toBeVisible()
  })

  it("hides reading when spoken output is switched off or not ready", () => {
    const ready = speechReady()
    ready.output.enabled = false
    useApp.setState({ meta: { speech: ready } as Meta })
    const view = render(<><div data-quote-source="">alpha beta</div><SelectionMenu onAdd={vi.fn()} /></>)
    selectAll(screen.getByText("alpha beta"))
    fireEvent.mouseUp(document)
    expect(screen.queryByRole("menuitem", { name: "Read aloud" })).toBeNull()
    ready.output.enabled = true
    ready.output.ready = false
    useApp.setState({ meta: { speech: ready } as Meta })
    view.rerender(<><div data-quote-source="">alpha beta</div><SelectionMenu onAdd={vi.fn()} /></>)
    expect(screen.queryByRole("menuitem", { name: "Read aloud" })).toBeNull()
  })

  it("stops selection playback when the menu closes", () => {
    vi.spyOn(speechPlayback, "getSnapshot").mockReturnValue({ key: selectionSpeechKey, state: "playing" })
    const stop = vi.spyOn(speechPlayback, "stop").mockImplementation(() => {})
    useApp.setState({ meta: { speech: speechReady() } as Meta })
    render(<><div data-quote-source="">alpha beta</div><SelectionMenu onAdd={vi.fn()} /></>)
    selectAll(screen.getByText("alpha beta"))
    fireEvent.mouseUp(document)
    fireEvent.click(screen.getByRole("menuitem", { name: "Stop reading" }))
    expect(stop).toHaveBeenCalled()
    stop.mockClear()
    fireEvent.wheel(document)
    expect(stop).toHaveBeenCalled()
    expect(screen.queryByRole("menu")).toBeNull()
  })

  it("translates an English selection into Chinese and leaves the quote in place", async () => {
    useApp.setState({ locale: "zh" })
    const translate = vi.spyOn(api, "translateSelection").mockResolvedValue({ text: "不要重启。" })
    const onAdd = vi.fn()
    render(<><div data-quote-source="">Do not restart.</div><SelectionMenu threadId="th_1" onAdd={onAdd} /></>)
    selectAll(screen.getByText("Do not restart."))
    fireEvent.mouseUp(document)
    fireEvent.click(screen.getByRole("menuitem", { name: "翻译" }))
    expect(translate).toHaveBeenCalledWith("th_1", { text: "Do not restart.", translation_mode: "zh" }, expect.any(AbortSignal), expect.any(Function))
    expect(await screen.findByRole("status", { name: "译文" })).toHaveTextContent("不要重启。")
    expect(onAdd).not.toHaveBeenCalled()
    expect(screen.getByRole("menuitem", { name: "加入对话" })).toBeVisible()
  })

  it("cancels the previous sense when the same word is selected elsewhere", async () => {
    useApp.setState({ locale: "zh" })
    const onAdd = vi.fn()
    let finish!: (result: { text: string }) => void
    const translate = vi.spyOn(api, "translateSelection")
      .mockImplementationOnce(() => new Promise(resolve => { finish = resolve }))
      .mockResolvedValue({ text: "此处作动词，表示订票。\n例句\n请提前订票。" })
    render(<><div data-quote-source="">
      <p>Read the <b>book</b>.</p><p>Please <b>book</b> two seats.</p>
    </div><SelectionMenu threadId="th_1" onAdd={onAdd} /></>)
    const words = screen.getAllByText("book")
    const click = () => fireEvent.click(screen.getByRole("menuitem", { name: "翻译" }))
    selectAll(words[0])
    fireEvent.mouseUp(document)
    click()
    expect(translate).toHaveBeenCalledWith("th_1", { text: "book", translation_mode: "zh", context: { before: "Read the ", after: "." } }, expect.any(AbortSignal), expect.any(Function))
    act(() => translate.mock.calls[0][3]?.("书"))
    expect(screen.getByRole("status")).toHaveTextContent("书")
    expect(screen.getByRole("status")).toHaveAttribute("aria-busy", "true")
    fireEvent.mouseDown(words[1], { detail: 1 })
    selectAll(words[1])
    fireEvent.mouseUp(words[1], { detail: 1 })
    expect(translate.mock.calls[0][2].aborted).toBe(true)
    expect(screen.queryByRole("status")).toBeNull()
    window.getSelection()?.removeAllRanges()
    fireEvent(document, new Event("selectionchange"))
    click()
    expect(translate).toHaveBeenLastCalledWith("th_1", { text: "book", translation_mode: "zh", context: { before: "Please ", after: " two seats." } }, expect.any(AbortSignal), expect.any(Function))
    act(() => translate.mock.calls[0][3]?.("stale preview"))
    await act(async () => finish({ text: "stale" }))
    const result = screen.getByRole("status")
    expect(result.textContent).toContain("订票。\n例句")
    expect(result.textContent).not.toContain("stale")
    fireEvent.wheel(result)
    fireEvent.scroll(result)
    fireEvent.click(screen.getByRole("menuitem", { name: "加入对话" }))
    fireEvent.click(screen.getByTestId("selection-note-confirm"))
    expect(onAdd).toHaveBeenCalledWith("book", "")
  })

  it("keeps the original translation when streaming prose grows during a passive scroll", async () => {
    useApp.setState({ locale: "zh" })
    let finish!: (result: { text: string }) => void
    const translate = vi.spyOn(api, "translateSelection").mockImplementation(() => new Promise(resolve => { finish = resolve }))
    render(<><div data-quote-source=""><p>They <b>play</b> music</p></div><SelectionMenu threadId="th" onAdd={vi.fn()} /></>)
    const word = screen.getByText("play")
    selectAll(word)
    fireEvent.mouseUp(document)
    fireEvent.click(screen.getByRole("menuitem", { name: "翻译" }))
    word.parentElement!.append(" every night.")
    fireEvent.scroll(document)
    fireEvent(document, new Event("selectionchange"))
    expect(translate.mock.calls[0][2].aborted).toBe(false)
    await act(async () => finish({ text: "演奏" }))
    expect(screen.getByRole("status")).toHaveTextContent("演奏")
  })

  it("keeps Chinese UI translation English-only and reacts to a locale switch", () => {
    useApp.setState({ locale: "zh" })
    render(
      <>
        <div data-quote-source="">这是中文</div>
        <div data-quote-source="">check 这个</div>
        <div data-quote-source="">Do not restart.</div>
        <SelectionMenu threadId="th_1" onAdd={vi.fn()} />
      </>,
    )
    selectAll(screen.getByText("这是中文"))
    fireEvent.mouseUp(document)
    expect(screen.queryByRole("menuitem", { name: "翻译" })).toBeNull()
    selectAll(screen.getByText("check 这个"))
    fireEvent.mouseUp(document)
    expect(screen.queryByRole("menuitem", { name: "翻译" })).toBeNull()
    selectAll(screen.getByText("Do not restart."))
    fireEvent.mouseUp(document)
    expect(screen.getByRole("menuitem", { name: "翻译" })).toBeVisible()

    act(() => useApp.setState({ locale: "en" }))
    expect(screen.getByRole("menuitem", { name: "Translate" })).toBeVisible()
    expect(screen.queryByRole("menuitem", { name: "翻译" })).toBeNull()
  })

  it.each([
    ["请稍候。", "en"],
    ["先保存 PDF。", "en"],
    ["hold", "bilingual"],
    ["hold off", "bilingual"],
    ["We can hold off.", "bilingual"],
  ])("offers Translate in English and binds the context and mode for %s", async (text, mode) => {
    const translate = vi.spyOn(api, "translateSelection").mockResolvedValue({ text: "First line\n第二行" })
    const onAdd = vi.fn()
    render(<><div data-quote-source=""><p>前文 <strong>{text}</strong> next.</p></div>
      <SelectionMenu threadId="th" onAdd={onAdd} onAsk={vi.fn()} /></>)
    selectAll(screen.getByText(text))
    fireEvent.mouseUp(document)
    fireEvent.click(screen.getByRole("menuitem", { name: "Translate" }))
    expect(translate).toHaveBeenCalledWith("th", {
      text, translation_mode: mode, context: { before: "前文 ", after: " next." },
    }, expect.any(AbortSignal), expect.any(Function))
    await waitFor(() => expect(screen.getByRole("status", { name: "Translation" }).textContent).toBe("First line\n第二行"))
    expect(onAdd).not.toHaveBeenCalled()
    fireEvent.click(screen.getByRole("menuitem", { name: "Add to chat" }))
    expect(onAdd).not.toHaveBeenCalled()
    fireEvent.click(screen.getByTestId("selection-note-confirm"))
    expect(onAdd).toHaveBeenCalledWith(text, "")
  })

  it("drops a pending bilingual result on locale change and respects the feature switch", async () => {
    let finish!: (result: { text: string }) => void
    const translate = vi.spyOn(api, "translateSelection").mockImplementation(() => new Promise(resolve => { finish = resolve }))
    render(<><div data-quote-source="">drop off</div><SelectionMenu threadId="th" onAdd={vi.fn()} /></>)
    selectAll(screen.getByText("drop off"))
    fireEvent.mouseUp(document)
    const button = screen.getByRole("menuitem", { name: "Translate" })
    fireEvent.click(button)
    expect(button).toBeDisabled()
    fireEvent.click(button)
    expect(translate).toHaveBeenCalledOnce()
    act(() => useApp.setState({ locale: "zh" }))
    expect(translate.mock.calls[0][2].aborted).toBe(true)
    await act(async () => finish({ text: "stale" }))
    expect(screen.queryByRole("status")).toBeNull()
    expect(screen.getByRole("menuitem", { name: "翻译" })).toBeVisible()
    const meta = useApp.getState().meta!
    act(() => useApp.setState({ locale: "en", meta: { ...meta, model_policy: { ...meta.model_policy!, selection_translation: false } } }))
    expect(screen.queryByRole("menuitem", { name: "Translate" })).toBeNull()
    expect(translate).toHaveBeenCalledOnce()
  })

  it("shows a translation failure without the provider message and cancels when the menu closes", async () => {
    useApp.setState({ locale: "zh" })
    const translate = vi.spyOn(api, "translateSelection")
    translate.mockRejectedValueOnce(new ApiError("private-upstream-detail", 502, "selection_translation_unavailable"))
    render(<><div data-quote-source="">Do not restart.</div><SelectionMenu threadId="th_1" onAdd={vi.fn()} /></>)
    const text = screen.getByText("Do not restart.")
    selectAll(text)
    fireEvent.mouseUp(document)
    fireEvent.click(screen.getByRole("menuitem", { name: "翻译" }))
    expect(await screen.findByText("翻译服务未提供具体原因，请查看模型服务日志。")).toBeVisible()
    expect(screen.queryByText("private-upstream-detail")).toBeNull()

    translate.mockRejectedValueOnce(new ApiError("private", 504, "selection_translation_timeout", {
      translation_failure: { reason: "first_byte", seconds: 17 },
    }))
    fireEvent.click(screen.getByRole("menuitem", { name: "翻译" }))
    expect(await screen.findByText(/17 秒内未返回首字节/)).toBeVisible()
    translate.mockResolvedValueOnce({ text: " " })
    fireEvent.click(screen.getByRole("menuitem", { name: "翻译" }))
    expect(await screen.findByText(/没有返回可用的译文/)).toBeVisible()
    expect(screen.queryByText(/17 秒内/)).toBeNull()

    translate.mockRejectedValueOnce(new ApiError("too long", 400, "selection_translation_too_long"))
    fireEvent.click(screen.getByRole("menuitem", { name: "翻译" }))
    expect(await screen.findByText("选区过长，请缩短后再翻译。")).toBeVisible()

    let signal: AbortSignal | undefined
    translate.mockImplementation((_id, _text, next: AbortSignal) => {
      signal = next
      return new Promise(() => {})
    })
    fireEvent.click(screen.getByRole("menuitem", { name: "翻译" }))
    expect(await screen.findByText("正在翻译…")).toBeVisible()
    fireEvent.wheel(document)
    expect(signal?.aborted).toBe(true)
    expect(screen.queryByRole("menu")).toBeNull()
  })

  it("lets the user attach a per-quote prompt inline from the selection popover without losing drafts on scroll or outside click", () => {
    const onAdd = vi.fn()
    render(<><div data-quote-source="">important finding</div><SelectionMenu onAdd={onAdd} /></>)
    selectAll(screen.getByText("important finding"))
    fireEvent.mouseUp(document)

    fireEvent.click(screen.getByRole("menuitem", { name: "Add to chat" }))
    const input = screen.getByTestId("selection-note-input")
    expect(input).toHaveFocus()
    expect(screen.queryByRole("menuitem", { name: "Add to chat" })).toBeNull()

    fireEvent.change(input, { target: { value: "verify this claim" } })
    // Scrolling or clicking outside while a non-empty note is open must not drop it.
    fireEvent.wheel(document)
    fireEvent.mouseUp(document)
    expect(screen.getByTestId("selection-note-input")).toHaveValue("verify this claim")

    fireEvent.keyDown(input, { key: "Enter" })
    expect(onAdd).toHaveBeenCalledWith("important finding", "verify this claim")
    expect(screen.queryByTestId("selection-menu")).toBeNull()
  })

  it("supports multi-line comments in the pill via Shift+Enter without premature submit", () => {
    const onAdd = vi.fn()
    render(<><div data-quote-source="">multi line target</div><SelectionMenu onAdd={onAdd} /></>)
    selectAll(screen.getByText("multi line target"))
    fireEvent.mouseUp(document)

    fireEvent.click(screen.getByRole("menuitem", { name: "Add to chat" }))
    const input = screen.getByTestId("selection-note-input")
    fireEvent.keyDown(input, { key: "Enter", shiftKey: true })
    expect(onAdd).not.toHaveBeenCalled()
    fireEvent.change(input, { target: { value: "line one\nline two" } })
    expect(screen.getByTestId("selection-menu").className).toMatch(/\brounded-2xl\b/)
    fireEvent.keyDown(input, { key: "Enter" })
    expect(onAdd).toHaveBeenCalledWith("multi line target", "line one\nline two")
  })

  it.each(["Escape", "Process"])("keeps the draft after IME %s and a late Escape keyup", async key => {
    render(<><div data-quote-source="">passage</div><SelectionMenu onAdd={vi.fn()} /></>)
    selectAll(screen.getByText("passage"))
    fireEvent.mouseUp(document)
    fireEvent.click(screen.getByRole("menuitem", { name: "Add to chat" }))
    const input = screen.getByTestId("selection-note-input")
    fireEvent.change(input, { target: { value: "draft" } })
    fireEvent.compositionStart(input)
    fireEvent.keyDown(input, { key, code: "Escape", keyCode: 229 })
    fireEvent.compositionEnd(input)
    await new Promise(requestAnimationFrame)
    fireEvent.keyUp(document, { key: "Escape" })
    expect(screen.getByTestId("selection-note-input")).toHaveValue("draft")
    fireEvent.keyDown(input, { key: "Escape" })
    expect(screen.queryByTestId("selection-note-input")).toBeNull()
  })

  it("preserves a pending comment when switching providers in the same conversation", () => {
    const { threads } = useApp.getState()
    const switchTo = (provider_id: string) => act(() => {
      useApp.setState({ threads: [{ id: "thread", provider_id } as Thread] })
    })
    const onAdd = vi.fn()
    try {
      switchTo("first")
      render(<><div data-quote-source="">passage</div><SelectionMenu threadId="thread" onAdd={onAdd} /></>)
      selectAll(screen.getByText("passage"))
      fireEvent.mouseUp(document)
      fireEvent.click(screen.getByRole("menuitem", { name: "Add to chat" }))
      fireEvent.change(screen.getByTestId("selection-note-input"), { target: { value: "draft" } })
      switchTo("second")
      fireEvent.click(screen.getByTestId("selection-note-confirm"))
      expect(onAdd).toHaveBeenCalledExactlyOnceWith("passage", "draft")
    } finally {
      act(() => useApp.setState({ threads }))
    }
  })

  it("keeps an unfinished annotation through resize and commits it once", () => {
    const onAdd = vi.fn()
    render(<><div data-quote-source="">selected passage</div><SelectionMenu onAdd={onAdd} /></>)
    selectAll(screen.getByText("selected passage"))
    fireEvent.mouseUp(document)
    fireEvent.click(screen.getByRole("menuitem", { name: "Add to chat" }))
    const input = screen.getByTestId("selection-note-input")
    fireEvent.change(input, { target: { value: "unfinished note" } })
    fireEvent.resize(window)
    expect(input).toHaveFocus()
    expect(input).toHaveValue("unfinished note")
    fireEvent.keyDown(input, { key: "Enter" })
    expect(onAdd).toHaveBeenCalledExactlyOnceWith("selected passage", "unfinished note")
  })
})
