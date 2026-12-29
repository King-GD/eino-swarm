import { draftText, setDraftText } from "@/test/lexical"
import { act, fireEvent, screen, waitFor } from "@testing-library/react"
import userEvent from "@testing-library/user-event"
import { beforeEach, describe, expect, it, vi } from "vitest"

import type { Attachment, Meta } from "@/lib/types"
import { useApp } from "@/store/app"
import { api } from "@/lib/api"
import { formatQuotedMessage } from "@/lib/quote"
import { composerElement, renderComposer } from "@/test/composer"

beforeEach(() => useApp.setState({ meta: { product_mode: "local", model_policy: { mode: "local", configurable: true, ready: true, scope: "local" } } as Meta }))

function savedFile(name: string): Attachment {
  return {
    id: "att_1",
    thread_id: "th_1",
    name,
    rel_path: `uploads/${name}`,
    size: 1,
    created_at: "2026-01-01T00:00:00Z",
  }
}

describe("Composer locked", () => {
  it("ignores the keyboard and the pointer when a foreign session is open", () => {
    renderComposer({ disabled: true })
    const input = screen.getByTestId("composer-input")
    expect(input).toHaveAttribute("contenteditable","false")
    expect(input).toHaveAttribute("aria-disabled","true")
    expect(screen.getByTestId("lex-hint").textContent).toBe("Read only. This does not send or resume.")
    expect(screen.getByTestId("lex-hint")).toBeVisible()
    expect(screen.getByTestId("composer-dock").className).toContain("pointer-events-none")
  })
})

it("allows tool settings during restoration while disabling file selection", async () => {
  renderComposer({ restoring: true })
  const user = userEvent.setup()
  const add = screen.getByTestId("composer-add")
  expect(add.closest('[aria-disabled="true"]')).toBeNull()
  await user.click(add)
  expect(screen.getByRole("button", { name: "Add files" })).toBeDisabled()
  expect(screen.getByTestId("composer-tools")).toBeEnabled()
})

describe("Composer model switcher", () => {
  it("stays a switcher when only one model is ready", () => {
    renderComposer()
    expect(screen.getByLabelText("Model")).toBeTruthy()
  })

  it("hides the switch while this install is in the default product mode", () => {
    act(() => { useApp.setState({ meta: { product_mode: "fofa" } as Meta }) })
    try {
      renderComposer()
      expect(screen.queryByLabelText("Model")).toBeNull()
    } finally {
      act(() => { useApp.setState({ meta: undefined }) })
    }
  })
})

describe("Composer thinking level", () => {
  // The trigger has to show the current level, or a user cannot tell whether a
  // conversation is thinking hard or on its default before they send.
  it("labels the empty default as Default and a set level by name", () => {
    renderComposer({ reasoning: "" })
    expect(screen.getByLabelText("Thinking level").textContent).toContain(
      "Default",
    )
  })

  it("labels a set level by name", () => {
    renderComposer({ reasoning: "high" })
    expect(screen.getByLabelText("Thinking level").textContent).toContain("High")
  })

  // An endpoint that reports no levels (older server) must not render a control
  // that would send an empty, meaningless choice.
  it("hides the control when the server offers no levels", () => {
    renderComposer({ reasoningLevels: [] })
    expect(screen.queryByLabelText("Thinking level")).toBeNull()
  })

  // The tools menu and this list both open over the composer. One has to
  // close before the other paints, or the two panels cover each other.
  it("closes the tools menu when thinking opens, and the reverse", async () => {
    vi.spyOn(api, "tools").mockResolvedValue({ catalog: [], enabled: [] })
    vi.spyOn(api, "mcpServers").mockResolvedValue([])
    vi.spyOn(api, "settings").mockResolvedValue({ tools: {
      disabled: [], enabled: [], proxy: { http: "", https: "", no_proxy: "" },
      web_search_max_results: 8, web_execution: "local", result_max_chars: 12000,
    } } as unknown as Awaited<ReturnType<typeof api.settings>>)
    const user = userEvent.setup()
    HTMLElement.prototype.hasPointerCapture ??= () => false
    HTMLElement.prototype.releasePointerCapture ??= () => undefined
    renderComposer()
    await user.click(screen.getByTestId("composer-add"))
    await user.click(await screen.findByTestId("composer-tools"))
    expect(await screen.findByTestId("composer-tools-menu")).toBeVisible()
    await user.click(screen.getByLabelText("Thinking level"))
    await waitFor(() => expect(screen.queryByTestId("composer-tools-menu")).toBeNull())
    expect(screen.getByRole("menuitemradio", { name: "High thinking" })).toBeVisible()
    await user.click(screen.getByTestId("composer-add"))
    await waitFor(() => expect(screen.queryByRole("menuitemradio", { name: "High thinking" })).toBeNull())
    expect(screen.getByTestId("composer-add-menu")).toBeVisible()
    vi.restoreAllMocks()
  })
})

describe("Composer follow-up queue", () => {
  it("shows queued messages above the box", () => {
    renderComposer({
      running: true,
      followups: [
        {
          id: "fu_1",
          thread_id: "th_1",
          seq: 1,
          text: "after this",
          created_at: "2026-09-16T00:00:00Z",
        },
      ],
    })
    expect(screen.getByTestId("followup-queue")).toHaveTextContent("1 Queued")
    expect(screen.getByTestId("lex-hint").textContent).toBe("Working… Enter queues, ⌘Enter steers")
    expect(screen.getByTestId("lex-hint")).toBeVisible()
  })

  it("names live compression above the box so a queued follow-up is not a freeze", () => {
    renderComposer({ running: true, compressing: true })
    expect(screen.getByTestId("compressing-banner")).toHaveTextContent(
      "Compressing conversation context…",
    )
  })
})

describe("Composer corner button while a turn is running", () => {
  // Stop on an empty box is the cancel. The moment Enter would queue or
  // steer, that same slot has to become Send — a button that still says
  // Stop will not get clicked by someone who wanted to submit.
  it("replaces Stop with Send once the draft can be queued", () => {
    const onSend = vi.fn()
    const onStop = vi.fn()
    renderComposer({ running: true, onSend, onStop })
    expect(screen.getByRole("button", { name: "Stop" })).toBeTruthy()
    expect(screen.queryByRole("button", { name: "Send" })).toBeNull()

    const input = screen.getByTestId("composer-input")
    setDraftText(input, "draft")
    expect(screen.queryByRole("button", { name: "Stop" })).toBeNull()
    fireEvent.click(screen.getByRole("button", { name: "Send" }))
    expect(onSend).toHaveBeenCalledWith("draft", undefined, { deliveryMode: "queue" })
    expect(onStop).not.toHaveBeenCalled()

    setDraftText(input, "")
    expect(screen.getByRole("button", { name: "Stop" })).toBeTruthy()
    expect(screen.queryByRole("button", { name: "Send" })).toBeNull()
  })

  // Spaces are not a message. The square has to stay Stop, or an accidental
  // click while the box looks empty would try to send nothing.
  it("keeps Stop when the running draft is only whitespace", () => {
    renderComposer({ running: true })
    setDraftText(screen.getByTestId("composer-input"), "   \n")
    expect(screen.getByRole("button", { name: "Stop" })).toBeTruthy()
    expect(screen.queryByRole("button", { name: "Send" })).toBeNull()
  })

  // A quote chip is a payload with an empty textarea. The swap is about
  // "Enter would submit", not about the box containing characters.
  it("replaces Stop with Send when a quote is the whole draft", () => {
    renderComposer({
      running: true,
      quotes: [{ id: "q1", text: "alpha" }],
    })
    expect(screen.queryByRole("button", { name: "Stop" })).toBeNull()
    expect(screen.getByRole("button", { name: "Send" })).toBeEnabled()
  })
})

describe("Composer quotes", () => {
  it("prefixes selected text onto the send and clears the chip", () => {
    const onSend = vi.fn()
    const onQuotesChange = vi.fn()
    renderComposer({
      onSend,
      prefillToken: 1,
      prefill: "do this",
      quotes: [{ id: "q1", text: "alpha" }],
      onQuotesChange,
    })
    const input = screen.getByTestId("composer-input")
    fireEvent.keyDown(input, { key: "Enter", keyCode: 13 })
    expect(onSend).toHaveBeenCalledWith(
      formatQuotedMessage(["alpha"], "do this"),
      undefined,
      {
        deliveryMode: "queue",
      },
    )
    expect(onQuotesChange).toHaveBeenCalledWith([])
  })

  it("sends quotes alone when the box is empty", () => {
    const onSend = vi.fn()
    renderComposer({
      onSend,
      quotes: [{ id: "q1", text: "alpha" }],
    })
    fireEvent.click(screen.getByRole("button", { name: "Send" }))
    expect(onSend).toHaveBeenCalledWith(formatQuotedMessage(["alpha"], ""), undefined, {
      deliveryMode: "queue",
    })
  })
})

describe("Composer chrome", () => {
  // A hairline turns the box into a docked toolbar. The fade is the join
  // that makes it sit on the transcript instead.
  it("sits on the transcript with a fade instead of a hairline", () => {
    renderComposer()
    const fade = screen.getByTestId("composer-fade")
    expect(fade).toBeInTheDocument()
    expect(fade.className).toMatch(/\bbottom-full\b/)
    expect(fade.className).not.toMatch(/-top-\d+/)
    expect(screen.getByTestId("composer-slab").className).toMatch(/\binset-0\b/)
    expect(screen.getByTestId("composer-dock")).toBeInTheDocument()
    expect(screen.getByTestId("composer").className).not.toMatch(/border-t/)
    expect(
      screen.getByTestId("composer").querySelector(".content-column"),
    ).not.toBeNull()
    expect(
      screen.getByTestId("composer").querySelector(".content-gutter"),
    ).not.toBeNull()
    expect(screen.getByTestId("composer-pins").className).toMatch(/\bempty:hidden\b/)
  })

  // Goal / plan / wait used to leak transcript between chips, so the fade
  // was stretched opaque over them — and over the last answer. They sit
  // in the dock; the slab is the plate behind that whole stack.
  it("keeps goal and wait pins on the same plate as the input", () => {
    renderComposer({ goal: "a standing objective" })
    const dock = screen.getByTestId("composer-dock")
    expect(dock).toContainElement(screen.getByTestId("composer-pins"))
    expect(dock).toContainElement(screen.getByTestId("goal-banner"))
    expect(dock).toContainElement(screen.getByTestId("composer-drop"))
    expect(screen.getByTestId("composer-slab").className).toMatch(/\binset-0\b/)
  })

  // Default Textarea is bg-background + rounded-md. That square fill
  // overflows the card's rounded-3xl and paints over the top corners.
  it("does not paint an opaque textarea over the rounded card border", () => {
    renderComposer()
    const input = screen.getByTestId("composer-input")
    expect(input.className).toMatch(/\bbg-transparent\b/)
    expect(input.className).not.toMatch(/\bbg-background\b/)
    expect(input.className).toContain("--ui-font-size")
    expect(input.className).not.toMatch(/\btext-sm\b/)
    expect(input.className).toMatch(/\boverflow-y-auto\b/)
    expect(input.className).toMatch(/\bcomposer-scroll-fit\b/)
    expect(input.className).not.toMatch(/\boverflow-y-hidden\b/)
    expect(input.closest("[data-composer-box]")).toBeTruthy()
  })
})

describe("Composer pasted images", () => {
  const png = new File([new Uint8Array([1, 2, 3, 4])], "clip.png", {
    type: "image/png",
  })

  function stubObjectURLs() {
    Object.defineProperty(URL, "createObjectURL", {
      configurable: true,
      writable: true,
      value: () => "blob:preview",
    })
    Object.defineProperty(URL, "revokeObjectURL", {
      configurable: true,
      writable: true,
      value: () => {},
    })
  }

  function pasteInto(el: HTMLElement, file: File) {
    fireEvent.paste(el, {
      clipboardData: {
        items: [{ kind: "file", type: file.type, getAsFile: () => file }],
        files: [file],
      },
    })
  }

  it("drops a paste and a file when a queued edit is pulled into the box", () => {
    stubObjectURLs()
    const view = renderComposer()
    const input = screen.getByTestId("composer-input")
    setDraftText(input, "half typed")
    pasteInto(input, png)
    fireEvent.change(screen.getByTestId("file-input"), {
      target: { files: [new File(["x"], "note.txt", { type: "text/plain" })] },
    })
    expect(screen.getByTestId("composer-images")).toBeInTheDocument()
    expect(screen.getByTestId("composer-attachments")).toBeInTheDocument()
    view.rerender(composerElement({ prefill: "pulled back", prefillToken: 1 }))
    expect(draftText(screen.getByTestId("composer-input"))).toBe("pulled back")
    expect(screen.queryByTestId("composer-images")).toBeNull()
    expect(screen.queryByTestId("composer-attachments")).toBeNull()
  })

  it("shows a thumbnail that can be dropped before send", async () => {
    stubObjectURLs()
    const onSend = vi.fn()
    renderComposer({ onSend })
    pasteInto(screen.getByTestId("composer-input"), png)
    expect(screen.getByTestId("composer-images")).toBeInTheDocument()
    expect(screen.getByAltText("clip.png")).toHaveAttribute("src", "blob:preview")
    fireEvent.click(screen.getByRole("button", { name: "Remove clip.png" }))
    expect(screen.queryByTestId("composer-images")).toBeNull()
    expect(onSend).not.toHaveBeenCalled()
  })

  it("sends the pixels as vision input, not a workspace upload", async () => {
    stubObjectURLs()
    const onSend = vi.fn()
    const onUpload = vi.fn(async (): Promise<Attachment[]> => [])
    renderComposer({ onSend, onUpload })
    pasteInto(screen.getByTestId("composer-input"), png)
    setDraftText(screen.getByTestId("composer-input"), "what is this")
    fireEvent.click(screen.getByRole("button", { name: "Send" }))
    await waitFor(() => expect(onSend).toHaveBeenCalledTimes(1))
    expect(onUpload).not.toHaveBeenCalled()
    const [text, images] = onSend.mock.calls[0]
    expect(text).toBe("what is this")
    expect(images).toHaveLength(1)
    expect(images[0].name).toBe("clip.png")
    expect(images[0].mime).toBe("image/png")
    expect(typeof images[0].data).toBe("string")
    expect(images[0].data.length).toBeGreaterThan(0)
  })

  it("sends an image with no caption", async () => {
    stubObjectURLs()
    const onSend = vi.fn()
    renderComposer({ onSend })
    pasteInto(screen.getByTestId("composer-input"), png)
    fireEvent.click(screen.getByRole("button", { name: "Send" }))
    await waitFor(() => expect(onSend).toHaveBeenCalledTimes(1))
    const [text, images] = onSend.mock.calls[0]
    expect(text).toBe("")
    expect(images).toHaveLength(1)
  })
})

describe("Composer file drop", () => {
  const png = new File([new Uint8Array([1, 2, 3, 4])], "shot.png", {
    type: "image/png",
  })
  const notes = new File([new Uint8Array([1, 2, 3])], "notes.txt", {
    type: "text/plain",
  })

  function stubObjectURLs() {
    Object.defineProperty(URL, "createObjectURL", {
      configurable: true,
      writable: true,
      value: () => "blob:preview",
    })
    Object.defineProperty(URL, "revokeObjectURL", {
      configurable: true,
      writable: true,
      value: () => {},
    })
  }

  function fileTransfer(files: File[]) {
    return {
      types: ["Files"],
      files,
      items: files.map((file) => ({
        kind: "file",
        type: file.type,
        getAsFile: () => file,
      })),
    }
  }

  function dropOn(files: File[]) {
    fireEvent.drop(screen.getByTestId("composer-drop"), {
      dataTransfer: fileTransfer(files),
    })
  }

  it("accepts file drags without changing the composer", () => {
    renderComposer()
    const zone = screen.getByTestId("composer-drop")
    const before = zone.innerHTML
    const dataTransfer = fileTransfer([notes])
    expect(fireEvent.dragEnter(zone, { dataTransfer })).toBe(false)
    expect(fireEvent.dragOver(zone, { dataTransfer })).toBe(false)
    expect(dataTransfer).toHaveProperty("dropEffect", "copy")
    expect(zone.innerHTML).toBe(before)
  })

  it("leaves dragged text to the browser", () => {
    renderComposer()
    expect(fireEvent.dragEnter(screen.getByTestId("composer-drop"), {
      dataTransfer: { types: ["text/plain"], files: [], items: [] },
    })).toBe(true)
  })

  it("drops an image as a vision thumb and a file as a workspace chip", async () => {
    stubObjectURLs()
    const onSend = vi.fn()
    const onUpload = vi.fn(async () => [savedFile("notes.txt")])
    renderComposer({ onSend, onUpload })
    dropOn([png, notes])
    expect(screen.getByAltText("shot.png")).toHaveAttribute("src", "blob:preview")
    const box = screen.getByTestId("composer-input").closest("[data-composer-box]")
    expect(box).toContainElement(screen.getByTestId("composer-attachments"))
    expect(box).toContainElement(screen.getByAltText("shot.png"))
    expect(screen.getByTestId("composer-attachments")).toHaveTextContent("notes.txt")
    fireEvent.click(screen.getByRole("button", { name: "Send" }))
    await waitFor(() => expect(onSend).toHaveBeenCalledTimes(1))
    expect(onUpload).toHaveBeenCalledTimes(1)
    expect(onUpload).toHaveBeenCalledWith([notes])
    const [text, images, opts] = onSend.mock.calls[0]
    expect(text).toBe("")
    expect(images).toHaveLength(1)
    expect(images[0].name).toBe("shot.png")
    expect(opts.files).toEqual(["uploads/notes.txt"])
  })

  it("sends a file with no caption", async () => {
    const onSend = vi.fn()
    const onUpload = vi.fn(async () => [savedFile("notes.txt")])
    renderComposer({ onSend, onUpload })
    dropOn([notes])
    fireEvent.click(screen.getByRole("button", { name: "Send" }))
    await waitFor(() => expect(onSend).toHaveBeenCalledTimes(1))
    const [text, images, opts] = onSend.mock.calls[0]
    expect(text).toBe("")
    expect(images).toBeUndefined()
    expect(opts.files).toEqual(["uploads/notes.txt"])
  })

  it("does not send when the upload returns nothing", async () => {
    const onSend = vi.fn()
    const onUpload = vi.fn(async (): Promise<Attachment[]> => [])
    renderComposer({ onSend, onUpload })
    dropOn([notes])
    fireEvent.click(screen.getByRole("button", { name: "Send" }))
    await waitFor(() => expect(onUpload).toHaveBeenCalledTimes(1))
    expect(onSend).not.toHaveBeenCalled()
  })

  it("keeps the chip and does not send when the upload fails", async () => {
    const onSend = vi.fn()
    const onUpload = vi.fn(async (): Promise<Attachment[]> => {
      throw new Error("disk full")
    })
    renderComposer({ onSend, onUpload })
    dropOn([notes])
    fireEvent.click(screen.getByRole("button", { name: "Send" }))
    await waitFor(() => expect(onUpload).toHaveBeenCalledTimes(1))
    expect(onSend).not.toHaveBeenCalled()
    expect(screen.getByTestId("composer-attachments")).toHaveTextContent("notes.txt")
  })

  it("lets a chip be dropped before send", () => {
    renderComposer()
    dropOn([notes])
    fireEvent.click(screen.getByRole("button", { name: "Remove notes.txt" }))
    expect(screen.queryByTestId("composer-attachments")).toBeNull()
  })

  it("ignores a drop while the composer is disabled", () => {
    stubObjectURLs()
    renderComposer({ disabled: true })
    dropOn([png, notes])
    expect(screen.queryByTestId("composer-images")).toBeNull()
    expect(screen.queryByTestId("composer-attachments")).toBeNull()
  })
})

describe("Composer context meter", () => {
  it("shows a ring-3 once a turn has billed tokens", () => {
    renderComposer({
      models: [
        {
          id: "default\tm",
          provider_id: "default",
          provider_label: "Offline",
          label: "m",
          model: "m",
          ready: true,
          default: true,
          context_window: 256000,
        },
      ],
      usage: {
        context_tokens: 71300,
        context_window: 256000,
        turn: {
          prompt_tokens: 12000,
          completion_tokens: 3100,
          cached_tokens: 4000,
          reasoning_tokens: 800,
          total_tokens: 15100,
          calls: 4,
        },
        thread: {
          prompt_tokens: 71300,
          completion_tokens: 3100,
          cached_tokens: 4000,
          reasoning_tokens: 800,
          total_tokens: 74400,
          calls: 4,
        },
      },
    })
    expect(screen.getByTestId("context-meter")).toBeTruthy()
    expect(screen.getByLabelText("28% context used")).toBeTruthy()
  })

  it("still paints an arc when the selected model never reported a window", () => {
    renderComposer({
      contextBudget: 80000,
      usage: {
        context_tokens: 54100,
        context_window: 0,
        turn: {
          prompt_tokens: 54100,
          completion_tokens: 100,
          cached_tokens: 0,
          reasoning_tokens: 0,
          total_tokens: 54200,
          calls: 1,
        },
        thread: {
          prompt_tokens: 54100,
          completion_tokens: 100,
          cached_tokens: 0,
          reasoning_tokens: 0,
          total_tokens: 54200,
          calls: 1,
        },
      },
    })
    expect(screen.getByLabelText("54.1K tokens used")).toBeTruthy()
    expect(
      Number(
        screen.getByTestId("context-meter").querySelector("[data-fill]")?.getAttribute("data-fill"),
      ),
    ).toBeGreaterThan(0)
  })
})

describe("Composer slash commands", () => {
  it("lists built-in commands when the box is just a slash", () => {
    renderComposer()
    setDraftText(screen.getByTestId("composer-input"), "/")
    expect(screen.getByTestId("slash-menu")).toBeTruthy()
    expect(screen.getByTestId("slash-command-goal")).toBeTruthy()
    expect(screen.getByTestId("slash-command-plan")).toBeTruthy()
    expect(screen.getByTestId("slash-command-compact")).toBeTruthy()
  })

  it("lists commands when the Slash key landed as a CJK punctuation comma", () => {
    renderComposer()
    const input = screen.getByTestId("composer-input")
    setDraftText(input, "、")
    expect(draftText(input)).toBe("/")
    expect(screen.getByTestId("slash-menu")).toBeTruthy()
    expect(screen.getByTestId("slash-command-goal")).toBeTruthy()
  })

  it("lists commands when a slash is typed after existing text", () => {
    renderComposer()
    setDraftText(screen.getByTestId("composer-input"), "hello /")
    expect(screen.getByTestId("slash-menu")).toBeTruthy()
    expect(screen.getByTestId("slash-command-goal")).toBeTruthy()
  })

  it("keeps the preceding text when Escape dismisses an inline slash", () => {
    renderComposer()
    const input = screen.getByTestId("composer-input")
    setDraftText(input, "hello /go")
    fireEvent.keyDown(input, { key: "Escape" })
    expect(draftText(input)).toBe("hello ")
    expect(screen.queryByTestId("slash-menu")).toBeNull()
  })

  it("puts the compact fill on the menu from the usage snapshot", () => {
    renderComposer({
      usage: {
        context_tokens: 25600,
        context_window: 256000,
        turn: {
          prompt_tokens: 25600,
          completion_tokens: 0,
          cached_tokens: 0,
          reasoning_tokens: 0,
          total_tokens: 25600,
          calls: 1,
        },
        thread: {
          prompt_tokens: 25600,
          completion_tokens: 0,
          cached_tokens: 0,
          reasoning_tokens: 0,
          total_tokens: 25600,
          calls: 1,
        },
      },
    })
    setDraftText(screen.getByTestId("composer-input"), "/")
    expect(screen.getByTestId("slash-command-compact").textContent).toMatch(/10%/)
  })

  it("filters as the name is typed", () => {
    renderComposer()
    setDraftText(screen.getByTestId("composer-input"), "/comp")
    expect(screen.getByTestId("slash-command-compact")).toBeTruthy()
    expect(screen.queryByTestId("slash-command-goal")).toBeNull()
  })

  it("runs compact from the menu without sending a message", () => {
    const onSend = vi.fn()
    const onCompact = vi.fn()
    renderComposer({ onSend, onCompact })
    const input = screen.getByTestId("composer-input")
    setDraftText(input, "/")
    fireEvent.click(screen.getByTestId("slash-command-compact"))
    expect(onCompact).toHaveBeenCalledTimes(1)
    expect(onSend).not.toHaveBeenCalled()
    expect(screen.queryByTestId("slash-menu")).toBeNull()
  })

  it("keeps goal command punctuation literal after picking from the menu", () => {
    const onSend = vi.fn()
    const onSetGoal = vi.fn()
    renderComposer({ onSend, onSetGoal })
    const input = screen.getByTestId("composer-input")
    setDraftText(input, "/")
    expect(input).not.toHaveAttribute("spellcheck")
    fireEvent.click(screen.getByTestId("slash-command-goal"))
    expect(screen.queryByTestId("slash-menu")).toBeNull()
    expect(draftText(input)).toBe("/goal ")
    expect(input).toHaveFocus()
    expect(input).toHaveAttribute("spellcheck", "false")
    expect(input).toHaveAttribute("data-goal-draft", "true")
    expect(screen.getByTestId("composer-command-hint").textContent).toMatch(
      /Standing objective/,
    )
    const goal = `--verify ${JSON.stringify("printf '%s' 'a—b'")} Check the output.`
    setDraftText(input, `/goal ${goal}`)
    expect(input).toHaveAttribute("spellcheck", "false")
    fireEvent.keyDown(input, { key: "Enter", keyCode: 13 })
    expect(onSetGoal).toHaveBeenCalledWith(goal)
    expect(input).not.toHaveAttribute("spellcheck")
    expect(onSend).not.toHaveBeenCalled()
  })

  it("keeps preceding text when goal is picked after it", () => {
    const onSend = vi.fn()
    const onSetGoal = vi.fn()
    renderComposer({ onSend, onSetGoal })
    const input = screen.getByTestId("composer-input")
    setDraftText(input, "hello /")
    fireEvent.click(screen.getByTestId("slash-command-goal"))
    expect(onSetGoal).not.toHaveBeenCalled()
    expect(onSend).not.toHaveBeenCalled()
    expect(draftText(input)).toBe("hello /goal ")
    expect(screen.queryByTestId("slash-menu")).toBeNull()
  })

  it("keeps the preceding text when compact is picked after it", () => {
    const onSend = vi.fn()
    const onCompact = vi.fn()
    renderComposer({ onSend, onCompact })
    const input = screen.getByTestId("composer-input")
    setDraftText(input, "hello /")
    fireEvent.click(screen.getByTestId("slash-command-compact"))
    expect(onCompact).toHaveBeenCalledTimes(1)
    expect(onSend).not.toHaveBeenCalled()
    expect(draftText(input)).toBe("hello")
  })

  it("submits /goal with an argument in one go", () => {
    const onSend = vi.fn()
    const onSetGoal = vi.fn()
    renderComposer({ onSend, onSetGoal })
    const input = screen.getByTestId("composer-input")
    setDraftText(input, "/goal keep going")
    fireEvent.keyDown(input, { key: "Enter", keyCode: 13 })
    expect(onSetGoal).toHaveBeenCalledWith("keep going")
    expect(onSend).not.toHaveBeenCalled()
  })

  it("submits /goal when the objective is glued on without a space", () => {
    const onSend = vi.fn()
    const onSetGoal = vi.fn()
    renderComposer({ onSend, onSetGoal })
    const input = screen.getByTestId("composer-input")
    setDraftText(input, "/goal持续推进")
    fireEvent.keyDown(input, { key: "Enter", keyCode: 13 })
    expect(onSetGoal).toHaveBeenCalledWith("持续推进")
    expect(onSend).not.toHaveBeenCalled()
  })

  it("submits /goal when the slash is the fullwidth IME solidus", () => {
    const onSend = vi.fn()
    const onSetGoal = vi.fn()
    renderComposer({ onSend, onSetGoal })
    const input = screen.getByTestId("composer-input")
    setDraftText(input, "／goal keep going")
    fireEvent.keyDown(input, { key: "Enter", keyCode: 13 })
    expect(onSetGoal).toHaveBeenCalledWith("keep going")
    expect(onSend).not.toHaveBeenCalled()
  })

  it("does not queue a /goal submit while a turn is running", () => {
    const onSend = vi.fn()
    const onSetGoal = vi.fn()
    renderComposer({ running: true, onSend, onSetGoal })
    const input = screen.getByTestId("composer-input")
    setDraftText(input, "/goal keep going")
    fireEvent.keyDown(input, { key: "Enter", keyCode: 13 })
    expect(onSetGoal).toHaveBeenCalledWith("keep going")
    expect(onSend).not.toHaveBeenCalled()
  })

  it("keeps Send next to Stop after picking goal during a live turn", () => {
    renderComposer({ running: true })
    const input = screen.getByTestId("composer-input")
    setDraftText(input, "/")
    fireEvent.click(screen.getByTestId("slash-command-goal"))
    expect(draftText(input)).toBe("/goal ")
    expect(screen.getByRole("button", { name: "Stop" })).toBeTruthy()
    expect(screen.getByRole("button", { name: "Send" })).toBeDisabled()
    setDraftText(input, "/goal keep going")
    expect(screen.getByRole("button", { name: "Send" })).not.toBeDisabled()
    // The argument is a submit. Stop has to leave, same as any other draft.
    expect(screen.queryByRole("button", { name: "Stop" })).toBeNull()
  })

  it("leaves a bare /goal prompt in the box instead of wiping it", () => {
    const onSetGoal = vi.fn()
    renderComposer({ onSetGoal })
    const input = screen.getByTestId("composer-input")
    setDraftText(input, "/goal ")
    fireEvent.keyDown(input, { key: "Enter", keyCode: 13 })
    expect(onSetGoal).not.toHaveBeenCalled()
    expect(draftText(input)).toBe("/goal ")
  })

  it("shows the standing objective and can clear it", () => {
    const onClearGoal = vi.fn()
    renderComposer({ goal: "keep going", onClearGoal })
    expect(screen.getByTestId("goal-banner").textContent).toContain("keep going")
    expect(screen.getByTestId("goal-banner").textContent).toContain("Pursuing")
    fireEvent.click(screen.getByRole("button", { name: "Clear goal" }))
    expect(onClearGoal).toHaveBeenCalled()
  })

  it("does not offer start while a pursuing goal is idle between turns", () => {
    renderComposer({ goal: "keep going", onResumeGoal: vi.fn() })
    expect(screen.getByTestId("goal-banner").textContent).toContain("Pursuing")
    expect(screen.queryByRole("button", { name: "Start goal" })).toBeNull()
  })

  it("starts a held standing objective from the banner", () => {
    const onResumeGoal = vi.fn()
    renderComposer({ goal: "keep going", goalIdle: true, onResumeGoal })
    fireEvent.click(screen.getByRole("button", { name: "Start goal" }))
    expect(onResumeGoal).toHaveBeenCalled()
  })

  it("starts a paused standing objective from the banner", () => {
    const onResumeGoal = vi.fn()
    renderComposer({ goal: "keep going", goalCapped: true, onResumeGoal })
    expect(screen.getByTestId("goal-reason")).toHaveTextContent("Auto-run pause reason: Automatic continuation reached its current limit.")
    expect(screen.getByTestId("goal-reason").textContent).not.toMatch(/not an error/)
    fireEvent.click(screen.getByRole("button", { name: "Start goal" }))
    expect(onResumeGoal).toHaveBeenCalled()
  })

  it("removes a completed standing objective from the composer", () => {
    const onResumeGoal = vi.fn()
    renderComposer({ goal: "keep going", goalComplete: true, onResumeGoal })
    expect(screen.queryByTestId("goal-banner")).toBeNull()
    expect(screen.queryByRole("button", { name: "Start goal" })).toBeNull()
    expect(screen.getByTestId("composer-input")).toHaveAttribute("contenteditable", "true")
    expect(onResumeGoal).not.toHaveBeenCalled()
  })

  it("writes /plan into the box after picking from the menu", () => {
    const onSend = vi.fn()
    const onSetPlan = vi.fn()
    renderComposer({ onSend, onSetPlan })
    const input = screen.getByTestId("composer-input")
    setDraftText(input, "/")
    fireEvent.click(screen.getByTestId("slash-command-plan"))
    expect(draftText(input)).toBe("/plan ")
    expect(screen.getByTestId("composer-command-hint").textContent).toMatch(
      /What should we plan/,
    )
    setDraftText(input, "/plan inspect then change")
    fireEvent.keyDown(input, { key: "Enter", keyCode: 13 })
    expect(onSetPlan).toHaveBeenCalledWith("inspect then change")
    expect(onSend).not.toHaveBeenCalled()
  })

  it("submits /plan with an argument in one go", () => {
    const onSend = vi.fn()
    const onSetPlan = vi.fn()
    renderComposer({ onSend, onSetPlan })
    const input = screen.getByTestId("composer-input")
    setDraftText(input, "/plan inspect then change")
    fireEvent.keyDown(input, { key: "Enter", keyCode: 13 })
    expect(onSetPlan).toHaveBeenCalledWith("inspect then change")
    expect(onSend).not.toHaveBeenCalled()
  })

  it("uses the ask placeholder while a question is waiting", () => {
    renderComposer({ awaitingAnswer: true })
    expect(screen.getByTestId("lex-hint").textContent).toBe("Type an answer, or pick a choice above")
    expect(screen.getByTestId("lex-hint")).toBeVisible()
  })

  it("shows a planning banner and can implement", () => {
    const onImplementPlan = vi.fn()
    renderComposer({
      planMode: true,
      planMarkdown: "# Plan\n\nDo the work.",
      onImplementPlan,
    })
    expect(screen.getByTestId("plan-banner").textContent).toContain("Planning")
    fireEvent.click(screen.getByTestId("plan-implement"))
    expect(onImplementPlan).toHaveBeenCalled()
  })
})

it("notifies on adding and removing the last quote but not on plain typing", async () => {
  const onQuotesChange = vi.fn()
  const view = renderComposer({ onQuotesChange })
  const input = screen.getByTestId("composer-input")
  setDraftText(input, "question")
  expect(onQuotesChange).not.toHaveBeenCalled()
  fireEvent(input, new CustomEvent("insert-quote", { detail: "A" }))
  await waitFor(() => expect(onQuotesChange).toHaveBeenCalledTimes(1))
  const quotes = onQuotesChange.mock.calls[0][0]
  expect(quotes).toEqual([{ id: expect.any(String), text: "A", note: "question" }])
  view.rerender(composerElement({ quotes, onQuotesChange }))
  fireEvent.click(input.querySelector("button")!)
  await waitFor(() => expect(onQuotesChange).toHaveBeenCalledTimes(2))
  expect(onQuotesChange).toHaveBeenLastCalledWith([])
  view.rerender(composerElement({ quotes: [], onQuotesChange }))
  expect(draftText(input)).toBe("question")
})
