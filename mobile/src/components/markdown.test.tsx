import { fireEvent, render, screen, waitFor } from "@testing-library/react"
import { afterEach, describe, expect, it, vi } from "vitest"

import { PhoneMarkdown } from "./markdown"

describe("PhoneMarkdown", () => {
  afterEach(() => {
    vi.unstubAllGlobals()
    Reflect.deleteProperty(document, "execCommand")
  })

  it("copies a fenced body and renders math", async () => {
    const writeText = vi.fn().mockResolvedValue(undefined)
    vi.stubGlobal("navigator", { ...navigator, clipboard: { writeText } })
    const src = "func Len(s string) int { return len(s) }"
    render(<PhoneMarkdown text={"see $n$\n\n```go\n" + src + "\n```"} />)
    expect(document.querySelector(".katex")).toBeTruthy()
    fireEvent.click(screen.getByRole("button", { name: "Copy code" }))
    await waitFor(() => expect(writeText).toHaveBeenCalledWith(src))
  })

  it("still copies a fence when the clipboard API refuses", async () => {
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
    render(<PhoneMarkdown text={"```\nalpha\n```"} />)
    fireEvent.click(screen.getByRole("button", { name: "Copy code" }))
    await waitFor(() =>
      expect(screen.getByRole("button", { name: "Copy code" })).toHaveAttribute("title", "Copied"),
    )
    expect(writeText).not.toHaveBeenCalled()
  })

  it("renders a math fence as a formula", () => {
    render(<PhoneMarkdown text={"```math\n a + b \n```"} />)
    expect(screen.getByTestId("markdown-math")).toBeInTheDocument()
    expect(document.querySelector(".katex")).toBeTruthy()
    expect(screen.queryByTestId("markdown-code")).not.toBeInTheDocument()
  })

  it("renders emphasis, a gfm table, and does not keep the markers", () => {
    render(
      <PhoneMarkdown
        text={"see **alpha**\n\n| col |\n| --- |\n| val |"}
      />,
    )
    const strong = screen.getByText("alpha")
    expect(strong.closest("strong")).toBeTruthy()
    expect(screen.queryByText(/\*\*alpha\*\*/)).not.toBeInTheDocument()
    const table = screen.getByRole("table")
    expect(table.parentElement).toHaveAttribute("data-testid", "markdown-table")
    expect(table.parentElement?.className).toMatch(/\boverflow-x-auto\b/)
    expect(screen.getByText("val")).toBeInTheDocument()
  })

  it("sends an http link out of the webview", () => {
    render(<PhoneMarkdown text="see [docs](https://example.invalid/docs)" />)
    const link = screen.getByRole("link", { name: "docs" })
    expect(link).toHaveAttribute("href", "https://example.invalid/docs")
    expect(link).toHaveAttribute("target", "_blank")
  })

  it("paints a chart fence as a plot and keeps a json fence as code", () => {
    const body = JSON.stringify({
      type: "line",
      title: "Counts",
      unit: "n",
      x: "item",
      y: "n",
      data: [
        { item: "a", n: 1 },
        { item: "b", n: 4 },
      ],
    })
    const { rerender } = render(<PhoneMarkdown text={"```chart\n" + body + "\n```"} />)
    expect(screen.getByTestId("phone-chart")).toBeInTheDocument()
    expect(screen.getByText("Counts")).toBeInTheDocument()
    expect(screen.queryByTestId("markdown-code")).not.toBeInTheDocument()
    fireEvent.click(screen.getByRole("tab", { name: "Table" }))
    expect(screen.getByRole("table", { name: "Counts" })).toBeInTheDocument()
    expect(screen.getByText("4")).toBeInTheDocument()

    rerender(<PhoneMarkdown text={'```json\n{"type":"line"}\n```'} />)
    expect(screen.queryByTestId("phone-chart")).not.toBeInTheDocument()
    expect(screen.getByTestId("markdown-code")).toBeInTheDocument()
  })

  it("plots intact rows after a redacted header only inside a chart fence", () => {
    const body = '[REDACTED]{"k":"a","n":1},{"k":"b","n":3}]}'
    const { rerender } = render(<PhoneMarkdown text={"```chart\n" + body + "\n```"} />)
    expect(screen.getByRole("figure", { name: /header redacted/i })).toHaveTextContent(/visible data/i)
    fireEvent.click(screen.getByRole("tab", { name: "Table" }))
    expect(screen.getByRole("table")).toHaveTextContent("b3")
    rerender(<PhoneMarkdown text={"```json\n" + body + "\n```"} />)
    expect(screen.getByTestId("markdown-code")).toHaveTextContent(body)
  })

  it("holds a truncated chart fence and leaves a finished invalid one as code", () => {
    const { rerender } = render(<PhoneMarkdown text={'```chart\n{"type":"bar","x":"item"'} />)
    expect(screen.getByTestId("phone-chart-pending")).toBeInTheDocument()
    expect(screen.queryByTestId("phone-chart")).not.toBeInTheDocument()

    rerender(<PhoneMarkdown text={'```chart\n{"type":"nope"}\n```'} />)
    expect(screen.queryByTestId("phone-chart-pending")).not.toBeInTheDocument()
    expect(screen.getByTestId("markdown-code")).toBeInTheDocument()
  })

  it("does not turn a filesystem path into a navigable link", () => {
    render(<PhoneMarkdown text={"open [notes](/tmp/notes.md)"} />)
    expect(screen.queryByRole("link")).not.toBeInTheDocument()
    expect(screen.getByText("notes")).toBeInTheDocument()
  })
})

function fireCopyEvent() {
  const ev = new Event("copy", { bubbles: true, cancelable: true })
  Object.defineProperty(ev, "clipboardData", {
    value: { setData: vi.fn() },
  })
  document.dispatchEvent(ev)
}
