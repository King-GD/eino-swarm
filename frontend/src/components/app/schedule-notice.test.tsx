import { act, fireEvent, render, screen } from "@testing-library/react"
import { describe, expect, it, vi } from "vitest"

import { ScheduleNotice } from "./schedule-notice"
import { MANAGER_ID, emptyTranscript, reduceEvents, type Block } from "@/lib/transcript"
import { useApp } from "@/store/app"

function notice(partial: Partial<Block> = {}): Block {
  return {
    id: "n1",
    kind: "notice",
    agentId: "manager",
    text: "A wait is armed.",
    detail: "sch_ab12",
    turnId: "tn_1",
    seq: 1,
    at: "2026-01-01T00:00:00.000Z",
    ...partial,
  }
}

describe("ScheduleNotice", () => {
  it("cancels when detail is a schedule id", () => {
    const onCancel = vi.fn()
    render(<ScheduleNotice block={notice()} onCancel={onCancel} onRunNow={vi.fn()} />)
    expect(screen.getByTestId("schedule-notice").textContent).toMatch(/A wait is armed/)
    expect(screen.getByTestId("wait-mark")).toHaveAttribute("aria-label", "waiting")
    fireEvent.click(screen.getByRole("button", { name: "Cancel wait" }))
    expect(onCancel).toHaveBeenCalledWith("sch_ab12")
  })

  it("runs the wait now from the armed chip", () => {
    const onRunNow = vi.fn()
    render(<ScheduleNotice block={notice()} onCancel={vi.fn()} onRunNow={onRunNow} />)
    fireEvent.click(screen.getByRole("button", { name: "Run now" }))
    expect(onRunNow).toHaveBeenCalledWith("sch_ab12")
  })

  it("does not treat a cancelled notice as a briefing or a second cancel", () => {
    render(
      <ScheduleNotice
        block={notice({ text: "A wait was cancelled.", detail: "sch_ab12" })}
      />,
    )
    expect(screen.getByTestId("schedule-notice").textContent).toMatch(
      /A wait was cancelled/,
    )
    expect(screen.queryByRole("button", { name: "Cancel wait" })).toBeNull()
    expect(screen.queryByRole("button", { name: "Run now" })).toBeNull()
    expect(screen.queryByTestId("wait-mark")).toBeNull()
    expect(screen.queryByTestId("compact-briefing-open")).toBeNull()
  })

  it("drops Run now on a historical chip whose wait is no longer active", () => {
    useApp.setState({
      schedules: [
        {
          id: "sch_ab12",
          kind: "thread",
          origin_thread_id: "th_1",
          thread_id: "th_1",
          project_id: "",
          provider_id: "",
          model: "",
          title: "",
          prompt: "Continue the wait.",
          delay_s: 0,
          every_s: 60,
          cron: "",
          status: "done",
          last_run_at: "2026-09-19T11:59:00.000Z",
          next_run_at: "2026-09-19T12:00:00.000Z",
          run_count: 1,
          max_runs: 0,
          created_by: "manager",
          created_at: "2026-09-19T00:00:00.000Z",
          updated_at: "2026-09-19T00:00:00.000Z",
        },
      ],
    })
    render(<ScheduleNotice block={notice()} />)
    expect(screen.queryByRole("button", { name: "Run now" })).toBeNull()
    expect(screen.queryByRole("button", { name: "Cancel wait" })).toBeNull()
    expect(screen.queryByTestId("schedule-last")).not.toBeInTheDocument()
  })

  it("shows the stored prompt and refreshes the check times on an armed chip", () => {
    useApp.setState({
      schedules: [
        {
          id: "sch_ab12",
          kind: "thread",
          origin_thread_id: "th_1",
          thread_id: "th_1",
          project_id: "",
          provider_id: "",
          model: "",
          title: "",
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
        },
      ],
    })
    render(<ScheduleNotice block={notice()} />)
    expect(screen.getByTestId("schedule-prompt")).toHaveTextContent("Continue the wait.")
    expect(screen.getByTestId("schedule-next")).toHaveTextContent(
      `Next check ${new Date("2026-09-19T12:00:00.000Z").toLocaleString()}`,
    )
    expect(screen.queryByTestId("schedule-last")).not.toBeInTheDocument()

    const last = "2026-09-19T12:00:04.000Z"
    const next = "2026-09-19T12:01:04.000Z"
    act(() => {
      useApp.setState(({ schedules }) => ({
        schedules: schedules.map((row) => ({
          ...row,
          last_run_at: last,
          next_run_at: next,
          run_count: 1,
        })),
      }))
    })
    expect(screen.getByTestId("schedule-last")).toHaveAttribute("datetime", last)
    expect(screen.getByTestId("schedule-last")).toHaveTextContent(
      `Last check ${new Date(last).toLocaleString()}`,
    )
    expect(screen.getByTestId("schedule-next")).toHaveTextContent(
      `Next check ${new Date(next).toLocaleString()}`,
    )
  })

  it("matches a padded schedule id to the stored wait", () => {
    useApp.setState({
      schedules: [
        {
          id: "sch_ab12",
          kind: "thread",
          origin_thread_id: "th_1",
          thread_id: "th_1",
          project_id: "",
          provider_id: "",
          model: "",
          title: "",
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
        },
      ],
    })
    render(<ScheduleNotice block={notice({ detail: "sch_ab12 " })} />)
    expect(screen.getByTestId("schedule-prompt")).toHaveTextContent("Continue the wait.")
  })

  it("renders a fired scheduled check as a compact timeline divider with its timestamp", () => {
    useApp.setState({ activeId: undefined, turns: [], threads: [], schedules: [] })
    render(
      <ScheduleNotice
        block={notice({
          text: "Scheduled check.",
          detail: undefined,
          scheduleFired: true,
          at: "2026-12-23T10:26:00.000Z",
        })}
      />,
    )
    const chip = screen.getByTestId("schedule-notice")
    expect(chip).toHaveAttribute("data-schedule-variant", "fired")
    expect(chip).toHaveTextContent("Scheduled check.")
    expect(screen.getByTestId("schedule-fired-at")).toHaveAttribute(
      "datetime",
      "2026-12-23T10:26:00.000Z",
    )
    expect(screen.queryByTestId("schedule-fired-prompt")).toBeNull()
    expect(screen.queryByRole("button", { name: "Run now" })).toBeNull()
  })

  it("renders the immutable prompt recorded on the schedule_fired event and never substitutes an edited schedule", () => {
    useApp.setState({
      activeId: "th_sched",
      turns: [
        {
          id: "tn_hist",
          thread_id: "th_sched",
          seq: 1,
          // Matches ListTurnOpenings, which blanks user_text on scheduled turns.
          user_text: "",
          final: "",
          provider_id: "p1",
          model: "m1",
          started_at: "2026-12-23T10:26:00.000Z",
          duration_ms: 1000,
          schedule_continue: true,
          status: "done",
        },
      ],
      threads: [
        {
          id: "th_sched",
          title: "Daily metrics",
          project_id: "",
          provider_id: "p1",
          reasoning_effort: "",
          archived: false,
          running: false,
          created_at: "2026-12-23T10:00:00.000Z",
          last_active_at: "2026-12-23T10:26:00.000Z",
          schedule_source: { schedule_id: "sch_daily" },
        },
      ],
      schedules: [
        {
          id: "sch_daily",
          kind: "standalone",
          origin_thread_id: "",
          thread_id: "",
          target_thread_id: "th_sched",
          project_id: "",
          provider_id: "",
          model: "",
          title: "Daily metrics",
          prompt: "Edited later prompt that must not replace historical runs.",
          delay_s: 0,
          every_s: 0,
          cron: "0 9 * * *",
          status: "active",
          next_run_at: "2026-12-24T01:00:00.000Z",
          run_count: 1,
          max_runs: 0,
          created_by: "user",
          created_at: "2026-12-23T10:00:00.000Z",
          updated_at: "2026-12-23T10:26:00.000Z",
        },
      ],
    })
    const state = reduceEvents(emptyTranscript(), [
      {
        thread_id: "th_sched",
        turn_id: "tn_hist",
        seq: 1,
        kind: "schedule_fired",
        agent_id: MANAGER_ID,
        text: "Scheduled check.",
        schedule_prompt: "Collect the daily metrics summary.",
        created_at: "2026-12-23T10:26:00.000Z",
      },
      {
        thread_id: "th_sched",
        turn_id: "tn_legacy",
        seq: 2,
        kind: "schedule_fired",
        agent_id: MANAGER_ID,
        text: "Scheduled check.",
        created_at: "2026-12-23T10:27:00.000Z",
      },
    ])
    const [recorded, legacy] = state.agents[MANAGER_ID].blocks
    const { rerender } = render(<ScheduleNotice block={recorded} />)
    expect(screen.getByTestId("schedule-fired-prompt")).toHaveTextContent(
      "Collect the daily metrics summary.",
    )
    expect(screen.getByTestId("schedule-notice").textContent).not.toMatch(/Edited later prompt/)

    // A legacy event with no recorded schedule_prompt must not substitute the edited schedule prompt.
    rerender(<ScheduleNotice block={legacy} />)
    expect(screen.queryByTestId("schedule-fired-prompt")).toBeNull()
    expect(screen.getByTestId("schedule-notice").textContent).not.toMatch(/Edited later prompt/)
  })
})
