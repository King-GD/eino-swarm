import { fireEvent, render, screen } from "@testing-library/react"
import { afterEach, describe, expect, it, vi } from "vitest"

import { emptyTranscript } from "@/lib/transcript"
import { useApp } from "@/store/app"

import { NextStepChips } from "./next-step-chips"

const items = [
  "Check the remaining assumptions",
  "Export the asset inventory",
  "Re-run the two failed panels",
]

function seed(patch: Record<string, unknown> = {}) {
  useApp.setState({
    transcript: emptyTranscript(),
    status: { running: false } as never,
    send: vi.fn(async () => true) as never,
    setGoal: vi.fn(async () => true) as never,
    setPlan: vi.fn(async () => true) as never,
    compactThread: vi.fn(async () => {}) as never,
    ...patch,
  } as never)
}

afterEach(() => {
  useApp.setState({ transcript: emptyTranscript(), meta: undefined, status: {} as never })
})

describe("NextStepChips", () => {
  it("sends the clicked suggestion instead of filling the composer", () => {
    const send = vi.fn(async () => true)
    seed({ transcript: { ...emptyTranscript(), prediction: { items, text: items[0], turnId: "tn_1" } }, send })
    render(<NextStepChips turnId="tn_1" />)
    expect(screen.getAllByRole("button")).toHaveLength(3)
    fireEvent.click(screen.getByText(items[1]))
    expect(send).toHaveBeenCalledWith(items[1], undefined, { deliveryMode: "queue" })
    expect(screen.queryByTestId("next-step-chips-loading")).toBeNull()
  })

  it("dispatches command-shaped suggestions like the composer does", () => {
    const send = vi.fn(async () => true)
    const setGoal = vi.fn(async () => true)
    const setPlan = vi.fn(async () => true)
    const commands = ["/goal keep the inventory current", "/plan split the export", "/image a status diagram"]
    seed({
      transcript: { ...emptyTranscript(), prediction: { items: commands, text: commands[0], turnId: "tn_1" } },
      send, setGoal, setPlan,
    })
    const { rerender } = render(<NextStepChips turnId="tn_1" />)
    fireEvent.click(screen.getByText(commands[0]))
    expect(setGoal).toHaveBeenCalledWith("keep the inventory current")
    expect(send).not.toHaveBeenCalled()
    rerender(<NextStepChips key="plan" turnId="tn_1" />)
    fireEvent.click(screen.getByText(commands[1]))
    expect(setPlan).toHaveBeenCalledWith("split the export")
    rerender(<NextStepChips key="image" turnId="tn_1" />)
    fireEvent.click(screen.getByText(commands[2]))
    expect(send).toHaveBeenCalledWith(commands[2])
  })

  it("leaves an older turn's answer without a row", () => {
    seed({ transcript: { ...emptyTranscript(), prediction: { items, text: items[0], turnId: "tn_2" } } })
    render(<NextStepChips turnId="tn_1" />)
    expect(screen.queryByTestId("next-step-chips")).toBeNull()
    expect(screen.queryByTestId("next-step-chips-loading")).toBeNull()
  })

  it("keeps a placeholder while the suggestion is still being generated", () => {
    seed({ transcript: { ...emptyTranscript(), predictingTurn: "tn_1" } })
    render(<NextStepChips turnId="tn_1" />)
    expect(screen.getByTestId("next-step-chips-loading")).toBeVisible()
    expect(screen.queryByTestId("next-step-chips")).toBeNull()
  })

  it("stops offering suggestions once the turn is no longer idle", () => {
    const running = { ...emptyTranscript(), prediction: { items, text: items[0], turnId: "tn_1" } }
    seed({ transcript: running, status: { running: true } as never })
    render(<NextStepChips turnId="tn_1" />)
    expect(screen.queryByTestId("next-step-chips")).toBeNull()
  })

  it("shows nothing when the feature is switched off", () => {
    seed({
      transcript: { ...emptyTranscript(), prediction: { items, text: items[0], turnId: "tn_1" } },
      meta: { swarm: { composer_predictions: false } } as never,
    })
    render(<NextStepChips turnId="tn_1" />)
    expect(screen.queryByTestId("next-step-chips")).toBeNull()
  })
})
