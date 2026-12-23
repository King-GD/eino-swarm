import { fireEvent, render, screen, waitFor } from "@testing-library/react"
import { beforeEach, describe, expect, it, vi } from "vitest"

import { AskCardView } from "./ask-card"
import type { AskCard } from "@/lib/transcript-ask"

const answerAsk = vi.fn(async () => undefined)

vi.mock("@/store/app", async (importOriginal) => {
  const actual = await importOriginal<typeof import("@/store/app")>()
  const useApp = Object.assign(
    (sel: (s: { answerAsk: typeof answerAsk } & Record<string, unknown>) => unknown) =>
      sel({ ...actual.useApp.getState(), answerAsk }),
    actual.useApp,
  )
  return { ...actual, useApp }
})

function card(partial: Partial<AskCard> = {}): AskCard {
  return {
    callId: "tc_1",
    pending: true,
    questions: [
      {
        id: "approach",
        prompt: "Which approach should this work take?",
        options: [
          { id: "safer", label: "Prefer the safer path" },
          { id: "faster", label: "Prefer the faster path" },
          { id: "other", label: "Other" },
        ],
      },
    ],
    ...partial,
  }
}

describe("AskCardView", () => {
  beforeEach(() => {
    answerAsk.mockClear()
  })

  it("formats the question and choice without nested controls or changing the submitted value", async () => {
    const label = "**First**"
    const questions = [{ id: "q", prompt: "## Choose", options: [
      { id: "a", label, description: "Use `one` [reference](https://example.invalid)" },
      { id: "b", label: "Second" },
    ] }]
    render(<AskCardView card={card({ questions })} />)
    expect(screen.getByRole("heading")).toHaveTextContent("Choose")
    const choice = screen.getByText("First").closest("button")!
    expect(choice.querySelector("strong")).toHaveTextContent("First")
    expect(choice.querySelector("code")).toHaveTextContent("one")
    expect(choice.querySelector("a, button, input")).toBeNull()
    fireEvent.click(choice)
    fireEvent.click(screen.getByTestId("ask-submit"))
    await waitFor(() => expect(answerAsk).toHaveBeenCalledWith("tc_1", { q: { answers: [label] } }, undefined))
  })

  it("posts the chosen label after Submit", async () => {
    render(<AskCardView card={card()} turnId="original-turn" />)
    expect(screen.getByTestId("ask-card").textContent).toContain("Your answer needed")
    expect(screen.getByTestId("ask-card").textContent).toContain("Pick an option to continue.")
    expect(screen.getByTestId("ask-mark")).toHaveAttribute("aria-label", "needs your answer")
    expect(screen.getByTestId("ask-submit")).toBeDisabled()
    fireEvent.click(screen.getByTestId("ask-option-safer"))
    expect(answerAsk).not.toHaveBeenCalled()
    fireEvent.submit(screen.getByTestId("ask-card").querySelector("form")!)
    await waitFor(() =>
      expect(answerAsk).toHaveBeenCalledWith("tc_1", {
        approach: { answers: ["Prefer the safer path"] },
      }, "original-turn"),
    )
  })

  it("lets a digit pick the matching row", async () => {
    render(<AskCardView card={card()} />)
    fireEvent.keyDown(screen.getByRole("radiogroup"), { key: "Tab" })
    expect(screen.getByTestId("ask-submit")).toBeDisabled()
    fireEvent.keyDown(screen.getByRole("radiogroup"), { key: "2" })
    fireEvent.click(screen.getByTestId("ask-submit"))
    await waitFor(() =>
      expect(answerAsk).toHaveBeenCalledWith("tc_1", {
        approach: { answers: ["Prefer the faster path"] },
      }, undefined),
    )
  })

  it("keeps Other closed until that row is chosen", async () => {
    render(<AskCardView card={card()} />)
    expect(screen.queryByTestId("ask-other-approach")).toBeNull()
    fireEvent.click(screen.getByTestId("ask-option-other"))
    expect(screen.getByTestId("ask-other-approach")).toBeTruthy()
    fireEvent.click(screen.getByTestId("ask-submit"))
    expect(answerAsk).not.toHaveBeenCalled()
    fireEvent.change(screen.getByTestId("ask-other-approach"), {
      target: { value: "a different path" },
    })
    fireEvent.click(screen.getByTestId("ask-submit"))
    await waitFor(() =>
      expect(answerAsk).toHaveBeenCalledWith("tc_1", {
        approach: { answers: ["a different path"] },
      }, undefined),
    )
  })

  it("spans the conversation column instead of a dialog width", () => {
    render(<AskCardView card={card()} />)
    const el = screen.getByTestId("ask-card")
    const classes = el.className.split(/\s+/)
    expect(classes).toContain("w-full")
    // max-w-lg is the modal default; a cap here leaves a gutter beside the
    // rest of the transcript. The column already has --content-max.
    expect(classes.some((c) => c.startsWith("max-w-"))).toBe(false)
  })

  it("paints a pending card as a call to act, not a working pulse", () => {
    render(<AskCardView card={card()} />)
    const el = screen.getByTestId("ask-card")
    // The ask colour rims the card unless a palette keeps it to the heading.
    expect(el).toHaveClass("border-[var(--ask-card-border,hsl(var(--ask)))]")
    expect(el).not.toHaveClass("animate-ask-ring")
    const mark = screen.getByTestId("ask-mark")
    expect(mark).toBeTruthy()
    expect(mark.querySelector(".animate-ping")).toBeNull()
  })

  it("keeps choice formatting and literal typed answers paired with their prompts", () => {
    const label = "**First**"
    const typed = "Use **both**.\nKeep `original`."
    const options = [{ id: "a", label }, { id: "b", label: "Second" }]
    render(<AskCardView card={card({
      pending: false,
      questions: [{ id: "q", prompt: "Which?", options }, { id: "r", prompt: "How?", options }],
      answers: { r: typed, q: label },
    })} />)
    const rows = screen.getByTestId("ask-card").querySelectorAll("dl > div")
    expect(rows).toHaveLength(2)
    expect(rows[0].querySelector("dt")).toHaveTextContent("Which?")
    expect(rows[0].querySelector("dd strong")).toHaveTextContent("First")
    expect(rows[1].querySelector("dt")).toHaveTextContent("How?")
    expect(rows[1].querySelector("dd")?.textContent).toBe(typed)
  })

  it("shows the settled answer instead of buttons", () => {
    render(
      <AskCardView
        card={card({
          pending: false,
          answers: { approach: "Prefer the safer path" },
        })}
      />,
    )
    expect(screen.queryByTestId("ask-option-safer")).toBeNull()
    expect(screen.getByTestId("ask-card").textContent).toContain(
      "Prefer the safer path",
    )
    expect(screen.getByTestId("ask-card").textContent).toContain("Answered")
    expect(screen.queryByTestId("ask-mark")).toBeNull()
    expect(screen.getByTestId("ask-card")).not.toHaveClass("animate-ask-ring")
  })
})
