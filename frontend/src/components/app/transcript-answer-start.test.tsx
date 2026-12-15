import { act, fireEvent, render, screen } from "@testing-library/react"
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest"

import { Transcript } from "./transcript"
import { emptyTranscript, type TranscriptState } from "@/lib/transcript"

function longAnswerState(extra = ""): TranscriptState {
  const state = emptyTranscript()
  state.turns = [
    {
      id: "t1",
      status: "done",
      userText: "Explain everything",
      agentIds: ["manager"],
      startedAt: "2026-12-14T14:25:00+08:00",
      endedAt: "2026-12-14T14:26:00+08:00",
    },
  ]
  state.agents.manager = {
    id: "manager",
    role: "manager",
    status: "done",
    activity: "",
    blocks: [
      {
        id: "u1",
        kind: "user",
        agentId: "manager",
        text: "Explain everything",
        turnId: "t1",
        seq: 1,
        at: "2026-12-14T14:25:00+08:00",
      },
      {
        id: "a1",
        kind: "answer",
        agentId: "manager",
        text: "Detailed final answer.\n\n" + extra,
        streaming: false,
        turnId: "t1",
        seq: 2,
        at: "2026-12-14T14:26:00+08:00",
      },
    ],
  }
  return state
}

describe("Start of answer smooth scroll", () => {
  let resizeCallbacks: ResizeObserverCallback[] = []
  const originalResizeObserver = globalThis.ResizeObserver
  const originalMatchMedia = window.matchMedia
  const originalScrollIntoView = HTMLElement.prototype.scrollIntoView
  let reducedMotion = false

  beforeEach(() => {
    resizeCallbacks = []
    reducedMotion = false
    globalThis.ResizeObserver = class {
      constructor(cb: ResizeObserverCallback) {
        resizeCallbacks.push(cb)
      }
      observe() {}
      unobserve() {}
      disconnect() {}
    } as unknown as typeof ResizeObserver
    window.matchMedia = vi.fn().mockImplementation((query: string) => ({
      matches: query === "(prefers-reduced-motion: reduce)" ? reducedMotion : false,
      media: query,
      addEventListener: vi.fn(),
      removeEventListener: vi.fn(),
      addListener: vi.fn(),
      removeListener: vi.fn(),
      dispatchEvent: vi.fn(),
    }))
  })

  afterEach(() => {
    globalThis.ResizeObserver = originalResizeObserver
    window.matchMedia = originalMatchMedia
    HTMLElement.prototype.scrollIntoView = originalScrollIntoView
  })

  function mountLongAnswer() {
    const scrollIntoView = vi.fn()
    HTMLElement.prototype.scrollIntoView = scrollIntoView
    const view = render(
      <Transcript state={longAnswerState()} loaded onSelectAgent={() => {}} />,
    )
    const scroller = screen.getByTestId("transcript")
    const answer = screen.getByTestId("assistant-message")
    Object.defineProperty(scroller, "clientHeight", { configurable: true, value: 400 })
    Object.defineProperty(scroller, "scrollHeight", { configurable: true, value: 1400 })
    Object.defineProperty(answer, "offsetHeight", { configurable: true, value: 900 })
    act(() => {
      for (const cb of resizeCallbacks) cb([], {} as ResizeObserver)
    })
    return { view, scroller, answer, scrollIntoView }
  }

  it("smoothly scrolls to the start of a long answer and stays unpinned during upward scroll", () => {
    const raf = vi.spyOn(window, "requestAnimationFrame").mockImplementation((cb) => {
      cb(0)
      return 1
    })
    try {
      const { view, scroller, scrollIntoView } = mountLongAnswer()
      let scrollTop = 1000
      Object.defineProperty(scroller, "scrollTop", {
        configurable: true,
        get: () => scrollTop,
        set: (value: number) => {
          scrollTop = Number(value)
        },
      })
      fireEvent.scroll(scroller)

      fireEvent.click(screen.getByRole("button", { name: "Start of answer" }))
      expect(scrollIntoView).toHaveBeenCalledWith({ block: "start", behavior: "smooth" })

      // Early smooth-scroll frame moves upward by 8px, still within FOLLOW_BOTTOM_PX (24px).
      scrollTop = 992
      fireEvent.scroll(scroller)

      // Incoming streaming content must not re-pin and yank the reader back to the bottom.
      view.rerender(
        <Transcript state={longAnswerState("more streaming text")} loaded onSelectAgent={() => {}} />,
      )
      expect(scrollTop).toBe(992)
    } finally {
      raf.mockRestore()
    }
  })

  it("falls back to instant scroll when prefers-reduced-motion is enabled", () => {
    reducedMotion = true
    const { scrollIntoView } = mountLongAnswer()
    fireEvent.click(screen.getByRole("button", { name: "Start of answer" }))
    expect(scrollIntoView).toHaveBeenCalledWith({ block: "start", behavior: "auto" })
  })
})
