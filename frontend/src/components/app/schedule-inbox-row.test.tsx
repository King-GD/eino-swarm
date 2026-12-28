import { render, screen, within } from "@testing-library/react"
import { expect, it, vi } from "vitest"

import { ScheduleTableRow } from "./schedule-inbox-row"
import type { Schedule } from "@/lib/types"

const nowMs = Date.parse("2099-11-30T10:00:00Z")
const row: Schedule = {
  id: "sch_1", title: "Periodic check", prompt: "Review the current state.",
  kind: "standalone", thread_id: "", origin_thread_id: "", project_id: "",
  provider_id: "", model: "", delay_s: 0, every_s: 0, cron: "10 0 * * *",
  run_count: 0, max_runs: 0, status: "active", next_run_at: "2099-11-30T16:10:00Z",
  created_by: "human", created_at: "", updated_at: "",
}

function renderRow(status: string) {
  render(<table><tbody>
    <ScheduleTableRow row={{ ...row, status }} nowMs={nowMs} timeZone="Asia/Shanghai"
      restoring={false} running={false} changing={false}
      onToggle={vi.fn()} onOpen={vi.fn()} onRun={vi.fn()} onEdit={vi.fn()} onDelete={vi.fn()}
    />
  </tbody></table>)
  return within(screen.getByTestId("schedule-row"))
}

it("shows the plan and next run in separate cells using the engine's calendar", () => {
  const view = renderRow("active")
  expect(view.getByTestId("schedule-plan")).toHaveTextContent("Daily 00:10")
  expect(view.getByTestId("schedule-next-run")).toHaveTextContent("Tomorrow 00:10")
  expect(view.getByText("Enabled", { exact: true })).toBeVisible()
})

it.each([
  ["paused", "Paused", "Paused"],
  ["done", "Done", "Completed"],
])("shows current status in place of an old next run when %s", (status, nextRun, label) => {
  const view = renderRow(status)
  expect(view.getByTestId("schedule-next-run")).toHaveTextContent(nextRun)
  expect(view.getAllByText(label, { exact: true }).at(-1)).toBeVisible()
  expect(view.getByRole("switch")).not.toBeChecked()
})
