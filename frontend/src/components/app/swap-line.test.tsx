import { render, screen } from "@testing-library/react"
import { describe, expect, it } from "vitest"

import { SwapLine } from "./swap-line"

describe("SwapLine", () => {
  it("replaces rapid updates without leaving the previous label behind", () => {
    const line = (key: string) => <SwapLine itemKey={key} text={key} />
    const { rerender } = render(line("first"))
    const slot = screen.getByTestId("swap-line")
    for (const key of ["second", "latest", "pending", "failed"]) {
      const previous = slot.firstElementChild
      rerender(line(key))
      expect(slot).toHaveAttribute("data-swap-key", key)
      expect(slot.textContent).toBe(key)
      expect(slot.firstElementChild).not.toBe(previous)
    }
  })

  it("shows the current line", () => {
    render(<SwapLine itemKey="a" text="reading notes" active />)
    expect(screen.getByTestId("swap-line")).toHaveAttribute("data-swap-key", "a")
    expect(screen.getByTestId("swap-line")).toHaveTextContent("reading notes")
  })

  it("keeps the same key when only the text changes", () => {
    const { rerender } = render(<SwapLine itemKey="a" text="first" active />)
    const label = screen.getByTestId("marquee")
    rerender(<SwapLine itemKey="a" text="first then more" active />)
    expect(screen.getByTestId("marquee")).toBe(label)
    expect(screen.getByTestId("swap-line")).toHaveAttribute("data-swap-key", "a")
    expect(screen.getByTestId("swap-line")).toHaveTextContent("first then more")
  })

  it("keeps the sweep on the stable slot while a new label wipes in", () => {
    const { rerender } = render(<SwapLine itemKey="think" text="looking" active />)
    const slot = screen.getByTestId("swap-line")
    rerender(<SwapLine itemKey="tool" text="Reading notes.md" active />)
    expect(screen.getByTestId("swap-line")).toBe(slot)
    expect(slot).toHaveClass("activity-sweep")
    expect(screen.getByTestId("swap-line")).toHaveAttribute("data-swap-key", "tool")
    const marquees = screen.getAllByTestId("marquee")
    expect(marquees.at(-1)).toHaveTextContent("Reading notes.md")
  })

  it("keeps the live line on MarqueeText so overflow still scrolls left to right", () => {
    render(<SwapLine itemKey="a" text="Editing appearance.ts" active />)
    expect(screen.getByTestId("marquee")).toHaveTextContent("Editing appearance.ts")
    expect(screen.getByTestId("marquee")).toHaveAttribute("data-marquee", "shimmer")
  })
})
