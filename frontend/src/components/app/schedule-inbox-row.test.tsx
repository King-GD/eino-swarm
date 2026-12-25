import { render, screen } from "@testing-library/react"
import { describe, expect, it, vi } from "vitest"

import { t, type MessageKey, type Vars } from "@/lib/i18n"
import type { Meta, Schedule } from "@/lib/types"
import { useApp } from "@/store/app"
import { ScheduleInboxRow, scheduleMetaLine } from "./schedule-inbox-row"

function wait(partial: Partial<Schedule> = {}): Schedule {
  return {
    id: "sch_1",
    kind: "standalone",
    origin_thread_id: "",
    thread_id: "",
    project_id: "",
    provider_id: "",
    model: "",
    title: "wake",
    prompt: "Continue the wait.",
    delay_s: 0,
    every_s: 60,
    cron: "",
    status: "active",
    next_run_at: "2026-09-21T06:00:00.000Z",
    run_count: 1,
    max_runs: 0,
    created_by: "human",
    created_at: "2026-09-19T00:00:00.000Z",
    updated_at: "2026-09-19T00:00:00.000Z",
    ...partial,
  }
}

function tr(key: MessageKey, vars?: Vars) {
  return t("en", key, vars)
}

describe("ScheduleInboxRow", () => {
  it("displays the next run in the timezone advertised by the engine", () => {
    const { locale, meta } = useApp.getState()
    useApp.setState({ locale: "en", meta: { timezone: "Asia/Shanghai" } as Meta })
    try {
      const row = wait({ cron: "10 0 * * *", every_s: 0, next_run_at: "2099-11-30T16:10:00Z" })
      render(<ScheduleInboxRow row={row} runs={[]} onSelect={vi.fn()} onOpenFindings={vi.fn()} />)
      expect(screen.getByText("Dec 1 00:10 · Daily 00:10")).toBeVisible()
    } finally {
      useApp.setState({ locale, meta })
    }
  })

  it("shows the last check alongside the next run and cadence once the wait has run", () => {
    const actions = { onSelect: vi.fn(), onOpenFindings: vi.fn() }
    const row = wait({ next_run_at: "2099-09-21T06:00:00.000Z", run_count: 0 })
    const nextTime = new Date(row.next_run_at).toLocaleTimeString(undefined, {
      hour: "2-digit",
      hourCycle: "h23",
      minute: "2-digit",
    })
    const { rerender } = render(<ScheduleInboxRow row={row} runs={[]} {...actions} />)
    expect(screen.queryByTestId("schedule-last")).not.toBeInTheDocument()
    expect(screen.getByText(/Every 1 minute/)).toHaveTextContent(nextTime)

    const last = "2099-09-21T05:00:17.000Z"
    rerender(<ScheduleInboxRow row={{ ...row, last_run_at: last, run_count: 1 }} runs={[]} {...actions} />)
    expect(screen.getByTestId("schedule-last")).toHaveAttribute("datetime", last)
    expect(screen.getByTestId("schedule-last")).toHaveTextContent(
      `Last check ${new Date(last).toLocaleString()}`,
    )
    expect(screen.getByText(/Every 1 minute/)).toHaveTextContent(nextTime)
  })
})

describe("scheduleMetaLine", () => {
  const now = Date.parse("2026-09-21T05:00:00.000Z")

  it("puts the clock ahead of the cadence the way the list row paints them", () => {
    expect(scheduleMetaLine(wait(), tr, now)).toMatch(/^Today .+ · Every 1 minute$/)
    expect(scheduleMetaLine(wait({ every_s: 45 }), tr, now)).toMatch(/^Today .+ · Every 45 seconds$/)
    const tomorrow = new Date(now)
    tomorrow.setDate(tomorrow.getDate() + 1)
    expect(
      scheduleMetaLine(wait({ next_run_at: tomorrow.toISOString() }), tr, now),
    ).toMatch(/^Tomorrow .+ · Every 1 minute$/)
    expect(
      scheduleMetaLine(
        wait({ every_s: 0, delay_s: 120, next_run_at: "2026-09-21T04:00:00.000Z" }),
        tr,
        now,
      ),
    ).toBe("Next run now · In 2 minutes")
    expect(
      scheduleMetaLine(wait({ every_s: 0, delay_s: 0, cron: "0 * * * *" }), tr, now),
    ).toMatch(/^Today .+ · 0 \* \* \* \*$/)
    expect(scheduleMetaLine(wait({ next_run_at: "" }), tr, now)).toBe("Every 1 minute")
    expect(JSON.stringify(scheduleMetaLine(wait(), tr, now))).not.toMatch(/CI|deploy|GitHub/)
  })

  it.each([
    ["paused", "Paused"],
    ["done", "Done"],
    ["cancelled", "Cancelled"],
  ])("shows %s instead of an expired next run", (status, label) => {
    expect(
      scheduleMetaLine(
        wait({ status, next_run_at: "2026-09-21T04:00:00.000Z" }),
        tr,
        now,
      ),
    ).toBe(`${label} · Every 1 minute`)
    expect(
      scheduleMetaLine(wait({ status, next_run_at: "", every_s: 0 }), tr, now),
    ).toBe(label)
  })
})
