import { describe, expect, it } from "vitest"

import { MANAGER_ID, emptyTranscript, reduceEvent, reduceEvents } from "./transcript"
import { cloudToolSummary } from "./cloud-tool"
import { projectGatewayDelegations } from "./gateway-delegations"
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

  it("shows the running state when approved arguments arrive before the first render", () => {
    const event: SwarmEvent = { thread_id: "th-1", turn_id: "tn-1", seq: 1, kind: "builtin_tool", agent_id: MANAGER_ID, created_at: "2026-01-01T00:00:00Z" }
    const receipt = { type: "aigateway.tool", request_id: "request-1", id: "a", tool_name: "mcp_icp_query" }
    const argumentsUpdate = { message: "ICP 备案查询", arguments: '{"value":"Example Industries"}' }
    const state = reduceEvents(emptyTranscript(), [
      { ...event, text: JSON.stringify({ ...receipt, status: "started" }) },
      { ...event, seq: 2, text: JSON.stringify({ ...receipt, ...argumentsUpdate, status: "running" }) },
    ])
    const [active] = state.agents[MANAGER_ID].blocks
    expect(cloudToolSummary(active.cloudTool!, "zh")).toBe("mcp_icp_query · 进行中")
    expect(cloudToolSummary({ ...active.cloudTool, stage: "using_tools" }, "zh")).toBe("mcp_icp_query · 正在使用工具")
    const [failure] = reduceEvent(state, {
      ...event, seq: 3, text: JSON.stringify({ ...receipt, ...argumentsUpdate, status: "failed" }),
    }).agents[MANAGER_ID].blocks
    expect(failure.id).toBe(active.id)
    expect(cloudToolSummary(failure.cloudTool!, "zh")).toBe("mcp_icp_query · 失败")
  })

  it("keeps parallel same-name delegation reasoning, tools and answers in their own ordered rows", () => {
    const event: SwarmEvent = { thread_id: "th-1", turn_id: "tn-1", seq: 1, kind: "builtin_tool", agent_id: MANAGER_ID, created_at: "2026-01-01T00:00:00Z" }
    const tool = (seq: number, id: string, status: string, options = {}) => ({
      ...event, seq, text: JSON.stringify({ type: "aigateway.tool", request_id: "request-1", id, tool_name: "Review", status, ...options }),
    })
    const part = (seq: number, id: string, event_index: number, kind: "reasoning" | "output", text: string) =>
      tool(seq, id, "running", { agent: true, schema: `agent_${kind}.v2`, event_index, text })
    const events = [
      tool(1, "a", "started", { agent: true }),
      tool(2, "b", "started", { agent: true }),
      part(3, "a", 1, "reasoning", "First "),
      part(4, "b", 1, "reasoning", "Second thought"),
      part(5, "a", 2, "reasoning", "thought"),
      tool(6, "search", "started", { parent_call_id: "a", tool_name: "web_search" }),
      part(7, "b", 2, "output", "**Second result**"),
      tool(8, "fetch", "started", { parent_call_id: "search", tool_name: "web_fetch" }),
      tool(9, "fetch", "failed", { parent_call_id: "search", tool_name: "web_fetch" }),
      tool(10, "search", "completed", { parent_call_id: "a", tool_name: "web_search" }),
      part(11, "a", 3, "reasoning", "Review lookup."),
      part(12, "a", 4, "output", "**First "),
      part(13, "a", 5, "output", "result**"),
      part(14, "a", 5, "output", "duplicate"),
      tool(15, "b", "completed", { agent: true }),
      tool(16, "a", "completed", { agent: true }),
      tool(17, "a", "completed", { agent: true, request_id: "request-2" }),
      tool(18, "external", "completed", { tool_name: "Standalone tool" }),
      { ...event, seq: 19, kind: "agent_message", text: "Main answer" },
    ]
    const completed = reduceEvents(emptyTranscript(), events)
    const blocks = completed.agents[MANAGER_ID].blocks
    const projected = projectGatewayDelegations(blocks)
    expect(projected).toHaveLength(5)
    const [first, second, sameID, standalone, main] = projected
    const summarize = (group: typeof first) =>
      group.gatewayChildren?.map((row) => [row.kind, row.text, row.cloudTool?.status, row.streaming])
    expect(first.cloudTool).toMatchObject({ id: "a", status: "completed" })
    expect(summarize(first)).toEqual([
      ["reasoning", "First thought", undefined, undefined],
      ["notice", "web_search · Completed", "completed", undefined],
      ["notice", "web_fetch · Failed", "failed", undefined],
      ["reasoning", "Review lookup.", undefined, undefined],
      ["answer", "**First result**", undefined, undefined],
    ])
    expect(second.cloudTool).toMatchObject({ id: "b", status: "completed" })
    expect(summarize(second)).toEqual([
      ["reasoning", "Second thought", undefined, undefined],
      ["answer", "**Second result**", undefined, undefined],
    ])
    expect(sameID.cloudTool).toMatchObject({ request_id: "request-2", id: "a" })
    expect(sameID.gatewayChildren).toEqual([])
    expect(standalone.gatewayChildren).toBeUndefined()
    expect(main).toMatchObject({ kind: "answer", text: "Main answer" })
    expect(completed.agentOrder).toEqual([MANAGER_ID])

    // The recent page can have the fetch and the search terminal while the
    // search start is still on an earlier page.
    const replay = reduceEvents(emptyTranscript(), events.filter(({ seq }) => seq !== 6))
    const [replayedFirst] = projectGatewayDelegations(replay.agents[MANAGER_ID].blocks)
    expect(replayedFirst.gatewayChildren?.some((row) => row.cloudTool?.id === "fetch")).toBe(true)
  })

  it("retains quiet scheduled cloud receipts for Trace, including late receipts", () => {
    const event: SwarmEvent = { thread_id: "th-1", turn_id: "tn-1", seq: 1, kind: "schedule_fired", agent_id: MANAGER_ID, created_at: "2026-01-01T00:00:00Z" }
    const metadata = { provider_id: "endpoint-a", type: "file_search_call", status: "completed" }
    const beforeReport = reduceEvents(emptyTranscript(), [event, { ...event, seq: 2, kind: "builtin_tool", text: JSON.stringify(metadata) }])
    const state = reduceEvents(beforeReport, [
      { ...event, seq: 3, kind: "schedule_report", text: '{"quiet":true}' },
      { ...event, seq: 4, kind: "done", schedule_quiet: true },
      { ...event, seq: 5, kind: "builtin_tool", text: JSON.stringify({ ...metadata, id: "late" }) },
    ])
    const rows = state.agents[MANAGER_ID].blocks
    expect(rows).toHaveLength(2)
    expect(rows.every((row) => row.quiet && row.cloudTool && row.detail)).toBe(true)
    expect(rows[0].cloudTool).toEqual(metadata)
    expect(rows[1].cloudTool?.id).toBe("late")
    expect(beforeReport.agents[MANAGER_ID].blocks[1].quiet).toBeUndefined()
  })

  it("keeps visible account/audit tools in nested chat activity alongside their receipts", () => {
    const event: SwarmEvent = { thread_id: "th-1", turn_id: "tn-1", seq: 1, kind: "builtin_tool", agent_id: MANAGER_ID, created_at: "2026-01-01T00:00:00Z" }
    const receipt = { type: "aigateway.tool", request_id: "request-1" }
    const audit = { ...receipt, id: "audit", parent_call_id: "review", tool_name: "behavior_001", status: "failed", error_message: "Audit failed" }
    const state = reduceEvents(emptyTranscript(), [
      { ...event, text: JSON.stringify({ ...receipt, id: "review", tool_name: "Review", status: "completed", agent: true }) },
      { ...event, seq: 2, text: JSON.stringify(audit) },
      { ...event, seq: 3, text: JSON.stringify({ ...receipt, id: "lookup", parent_call_id: "review", tool_name: "data_005", status: "completed" }) },
    ])
    const blocks = state.agents[MANAGER_ID].blocks
    const [review] = projectGatewayDelegations(blocks)
    expect(review.gatewayChildren?.map((row) => row.cloudTool?.id)).toEqual(["audit", "lookup"])
    expect(blocks.find((row) => row.cloudTool?.id === "audit")?.cloudTool).toEqual(audit)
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

  it("closes open reasoning on cloud tool arrival and appends later reasoning below the tool without repeating the prefix", () => {
    const base: SwarmEvent = { thread_id: "th-1", turn_id: "tn-1", seq: 0, kind: "reasoning_delta", agent_id: MANAGER_ID, created_at: "2026-01-01T00:00:00Z" }
    const receipt = { type: "aigateway.tool", request_id: "req-1", id: "c1", tool_name: "tag_001", status: "running" }
    const afterCloud = reduceEvents(emptyTranscript(), [
      { ...base, text: "First step.\nChecking sources." },
      { ...base, seq: 1, kind: "builtin_tool", text: JSON.stringify(receipt) },
    ])
    expect(afterCloud.agents[MANAGER_ID].blocks[0]).toMatchObject({ kind: "reasoning", streaming: false, text: "First step.\nChecking sources." })
    expect(afterCloud.agents[MANAGER_ID].blocks[1]).toMatchObject({ kind: "notice", cloudTool: receipt })

    // A stale echo with the identical prefix must not reopen or duplicate reasoning.
    const afterEcho = reduceEvent(afterCloud, { ...base, text: "First step.\nChecking sources." })
    expect(afterEcho.agents[MANAGER_ID].blocks).toHaveLength(2)

    // Newly appended reasoning after cloud tools opens below them with only the new suffix,
    // and later cumulative deltas plus the final flush must not re-include earlier prefixes.
    const afterContinuation = reduceEvents(afterEcho, [
      { ...base, text: "First step.\nChecking sources.\nComparing returned records." },
      { ...base, text: "First step.\nChecking sources.\nComparing returned records.\nDrafting final summary." },
      { ...base, seq: 2, kind: "reasoning", text: "First step.\nChecking sources.\nComparing returned records.\nDrafting final summary." },
    ])
    expect(afterContinuation.agents[MANAGER_ID].blocks).toHaveLength(3)
    expect(afterContinuation.agents[MANAGER_ID].blocks[0]).toMatchObject({ kind: "reasoning", streaming: false, text: "First step.\nChecking sources." })
    expect(afterContinuation.agents[MANAGER_ID].blocks[2]).toMatchObject({
      kind: "reasoning",
      streaming: false,
      seq: 2,
      text: "Comparing returned records.\nDrafting final summary.",
    })
  })

  it("preserves independent stored legacy thoughts separated by cloud tools on replay and after flush", () => {
    const base: SwarmEvent = { thread_id: "th-1", turn_id: "tn-1", seq: 1, kind: "reasoning", agent_id: MANAGER_ID, created_at: "2026-01-01T00:00:00Z" }
    const receipt = (id: string) => JSON.stringify({ type: "aigateway.tool", request_id: "req-1", id, tool_name: "tag_001", status: "completed" })

    // Replay of stored seq > 0 thoughts without message_id: identical or prefix-sharing
    // independent thoughts must never be dropped or truncated.
    const replayed = reduceEvents(emptyTranscript(), [
      { ...base, seq: 1, kind: "reasoning", text: "Check vendor advisory." },
      { ...base, seq: 2, kind: "builtin_tool", text: receipt("c1") },
      { ...base, seq: 3, kind: "reasoning", text: "Check vendor advisory." },
      { ...base, seq: 4, kind: "builtin_tool", text: receipt("c2") },
      { ...base, seq: 5, kind: "reasoning", text: "Check vendor advisory.\nVerify affected versions." },
    ])
    const replayedThoughts = replayed.agents[MANAGER_ID].blocks.filter((b) => b.kind === "reasoning")
    expect(replayedThoughts.map((b) => [b.seq, b.text])).toEqual([
      [1, "Check vendor advisory."],
      [3, "Check vendor advisory."],
      [5, "Check vendor advisory.\nVerify affected versions."],
    ])

    // Live unsegmented flush followed by another cloud tool and an independent identical thought:
    // the first flush reconciles without duplicating, and clears the prefix marker so the later
    // independent thought stays intact.
    const afterFlushThenNew = reduceEvents(emptyTranscript(), [
      { ...base, seq: 0, kind: "reasoning_delta", text: "Check vendor advisory." },
      { ...base, seq: 1, kind: "builtin_tool", text: receipt("c1") },
      { ...base, seq: 2, kind: "reasoning", text: "Check vendor advisory." },
      { ...base, seq: 3, kind: "builtin_tool", text: receipt("c2") },
      { ...base, seq: 4, kind: "reasoning", text: "Check vendor advisory." },
    ])
    const liveThoughts = afterFlushThenNew.agents[MANAGER_ID].blocks.filter((b) => b.kind === "reasoning")
    expect(liveThoughts.map((b) => [b.seq, b.text])).toEqual([
      [2, "Check vendor advisory."],
      [4, "Check vendor advisory."],
    ])
  })

  it("reconciles legacy answer streams across cloud-tool receipts without duplicating or stranding streaming blocks", () => {
    const base: SwarmEvent = { thread_id: "th-1", turn_id: "tn-1", seq: 0, kind: "delta", agent_id: MANAGER_ID, created_at: "2026-01-01T00:00:00Z" }
    const receipt = JSON.stringify({ type: "aigateway.tool", request_id: "req-1", id: "c1", tool_name: "tag_001", status: "completed" })

    const completed = reduceEvents(emptyTranscript(), [
      { ...base, seq: 0, kind: "delta", text: "Initial finding" },
      { ...base, seq: 1, kind: "builtin_tool", text: receipt },
      { ...base, seq: 2, kind: "agent_message", text: "Initial finding and final conclusion." },
    ])
    const answers = completed.agents[MANAGER_ID].blocks.filter((b) => b.kind === "answer")
    expect(answers).toHaveLength(1)
    expect(answers[0]).toMatchObject({
      text: "Initial finding and final conclusion.",
      streaming: false,
      seq: 2,
    })

    // Terminal done also closes an open legacy answer across a cloud-tool receipt.
    const interrupted = reduceEvents(emptyTranscript(), [
      { ...base, seq: 0, kind: "delta", text: "Partial reply" },
      { ...base, seq: 1, kind: "builtin_tool", text: receipt },
      { ...base, seq: 2, kind: "done", text: "" },
    ])
    const interruptedAnswers = interrupted.agents[MANAGER_ID].blocks.filter((b) => b.kind === "answer")
    expect(interruptedAnswers).toHaveLength(1)
    expect(interruptedAnswers[0]).toMatchObject({ text: "Partial reply", streaming: false })
  })
})
