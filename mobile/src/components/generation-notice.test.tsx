import { render, screen, waitFor } from "@testing-library/react"
import { afterEach, expect, it, vi } from "vitest"
import { ThreadLog } from "./thread-blocks"
import { getLocale, setLocale } from "@/lib/i18n"
import type { RemoteLink } from "@/lib/link"
import { applyEvent, type CompactBlock } from "@/lib/transcript"

const initialLocale = getLocale()
afterEach(() => setLocale(initialLocale))

function host(rpc: RemoteLink["rpc"] = vi.fn(async () => ({ v: 1, id: "r", ok: true, max_completion_tokens: 16384 }))): RemoteLink {
  return { rpc, path: "relay", alive: () => true, close: vi.fn(), announceDevice: vi.fn() }
}

it.each(["pending", "recovered", "none"])("shows the phone generation reason and %s recovery", (recovery) => {
  setLocale("en")
  const blocks = applyEvent([], { thread_id: "th", turn_id: "turn", kind: recovery === "recovered" ? "generation_recovered" : "generation_interrupted", seq: 2, text: JSON.stringify({ reason: "output_limit", detail: "max tokens", recovery }), created_at: "" })
  render(<ThreadLog blocks={blocks} running />)
  expect(screen.getByTestId("generation-notice")).toHaveTextContent(/output budget/)
  expect(screen.getByTestId("generation-notice")).toHaveTextContent(recovery === "pending" ? /pending/ : recovery === "recovered" ? /resumed/ : /not scheduled/)
})

it("offers an editable host output limit when automatic recovery is not scheduled", async () => {
  setLocale("en")
  const blocks = applyEvent([], {
    thread_id: "th", turn_id: "turn", kind: "generation_interrupted", seq: 2,
    text: JSON.stringify({
      reason: "output_limit",
      detail: "the model used its whole output budget before it produced an answer",
      recovery: "none",
    }),
    created_at: "",
  })
  render(<ThreadLog blocks={blocks} hostLink={host()} />)
  expect(screen.getByTestId("generation-notice")).toHaveTextContent(/not scheduled/i)
  await waitFor(() => expect(screen.getByTestId("completion-limit-editor")).toBeVisible())
  expect(screen.getByLabelText("Max completion tokens")).toHaveValue(16384)
})

it.each([
  ["unknown incomplete", "the model service returned an incomplete response without giving a reason", "模型服务返回了未完成的响应，未说明原因。"],
  ["hosted tool timeout", "a hosted tool did not finish before its deadline", "网关托管工具未能在时限内完成。"],
])("localizes a paired %s without hiding the completed tool", (_label, detail, localized) => {
  setLocale("zh")
  const event = { thread_id: "th", turn_id: "turn", agent_id: "manager", created_at: "2026-11-07T00:00:00Z" }
  const tool = JSON.stringify({ type: "aigateway.tool", request_id: "request", id: "call", tool_name: "inventory_lookup", status: "completed" })
  const blocks = [
    { ...event, kind: "builtin_tool", seq: 1, text: tool },
    { ...event, kind: "generation_interrupted", seq: 2, message_id: "model-output", text: JSON.stringify({ reason: "model_error", detail, recovery: "none" }) },
    { ...event, kind: "error", seq: 3, text: "", err: detail },
  ].reduce<CompactBlock[]>(applyEvent, [])
  render(<ThreadLog blocks={blocks} />)

  expect(screen.getByText("inventory_lookup · 已完成", { exact: true })).toBeVisible()
  expect(screen.getByTestId("generation-notice")).toHaveTextContent("未安排自动恢复。")
  expect(screen.getByTestId("generation-notice")).toHaveTextContent(localized)
  expect(screen.getByText(localized, { exact: true, selector: ".text-destructive" })).toBeVisible()
  expect(screen.queryByText(detail, { exact: true })).not.toBeInTheDocument()
})
