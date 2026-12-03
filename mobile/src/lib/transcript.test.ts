import { describe, expect, it } from "vitest"

import { setLocale } from "./i18n"
import {
  applyEvent,
  foldPhoneItems,
  formatPhoneTicker,
  gatewayAgentRows,
  pendingAsk,
  phonePlanningTail,
  phoneWorkTicker,
  phoneAgents,
  managerBlocks,
  type CompactBlock,
} from "./transcript"
import type { RemoteEvent } from "./rpc"

function ev(partial: Partial<RemoteEvent> & Pick<RemoteEvent, "kind" | "seq">): RemoteEvent {
  return {
    thread_id: "t",
    text: "",
    created_at: "2026-01-01T00:00:00Z",
    ...partial,
  }
}

describe("compact transcript", () => {
  it("replays paired Gateway delegates under separate call identities, with tools and answers kept apart", () => {
    const lifecycle = (id: string, status: string, parent_call_id?: string) => ({ id, status, parent_call_id,
      tool_name: parent_call_id ? `${id} tool` : "Shared delegate name", agent: !parent_call_id })
    const content = (id: string, schema: string, text: string, event_index: number) => ({
      ...lifecycle(id, "running"), schema, text, event_index,
    })
    const frames = [
      lifecycle("a", "started"), lifecycle("b", "started"),
      content("a", "agent_reasoning.v2", "Thought ", 1),
      content("b", "agent_reasoning.v2", "Thought B", 1),
      content("a", "agent_reasoning.v2", "A", 2),
      content("a", "agent_reasoning.v2", "A", 2),
      content("a", "agent_output.v2", "Opening A", 3),
      lifecycle("tool-a", "started", "a"), lifecycle("tool-b", "started", "b"),
      lifecycle("fetch-b", "started", "tool-b"), lifecycle("fetch-b", "completed", "tool-b"),
      { ...lifecycle("tool-b", "failed", "b"), error_code: "mcp_tool_timeout",
        error_message: "The tool service did not respond within 30 seconds.", message: "Look up the approved record" },
      content("b", "agent_output.v2", "Result B", 2), lifecycle("b", "completed"),
      lifecycle("tool-a", "completed", "a"),
      content("a", "agent_reasoning.v2", "Follow-up thought A", 4),
      content("a", "agent_output.v2", "Result A", 5), lifecycle("a", "completed"),
      { ...lifecycle("plain", "started"), agent: false, tool_name: "Ordinary tool" },
    ]
    const replay = (start: number, omitSearchStart = false) => frames.slice(start)
      .filter((frame) => !omitSearchStart || frame.id !== "tool-b" || frame.status !== "started")
      .reduce((rows, frame, index) => applyEvent(rows, ev({
      seq: index + 1, kind: "builtin_tool", turn_id: "turn", text: JSON.stringify({
        type: "aigateway.tool", request_id: "request", ...frame,
      }),
    })), [] as CompactBlock[])
    for (const start of [0, 2]) {
      const rows = foldPhoneItems(replay(start)).flatMap((item) => item.type === "block" ? [item.block] : [])
      expect(rows.map((row) => row.toolName)).toEqual(["Shared delegate name", "Shared delegate name", "Ordinary tool"])
      expect(gatewayAgentRows(rows[0])).toMatchObject([
        { kind: "reasoning", text: "Thought A" }, { kind: "answer", text: "Opening A" },
        { kind: "tool", toolName: "tool-a tool", pending: false },
        { kind: "reasoning", text: "Follow-up thought A" }, { kind: "answer", text: "Result A" },
      ])
      expect(gatewayAgentRows(rows[1])).toMatchObject([
        { kind: "reasoning", text: "Thought B" },
        { kind: "tool", toolName: "tool-b tool", pending: false, failed: true, text: "Look up the approved record",
          errorCode: "mcp_tool_timeout", errorMessage: "The tool service did not respond within 30 seconds." },
        { kind: "tool", toolName: "fetch-b tool", pending: false },
        { kind: "answer", text: "Result B" },
      ])
    }
    const replayed = foldPhoneItems(replay(2, true)).flatMap((item) => item.type === "block" ? [item.block] : [])
    expect(replayed.map((row) => row.toolName)).toEqual(["Shared delegate name", "Shared delegate name", "Ordinary tool"])
    expect(gatewayAgentRows(replayed[1])).toMatchObject([
      { kind: "reasoning", text: "Thought B" },
      { kind: "tool", toolName: "fetch-b tool", pending: false },
      { kind: "tool", toolName: "tool-b tool", pending: false, failed: true,
        errorCode: "mcp_tool_timeout", errorMessage: "The tool service did not respond within 30 seconds." },
      { kind: "answer", text: "Result B" },
    ])
  })

  it.each([
    { status: "failed", code: "mcp_tool_transport_error", message: "hidden\u202epayload", wantCode: "mcp_tool_transport_error" },
    { status: "failed", code: "mcp_tool_transport_error", message: "错".repeat(171), wantCode: "mcp_tool_transport_error" },
    { status: "failed", code: "invalid code", message: "unexpected text" },
    { status: "completed", code: "mcp_tool_timeout", message: "unexpected text" },
  ])("keeps unsafe or mismatched tool diagnostics out of paired replay ($status, $code)", ({ status, code, message, wantCode }) => {
    const [row] = applyEvent([], ev({ seq: 1, kind: "builtin_tool", turn_id: "turn", text: JSON.stringify({
      type: "aigateway.tool", request_id: "request", id: "lookup", tool_name: "Approved name", status,
      error_code: code, error_message: message,
    }) }))
    expect(row.errorCode).toBe(wantCode)
    expect(row.errorMessage).toBeUndefined()
  })

  it("starts a distinct live answer after a completed nonmatching answer without tools", () => {
    let blocks: CompactBlock[] = []
    for (const text of ["First result", "Second result", "Third result"]) {
      blocks = applyEvent(blocks, ev({ seq: 0, kind: "delta", text }))
      const id = blocks.at(-1)!.id
      blocks = applyEvent(blocks, ev({ seq: blocks.length, kind: "agent_message", text }))
      expect(blocks.at(-1)!.id).toBe(id)
    }
    expect(blocks.map((block) => block.text)).toEqual(["First result", "Second result", "Third result"])
    expect(new Set(blocks.map((block) => block.id)).size).toBe(3)
  })

  it("does not reuse a retained live identity after history is compacted", () => {
    let blocks = applyEvent([], ev({ seq: 0, kind: "delta", text: "Retained result" }))
    blocks = applyEvent(blocks, ev({ seq: 1, kind: "agent_message", text: "Retained result" }))
    blocks = applyEvent(blocks, ev({ seq: 0, kind: "delta", text: "New result" }))
    const retained = blocks.at(-1)!
    blocks = applyEvent([retained], ev({ seq: 2, kind: "agent_message", text: "New result" }))
    blocks = applyEvent(blocks, ev({ seq: 0, kind: "delta", text: "Another result" }))
    expect(blocks.map((block) => block.text)).toEqual(["New result", "Another result"])
    expect(blocks[0].id).toBe(retained.id)
    expect(blocks[1].id).not.toBe(retained.id)
  })

  it.each(["manager", "worker-1"])("keeps %s live block identities unique across model calls", (agent) => {
    let blocks: CompactBlock[] = []
    for (let n = 0; n < 3; n++) {
      const push = (event: Partial<RemoteEvent> & Pick<RemoteEvent, "kind" | "seq">) => {
        blocks = applyEvent(blocks, ev({ agent_id: agent, ...event }))
        expect(new Set(blocks.map((block) => block.id)).size).toBe(blocks.length)
      }
      push({ seq: 0, kind: "reasoning_delta", text: `Inspecting step ${n}` })
      const thoughtId = blocks.at(-1)!.id
      push({ seq: 0, kind: "reasoning_delta", text: `Inspecting step ${n}, continued` })
      expect(blocks.at(-1)!.id).toBe(thoughtId)
      push({ seq: 1 + n * 4, kind: "reasoning", text: `Thought ${n}` })
      push({ seq: 0, kind: "delta", text: `Answer ${n}` })
      const answerId = blocks.at(-1)!.id
      push({ seq: 0, kind: "delta", text: `Answer ${n}, continued` })
      expect(blocks.at(-1)!.id).toBe(answerId)
      push({ seq: 2 + n * 4, kind: "agent_message", text: `Answer ${n}, continued` })
      push({ seq: 3 + n * 4, kind: "tool_call", text: "read_file({})", tool_call_id: `c-${n}` })
      push({ seq: 4 + n * 4, kind: "tool_result", text: "Read completed", tool_call_id: `c-${n}` })
    }
    expect(blocks.filter((block) => block.kind === "answer")).toHaveLength(3)
    expect(blocks.filter((block) => block.kind === "reasoning")).toHaveLength(3)
  })

  it("keeps a completion marker between scheduled turns whose prompts are hidden", () => {
    let blocks: CompactBlock[] = []
    for (const row of [
      ev({ seq: 1, kind: "turn", turn_id: "first" }),
      ev({ seq: 2, kind: "user_message", turn_id: "first", text: "This turn is a scheduled check." }),
      ev({ seq: 3, kind: "agent_message", turn_id: "first", text: "first findings" }),
      ev({ seq: 4, kind: "done", turn_id: "first", created_at: "2026-10-08T01:01:02Z" }),
      ev({ seq: 5, kind: "turn", turn_id: "second" }),
      ev({ seq: 6, kind: "user_message", turn_id: "second", text: "This turn is a scheduled check." }),
      ev({ seq: 7, kind: "agent_message", turn_id: "second", text: "second findings" }),
      ev({ seq: 8, kind: "done", turn_id: "second", created_at: "2026-10-08T02:03:04Z" }),
    ]) blocks = applyEvent(blocks, row)
    expect(managerBlocks(blocks).map((b) => b.kind)).toEqual(["answer", "turn_end", "answer", "turn_end"])
    expect(blocks.filter((b) => b.kind === "turn_end").map((b) => b.text)).toEqual([
      "2026-10-08T01:01:02Z", "2026-10-08T02:03:04Z",
    ])
    expect(foldPhoneItems(blocks).map((item) => item.type)).toEqual(["block", "block", "block", "block"])
  })

  it("keeps interleaved manager and worker streams in separate histories", () => {
    let blocks: CompactBlock[] = []
    for (const row of [
      ev({ seq: 1, kind: "spawned", agent_id: "w1", role: "researcher", text: "secret launch instruction" }),
      ev({ seq: 2, kind: "delta", agent_id: "manager", text: "manager starts" }),
      ev({ seq: 3, kind: "delta", agent_id: "w1", text: "worker starts" }),
      ev({ seq: 4, kind: "agent_message", agent_id: "manager", text: "manager answer" }),
      ev({ seq: 5, kind: "agent_message", agent_id: "w1", text: "worker answer" }),
      ev({ seq: 6, kind: "finished", agent_id: "w1", role: "researcher", text: "worker answer" }),
    ]) blocks = applyEvent(blocks, row)
    expect(managerBlocks(blocks).filter((b) => b.kind === "answer").map((b) => b.text))
      .toEqual(["manager answer"])
    expect(phoneAgents(blocks)).toMatchObject([{
      id: "w1", role: "researcher", status: "done",
      blocks: [{ kind: "spawn" }, { kind: "answer", text: "worker answer" }],
    }])
    expect(phoneAgents(blocks)[0].blocks.filter((b) => b.kind === "answer")).toHaveLength(1)
    expect(blocks.some((b) => b.text === "secret launch instruction")).toBe(false)
  })

  it("replaces an unread steer caption without adding a second bubble", () => {
    let blocks = applyEvent([], ev({ seq: 3, kind: "steer", text: "old nudge" }))
    blocks = applyEvent(blocks, ev({ seq: 4, kind: "steer", text: "other" }))
    blocks = applyEvent(blocks, ev({ seq: 5, kind: "steer_revised", text: `{"seq":3,"text":"new nudge"}` }))
    blocks = applyEvent(blocks, ev({ seq: 6, kind: "steer_revised", text: "nope" }))
    expect(blocks.filter((b) => b.kind === "steer").map((b) => b.text)).toEqual([
      "new nudge",
      "other",
    ])
  })

  it("restarts a resumed worker and marks failed finishes without creating another row", () => {
    let blocks: CompactBlock[] = []
    for (const row of [
      ev({ seq: 1, kind: "spawned", agent_id: "w1", role: "reader" }),
      ev({ seq: 2, kind: "finished", agent_id: "w1", err: "timed out" }),
      ev({ seq: 3, kind: "spawned", agent_id: "w1", role: "reader" }),
    ]) blocks = applyEvent(blocks, row)
    expect(phoneAgents(blocks)).toMatchObject([{ id: "w1", status: "running" }])
    blocks = applyEvent(blocks, ev({ seq: 4, kind: "finished", agent_id: "w1", err: "failed" }))
    expect(phoneAgents(blocks)).toMatchObject([{ id: "w1", status: "failed" }])
  })

  it("closes a worker's pending tool when that worker finishes", () => {
    let blocks = applyEvent([], ev({ seq: 1, kind: "spawned", agent_id: "w1", role: "reader" }))
    blocks = applyEvent(blocks, ev({ seq: 2, kind: "tool_call", agent_id: "w1", tool_call_id: "c1", text: "read({})" }))
    blocks = applyEvent(blocks, ev({ seq: 3, kind: "finished", agent_id: "w1", err: "stopped" }))
    expect(phoneAgents(blocks)[0].blocks.find((b) => b.kind === "tool"))
      .toMatchObject({ pending: false, failed: true })
  })
  it("keeps simultaneous manager and worker tool-call previews separate", () => {
    let blocks: CompactBlock[] = []
    for (const row of [
      ev({ seq: 0, kind: "tool_call_delta", agent_id: "manager", tool_call_id: "m", text: "read(8)" }),
      ev({ seq: 0, kind: "tool_call_delta", agent_id: "w1", tool_call_id: "w", text: "write(8)" }),
      ev({ seq: 0, kind: "tool_call_delta", agent_id: "manager", tool_call_id: "m", text: "read(40)" }),
      ev({ seq: 0, kind: "tool_call_delta", agent_id: "w1", tool_call_id: "w", text: "write(40)" }),
    ]) blocks = applyEvent(blocks, row)
    expect(managerBlocks(blocks).find((b) => b.kind === "tool")?.text).toBe("read(40)")
    expect(phoneAgents(blocks)[0].blocks.find((b) => b.kind === "tool")?.text).toBe("write(40)")
  })
  it("splits user and assistant and streams deltas into one answer", () => {
    let blocks: CompactBlock[] = []
    blocks = applyEvent(blocks, ev({ seq: 1, kind: "user_message", text: "hello" }))
    blocks = applyEvent(blocks, ev({ seq: 2, kind: "delta", text: "he" }))
    blocks = applyEvent(blocks, ev({ seq: 3, kind: "delta", text: "hello" }))
    blocks = applyEvent(blocks, ev({ seq: 4, kind: "agent_message", text: "hello" }))
    expect(blocks.map((b) => b.kind)).toEqual(["user", "answer"])
    expect(blocks[1].text).toBe("hello")
    expect(blocks[1].streaming).toBe(false)
  })

  it("folds ask_user into a pending question then settles on result", () => {
    let blocks: CompactBlock[] = []
    const args =
      '{"questions":[{"id":"q1","prompt":"Which?","options":[{"id":"a","label":"A"},{"id":"b","label":"B"}]}]}'
    blocks = applyEvent(
      blocks,
      ev({
        seq: 5,
        kind: "tool_call",
        turn_id: "turn",
        agent_id: "manager",
        tool_call_id: "c1",
        text: `ask_user(${args})`,
      }),
    )
    expect(pendingAsk(blocks)).toBeUndefined()
    blocks = applyEvent(blocks, ev({ seq: 6, kind: "ask_ready", turn_id: "turn", agent_id: "manager", tool_call_id: "c1", text: args }))
    const card = pendingAsk(blocks)
    expect(card?.pending).toBe(true)
    expect(card?.questions).toHaveLength(1)
    expect(card?.questions?.[0].options.some((o) => o.id === "other")).toBe(true)
    blocks = applyEvent(
      blocks,
      ev({ seq: 7, kind: "tool_result", turn_id: "turn", agent_id: "manager", tool_call_id: "c1", text: "{}" }),
    )
    expect(pendingAsk(blocks)).toBeUndefined()
  })

  it("keeps tool rows collapsed and spawned without a body", () => {
    let blocks: CompactBlock[] = []
    blocks = applyEvent(
      blocks,
      ev({ seq: 7, kind: "tool_call", tool_call_id: "w", text: "read({})" }),
    )
    blocks = applyEvent(
      blocks,
      ev({ seq: 8, kind: "spawned", role: "researcher", text: "" }),
    )
    blocks = applyEvent(blocks, ev({ seq: 9, kind: "error", err: "boom" }))
    expect(blocks[0].kind).toBe("tool")
    expect(blocks[0].pending).toBe(true)
    expect(blocks[1].kind).toBe("spawn")
    expect(blocks[1].text).toBe("researcher")
    expect(blocks[2].kind).toBe("error")
    expect(blocks[3]).toMatchObject({ kind: "turn_end", text: "2026-01-01T00:00:00Z" })
  })

  it("does not leak unknown kinds into the transcript", () => {
    const blocks = applyEvent([], ev({ seq: 10, kind: "not_a_kind", text: "ghost" }))
    expect(blocks).toEqual([])
  })

  it("folds a live tool_delta into the pending tool row", () => {
    let blocks: CompactBlock[] = []
    blocks = applyEvent(
      blocks,
      ev({ seq: 11, kind: "tool_call", tool_call_id: "c", text: "read({})" }),
    )
    blocks = applyEvent(
      blocks,
      ev({ seq: 12, kind: "tool_delta", tool_call_id: "c", text: "line" }),
    )
    expect(blocks).toHaveLength(1)
    expect(blocks[0].text).toBe("line")
  })

  it("shows a tool call while its arguments are still streaming", () => {
    let blocks: CompactBlock[] = []
    blocks = applyEvent(
      blocks,
      ev({ seq: 0, kind: "tool_call_delta", tool_call_id: "c", text: "spawn_agent(8)" }),
    )
    blocks = applyEvent(
      blocks,
      ev({ seq: 0, kind: "tool_call_delta", tool_call_id: "c", text: "spawn_agent(40)" }),
    )
    expect(blocks).toHaveLength(1)
    expect(blocks[0].toolName).toBe("spawn_agent")
    expect(blocks[0].text).toBe("spawn_agent(40)")
    blocks = applyEvent(
      blocks,
      ev({ seq: 13, kind: "tool_call", tool_call_id: "c", text: 'spawn_agent({"role":"writer"})' }),
    )
    expect(blocks).toHaveLength(1)
    expect(blocks[0].args).toContain("writer")
  })

  it("keeps goal and plan notices without dumping empty kinds", () => {
    let blocks: CompactBlock[] = []
    blocks = applyEvent(blocks, ev({ seq: 13, kind: "goal", text: "keep going" }))
    blocks = applyEvent(blocks, ev({ seq: 14, kind: "plan", text: "" }))
    expect(blocks.map((b) => b.kind)).toEqual(["notice"])
  })

  it("folds schedule kinds to one-liners instead of the payload JSON", () => {
    const payload = JSON.stringify({
      id: "sch_x",
      kind: "thread",
      title: "periodic",
      prompt: "do the long check then cat status.json",
    })
    let blocks: CompactBlock[] = []
    blocks = applyEvent(blocks, ev({ seq: 20, kind: "schedule", text: payload }))
    blocks = applyEvent(
      blocks,
      ev({ seq: 21, kind: "user_message", text: "This turn is a scheduled check.\n\nkeep going" }),
    )
    blocks = applyEvent(blocks, ev({ seq: 22, kind: "schedule_fired", text: payload }))
    blocks = applyEvent(blocks, ev({ seq: 23, kind: "schedule_report", text: payload }))
    blocks = applyEvent(blocks, ev({ seq: 24, kind: "schedule_skipped", text: payload }))
    blocks = applyEvent(blocks, ev({ seq: 25, kind: "schedule_cancelled", text: "sch_x" }))
    expect(blocks.map((b) => b.kind)).toEqual(["notice", "notice", "notice"])
    expect(blocks.map((b) => b.text)).toEqual([
      "A wait is armed.",
      "Scheduled check.",
      "A wait was cancelled.",
    ])
    expect(blocks.some((b) => b.text.includes("status.json"))).toBe(false)
    expect(blocks.some((b) => b.text.includes("sch_x"))).toBe(false)
  })

  it("turns report findings into a notice and hides schedule tool names", () => {
    const args = JSON.stringify({ findings: "one thing changed", quiet: false })
    let blocks: CompactBlock[] = []
    blocks = applyEvent(
      blocks,
      ev({
        seq: 30,
        kind: "tool_call",
        tool_call_id: "c",
        text: `report_schedule(${args})`,
      }),
    )
    blocks = applyEvent(
      blocks,
      ev({
        seq: 31,
        kind: "tool_result",
        tool_call_id: "c",
        text: JSON.stringify({ ok: true, quiet: false }),
      }),
    )
    expect(blocks).toHaveLength(1)
    expect(blocks[0].kind).toBe("notice")
    expect(blocks[0].text).toBe("one thing changed")
    expect(blocks[0].toolName).toBeUndefined()
    blocks = applyEvent(
      [],
      ev({
        seq: 32,
        kind: "tool_call",
        tool_call_id: "w",
        text: `schedule_wake({"every_s":30,"prompt":"Continue the wait."})`,
      }),
    )
    expect(blocks).toEqual([])
    blocks = applyEvent(
      [],
      ev({
        seq: 33,
        kind: "tool_call",
        text: `report_schedule({"findings":""})`,
      }),
    )
    expect(blocks).toEqual([])
  })

  it("does not paint a progress pulse as a notice", () => {
    const pulse = JSON.stringify({
      elapsed_ms: 0,
      agents: [{ agent_id: "w1", role: "worker", status: "done", elapsed_ms: 0 }],
    })
    const blocks = applyEvent([], ev({ seq: 40, kind: "progress", text: pulse }))
    expect(blocks).toEqual([])
  })

  it("shows a structured cap and skips packed compact envelopes instead of dumping them", () => {
    let blocks: CompactBlock[] = []
    blocks = applyEvent(
      blocks,
      ev({ seq: 41, kind: "max_iterations", text: JSON.stringify({ limit: 8, extend_by: 8 }) }),
    )
    blocks = applyEvent(
      blocks,
      ev({ seq: 42, kind: "compacted", text: JSON.stringify({ through_seq: 9 }) }),
    )
    blocks = applyEvent(blocks, ev({ seq: 43, kind: "goal", text: "keep going" }))
    expect(blocks.map((b) => b.kind)).toEqual(["notice", "notice"])
    expect(blocks[0].confirm).toMatchObject({ limit: 8, extendBy: 8, pending: true })
    expect(blocks[1].text).toBe("keep going")
    expect(blocks.some((b) => b.text.includes("elapsed_ms"))).toBe(false)
    expect(blocks.some((b) => b.text.includes("through_seq"))).toBe(false)
  })

  it("names a context-window retry and hides other model retries", () => {
    const generic = applyEvent(
      [],
      ev({ seq: 44, kind: "model_retry", text: JSON.stringify({ attempt: 1, cap: 2 }) }),
    )
    expect(generic).toEqual([])
    const named = applyEvent(
      [],
      ev({
        seq: 45,
        kind: "model_retry",
        text: JSON.stringify({ attempt: 1, cap: 1, reason: "context_overflow" }),
      }),
    )
    expect(named.map((b) => b.kind)).toEqual(["notice"])
    expect(named[0].text).toBe(
      "The prompt exceeds the model window. Compressing and trying once.",
    )
    const badJSON = applyEvent(
      [],
      ev({
        seq: 46,
        kind: "model_retry",
        text: JSON.stringify({ attempt: 1, cap: 2, reason: "invalid_tool_json" }),
      }),
    )
    expect(badJSON[0].text).toBe(
      "The model returned a tool call that was not valid JSON. Retrying.",
    )
    const down = applyEvent(
      [],
      ev({
        seq: 47,
        kind: "model_retry",
        text: JSON.stringify({ attempt: 1, cap: 2, reason: "model_unavailable" }),
      }),
    )
    expect(down[0].text).toBe("The model service is unavailable. Retrying.")
    expect(badJSON[0].text).not.toBe(down[0].text)
    const malformedResponse = applyEvent([], ev({ seq: 48, kind: "model_retry", text: JSON.stringify({ attempt: 1, cap: 2, reason: "model_response_invalid" }) }))
    expect(malformedResponse[0].text).toBe("The model service returned a response that could not be decoded. Retrying.")
    expect(malformedResponse[0].text).not.toMatch(/tool call/)

  })

  it("keeps a streamed thought as one block, then closes it when the answer starts", () => {
    let blocks: CompactBlock[] = []
    blocks = applyEvent(blocks, ev({ seq: 50, kind: "reasoning_delta", text: "first" }))
    blocks = applyEvent(blocks, ev({ seq: 51, kind: "reasoning_delta", text: "first\ncloser" }))
    blocks = applyEvent(blocks, ev({ seq: 52, kind: "reasoning", text: "first\ncloser" }))
    expect(blocks).toHaveLength(1)
    expect(blocks[0].kind).toBe("reasoning")
    expect(blocks[0].streaming).toBe(false)
    expect(blocks[0].text).toBe("first\ncloser")
    blocks = applyEvent(blocks, ev({ seq: 53, kind: "delta", text: "hi" }))
    expect(blocks.map((b) => b.kind)).toEqual(["reasoning", "answer"])
  })

  it("does not stack a snapshot that restates the answer already on screen", () => {
    let blocks = applyEvent([], ev({ seq: 60, kind: "agent_message", text: "status update" }))
    blocks = applyEvent(blocks, ev({ seq: 0, kind: "delta", text: "status update" }))
    blocks = applyEvent(blocks, ev({ seq: 0, kind: "delta", text: "status update, continued" }))
    blocks = applyEvent(blocks, ev({ seq: 61, kind: "agent_message", text: "status update, continued" }))
    expect(blocks.map((b) => b.text)).toEqual(["status update, continued"])
    blocks = applyEvent(blocks, ev({ seq: 62, kind: "agent_message", text: "a different line" }))
    expect(blocks.map((b) => b.text)).toEqual(["status update, continued", "a different line"])
  })

  it("keeps the same sentence when a tool sits between the two copies", () => {
    let blocks = applyEvent([], ev({ seq: 70, kind: "agent_message", text: "status update" }))
    blocks = applyEvent(
      blocks,
      ev({ seq: 71, kind: "tool_call", tool_call_id: "c1", text: "exec({\"cmd\":\"true\"})" }),
    )
    blocks = applyEvent(blocks, ev({ seq: 72, kind: "agent_message", text: "status update" }))
    expect(blocks.filter((b) => b.kind === "answer").map((b) => b.text)).toEqual([
      "status update",
      "status update",
    ])
  })

  it("opens a new bubble when the next delta is not the same text so far", () => {
    let blocks = applyEvent([], ev({ seq: 80, kind: "agent_message", text: "status update" }))
    blocks = applyEvent(blocks, ev({ seq: 0, kind: "delta", text: "next" }))
    expect(blocks.map((b) => b.text)).toEqual(["status update", "next"])
  })
})

describe("foldPhoneItems", () => {
  function row(partial: Partial<CompactBlock> & Pick<CompactBlock, "kind">): CompactBlock {
    return { id: partial.id ?? partial.kind, text: partial.text ?? "", ...partial }
  }

  it("keeps an answer visible and splits the fold around it", () => {
    const items = foldPhoneItems([
      row({ id: "u", kind: "user", text: "ask" }),
      row({ id: "r", kind: "reasoning", text: "looking" }),
      row({ id: "a", kind: "answer", text: "mid" }),
      row({ id: "k", kind: "tool", text: "grep", toolName: "grep" }),
      row({ id: "a2", kind: "answer", text: "done" }),
    ])
    expect(items.map((i) => i.type)).toEqual(["block", "work", "block", "work", "block"])
    expect(items[1]).toMatchObject({ type: "work", blocks: [{ id: "r" }] })
    expect(items[2]).toMatchObject({ type: "block", block: { id: "a" } })
    expect(items[3]).toMatchObject({ type: "work", blocks: [{ id: "k" }] })
  })

  it("merges adjacent thoughts and tools, skipping spawn bookkeeping", () => {
    const items = foldPhoneItems([
      row({ id: "r", kind: "reasoning", text: "looking" }),
      row({
        id: "sc",
        kind: "tool",
        toolName: "spawn_agent",
        text: "spawn_agent",
      }),
      row({ id: "sp", kind: "spawn", text: "worker" }),
      row({ id: "k", kind: "tool", text: "read", toolName: "read" }),
      row({ id: "r2", kind: "reasoning", text: "again" }),
      row({ id: "a", kind: "answer", text: "done" }),
    ])
    expect(items).toHaveLength(2)
    expect(items[0]).toMatchObject({
      type: "work",
      blocks: [{ id: "r" }, { id: "k" }, { id: "r2" }],
    })
    expect(items[1]).toMatchObject({ type: "block", block: { id: "a" } })
  })

  it("names the live tail and stays quiet once the turn is idle", () => {
    setLocale("en")
    const thought = row({
      id: "r",
      kind: "reasoning",
      text: "first\ncloser",
      streaming: true,
    })
    expect(phoneWorkTicker([thought], true)?.kind).toBe("thinking")
    expect(phoneWorkTicker([thought], true)?.detail).toBe("closer")
    expect(phoneWorkTicker([thought], false)).toBeNull()

    const read = row({
      id: "rd",
      kind: "tool",
      toolName: "read",
      text: "read",
      args: `{"file_path":"src/lib/appearance.ts"}`,
      pending: true,
    })
    expect(phoneWorkTicker([thought, read], true)).toMatchObject({
      kind: "reading",
      detail: "appearance.ts",
    })

    const idle = row({
      id: "k",
      kind: "tool",
      toolName: "read",
      text: "read",
      pending: false,
    })
    expect(phoneWorkTicker([row({ id: "r2", kind: "reasoning", text: "done" }), idle], true)?.kind).toBe(
      "planning",
    )
    expect(formatPhoneTicker({ kind: "planning", detail: "" })).toBe("Planning next moves")
    const closed = foldPhoneItems([
      row({ id: "r3", kind: "reasoning", text: "first pass" }),
      idle,
      row({ id: "a", kind: "answer", text: "landed" }),
    ])
    expect(phonePlanningTail(closed, true)).toBe(true)
    expect(phonePlanningTail(closed, false)).toBe(false)
    expect(
      phonePlanningTail(
        foldPhoneItems([
          row({ id: "old-work", kind: "reasoning", text: "first pass" }),
          row({ id: "old-answer", kind: "answer", text: "landed" }),
          row({ id: "old-end", kind: "turn_end", text: "2026-10-08T01:01:02Z" }),
        ]),
        true,
      ),
    ).toBe(false)
    expect(
      phonePlanningTail(
        foldPhoneItems([
          row({ id: "r4", kind: "reasoning", text: "first pass" }),
          idle,
          row({ id: "a2", kind: "answer", text: "partial", streaming: true }),
        ]),
        true,
      ),
    ).toBe(false)
    expect(
      phonePlanningTail(
        foldPhoneItems([
          row({ id: "r5", kind: "reasoning", text: "first pass" }),
          idle,
          row({ id: "a3", kind: "answer", text: "landed" }),
          row({ id: "q", kind: "question", text: "which one", pending: true }),
        ]),
        true,
      ),
    ).toBe(false)
    expect(phonePlanningTail(foldPhoneItems([row({ id: "a4", kind: "answer", text: "only" })]), true)).toBe(
      false,
    )
    expect(
      phonePlanningTail(foldPhoneItems([row({ id: "r6", kind: "reasoning", text: "still looking" })]), true),
    ).toBe(false)
    expect(
      phonePlanningTail(
        foldPhoneItems([
          row({ id: "r7", kind: "reasoning", text: "first pass" }),
          row({ id: "p", kind: "tool", toolName: "exec", text: "exec", pending: true }),
          row({ id: "a5", kind: "answer", text: "landed" }),
        ]),
        true,
      ),
    ).toBe(false)
    expect(
      phonePlanningTail(
        foldPhoneItems([
          row({ id: "r8", kind: "reasoning", text: "first pass" }),
          idle,
          row({ id: "a6", kind: "answer", text: "landed" }),
          row({ id: "e", kind: "error", text: "nope" }),
        ]),
        true,
      ),
    ).toBe(false)
    expect(formatPhoneTicker({ kind: "thinking", detail: "" })).toBe("Thinking")
    expect(formatPhoneTicker({ kind: "exec", detail: "printf x" })).toBe("Exec printf x")
  })
})
