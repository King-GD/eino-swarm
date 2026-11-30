import { describe, expect, it } from "vitest"

import { MANAGER_ID, emptyTranscript, reduceEvent, reduceEvents } from "./transcript"
import { cloudToolSummary } from "./cloud-tool"
import type { SwarmEvent } from "./types"

describe("provider-executed tool events", () => {
  it("updates each concurrent gateway invocation in place through success and failure", () => {
    const event: SwarmEvent = { thread_id: "th-1", turn_id: "tn-1", seq: 1, kind: "builtin_tool", agent_id: MANAGER_ID, created_at: "2026-01-01T00:00:00Z" }
    const tool = (seq: number, id: string, status: string) => ({
      ...event, seq, text: JSON.stringify({ type: "aigateway.tool", request_id: "request-1", id, tool_name: "ICP lookup", status }),
    })
    const started = reduceEvents(emptyTranscript(), [tool(1, "a", "started"), tool(2, "b", "started")])
    const ended = reduceEvents(started, [tool(3, "b", "completed"), tool(4, "a", "failed")])
    const rows = ended.agents[MANAGER_ID].blocks
    expect(rows.map((row) => [row.cloudTool?.id, row.cloudTool?.status])).toEqual([["a", "failed"], ["b", "completed"]])
    expect(rows.map((row) => row.id)).toEqual(started.agents[MANAGER_ID].blocks.map((row) => row.id))
    expect(started.agents[MANAGER_ID].blocks[0].cloudTool?.status).toBe("started")
    expect(rows.every((row) => row.text.includes("ICP lookup") && row.tool === undefined)).toBe(true)
  })

  it("keeps the start label when approved arguments arrive before the first render", () => {
    const event: SwarmEvent = { thread_id: "th-1", turn_id: "tn-1", seq: 1, kind: "builtin_tool", agent_id: MANAGER_ID, created_at: "2026-01-01T00:00:00Z" }
    const receipt = { type: "aigateway.tool", request_id: "request-1", id: "a", tool_name: "mcp_icp_query" }
    const argumentsUpdate = { message: "ICP 备案查询", arguments: '{"value":"Example Industries"}' }
    const state = reduceEvents(emptyTranscript(), [
      { ...event, text: JSON.stringify({ ...receipt, status: "started" }) },
      { ...event, seq: 2, text: JSON.stringify({ ...receipt, ...argumentsUpdate, status: "running" }) },
    ])
    const [active] = state.agents[MANAGER_ID].blocks
    expect(cloudToolSummary(active.cloudTool!, "zh")).toBe("mcp_icp_query · 已开始")
    expect(cloudToolSummary({ ...active.cloudTool, stage: "using_tools" }, "zh")).toBe("mcp_icp_query · 正在使用工具")
    const [failure] = reduceEvent(state, {
      ...event, seq: 3, text: JSON.stringify({ ...receipt, ...argumentsUpdate, status: "failed" }),
    }).agents[MANAGER_ID].blocks
    expect(failure.id).toBe(active.id)
    expect(cloudToolSummary(failure.cloudTool!, "zh")).toBe("mcp_icp_query · 失败")
  })

  it("retains quiet scheduled cloud receipts for Trace, including late receipts", () => {
    const event: SwarmEvent = { thread_id: "th-1", turn_id: "tn-1", seq: 1, kind: "schedule_fired", agent_id: MANAGER_ID, created_at: "2026-01-01T00:00:00Z" }
    const metadata = { provider_id: "endpoint-a", type: "file_search_call", status: "completed" }
    const beforeReport = reduceEvents(emptyTranscript(), [event, { ...event, seq: 2, kind: "builtin_tool", text: JSON.stringify(metadata) }])
    const state = reduceEvents(beforeReport, [
      { ...event, seq: 3, kind: "schedule_report", text: '{"quiet":true}' },
      { ...event, seq: 4, kind: "builtin_tool", text: JSON.stringify({ ...metadata, id: "late" }) },
    ])
    const rows = state.agents[MANAGER_ID].blocks
    expect(rows).toHaveLength(2)
    expect(rows.every((row) => row.quiet && row.cloudTool && row.detail)).toBe(true)
    expect(rows[0].cloudTool).toEqual(metadata)
    expect(rows[1].cloudTool?.id).toBe("late")
    expect(beforeReport.agents[MANAGER_ID].blocks[1].quiet).toBeUndefined()
  })
  it("keeps cloud tools distinct from local calls and never invents a worker", () => {
    const metadata = { provider_id: "endpoint-a", model: "model-a", id: "cloud-1", type: "file_search_call", status: "completed", action: { query: "topic" } }
    const event: SwarmEvent = { thread_id: "th-1", turn_id: "tn-1", seq: 1, kind: "builtin_tool", agent_id: "cloud", text: JSON.stringify(metadata), created_at: "2026-01-01T00:00:00Z" }
    const state = reduceEvent(emptyTranscript(), event)
    expect(state.agentOrder).toEqual([MANAGER_ID])
    const [row] = state.agents[MANAGER_ID].blocks
    expect(row.kind).toBe("notice")
    expect(row.text).toContain("Cloud tool")
    expect(row.text).toContain("file_search_call")
    expect(row.text).toContain("completed")
    expect(row.cloudTool).toEqual(metadata)
    expect(JSON.parse(row.detail ?? "")).toEqual(metadata)
    expect(row.tool).toBeUndefined()
    expect(row.spawn).toBeUndefined()
    expect(state.lastSeq).toBe(1)
  })

  it("retains malformed cloud event data for troubleshooting", () => {
    const state = reduceEvent(emptyTranscript(), { thread_id: "th-1", turn_id: "tn-1", seq: 2, kind: "builtin_tool", agent_id: "", text: "unparseable", created_at: "2026-01-01T00:00:00Z" })
    const [row] = state.agents[MANAGER_ID].blocks
    expect(row.kind).toBe("notice")
    expect(row.detail).toBe("unparseable")
    expect(row.cloudTool).toEqual({})
  })
})
