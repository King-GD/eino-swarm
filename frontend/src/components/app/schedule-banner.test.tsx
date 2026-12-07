import { act, fireEvent, render, screen } from "@testing-library/react"
import { beforeEach, describe, expect, it, vi } from "vitest"

import { ScheduleBanner } from "./schedule-banner"
import type { Schedule } from "@/lib/types"
import { useApp } from "@/store/app"

function wake(partial: Partial<Schedule> = {}): Schedule {
  return {
    id: "sch_1",
    kind: "thread",
    origin_thread_id: "th_1",
    thread_id: "th_1",
    project_id: "",
    provider_id: "",
    model: "",
    title: "Periodic check",
    prompt: "Continue the wait.",
    delay_s: 0,
    every_s: 60,
    cron: "",
    status: "active",
    next_run_at: "2026-09-19T12:00:00.000Z",
    run_count: 0,
    max_runs: 0,
    created_by: "manager",
    created_at: "2026-09-19T00:00:00.000Z",
    updated_at: "2026-09-19T00:00:00.000Z",
    ...partial,
  }
}

describe("ScheduleBanner", () => {
  beforeEach(() => {
    act(() => {
      useApp.setState({ status: { running: false } })
    })
  })

  it("renders for an active wake and cancel calls delete", () => {
    const onCancel = vi.fn()
    render(<ScheduleBanner wake={wake()} onCancel={onCancel} onRunNow={vi.fn()} />)
    expect(screen.getByTestId("schedule-banner")).toBeInTheDocument()
    expect(screen.getByTestId("wait-mark")).toHaveAttribute("aria-label", "waiting")
    expect(screen.getByTestId("schedule-next").textContent?.length).toBeGreaterThan(0)
    fireEvent.click(screen.getByRole("button", { name: "Cancel wait" }))
    expect(onCancel).toHaveBeenCalled()
  })

  it("shows both timestamps once the wait has run", () => {
    const next = "2026-09-19T12:00:00.000Z"
    const { rerender } = render(<ScheduleBanner wake={wake({ next_run_at: next })} />)
    expect(screen.queryByTestId("schedule-last")).not.toBeInTheDocument()
    expect(screen.getByTestId("schedule-next")).toHaveTextContent(new Date(next).toLocaleString())

    const last = "2026-09-19T12:00:11.000Z"
    const following = "2026-09-19T12:01:11.000Z"
    rerender(<ScheduleBanner wake={wake({ last_run_at: last, next_run_at: following, run_count: 1 })} />)
    expect(screen.getByTestId("schedule-last")).toHaveAttribute("datetime", last)
    expect(screen.getByTestId("schedule-last")).toHaveTextContent(
      `Last check ${new Date(last).toLocaleString()}`,
    )
    expect(screen.getByTestId("schedule-next")).toHaveTextContent(new Date(following).toLocaleString())
  })

  it("keeps named Run now / Cancel wait as icon controls", () => {
    const onRunNow = vi.fn()
    render(<ScheduleBanner wake={wake()} onCancel={vi.fn()} onRunNow={onRunNow} />)
    fireEvent.click(screen.getByRole("button", { name: "Run now" }))
    expect(onRunNow).toHaveBeenCalled()
    expect(screen.getByRole("button", { name: "Cancel wait" })).toBeInTheDocument()
    expect(screen.getByTestId("schedule-banner").className).toContain("bg-background")
  })

  it("hides when there is no active thread wake", () => {
    const { container: empty } = render(<ScheduleBanner onCancel={vi.fn()} />)
    expect(empty).toBeEmptyDOMElement()
    const { container: paused } = render(
      <ScheduleBanner wake={wake({ status: "paused" })} onCancel={vi.fn()} />,
    )
    expect(paused).toBeEmptyDOMElement()
    const { container: job } = render(
      <ScheduleBanner wake={wake({ kind: "standalone" })} onCancel={vi.fn()} />,
    )
    expect(job).toBeEmptyDOMElement()
  })

  it("hides while the conversation is working", () => {
    act(() => {
      useApp.setState({ status: { running: true } })
    })
    const { container } = render(
      <ScheduleBanner wake={wake()} onCancel={vi.fn()} onRunNow={vi.fn()} />,
    )
    expect(container).toBeEmptyDOMElement()
  })

  it("shows the prompt when the title is empty", () => {
    render(
      <ScheduleBanner
        wake={wake({ title: "" })}
        onCancel={vi.fn()}
        onRunNow={vi.fn()}
      />,
    )
    expect(screen.getByTestId("schedule-prompt")).toHaveTextContent("Continue the wait.")
  })
})
