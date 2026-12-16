import { describe, expect, it } from "vitest"

import { projectGatewayDelegations } from "./gateway-delegations"
import { MANAGER_ID, emptyTranscript, reduceEvents, type Block } from "./transcript"
import { t } from "./i18n"
import {
  cloudWorkSteps,
  fileLeaf,
  foldTurnItems,
  formatWorkTicker,
  isFoldableBlock,
  isOmittedBlock,
  liveWorkIndex,
  planningTailAfterAnswer,
  workFoldStats,
  workTickerFrames,
  type WorkTickerFrame,
} from "./work-fold"

function block(partial: Partial<Block> & { kind: Block["kind"] }): Block {
  return {
    id: partial.id ?? partial.kind,
    agentId: "manager",
    text: partial.text ?? "",
    turnId: "t1",
    seq: partial.seq ?? 1,
    at: "2026-01-01T00:00:00.000Z",
    ...partial,
  }
}

const user = block({ id: "u", kind: "user", text: "ask", seq: 1 })
const thought = block({
  id: "r",
  kind: "reasoning",
  text: "first pass\nthen a closer look",
  seq: 2,
})
const tool = block({
  id: "k",
  kind: "tool",
  text: "read",
  seq: 3,
  tool: {
    callId: "c1",
    name: "read",
    args: `{"file_path":"notes.md"}`,
    pending: false,
  },
})
const answer = block({ id: "a", kind: "answer", text: "here is the result", seq: 4 })

describe("isOmittedBlock", () => {
  it("keeps image activity until settlement and counts only its actual failure row", () => {
    const pending = { ...tool, tool: { ...tool.tool!, name: "generate_image", pending: true } }
    const settled = (result: string) => ({ ...pending, tool: { ...pending.tool, pending: false, result } })
    expect(workTickerFrames([pending], true)[0]).toMatchObject({ pending: true })
    expect(isOmittedBlock(pending)).toBe(false)
    for (const result of ['{"ok":true}', '{"detail":{"ok":false}}', '{"ok":"false"}']) {
      expect(foldTurnItems([settled(result)], "user")).toEqual([])
    }
    for (const result of ['{ "ok": false }', "Error: unavailable"]) {
      const failure = settled(result)
      expect(isOmittedBlock(failure)).toBe(false)
      expect(workFoldStats([thought, failure])).toMatchObject({ tools: 1, failed: true })
      expect(workTickerFrames([failure], true)[0]).toMatchObject({ kind: "returned", failed: true })
    }
  })

  it("drops registry bookkeeping the chat never showed", () => {
    expect(
      isOmittedBlock(
        block({
          kind: "tool",
          tool: { callId: "c", name: "spawn_agent", args: "{}", pending: false },
        }),
      ),
    ).toBe(true)
    expect(
      isOmittedBlock(
        block({
          kind: "tool",
          tool: { callId: "c", name: "close_agent", args: "{}", pending: false },
        }),
      ),
    ).toBe(true)
    expect(isOmittedBlock(block({ kind: "title", text: "named" }))).toBe(true)
    expect(isFoldableBlock(tool)).toBe(true)
  })
})

describe("foldTurnItems", () => {
  it.each(["user", "developer"] as const)("omits blank answers only from display in %s mode", (mode) => {
    const blank = block({ kind: "answer", id: "blank", text: " \n\t\u3000", streaming: true })
    const image = block({ kind: "user", text: "", images: [{ id: "img", mime: "image/png" }] })
    const recorded = [image, blank, answer]
    expect(foldTurnItems(recorded, mode)).toEqual([
      { type: "block", block: image },
      { type: "block", block: answer },
    ])
    expect(recorded[1].text).toBe(" \n\t\u3000")
    const visible = { ...blank, text: "  Visible content\n" }
    expect(foldTurnItems([visible], mode)).toEqual([{ type: "block", block: visible }])
  })

  it("keeps every row in developer mode", () => {
    const items = foldTurnItems([user, thought, tool, answer], "developer")
    expect(items.map((i) => i.type)).toEqual(["block", "block", "block", "block"])
  })

  it("folds consecutive thinking and tools in front of the final answer", () => {
    const items = foldTurnItems([user, thought, tool, answer], "user")
    expect(items).toHaveLength(3)
    expect(items[0]).toEqual({ type: "block", block: user })
    expect(items[1]?.type).toBe("work")
    if (items[1]?.type !== "work") throw new Error("expected work")
    expect(items[1].blocks.map((b) => b.id)).toEqual(["r", "k"])
    expect(items[2]).toEqual({ type: "block", block: answer })
  })

  it("keeps a mid-turn answer visible and splits the fold around it", () => {
    const mid = block({ id: "mid", kind: "answer", text: "looking", seq: 3 })
    const later = block({
      id: "k2",
      kind: "tool",
      text: "grep",
      seq: 4,
      tool: {
        callId: "c2",
        name: "grep",
        args: `{"pattern":"alpha"}`,
        pending: false,
      },
    })
    const final = block({ id: "a2", kind: "answer", text: "done", seq: 5 })
    const items = foldTurnItems([user, thought, mid, later, final], "user")
    expect(items.map((i) => i.type)).toEqual([
      "block",
      "work",
      "block",
      "work",
      "block",
    ])
    expect(items[1]?.type).toBe("work")
    if (items[1]?.type !== "work") throw new Error("expected work")
    expect(items[1].blocks.map((b) => b.id)).toEqual(["r"])
    expect(items[2]).toEqual({ type: "block", block: mid })
    expect(items[3]?.type).toBe("work")
    if (items[3]?.type !== "work") throw new Error("expected work")
    expect(items[3].blocks.map((b) => b.id)).toEqual(["k2"])
    expect(items[4]).toEqual({ type: "block", block: final })
  })

  it("merges however many adjacent thoughts and tools sit together", () => {
    const t2 = block({ id: "r2", kind: "reasoning", text: "next", seq: 4 })
    const k2 = block({
      id: "k2",
      kind: "tool",
      text: "grep",
      seq: 5,
      tool: {
        callId: "c2",
        name: "grep",
        args: `{"pattern":"alpha"}`,
        pending: false,
      },
    })
    const items = foldTurnItems([user, thought, tool, t2, k2, answer], "user")
    expect(items).toHaveLength(3)
    expect(items[1]?.type).toBe("work")
    if (items[1]?.type !== "work") throw new Error("expected work")
    expect(items[1].blocks.map((b) => b.id)).toEqual(["r", "k", "r2", "k2"])
    expect(items[2]).toEqual({ type: "block", block: answer })
  })

  it("keeps a live trailing answer visible so the reply is not swallowed", () => {
    const live = block({
      id: "live",
      kind: "answer",
      text: "writing",
      seq: 4,
      streaming: true,
    })
    const items = foldTurnItems([user, tool, live], "user")
    expect(items[1]?.type).toBe("work")
    expect(items[2]).toEqual({ type: "block", block: live })
  })

  it("splits the fold around a tool-round cap the human has to answer", () => {
    const cap = block({
      id: "c",
      kind: "confirm",
      text: "limit",
      seq: 3,
      confirm: { limit: 8, extendBy: 8, pending: true },
    })
    const items = foldTurnItems([user, thought, cap, tool, answer], "user")
    expect(items.map((i) => i.type)).toEqual([
      "block",
      "work",
      "block",
      "work",
      "block",
    ])
    expect(items[2]).toEqual({ type: "block", block: cap })
  })

  it("splits the fold around a question the human has to answer", () => {
    const ask = block({ id: "q", kind: "question", text: "pick", seq: 3, question: { callId: "q", questions: [], pending: true } })
    const items = foldTurnItems([user, thought, ask, tool, answer], "user")
    expect(items.map((i) => i.type)).toEqual([
      "block",
      "work",
      "block",
      "work",
      "block",
    ])
    expect(items[2]).toEqual({ type: "block", block: ask })
  })

  it("does not invent a fold for a plain reply", () => {
    const items = foldTurnItems([user, answer], "user")
    expect(items).toEqual([
      { type: "block", block: user },
      { type: "block", block: answer },
    ])
  })

  it("skips spawn_agent so a work group is not an empty husk", () => {
    const spawnCall = block({
      id: "sc",
      kind: "tool",
      seq: 2,
      tool: { callId: "c", name: "spawn_agent", args: "{}", pending: false },
    })
    const spawn = block({
      id: "sp",
      kind: "spawn",
      seq: 3,
      spawn: { agentId: "a-1", role: "researcher" },
    })
    const items = foldTurnItems([user, spawnCall, spawn, answer], "user")
    expect(items[1]?.type).toBe("work")
    if (items[1]?.type !== "work") throw new Error("expected work")
    expect(items[1].blocks.map((b) => b.id)).toEqual(["sp"])
  })

  it("keeps a spawn_agent that is still being written", () => {
    const spawnCall = block({
      id: "sc",
      kind: "tool",
      seq: 2,
      tool: { callId: "c", name: "spawn_agent", args: "", pending: true, writing: 1200 },
    })
    expect(isOmittedBlock(spawnCall)).toBe(false)
    const items = foldTurnItems([user, spawnCall], "user")
    expect(items[1]?.type).toBe("work")
    expect(workTickerFrames([spawnCall], true)[0]).toMatchObject({
      kind: "writing",
      detail: "spawn_agent\n1200",
    })
  })
})

it("localizes the live tool label while preserving unknown names and input values", () => {
  for (const [name, label] of [["wait_agents", "等待子代理"], ["open_task_panel", "打开任务面板"], ["vendor_lookup", "vendor_lookup"]]) {
    const call = block({ kind: "tool", tool: { callId: "c", name, args: '{"plugin_id":"example-panel"}', pending: true } })
    expect(workTickerFrames([call], true, "zh")[0]?.detail).toContain(label)
  }
})

describe("workFoldStats", () => {
  it("uses the same structured failure as the tool details and excludes quiet calls", () => {
    const failed = block({ kind: "tool", tool: {
      callId: "run", name: "exec", args: "{}", pending: false, result: '{"exit_code":2,"stderr":"private output"}',
    } })
    expect(workFoldStats([failed, { ...failed, quiet: true }])).toEqual({
      thoughts: 0, tools: 1, failed: true, live: false,
    })
    expect(workTickerFrames([failed], true)[0]).toMatchObject({ kind: "returned", failed: true, detail: "exec" })
  })

  it("counts thoughts and tools and notices a live call", () => {
    const pending = block({
      id: "p",
      kind: "tool",
      tool: {
        callId: "c",
        name: "read",
        args: `{"file_path":"a.ts"}`,
        pending: true,
      },
    })
    expect(workFoldStats([thought, pending])).toEqual({
      thoughts: 1,
      tools: 1,
      failed: false,
      live: true,
    })
  })

  it("counts native Responses lifecycle snapshots once per model call and tool id", () => {
    const firstInProgress = block({
      id: "ws-1-in-progress",
      kind: "notice",
      seq: 1,
      cloudTool: { type: "web_search_call", id: "ws_1", status: "in_progress", llm_call_id: 7 },
    })
    const firstCompleted = block({
      id: "ws-1-completed",
      kind: "notice",
      seq: 2,
      cloudTool: { type: "web_search_call", id: "ws_1", status: "completed", llm_call_id: 7 },
    })
    const secondCallSameId = block({
      id: "ws-1-next-call",
      kind: "notice",
      seq: 3,
      cloudTool: { type: "web_search_call", id: "ws_1", status: "failed", llm_call_id: 8 },
    })
    expect(workFoldStats([firstInProgress, firstCompleted])).toEqual({
      thoughts: 0, tools: 1, failed: false, live: false,
    })
    expect(workFoldStats([firstInProgress, firstCompleted, secondCallSameId])).toEqual({
      thoughts: 0, tools: 2, failed: true, live: false,
    })
  })
})

describe("workTickerFrames", () => {
  it("tracks a delegated call, its receipt and a new parent stage without revealing child output", () => {
    const gateway = { type: "aigateway.tool", status: "running" }
    const child = block({ id: "child", seq: 4, kind: "notice", cloudTool: {
      ...gateway, tool_name: "data_005", arguments: "private", status: "completed",
    } })
    const parent = block({ id: "parent", seq: 1, kind: "notice", gatewayChildren: [child], cloudTool: {
      ...gateway, tool_name: "Review", stage: "using_tools",
    } })
    const frame = (row: Block) => workTickerFrames([row], true, "zh")[0]
    expect(frame(parent)).toMatchObject({ detail: "核对备案信息 · 已完成", pending: false })
    expect(frame({ ...parent, cloudTool: { ...parent.cloudTool, stage: "reviewing_results" } })?.detail).toMatch(/^Review · /)
    expect(frame({ ...parent, gatewayChildren: [child, { ...thought, seq: 5, streaming: true }] }))
      .toMatchObject({ kind: "thinking", detail: "" })
    expect(frame({ ...parent, gatewayChildren: [{ ...child, quiet: true }] })?.detail).toMatch(/^Review · /)
  })

  it("restarts the cloud wait hint from the latest delegation stage receipt", () => {
    const gateway = { type: "aigateway.tool", status: "running" }
    const child = block({ id: "child", seq: 4, at: "2026-01-01T00:00:02Z", kind: "notice", cloudTool: {
      ...gateway, tool_name: "data_005", status: "completed",
    } })
    const frame = (receiptAt?: string) => workTickerFrames([block({
      id: "parent", seq: 1, kind: "notice", gatewayChildren: [child], receiptAt, cloudTool: {
        ...gateway, tool_name: "Review", stage: "using_tools",
      },
    })], true, "zh")[0]
    expect(frame(undefined)).toMatchObject({ waitingSince: "2026-01-01T00:00:02Z" })
    expect(frame("2026-01-01T00:00:10Z")).toMatchObject({ waitingSince: "2026-01-01T00:00:10Z" })
  })

  it("keeps streaming cloud reasoning ahead of an older child completion when chunks coalesce", () => {
    const base = { thread_id: "th", turn_id: "t1", agent_id: MANAGER_ID, kind: "builtin_tool" } as const
    const gateway = { type: "aigateway.tool", request_id: "req-1" }
    const state = reduceEvents(emptyTranscript(), [
      { ...base, seq: 1, created_at: "2026-01-01T00:00:01Z", text: JSON.stringify({ ...gateway, id: "parent", agent: true, tool_name: "Review", status: "running", stage: "using_tools" }) },
      { ...base, seq: 2, created_at: "2026-01-01T00:00:02Z", text: JSON.stringify({ ...gateway, id: "child", parent_call_id: "parent", tool_name: "data_005", status: "started" }) },
      { ...base, seq: 3, created_at: "2026-01-01T00:00:03Z", text: JSON.stringify({ ...gateway, id: "parent", agent: true, tool_name: "Review", status: "running", schema: "agent_reasoning.v2", text: "First chunk. ", event_index: 1 }) },
      { ...base, seq: 4, created_at: "2026-01-01T00:00:04Z", text: JSON.stringify({ ...gateway, id: "child", parent_call_id: "parent", tool_name: "data_005", status: "completed" }) },
      { ...base, seq: 5, created_at: "2026-01-01T00:00:05Z", text: JSON.stringify({ ...gateway, id: "parent", agent: true, tool_name: "Review", status: "running", schema: "agent_reasoning.v2", text: "Second chunk.", event_index: 2 }) },
    ])
    const [projected] = projectGatewayDelegations(state.agents[MANAGER_ID].blocks)
    const reasoning = projected?.gatewayChildren?.find((c) => c.kind === "reasoning")
    expect(reasoning?.seq).toBe(3)
    expect(reasoning?.receiptSeq).toBe(5)
    expect(reasoning?.text).toBe("First chunk. Second chunk.")
    expect(workTickerFrames([projected!], true, "en")[0]).toMatchObject({ kind: "thinking", detail: "", pending: true })
  })

  it("keeps the private thought out of the streaming activity label", () => {
    const later = block({
      id: "r2",
      kind: "reasoning",
      text: "first pass\nthen a closer look",
      seq: 5,
      streaming: true,
    })
    const frames = workTickerFrames([tool, later], true)
    expect(frames).toHaveLength(1)
    expect(frames[0]?.kind).toBe("thinking")
    expect(frames[0]?.detail).toBe("")
  })

  it("reads as Reading / Editing / Exec while a tool is in flight", () => {
    const read = block({
      id: "rd",
      kind: "tool",
      tool: {
        callId: "c",
        name: "read",
        args: `{"file_path":"src/lib/appearance.ts"}`,
        pending: true,
      },
    })
    expect(workTickerFrames([read], true)[0]).toMatchObject({
      kind: "reading",
      detail: "appearance.ts",
    })

    const edit = block({
      id: "ed",
      kind: "tool",
      tool: {
        callId: "c",
        name: "edit",
        args: `{"file_path":"frontend/src/index.css"}`,
        pending: true,
      },
    })
    expect(workTickerFrames([edit], true)[0]).toMatchObject({
      kind: "editing",
      detail: "index.css",
    })

    const write = block({
      id: "wr",
      kind: "tool",
      tool: {
        callId: "c",
        name: "write",
        args: `{"file_path":"notes/out.md"}`,
        pending: true,
      },
    })
    expect(workTickerFrames([write], true)[0]).toMatchObject({
      kind: "editing",
      detail: "out.md",
    })

    const exec = block({
      id: "e",
      kind: "tool",
      tool: {
        callId: "c",
        name: "exec",
        args: `{"command":"printf x"}`,
        pending: true,
      },
    })
    expect(workTickerFrames([exec], true)[0]).toMatchObject({
      kind: "exec",
      detail: "printf x",
    })
  })

  it("keeps Planning off a fold an answer already follows", () => {
    const items = foldTurnItems(
      [
        thought,
        tool,
        block({ id: "n", kind: "notice", text: "Memory updated.", seq: 4 }),
        block({ ...answer, seq: 5 }),
      ],
      "user",
    )
    expect(liveWorkIndex(items, true)).toBe(-1)
    expect(liveWorkIndex(items, false)).toBe(-1)
    expect(liveWorkIndex(foldTurnItems([answer], "user"), true)).toBe(-1)
    expect(planningTailAfterAnswer(items, true)).toBe(true)
    expect(planningTailAfterAnswer(items, false)).toBe(false)

    const streaming = foldTurnItems(
      [thought, tool, block({ ...answer, streaming: true })],
      "user",
    )
    expect(planningTailAfterAnswer(streaming, true)).toBe(false)

    const asked = foldTurnItems(
      [
        thought,
        tool,
        answer,
        block({ id: "q", kind: "question", text: "which one", seq: 5, question: { callId: "q", questions: [], pending: true } }),
      ],
      "user",
    )
    expect(planningTailAfterAnswer(asked, true)).toBe(false)

    const pending = foldTurnItems(
      [
        thought,
        block({
          id: "p",
          kind: "tool",
          seq: 3,
          tool: {
            callId: "c",
            name: "exec",
            args: `{"command":"printf x"}`,
            pending: true,
          },
        }),
        answer,
      ],
      "user",
    )
    expect(planningTailAfterAnswer(pending, true)).toBe(false)
    expect(planningTailAfterAnswer(foldTurnItems([answer], "user"), true)).toBe(false)
    expect(
      planningTailAfterAnswer(
        foldTurnItems(
          [thought, block({ id: "n2", kind: "notice", text: "Memory updated.", seq: 4 })],
          "user",
        ),
        true,
      ),
    ).toBe(false)
    expect(liveWorkIndex(foldTurnItems([thought, tool], "user"), true)).toBe(0)
  })

  it("uses Planning next moves in the gap between model turns", () => {
    const frames = workTickerFrames([thought, tool], true)
    expect(frames).toHaveLength(1)
    expect(frames[0]?.kind).toBe("planning")
  })

  it("does not invent a live ticker once the turn is idle", () => {
    expect(workTickerFrames([thought, tool], false)).toEqual([])
    const leftover = block({
      id: "p",
      kind: "tool",
      tool: {
        callId: "c",
        name: "exec",
        args: `{"command":"sleep 30"}`,
        pending: true,
      },
    })
    expect(workTickerFrames([leftover], false)).toEqual([])
  })

  it("lets a pending tool beat a thought that is still streaming", () => {
    const liveThought = block({
      id: "r-live",
      kind: "reasoning",
      text: "still looking",
      streaming: true,
      seq: 2,
    })
    const edit = block({
      id: "ed",
      kind: "tool",
      seq: 3,
      tool: {
        callId: "c",
        name: "edit",
        args: `{"file_path":"src/lib/appearance.ts"}`,
        pending: true,
      },
    })
    expect(workTickerFrames([liveThought, edit], true)[0]).toMatchObject({
      kind: "editing",
      detail: "appearance.ts",
    })
  })
})

describe("fileLeaf", () => {
  it("keeps the basename so the ticker is a file, not a workspace path", () => {
    expect(fileLeaf("frontend/src/lib/appearance.ts")).toBe("appearance.ts")
    expect(fileLeaf("C:\\tmp\\notes.md")).toBe("notes.md")
    expect(fileLeaf("")).toBe("")
  })
})

describe("formatWorkTicker", () => {
  const en = (key: Parameters<typeof t>[1], vars?: Parameters<typeof t>[2]) =>
    t("en", key, vars)

  function frame(partial: Partial<WorkTickerFrame> & { kind: WorkTickerFrame["kind"] }): WorkTickerFrame {
    return {
      id: partial.id ?? partial.kind,
      detail: partial.detail ?? "",
      pending: partial.pending ?? true,
      failed: partial.failed ?? false,
      ...partial,
    }
  }

  it("uses Cursor's thinking / planning / file / exec lines", () => {
    expect(formatWorkTicker(frame({ kind: "thinking", detail: "" }), en)).toBe(
      "Thinking",
    )
    expect(
      formatWorkTicker(frame({ kind: "thinking", detail: "then a closer look" }), en),
    ).toBe("Thinking")
    expect(formatWorkTicker(frame({ kind: "planning" }), en)).toBe(
      "Planning next moves",
    )
    expect(
      formatWorkTicker(frame({ kind: "editing", detail: "appearance.ts" }), en),
    ).toBe("Editing appearance.ts")
    expect(
      formatWorkTicker(frame({ kind: "reading", detail: "index.css" }), en),
    ).toBe("Reading index.css")
    expect(formatWorkTicker(frame({ kind: "exec", detail: "printf x" }), en)).toBe(
      "Exec printf x",
    )
  })
})

describe("cloudWorkSteps", () => {
  it("keeps every reasoning block in its own step while streaming and after settling", () => {
    const t1 = { ...tool, id: "t1", seq: 1 }
    const rStreaming = { ...thought, id: "r2", seq: 2, streaming: true }
    const rSettled = { ...thought, id: "r2", seq: 2, streaming: false }
    const t2 = { ...tool, id: "t2", seq: 3 }
    const t3 = { ...tool, id: "t3", seq: 4 }
    const r3 = { ...thought, id: "r3", seq: 5, streaming: false }

    expect(cloudWorkSteps([t1, rStreaming]).map((s) => s.blocks.map((b) => b.id))).toEqual([
      ["t1"],
      ["r2"],
    ])
    expect(cloudWorkSteps([t1, rSettled]).map((s) => s.blocks.map((b) => b.id))).toEqual([
      ["t1"],
      ["r2"],
    ])
    expect(cloudWorkSteps([rSettled, t2, t3, r3]).map((s) => s.blocks.map((b) => b.id))).toEqual([
      ["r2"],
      ["t2", "t3"],
      ["r3"],
    ])
  })

  it("keeps consecutive calls together across changes of execution location", () => {
    const hosted = (id: string, status: "completed" | "failed") => block({
      id,
      kind: "notice",
      cloudTool: { type: "aigateway.tool", request_id: "r1", id, tool_name: "hosted_tool", status },
    })
    const calls = [
      tool, hosted("first-cloud", "failed"), { ...tool, id: "second" }, { ...tool, id: "third" },
      hosted("second-cloud", "completed"), hosted("third-cloud", "failed"), { ...tool, id: "last" },
    ].map((call, index) => ({ ...call, seq: index + 1 }))
    const steps = cloudWorkSteps(calls)
    expect(steps).toEqual([{ blocks: calls }])
    expect(workFoldStats(steps[0].blocks)).toMatchObject({ tools: 7, failed: true })
  })

  it("keeps child calls before the first cloud message as an un-narrated prefix step", () => {
    const gateway = { type: "aigateway.tool", request_id: "r1" }
    const firstCall = block({ id: "c1", kind: "notice", seq: 2, cloudTool: { ...gateway, id: "c1", parent_call_id: "p", tool_name: "Lookup", status: "completed" } })
    const note = block({ id: "note", kind: "answer", seq: 3, text: "Checked first source; checking second.", streaming: false })
    const secondCall = block({ id: "c2", kind: "notice", seq: 4, cloudTool: { ...gateway, id: "c2", parent_call_id: "p", tool_name: "Verify", status: "completed" } })
    const parent = block({
      id: "p",
      kind: "notice",
      seq: 1,
      cloudTool: { ...gateway, id: "p", agent: true, tool_name: "Review", status: "completed" },
      gatewayChildren: [firstCall, note, secondCall],
    })
    const steps = cloudWorkSteps([parent])
    expect(steps).toHaveLength(2)
    expect(steps[0].note).toBeUndefined()
    expect(steps[0].continued).toBe(true)
    expect(steps[0].blocks[0].gatewayChildren?.map(c => c.id)).toEqual(["c1"])
    expect(steps[1].note?.id).toBe("note")
    expect(steps[1].continued).toBe(false)
    expect(steps[1].blocks[0].gatewayChildren?.map(c => c.id)).toEqual(["note", "c2"])
  })
})
