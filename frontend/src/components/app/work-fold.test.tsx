import { readFileSync } from "node:fs"
import { join } from "node:path"

import { act, fireEvent, render, screen } from "@testing-library/react"
import { describe, expect, it } from "vitest"

import { CloudToolNotice } from "./cloud-tool-notice"
import { WorkFold, TurnBlockList } from "./work-fold"
import { revealBlockIds } from "@/lib/find"
import { emptyTranscript, MANAGER_ID, reduceEvent, type Block } from "@/lib/transcript"
import { useApp } from "@/store/app"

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

function paint(b: Block) {
  return <div data-testid={`row-${b.id}`}>{b.kind}</div>
}

describe("WorkFold live ticker", () => {
  const completedTool = block({ kind: "tool", tool: { callId: "read", name: "read", args: "{}", pending: false, result: "done" } })

  it("keeps an incoming peer message outside closed work during delivery and replay", () => {
    const ev = { thread_id: "recipient", turn_id: "t1", kind: "task_message", agent_id: MANAGER_ID,
      seq: 3, source_thread_id: "peer", source_turn_id: "source", text: "coordination", created_at: "2026-01-01T00:00:00Z" }
    const peer = reduceEvent(emptyTranscript(), ev).agents[MANAGER_ID].blocks[0]
    const similar = block({ kind: "notice", text: peer.text, id: "diagnostic" })
    const answer = block({ kind: "answer", text: "result", seq: 4 })
    const blocks = [similar, peer, answer]
    const { rerender } = render(<TurnBlockList mode="user" running blocks={blocks} renderBlock={paint} />)
    expect(screen.getByTestId("row-diagnostic")).toBeVisible()
    expect(screen.getByTestId(`row-${peer.id}`)).toBeVisible()
    rerender(<TurnBlockList mode="user" completedAnswer={answer.id} blocks={blocks} renderBlock={paint} />)
    expect(screen.getByTestId("turn-process")).toHaveAttribute("aria-expanded", "false")
    expect(screen.queryByTestId("row-diagnostic")).toBeNull()
    expect(screen.getByTestId(`row-${peer.id}`)).toBeVisible()
  })

  it("keeps new groups closed independently of progress and earlier disclosure choices", () => {
    const prior = { ...completedTool, id: "prior-tool" }
    const mcp = block({
      kind: "tool",
      tool: { callId: "c", name: "mcp_local_check_012345abcdef", args: "{}", pending: true },
    })
    const { rerender } = render(<TurnBlockList mode="user" running blocks={[prior, mcp]} renderBlock={paint} />)
    const fold = screen.getByTestId("work-fold")
    expect(fold).toHaveAttribute("aria-expanded", "false")
    expect(screen.queryByTestId("row-prior-tool")).toBeNull()
    expect(fold).toHaveTextContent("Waiting for MCP progress…")
    rerender(<TurnBlockList mode="user" running blocks={[prior, {
      ...mcp, tool: { ...mcp.tool!, progress: "error: retrying one source" },
    }]} renderBlock={paint} />)
    expect(fold).toHaveTextContent("MCP progress · error: retrying one source")
    expect(fold).not.toHaveAttribute("aria-invalid")
    expect(fold).toHaveAttribute("aria-expanded", "false")
    fireEvent.click(fold)
    expect(screen.getByTestId("row-prior-tool")).toBeVisible()
    rerender(<TurnBlockList mode="user" running blocks={[prior, mcp,
      block({ id: "update", kind: "answer", text: "Progress" }),
      { ...prior, id: "next-prior" }, { ...mcp, id: "next-tool" },
    ]} renderBlock={paint} />)
    expect(screen.getAllByTestId("work-fold")).toHaveLength(2)
    expect(screen.getByTestId("row-update")).toBeVisible()
    expect(fold).toHaveAttribute("aria-expanded", "true")
    const next = screen.getAllByTestId("work-fold")[1]
    expect(next).toHaveAttribute("aria-expanded", "false")
    fireEvent.click(next)
    expect(screen.getByTestId("row-next-tool")).toBeVisible()
  })

  it("keeps pending questions, confirmations and retry errors reachable while the process is closed", () => {
    const question = block({ kind: "question", question: { callId: "ask", questions: [], pending: true } })
    const confirm = block({ kind: "confirm", confirm: { limit: 4, extendBy: 2, pending: true } })
    const visible = [block({ kind: "user" }), question, confirm, block({ kind: "error" })]
    const work = [completedTool, { ...completedTool, id: "tool-2" }]
    const { rerender } = render(<TurnBlockList mode="user" running blocks={[...work, ...visible]} renderBlock={paint} />)
    expect(screen.getByTestId("work-fold")).toHaveAttribute("aria-expanded", "false")
    expect(screen.queryByTestId("swap-line")).toBeNull()
    for (const row of visible) expect(screen.getByTestId(`row-${row.id}`)).toBeVisible()
    expect(screen.queryByTestId("row-tool")).toBeNull()
    rerender(<TurnBlockList mode="user" completedWithoutAnswer blocks={[...work,
      { ...question, question: { ...question.question!, pending: false } },
      { ...confirm, confirm: { ...confirm.confirm!, pending: false, continued: true } },
    ]} renderBlock={paint} />)
    expect(screen.queryByTestId("row-question")).toBeNull()
    expect(screen.queryByTestId("row-confirm")).toBeNull()
  })

  it("lets an intermediate answer shrink inside the open execution process", () => {
    // A nowrap shell line used to size the process grid, and overflow:clip
    // then cut the prose on one line.
    render(<TurnBlockList mode="user" completedAnswer="final" blocks={[
      block({ id: "r", kind: "reasoning", text: "Checking" }),
      block({ id: "mid", kind: "answer", text: "the rest of the note stays in the column" }),
      block({
        id: "k",
        kind: "tool",
        tool: { callId: "c", name: "exec", args: "{}", pending: false },
      }),
      block({ id: "final", kind: "answer", text: "done" }),
    ]} renderBlock={paint} />)
    fireEvent.click(screen.getByTestId("turn-process"))
    const row = screen.getByTestId("row-mid")
    expect(row.parentElement).toHaveClass("min-w-0")
    const grid = row.closest("[data-slot=process-rows]")
    expect(grid?.firstElementChild).toHaveClass("min-w-0")
    expect(grid?.querySelector(":scope > div > .flex")).toHaveClass("min-w-0")
    for (const row of screen.getAllByTestId("single-work")) expect(row).toHaveClass("min-w-0")
    const css = readFileSync(join(process.cwd(), "src/styles/workbench.css"), "utf8")
    expect(css).toMatch(/\[data-slot=process-rows\] \{[^}]*grid-template-columns: minmax\(0, 1fr\)/)
  })

  it("files completed work under elapsed time even if the turn produced no answer text", () => {
    render(<TurnBlockList mode="user" completedWithoutAnswer elapsedMs={8000}
      blocks={[block({ kind: "reasoning", text: "Checking" })]} renderBlock={paint} />)
    const summary = screen.getByTestId("turn-process")
    expect(summary).toHaveTextContent("Took 8s")
    expect(screen.queryByTestId("row-reasoning")).toBeNull()
    fireEvent.click(summary)
    expect(screen.getByTestId("row-reasoning")).toBeVisible()
  })

  it("keeps a thought on its own row while streaming and after it finishes without swallowing it into tools", () => {
    const t2 = { ...completedTool, id: "tool-2", seq: 2 }
    const thoughtStreaming = block({
      id: "r",
      kind: "reasoning",
      text: "first pass\nthen a closer look",
      streaming: true,
      seq: 3,
    })
    const { rerender } = render(
      <TurnBlockList mode="user"
        running
        renderBlock={paint}
        blocks={[completedTool, t2, thoughtStreaming]}
      />,
    )
    expect(screen.getByTestId("work-fold")).toHaveTextContent("2 calls completed")
    expect(screen.getByTestId("single-work")).toContainElement(screen.getByTestId("row-r"))
    expect(screen.queryByTestId("live-activity")).toBeNull()

    rerender(
      <TurnBlockList mode="user"
        running
        renderBlock={paint}
        blocks={[completedTool, t2, { ...thoughtStreaming, streaming: false }]}
      />,
    )
    expect(screen.getByTestId("work-fold")).toHaveTextContent("2 calls completed")
    expect(screen.getByTestId("single-work")).toContainElement(screen.getByTestId("row-r"))
    expect(screen.getByTestId("live-activity")).toHaveTextContent("Planning next moves")

    rerender(
      <TurnBlockList mode="user"
        running
        renderBlock={paint}
        blocks={[completedTool, { ...thoughtStreaming, streaming: false }]}
      />,
    )
    expect(screen.queryByTestId("work-fold")).toBeNull()
    expect(screen.getAllByTestId("single-work")).toHaveLength(2)
    expect(screen.getByTestId("row-tool")).toBeVisible()
    expect(screen.getByTestId("row-r")).toBeVisible()
  })

  it("counts consecutive local tools and a cloud delegation in one disclosure", () => {
    const cloudAgent = block({
      id: "cloud-1",
      kind: "notice",
      seq: 4,
      cloudTool: { type: "aigateway.tool", request_id: "r1", id: "agent", agent: true, tool_name: "Review", status: "running" },
      gatewayChildren: [
        block({
          id: "child-1",
          kind: "notice",
          seq: 5,
          cloudTool: { type: "aigateway.tool", request_id: "r1", id: "lookup", parent_call_id: "agent", tool_name: "Lookup", status: "completed" },
        }),
      ],
    })
    render(
      <TurnBlockList mode="user"
        running
        renderBlock={paint}
        blocks={[
          { ...completedTool, id: "tool-1", seq: 1 },
          { ...completedTool, id: "tool-2", seq: 2 },
          cloudAgent,
        ]}
      />,
    )
    const fold = screen.getByTestId("work-fold")
    expect(fold).toHaveTextContent("4 calls completed")
    fireEvent.click(fold)
    expect(screen.getAllByTestId(/^row-/).map(row => row.dataset.testid)).toEqual([
      "row-tool-1", "row-tool-2", "row-cloud-1",
    ])
    expect(screen.queryByTestId("live-activity")).toBeNull()
  })

  it("keeps an earlier cloud batch live while one of its calls is still running", () => {
    const cloudTool = { type: "aigateway.tool", request_id: "r1", parent_call_id: "agent" } as const
    const cloudAgent = (slowStatus: string) => block({
      id: "cloud-1",
      kind: "notice",
      seq: 1,
      cloudTool: { type: "aigateway.tool", request_id: "r1", id: "agent", agent: true, tool_name: "Review", status: "running" },
      gatewayChildren: [
        block({ id: "lookup", kind: "notice", seq: 2, cloudTool: { ...cloudTool, id: "lookup", tool_name: "Lookup", status: "completed" } }),
        block({ id: "slow", kind: "notice", seq: 3, cloudTool: { ...cloudTool, id: "slow", tool_name: "Slow", status: slowStatus } }),
        block({ id: "note", kind: "answer", seq: 4, text: "Checked first source; checking second.", streaming: false }),
        block({ id: "verify", kind: "notice", seq: 5, cloudTool: { ...cloudTool, id: "verify", tool_name: "Verify", status: "running" } }),
      ],
    })
    const { rerender } = render(
      <TurnBlockList mode="user" running renderBlock={paint} blocks={[cloudAgent("running")]} />,
    )
    const folds = screen.getAllByTestId("work-fold")
    expect(folds).toHaveLength(2)
    for (const fold of folds) expect(fold).not.toHaveTextContent("3 calls completed")
    expect(screen.getAllByTestId("swap-line").some(line => line.textContent?.includes("Slow"))).toBe(true)

    rerender(
      <TurnBlockList mode="user" running renderBlock={paint} blocks={[cloudAgent("completed")]} />,
    )
    expect(screen.getAllByTestId("work-fold")[0]).toHaveTextContent("3 calls completed")
  })

  it("marks intermediate answers as process commentary without styling the final answer", () => {
    render(
      <TurnBlockList mode="user"
        completedAnswer="final"
        renderBlock={paint}
        blocks={[
          block({ id: "a1", kind: "answer", text: "Intermediate note", seq: 1 }),
          { ...completedTool, seq: 2 },
          block({ id: "final", kind: "answer", text: "Final reply", seq: 3 }),
        ]}
      />,
    )
    expect(screen.getByTestId("row-final").parentElement).not.toHaveAttribute("data-process-commentary")
    fireEvent.click(screen.getByTestId("turn-process"))
    expect(screen.getByTestId("row-a1").parentElement).toHaveAttribute("data-process-commentary", "")
  })

  it("says Planning next moves in the gap between model turns", () => {
    render(
      <TurnBlockList mode="user"
        running
        renderBlock={paint}
        blocks={[
          block({ id: "r", kind: "reasoning", text: "first pass" }),
          block({
            id: "k",
            kind: "tool",
            tool: {
              callId: "c",
              name: "read",
              args: `{"file_path":"notes.md"}`,
              pending: false,
            },
          }),
        ]}
      />,
    )
    expect(screen.getByTestId("swap-line")).toHaveTextContent("Planning next moves")
    expect(screen.getByTestId("marquee")).toBeInTheDocument()
  })

  it("reads a live file tool as Editing / Reading / Exec", () => {
    const { rerender } = render(
      <TurnBlockList mode="user"
        running
        renderBlock={paint}
        blocks={[
          { ...completedTool, id: "before-edit" },
          block({
            id: "ed",
            kind: "tool",
            tool: {
              callId: "c",
              name: "edit",
              args: `{"file_path":"src/lib/appearance.ts"}`,
              pending: true,
            },
          }),
        ]}
      />,
    )
    expect(screen.getByTestId("swap-line")).toHaveTextContent("Editing appearance.ts")

    rerender(
      <TurnBlockList mode="user"
        running
        renderBlock={paint}
        blocks={[
          { ...completedTool, id: "before-read" },
          block({
            id: "rd",
            kind: "tool",
            tool: {
              callId: "c",
              name: "read",
              args: `{"file_path":"frontend/src/index.css"}`,
              pending: true,
            },
          }),
        ]}
      />,
    )
    expect(screen.getByTestId("swap-line")).toHaveTextContent("Reading index.css")

    rerender(
      <TurnBlockList mode="user"
        running
        renderBlock={paint}
        blocks={[
          { ...completedTool, id: "before-exec" },
          block({
            id: "ex",
            kind: "tool",
            tool: {
              callId: "c",
              name: "exec",
              args: `{"command":"printf x"}`,
              pending: true,
            },
          }),
        ]}
      />,
    )
    expect(screen.getByTestId("swap-line")).toHaveTextContent("Exec printf x")
    expect(screen.getByTestId("marquee")).toHaveAttribute("data-marquee", "shimmer")
  })

  it("keeps the finished fold as a count, not a live ticker", () => {
    render(
      <WorkFold
        renderBlock={paint}
        blocks={[
          block({ id: "r", kind: "reasoning", text: "first pass" }),
          block({
            id: "k",
            kind: "tool",
            tool: {
              callId: "c",
              name: "read",
              args: `{"file_path":"notes.md"}`,
              pending: false,
            },
          }),
        ]}
      />,
    )
    expect(screen.queryByTestId("swap-line")).toBeNull()
    expect(screen.getByTestId("work-fold")).toHaveTextContent("1 call completed")
  })

  it("does not keep spinning after the turn stops, even if a tool is still pending", () => {
    render(
      <WorkFold
        renderBlock={paint}
        blocks={[
          block({
            id: "ex",
            kind: "tool",
            tool: {
              callId: "c",
              name: "exec",
              args: `{"command":"sleep 30"}`,
              pending: true,
            },
          }),
        ]}
      />,
    )
    expect(screen.queryByTestId("swap-line")).toBeNull()
    expect(screen.getByTestId("work-fold").querySelector(".animate-spin")).toBeNull()
  })

  it("keeps the same tool count label, wrench icon, and muted text on failed batches", () => {
    const failedTool = block({
      id: "failed-tool",
      kind: "tool",
      tool: { callId: "f1", name: "read", args: "{}", pending: false, failed: true },
    })
    const okTool = block({
      id: "ok-tool",
      kind: "tool",
      tool: { callId: "o1", name: "read", args: "{}", pending: false },
    })
    render(<WorkFold renderBlock={paint} blocks={[failedTool, okTool]} />)
    const fold = screen.getByTestId("work-fold")
    expect(fold).toHaveTextContent("2 calls completed")
    expect(fold).toHaveAttribute("aria-invalid", "true")
    expect(fold).toHaveClass("text-muted-foreground")
    expect(fold.querySelector("svg.lucide-wrench")).not.toBeNull()
    expect(fold.querySelector("svg.lucide-circle-alert")).not.toBeNull()
  })

  it("renders a trailing thought step after cloud steps directly without an outer thought fold", () => {
    const cloudAgent = block({
      id: "cloud-1",
      kind: "notice",
      seq: 1,
      cloudTool: { type: "aigateway.tool", request_id: "r1", id: "agent", agent: true, tool_name: "Review", status: "completed" },
      gatewayChildren: [
        block({ id: "note-1", kind: "answer", text: "Checking records", seq: 2 }),
        block({
          id: "child-1",
          kind: "notice",
          seq: 3,
          cloudTool: { type: "aigateway.tool", request_id: "r1", id: "lookup", parent_call_id: "agent", tool_name: "Lookup", status: "completed" },
        }),
      ],
    })
    const trailingThought = block({ id: "reason-after", kind: "reasoning", text: "Wrapping up analysis", seq: 4 })
    render(
      <TurnBlockList
        running
        mode="user"
        renderBlock={paint}
        blocks={[cloudAgent, trailingThought]}
      />,
    )
    expect(screen.getAllByTestId("work-fold")).toHaveLength(1)
    expect(screen.getByTestId("single-work")).toContainElement(screen.getByTestId("row-reason-after"))
  })

  it("uses the brain icon rather than a wrench when a grouped fold has only thoughts", () => {
    render(
      <WorkFold
        renderBlock={paint}
        blocks={[
          block({ id: "r-1", kind: "reasoning", text: "First thought", seq: 1 }),
          block({ id: "r-2", kind: "reasoning", text: "Second thought", seq: 2 }),
        ]}
      />,
    )
    const fold = screen.getByTestId("work-fold")
    expect(fold).toHaveTextContent("Thought")
    expect(fold.querySelector("svg.lucide-brain")).not.toBeNull()
    expect(fold.querySelector("svg.lucide-wrench")).toBeNull()
  })
})

describe("TurnBlockList live ticker", () => {
  it.each(["spawn_agent", "close_agent"])("keeps the activity ticker for a pending hidden %s", (name) => {
    render(<TurnBlockList running mode="user" renderBlock={paint} blocks={[
      block({ kind: "tool", tool: { callId: "registry", name, args: "{}", pending: true, writing: 12 } }),
    ]} />)
    expect(screen.getByTestId("work-fold")).toHaveTextContent(name)
    expect(screen.getByTestId("swap-line")).toBeInTheDocument()
  })

  it.each(["spawn_agent", "close_agent", "generate_image"])("preserves pending hidden %s activity after a settled thought", (name) => {
    render(<TurnBlockList running mode="user" renderBlock={paint} blocks={[
      block({ id: "r1", kind: "reasoning", text: "Need a helper first", seq: 1, streaming: false }),
      block({ id: "t1", kind: "tool", seq: 2, tool: { callId: "hidden", name, args: "", pending: true, writing: 42 } }),
    ]} />)
    expect(screen.getByTestId("single-work")).toHaveTextContent("reasoning")
    expect(screen.getByTestId("live-activity")).toHaveTextContent(name)
    expect(screen.getByTestId("live-activity")).toHaveTextContent("42")
    expect(screen.getByTestId("live-activity")).not.toHaveTextContent("Planning next moves")
  })

  it("keeps a pending multi-tool batch live when another slice owns standalone activity", () => {
    render(
      <TurnBlockList
        running
        mode="user"
        shared={{ open: false, setOpen: () => {}, standaloneActivity: false }}
        renderBlock={paint}
        blocks={[
          block({ id: "t1", kind: "tool", seq: 1, tool: { callId: "c1", name: "read", args: `{"file_path":"a.ts"}`, pending: false } }),
          block({ id: "t2", kind: "tool", seq: 2, tool: { callId: "c2", name: "read", args: `{"file_path":"b.ts"}`, pending: true } }),
        ]}
      />,
    )
    expect(screen.getByTestId("work-fold")).toHaveTextContent("b.ts")
    expect(screen.getByTestId("work-fold")).not.toHaveTextContent("2 calls completed")
  })

  it("leaves a lone wait control after a notice and a settled group", () => {
    render(
      <TurnBlockList
        running
        mode="user"
        renderBlock={paint}
        blocks={[
          block({
            id: "k0",
            kind: "tool",
            seq: 1,
            tool: {
              callId: "c0",
              name: "read",
              args: `{"file_path":"index.md"}`,
              pending: false,
            },
          }),
          block({
            id: "k1",
            kind: "tool",
            seq: 2,
            tool: {
              callId: "c1",
              name: "read",
              args: `{"file_path":"notes.md"}`,
              pending: false,
            },
          }),
          block({
            id: "n1",
            kind: "notice",
            text: "Memory updated.",
            seq: 3,
          }),
          block({
            id: "k2",
            kind: "tool",
            seq: 4,
            tool: {
              callId: "c2",
              name: "wait_agents",
              args: `{"agent_ids":["a-1"]}`,
              pending: true,
            },
          }),
        ]}
      />,
    )
    const folds = screen.getAllByTestId("work-fold")
    expect(folds).toHaveLength(1)
    expect(folds[0]).not.toHaveTextContent("Planning next moves")
    expect(folds[0]).toHaveTextContent("2 calls completed")
    expect(screen.getByTestId("row-n1")).toBeVisible()
    expect(screen.getByTestId("row-k2")).toBeInTheDocument()
  })

  it("keeps a mid-turn answer visible and splits the fold around it", () => {
    render(
      <TurnBlockList
        mode="user"
        renderBlock={paint}
        blocks={[
          block({ id: "r1", kind: "reasoning", text: "first pass", seq: 1 }),
          block({
            id: "k1",
            kind: "tool",
            seq: 2,
            tool: {
              callId: "c1",
              name: "read",
              args: `{"file_path":"notes.md"}`,
              pending: false,
            },
          }),
          block({ id: "a1", kind: "answer", text: "still working the layout", seq: 3 }),
          block({
            id: "k2",
            kind: "tool",
            seq: 4,
            tool: {
              callId: "c2",
              name: "grep",
              args: `{"pattern":"alpha"}`,
              pending: false,
            },
          }),
          block({ id: "a2", kind: "answer", text: "here is the result", seq: 5 }),
        ]}
      />,
    )
    expect(screen.getByTestId("row-a1")).toBeInTheDocument()
    expect(screen.getByTestId("row-a2")).toBeInTheDocument()
    expect(screen.getAllByTestId("work-fold")).toHaveLength(1)
    expect(screen.queryByTestId("row-r1")).toBeNull()
    expect(screen.queryByTestId("row-k1")).toBeNull()
    expect(screen.getByTestId("row-k2")).toBeInTheDocument()
  })

  it("keeps the latest answer visible when the turn disclosure closes in a quiet gap", () => {
    render(
      <TurnBlockList
        running
        mode="user"
        renderBlock={paint}
        blocks={[
          block({
            id: "k0",
            kind: "tool",
            seq: 1,
            tool: {
              callId: "c0",
              name: "read",
              args: `{"file_path":"index.md"}`,
              pending: false,
            },
          }),
          block({
            id: "k1",
            kind: "tool",
            seq: 2,
            tool: {
              callId: "c1",
              name: "read",
              args: `{"file_path":"notes.md"}`,
              pending: false,
            },
          }),
          block({ id: "a1", kind: "answer", text: "here is the result", seq: 3 }),
        ]}
      />,
    )
    const fold = screen.getByTestId("work-fold")
    const answer = screen.getByTestId("row-a1")
    expect(fold).not.toHaveTextContent("Planning next moves")
    const planning = screen.getByTestId("planning-tail")
    expect(planning).toHaveTextContent("Planning next moves")
    expect(answer.compareDocumentPosition(planning) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy()
    fireEvent.click(fold)
    expect(screen.getByTestId("row-k1")).toBeVisible()
    fireEvent.click(fold)
    expect(answer).toBeVisible()
    expect(screen.queryByTestId("row-k1")).toBeNull()
  })

  it("does not paint Planning while the answer after the fold is still streaming", () => {
    render(
      <TurnBlockList
        running
        mode="user"
        renderBlock={paint}
        blocks={[
          block({ id: "r1", kind: "reasoning", text: "first pass", seq: 1 }),
          block({ id: "a1", kind: "answer", text: "partial", seq: 2, streaming: true }),
        ]}
      />,
    )
    expect(screen.queryByTestId("work-fold")).toBeNull()
    expect(screen.getByTestId("row-r1")).toBeInTheDocument()
    expect(screen.queryByText("Planning next moves")).toBeNull()
    expect(screen.queryByTestId("planning-tail")).toBeNull()
  })

  it("expands a folded completed turn when Find matches localized built-in or gateway tool titles", () => {
    const readTool = block({
      id: "t-read",
      kind: "tool",
      text: "read",
      seq: 1,
      tool: { callId: "c1", name: "read", args: "{}", pending: false },
    })
    const gatewayCard = block({
      id: "c-icp",
      kind: "notice",
      text: "data_005 · Completed",
      seq: 2,
      cloudTool: {
        type: "aigateway.tool",
        tool_name: "data_005",
        status: "completed",
        arguments: '{"value":"Sample Industries"}',
      },
    })
    const answer = block({ id: "a1", kind: "answer", text: "Done", seq: 3 })
    const previous = useApp.getState().locale
    try {
      const { rerender } = render(
        <TurnBlockList
          mode="user"
          completedAnswer="a1"
          blocks={[readTool, gatewayCard, answer]}
          renderBlock={paint}
        />,
      )
      expect(screen.queryByTestId("row-c-icp")).toBeNull()

      rerender(
        <TurnBlockList
          mode="user"
          completedAnswer="a1"
          findQuery="Check ICP filing information"
          blocks={[readTool, gatewayCard, answer]}
          renderBlock={paint}
        />,
      )
      expect(screen.getByTestId("row-c-icp")).toBeVisible()

      act(() => useApp.setState({ locale: "zh" }))
      rerender(
        <TurnBlockList
          mode="user"
          completedAnswer="a1"
          findQuery="读取文件"
          blocks={[readTool, gatewayCard, answer]}
          renderBlock={paint}
        />,
      )
      expect(screen.getByTestId("row-t-read")).toBeVisible()
    } finally {
      act(() => useApp.setState({ locale: previous }))
    }
  })

  it("reveals an unmapped gateway tool's collapsed public input disclosure on Find match", () => {
    const unmapped = block({
      id: "c-unmapped",
      kind: "notice",
      text: "Company lookup · Completed",
      seq: 1,
      cloudTool: {
        type: "aigateway.tool",
        tool_name: "Company lookup",
        status: "completed",
        arguments: '{"organization":"Sample Industries","region":"north"}',
      },
    })
    const answer = block({ id: "a1", kind: "answer", text: "Done", seq: 2 })
    const query = "north"
    const reveal = new Set(revealBlockIds([unmapped, answer], query))
    render(
      <TurnBlockList
        mode="user"
        completedAnswer="a1"
        findQuery={query}
        revealIds={reveal}
        blocks={[unmapped, answer]}
        renderBlock={(b, _, revealHistory) =>
          b.cloudTool ? <CloudToolNotice block={b} reveal={revealHistory || reveal.has(b.id)} /> : paint(b)}
      />,
    )
    expect(screen.getByText(/north/)).toBeVisible()
  })
})
