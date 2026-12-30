import { draftText, setDraftText } from "@/test/lexical"
import { act, fireEvent, screen, waitFor } from "@testing-library/react"
import { beforeEach, describe, expect, it, vi } from "vitest"

import type { Meta } from "@/lib/types"
import { useApp } from "@/store/app"
import { IME_KEYCODE } from "@/lib/ime"
import { composerElement, renderComposer } from "@/test/composer"

beforeEach(() => useApp.setState({ meta: { product_mode: "local", model_policy: { mode: "local", configurable: true, ready: true, scope: "local" } } as Meta }))

function textClipboard(text: string): DataTransfer {
  return {
    getData: (type: string) => (type === "text/plain" ? text : ""),
    items: [],
    files: [],
  } as unknown as DataTransfer
}

function frame(): Promise<void> {
  return new Promise((resolve) => requestAnimationFrame(() => resolve()))
}

describe("Composer Enter vs IME", () => {
  it("sends on Enter once the draft is settled", () => {
    const onSend = vi.fn()
    renderComposer({ onSend })
    const input = screen.getByTestId("composer-input")
    setDraftText(input, "draft")
    fireEvent.keyDown(input, { key: "Enter", keyCode: 13 })
    expect(onSend).toHaveBeenCalledTimes(1)
    expect(onSend).toHaveBeenCalledWith("draft", undefined, { deliveryMode: "queue" })
  })

  it("does not send Shift+Enter", () => {
    const onSend = vi.fn()
    renderComposer({ onSend })
    const input = screen.getByTestId("composer-input")
    setDraftText(input, "draft")
    fireEvent.keyDown(input, { key: "Enter", shiftKey: true, keyCode: 13 })
    expect(onSend).not.toHaveBeenCalled()
  })

  it("does not send while the IME is composing", () => {
    const onSend = vi.fn()
    renderComposer({ onSend })
    const input = screen.getByTestId("composer-input")
    setDraftText(input, "draft")
    fireEvent.compositionStart(input)
    fireEvent.keyDown(input, { key: "Enter", isComposing: true, keyCode: IME_KEYCODE })
    expect(onSend).not.toHaveBeenCalled()
    expect(draftText(input)).toBe("draft")
  })

  // WebKit: compositionend, then the Enter that kept leftover Latin, with
  // isComposing already false. That Enter belongs to the IME.
  it("does not send on the Enter that confirmed the IME", () => {
    const onSend = vi.fn()
    renderComposer({ onSend })
    const input = screen.getByTestId("composer-input")
    setDraftText(input, "draft")
    fireEvent.compositionStart(input)
    fireEvent.compositionEnd(input)
    fireEvent.keyDown(input, { key: "Enter", isComposing: false, keyCode: 13 })
    expect(onSend).not.toHaveBeenCalled()
    expect(draftText(input)).toBe("draft")
  })

  for (const draft of ["/goal ", "hello /go"]) {
    it(`leaves Escape to the IME instead of clearing ${JSON.stringify(draft)}`, () => {
      renderComposer()
      const input = screen.getByTestId("composer-input")
      setDraftText(input, draft)
      fireEvent.compositionStart(input)
      fireEvent.keyDown(input, { key: "Escape", isComposing: true, keyCode: IME_KEYCODE })
      expect(draftText(input)).toBe(draft)
      // WebKit: the cancelling Esc can arrive just after compositionend.
      fireEvent.compositionEnd(input)
      fireEvent.keyDown(input, { key: "Escape", keyCode: 27 })
      expect(draftText(input)).toBe(draft)
    })
  }

  it("still clears a command draft on a settled Escape", () => {
    renderComposer()
    const input = screen.getByTestId("composer-input")
    setDraftText(input, "/goal ")
    fireEvent.keyDown(input, { key: "Escape", keyCode: 27 })
    expect(draftText(input)).not.toBe("/goal ")
  })

  it("sends on the next Enter after the IME has settled", async () => {
    const onSend = vi.fn()
    renderComposer({ onSend })
    const input = screen.getByTestId("composer-input")
    setDraftText(input, "draft")
    fireEvent.compositionStart(input)
    fireEvent.compositionEnd(input)
    fireEvent.keyDown(input, { key: "Enter", keyCode: 13 })
    expect(onSend).not.toHaveBeenCalled()
    await frame()
    fireEvent.keyDown(input, { key: "Enter", keyCode: 13 })
    expect(onSend).toHaveBeenCalledTimes(1)
    expect(onSend).toHaveBeenCalledWith("draft", undefined, { deliveryMode: "queue" })
  })

  it("queues steering for the current turn on ⌘Enter", () => {
    const onSend = vi.fn()
    renderComposer({ onSend, running: true, activeTurnId: "current-turn" })
    const input = screen.getByTestId("composer-input")
    setDraftText(input, "draft")
    fireEvent.keyDown(input, { key: "Enter", metaKey: true, keyCode: 13 })
    expect(onSend).toHaveBeenCalledWith("draft", undefined, { deliveryMode: "steer", expectedTurnId: "current-turn" })
  })

  // CJK IMEs write the committed string back into a controlled textarea
  // after we clear it. A leftover Enter would then queue the same draft
  // that just started the turn.
  it("does not queue when the IME restores a draft that was just sent", () => {
    const onSend = vi.fn()
    renderComposer({ onSend, running: true, activeTurnId: "current-turn" })
    const input = screen.getByTestId("composer-input")
    setDraftText(input, "draft")
    fireEvent.keyDown(input, { key: "Enter", metaKey: true, keyCode: 13 })
    expect(onSend).toHaveBeenCalledTimes(1)
    setDraftText(input, "draft")
    expect(draftText(input)).toBe("")
    fireEvent.keyDown(input, { key: "Enter", keyCode: 13 })
    expect(onSend).toHaveBeenCalledTimes(1)
  })

  it("does not overwrite a newly pulled draft with a late echo", () => {
    const onSend = vi.fn()
    const view = renderComposer({ onSend })
    const input = screen.getByTestId("composer-input")
    setDraftText(input, "old")
    fireEvent.keyDown(input, { key: "Enter", keyCode: 13 })
    view.rerender(composerElement({ onSend, prefill: "new", prefillToken: 1 }))
    expect(draftText(input)).toBe("new")
    setDraftText(input, "old")
    expect(draftText(input)).toBe("new")
    expect(onSend).toHaveBeenCalledTimes(1)
  })

  // The echo guard used to treat a deliberate paste of that draft as the
  // IME writing it back, so the empty box ate the paste until a keystroke
  // cleared the guard.
  it("keeps a paste of the draft that was just sent", async () => {
    const onSend = vi.fn()
    renderComposer({ onSend, running: true, activeTurnId: "current-turn" })
    const input = screen.getByTestId("composer-input")
    setDraftText(input, "draft")
    fireEvent.keyDown(input, { key: "Enter", metaKey: true, keyCode: 13 })
    expect(draftText(input)).toBe("")
    expect(fireEvent.paste(input, { clipboardData: textClipboard("draft") })).toBe(false)
    await waitFor(() => expect(draftText(input)).toBe("draft"))
    fireEvent.keyDown(input, { key: "Enter", keyCode: 13 })
    expect(onSend).toHaveBeenCalledTimes(2)
    expect(onSend).toHaveBeenLastCalledWith("draft", undefined, { deliveryMode: "queue" })
  })

  // Lexical owns the insertion and cancels the browser default. Check both
  // the microtask and the next task to catch duplicate fallback inserts.
  it.each(["", "before "])("handles a paste exactly once after %j", async prefix => {
    renderComposer()
    const input = screen.getByTestId("composer-input")
    setDraftText(input, prefix)
    expect(fireEvent.paste(input, { clipboardData: textClipboard("alpha") })).toBe(false)
    await Promise.resolve()
    expect(draftText(input)).toBe(prefix + "alpha")
    await act(async () => { await new Promise(resolve => setTimeout(resolve, 0)) })
    expect(draftText(input)).toBe(prefix + "alpha")
  })

  it("accepts a deliberate repeat of a single character", () => {
    const onSend = vi.fn()
    renderComposer({ onSend })
    const input = screen.getByTestId("composer-input")
    for (let i = 0; i < 2; i++) {
      fireEvent.keyDown(input, { key: "x" })
      setDraftText(input, "x")
      expect(draftText(input)).toBe("x")
      fireEvent.keyDown(input, { key: "Enter", keyCode: 13 })
    }
    expect(onSend).toHaveBeenCalledTimes(2)
  })

  it("sends a different draft after the previous one", () => {
    const onSend = vi.fn()
    renderComposer({ onSend, running: true, activeTurnId: "current-turn" })
    const input = screen.getByTestId("composer-input")
    setDraftText(input, "draft")
    fireEvent.keyDown(input, { key: "Enter", metaKey: true, keyCode: 13 })
    setDraftText(input, "next")
    fireEvent.keyDown(input, { key: "Enter", keyCode: 13 })
    expect(onSend).toHaveBeenNthCalledWith(1, "draft", undefined, { deliveryMode: "steer", expectedTurnId: "current-turn" })
    expect(onSend).toHaveBeenNthCalledWith(2, "next", undefined, { deliveryMode: "queue" })
  })
})
