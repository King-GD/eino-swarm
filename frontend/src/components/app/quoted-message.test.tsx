import { fireEvent, render, screen } from "@testing-library/react"
import { describe, expect, it, vi } from "vitest"

import { QuotedMessageBody } from "./quoted-message"
import { formatQuotedMessage } from "@/lib/quote"

describe("QuotedMessageBody", () => {
  it("paints a plain instruction as-is", () => {
    render(<QuotedMessageBody text="do this" />)
    expect(screen.getByText("do this")).toBeInTheDocument()
    expect(screen.queryByTestId("quoted-message")).toBeNull()
    expect(screen.queryByTestId("quote-snippet")).toBeNull()
  })

  it("renders a compact annotation chip at rest and reveals the popover on hover", () => {
    render(<QuotedMessageBody text={formatQuotedMessage(["alpha beta"], "do this")} />)
    expect(screen.getByTestId("quoted-message-chip")).toHaveTextContent("1 annotation")
    expect(screen.queryByTestId("quote-snippet")).toBeNull()
    expect(screen.getByText("do this")).toBeInTheDocument()

    fireEvent.mouseEnter(screen.getByTestId("quoted-message"))
    const row = screen.getByTestId("quote-snippet")
    expect(row).toHaveTextContent("Selected text:")
    expect(row).toHaveTextContent("alpha beta")
    expect(screen.queryByText(/<selected_text>/)).not.toBeInTheDocument()
    expect(screen.queryByText(/<user_request>/)).not.toBeInTheDocument()
  })

  it("renders plain and quoted requests without changing the selected source", () => {
    const text = "**check**\n\n| Item |\n| --- |\n| Value |"
    const view = render(<QuotedMessageBody text={text} />)
    expect(screen.getByRole("cell")).toHaveTextContent("Value")
    view.rerender(<QuotedMessageBody text={formatQuotedMessage(["**literal**"], text)} />)
    fireEvent.mouseEnter(screen.getByTestId("quoted-message"))
    expect(screen.getByTestId("quote-snippet")).toHaveTextContent("**literal**")
    expect(screen.getByRole("strong")).toHaveTextContent("check")
    expect(screen.getByRole("table")).toBeVisible()
  })

  it("still splits a legacy Selected text prefix", () => {
    render(<QuotedMessageBody text={"Selected text:\nalpha\n\ndo this"} />)
    fireEvent.mouseEnter(screen.getByTestId("quoted-message"))
    expect(screen.getByTestId("quote-snippet")).toHaveTextContent("alpha")
    expect(screen.getByText("do this")).toBeInTheDocument()
  })

  it("wraps a long highlight to three lines instead of stretching the popover row", () => {
    const passage = "alpha beta ".repeat(40).trim()
    render(<QuotedMessageBody text={formatQuotedMessage([passage], "do this")} />)
    fireEvent.mouseEnter(screen.getByTestId("quoted-message"))
    const row = screen.getByTestId("quote-snippet")
    const text = screen.getByTestId("quote-snippet-text")
    expect(row.className).toMatch(/\bmin-w-0\b/)
    expect(row.className).toMatch(/\bmax-w-full\b/)
    expect(text).toHaveClass("line-clamp-3")
    expect(text.className).toMatch(/\bwrap-break-word\b/)
    expect(text.className).toMatch(/\bwhitespace-pre-wrap\b/)
    expect(text).toHaveTextContent(passage)
    expect(row.querySelector("button")).toBeNull()
  })

  it("renders per-quote user comments inside the floating popover card", () => {
    render(
      <QuotedMessageBody
        text={formatQuotedMessage(
          [
            { text: "first excerpt", note: "explain layer 1" },
            { text: "second excerpt", note: "show steps" },
          ],
          "summarize in a table",
        )}
      />,
    )
    expect(screen.getByTestId("quoted-message-chip")).toHaveTextContent("2 annotations")
    fireEvent.click(screen.getByTestId("quoted-message-chip"))
    const snippets = screen.getAllByTestId("quote-snippet")
    expect(snippets).toHaveLength(2)
    expect(snippets[0]).toHaveTextContent("Selected text:")
    expect(snippets[0]).toHaveTextContent("first excerpt")
    expect(snippets[0]).toHaveTextContent("User comment:")
    expect(snippets[0]).toHaveTextContent("explain layer 1")
    expect(snippets[1]).toHaveTextContent("second excerpt")
    expect(snippets[1]).toHaveTextContent("show steps")
    expect(screen.getAllByTestId("quote-snippet-note")).toHaveLength(2)
    expect(screen.getByText("summarize in a table")).toBeInTheDocument()
    expect(screen.queryByText(/<selected_text_note>/)).not.toBeInTheDocument()
  })

  it("flips the annotation popover downward when the chip sits near the top of the viewport", () => {
    render(<QuotedMessageBody text={formatQuotedMessage(["top excerpt"], "check")} />)
    const root = screen.getByTestId("quoted-message")
    vi.spyOn(root, "getBoundingClientRect").mockReturnValue({
      top: 64,
      bottom: 92,
      left: 100,
      right: 200,
      width: 100,
      height: 28,
      x: 100,
      y: 64,
      toJSON: () => ({}),
    })
    fireEvent.mouseEnter(root)
    expect(screen.getByTestId("quoted-message-popover")).toHaveAttribute("data-placement", "below")
  })
})
