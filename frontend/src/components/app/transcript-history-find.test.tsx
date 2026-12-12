import { act, cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react"
import { afterEach, expect, it, vi } from "vitest"

import { api } from "@/lib/api"
import * as findDom from "@/lib/find-dom"
import { emptyTranscript, reduceEvents, type Block, type TranscriptState } from "@/lib/transcript"
import { ASK_OTHER_ID, ASK_OTHER_LABEL } from "@/lib/transcript-ask"
import { useApp } from "@/store/app"
import { PendingAskDock } from "./ask-card"
import { Transcript } from "./transcript"

afterEach(() => {
  cleanup()
  vi.restoreAllMocks()
  vi.unstubAllGlobals()
  useApp.setState({ activeId: undefined, transcript: emptyTranscript(), status: { running: false } })
})

it("finds loaded process text without fetching folded history", async () => {
  const read = vi.spyOn(api, "threadHistoryWork").mockResolvedValue({ events: [], seq: 3, has_more: false })
  const at = "2026-01-01T00:00:00Z"
  const turnIds = ["turn-1", "turn-2"]
  const blocks: Block[] = turnIds.flatMap((turnId, index) => {
    const common = { agentId: "manager", turnId, at }
    const from = index * 10 + 2
    return [
      { ...common, id: turnId + "-user", seq: from - 1, kind: "user", text: "Question" },
      {
        ...common,
        id: turnId + "-archive",
        seq: from,
        kind: "history_work",
        text: "",
        historyWork: {
          from, through: from + 1, turn_id: turnId, created_at: at, agent_ids: [], thinking: true, tools: 1,
        },
      },
      ...(index === 0 ? [
        { ...common, id: "thought", seq: from + 2, kind: "reasoning" as const, text: "Loaded thought" },
        { ...common, id: "progress", seq: from + 3, kind: "answer" as const, text: "Progress **report**" },
      ] : []),
      { ...common, id: turnId + "-answer", seq: from + 4, kind: "answer", text: "Final answer" },
    ]
  })
  const state: TranscriptState = {
    ...emptyTranscript(),
    agentOrder: ["manager"],
    agents: { manager: { id: "manager", role: "manager", status: "done", activity: "", blocks } },
    turns: turnIds.map((id, index) => ({
      id, status: "done", userText: "Question", agentIds: [],
      startedAt: at, endedAt: at, completedSeq: index * 10 + 7,
    })),
  }

  useApp.setState({ activeId: "thread", transcriptMode: "user" })
  const transcript = (query: string) => <Transcript state={state} loaded findQuery={query} onSelectAgent={() => {}} />
  const view = render(transcript(""))
  const folds = screen.getAllByTestId("turn-process")
  await act(async () => view.rerender(transcript("z")))
  expect(read).not.toHaveBeenCalled()
  for (const fold of folds) expect(fold).toHaveAttribute("aria-expanded", "false")

  // The loaded thought shares its work group with a deferred history range.
  view.rerender(transcript("Loaded thought"))
  expect(screen.getByTestId("thought-scroll")).toHaveTextContent("Loaded thought")
  expect(folds[0]).toHaveAttribute("aria-expanded", "true")
  expect(folds[1]).toHaveAttribute("aria-expanded", "false")
  expect(read).not.toHaveBeenCalled()

  view.rerender(transcript("progress report"))
  expect(screen.getByText("report", { selector: "strong" })).toBeVisible()
  expect(read).not.toHaveBeenCalled()

  view.rerender(transcript(""))
  expect(folds[0]).toHaveAttribute("aria-expanded", "false")
  fireEvent.click(folds[0])
  await waitFor(() => expect(read).toHaveBeenCalledOnce())
  expect(read).toHaveBeenCalledWith("thread", 2, 3, 1, expect.any(AbortSignal))
})

const startedAt = "2026-01-01T00:00:00Z"
const completedAt = "2026-01-01T00:00:02Z"
const event = { thread_id: "thread", turn_id: "turn", agent_id: "manager", created_at: startedAt }

it("adds the visible pending title and prompt to find without matching the rest of the form", async () => {
  const highlights = new Map<string, Set<Range>>()
  class Highlight extends Set<Range> {
    constructor(range: Range) { super([range]) }
  }
  vi.stubGlobal("Highlight", Highlight)
  vi.stubGlobal("CSS", { highlights })
  const state = reduceEvents(emptyTranscript(), [
    { ...event, seq: 1, kind: "user_message", text: "Amber request" },
    {
      ...event, seq: 2, kind: "ask_ready", tool_call_id: "ask",
      text: JSON.stringify({ questions: [
        { id: "routing", header: "Amber threshold", prompt: "Amber routing context?", options: [
          { id: "low", label: "Only a possible option" }, { id: "high", label: "High" },
        ] },
      ] }),
    },
  ])
  useApp.setState({
    activeId: "thread", transcriptMode: "user", transcript: state,
    status: { running: true, turn_id: "turn" },
  })
  const onFindCount = vi.fn()
  const conversation = (findQuery: string, findIndex: number) => (
    <div data-composer-stage="">
      <Transcript {...{ state, findQuery, findIndex, onFindCount }} loaded onSelectAgent={() => {}} />
      <div data-find-ask-host=""><PendingAskDock /></div>
      <input aria-label="Query" />
    </div>
  )
  const selectedText = () => highlights.get("zwai-find-current")?.values().next().value?.startContainer.parentElement?.textContent
  const view = render(conversation("Amber", 0))
  expect(onFindCount).toHaveBeenLastCalledWith(1)
  expect(selectedText()).toBe("Amber request")
  const input = screen.getByRole("textbox", { name: "Query" })
  input.focus()

  act(() => useApp.setState({ status: { running: true, turn_id: "turn", awaiting_answer: true } }))
  const form = screen.getByTestId("ask-submit")
  await waitFor(() => expect(onFindCount).toHaveBeenLastCalledWith(3))
  expect(screen.getAllByTestId("ask-submit")).toHaveLength(1)
  for (const [index, expected] of [[1, "Amber threshold"], [2, "Amber routing context?"], [0, "Amber request"]] as const) {
    view.rerender(conversation("Amber", index))
    expect(selectedText()).toBe(expected)
    expect(input).toHaveFocus()
    expect(screen.getByTestId("ask-submit")).toBe(form)
  }

  for (const query of ["Only a possible option", "Submit", "requestAmber", "thresholdAmber"]) {
    view.rerender(conversation(query, 0))
    expect(onFindCount).toHaveBeenLastCalledWith(0)
  }
  view.rerender(conversation("Amber", 0))
  expect(onFindCount).toHaveBeenLastCalledWith(3)
  act(() => useApp.setState({ status: { running: true, turn_id: "turn" } }))
  await waitFor(() => expect(onFindCount).toHaveBeenLastCalledWith(1))
  expect(screen.queryByTestId("ask-submit")).toBeNull()
})

it("scrolls the replacement dock hit even when the query and result index stay the same", async () => {
  const scroll = vi.spyOn(findDom, "scrollRangeIntoView").mockImplementation(() => {})
  const wait = (seq: number, header: string, prompt: string) => ({
    ...event, seq, kind: "ask_ready" as const, tool_call_id: "ask",
    text: JSON.stringify({ questions: [{
      id: "routing", header, prompt, options: [{ id: "low", label: "Low" }, { id: "high", label: "High" }],
    }] }),
  })
  const user = { ...event, seq: 1, kind: "user_message" as const, text: "Review the routing policy" }
  const first = wait(2, "Threshold title", "Which route?")
  const state = reduceEvents(emptyTranscript(), [user, first])
  useApp.setState({
    activeId: "thread", transcriptMode: "user", transcript: state,
    status: { running: true, turn_id: "turn", awaiting_answer: true },
  })
  const conversation = (dockKey: number) => (
    <div data-composer-stage="">
      <Transcript state={state} loaded findQuery="threshold" findIndex={0} onSelectAgent={() => {}} />
      <div data-find-ask-host=""><PendingAskDock key={dockKey} /></div>
    </div>
  )
  const view = render(conversation(1))
  const dock = screen.getByTestId("pending-asks")
  expect(scroll).toHaveBeenCalledOnce()
  expect(scroll.mock.lastCall?.[0]).toBe(dock)
  expect(scroll.mock.lastCall?.[1].startContainer.parentElement).toHaveTextContent("Threshold title")

  const second = wait(3, "Routing choice", "Which threshold should apply?")
  act(() => useApp.setState({ transcript: reduceEvents(emptyTranscript(), [user, first, second]) }))
  expect(screen.getByTestId("pending-asks")).toBe(dock)
  await waitFor(() => expect(scroll).toHaveBeenCalledTimes(2))
  expect(scroll.mock.lastCall?.[0]).toBe(dock)
  expect(scroll.mock.lastCall?.[1].startContainer.parentElement).toHaveTextContent("Which threshold should apply?")

  view.rerender(conversation(2))
  const replacement = screen.getByTestId("pending-asks")
  expect(replacement).not.toBe(dock)
  await waitFor(() => expect(scroll).toHaveBeenCalledTimes(3))
  expect(scroll.mock.lastCall?.[0]).toBe(replacement)
})

it("finds a tool label without opening its result and updates on manual disclosure", async () => {
  const state = reduceEvents(emptyTranscript(), [
    { ...event, seq: 1, kind: "user_message", text: "Inspect the sample" },
    { ...event, seq: 2, kind: "tool_call", text: 'web_fetch({"url":"https://fixture.invalid/sample"})', tool_call_id: "fetch" },
    { ...event, seq: 3, kind: "tool_result", text: "Details from the fixture ◇", tool_call_id: "fetch" },
    { ...event, seq: 4, kind: "agent_message", text: "Example final answer" },
    { ...event, seq: 5, kind: "done", text: "Example final answer", created_at: completedAt },
  ])
  useApp.setState({ activeId: "thread", transcriptMode: "user" })
  const onFindCount = vi.fn()
  const transcript = (findQuery: string) => (
    <Transcript state={state} loaded findQuery={findQuery} onFindCount={onFindCount} onSelectAgent={() => {}} />
  )
  const view = render(transcript(""))
  const fold = screen.getByTestId("turn-process")
  expect(fold).toHaveAttribute("aria-expanded", "false")

  view.rerender(transcript("web_fetch"))
  const tool = screen.getByRole("button", { name: /web_fetch/ })
  expect(fold).toHaveAttribute("aria-expanded", "true")
  expect(tool).toHaveAttribute("aria-expanded", "false")
  expect(onFindCount).toHaveBeenLastCalledWith(1)

  // A single character never opens a heavy result automatically. An explicit
  // disclosure still changes what the current query can see.
  view.rerender(transcript("◇"))
  expect(fold).toHaveAttribute("aria-expanded", "false")
  expect(onFindCount).toHaveBeenLastCalledWith(0)
  fireEvent.click(fold)
  fireEvent.click(screen.getByRole("button", { name: /web_fetch/ }))
  await waitFor(() => expect(onFindCount).toHaveBeenLastCalledWith(1))
  fireEvent.click(fold)
  await waitFor(() => expect(onFindCount).toHaveBeenLastCalledWith(0))
})

it("reveals matching history as its details arrive without loading a closed fold", async () => {
  const fetched = "Archived detail needle"
  const read = vi.spyOn(api, "threadHistoryWork").mockResolvedValue({
    events: [{ ...event, seq: 2, kind: "reasoning", text: fetched }],
    seq: 2,
    has_more: false,
  })
  const state = reduceEvents(emptyTranscript(), [
    { ...event, seq: 1, kind: "user_message", text: "Inspect the sample" },
    { ...event, seq: 3, kind: "agent_message", text: "Example final answer" },
    { ...event, seq: 4, kind: "done", text: "Example final answer", created_at: completedAt },
  ])
  const manager = state.agents.manager
  manager.blocks = [
    ...manager.blocks.slice(0, 1),
    {
      id: "history-work:2:2", seq: 2, kind: "history_work", text: "", agentId: "manager", turnId: "turn",
      at: startedAt,
      historyWork: { from: 2, through: 2, turn_id: "turn", created_at: startedAt, agent_ids: [], thinking: true, tools: 0 },
    },
    ...manager.blocks.slice(1),
  ]
  useApp.setState({ activeId: "thread", transcriptMode: "user" })
  const onFindCount = vi.fn()
  const transcript = (findQuery: string) => (
    <Transcript state={state} loaded findQuery={findQuery} onFindCount={onFindCount} onSelectAgent={() => {}} />
  )
  const view = render(transcript(fetched))
  const fold = screen.getByTestId("turn-process")
  expect(fold).toHaveAttribute("aria-expanded", "false")
  expect(onFindCount).toHaveBeenLastCalledWith(0)
  expect(read).not.toHaveBeenCalled()

  fireEvent.click(fold)
  await waitFor(() => expect(screen.getByTestId("thought-scroll")).toHaveTextContent(fetched))
  await waitFor(() => expect(onFindCount).toHaveBeenLastCalledWith(1))
  expect(read).toHaveBeenCalledOnce()

  view.rerender(transcript("unrelated query"))
  expect(fold).toHaveAttribute("aria-expanded", "true")
  expect(screen.getByTestId("thought-toggle")).toHaveAttribute("aria-expanded", "false")
  expect(onFindCount).toHaveBeenLastCalledWith(0)

  view.rerender(transcript("detail needle"))
  expect(screen.getByTestId("thought-toggle")).toHaveAttribute("aria-expanded", "true")
  expect(onFindCount).toHaveBeenLastCalledWith(1)
  expect(read).toHaveBeenCalledOnce()
})

it("reopens a cached history group for Find without refetching it or loading other groups", async () => {
  const read = vi.spyOn(api, "threadHistoryWork").mockResolvedValue({
    events: [
      { ...event, seq: 2, kind: "reasoning", text: "Cached thought" },
      { ...event, seq: 3, kind: "tool_call", tool_call_id: "call", text: "read({})" },
      { ...event, seq: 4, kind: "tool_result", tool_call_id: "call", text: "Archived detail" },
    ],
    seq: 4, has_more: false,
  })
  const state = reduceEvents(emptyTranscript(), [
    { ...event, seq: 1, kind: "user_message", text: "Inspect the sample" },
    { ...event, seq: 5, kind: "agent_message", text: "Progress" },
    { ...event, seq: 9, kind: "agent_message", text: "Final answer" },
    { ...event, seq: 10, kind: "done", text: "Final answer", created_at: completedAt },
  ])
  const archive = (from: number): Block => ({
    id: `archive-${from}`, seq: from, kind: "history_work", agentId: "manager", turnId: "turn", at: startedAt, text: "",
    historyWork: { from, through: from + 2, turn_id: "turn", created_at: startedAt, agent_ids: [], thinking: true, tools: 1 },
  })
  const blocks = state.agents.manager.blocks
  blocks.splice(1, 0, archive(2))
  blocks.splice(3, 0, archive(6))
  useApp.setState({ activeId: "thread", transcriptMode: "user" })
  const onFindCount = vi.fn()
  const transcript = (findQuery: string) => (
    <Transcript state={state} loaded findQuery={findQuery} onFindCount={onFindCount} onSelectAgent={() => {}} />
  )
  const view = render(transcript(""))
  fireEvent.click(screen.getByTestId("turn-process"))
  const [first, second] = screen.getAllByTestId("work-fold")
  fireEvent.click(first)
  await screen.findByTestId("thought-toggle")
  fireEvent.click(first)
  expect(first).toHaveAttribute("aria-expanded", "false")
  for (const query of ["cached thought", "archived detail"]) {
    view.rerender(transcript(query))
    expect(first).toHaveAttribute("aria-expanded", "true")
    expect(second).toHaveAttribute("aria-expanded", "false")
    await waitFor(() => expect(onFindCount).toHaveBeenLastCalledWith(1))
    view.rerender(transcript(""))
    expect(first).toHaveAttribute("aria-expanded", "false")
  }
  view.rerender(transcript("read"))
  expect(first).toHaveAttribute("aria-expanded", "true")
  expect(screen.getByRole("button", { name: /read/i })).toHaveAttribute("aria-expanded", "false")
  expect(second).toHaveAttribute("aria-expanded", "false")
  expect(read).toHaveBeenCalledOnce()
})

const questionQueries = ["deployment region", "which cluster", "northern cluster", "wait for the canary"]

it.each(
  (["running", "done"] as const).flatMap((status) => questionQueries.map((query) => ({ status, query }))),
)(
  "finds $query in an answered question when the turn is $status",
  async ({ status, query }) => {
    const at = "2026-01-01T00:00:00Z"
    const turnId = "turn-1"
    const common = { agentId: "manager", turnId, at }
    const selected = { id: "north", label: "Northern cluster" }
    const other = { id: ASK_OTHER_ID, label: ASK_OTHER_LABEL }
    const blocks: Block[] = [
      { ...common, id: "user", seq: 1, kind: "user", text: "Deploy the service" },
      {
        ...common, id: "ask", seq: 2, kind: "question", text: "ask_user",
        question: {
          callId: "call-1",
          pending: false,
          questions: [
            {
              id: "region", header: "Deployment region", prompt: "Which cluster should receive traffic?",
              options: [selected, { id: "south", label: "Southern cluster" }, other],
            },
            {
              id: "timing", prompt: "When should traffic move?",
              options: [{ id: "now", label: "Immediately" }, { id: "later", label: "Tomorrow" }, other],
            },
          ],
          answers: { region: selected.label, timing: "Wait for the canary" },
        },
      },
      { ...common, id: "answer", seq: 4, kind: "answer", text: "Deployment complete" },
    ]
    const running = status === "running"
    const state: TranscriptState = {
      ...emptyTranscript(),
      running,
      agentOrder: ["manager"],
      agents: { manager: { id: "manager", role: "manager", status, activity: "", blocks } },
      turns: [{
        id: turnId, status, userText: blocks[0].text, agentIds: [], startedAt: at,
        ...(running ? {} : { endedAt: at, completedSeq: 5 }),
      }],
    }

    useApp.setState({ activeId: "thread", transcriptMode: "user" })
    const onFindCount = vi.fn()
    const transcript = (findQuery: string) => (
      <Transcript state={state} loaded findQuery={findQuery} onFindCount={onFindCount} onSelectAgent={() => {}} />
    )
    const view = render(transcript(""))
    const fold = screen.queryByTestId("turn-process")
    if (running) expect(fold).toBeNull()
    else expect(fold).toHaveAttribute("aria-expanded", "false")
    expect(screen.queryByTestId("ask-card")).not.toBeInTheDocument()

    view.rerender(transcript(query))
    if (fold) expect(fold).toHaveAttribute("aria-expanded", "true")
    expect(screen.getByTestId("ask-card")).toBeVisible()
    await waitFor(() => expect(onFindCount).toHaveBeenLastCalledWith(1))

    view.rerender(transcript("southern cluster"))
    if (fold) expect(fold).toHaveAttribute("aria-expanded", "false")
    expect(screen.queryByTestId("ask-card")).not.toBeInTheDocument()
    expect(onFindCount).toHaveBeenLastCalledWith(0)
  },
)
