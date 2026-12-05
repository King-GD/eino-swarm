import { fireEvent, render, screen } from "@testing-library/react"
import { expect, it } from "vitest"
import { AgentFailure } from "./agent-failure"
import { AgentTranscript } from "./agent-transcript"
import { GenerationNotice } from "./generation-notice"
import { emptyTranscript, reduceEvents } from "@/lib/transcript"
import { useApp } from "@/store/app"
import { useSettingsSheet } from "@/store/settings-sheet"

it.each(["pending", "recovered", "none"])("shows the durable reason and %s recovery in agent detail without a failure banner", (recovery) => {
  useApp.setState({ locale: "en" })
  const state = reduceEvents(emptyTranscript(), [{ thread_id: "th", turn_id: "turn", agent_id: "worker", kind: recovery === "recovered" ? "generation_recovered" : "generation_interrupted", seq: 2, text: JSON.stringify({ reason: "output_limit", detail: "max tokens", recovery }), created_at: "" }])
  render(<AgentTranscript agent={state.agents.worker} />)
  expect(screen.getByTestId("generation-notice")).toHaveTextContent(/output budget/)
  expect(screen.getByTestId("generation-notice")).toHaveTextContent(recovery === "pending" ? /pending/ : recovery === "recovered" ? /resumed/ : /not scheduled/)
  expect(screen.getByTestId("generation-notice")).not.toHaveClass("text-destructive")
})

it("opens Max completion tokens when an output-limit interruption has no automatic recovery", () => {
  useApp.setState({ locale: "en" })
  useSettingsSheet.setState({ open: false, section: "general", focus: undefined })
  const state = reduceEvents(emptyTranscript(), [{
    thread_id: "th", turn_id: "turn", agent_id: "manager", kind: "generation_interrupted", seq: 2,
    text: JSON.stringify({
      reason: "output_limit",
      detail: "the model used its whole output budget before it produced an answer",
      recovery: "none",
    }),
    created_at: "",
  }])
  const block = state.agents.manager.blocks.find((row) => row.generation)
  expect(block?.generation).toBeTruthy()
  render(<GenerationNotice block={block!} />)
  expect(screen.getByText("You can raise the per-request output limit in Settings.")).toBeVisible()
  fireEvent.click(screen.getByRole("button", { name: "Max completion tokens" }))
  expect(useSettingsSheet.getState()).toMatchObject({
    open: true, section: "swarm", focus: "max_completion_tokens",
  })
})

it("keeps automatic recovery notices free of a settings link while recovery is pending", () => {
  useApp.setState({ locale: "en" })
  const state = reduceEvents(emptyTranscript(), [{
    thread_id: "th", turn_id: "turn", agent_id: "manager", kind: "generation_interrupted", seq: 2,
    text: JSON.stringify({ reason: "output_limit", detail: "max tokens", recovery: "pending" }),
    created_at: "",
  }])
  const block = state.agents.manager.blocks.find((row) => row.generation)
  render(<GenerationNotice block={block!} />)
  expect(screen.queryByRole("button", { name: "Max completion tokens" })).toBeNull()
})

it.each([
  ["zh", "模型服务返回了未完成的响应，未说明原因。"],
  ["en", "The model service returned an incomplete response without giving a reason."],
] as const)("shows one public reason in the worker failure card and interruption notice in %s", (locale, reason) => {
  useApp.setState({ locale })
  const raw = "[NodeRunError] responses did not complete: upstream did not provide a reason\n----------------\nnode path: [node_1, ChatModel]"
  const event = { thread_id: "th", turn_id: "turn", agent_id: "worker", created_at: "" }
  const state = reduceEvents(emptyTranscript(), [
    { ...event, kind: "generation_interrupted", seq: 1, text: JSON.stringify({ reason: "model_error", detail: "the model service returned an incomplete response without giving a reason", recovery: "none" }) },
    { ...event, kind: "finished", seq: 2, err: raw },
  ])
  const worker = state.agents.worker
  render(<><AgentFailure agent={worker} /><AgentTranscript agent={worker} /></>)
  expect(screen.getByTestId("agent-failure-error")).toHaveTextContent(reason)
  expect(screen.getByTestId("generation-notice")).toHaveTextContent(reason)
  expect(screen.getByTestId("agent-failure")).not.toHaveTextContent(/NodeRunError|node path|ChatModel/)
  expect(worker.error).toBe(raw)
})

it("localizes the hosted tool timeout in both worker error surfaces", () => {
  useApp.setState({ locale: "zh" })
  const detail = "a hosted tool did not finish before its deadline"
  const event = { thread_id: "th", turn_id: "turn", agent_id: "worker", created_at: "" }
  const state = reduceEvents(emptyTranscript(), [
    { ...event, kind: "generation_interrupted", seq: 1, text: JSON.stringify({ reason: "model_error", detail, recovery: "none" }) },
    { ...event, kind: "finished", seq: 2, err: detail },
  ])
  const worker = state.agents.worker
  render(<><AgentFailure agent={worker} /><AgentTranscript agent={worker} /></>)
  expect(screen.getByTestId("agent-failure-error")).toHaveTextContent("网关托管工具未能在时限内完成。")
  expect(screen.getByTestId("generation-notice")).toHaveTextContent("网关托管工具未能在时限内完成。")
})
