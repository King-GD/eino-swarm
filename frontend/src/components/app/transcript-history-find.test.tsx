import { act, cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react"
import { afterEach, expect, it, vi } from "vitest"

import { api } from "@/lib/api"
import { emptyTranscript, reduceEvents, type Block, type TranscriptState } from "@/lib/transcript"
import { ASK_OTHER_ID, ASK_OTHER_LABEL } from "@/lib/transcript-ask"
import { useApp } from "@/store/app"
import { Transcript } from "./transcript"

afterEach(() => {
  cleanup()
  vi.restoreAllMocks()
  useApp.setState({ activeId: undefined })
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
    const fold = screen.getByTestId(running ? "work-fold" : "turn-process")
    if (running) {
      expect(fold).toHaveAttribute("aria-expanded", "true")
      expect(screen.queryByTestId("ask-card")).not.toBeInTheDocument()
      fireEvent.click(fold)
    }
    expect(fold).toHaveAttribute("aria-expanded", "false")

    view.rerender(transcript(query))
    expect(fold).toHaveAttribute("aria-expanded", "true")
    expect(screen.getByTestId("ask-card")).toBeVisible()
    await waitFor(() => expect(onFindCount).toHaveBeenLastCalledWith(1))

    view.rerender(transcript("southern cluster"))
    expect(fold).toHaveAttribute("aria-expanded", "false")
    expect(onFindCount).toHaveBeenLastCalledWith(0)
  },
)
