import { fireEvent, render, screen, waitFor } from "@testing-library/react"
import { beforeEach, describe, expect, it, vi } from "vitest"

import { localTimeZoneLabel } from "@/lib/schedule-plan"
import type { Meta, Schedule } from "@/lib/types"
import { useApp } from "@/store/app"
import { ScheduleFormDialog } from "./schedule-form-dialog"

function schedule(fields: Partial<Schedule> = {}): Schedule {
  return {
    id: "sch_edit", kind: "standalone", origin_thread_id: "", thread_id: "", project_id: "",
    provider_id: "", model: "", title: "Generated name", prompt: "Inspect the state.",
    cron: "0 9 * * *", every_s: 0, delay_s: 0, status: "active", next_run_at: "",
    run_count: 0, max_runs: 0, created_by: "human", created_at: "", updated_at: "", ...fields,
  }
}

beforeEach(() => useApp.setState({ locale: "en", meta: undefined }))

describe("ScheduleFormDialog", () => {
  it("focuses the prompt, refuses whitespace and invalid cadence, and submits the daily preset", async () => {
    const onCreate = vi.fn().mockResolvedValue(true)
    const onOpenChange = vi.fn()
    render(<ScheduleFormDialog open mode="create" onCreate={onCreate} onUpdate={vi.fn()} onOpenChange={onOpenChange} />)
    const prompt = screen.getByRole("textbox", { name: "Task" })
    const primary = screen.getByRole("button", { name: "Confirm" })
    const time = screen.getByLabelText("Time")
    expect(prompt).toHaveFocus()
    expect(primary).toBeDisabled()
    expect(time).toHaveValue("09:00")
    fireEvent.change(prompt, { target: { value: "   " } })
    expect(primary).toBeDisabled()
    fireEvent.change(prompt, { target: { value: " Inspect the state. " } })
    fireEvent.change(time, { target: { value: "" } })
    expect(primary).toBeDisabled()
    fireEvent.change(time, { target: { value: "23:59" } })
    fireEvent.click(primary)
    await waitFor(() => expect(onOpenChange).toHaveBeenCalledWith(false))
    expect(onCreate).toHaveBeenCalledExactlyOnceWith({ kind: "standalone", prompt: "Inspect the state.", cron: "59 23 * * *" })
  })

  it("lets desktop and web users pick hour and minute from the floating time popover", async () => {
    const onCreate = vi.fn().mockResolvedValue(true)
    const onOpenChange = vi.fn()
    render(<ScheduleFormDialog open mode="create" onCreate={onCreate} onUpdate={vi.fn()} onOpenChange={onOpenChange} />)
    fireEvent.change(screen.getByLabelText("Task"), { target: { value: "Check build health." } })
    fireEvent.click(screen.getByTestId("schedule-time-trigger"))
    const popover = await screen.findByTestId("schedule-time-popover")
    fireEvent.click(popover.querySelector('[data-time-hour="14"]')!)
    fireEvent.click(popover.querySelector('[data-time-minute="35"]')!)
    expect(screen.getByLabelText("Time")).toHaveValue("14:35")
    fireEvent.click(screen.getByRole("button", { name: "Confirm" }))
    await waitFor(() => expect(onOpenChange).toHaveBeenCalledWith(false))
    expect(onCreate).toHaveBeenCalledExactlyOnceWith({ kind: "standalone", prompt: "Check build health.", cron: "35 14 * * *" })
  })

  it("dismisses the time picker before the task editor without losing the draft", async () => {
    const close = vi.fn()
    render(<ScheduleFormDialog open mode="create" onCreate={vi.fn()} onUpdate={vi.fn()} onOpenChange={close} />)
    fireEvent.change(screen.getByLabelText("Task"), { target: { value: "Keep draft" } })
    fireEvent.click(screen.getByTestId("schedule-time-trigger"))
    fireEvent.keyDown(await screen.findByTestId("schedule-time-popover"), { key: "Escape" })
    await waitFor(() => expect(screen.queryByTestId("schedule-time-popover")).toBeNull())
    expect(close).not.toHaveBeenCalled()
    expect(screen.getByLabelText("Task")).toHaveValue("Keep draft")
    fireEvent.keyDown(screen.getByLabelText("Task"), { key: "Escape" })
    expect(close).toHaveBeenCalledExactlyOnceWith(false)
  })

  it("describes the cron clock in the engine timezone, with a fallback for older engines", () => {
    const browserLabel = localTimeZoneLabel("en")
    const zone = browserLabel === localTimeZoneLabel("en", "UTC") ? "America/New_York" : "UTC"
    const engineLabel = localTimeZoneLabel("en", zone)
    const props = { open: true, mode: "create" as const, onCreate: vi.fn(), onUpdate: vi.fn(), onOpenChange: vi.fn() }
    useApp.setState({ meta: { timezone: zone } as Meta })
    const view = render(<ScheduleFormDialog {...props} />)
    const time = screen.getByLabelText("Time")
    expect(time).toHaveAccessibleDescription(engineLabel)
    expect(time).not.toHaveAccessibleDescription(browserLabel)
    view.unmount()

    useApp.setState({ meta: undefined })
    render(<ScheduleFormDialog {...props} />)
    expect(screen.getByLabelText("Time")).toHaveAccessibleDescription(browserLabel)
  })

  it("retains an arbitrary cron and the edited prompt after refusal, then closes on acknowledgement", async () => {
    const onUpdate = vi.fn().mockResolvedValueOnce(false).mockResolvedValueOnce(true)
    const onOpenChange = vi.fn()
    render(
      <ScheduleFormDialog open mode="edit" schedule={schedule({ cron: "*/20 7,9 * * *" })}
        onCreate={vi.fn()} onUpdate={onUpdate} onOpenChange={onOpenChange} />,
    )
    expect(screen.getByRole("combobox", { name: "Repeat" })).toHaveTextContent("Custom Cron")
    const primary = screen.getByRole("button", { name: "Save changes" })
    const cron = screen.getByRole("textbox", { name: "Cron" })
    const prompt = screen.getByRole("textbox", { name: "Task" })
    expect(primary).toBeDisabled()
    fireEvent.change(prompt, { target: { value: "  " } })
    expect(primary).toBeDisabled()
    fireEvent.change(prompt, { target: { value: " Inspect the next state. " } })
    fireEvent.change(cron, { target: { value: "*/20 7,9 * *" } })
    expect(primary).toBeDisabled()
    fireEvent.change(cron, { target: { value: "*/20 7,9 * * *" } })
    fireEvent.click(primary)
    await screen.findByRole("alert")
    expect(onOpenChange).not.toHaveBeenCalled()
    expect(prompt).toHaveValue(" Inspect the next state. ")
    expect(cron).toHaveValue("*/20 7,9 * * *")
    fireEvent.click(primary)
    await waitFor(() => expect(onOpenChange).toHaveBeenCalledWith(false))
    expect(onUpdate.mock.calls).toEqual([
      ["sch_edit", { prompt: "Inspect the next state." }],
      ["sch_edit", { prompt: "Inspect the next state." }],
    ])
  })

  it.each(["*/20\u00857,9 * * *", "0 9 * * Mon"])(
    "allows prompt-only edits without rescheduling stored cron %j",
    async (storedCron) => {
      const onUpdate = vi.fn().mockResolvedValue(true)
      const onOpenChange = vi.fn()
      render(
        <ScheduleFormDialog open mode="edit" schedule={schedule({ cron: storedCron })}
          onCreate={vi.fn()} onUpdate={onUpdate} onOpenChange={onOpenChange} />,
      )
      const primary = screen.getByRole("button", { name: "Save changes" })
      const cron = screen.getByRole("textbox", { name: "Cron" })
      expect(cron).toHaveValue(storedCron)
      expect(primary).toBeDisabled()
      fireEvent.change(screen.getByRole("textbox", { name: "Task" }), { target: { value: "  Updated instruction. " } })
      fireEvent.change(cron, { target: { value: "0 9 * * Tue" } })
      expect(primary).toBeDisabled()
      fireEvent.change(cron, { target: { value: storedCron } })
      expect(primary).toBeEnabled()
      fireEvent.click(primary)
      await waitFor(() => expect(onOpenChange).toHaveBeenCalledWith(false))
      expect(onUpdate).toHaveBeenCalledExactlyOnceWith("sch_edit", { prompt: "Updated instruction." })
    },
  )

  it("round-trips non-minute intervals and keeps the draft while disabled", () => {
    const props = {
      open: true, mode: "edit" as const, schedule: schedule({ cron: "", every_s: 75 }),
      onCreate: vi.fn(), onUpdate: vi.fn(), onOpenChange: vi.fn(),
    }
    const { rerender } = render(<ScheduleFormDialog {...props} />)
    expect(screen.getByRole("combobox", { name: "Unit" })).toHaveTextContent("seconds")
    expect(screen.getByRole("spinbutton", { name: "Interval" })).toHaveValue(75)
    fireEvent.change(screen.getByRole("spinbutton", { name: "Interval" }), { target: { value: "90" } })
    const primary = screen.getByRole("button", { name: "Save changes" })
    expect(primary).toBeEnabled()
    rerender(<ScheduleFormDialog {...props} disabled />)
    expect(primary).toBeDisabled()
    rerender(<ScheduleFormDialog {...props} />)
    expect(screen.getByRole("spinbutton", { name: "Interval" })).toHaveValue(90)
    expect(primary).toBeEnabled()
  })
})
