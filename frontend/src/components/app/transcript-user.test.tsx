import { $getRoot, $createParagraphNode, getNearestEditorFromDOMNode } from "lexical"
import { act, fireEvent, render, screen, waitFor } from "@testing-library/react"
import { afterEach, describe, expect, it, vi } from "vitest"

import { UserMessageEditor } from "./user-message-editor"
import { Transcript } from "./transcript"
import { useApp } from "@/store/app"
import type { TranscriptState } from "@/lib/transcript"
import { emptyTranscript } from "@/lib/transcript"
import { formatQuotedMessage } from "@/lib/quote"
import { readGraphTextSource } from "@/lib/graph/corrections"

describe("user message actions", () => {
  afterEach(() => {
    vi.unstubAllGlobals()
    Reflect.deleteProperty(document, "execCommand")
  })

  it("edits legacy text intact when a file list has no event association", () => {
    const text = formatQuotedMessage([{ text: "A", note: "q" }], "R") + "\n\nAttached files:\n- uploads/example.txt"
    const onResend = vi.fn()
    render(<UserMessageEditor block={{
      kind: "user", id: "m", turnId: "t", agentId: "manager", seq: 1, at: "", text,
    }} onResend={onResend} />)
    expect(draftText(screen.getByRole("textbox"))).toBe(text)
    fireEvent.click(screen.getByRole("button", { name: "Send" }))
    expect(onResend).toHaveBeenCalledWith(text, 1)
  })

  it("offers copy and edit under the bubble", () => {
    const at = "2026-09-09T12:20:00.000Z"
    render(
      <Transcript
        state={twoTurns(at)}
        loaded
        onSelectAgent={() => {}}
        onResendUser={() => {}}
      />,
    )
    const row = screen.getByText("alpha").closest("[data-testid=user-message]")
    expect(row).not.toBeNull()
    const actions = row!.parentElement
    expect(actions?.querySelector("[data-testid=user-message-time]")).toHaveAttribute(
      "datetime",
      at,
    )
    expect(screen.getAllByRole("button", { name: "Copy message" })).toHaveLength(2)
    expect(screen.getAllByRole("button", { name: "Edit message" })).toHaveLength(2)
  })

  it("copies the sent text", async () => {
    const writeText = vi.fn().mockResolvedValue(undefined)
    vi.stubGlobal("navigator", { ...navigator, clipboard: { writeText } })
    render(
      <Transcript state={twoTurns()} loaded onSelectAgent={() => {}} />,
    )
    fireEvent.click(screen.getAllByRole("button", { name: "Copy message" })[0])
    await waitFor(() => expect(writeText).toHaveBeenCalledWith("alpha"))
  })

  // WKWebView denies clipboard-write and the button used to swallow that.
  it("still copies when the clipboard API refuses", async () => {
    const writeText = vi.fn().mockRejectedValue(new Error("denied"))
    vi.stubGlobal("navigator", { ...navigator, clipboard: { writeText } })
    Object.defineProperty(document, "execCommand", {
      configurable: true,
      writable: true,
      value: vi.fn(() => {
        fireCopyEvent()
        return true
      }),
    })
    render(<Transcript state={twoTurns()} loaded onSelectAgent={() => {}} />)
    fireEvent.click(screen.getAllByRole("button", { name: "Copy message" })[0])
    await waitFor(() =>
      expect(screen.getAllByRole("button", { name: "Copy message" })[0]).toHaveAttribute(
        "title",
        "Copied",
      ),
    )
    expect(writeText).not.toHaveBeenCalled()
  })

  it("carries the mode at edit start when the current conversation leaves planning", () => {
    const saved = useApp.getState()
    const thread = { id: "a", title: "Edit", project_id: "", provider_id: "offline", reasoning_effort: "",
      archived: false, running: false, created_at: "", last_active_at: "", plan_mode: true }
    const onResendUser = vi.fn()
    try {
      useApp.setState({ activeId: "a", threads: [thread], rejectedEdit: undefined })
      render(<Transcript state={twoTurns()} loaded onSelectAgent={() => {}} onResendUser={onResendUser} />)
      fireEvent.click(screen.getAllByRole("button", { name: "Edit message" })[0])
      const editor = screen.getByTestId("user-message-editor")
      setDraftText(editor.querySelector<HTMLElement>('[role="textbox"]')!, "Changed")
      act(() => useApp.setState({ threads: [{ ...thread, plan_mode: false }] }))
      fireEvent.click(screen.getByRole("button", { name: "Send" }))
      expect(onResendUser).toHaveBeenCalledExactlyOnceWith("Changed", 1, undefined, true)
    } finally {
      act(() => useApp.setState(saved))
    }
  })

  it("edits the bubble in place and resends from that sequence", () => {
    const onResendUser = vi.fn()
    render(
      <Transcript
        state={twoTurns()}
        loaded
        onSelectAgent={() => {}}
        onResendUser={onResendUser}
      />,
    )
    fireEvent.click(screen.getAllByRole("button", { name: "Edit message" })[1])
    const editor = screen.getByTestId("user-message-editor")
    const box = editor.querySelector<HTMLElement>('[role="textbox"]')
    expect(box).not.toBeNull()
    expect(draftText(box)).toBe("beta")
    expect(screen.queryByTestId("composer-input")).toBeNull()
    setDraftText(box!, "beta edited")
    fireEvent.click(screen.getByRole("button", { name: "Send" }))
    expect(onResendUser).toHaveBeenCalledTimes(1)
    expect(onResendUser).toHaveBeenCalledWith("beta edited", 2)
    expect(screen.queryByTestId("user-message-editor")).toBeNull()
    expect(screen.getByText("beta")).toBeInTheDocument()
  })

  it("does not offer edit on a pending replacement bubble", () => {
    render(
      <Transcript
        state={{
          ...emptyTranscript(),
          agentOrder: ["manager"],
          agents: {
            manager: {
              id: "manager",
              role: "manager",
              status: "running",
              activity: "",
              blocks: [
                {
                  id: "b1",
                  kind: "user",
                  agentId: "manager",
                  text: "alpha",
                  turnId: "tn_a",
                  seq: 1,
                  at: "",
                },
                {
                  id: "pending-edit",
                  kind: "user",
                  agentId: "manager",
                  text: "edited",
                  turnId: "pending-edit",
                  seq: 0,
                  at: "",
                },
              ],
            },
          },
        }}
        loaded
        onSelectAgent={() => {}}
        onResendUser={() => {}}
      />,
    )
    expect(screen.getAllByRole("button", { name: "Edit message" })).toHaveLength(1)
    expect(screen.getByText("edited")).toBeInTheDocument()
  })

  it("hides the editor when that message sits inside a resend cut", () => {
    const view = render(
      <Transcript
        state={twoTurns()}
        loaded
        onSelectAgent={() => {}}
        onResendUser={() => {}}
      />,
    )
    fireEvent.click(screen.getAllByRole("button", { name: "Edit message" })[1])
    expect(screen.getByTestId("user-message-editor")).toBeInTheDocument()
    const cut = twoTurns()
    view.rerender(
      <Transcript
        state={{ ...cut, rewindCut: { from: 2, through: 9, live: true } }}
        loaded
        onSelectAgent={() => {}}
        onResendUser={() => {}}
      />,
    )
    expect(screen.queryByTestId("user-message-editor")).toBeNull()
    expect(screen.getByText("beta")).toBeInTheDocument()
  })

  it("cancels an in-place edit without sending", () => {
    const onResendUser = vi.fn()
    render(
      <Transcript
        state={twoTurns()}
        loaded
        onSelectAgent={() => {}}
        onResendUser={onResendUser}
      />,
    )
    fireEvent.click(screen.getAllByRole("button", { name: "Edit message" })[0])
    fireEvent.click(screen.getByRole("button", { name: "Cancel" }))
    expect(onResendUser).not.toHaveBeenCalled()
    expect(screen.queryByTestId("user-message-editor")).toBeNull()
    expect(screen.getByText("alpha")).toBeInTheDocument()
  })

  it("leaves Escape to the IME while editing a user message", () => {
    render(
      <Transcript
        state={quotedTurn()}
        loaded
        onSelectAgent={() => {}}
        onResendUser={() => {}}
      />,
    )
    fireEvent.click(screen.getByRole("button", { name: "Edit message" }))
    const box = screen.getByTestId("user-message-editor").querySelector("[data-edit-draft]")!
    fireEvent.compositionStart(box)
    fireEvent.keyDown(box, { key: "Escape", isComposing: true, keyCode: 229 })
    expect(screen.getByTestId("user-message-editor")).toBeInTheDocument()
  })

  it("copies chips plus the request, not the wire tags", async () => {
    const writeText = vi.fn().mockResolvedValue(undefined)
    vi.stubGlobal("navigator", { ...navigator, clipboard: { writeText } })
    render(
      <Transcript
        state={quotedTurn()}
        loaded
        onSelectAgent={() => {}}
        onResendUser={() => {}}
      />,
    )
    fireEvent.click(screen.getByRole("button", { name: "Copy message" }))
    await waitFor(() =>
      expect(writeText).toHaveBeenCalledWith("alpha beta\n\ndo this"),
    )
    expect(writeText.mock.calls[0][0]).not.toMatch(/<\/?selected_text>|<\/?user_request>/)
  })

  it("shows selected text as a chip, not the wire tags", () => {
    render(
      <Transcript
        state={quotedTurn()}
        loaded
        onSelectAgent={() => {}}
        onResendUser={() => {}}
      />,
    )
    const row = screen.getByTestId("user-message")
    expect(row).toHaveTextContent("do this")
    expect(row).toHaveTextContent("alpha beta")
    expect(row).not.toHaveTextContent("<selected_text>")
    expect(row).not.toHaveTextContent("<user_request>")
  })

  it("does not treat opened annotation text as graph evidence", () => {
    const { activeId } = useApp.getState()
    const state = quotedTurn()
    state.agents.manager.blocks[0].text = formatQuotedMessage([{ text: "passage", note: "comment" }], "")
    useApp.setState({ activeId: "source-thread" })
    try {
      render(<Transcript state={state} loaded onSelectAgent={() => {}} />)
      const range = document.createRange()
      range.selectNodeContents(screen.getByText("comment"))
      expect(readGraphTextSource(range, range.toString())).toBeUndefined()
    } finally {
      act(() => useApp.setState({ activeId }))
    }
  })

  it("renders Markdown inside a quoted user request while keeping the annotation chip separate", () => {
    const body = "**check** [guide](https://example.com)\n\n| Item |\n| --- |\n| Value |"
    const state = quotedTurn()
    state.agents.manager.blocks[0].text = formatQuotedMessage(
      [{ text: "**literal**", note: "review this" }],
      body,
    )
    const { activeId } = useApp.getState()
    useApp.setState({ activeId: "source-thread" })
    try {
      render(<Transcript state={state} loaded onSelectAgent={() => {}} />)
      const message = screen.getByTestId("user-message")
      expect(message.querySelector('[data-testid="inline-quote-pill"]')).toHaveTextContent("**literal**")
      expect(screen.getByRole("strong")).toHaveTextContent("check")
      expect(screen.getByRole("link", { name: "guide" })).toHaveAttribute("href", "https://example.com")
      expect(screen.getByRole("table")).toBeVisible()
      expect(screen.getByRole("cell")).toHaveTextContent("Value")
      const range = document.createRange()
      range.selectNodeContents(screen.getByRole("strong"))
      expect(readGraphTextSource(range, range.toString())).toBeUndefined()
    } finally {
      act(() => useApp.setState({ activeId }))
    }
  })

  it("does not bind graph evidence for legacy quoted messages", () => {
    const state = quotedTurn()
    state.agents.manager.blocks[0].text = "Selected text:\n<user_request>\nalpha\n</user_request>\n\nalpha"
    const { activeId } = useApp.getState()
    useApp.setState({ activeId: "source-thread" })
    try {
      render(<Transcript state={state} loaded onSelectAgent={() => {}} />)
      const body = screen.getByTestId("user-message").querySelector(".md")
      expect(body).not.toBeNull()
      const range = document.createRange()
      range.selectNodeContents(body!)
      expect(readGraphTextSource(range, "alpha")).toBeUndefined()
    } finally {
      act(() => useApp.setState({ activeId }))
    }
  })

  it("edits the request without dumping the quote tags into the box", () => {
    const onResendUser = vi.fn()
    render(
      <Transcript
        state={quotedTurn()}
        loaded
        onSelectAgent={() => {}}
        onResendUser={onResendUser}
      />,
    )
    fireEvent.click(screen.getByRole("button", { name: "Edit message" }))
    const box = screen.getByTestId("user-message-editor")
    expect(box).toHaveTextContent("do this")
    expect(box).toHaveTextContent("alpha beta")
    expect(box).not.toHaveTextContent("<selected_text>")
    fireEvent.click(screen.getByRole("button", { name: "Send" }))
    expect(onResendUser).toHaveBeenCalledWith(
      formatQuotedMessage(["alpha beta"], "do this"),
      1,
    )
  })

  it("hides copy when the bubble has no text", () => {
    render(
      <Transcript
        state={imageOnlyTurn()}
        loaded
        onSelectAgent={() => {}}
        onResendUser={() => {}}
      />,
    )
    expect(screen.queryByRole("button", { name: "Copy message" })).toBeNull()
    expect(screen.getByRole("button", { name: "Edit message" })).toBeInTheDocument()
  })

  it("keeps the inline editor right-aligned within the user-bubble column and auto-grows with the draft", () => {
    render(
      <Transcript
        state={twoTurns()}
        loaded
        onSelectAgent={() => {}}
        onResendUser={() => {}}
      />,
    )
    const bubbleWrapper = screen.getByText("alpha").closest("[data-testid=user-message]")!.parentElement!
    expect(bubbleWrapper).toHaveClass("max-w-[85%]")
    expect(bubbleWrapper).not.toHaveClass("w-full")

    fireEvent.click(screen.getAllByRole("button", { name: "Edit message" })[0])
    const editor = screen.getByTestId("user-message-editor")
    expect(editor).toHaveClass("w-full")
    expect(editor.parentElement).toHaveClass("w-full", "max-w-[85%]", "items-end")

    const box = editor.querySelector<HTMLElement>('[role="textbox"]')!
    let measured = 148
    Object.defineProperty(box, "scrollHeight", { configurable: true, get: () => measured })

    setDraftText(box, "line 1\nline 2\nline 3\nline 4\nline 5")
    expect(box.style.height).toBe("148px")
    expect(box).toHaveClass("composer-scroll-fit")
    expect(box).not.toHaveClass("thin-scrollbar")

    measured = 480
    setDraftText(box, "very long draft\n".repeat(30))
    expect(box.style.height).toBe("320px")
    expect(box).toHaveClass("thin-scrollbar")
  })
})

function fireCopyEvent() {
  const ev = new Event("copy", { bubbles: true, cancelable: true })
  Object.defineProperty(ev, "clipboardData", {
    value: { setData: vi.fn() },
  })
  document.dispatchEvent(ev)
}

function imageOnlyTurn(): TranscriptState {
  const at = new Date().toISOString()
  return {
    ...emptyTranscript(),
    agentOrder: ["manager"],
    agents: {
      manager: {
        id: "manager",
        role: "manager",
        status: "done",
        activity: "",
        blocks: [
          {
            id: "b1",
            kind: "user",
            agentId: "manager",
            text: "",
            images: [{ id: "img_ab", name: "clip.png", mime: "image/png" }],
            turnId: "tn_a",
            seq: 1,
            at,
          },
        ],
      },
    },
  }
}

function twoTurns(at = new Date().toISOString()): TranscriptState {
  return {
    ...emptyTranscript(),
    agentOrder: ["manager"],
    agents: {
      manager: {
        id: "manager",
        role: "manager",
        status: "done",
        activity: "",
        blocks: [
          {
            id: "b1",
            kind: "user",
            agentId: "manager",
            text: "alpha",
            turnId: "tn_a",
            seq: 1,
            at,
          },
          {
            id: "b2",
            kind: "user",
            agentId: "manager",
            text: "beta",
            turnId: "tn_b",
            seq: 2,
            at,
          },
        ],
      },
    },
  }
}

function quotedTurn(): TranscriptState {
  const at = new Date().toISOString()
  return {
    ...emptyTranscript(),
    agentOrder: ["manager"],
    agents: {
      manager: {
        id: "manager",
        role: "manager",
        status: "done",
        activity: "",
        blocks: [
          {
            id: "b1",
            kind: "user",
            agentId: "manager",
            text: formatQuotedMessage(["alpha beta"], "do this"),
            turnId: "tn_a",
            seq: 1,
            at,
          },
        ],
      },
    },
  }
}

function setDraftText(element: Element, text: string) {
  const editor = getNearestEditorFromDOMNode(element)!
  act(() => editor.update(() => {
    const block = $createParagraphNode()
    $getRoot().clear().append(block)
    block.select().insertRawText(text)
  }, { discrete: true, tag: "skip-scroll-into-view" }))
}
function draftText(element: Element | null) {
  return getNearestEditorFromDOMNode(element!)!.getEditorState().read(() => $getRoot().getTextContent())
}
