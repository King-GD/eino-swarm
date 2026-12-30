import { render, screen } from "@testing-library/react"
import { describe, expect, it } from "vitest"

import { QuotedMessageBody } from "./quoted-message"
import { formatQuotedMessage } from "@/lib/quote"

describe("QuotedMessageBody", () => {
  it("paints a plain instruction as-is", () => {
    render(<QuotedMessageBody text="do this" />)
    expect(screen.getByText("do this")).toBeInTheDocument()
    expect(screen.queryByTestId("quoted-message")).toBeNull()
    expect(screen.queryByTestId("quote-snippet")).toBeNull()
  })

  it("displays the lead, snippets and questions in order without tags", () => {
    const { container } = render(<QuotedMessageBody text={formatQuotedMessage([{text:"A", note:"12312"}, {text:"B", note:"另一问"}], "总要求")} />)
    expect(container.textContent).toBe("总要求“A12312“B另一问")
    expect(screen.getAllByTestId("inline-quote-pill")).toHaveLength(2)
  })
})
