import { act, fireEvent, render, screen } from "@testing-library/react"
import { afterEach, describe, expect, it, vi } from "vitest"

import { MobileComposerQuotes } from "./composer-quotes"
import { QuoteCommentSheet } from "./quote-comment-sheet"
import { ThreadLog } from "./thread-blocks"
import { installAndroidBack } from "@/lib/android-back"
import { setLocale } from "@/lib/i18n"
import { formatQuotedMessage } from "@/lib/quote"

type FakeViewport = {
  height: number
  offsetTop: number
  scale: number
  addEventListener: (name: string, fn: () => void) => void
  removeEventListener: (name: string, fn: () => void) => void
  emit: (name: "resize" | "scroll") => void
}

function fakeVisualViewport(initial: { height: number; offsetTop?: number; scale?: number }): FakeViewport {
  const listeners = new Map<string, Set<() => void>>()
  return {
    height: initial.height,
    offsetTop: initial.offsetTop ?? 0,
    scale: initial.scale ?? 1,
    addEventListener(name, fn) {
      let set = listeners.get(name)
      if (!set) {
        set = new Set()
        listeners.set(name, set)
      }
      set.add(fn)
    },
    removeEventListener(name, fn) {
      listeners.get(name)?.delete(fn)
    },
    emit(name) {
      for (const fn of listeners.get(name) ?? []) fn()
    },
  }
}

describe("QuoteCommentSheet", () => {
  const originalViewport = window.visualViewport

  afterEach(() => {
    Object.defineProperty(window, "visualViewport", {
      configurable: true,
      value: originalViewport,
    })
  })

  it("tracks visualViewport keyboard shrink and offsetTop shifts relative to the sheet frame", () => {
    const vp = fakeVisualViewport({ height: 820, offsetTop: 0, scale: 1 })
    Object.defineProperty(window, "visualViewport", { configurable: true, value: vp })

    render(<QuoteCommentSheet text="Selected excerpt" onSave={vi.fn()} onCancel={vi.fn()} />)
    const backdrop = screen.getByTestId("quote-comment-sheet")
    const panel = screen.getByTestId("quote-comment-sheet-panel")
    vi.spyOn(backdrop, "getBoundingClientRect").mockReturnValue({
      top: 0,
      left: 0,
      right: 390,
      bottom: 820,
      width: 390,
      height: 820,
      x: 0,
      y: 0,
      toJSON: () => ({}),
    })

    // Simulate iOS keyboard opening (height shrinks to 460) and visual viewport scrolling by 44px.
    act(() => {
      vp.height = 460
      vp.offsetTop = 44
      vp.emit("resize")
    })
    expect(panel.style.bottom).toBe("316px")
    expect(panel.style.top).toContain("44px")

    // Simulate pinch-zoom (scale !== 1): reset offsets cleanly.
    act(() => {
      vp.scale = 1.5
      vp.emit("resize")
    })
    expect(panel.style.bottom).toBe("0px")
    expect(panel.style.top).toContain("0px")
  })

  it("saves the comment or cancels cleanly on Escape or cancel button", () => {
    const onSave = vi.fn()
    const onCancel = vi.fn()
    render(<QuoteCommentSheet text="Keep this" onSave={onSave} onCancel={onCancel} />)

    const input = screen.getByTestId("selection-note-input")
    expect(input).toHaveFocus()
    fireEvent.change(input, { target: { value: "explain step 2" } })
    fireEvent.click(screen.getByTestId("selection-note-confirm"))
    expect(onSave).toHaveBeenCalledWith("explain step 2")

    fireEvent.keyDown(input, { key: "Escape" })
    expect(onCancel).toHaveBeenCalledTimes(1)
  })

  it("consumes Android Back for composer quote popovers and sheets before thread navigation", () => {
    setLocale("en")
    const onBack = vi.fn(() => true)
    const releaseRoot = installAndroidBack(onBack, "root")
    try {
      render(
        <MobileComposerQuotes
          quotes={[{ text: "Selected passage", note: "old note" }]}
          onChange={vi.fn()}
        />,
      )
      fireEvent.click(screen.getByTestId("quote-chip"))
      expect(screen.getByTestId("quote-details")).toBeVisible()

      // Opening the edit sheet layers on top of the popover: Back closes sheet first.
      fireEvent.click(screen.getByRole("button", { name: "Edit comment for annotation 1" }))
      expect(screen.getByTestId("quote-comment-sheet")).toBeVisible()
      act(() => {
        expect(window.__zwaiAndroidBack?.()).toBe(true)
      })
      expect(screen.queryByTestId("quote-comment-sheet")).toBeNull()
      expect(screen.getByTestId("quote-details")).toBeVisible()
      expect(onBack).not.toHaveBeenCalled()

      // Next Back dismisses the composer quote popover without leaving the thread.
      act(() => {
        expect(window.__zwaiAndroidBack?.()).toBe(true)
      })
      expect(screen.queryByTestId("quote-details")).toBeNull()
      expect(onBack).not.toHaveBeenCalled()

      // Once all overlays are dismissed, Back reaches thread navigation.
      act(() => {
        expect(window.__zwaiAndroidBack?.()).toBe(true)
      })
      expect(onBack).toHaveBeenCalledTimes(1)
    } finally {
      releaseRoot()
    }
  })

  it("consumes Android Back while a sent-message quote popover is open before thread navigation", () => {
    setLocale("en")
    const onBack = vi.fn(() => true)
    const releaseRoot = installAndroidBack(onBack, "root")
    try {
      const text = formatQuotedMessage([{ text: "quoted source", note: "why?" }], "follow up")
      render(<ThreadLog blocks={[{ id: "u1", kind: "user", text }]} />)

      fireEvent.click(screen.getByTestId("quoted-message-chip"))
      expect(screen.getByTestId("quoted-message-popover")).toBeVisible()

      act(() => {
        expect(window.__zwaiAndroidBack?.()).toBe(true)
      })
      expect(screen.queryByTestId("quoted-message-popover")).toBeNull()
      expect(onBack).not.toHaveBeenCalled()

      act(() => {
        expect(window.__zwaiAndroidBack?.()).toBe(true)
      })
      expect(onBack).toHaveBeenCalledTimes(1)
    } finally {
      releaseRoot()
    }
  })
})
