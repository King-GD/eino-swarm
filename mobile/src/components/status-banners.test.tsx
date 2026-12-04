import { render, screen, within } from "@testing-library/react"
import { describe, expect, it } from "vitest"

import { setLocale } from "@/lib/i18n"
import { ScheduleBanner } from "./status-banners"

describe("ScheduleBanner", () => {
  it.each([
    { locale: "en", lastLabel: "Last check", nextLabel: "Next check" },
    { locale: "zh", lastLabel: "上次检查", nextLabel: "下次检查" },
  ] as const)("shows newly completed checks on the wait banner in $locale", ({ locale, lastLabel, nextLabel }) => {
    setLocale(locale)
    const previousDue = "2026-09-21T02:00:00Z"
    const lastRun = "2026-09-21T01:55:03Z"
    const nextDue = "2026-09-21T02:00:03Z"
    const detail = { id: "t1", title: "Check", waiting: true, wake: { id: "sch_1", next_run_at: previousDue } }
    const { rerender } = render(<ScheduleBanner detail={detail} />)
    const banner = within(screen.getByTestId("schedule-banner"))
    expect(banner.getByText(`${nextLabel} ${new Date(previousDue).toLocaleString()}`)).toBeVisible()
    expect(banner.queryByText(new RegExp(lastLabel))).not.toBeInTheDocument()

    rerender(<ScheduleBanner detail={{ ...detail, wake: { ...detail.wake, last_run_at: lastRun, next_run_at: nextDue } }} />)
    expect(banner.getByText(`${lastLabel} ${new Date(lastRun).toLocaleString()}`)).toHaveAttribute("datetime", lastRun)
    expect(banner.getByText(`${nextLabel} ${new Date(nextDue).toLocaleString()}`)).toHaveAttribute("datetime", nextDue)
  })
})
