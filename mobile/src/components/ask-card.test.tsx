import { fireEvent, render, screen, waitFor } from "@testing-library/react"
import { describe, expect, it, vi } from "vitest"

import { AskCard } from "./ask-card"
import { parseAskToolArgs } from "@/lib/ask"
import { getLocale, setLocale } from "@/lib/i18n"

describe("AskCard", () => {
  it("formats the question and choice without nested controls or changing the submitted value", async () => {
    const label = "**First**"
    const questions = [{ id: "q", prompt: "## Choose", options: [
      { id: "a", label, description: "Use `one` [reference](https://example.invalid)" },
      { id: "b", label: "Second" },
    ] }]
    const onSubmit = vi.fn()
    render(<AskCard questions={questions} onSubmit={onSubmit} />)
    expect(screen.getByRole("heading")).toHaveTextContent("Choose")
    const choice = screen.getByText("First").closest("button")!
    expect(choice.querySelector("strong")).toHaveTextContent("First")
    expect(choice.querySelector("code")).toHaveTextContent("one")
    expect(choice.querySelector("a, button, input")).toBeNull()
    fireEvent.click(choice)
    fireEvent.click(screen.getByTestId("ask-submit"))
    await waitFor(() => expect(onSubmit).toHaveBeenCalledWith({ q: { answers: [label] } }))
  })

  it("shows and submits label-only options from the model", async () => {
    const onSubmit = vi.fn()
    const questions = parseAskToolArgs(JSON.stringify({ questions: [{
      id: "approach", prompt: "Choose an approach", options: [
        { label: "First choice" }, { label: "中文选项" },
      ],
    }] }))!
    render(<AskCard questions={questions} onSubmit={onSubmit} />)
    fireEvent.click(screen.getByRole("button", { name: "中文选项" }))
    fireEvent.click(screen.getByTestId("ask-submit"))
    expect(onSubmit).toHaveBeenCalledWith({ approach: { answers: ["中文选项"] } })
    await screen.findByRole("status")
  })

  it("submits the picked option label", async () => {
    const onSubmit = vi.fn()
    const questions = parseAskToolArgs(
      '{"questions":[{"id":"q1","prompt":"Which?","options":[{"id":"a","label":"A"},{"id":"b","label":"B"}]}]}',
    )!
    render(<AskCard questions={questions} onSubmit={onSubmit} />)
    fireEvent.click(screen.getByRole("button", { name: "A" }))
    fireEvent.click(screen.getByTestId("ask-submit"))
    expect(onSubmit).toHaveBeenCalledWith({ q1: { answers: ["A"] } })
    await screen.findByRole("status")
  })

  it("shows the recommended first choice in Chinese and submits its original label", async () => {
    const previous = getLocale()
    setLocale("zh")
    try {
      const onSubmit = vi.fn()
      const questions = parseAskToolArgs(JSON.stringify({ questions: [{
        id: "q", prompt: "如何继续？", recommended_option_id: "review",
        options: [
          { id: "start", label: "直接开始" },
          { id: "review", label: "先检查", description: "可以先确认输入是否齐全。" },
        ],
      }] }))!
      render(<AskCard questions={questions} onSubmit={onSubmit} />)
      const first = screen.getAllByRole("button")[0]
      expect(first).toHaveTextContent("先检查（推荐）")
      expect(first).toHaveTextContent("可以先确认输入是否齐全。")
      expect(screen.getByTestId("ask-submit")).toBeDisabled()
      fireEvent.click(first)
      fireEvent.click(screen.getByTestId("ask-submit"))
      expect(onSubmit).toHaveBeenCalledWith({ q: { answers: ["先检查"] } })
      await screen.findByRole("status")
    } finally {
      setLocale(previous)
    }
  })

  it("keeps an Other draft and shows a failed submission before retrying", async () => {
    const onSubmit = vi.fn()
      .mockRejectedValueOnce(new Error("PC rejected the answer"))
      .mockResolvedValueOnce(undefined)
    const questions = parseAskToolArgs(JSON.stringify({ questions: [{
      id: "test-window", prompt: "When?", options: [
        { id: "now", label: "Now" }, { id: "later", label: "Later" },
      ],
    }] }))!
    render(<AskCard questions={questions} onSubmit={onSubmit} />)
    fireEvent.click(screen.getByRole("button", { name: "Other" }))
    fireEvent.change(screen.getByRole("textbox", { name: "Other" }), { target: { value: "After review" } })
    fireEvent.click(screen.getByTestId("ask-submit"))
    await screen.findByRole("alert")
    expect(screen.getByRole("alert")).toHaveTextContent("PC rejected the answer")
    expect(screen.getByRole("textbox", { name: "Other" })).toHaveValue("After review")
    fireEvent.click(screen.getByTestId("ask-submit"))
    await waitFor(() => expect(onSubmit).toHaveBeenCalledTimes(2))
    expect(screen.getByTestId("ask-submit")).toBeDisabled()
  })
})
