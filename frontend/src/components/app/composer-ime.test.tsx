import { act, fireEvent, screen, waitFor } from "@testing-library/react"
import { beforeEach, describe, expect, it, vi } from "vitest"

import type { Meta } from "@/lib/types"
import { useApp } from "@/store/app"
import { IME_KEYCODE } from "@/lib/ime"
import { renderComposer } from "@/test/composer"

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
    fireEvent.change(input, { target: { value: "draft" } })
    fireEvent.keyDown(input, { key: "Enter", keyCode: 13 })
    expect(onSend).toHaveBeenCalledTimes(1)
    expect(onSend).toHaveBeenCalledWith("draft", undefined, { deliveryMode: "queue" })
  })

  it("does not send Shift+Enter", () => {
    const onSend = vi.fn()
    renderComposer({ onSend })
    const input = screen.getByTestId("composer-input")
    fireEvent.change(input, { target: { value: "draft" } })
    fireEvent.keyDown(input, { key: "Enter", shiftKey: true, keyCode: 13 })
    expect(onSend).not.toHaveBeenCalled()
  })

  it("does not send while the IME is composing", () => {
    const onSend = vi.fn()
    renderComposer({ onSend })
    const input = screen.getByTestId("composer-input")
    fireEvent.change(input, { target: { value: "draft" } })
    fireEvent.compositionStart(input)
    fireEvent.keyDown(input, { key: "Enter", isComposing: true, keyCode: IME_KEYCODE })
    expect(onSend).not.toHaveBeenCalled()
    expect(input).toHaveValue("draft")
  })

  // WebKit: compositionend, then the Enter that kept leftover Latin, with
  // isComposing already false. That Enter belongs to the IME.
  it("does not send on the Enter that confirmed the IME", () => {
    const onSend = vi.fn()
    renderComposer({ onSend })
    const input = screen.getByTestId("composer-input")
    fireEvent.change(input, { target: { value: "draft" } })
    fireEvent.compositionStart(input)
    fireEvent.compositionEnd(input)
    fireEvent.keyDown(input, { key: "Enter", isComposing: false, keyCode: 13 })
    expect(onSend).not.toHaveBeenCalled()
    expect(input).toHaveValue("draft")
  })

  for (const draft of ["/goal ", "hello /go"]) {
    it(`leaves Escape to the IME instead of clearing ${JSON.stringify(draft)}`, () => {
      renderComposer()
      const input = screen.getByTestId("composer-input")
      fireEvent.change(input, { target: { value: draft } })
      fireEvent.compositionStart(input)
      fireEvent.keyDown(input, { key: "Escape", isComposing: true, keyCode: IME_KEYCODE })
      expect(input).toHaveValue(draft)
      // WebKit: the cancelling Esc can arrive just after compositionend.
      fireEvent.compositionEnd(input)
      fireEvent.keyDown(input, { key: "Escape", keyCode: 27 })
      expect(input).toHaveValue(draft)
    })
  }

  it("still clears a command draft on a settled Escape", () => {
    renderComposer()
    const input = screen.getByTestId("composer-input")
    fireEvent.change(input, { target: { value: "/goal " } })
    fireEvent.keyDown(input, { key: "Escape", keyCode: 27 })
    expect(input).not.toHaveValue("/goal ")
  })

  it("sends on the next Enter after the IME has settled", async () => {
    const onSend = vi.fn()
    renderComposer({ onSend })
    const input = screen.getByTestId("composer-input")
    fireEvent.change(input, { target: { value: "draft" } })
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
    fireEvent.change(input, { target: { value: "draft" } })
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
    fireEvent.change(input, { target: { value: "draft" } })
    fireEvent.keyDown(input, { key: "Enter", metaKey: true, keyCode: 13 })
    expect(onSend).toHaveBeenCalledTimes(1)
    fireEvent.change(input, { target: { value: "draft" } })
    expect(input).toHaveValue("")
    fireEvent.keyDown(input, { key: "Enter", keyCode: 13 })
    expect(onSend).toHaveBeenCalledTimes(1)
  })

  // The echo guard used to treat a deliberate paste of that draft as the
  // IME writing it back, so the empty box ate the paste until a keystroke
  // cleared the guard.
  it("keeps a paste of the draft that was just sent", () => {
    const onSend = vi.fn()
    renderComposer({ onSend, running: true, activeTurnId: "current-turn" })
    const input = screen.getByTestId("composer-input")
    fireEvent.change(input, { target: { value: "draft" } })
    fireEvent.keyDown(input, { key: "Enter", metaKey: true, keyCode: 13 })
    expect(input).toHaveValue("")
    fireEvent.paste(input, { clipboardData: textClipboard("draft") })
    fireEvent.change(input, { target: { value: "draft" } })
    expect(input).toHaveValue("draft")
    fireEvent.keyDown(input, { key: "Enter", keyCode: 13 })
    expect(onSend).toHaveBeenCalledTimes(2)
    expect(onSend).toHaveBeenLastCalledWith("draft", undefined, { deliveryMode: "queue" })
  })

  // A microtask runs before the browser inserts, so recovering there wrote
  // the paste and then the browser wrote it again. The empty value has to
  // survive that checkpoint; the fallback insert happens on the next task.
  it("inserts a paste the browser dropped on an empty box", async () => {
    renderComposer()
    const input = screen.getByTestId("composer-input")
    fireEvent.paste(input, { clipboardData: textClipboard("alpha") })
    await Promise.resolve()
    expect(input).toHaveValue("")
    await waitFor(() => expect(input).toHaveValue("alpha"))
  })

  it("does not insert again when the browser already accepted the paste", async () => {
    renderComposer()
    const input = screen.getByTestId("composer-input")
    fireEvent.paste(input, { clipboardData: textClipboard("alpha") })
    fireEvent.change(input, { target: { value: "alpha" } })
    await act(async () => {
      await new Promise((resolve) => setTimeout(resolve, 0))
    })
    expect(input).toHaveValue("alpha")
  })

  it("sends a different draft after the previous one", () => {
    const onSend = vi.fn()
    renderComposer({ onSend, running: true, activeTurnId: "current-turn" })
    const input = screen.getByTestId("composer-input")
    fireEvent.change(input, { target: { value: "draft" } })
    fireEvent.keyDown(input, { key: "Enter", metaKey: true, keyCode: 13 })
    fireEvent.change(input, { target: { value: "next" } })
    fireEvent.keyDown(input, { key: "Enter", keyCode: 13 })
    expect(onSend).toHaveBeenNthCalledWith(1, "draft", undefined, { deliveryMode: "steer", expectedTurnId: "current-turn" })
    expect(onSend).toHaveBeenNthCalledWith(2, "next", undefined, { deliveryMode: "queue" })
  })
})
