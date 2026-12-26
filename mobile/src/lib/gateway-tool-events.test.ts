import { expect, it } from "vitest"
import type { CloudToolEvent } from "./cloud-web-tools"
import { gatewayToolObserver } from "./gateway-tool-events"

it("keeps only the opted-in argument object verbatim, even with nested keys and quoted braces", () => {
  const rows: CloudToolEvent[] = []
  const observe = gatewayToolObserver(tool => rows.push(tool))
  const base = { type: "aigateway.tool", version: "2", request_id: "request", call_id: "call", tool_name: "lookup" }
  const activity = (fields: object) => JSON.stringify({ ...base, ...fields })
  observe(activity({ kind: "lifecycle", status: "started", description: "Check records" }))
  const args = { kind: "data", status: "running", schema: "tool_arguments.v2", data: "replace" }
  observe(activity(args))
  observe(activity({ ...args, default_display: true, data: { tooLong: "x".repeat(8192) } }))
  expect(rows).toHaveLength(1)
  const raw = '{"id":9007199254740993, "items":[{"data":"}\\"{"}]}'
  const frame = activity({ other: { data: { private: true } }, ...args, default_display: true, tail: { data: {} } })
  observe(frame.replace('"replace"', raw))
  expect(rows.at(-1)).toMatchObject({ args: raw, text: "Check records" })
  observe(activity({ ...args, default_display: true, message: "Check dates", data: { active: true } }))
  observe(activity({ kind: "data", status: "running", schema: "agent_progress.v2", data: { stage: "analyzing" } }))
  observe(activity({ kind: "lifecycle", status: "completed" }))
  expect(rows.at(-1)).toMatchObject({ args: '{"active":true}', text: "Check dates", status: "completed" })
})
