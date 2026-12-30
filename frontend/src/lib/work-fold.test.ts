import { describe, expect, it } from "vitest"

import type { Block } from "./transcript"
import { t } from "./i18n"
import { toolPaths } from "./tool-paths"
import {
  fileLeaf,
  foldTurnItems,
  formatWorkTicker,
  isFoldableBlock,
  isOmittedBlock,
  liveWorkIndex,
  openingAnswerId,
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
      expect(workTickerFrames([failure], true)[0]).toMatchObject({ kind: "planning", failed: false })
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
})

describe("workTickerFrames", () => {
  it("marquees thinking text while a thought is still streaming", () => {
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
    expect(frames[0]?.detail).toBe("then a closer look")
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

  it("decides the opening anchor from visible tail ownership across execution, waiting interactions, cancellation, and failure", () => {
    const cloud = (status: string, quiet = false) =>
      block({
        id: `c-${status}`,
        kind: "notice",
        text: `mcp_fofa_search · ${status}`,
        seq: 6,
        quiet,
        cloudTool: { type: "aigateway.tool", request_id: "r1", id: "ct1", name: "mcp_fofa_search", status },
      })
    const a2 = block({ ...answer, id: "a2", seq: 8 })
    const err = block({ id: "e1", kind: "error", text: "model failed", seq: 7 })
    const pendingAsk = block({
      id: "q1",
      kind: "question",
      text: "ask_user",
      seq: 6,
      question: { callId: "ask1", questions: [{ id: "q", prompt: "Choose", options: [{ id: "a", label: "A" }, { id: "b", label: "B" }] }], pending: true, waitSeq: 6 },
    })
    const answeredAsk = block({
      ...pendingAsk,
      question: { ...pendingAsk.question!, pending: false, answers: { q: "A" } },
    })
    const pendingConfirm = block({ id: "cf1", kind: "confirm", text: "{}", seq: 6, confirm: { limit: 8, extendBy: 4, pending: true } })
    const continuedConfirm = block({ id: "cf1", kind: "confirm", text: "{}", seq: 6, confirm: { limit: 8, extendBy: 4, pending: false, continued: true } })
    const declinedConfirm = block({ id: "cf1", kind: "confirm", text: "{}", seq: 6, confirm: { limit: 8, extendBy: 4, pending: false, continued: false } })
    const activeBackoff = block({ id: "bf1", kind: "notice", text: "Waiting 5s", seq: 6, backoff: { scope: "origin", callers: [{ agentId: "manager", seq: 6 }] } })
    const resolvedBackoff = block({ id: "bf2", kind: "notice", text: "Waiting 5s", seq: 6, backoff: { scope: "origin", resolvedAt: 7, callers: [{ agentId: "manager", seq: 6 }] } })
    const retryNotice = block({ id: "rt1", kind: "notice", text: "Retrying", seq: 7, retryNotice: true })

    // Running cloud tools (all statuses) yield to tail; normal done restores anchor; liveWorkIndex stays -1.
    for (const status of ["started", "running", "completed", "failed"]) {
      const items = foldTurnItems([thought, answer, cloud(status)], "user")
      expect(openingAnswerId(items, answer.id, { running: true, status: "running" })).toBeUndefined()
      expect(openingAnswerId(items, answer.id, { running: false, status: "done" })).toBe(answer.id)
      expect(liveWorkIndex(items, true)).toBe(-1)
    }

    // Quiet cloud tools, earlier cloud tools before the answer, resolved backoff, and plain notices keep the answer anchored.
    expect(openingAnswerId(foldTurnItems([thought, answer, cloud("started", true)], "user"), answer.id, { running: true, status: "running" })).toBe(answer.id)
    expect(openingAnswerId(foldTurnItems([thought, cloud("completed"), answer], "user"), answer.id, { running: true, status: "running" })).toBe(answer.id)
    expect(openingAnswerId(foldTurnItems([thought, answer, resolvedBackoff], "user"), answer.id, { running: true, status: "running" })).toBe(answer.id)
    expect(openingAnswerId(foldTurnItems([thought, answer, block({ id: "n", kind: "notice", text: "Standing objective completed.", seq: 6 })], "user"), answer.id, { running: false, status: "done" })).toBe(answer.id)

    // Turn failures (with or without tools) yield to bottom so error and Retry stay visible.
    expect(openingAnswerId(foldTurnItems([thought, answer, tool, err], "user"), answer.id, { running: false, status: "error" })).toBeUndefined()
    expect(openingAnswerId(foldTurnItems([thought, answer, err], "user"), answer.id, { running: false, status: "error" })).toBeUndefined()
    expect(openingAnswerId(foldTurnItems([thought, answer], "user"), answer.id, { running: false, status: "error" })).toBeUndefined()

    // Pending interactions and active retry/backoff yield to tail; a newer answer after them anchors itself.
    expect(openingAnswerId(foldTurnItems([thought, answer, pendingAsk], "user"), answer.id, { running: true, status: "running" })).toBeUndefined()
    expect(openingAnswerId(foldTurnItems([thought, answer, answeredAsk], "user"), answer.id, { running: true, status: "running" })).toBeUndefined()
    expect(openingAnswerId(foldTurnItems([thought, answer, answeredAsk, a2], "user"), a2.id, { running: false, status: "done" })).toBe(a2.id)
    expect(openingAnswerId(foldTurnItems([thought, answer, pendingConfirm], "user"), answer.id, { running: true, status: "running" })).toBeUndefined()
    expect(openingAnswerId(foldTurnItems([thought, answer, continuedConfirm], "user"), answer.id, { running: true, status: "running" })).toBeUndefined()
    expect(openingAnswerId(foldTurnItems([thought, answer, continuedConfirm, a2], "user"), a2.id, { running: false, status: "done" })).toBe(a2.id)
    expect(openingAnswerId(foldTurnItems([thought, answer, declinedConfirm], "user"), answer.id, { running: false, status: "done" })).toBeUndefined()
    expect(openingAnswerId(foldTurnItems([thought, answer, activeBackoff], "user"), answer.id, { running: true, status: "running" })).toBeUndefined()
    expect(openingAnswerId(foldTurnItems([thought, answer, retryNotice], "user"), answer.id, { running: true, status: "running" })).toBeUndefined()
    expect(openingAnswerId(foldTurnItems([thought, answer, activeBackoff, retryNotice, a2], "user"), a2.id, { running: false, status: "done" })).toBe(a2.id)

    // Manual Stop keeps the tail if stopped after tools, but preserves the answer opening if stopped while reading it.
    expect(openingAnswerId(foldTurnItems([thought, answer, tool, block({ id: "c", kind: "notice", text: "interrupted", seq: 7 })], "user"), answer.id, { running: false, status: "cancelled" })).toBeUndefined()
    expect(openingAnswerId(foldTurnItems([thought, answer, block({ id: "c", kind: "notice", text: "interrupted", seq: 7 })], "user"), answer.id, { running: false, status: "cancelled" })).toBe(answer.id)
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
    ).toBe("then a closer look")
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

it("keeps execution paths compact on the live activity line", () => {
  const paths = toolPaths("/tasks/a", "/shared")
  const args = JSON.stringify({ command: "ROOT=/tasks/a/work cat '/shared/readme'" })
  const pending = { ...tool, tool: { ...tool.tool!, name: "exec", args, pending: true } }
  expect(workTickerFrames([pending], true, "en", paths)[0].detail).toBe("ROOT=./work cat '@/readme'")
  expect(pending.tool.args).toBe(args)
})

describe("openingAnswerId priorAttempt", () => {
  it("suppresses a prior-attempt answer across running, stopped, and done while still anchoring a new answer or same-attempt done", () => {
    const oldAnswer = block({ id: "m1", kind: "answer", text: "old partial", seq: 2, priorAttempt: true })
    const sameAttemptAnswer = block({ id: "m1-same", kind: "answer", text: "same attempt", seq: 2 })
    const newAnswer = block({ id: "m2", kind: "answer", text: "new reply", seq: 5 })
    const itemsOld = foldTurnItems([user, oldAnswer], "user")
    expect(openingAnswerId(itemsOld, "m1", { running: true, status: "running" })).toBeUndefined()
    expect(openingAnswerId(itemsOld, "m1", { running: false, status: "cancelled" })).toBeUndefined()
    expect(openingAnswerId(itemsOld, "m1", { running: false, status: "done" })).toBeUndefined()
    const itemsSame = foldTurnItems([user, sameAttemptAnswer, tool], "user")
    expect(openingAnswerId(itemsSame, "m1-same", { running: false, status: "done" })).toBe("m1-same")
    const itemsNew = foldTurnItems([user, oldAnswer, newAnswer], "user")
    expect(openingAnswerId(itemsNew, "m2", { running: true, status: "running" })).toBe("m2")
    expect(openingAnswerId(itemsNew, "m2", { running: false, status: "cancelled" })).toBe("m2")
  })

  it("does not re-anchor an earlier answer when a visible generated image follows it, while anchoring a newer answer after the image", () => {
    const m1 = block({ id: "m1", kind: "answer", text: "Long commentary", seq: 2 })
    const genDoneTool = block({
      id: "t-img",
      kind: "tool",
      seq: 3,
      tool: { callId: "img1", name: "generate_image", args: '{"prompt":"arch"}', result: '{"ok":true}', pending: false, failed: false },
    })
    const imgBlock = block({
      id: "img-card",
      kind: "image_generation",
      seq: 4,
      imageGeneration: { id: "img-card", status: "completed", seq: 4, media: { id: "m_1", name: "arch.png", mime: "image/png" } },
    })
    const m2 = block({ id: "m2", kind: "answer", text: "Follow-up summary", seq: 5 })

    const withImg = foldTurnItems([user, m1, genDoneTool, imgBlock], "user")
    expect(openingAnswerId(withImg, "m1", { running: true, status: "running" })).toBeUndefined()
    expect(openingAnswerId(withImg, "m1", { running: false, status: "done" })).toBeUndefined()

    const withNewerAnswer = foldTurnItems([user, m1, genDoneTool, imgBlock, m2], "user")
    expect(openingAnswerId(withNewerAnswer, "m2", { running: true, status: "running" })).toBe("m2")
    expect(openingAnswerId(withNewerAnswer, "m2", { running: false, status: "done" })).toBe("m2")
  })

  it("lets only visible unrecovered output_limit receipts own the tail while leaving recovered, quiet, superseded, and non-output_limit receipts anchored", () => {
    const m1 = block({ id: "m1", kind: "answer", text: "Truncated long answer", seq: 2 })
    const m2 = block({ id: "m2", kind: "answer", text: "Fresh long answer", seq: 5 })
    const receipt = (
      reason: NonNullable<Block["generation"]>["reason"],
      recovery: NonNullable<Block["generation"]>["recovery"],
      quiet = false,
    ) =>
      block({
        id: `generation:${reason}:${recovery}`,
        kind: "notice",
        text: "",
        seq: 3,
        quiet,
        generation: { reason, detail: "output budget reached", recovery, seq: 3 },
      })

    for (const recovery of ["none", "pending"] as const) {
      const items = foldTurnItems([user, m1, receipt("output_limit", recovery)], "user")
      expect(openingAnswerId(items, "m1", { running: true, status: "running" })).toBeUndefined()
      expect(openingAnswerId(items, "m1", { running: false, status: "done" })).toBeUndefined()
    }

    for (const reason of ["model_error", "cancelled", "timeout"] as const) {
      const items = foldTurnItems([user, m1, receipt(reason, "none")], "user")
      expect(openingAnswerId(items, "m1", { running: true, status: "running" })).toBe("m1")
      expect(openingAnswerId(items, "m1", { running: false, status: "done" })).toBe("m1")
      expect(openingAnswerId(items, "m1", { running: false, status: "cancelled" })).toBe("m1")
    }

    const recovered = foldTurnItems([user, m1, receipt("output_limit", "recovered")], "user")
    expect(openingAnswerId(recovered, "m1", { running: true, status: "running" })).toBe("m1")
    expect(openingAnswerId(recovered, "m1", { running: false, status: "done" })).toBe("m1")

    const quietNotice = foldTurnItems([user, m1, receipt("output_limit", "none", true)], "user")
    expect(openingAnswerId(quietNotice, "m1", { running: false, status: "done" })).toBe("m1")

    const superseded = foldTurnItems([user, m1, receipt("output_limit", "none"), m2], "user")
    expect(openingAnswerId(superseded, "m2", { running: true, status: "running" })).toBe("m2")
    expect(openingAnswerId(superseded, "m2", { running: false, status: "done" })).toBe("m2")
  })
})
