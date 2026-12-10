import { readFileSync } from "node:fs"
import { join } from "node:path"

import { act, fireEvent, render, screen } from "@testing-library/react"
import { describe, expect, it } from "vitest"

import { CloudToolNotice } from "./cloud-tool-notice"
import { WorkFold, TurnBlockList } from "./work-fold"
import { revealBlockIds } from "@/lib/find"
import type { Block } from "@/lib/transcript"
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
  it("keeps live progress and intermediate prose behind one shared disclosure", () => {
    const thought = block({ kind: "reasoning", text: "Checking" })
    const mcp = block({
      kind: "tool",
      tool: { callId: "c", name: "mcp_local_check_012345abcdef", args: "{}", pending: true },
    })
    const { rerender } = render(<TurnBlockList mode="user" running blocks={[thought, mcp]} renderBlock={paint} />)
    const fold = screen.getByTestId("work-fold")
    expect(fold).toHaveTextContent("Waiting for MCP progress…")
    expect(fold).toHaveAttribute("aria-expanded", "true")
    expect(screen.getByTestId("row-reasoning")).toBeVisible()
    fireEvent.click(fold)
    expect(fold).toHaveAttribute("aria-expanded", "false")
    rerender(<TurnBlockList mode="user" running blocks={[thought, {
      ...mcp, tool: { ...mcp.tool!, progress: "error: retrying one source" },
    }]} renderBlock={paint} />)
    expect(fold).toHaveTextContent("MCP progress · error: retrying one source")
    expect(fold).not.toHaveAttribute("aria-invalid")
    expect(fold).toHaveAttribute("aria-expanded", "false")
    rerender(<TurnBlockList mode="user" running blocks={[thought, mcp,
      block({ id: "update", kind: "answer", text: "Progress" }),
      { ...thought, id: "next-thought" }, { ...mcp, id: "next-tool" },
    ]} renderBlock={paint} />)
    expect(screen.queryByTestId("row-update")).toBeNull()
    expect(screen.getByTestId("work-fold")).toBe(fold)
    expect(fold).toHaveAttribute("aria-expanded", "false")
    fireEvent.click(fold)
    expect(screen.getByTestId("row-update")).toBeVisible()
    expect(screen.getByTestId("row-next-tool")).toBeVisible()
  })

  it("puts parallel gateway activity behind the shared live and completed process controls", () => {
    const preThought = block({ id: "r0", kind: "reasoning", seq: 1, text: "Loading skill" })
    const preTool = block({
      id: "t0",
      kind: "tool",
      seq: 2,
      tool: { callId: "c0", name: "skill_view", args: "{}", pending: false },
    })
    const step = block({ id: "step-1", kind: "answer", seq: 4, text: "Retrying asset lookup with reduced fields." })
    const lookup = block({
      id: "child-1",
      kind: "notice",
      seq: 5,
      cloudTool: { type: "aigateway.tool", tool_name: "meta_search", status: "running" },
    })
    const metaAgent = block({
      id: "gw-meta",
      kind: "notice",
      seq: 3,
      cloudTool: { type: "aigateway.tool", tool_name: "meta", status: "started", agent: true },
      gatewayChildren: [step, lookup],
    })
    const tagAgent = block({
      id: "gw-tag",
      kind: "notice",
      seq: 6,
      cloudTool: { type: "aigateway.tool", tool_name: "tag", status: "completed", agent: true },
      gatewayChildren: [
        block({ id: "tag-child-1", kind: "notice", seq: 7, cloudTool: { type: "aigateway.tool", tool_name: "tag_lookup", status: "completed" } }),
      ],
    })
    const { rerender } = render(
      <TurnBlockList
        mode="user"
        running
        activity={{ receivedAt: Date.now(), workers: 0 }}
        blocks={[preThought, preTool, metaAgent, tagAgent]}
        renderBlock={paint}
      />,
    )
    const live = screen.getByTestId("work-fold")
    expect(live).toHaveAttribute("aria-expanded", "true")
    expect(live).toHaveTextContent("meta_search")
    expect(screen.queryByTestId("heartbeat")).toBeNull()
    expect(screen.getByTestId("row-gw-meta")).toBeVisible()
    expect(screen.getByTestId("row-gw-tag")).toBeVisible()
    fireEvent.click(live)
    expect(screen.queryByTestId("row-gw-meta")).toBeNull()
    expect(screen.queryByTestId("row-gw-tag")).toBeNull()

    fireEvent.click(live)
    expect(screen.getByTestId("row-gw-meta")).toBeVisible()
    expect(screen.getByTestId("row-gw-tag")).toBeVisible()

    const settled = {
      ...metaAgent,
      cloudTool: { ...metaAgent.cloudTool, status: "completed" },
      gatewayChildren: [step, { ...lookup, cloudTool: { ...lookup.cloudTool, status: "completed" } }],
    }
    rerender(
      <TurnBlockList
        mode="user"
        running
        activity={{ receivedAt: Date.now(), workers: 0 }}
        blocks={[preThought, preTool, settled, tagAgent]}
        renderBlock={paint}
      />,
    )
    expect(live).toHaveTextContent("Planning next moves")
    expect(screen.queryByTestId("heartbeat")).toBeNull()

    rerender(
      <TurnBlockList
        mode="user"
        completedAnswer="final"
        elapsedMs={15000}
        blocks={[preThought, preTool, settled, tagAgent, block({ id: "final", kind: "answer", seq: 8, text: "Final answer." })]}
        renderBlock={paint}
      />,
    )
    const completed = screen.getByTestId("turn-process")
    expect(completed).toHaveTextContent("Took 15s")
    expect(completed).toHaveAttribute("aria-expanded", "false")
    expect(screen.getByTestId("row-final")).toBeVisible()
    expect(screen.queryByTestId("row-gw-meta")).toBeNull()
    fireEvent.click(completed)
    expect(screen.getByTestId("row-gw-meta")).toBeVisible()
    expect(screen.getByTestId("row-gw-tag")).toBeVisible()
  })

  it("keeps pending questions, confirmations and retry errors reachable while the process is closed", () => {
    const question = block({ kind: "question", question: { callId: "ask", questions: [], pending: true } })
    const confirm = block({ kind: "confirm", confirm: { limit: 4, extendBy: 2, pending: true } })
    const visible = [block({ kind: "user" }), question, confirm, block({ kind: "error" })]
    const notice = block({ kind: "notice", text: "progress" })
    const { rerender } = render(<TurnBlockList mode="user" running blocks={[notice, ...visible]} renderBlock={paint} />)
    fireEvent.click(screen.getByTestId("work-fold"))
    for (const row of visible) expect(screen.getByTestId(`row-${row.id}`)).toBeVisible()
    expect(screen.queryByTestId("row-notice")).toBeNull()
    rerender(<TurnBlockList mode="user" running blocks={[notice,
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
    const actionsCss = readFileSync(join(process.cwd(), "src/styles/workbench-actions.css"), "utf8")
    expect(css).toMatch(/\[data-slot=process-rows\] \{[^}]*grid-template-columns: minmax\(0, 1fr\)/)
    expect(css).not.toMatch(/\.wb-thread-work > div \{[^}]*border-inline-start/)
    expect(actionsCss).not.toContain("[data-slot=process-content]")
    expect(actionsCss).not.toContain(".wb-thread-work > div")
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

  it("marquees the latest thinking line while a thought is streaming", () => {
    render(
      <TurnBlockList mode="user"
        running
        renderBlock={paint}
        blocks={[
          block({
            id: "r",
            kind: "reasoning",
            text: "first pass\nthen a closer look",
            streaming: true,
          }),
        ]}
      />,
    )
    expect(screen.getByTestId("swap-line")).toHaveTextContent("then a closer look")
    expect(screen.getByTestId("marquee")).toHaveAttribute("data-marquee", "shimmer")
  })

  it("falls back to Thinking when the thought has no line yet", () => {
    render(
      <TurnBlockList mode="user"
        running
        renderBlock={paint}
        blocks={[block({ id: "r", kind: "reasoning", text: "", streaming: true })]}
      />,
    )
    expect(screen.getByTestId("swap-line")).toHaveTextContent("Thinking")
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
    expect(screen.getByTestId("work-fold")).toHaveTextContent("Thought · 1 tool")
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
})

describe("TurnBlockList live ticker", () => {
  it.each(["spawn_agent", "close_agent"])("keeps the activity ticker for a pending hidden %s", (name) => {
    render(<TurnBlockList running mode="user" renderBlock={paint} blocks={[
      block({ kind: "tool", tool: { callId: "registry", name, args: "{}", pending: true, writing: 12 } }),
    ]} />)
    expect(screen.getByTestId("work-fold")).toHaveTextContent(name)
    expect(screen.getByTestId("swap-line")).toBeInTheDocument()
  })

  it("labels the single turn disclosure with the current tool", () => {
    render(
      <TurnBlockList
        running
        mode="user"
        renderBlock={paint}
        blocks={[
          block({
            id: "r1",
            kind: "reasoning",
            text: "first pass",
            seq: 1,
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
    expect(folds[0]).toHaveTextContent("wait_agents")
    expect(folds[0]).toHaveAttribute("aria-expanded", "true")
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
          block({ id: "a1", kind: "answer", text: "here is the result", seq: 3 }),
        ]}
      />,
    )
    const fold = screen.getByTestId("work-fold")
    const answer = screen.getByTestId("row-a1")
    expect(fold).toHaveTextContent("Planning next moves")
    expect(fold.compareDocumentPosition(answer) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy()
    expect(answer).toBeVisible()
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
    const fold = screen.getByTestId("work-fold")
    expect(fold).toHaveTextContent("Execution details")
    expect(fold).toHaveAttribute("aria-expanded", "true")
    expect(screen.getByTestId("row-a1")).toBeVisible()
    expect(screen.getByTestId("row-r1")).toBeVisible()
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
