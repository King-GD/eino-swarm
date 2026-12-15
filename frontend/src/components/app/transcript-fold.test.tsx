import { act, cleanup, fireEvent, render, screen } from "@testing-library/react"
import { afterEach, describe, expect, it, vi } from "vitest"

import { Transcript } from "./transcript"
import type { TranscriptState } from "@/lib/transcript"
import { emptyTranscript, reduceEvents } from "@/lib/transcript"
import { useApp } from "@/store/app"

function mixedWorkState(): TranscriptState {
  return {
    ...emptyTranscript(),
    agentOrder: ["manager"],
    agents: {
      manager: {
        id: "manager",
        role: "manager",
        status: "done",
        activity: "",
        blocks: [
          {
            id: "r1",
            kind: "reasoning",
            agentId: "manager",
            text: "first pass\nthen a closer look",
            turnId: "t1",
            seq: 1,
            at: new Date().toISOString(),
          },
          {
            id: "k1",
            kind: "tool",
            agentId: "manager",
            text: "read",
            tool: {
              callId: "c1",
              name: "read",
              args: `{"file_path":"notes.md"}`,
              pending: false,
            },
            turnId: "t1",
            seq: 2,
            at: new Date().toISOString(),
          },
          {
            id: "a1",
            kind: "answer",
            agentId: "manager",
            text: "here is the result",
            turnId: "t1",
            seq: 3,
            at: new Date().toISOString(),
          },
        ],
      },
    },
    turns: [
      {
        id: "t1",
        userText: "ask",
        status: "done",
        agentIds: [],
      },
    ],
  }
}

function reasoningState(text: string, streaming: boolean): TranscriptState {
  return {
    ...emptyTranscript(),
    running: streaming,
    agentOrder: ["manager"],
    agents: {
      manager: {
        id: "manager",
        role: "manager",
        status: streaming ? "running" : "done",
        activity: streaming ? "thinking" : "",
        blocks: [
          {
            id: "r1",
            kind: "reasoning",
            agentId: "manager",
            text,
            streaming,
            turnId: "t1",
            seq: 1,
            at: new Date().toISOString(),
          },
        ],
      },
    },
    turns: [
      {
        id: "t1",
        userText: "go",
        status: streaming ? "running" : "done",
        agentIds: [],
      },
    ],
    lastSeq: 1,
  }
}

describe("user transcript mode", () => {
  afterEach(() => {
    cleanup()
    useApp.setState({ transcriptMode: "user" })
  })

  it("folds thinking and tools behind one row and keeps the answer", () => {
    render(
      <Transcript
        state={mixedWorkState()}
        loaded
        onSelectAgent={() => {}}
      />,
    )
    expect(screen.getByTestId("work-fold")).toBeInTheDocument()
    expect(screen.queryByTestId("thought-toggle")).toBeNull()
    expect(screen.queryByText("read")).toBeNull()
    expect(screen.getByText("here is the result")).toBeInTheDocument()
  })

  it.each(["", "Scheduled inventory check."])("keeps the result source visible with event text %j", (text) => {
    const event = { thread_id: "thread", turn_id: "turn", agent_id: "manager", created_at: "2026-01-01T00:00:00Z" }
    const findings = "One listing changed."
    const state = reduceEvents(emptyTranscript(), [
      { ...event, seq: 1, kind: "schedule_fired", text },
      { ...event, seq: 2, kind: "reasoning", text: "Comparing listings" },
      { ...event, seq: 3, kind: "schedule_report", text: JSON.stringify({ findings }) },
      { ...event, seq: 4, kind: "agent_message", text: findings },
      { ...event, seq: 5, kind: "done", text: findings, created_at: "2026-01-01T00:00:02Z" },
    ])

    render(<Transcript state={state} loaded onSelectAgent={() => {}} />)
    const process = screen.getByTestId("turn-process")
    expect(process).toHaveAttribute("aria-expanded", "false")
    expect(screen.queryByTestId("thought-toggle")).toBeNull()
    expect(screen.getByTestId("schedule-notice")).toHaveTextContent(text || "Scheduled check.")
    expect(screen.getByText(findings)).toBeVisible()

    fireEvent.click(process)
    expect(screen.getByTestId("thought-toggle")).toBeVisible()
    expect(screen.getAllByTestId("schedule-notice")).toHaveLength(1)
  })

  it("keeps a single running indicator without a clock when a thought switches to a tool group", () => {
    vi.useFakeTimers()
    try {
      const state = reasoningState("first thought", true)
      state.pulse = { at: new Date().toISOString(), elapsedMs: 9000, agents: [] }
      const view = render(<Transcript state={state} loaded onSelectAgent={() => {}} />)
      expect(screen.getByTestId("single-work")).toHaveTextContent("Thinking")
      expect(screen.getByTestId("thought-live-preview")).toHaveTextContent("first thought")
      expect(screen.queryByTestId("heartbeat")).toBeNull()
      act(() => vi.advanceTimersByTime(2000))
      const manager = state.agents.manager
      const tool = mixedWorkState().agents.manager.blocks[1]!
      const priorTool = {
        ...tool,
        id: "tool-0",
        seq: 2,
        tool: { ...tool.tool!, callId: "c0", args: '{"file_path":"index.md"}', pending: false },
      }
      const next = { ...state, agents: { manager: { ...manager, blocks: [
        { ...manager.blocks[0]!, streaming: false },
        priorTool,
        { ...tool, id: "tool-1", seq: 3, tool: { ...tool.tool!, callId: "c1", pending: true } },
      ] } } }
      view.rerender(<Transcript state={next} loaded onSelectAgent={() => {}} />)
      expect(screen.getByTestId("thought-toggle")).toHaveTextContent("Thought")
      expect(screen.queryByTestId("thought-live-preview")).toBeNull()
      const fold = screen.getByTestId("work-fold")
      expect(fold).toHaveTextContent("notes.md")
      expect(fold).not.toHaveTextContent(/Working for|11s/)
      expect(fold.querySelector(".animate-spin")).toBeNull()
      expect(fold.querySelector("[data-marquee=shimmer]")).not.toBeNull()
      expect(screen.queryByTestId("heartbeat")).toBeNull()
      expect(fold).toHaveAttribute("aria-expanded", "false")
      fireEvent.click(fold)
      expect(screen.getAllByRole("button", { name: /read/ })).toHaveLength(2)
    } finally {
      vi.useRealTimers()
    }
  })

  it("keeps a single live thought folded until the reader opens it", () => {
    const view = render(
      <Transcript state={reasoningState("first pass\nthen a closer look", true)} loaded onSelectAgent={() => {}} />,
    )
    expect(screen.queryByTestId("work-fold")).toBeNull()
    expect(screen.queryByTestId("thought-scroll")).toBeNull()
    expect(screen.getByTestId("thought-toggle")).toHaveAttribute("aria-expanded", "false")
    expect(screen.getByTestId("thought-live-preview")).toHaveTextContent("then a closer look")
    fireEvent.click(screen.getByTestId("thought-toggle"))
    expect(screen.queryByTestId("thought-live-preview")).toBeNull()
    expect(screen.getByTestId("thought-scroll")).toHaveTextContent("then a closer look")
    view.rerender(<Transcript state={reasoningState("first pass\nthen a closer look\nnext thought", true)} loaded onSelectAgent={() => {}} />)
    expect(screen.getByTestId("thought-scroll")).toHaveTextContent("next thought")
    fireEvent.click(screen.getByTestId("thought-toggle"))
    expect(screen.queryByTestId("thought-scroll")).toBeNull()
    expect(screen.getByTestId("thought-live-preview")).toHaveTextContent("next thought")
    view.rerender(<Transcript state={reasoningState("first pass\nthen a closer look\nnext thought\nlast thought", true)} loaded onSelectAgent={() => {}} />)
    expect(screen.getByTestId("thought-toggle")).toHaveAttribute("aria-expanded", "false")
    expect(screen.queryByTestId("thought-scroll")).toBeNull()
    expect(screen.getByTestId("thought-live-preview")).toHaveTextContent("last thought")
    view.rerender(<Transcript state={reasoningState("first pass\nthen a closer look\nnext thought\nlast thought", false)} loaded onSelectAgent={() => {}} />)
    expect(screen.queryByTestId("thought-live-preview")).toBeNull()
    expect(screen.getByTestId("thought-toggle")).toHaveTextContent(/^Thought$/)
  })

  it("keeps a single pending tool body folded while the answer stays visible", () => {
    const state = mixedWorkState()
    const tool = state.agents.manager.blocks[1]!
    tool.tool = { ...tool.tool!, result: "live tool output", pending: true }
    state.agents.manager.blocks = [tool, state.agents.manager.blocks[2]!]
    const view = render(<Transcript state={state} loaded onSelectAgent={() => {}} />)
    expect(screen.getByRole("button", { name: /read/ })).toHaveAttribute("aria-expanded", "false")
    expect(screen.queryByText("live tool output", { selector: "pre" })).not.toBeInTheDocument()
    expect(screen.getByText("here is the result")).toBeVisible()
    fireEvent.click(screen.getByRole("button", { name: /read/ }))
    expect(screen.getByText("live tool output", { selector: "pre" })).toBeVisible()
    fireEvent.click(screen.getByRole("button", { name: /read/ }))
    const updated = {
      ...state,
      agents: { ...state.agents, manager: { ...state.agents.manager, blocks: [
        { ...tool, tool: { ...tool.tool!, result: "live tool output\nmore output" } },
        state.agents.manager.blocks[1]!,
      ] } },
    }
    view.rerender(<Transcript state={updated} loaded onSelectAgent={() => {}} />)
    expect(screen.getByRole("button", { name: /read/ })).toHaveAttribute("aria-expanded", "false")
    expect(document.querySelector("pre")).toBeNull()
  })

  it("reveals a folded tool body when Find matches its result", () => {
    const state = mixedWorkState()
    const tool = state.agents.manager.blocks[1]!
    tool.tool = { ...tool.tool!, result: "searchable tool needle", pending: true }
    state.agents.manager.blocks = [tool, state.agents.manager.blocks[2]!]
    render(<Transcript state={state} loaded findQuery="needle" onSelectAgent={() => {}} />)
    expect(screen.getByRole("button", { name: /read/ })).toHaveAttribute("aria-expanded", "true")
    expect(screen.getByText("searchable tool needle", { selector: "pre" })).toBeVisible()
  })

  it.each([
    ["generate_image", false, '{"ok":true,"nested":{"ok":false}}'],
    ["spawn_agent", false, ""],
    ["close_agent", true, ""],
  ] as const)("Find skips the invisible %s call before a matching thought", (name, pending, result) => {
    const state = mixedWorkState()
    const [thought, tool, answer] = state.agents.manager.blocks
    state.agents.manager.blocks = [
      { ...tool, seq: 1, tool: { ...tool.tool!, name, pending, args: '{"value":"needle"}', result } },
      { ...thought, seq: 2, text: "visible needle" }, answer,
    ]
    render(<Transcript state={state} loaded findQuery="needle" onSelectAgent={() => {}} />)
    expect(screen.getByTestId("thought-scroll")).toHaveTextContent("visible needle")
    if (!pending) expect(screen.queryByTestId("work-fold")).toBeNull()
    expect(screen.queryByRole("button", { name: new RegExp(name) })).toBeNull()
  })

  it.each([
    [false, '{"ok":false,"code":"refused"}'],
    [false, '{ "ok": false, "code": "refused" }'],
    [true, "interrupted"],
  ] as const)("keeps a failed image call marked and expandable: %s %s", (failed, result) => {
    const state = mixedWorkState()
    const [, tool, answer] = state.agents.manager.blocks
    state.agents.manager.blocks = [{ ...tool, tool: { ...tool.tool!, name: "generate_image", result, failed } }, answer]
    render(<Transcript state={state} loaded onSelectAgent={() => {}} />)
    const toggle = screen.getByRole("button", { name: /generate_image/ })
    expect(toggle).toHaveAttribute("aria-invalid", "true")
    fireEvent.click(toggle)
    expect(document.querySelector("pre")?.textContent).toBe(result)
  })

  it("opens a single finished thought with one click", () => {
    render(<Transcript state={reasoningState("a finished thought", false)} loaded onSelectAgent={() => {}} />)
    expect(screen.queryByTestId("work-fold")).toBeNull()
    expect(screen.queryByTestId("thought-scroll")).toBeNull()
    fireEvent.click(screen.getByTestId("thought-toggle"))
    expect(screen.getByTestId("thought-scroll")).toHaveTextContent("a finished thought")
  })

  it.each([false, true])("opens a single tool result with one click (failed=%s)", (failed) => {
    const state = mixedWorkState()
    const tool = state.agents.manager.blocks[1]!
    tool.tool = { ...tool.tool!, result: "a tool result", failed }
    state.agents.manager.blocks = [tool, state.agents.manager.blocks[2]!]
    render(<Transcript state={state} loaded onSelectAgent={() => {}} />)
    expect(screen.queryByTestId("work-fold")).toBeNull()
    expect(screen.queryByText("a tool result")).toBeNull()
    const toggle = screen.getByRole("button", { name: /read/ })
    expect(toggle).toHaveAttribute("aria-expanded", "false")
    if (failed) expect(toggle).toHaveAttribute("aria-invalid", "true")
    fireEvent.click(toggle)
    expect(screen.getByText("a tool result")).toBeInTheDocument()
    expect(screen.getByText("here is the result")).toBeInTheDocument()
  })

  it.each(["reasoning", "tool"] as const)("keeps multiple %s rows grouped", (kind) => {
    const state = mixedWorkState()
    const first = state.agents.manager.blocks.find((b) => b.kind === kind)!
    state.agents.manager.blocks = [first, { ...first, id: "second", seq: 3 }]
    render(<Transcript state={state} loaded onSelectAgent={() => {}} />)
    expect(screen.getByTestId("work-fold")).toHaveAttribute("aria-expanded", "false")
  })

  it("groups a lone thought once a tool arrives", () => {
    const view = render(<Transcript state={reasoningState("a finished thought", false)} loaded onSelectAgent={() => {}} />)
    expect(screen.queryByTestId("work-fold")).toBeNull()
    view.rerender(<Transcript state={mixedWorkState()} loaded onSelectAgent={() => {}} />)
    expect(screen.getByTestId("work-fold")).toHaveAttribute("aria-expanded", "false")
    fireEvent.click(screen.getByTestId("work-fold"))
    expect(screen.getByTestId("thought-toggle")).toBeInTheDocument()
    expect(screen.getByText("read")).toBeInTheDocument()
  })

  it("reveals a lone thought directly when Find matches its content", () => {
    render(<Transcript state={reasoningState("searchable thought", false)} loaded findQuery="searchable" onSelectAgent={() => {}} />)
    expect(screen.queryByTestId("work-fold")).toBeNull()
    expect(screen.getByTestId("thought-scroll")).toHaveTextContent("searchable thought")
  })

  it("expands into the existing thought and tool rows", () => {
    render(
      <Transcript
        state={mixedWorkState()}
        loaded
        onSelectAgent={() => {}}
      />,
    )
    fireEvent.click(screen.getByTestId("work-fold"))
    expect(screen.getByTestId("thought-toggle")).toBeInTheDocument()
    expect(screen.getByText("read")).toBeInTheDocument()
  })

  it("keeps a mid-turn answer on screen without opening the fold", () => {
    const state = mixedWorkState()
    const manager = state.agents.manager
    manager.blocks = [
      manager.blocks[0]!,
      manager.blocks[1]!,
      {
        id: "mid",
        kind: "answer",
        agentId: "manager",
        text: "still working the layout",
        turnId: "t1",
        seq: 3,
        at: new Date().toISOString(),
      },
      {
        id: "k2",
        kind: "tool",
        agentId: "manager",
        text: "grep",
        tool: {
          callId: "c2",
          name: "grep",
          args: `{"pattern":"alpha"}`,
          pending: false,
        },
        turnId: "t1",
        seq: 4,
        at: new Date().toISOString(),
      },
      manager.blocks[2]!,
    ]
    render(<Transcript state={state} loaded onSelectAgent={() => {}} />)
    expect(screen.getByText("still working the layout")).toBeInTheDocument()
    expect(screen.getAllByTestId("work-fold")).toHaveLength(1)
    expect(screen.queryByText("read")).toBeNull()
    expect(screen.getByText("grep")).toBeInTheDocument()
    expect(screen.getByText("here is the result")).toBeInTheDocument()
  })

  it("shows every thought and tool row in developer mode", () => {
    useApp.setState({ transcriptMode: "developer" })
    render(
      <Transcript
        state={mixedWorkState()}
        loaded
        onSelectAgent={() => {}}
      />,
    )
    expect(screen.queryByTestId("work-fold")).toBeNull()
    expect(screen.getByTestId("thought-toggle")).toBeInTheDocument()
    expect(screen.getByText("read")).toBeInTheDocument()
  })
})
