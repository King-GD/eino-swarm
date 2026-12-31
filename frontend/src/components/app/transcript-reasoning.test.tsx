import { readFileSync } from "node:fs"
import { resolve } from "node:path"

import { act, fireEvent, render, screen } from "@testing-library/react"
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest"

import { Reasoning } from "./transcript-reasoning"
import type { Block } from "@/lib/transcript"
import { useApp } from "@/store/app"

function thoughtBlock(text: string, streaming: boolean): Block {
  return {
    id: "thought-1",
    kind: "reasoning",
    text,
    streaming,
    seq: streaming ? 0 : 2,
    agentId: "manager",
    turnId: "tn_1",
    at: "2026-12-23T00:00:00Z",
  }
}

function mockScrollBox(el: HTMLElement, metrics: { scrollHeight: number; clientHeight: number }) {
  Object.defineProperty(el, "scrollHeight", { value: metrics.scrollHeight, configurable: true })
  Object.defineProperty(el, "clientHeight", { value: metrics.clientHeight, configurable: true })
}

describe("Reasoning smooth collapse and reading protection", () => {
  beforeEach(() => {
    useApp.setState({ locale: "en" })
  })

  afterEach(() => {
    vi.restoreAllMocks()
  })

  it("keeps a live thought open after finish while the reader scrolled up, until explicitly collapsed", () => {
    const { rerender } = render(<Reasoning block={thoughtBlock("first line\nsecond line", true)} />)
    const el = screen.getByTestId("thought-scroll")
    mockScrollBox(el, { scrollHeight: 400, clientHeight: 240 })
    el.scrollTop = 12
    fireEvent.scroll(el)

    rerender(<Reasoning block={thoughtBlock("first line\nsecond line", false)} />)
    expect(screen.getByTestId("thought-toggle")).toHaveAttribute("aria-expanded", "true")
    expect(screen.getByTestId("thought-scroll")).toBeInTheDocument()

    fireEvent.click(screen.getByTestId("thought-toggle"))
    expect(screen.getByTestId("thought-toggle")).toHaveAttribute("aria-expanded", "false")
    expect(screen.queryByTestId("thought-scroll")).toBeNull()
  })

  it("resumes auto-collapse once the reader scrolls back to the bottom before finish", () => {
    const { rerender } = render(<Reasoning block={thoughtBlock("first line\nsecond line", true)} />)
    const el = screen.getByTestId("thought-scroll")
    mockScrollBox(el, { scrollHeight: 400, clientHeight: 240 })
    el.scrollTop = 12
    fireEvent.scroll(el)
    el.scrollTop = 160
    fireEvent.scroll(el)

    rerender(<Reasoning block={thoughtBlock("first line\nsecond line", false)} />)
    expect(screen.getByTestId("thought-toggle")).toHaveAttribute("aria-expanded", "false")
    expect(screen.queryByTestId("thought-scroll")).toBeNull()
  })

  it("auto-collapses once the reader scrolls back to the bottom after streaming has ended", () => {
    const { rerender } = render(<Reasoning block={thoughtBlock("first line\nsecond line", true)} />)
    const el = screen.getByTestId("thought-scroll")
    mockScrollBox(el, { scrollHeight: 400, clientHeight: 240 })
    el.scrollTop = 12
    fireEvent.scroll(el)

    rerender(<Reasoning block={thoughtBlock("first line\nsecond line", false)} />)
    expect(screen.getByTestId("thought-toggle")).toHaveAttribute("aria-expanded", "true")
    expect(screen.getByTestId("thought-scroll")).toBeInTheDocument()

    el.scrollTop = 160
    fireEvent.scroll(el)
    expect(screen.getByTestId("thought-toggle")).toHaveAttribute("aria-expanded", "false")
    expect(screen.queryByTestId("thought-scroll")).toBeNull()
  })

  it("holds open while the pointer hovers a live thought and collapses on leave", () => {
    const { rerender } = render(<Reasoning block={thoughtBlock("short live thought", true)} />)
    const bodyWrap = screen.getByTestId("thought-scroll").parentElement!.parentElement!
    fireEvent.pointerEnter(bodyWrap)

    rerender(<Reasoning block={thoughtBlock("short live thought", false)} />)
    expect(screen.getByTestId("thought-toggle")).toHaveAttribute("aria-expanded", "true")
    expect(screen.getByTestId("thought-scroll")).toBeInTheDocument()

    fireEvent.pointerLeave(bodyWrap)
    expect(screen.getByTestId("thought-toggle")).toHaveAttribute("aria-expanded", "false")
    expect(screen.queryByTestId("thought-scroll")).toBeNull()
  })

  it("tracks upward scrolling after a hovered thought finishes so pointer leave does not collapse it", () => {
    const { rerender } = render(<Reasoning block={thoughtBlock("first line\nsecond line", true)} />)
    const el = screen.getByTestId("thought-scroll")
    mockScrollBox(el, { scrollHeight: 400, clientHeight: 240 })
    const bodyWrap = el.parentElement!.parentElement!

    fireEvent.pointerEnter(bodyWrap)
    rerender(<Reasoning block={thoughtBlock("first line\nsecond line", false)} />)
    expect(screen.getByTestId("thought-toggle")).toHaveAttribute("aria-expanded", "true")

    el.scrollTop = 24
    fireEvent.scroll(el)
    fireEvent.pointerLeave(bodyWrap)
    expect(screen.getByTestId("thought-toggle")).toHaveAttribute("aria-expanded", "true")
    expect(screen.getByTestId("thought-scroll")).toBeInTheDocument()

    el.scrollTop = 160
    fireEvent.scroll(el)
    expect(screen.getByTestId("thought-toggle")).toHaveAttribute("aria-expanded", "false")
    expect(screen.queryByTestId("thought-scroll")).toBeNull()
  })

  it("animates collapse via Web Animations and unmounts once the transition finishes", () => {
    let finishAnim: (() => void) | null = null
    const animateMock = vi.fn(() => {
      const anim = {
        playState: "running",
        onfinish: null as (() => void) | null,
        cancel: vi.fn(),
        reverse: vi.fn(),
        finish: vi.fn(() => { anim.onfinish?.() }),
      }
      finishAnim = () => anim.onfinish?.()
      return anim as unknown as Animation
    })
    const origAnimate = HTMLElement.prototype.animate
    HTMLElement.prototype.animate = animateMock
    try {
      const { rerender } = render(<Reasoning block={thoughtBlock("still working it out", true)} />)
      rerender(<Reasoning block={thoughtBlock("still working it out", false)} />)

      expect(animateMock).toHaveBeenCalledTimes(1)
      const collapse = screen.getByTestId("thought-scroll").closest("[data-slot=thought-collapse]")
      expect(collapse).not.toBeNull()
      expect(collapse).toHaveAttribute("inert")
      expect(collapse).toHaveAttribute("data-find-ignore", "")

      act(() => { finishAnim?.() })
      expect(screen.queryByTestId("thought-scroll")).toBeNull()
    } finally {
      HTMLElement.prototype.animate = origAnimate
    }
  })

  it("skips the collapse animation when prefers-reduced-motion is enabled", () => {
    const animateMock = vi.fn()
    const origAnimate = HTMLElement.prototype.animate
    const origMatchMedia = window.matchMedia
    HTMLElement.prototype.animate = animateMock
    window.matchMedia = vi.fn().mockReturnValue({
      matches: true,
      addEventListener: vi.fn(),
      removeEventListener: vi.fn(),
    }) as unknown as typeof window.matchMedia
    try {
      const { rerender } = render(<Reasoning block={thoughtBlock("still working it out", true)} />)
      rerender(<Reasoning block={thoughtBlock("still working it out", false)} />)
      expect(animateMock).not.toHaveBeenCalled()
      expect(screen.queryByTestId("thought-scroll")).toBeNull()
    } finally {
      HTMLElement.prototype.animate = origAnimate
      window.matchMedia = origMatchMedia
    }
  })

  it("skips the collapse animation when the thought is taller than most of the transcript viewport", () => {
    const animateMock = vi.fn()
    const origAnimate = HTMLElement.prototype.animate
    HTMLElement.prototype.animate = animateMock
    try {
      const pane = document.createElement("div")
      pane.className = "wb-thread-scroll"
      Object.defineProperty(pane, "clientHeight", { configurable: true, value: 600 })
      document.body.appendChild(pane)
      const { rerender, unmount } = render(<Reasoning inline block={thoughtBlock("long thought", true)} />, { container: pane })
      const collapse = screen.getByTestId("thought-scroll").closest("[data-slot=thought-collapse]") as HTMLElement
      Object.defineProperty(collapse, "offsetHeight", { configurable: true, value: 1200 })
      rerender(<Reasoning inline block={thoughtBlock("long thought", false)} />)
      expect(animateMock).not.toHaveBeenCalled()
      expect(screen.queryByTestId("thought-scroll")).toBeNull()
      unmount()
      pane.remove()
    } finally {
      HTMLElement.prototype.animate = origAnimate
    }
  })

  it("keeps the workbench CSS grid collapse and full-width wait row rules aligned", () => {
    const css = readFileSync(resolve(import.meta.dirname, "../../styles/workbench.css"), "utf8")
    expect(css).toMatch(/\[data-slot=thought-collapse\] \{[^}]*grid-template-columns: minmax\(0, 1fr\)/)
    expect(css).toMatch(/\[data-slot=thought-collapse\]\[inert\] \{[^}]*grid-template-rows: 0fr/)
    expect(css).toMatch(/\.wb-wait-progress \{[^}]*width: 100%/)
  })
})
