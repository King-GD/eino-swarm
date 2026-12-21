import { fireEvent, render, screen } from "@testing-library/react"
import { describe, expect, it, vi } from "vitest"

import { ComposerQuotes } from "./composer-quotes"

const quotes = [{ id: "q1", text: "alpha beta" }]

function reveal() {
  fireEvent.mouseEnter(screen.getByTestId("composer-quotes"))
}

describe("ComposerQuotes", () => {
  it("keeps the composer compact to a count chip at rest until hover or click", () => {
    render(<ComposerQuotes quotes={quotes} onChange={vi.fn()} />)
    expect(screen.getByLabelText("1 annotation")).toHaveAttribute("aria-expanded", "false")
    expect(screen.queryByTestId("quote-details")).toBeNull()
    expect(screen.queryByTestId("quote-snippet")).toBeNull()
    expect(screen.getByTestId("quote-clear-all")).toBeInTheDocument()
  })

  it("floats the annotation list on hover and shows each quote with its comment", () => {
    render(
      <ComposerQuotes
        quotes={[
          { id: "q1", text: "alpha beta", note: "explain why" },
          { id: "q2", text: "gamma delta" },
        ]}
        onChange={vi.fn()}
      />,
    )
    reveal()
    expect(screen.getByLabelText("2 annotations")).toHaveAttribute("aria-expanded", "true")
    expect(screen.getByTestId("quote-details")).toBeInTheDocument()
    const snippets = screen.getAllByTestId("quote-snippet")
    expect(snippets).toHaveLength(2)
    expect(snippets[0]).toHaveTextContent("alpha beta")
    expect(snippets[0]).toHaveTextContent("explain why")
    expect(snippets[1]).toHaveTextContent("gamma delta")
    expect(screen.getByRole("button", { name: "Edit comment for annotation 1" })).toBeInTheDocument()
    expect(screen.getByRole("button", { name: "Remove selected text 1" })).toBeInTheDocument()
  })

  it("hides the floating popover when the pointer leaves unless pinned or editing", () => {
    render(<ComposerQuotes quotes={quotes} onChange={vi.fn()} />)
    const root = screen.getByTestId("composer-quotes")
    fireEvent.mouseEnter(root)
    expect(screen.getByTestId("quote-snippet")).toBeInTheDocument()
    fireEvent.mouseLeave(root)
    expect(screen.queryByTestId("quote-snippet")).toBeNull()

    fireEvent.click(screen.getByLabelText("1 annotation"))
    fireEvent.mouseLeave(root)
    expect(screen.getByTestId("quote-snippet")).toBeInTheDocument()
    fireEvent.click(screen.getByLabelText("1 annotation"))
    expect(screen.queryByTestId("quote-snippet")).toBeNull()
  })

  it("edits a quote's own comment in place from the pencil button and submits on Cmd/Ctrl+Enter", () => {
    const onChange = vi.fn()
    const onSubmit = vi.fn()
    const onFocusMain = vi.fn()
    render(<ComposerQuotes quotes={quotes} onChange={onChange} onSubmit={onSubmit} onFocusMain={onFocusMain} />)
    reveal()
    fireEvent.click(screen.getByRole("button", { name: "Edit comment for annotation 1" }))
    fireEvent.mouseLeave(screen.getByTestId("composer-quotes"))
    const input = screen.getByTestId("quote-note-input")
    expect(input).toHaveFocus()
    fireEvent.change(input, { target: { value: "check boundary" } })
    expect(onChange).toHaveBeenCalledWith([{ id: "q1", text: "alpha beta", note: "check boundary" }])
    fireEvent.keyDown(input, { key: "Enter", metaKey: true })
    expect(onSubmit).toHaveBeenCalledTimes(1)
    expect(onFocusMain).toHaveBeenCalledTimes(1)
  })

  it("drops a single annotation or clears all annotations via the chip x button", () => {
    const onChange = vi.fn()
    render(
      <ComposerQuotes
        quotes={[
          { id: "q1", text: "alpha" },
          { id: "q2", text: "beta" },
        ]}
        onChange={onChange}
      />,
    )
    reveal()
    fireEvent.click(screen.getByRole("button", { name: "Remove selected text 1" }))
    expect(onChange).toHaveBeenCalledWith([{ id: "q2", text: "beta" }])

    fireEvent.click(screen.getByTestId("quote-clear-all"))
    expect(onChange).toHaveBeenLastCalledWith([])
  })

  it("restores the note from before editing when Escape cancels", () => {
    const onChange = vi.fn()
    render(<ComposerQuotes quotes={[{ ...quotes[0], note: "original" }]} onChange={onChange} />)
    reveal()
    fireEvent.click(screen.getByRole("button", { name: "Edit comment for annotation 1" }))
    const input = screen.getByTestId("quote-note-input")
    fireEvent.change(input, { target: { value: "partial" } })
    fireEvent.keyDown(input, { key: "Escape" })
    expect(onChange).toHaveBeenLastCalledWith([{ id: "q1", text: "alpha beta", note: "original" }])
  })

  it("leaves Escape to the IME while a comment is composing", () => {
    const onChange = vi.fn()
    render(<ComposerQuotes quotes={[{ ...quotes[0], note: "original" }]} onChange={onChange} />)
    reveal()
    fireEvent.click(screen.getByRole("button", { name: "Edit comment for annotation 1" }))
    const input = screen.getByTestId("quote-note-input")
    fireEvent.change(input, { target: { value: "partial" } })
    fireEvent.compositionStart(input)
    fireEvent.keyDown(input, { key: "Escape", isComposing: true, keyCode: 229 })
    expect(screen.getByTestId("quote-note-input")).toBeInTheDocument()
    expect(onChange).toHaveBeenLastCalledWith([{ id: "q1", text: "alpha beta", note: "partial" }])
  })
})
