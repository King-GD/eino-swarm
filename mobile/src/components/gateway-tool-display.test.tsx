import { render, screen } from "@testing-library/react"
import { afterEach, expect, it } from "vitest"

import { getLocale, setLocale } from "@/lib/i18n"
import { applyEvent, type CompactBlock } from "@/lib/transcript"
import { ThreadLog } from "./thread-blocks"

const original = getLocale()
afterEach(() => setLocale(original))

function history(...calls: Record<string, unknown>[]) {
  const blocks = calls.reduce<CompactBlock[]>((rows, call, index) => applyEvent(rows, {
    thread_id: "thread", turn_id: "turn", kind: "builtin_tool", seq: index + 1, created_at: "",
    text: JSON.stringify({ type: "aigateway.tool", request_id: "request", id: String(index), status: "completed", ...call }),
  }), [])
  render(<ThreadLog blocks={blocks} />)
}

it("combines the paired tool name, public progress value and status and retains the failure", () => {
  setLocale("zh")
  history(
    { id: "a", tool_name: "检查记录", status: "started" },
    { id: "a", tool_name: "检查记录", arguments: '{"progress_message":"核对更新日期"}',
      status: "failed", error_code: "mcp_tool_error", error_message: "Invalid input" },
    { tool_name: "检查记录", arguments: '{"progress_message":"核对来源"}' },
  )
  expect(screen.getByText("检查记录 · 核对更新日期 · 失败")).toBeVisible()
  expect(screen.getByText("检查记录 · 核对来源 · 已完成")).toBeVisible()
  expect(screen.getByText("Invalid input")).toBeVisible()
  expect(screen.queryByText(/progress_message/)).toBeNull()
})

it("uses only configured parameters for known aliases and preserves expanded public input", () => {
  setLocale("en")
  const raw = '{"id":9007199254740993,"limit":2}'
  history(
    { tool_name: "data_005", message: "hidden", arguments: '{"value":"example.org","extra":"hidden"}' },
    { tool_name: "data_005", arguments: '{"extra":"hidden"}' },
    { tool_name: "lookup", arguments: raw },
    { tool_name: "check", description: "Review", arguments: '{"active":true}' },
  )
  expect(screen.getByText("Check ICP filing information · Query ICP filing information for example.org · Completed")).toBeVisible()
  expect(screen.getByText("Check ICP filing information · Completed")).toBeVisible()
  expect(screen.getByText("check · Review · active: true · Completed")).toBeVisible()
  expect(screen.queryByText(/hidden|data_005/)).toBeNull()
  expect(screen.getByText("Tool input").closest("details")).not.toHaveAttribute("open")
  expect(screen.getByText(raw)).toBeInTheDocument()
})
