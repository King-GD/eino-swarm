import { act, fireEvent, render, screen, waitFor } from "@testing-library/react"
import { afterEach, beforeAll, describe, expect, it, vi } from "vitest"

import { loadHighlighter } from "@/lib/highlighter"
import { MemoMarkdown } from "./markdown"
import { WorkspaceFileOpenProvider } from "./workspace-file-open"

beforeAll(async () => {
  await loadHighlighter("cpp")
  await loadHighlighter("go")
}, 20000)

vi.mock("@/components/app/transcript-chart", async () => {
  const { useId } = await import("react")
  return {
    TranscriptChart: ({ spec }: { spec: { title: string } }) => {
      const id = useId()
      return (
        <figure
          data-testid="transcript-chart"
          data-instance={id}
          aria-label={spec.title}
        />
      )
    },
  }
})

describe("MemoMarkdown", () => {
  afterEach(() => {
    vi.unstubAllGlobals()
    Reflect.deleteProperty(document, "execCommand")
  })
  it("renders a streaming heading as a heading", () => {
    render(<MemoMarkdown text={"## Result\n\nstill writing"} streaming />)
    expect(screen.getByRole("heading", { name: "Result" })).toBeInTheDocument()
    expect(screen.queryByText("## Result")).not.toBeInTheDocument()
  })

  it("renders trailing bold while it is still open", () => {
    render(<MemoMarkdown text="see **alpha" streaming />)
    const strong = screen.getByText("alpha")
    expect(strong.closest("strong")).toBeTruthy()
  })

  it("does not invent closers on a finished answer", () => {
    render(<MemoMarkdown text="see **alpha" />)
    expect(document.querySelector("strong")).toBeNull()
    expect(screen.getByText(/see \*\*alpha/)).toBeInTheDocument()
  })

  it("sends an http link out of this window, not through it", () => {
    render(<MemoMarkdown text="see [docs](https://example.invalid/docs)" />)
    const link = screen.getByRole("link", { name: "docs" })
    expect(link).toHaveAttribute("href", "https://example.invalid/docs")
    expect(link).toHaveAttribute("target", "_blank")
    expect(link).toHaveAttribute("rel", "noopener noreferrer")
  })

  it("keeps a fragment link inside the page", () => {
    render(<MemoMarkdown text="jump [here](#fn-1)" />)
    const link = screen.getByRole("link", { name: "here" })
    expect(link).toHaveAttribute("href", "#fn-1")
    expect(link).not.toHaveAttribute("target")
  })

  it("paints a closed chart fence instead of dumping the JSON", async () => {
    const text = [
      "see",
      "",
      "```chart",
      JSON.stringify({
        type: "bar",
        title: "Counts",
        x: "item",
        y: "n",
        data: [
          { item: "a", n: 1 },
          { item: "b", n: 3 },
        ],
      }),
      "```",
    ].join("\n")
    render(<MemoMarkdown text={text} />)
    expect(await screen.findByTestId("transcript-chart")).toBeInTheDocument()
    expect(screen.getByRole("figure", { name: "Counts" })).toBeInTheDocument()
    expect(screen.queryByText(/"type": "bar"/)).not.toBeInTheDocument()
  })

  it("keeps a closed chart mounted while later tokens arrive", async () => {
    const fence = [
      "see",
      "",
      "```chart",
      JSON.stringify({
        type: "bar",
        title: "Counts",
        x: "item",
        y: "n",
        data: [
          { item: "a", n: 1 },
          { item: "b", n: 3 },
        ],
      }),
      "```",
    ].join("\n")
    const { rerender } = render(<MemoMarkdown text={fence} streaming />)
    const chart = await screen.findByTestId("transcript-chart")
    const instance = chart.getAttribute("data-instance")
    expect(instance).toBeTruthy()

    rerender(<MemoMarkdown text={fence + "\n\nand then more prose"} streaming />)
    expect(screen.getByTestId("transcript-chart")).toHaveAttribute(
      "data-instance",
      instance,
    )
    expect(screen.getByText(/and then more prose/)).toBeInTheDocument()
  })

  it("does not treat a json fence as a chart", () => {
    const text = "```json\n{\"type\":\"bar\"}\n```"
    render(<MemoMarkdown text={text} />)
    expect(screen.queryByTestId("transcript-chart")).not.toBeInTheDocument()
    expect(screen.getByTestId("markdown-code").textContent).toContain('"type":"bar"')
  })

  it("allows a retry after denial and keeps keyboard focus on the same copy button", async () => {
    const writeText = vi.fn().mockRejectedValueOnce(new Error("denied")).mockResolvedValue(undefined)
    vi.stubGlobal("navigator", { ...navigator, clipboard: { writeText } })
    render(<MemoMarkdown text={"```text\nfirst"} />)
    const button = screen.getByRole("button", { name: "Copy code" })
    button.focus()
    fireEvent.click(button)
    expect(await screen.findByRole("alert")).toHaveTextContent("Select and copy manually")
    expect(button).toHaveFocus()
    fireEvent.click(button)
    await waitFor(() => expect(button).toHaveAttribute("title", "Copied"))
    expect(screen.queryByRole("alert")).toBeNull()
    expect(writeText.mock.calls).toEqual([["first"], ["first"]])
  })

  it("ignores a pending double click and a stale receipt after the source changes", async () => {
    let finish!: () => void
    const writeText = vi.fn(() => new Promise<void>((resolve) => { finish = resolve }))
    vi.stubGlobal("navigator", { ...navigator, clipboard: { writeText } })
    const { rerender } = render(<MemoMarkdown text={"```text\nfirst"} />)
    const button = screen.getByRole("button", { name: "Copy code" })
    fireEvent.click(button)
    fireEvent.click(button)
    expect(writeText).toHaveBeenCalledTimes(1)
    rerender(<MemoMarkdown text={"```text\nsecond"} />)
    await act(async () => finish())
    expect(button).toHaveAttribute("title", "Copy code")
    expect(button).not.toHaveAttribute("aria-busy")
  })

  it("does not show an earlier success after a newer copy failed", async () => {
    let finish!: () => void
    const writeText = vi.fn().mockImplementationOnce(() => new Promise<void>((resolve) => { finish = resolve }))
      .mockRejectedValueOnce(new Error("denied"))
    vi.stubGlobal("navigator", { ...navigator, clipboard: { writeText } })
    const { rerender } = render(<MemoMarkdown text={"```text\nfirst"} />)
    const button = screen.getByRole("button", { name: "Copy code" })
    fireEvent.click(button)
    rerender(<MemoMarkdown text={"```text\nfirst and second"} />)
    expect(screen.getByRole("button", { name: "Copy code" })).toBe(button)
    await act(async () => { fireEvent.click(button) })
    await act(async () => finish())
    expect(writeText.mock.calls).toEqual([["first"], ["first and second"]])
    expect(button).toHaveAttribute("title", "Copy code")
  })

  it.each(["constructor", "__proto__"])("treats %s as an unknown fence language", async (language) => {
    await expect(loadHighlighter(language)).resolves.toBeNull()
  })

  it("highlights a language-tagged fence and copies the original body", async () => {
    const writeText = vi.fn().mockResolvedValue(undefined)
    vi.stubGlobal("navigator", { ...navigator, clipboard: { writeText } })
    const src = "func Len(s string) int { return len(s) }"
    render(<MemoMarkdown text={"```go\n" + src + "\n```"} />)
    await waitFor(() => expect(screen.getByText("func").getAttribute("style")).toContain("--shiki-light"))
    expect(screen.getByText("Len").getAttribute("style")).toContain("--shiki-light")
    expect(screen.getByTestId("markdown-code").textContent).toContain(src)
    fireEvent.click(screen.getByRole("button", { name: "Copy code" }))
    await waitFor(() => expect(writeText).toHaveBeenCalledWith(src))
  }, 20000)

  it.each(["asm", "assembly", "nasm", "gas", "x86asm", "yasm"])(
    "highlights an %s fence with distinct mnemonic, register and comment colours",
    async (lang) => {
      const src = "0x2c108: movaps [rsp], xmm0 ; 前 16 字节清零\nlea rdi, [rip+0x10]\ncall target\nmov rsi, r12"
      render(<MemoMarkdown text={"```" + lang + "\n" + src + "\n```"} />)
      const code = screen.getByTestId("markdown-code").querySelector("code")!
      expect(code.textContent).toBe(src)
      await waitFor(() => {
        const styled = [...code.querySelectorAll("span")].filter((node) =>
          node.getAttribute("style")?.includes("--shiki-light"),
        )
        const styleOf = (text: string) =>
          styled.find((node) => node.textContent === text)?.getAttribute("style") ?? ""
        const mnemonic = styleOf("movaps")
        const register = styleOf("xmm0")
        const comment =
          styled.find((node) => node.textContent?.includes("字节清零"))?.getAttribute("style") ?? ""
        expect(mnemonic).toContain("--shiki-light")
        expect(register).toContain("--shiki-light")
        expect(comment).toContain("--shiki-light")
        expect(mnemonic).not.toBe(register)
        expect(mnemonic).not.toBe(comment)
        expect(styleOf("lea")).toContain("--shiki-light")
        expect(styleOf("call")).toContain("--shiki-light")
        expect(styleOf("r12")).toContain("--shiki-light")
      })
      expect(screen.getByText(lang)).toBeInTheDocument()
    },
    20000,
  )

  it("highlights a cpp fence with its own grammar", async () => {
    render(<MemoMarkdown text={"```cpp\nint x = 1;\n```"} />)
    await waitFor(
      () => expect(screen.getByText("int").getAttribute("style")).toContain("--shiki-light"),
      { timeout: 15000 },
    )
    expect(screen.getByText("cpp")).toBeInTheDocument()
  }, 20000)

  it("leaves an unlabeled fence uncoloured and still copyable", async () => {
    render(<MemoMarkdown text={"```\nnot a language\n```"} />)
    await waitFor(() => expect(screen.getByRole("button", { name: "Copy code" })).toBeInTheDocument())
    expect(document.querySelector("[style*='--shiki']")).toBeNull()
    expect(screen.getByTestId("markdown-code").textContent).toContain("not a language")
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
    render(<MemoMarkdown text={"```\nalpha\n```"} />)
    fireEvent.click(screen.getByRole("button", { name: "Copy code" }))
    await waitFor(() =>
      expect(screen.getByRole("button", { name: "Copy code" })).toHaveAttribute("title", "Copied"),
    )
    expect(writeText).not.toHaveBeenCalled()
  })

  it("renders inline and display math as KaTeX, not as dollar signs", async () => {
    const writeText = vi.fn().mockResolvedValue(undefined)
    vi.stubGlobal("navigator", { ...navigator, clipboard: { writeText } })
    render(<MemoMarkdown text={"see $n$ and\n\n$$\n a + b \n$$"} />)
    expect(screen.queryByText(/\$n\$/)).not.toBeInTheDocument()
    await waitFor(() => expect(document.querySelectorAll(".katex").length).toBeGreaterThanOrEqual(2))
    expect(screen.getByTestId("markdown-math")).toBeInTheDocument()
    fireEvent.click(screen.getByRole("button", { name: "Copy formula" }))
    await waitFor(() => expect(writeText).toHaveBeenCalledWith(" a + b "))
  })

  it("offers untrimmed TeX on denial and clears it when the formula changes", async () => {
    const tex = " \\frac{a}{\\sqrt{b}} "
    const writeText = vi.fn().mockRejectedValue(new Error("denied"))
    vi.stubGlobal("navigator", { ...navigator, clipboard: { writeText } })
    const { rerender } = render(<MemoMarkdown text={`$$\n${tex}\n$$`} />)
    const button = await screen.findByRole("button", { name: "Copy formula" })
    expect(screen.queryByRole("textbox", { name: "Text to copy" })).toBeNull()
    fireEvent.click(button)
    await screen.findByRole("alert")
    expect(writeText).toHaveBeenCalledWith(tex)
    const source = screen.getByRole("textbox", { name: "Text to copy" })
    expect(source).toHaveAttribute("readonly")
    expect(source).toHaveValue(writeText.mock.calls[0][0])
    rerender(<MemoMarkdown text={"$$\nx + y\n$$"} />)
    expect(screen.queryByRole("textbox", { name: "Text to copy" })).toBeNull()
    expect(screen.queryByRole("alert")).toBeNull()
  })

  it("does not repeat visible formula source if rendering and copying both fail", async ({ onTestFinished }) => {
    const { default: katex } = await import("katex")
    const renderMath = vi.spyOn(katex, "renderToString").mockImplementation(() => { throw new Error("render failed") })
    onTestFinished(() => { renderMath.mockRestore() })
    const writeText = vi.fn().mockRejectedValue(new Error("denied"))
    vi.stubGlobal("navigator", { ...navigator, clipboard: { writeText } })
    render(<MemoMarkdown text={"$$\nx + y\n$$"} />)
    const source = await screen.findByText("x + y")
    expect(source.tagName).toBe("CODE")
    fireEvent.click(screen.getByRole("button", { name: "Copy formula" }))
    await screen.findByRole("alert")
    expect(screen.getAllByText("x + y")).toEqual([source])
  })

  it("does not treat a dollar path as math", () => {
    render(<MemoMarkdown text="see $HOME" />)
    expect(document.querySelector(".katex")).toBeNull()
    expect(screen.getByText(/\$HOME/)).toBeInTheDocument()
  })

  it("renders a math fence as a formula, not as source", async () => {
    render(<MemoMarkdown text={"```math\n a + b \n```"} />)
    expect(await screen.findByTestId("markdown-math")).toBeInTheDocument()
    await waitFor(() => expect(document.querySelector(".katex")).toBeTruthy())
    expect(screen.queryByTestId("markdown-code")).not.toBeInTheDocument()
  })

  it("closes a live display-math fence so KaTeX can paint mid-stream", async () => {
    render(<MemoMarkdown text={"$$\n a + b"} streaming />)
    await waitFor(() => expect(document.querySelector(".katex")).toBeTruthy())
  })

  it("holds a live unclosed chart fence as a placeholder, not as raw JSON", () => {
    render(
      <MemoMarkdown text={'```chart\n{"type":"bar","x":"item"'} streaming />,
    )
    expect(screen.getByTestId("transcript-chart-pending")).toBeInTheDocument()
    expect(screen.queryByTestId("transcript-chart")).not.toBeInTheDocument()
  })

  it("leaves a finished invalid chart fence as code so the body is still readable", () => {
    render(<MemoMarkdown text={'```chart\n{"type":"nope"}\n```'} />)
    expect(screen.queryByTestId("transcript-chart")).not.toBeInTheDocument()
    expect(screen.queryByTestId("transcript-chart-pending")).not.toBeInTheDocument()
    expect(screen.getByText(/"type":"nope"/)).toBeInTheDocument()
  })

  it("turns workspace paths in an answer into preview buttons", () => {
    const open = vi.fn().mockResolvedValue(undefined)
    const text = [
      "Wrote [the site](https://example.invalid/docs/guide.md).",
      "",
      "| File | Note |",
      "| --- | --- |",
      "| report/list/out.md | body |",
      "| rows.tsv | table |",
      "| refs.tsv / dir/ / notes.md | mixed |",
      "",
      "Also `./report/list/out.md` and",
      "",
      "```",
      "report/list/out.md",
      "```",
    ].join("\n")
    render(
      <WorkspaceFileOpenProvider open={open}>
        <MemoMarkdown text={text} />
      </WorkspaceFileOpenProvider>,
    )
    const links = screen.getAllByTestId("workspace-file-link")
    expect(links.map((link) => link.getAttribute("data-path"))).toEqual([
      "report/list/out.md",
      "rows.tsv",
      "refs.tsv",
      "notes.md",
      "report/list/out.md",
    ])
    expect(screen.getByRole("link", { name: "the site" })).toHaveAttribute("href", "https://example.invalid/docs/guide.md")
    expect(screen.getByText("dir/", { exact: false })).toBeInTheDocument()
    fireEvent.click(links[0]!)
    expect(open).toHaveBeenCalledWith("report/list/out.md", expect.objectContaining({
      returnFocus: links[0],
    }))
  })

  it("links whole Windows paths in prose and inline code without rewriting their labels", () => {
    const open = vi.fn().mockResolvedValue(undefined)
    const text = [
      "See results\\目录\\清单.csv, `results\\目录\\清单.csv` and .\\reports/other.tsv.",
      "",
      "C:\\dir\\local.csv C:dir\\relative.csv `\\\\server\\share\\remote.csv` ..\\up.csv dir/..\\up.csv",
      "",
      "[site](https://example.invalid/files/guide.md)",
      "",
      "```",
      "results\\code.csv",
      "```",
    ].join("\n")
    render(<WorkspaceFileOpenProvider open={open}><MemoMarkdown text={text} /></WorkspaceFileOpenProvider>)
    const links = screen.getAllByTestId("workspace-file-link")
    expect(links.map((link) => link.dataset.path)).toEqual([
      "results/目录/清单.csv", "results/目录/清单.csv", "reports/other.tsv",
    ])
    expect(links[0]).toHaveTextContent("results\\目录\\清单.csv")
    expect(links[1]!.querySelector("code")).toHaveTextContent("results\\目录\\清单.csv")
    fireEvent.click(links[1]!)
    expect(open).toHaveBeenCalledWith("results/目录/清单.csv", { returnFocus: links[1] })
  })

  it("preserves external links whose fragments resemble workspace file references", () => {
    const href = "https://example.invalid/guide#zwai-file:results%5Crows.csv"
    render(<WorkspaceFileOpenProvider open={vi.fn()}><MemoMarkdown text={`[guide](${href})`} /></WorkspaceFileOpenProvider>)
    expect(screen.queryByTestId("workspace-file-link")).not.toBeInTheDocument()
    expect(screen.getByRole("link", { name: "guide" })).toHaveAttribute("href", href)
  })

  it("leaves a path as text while the answer is still streaming", () => {
    const open = vi.fn()
    const text = "Saved report/list/out.md."
    const { rerender } = render(
      <WorkspaceFileOpenProvider open={open}>
        <MemoMarkdown text={text} streaming />
      </WorkspaceFileOpenProvider>,
    )
    expect(screen.queryByTestId("workspace-file-link")).not.toBeInTheDocument()
    expect(screen.getByText(/report\/list\/out\.md/)).toBeInTheDocument()
    rerender(
      <WorkspaceFileOpenProvider open={open}>
        <MemoMarkdown text={text} />
      </WorkspaceFileOpenProvider>,
    )
    expect(screen.getByTestId("workspace-file-link")).toHaveAttribute("data-path", "report/list/out.md")
    rerender(<MemoMarkdown text={text} />)
    expect(screen.queryByTestId("workspace-file-link")).not.toBeInTheDocument()
  })

  it("parks a gfm table in a scrollport so a long cell cannot widen the column", () => {
    const cell = "x".repeat(80)
    render(<MemoMarkdown text={`| k | v |\n| --- | --- |\n| a | ${cell} |`} />)
    const table = screen.getByRole("table")
    expect(table.parentElement).toHaveAttribute("data-testid", "markdown-table")
    expect(table.parentElement).toHaveClass("md-table")
    expect(table.parentElement?.className).toMatch(/\boverflow-x-auto\b/)
    expect(screen.getByText(cell)).toBeInTheDocument()
    expect(document.body.textContent).not.toMatch(/fofa|body=|FatalError/i)
  })
})

function fireCopyEvent() {
  const ev = new Event("copy", { bubbles: true, cancelable: true })
  Object.defineProperty(ev, "clipboardData", {
    value: { setData: vi.fn() },
  })
  document.dispatchEvent(ev)
}
