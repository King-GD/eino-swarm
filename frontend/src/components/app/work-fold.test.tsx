import { readFileSync } from "node:fs"
import { join } from "node:path"

import { act, fireEvent, render, screen } from "@testing-library/react"
import { describe, expect, it } from "vitest"

import { CloudToolNotice } from "./cloud-tool-notice"
import { Reasoning } from "./transcript-reasoning"
import { WorkFold, TurnBlockList } from "./work-fold"
import { revealBlockIds } from "@/lib/find"
import { foldTurnItems } from "@/lib/work-fold"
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
  it("keeps an incoming peer message visible during live work and outside closed work after completion", () => {
    const ev = { thread_id: "recipient", turn_id: "t1", kind: "task_message", agent_id: MANAGER_ID,
      seq: 3, source_thread_id: "peer", source_turn_id: "source", text: "coordination", created_at: "2026-01-01T00:00:00Z" }
    const peer = reduceEvent(emptyTranscript(), ev).agents[MANAGER_ID].blocks[0]
    const similar = block({ kind: "notice", text: peer.text, id: "diagnostic" })
    const answer = block({ kind: "answer", text: "result", seq: 4 })
    const blocks = [similar, peer, answer]
    const { rerender } = render(<TurnBlockList mode="user" running blocks={blocks} renderBlock={paint} />)
    expect(screen.queryByTestId("work-fold")).toBeNull()
    expect(screen.getByTestId("row-diagnostic")).toBeVisible()
    expect(screen.getByTestId(`row-${peer.id}`)).toBeVisible()
    rerender(<TurnBlockList mode="user" completedAnswer={answer.id} blocks={blocks} renderBlock={paint} />)
    expect(screen.getByTestId("turn-process")).toHaveAttribute("aria-expanded", "false")
    expect(screen.queryByTestId("row-diagnostic")).toBeNull()
    expect(screen.getByTestId(`row-${peer.id}`)).toBeVisible()
  })

  it("renders live work inline without an outer duplicate header across progress and subsequent groups", () => {
    const thought = block({ kind: "reasoning", text: "Checking" })
    const mcp = block({
      kind: "tool",
      tool: { callId: "c", name: "mcp_local_check_012345abcdef", args: "{}", pending: true },
    })
    const { rerender } = render(<TurnBlockList mode="user" running blocks={[thought, mcp]} renderBlock={paint} />)
    expect(screen.queryByTestId("work-fold")).toBeNull()
    expect(screen.queryByTestId("live-activity")).toBeNull()
    expect(screen.getByTestId("row-reasoning")).toBeVisible()
    expect(screen.getByTestId("row-tool")).toBeVisible()
    rerender(<TurnBlockList mode="user" running blocks={[thought, {
      ...mcp, tool: { ...mcp.tool!, progress: "error: retrying one source" },
    }]} renderBlock={paint} />)
    expect(screen.queryByTestId("work-fold")).toBeNull()
    expect(screen.getByTestId("row-tool")).toBeVisible()
    rerender(<TurnBlockList mode="user" running blocks={[thought, mcp,
      block({ id: "update", kind: "answer", text: "Progress" }),
      { ...thought, id: "next-thought" }, { ...mcp, id: "next-tool" },
    ]} renderBlock={paint} />)
    expect(screen.queryByTestId("work-fold")).toBeNull()
    expect(screen.getByTestId("row-update")).toBeVisible()
    expect(screen.getByTestId("row-next-tool")).toBeVisible()
  })

  it("keeps pending questions, confirmations and retry errors visible and omits gap spinner while waiting", () => {
    const question = block({ kind: "question", question: { callId: "ask", questions: [], pending: true } })
    const confirm = block({ kind: "confirm", confirm: { limit: 4, extendBy: 2, pending: true } })
    const visible = [block({ kind: "user" }), question, confirm, block({ kind: "error" })]
    const notice = block({ kind: "notice", text: "progress" })
    const { rerender } = render(<TurnBlockList mode="user" running blocks={[notice, ...visible]} renderBlock={paint} />)
    expect(screen.queryByTestId("work-fold")).toBeNull()
    expect(screen.queryByTestId("live-activity")).toBeNull()
    for (const row of visible) expect(screen.getByTestId(`row-${row.id}`)).toBeVisible()
    expect(screen.getByTestId("row-notice")).toBeVisible()
    rerender(<TurnBlockList mode="user" completedWithoutAnswer blocks={[notice,
      { ...question, question: { ...question.question!, pending: false } },
      { ...confirm, confirm: { ...confirm.confirm!, pending: false, continued: true } },
    ]} renderBlock={paint} />)
    expect(screen.getByTestId("turn-process")).toHaveAttribute("aria-expanded", "false")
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
    const css = readFileSync(join(import.meta.dirname, "../../styles/workbench.css"), "utf8")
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

  it("omits the outer duplicate ticker while a thought is streaming directly", () => {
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
    expect(screen.queryByTestId("work-fold")).toBeNull()
    expect(screen.queryByTestId("live-activity")).toBeNull()
    expect(screen.getByTestId("row-r")).toBeVisible()
  })

  it("keeps the streaming thought row mounted even before the first token arrives", () => {
    render(
      <TurnBlockList mode="user"
        running
        renderBlock={paint}
        blocks={[block({ id: "r", kind: "reasoning", text: "", streaming: true })]}
      />,
    )
    expect(screen.queryByTestId("work-fold")).toBeNull()
    expect(screen.queryByTestId("live-activity")).toBeNull()
    expect(screen.getByTestId("row-r")).toBeVisible()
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
    expect(screen.getByTestId("live-activity")).toHaveTextContent("Planning next moves")
    expect(screen.getByTestId("swap-line")).toHaveTextContent("Planning next moves")
    expect(screen.getByTestId("marquee")).toBeInTheDocument()
  })

  it("lets visible pending file tools render directly without an outer duplicate ticker", () => {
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
    expect(screen.queryByTestId("work-fold")).toBeNull()
    expect(screen.queryByTestId("live-activity")).toBeNull()
    expect(screen.getByTestId("row-ed")).toBeVisible()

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
    expect(screen.queryByTestId("live-activity")).toBeNull()
    expect(screen.getByTestId("row-rd")).toBeVisible()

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
    expect(screen.queryByTestId("live-activity")).toBeNull()
    expect(screen.getByTestId("row-ex")).toBeVisible()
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
  it.each(["spawn_agent", "close_agent"])("keeps the activity indicator for a pending hidden %s", (name) => {
    render(<TurnBlockList running mode="user" renderBlock={paint} blocks={[
      block({ kind: "tool", tool: { callId: "registry", name, args: "{}", pending: true, writing: 12 } }),
    ]} />)
    expect(screen.getByTestId("live-activity")).toHaveTextContent(name)
    expect(screen.getByTestId("swap-line")).toBeInTheDocument()
  })

  it("shows the active tool row directly without an outer duplicate header or planning gap", () => {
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
    expect(screen.queryByTestId("work-fold")).toBeNull()
    expect(screen.queryByTestId("live-activity")).toBeNull()
    expect(screen.queryByText("Planning next moves")).toBeNull()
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

  it("shows Planning next moves in a quiet gap after a non-streaming answer", () => {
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
    expect(screen.queryByTestId("work-fold")).toBeNull()
    expect(screen.getByTestId("row-a1")).toBeVisible()
    expect(screen.getByTestId("live-activity")).toHaveTextContent("Planning next moves")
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
    expect(screen.queryByTestId("live-activity")).toBeNull()
    expect(screen.getByTestId("row-r1")).toBeInTheDocument()
    expect(screen.queryByText("Planning next moves")).toBeNull()
    expect(screen.queryByTestId("planning-tail")).toBeNull()
  })

  it("omits the gap spinner while a cloud gateway tool is already spinning", () => {
    render(
      <TurnBlockList
        running
        mode="user"
        renderBlock={(b) => b.cloudTool ? <CloudToolNotice block={b} /> : paint(b)}
        blocks={[
          block({
            id: "c-live",
            kind: "notice",
            text: "data_005 · Running",
            seq: 1,
            cloudTool: {
              type: "aigateway.tool",
              tool_name: "data_005",
              status: "running",
              arguments: '{"value":"Sample"}',
            },
          }),
        ]}
      />,
    )
    expect(screen.getByTestId("cloud-tool-notice")).toBeVisible()
    expect(screen.queryByTestId("live-activity")).toBeNull()
  })

  it("collapses an earlier streaming thought once cloud tools follow, and moves continued thinking below completed cloud tools", () => {
    const renderReal = (b: Block) => {
      if (b.kind === "reasoning") return <Reasoning block={b} />
      if (b.cloudTool) return <CloudToolNotice block={b} />
      return paint(b)
    }
    const thought = block({
      id: "r-live",
      kind: "reasoning",
      text: "Analyzing query.\nChecking references.",
      streaming: true,
      seq: 1,
    })
    const runningCloud = block({
      id: "c-1",
      kind: "notice",
      text: "data_005 · Running",
      seq: 2,
      cloudTool: {
        type: "aigateway.tool",
        tool_name: "data_005",
        status: "running",
        arguments: '{"value":"Sample"}',
      },
    })
    const { rerender } = render(
      <TurnBlockList running mode="user" renderBlock={renderReal} blocks={[thought, runningCloud]} />,
    )
    expect(screen.getByTestId("thought-toggle")).toHaveAttribute("aria-expanded", "false")
    expect(screen.getByTestId("thought-toggle")).toHaveTextContent("Thought")
    expect(screen.queryByTestId("thought-scroll")).toBeNull()
    expect(screen.queryByTestId("live-activity")).toBeNull()

    const completedCloud = {
      ...runningCloud,
      text: "data_005 · Completed",
      cloudTool: { ...runningCloud.cloudTool!, status: "completed" },
    }
    const continuedThought = {
      ...thought,
      text: "Analyzing query.\nChecking references.\nSummarizing returned rows.",
    }
    rerender(
      <TurnBlockList running mode="user" renderBlock={renderReal} blocks={[continuedThought, completedCloud]} />,
    )
    expect(screen.getByTestId("thought-toggle")).toHaveAttribute("aria-expanded", "false")
    const liveActivity = screen.getByTestId("live-activity")
    expect(liveActivity).toHaveTextContent("Thinking · Summarizing returned rows.")
    expect(liveActivity.querySelector(".animate-spin")).toBeNull()
  })

  it("renders a segmented post-cloud thought open below the cloud tool without a duplicate live-activity row", () => {
    const renderReal = (b: Block) => {
      if (b.kind === "reasoning") return <Reasoning block={b} />
      if (b.cloudTool) return <CloudToolNotice block={b} />
      return paint(b)
    }
    const seg0 = block({
      id: "r-seg0",
      kind: "reasoning",
      text: "First batch plan.",
      messageId: "output-1",
      reasoningSegment: 0,
      streaming: false,
      seq: 1,
    })
    const completedCloud = block({
      id: "c-1",
      kind: "notice",
      text: "data_005 · Completed",
      seq: 2,
      cloudTool: {
        type: "aigateway.tool",
        tool_name: "data_005",
        status: "completed",
      },
    })
    const seg1 = block({
      id: "r-seg1",
      kind: "reasoning",
      text: "Reviewing returned rows before batch two.",
      messageId: "output-1",
      reasoningSegment: 1,
      streaming: true,
      seq: 0,
    })
    render(
      <TurnBlockList running mode="user" renderBlock={renderReal} blocks={[seg0, completedCloud, seg1]} />,
    )
    const toggles = screen.getAllByTestId("thought-toggle")
    expect(toggles).toHaveLength(2)
    expect(toggles[0]).toHaveAttribute("aria-expanded", "false")
    expect(toggles[1]).toHaveAttribute("aria-expanded", "true")
    expect(screen.getByTestId("thought-scroll")).toHaveTextContent("Reviewing returned rows before batch two.")
    expect(screen.queryByTestId("live-activity")).toBeNull()
  })

  it("renders only one live-activity row across slices of a split running turn", () => {
    const firstSlice = [block({ id: "r1", kind: "reasoning", text: "Checking", seq: 1 })]
    const secondSlice = [block({ id: "t1", kind: "tool", text: "read", seq: 2, tool: { callId: "c1", name: "read", args: "{}", pending: false } })]
    const combinedItems = foldTurnItems([...firstSlice, ...secondSlice], "user")
    const shared = { items: combinedItems, open: false, setOpen: () => {} }
    render(
      <>
        <TurnBlockList running mode="user" blocks={firstSlice} shared={{ ...shared, standaloneActivity: false }} renderBlock={paint} />
        <TurnBlockList running mode="user" blocks={secondSlice} shared={{ ...shared, standaloneActivity: true }} renderBlock={paint} />
      </>,
    )
    expect(screen.getAllByTestId("live-activity")).toHaveLength(1)
  })

  it("collapses an earlier slice's streaming thought when a later slice introduces a tool", () => {
    const renderReal = (b: Block) => {
      if (b.kind === "reasoning") return <Reasoning block={b} />
      if (b.cloudTool) return <CloudToolNotice block={b} />
      return paint(b)
    }
    const thought = block({
      id: "r-slice-1",
      kind: "reasoning",
      text: "Thinking before split",
      streaming: true,
      seq: 1,
    })
    const runningCloud = block({
      id: "c-slice-2",
      kind: "notice",
      text: "data_005 · Running",
      seq: 2,
      cloudTool: {
        type: "aigateway.tool",
        tool_name: "data_005",
        status: "running",
      },
    })
    const combinedItems = foldTurnItems([thought, runningCloud], "user")
    const shared = { items: combinedItems, open: false, setOpen: () => {} }
    render(
      <>
        <TurnBlockList running mode="user" blocks={[thought]} shared={{ ...shared, standaloneActivity: false }} renderBlock={renderReal} />
        <TurnBlockList running mode="user" blocks={[runningCloud]} shared={{ ...shared, standaloneActivity: true }} renderBlock={renderReal} />
      </>,
    )
    expect(screen.getByTestId("thought-toggle")).toHaveAttribute("aria-expanded", "false")
    expect(screen.getByTestId("thought-toggle")).toHaveTextContent("Thought")
    expect(screen.queryByTestId("thought-scroll")).toBeNull()
    expect(screen.queryByTestId("live-activity")).toBeNull()
  })

  it("does not add a live-activity row when a notice follows a streaming answer", () => {
    const thought = block({ id: "r1", kind: "reasoning", text: "Done thinking", seq: 1 })
    const streamingAnswer = block({ id: "a1", kind: "answer", text: "Streaming final reply...", streaming: true, seq: 0 })
    const notice = block({ id: "n1", kind: "notice", text: "Status update", seq: 2 })
    render(
      <TurnBlockList
        running
        mode="user"
        blocks={[thought, streamingAnswer, notice]}
        renderBlock={paint}
      />,
    )
    expect(screen.queryByTestId("live-activity")).toBeNull()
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

  it("preserves scroll and hover reading holds when a lone live thought gains its first local tool", () => {
    const thought = block({
      id: "r-first",
      kind: "reasoning",
      text: Array.from({ length: 16 }, (_, i) => `Reasoning line ${i + 1}`).join("\n"),
      streaming: true,
      seq: 0,
    })
    const localTool = block({
      id: "t-first",
      kind: "tool",
      text: "read",
      seq: 1,
      tool: { callId: "c1", name: "read", args: '{"path":"notes.md"}', pending: true },
    })
    const renderReal = (b: Block) =>
      b.kind === "reasoning" ? <Reasoning block={b} /> : paint(b)

    // Scroll reading hold across single-work -> multi-work transition.
    const { rerender, unmount } = render(
      <TurnBlockList running mode="user" blocks={[thought]} renderBlock={renderReal} />,
    )
    expect(screen.getByTestId("single-work")).toBeVisible()
    const scroller = screen.getByTestId("thought-scroll")
    Object.defineProperty(scroller, "scrollHeight", { value: 480, configurable: true })
    Object.defineProperty(scroller, "clientHeight", { value: 180, configurable: true })
    scroller.scrollTop = 100
    fireEvent.scroll(scroller)

    rerender(
      <TurnBlockList
        running
        mode="user"
        blocks={[{ ...thought, streaming: false }, localTool]}
        renderBlock={renderReal}
      />,
    )
    expect(screen.queryByTestId("single-work")).toBeNull()
    expect(screen.getByTestId("row-t-first")).toBeVisible()
    expect(screen.getByTestId("thought-toggle")).toHaveAttribute("aria-expanded", "true")
    // Exact same DOM scroller stays mounted with reader scroll position preserved.
    expect(screen.getByTestId("thought-scroll")).toBe(scroller)
    expect(screen.getByTestId("thought-scroll").scrollTop).toBe(100)

    // Scrolling back to bottom releases the hold and collapses the finished thought.
    scroller.scrollTop = 300
    fireEvent.scroll(scroller)
    expect(screen.getByTestId("thought-toggle")).toHaveAttribute("aria-expanded", "false")
    unmount()

    // Hover reading hold across the same transition.
    const hoverView = render(
      <TurnBlockList running mode="user" blocks={[thought]} renderBlock={renderReal} />,
    )
    const body = screen.getByTestId("thought-scroll").parentElement!.parentElement!
    fireEvent.pointerEnter(body)
    hoverView.rerender(
      <TurnBlockList
        running
        mode="user"
        blocks={[{ ...thought, streaming: false }, localTool]}
        renderBlock={renderReal}
      />,
    )
    expect(screen.getByTestId("thought-toggle")).toHaveAttribute("aria-expanded", "true")
    fireEvent.pointerLeave(body)
    expect(screen.getByTestId("thought-toggle")).toHaveAttribute("aria-expanded", "false")
  })

  it("omits live-activity when a visible local tool runs after a superseded streaming thought", () => {
    const thought = block({
      id: "r-old",
      kind: "reasoning",
      text: "Checking sources before running tool.",
      messageId: "output-1",
      streaming: true,
      seq: 0,
    })
    const completedCloud = block({
      id: "c-1",
      kind: "notice",
      text: "data_005 · Completed",
      seq: 1,
      cloudTool: {
        type: "aigateway.tool",
        tool_name: "data_005",
        status: "completed",
      },
    })
    const localTool = block({
      id: "t-read",
      kind: "tool",
      text: "read",
      seq: 2,
      tool: { callId: "c1", name: "read", args: '{"path":"notes.md"}', pending: true },
    })
    const renderReal = (b: Block) => {
      if (b.kind === "reasoning") return <Reasoning block={b} />
      if (b.cloudTool) return <CloudToolNotice block={b} />
      return paint(b)
    }
    render(
      <TurnBlockList
        running
        mode="user"
        blocks={[thought, completedCloud, localTool]}
        renderBlock={renderReal}
      />,
    )
    expect(screen.getByTestId("thought-toggle")).toHaveAttribute("aria-expanded", "false")
    expect(screen.getByTestId("row-t-read")).toBeVisible()
    expect(screen.queryByTestId("live-activity")).toBeNull()
  })
})
