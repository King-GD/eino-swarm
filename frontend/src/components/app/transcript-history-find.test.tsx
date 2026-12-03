import { act, cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react"
import { afterEach, expect, it, vi } from "vitest"

import { api } from "@/lib/api"
import { emptyTranscript, type Block, type TranscriptState } from "@/lib/transcript"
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
