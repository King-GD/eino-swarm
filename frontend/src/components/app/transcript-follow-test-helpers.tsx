import { act, render, screen } from "@testing-library/react"
import { onTestFinished, vi } from "vitest"

import { Transcript } from "./transcript"
import { emptyTranscript, reduceEvents, type Block, type TranscriptState } from "@/lib/transcript"
import { useApp } from "@/store/app"

export function answer(id: string): Block {
  return { id, kind: "answer", text: id, turnId: "current", agentId: "manager", seq: 3, at: "2026-11-02T00:00:00Z" }
}

export function transcript(extra: Block[] = []): TranscriptState {
  const blocks: Block[] = [
    { ...answer("first"), kind: "user" as const, text: "Earlier request", turnId: "early" },
    { ...answer("last"), kind: "user" as const, text: "Current request" },
    ...extra,
  ].map((block, i) => ({ ...block, seq: i + 1 }))
  return {
    ...emptyTranscript(),
    agents: { manager: { id: "manager", role: "manager", status: "running", activity: "", blocks } },
    agentOrder: ["manager"],
  }
}

export async function paint() {
  await act(async () => {
    await new Promise<void>((resolve) => requestAnimationFrame(() => resolve()))
  })
}

export function resetScrollApp(activeId?: string) {
  act(() => useApp.setState({ activeId, turns: [], historyHasMore: false, historyLoading: false }))
}

export function mockAssistantRects(
  root: HTMLElement,
  resolve: (el: HTMLElement) => { top: number; height: number } | undefined,
) {
  const nativeRect = HTMLElement.prototype.getBoundingClientRect
  const spy = vi.spyOn(HTMLElement.prototype, "getBoundingClientRect").mockImplementation(function (this: HTMLElement) {
    if (this === root) return new DOMRect(0, 0, 500, root.clientHeight || 400)
    if (this.dataset.slot === "assistant-message") {
      const box = resolve(this)
      if (box) return new DOMRect(0, box.top - root.scrollTop, 500, box.height)
    }
    return nativeRect.call(this)
  })
  onTestFinished(() => spy.mockRestore())
  return spy
}

export function setScrollBox(root: HTMLElement, { clientHeight = 400, scrollHeight = 1800 } = {}) {
  Object.defineProperty(root, "clientHeight", { configurable: true, value: clientHeight })
  Object.defineProperty(root, "scrollHeight", { configurable: true, value: scrollHeight })
}

export async function longAnswerView() {
  const view = render(<Transcript state={transcript()} loaded onSelectAgent={() => {}} />)
  const root = screen.getByTestId("transcript")
  Object.defineProperty(root, "clientHeight", { configurable: true, value: 400 })
  await paint()
  mockAssistantRects(root, (el) => ({
    top: el.textContent?.includes("Second answer") ? 2100 : 600,
    height: 1200,
  }))
  Object.defineProperty(root, "scrollHeight", { configurable: true, value: 1800 })
  const show = (state: TranscriptState) => view.rerender(<Transcript state={state} loaded onSelectAgent={() => {}} />)
  const update = (text: string) => show(transcript([{ ...answer("a"), text, streaming: true }]))
  return { root, show, update }
}

export async function goalView() {
  const { root, show } = await longAnswerView()
  let state = emptyTranscript()
  let seq = 0
  const send = (turnId: string, ...kinds: string[]) => {
    state = reduceEvents(state, kinds.map((kind) => ({
      thread_id: "scroll-test", turn_id: turnId, agent_id: "manager", kind,
      tool_call_id: kind.startsWith("tool_") ? "lookup" : undefined,
      seq: kind === "delta" || kind === "reasoning_delta" ? 0 : ++seq, created_at: "2026-11-02T00:00:00Z",
      text: kind === "tool_call" ? "exec {}" : turnId === "second" ? "Second answer" : "First answer",
    })))
    show(state)
  }
  const emit = (events: Array<{
    turn_id?: string
    kind: string
    text?: string
    message_id?: string
    tool_call_id?: string
  }>) => {
    state = reduceEvents(state, events.map((ev) => ({
      thread_id: "scroll-test",
      turn_id: ev.turn_id ?? "first",
      agent_id: "manager",
      kind: ev.kind,
      message_id: ev.message_id,
      tool_call_id: ev.tool_call_id ?? (ev.kind.startsWith("tool_") ? "lookup" : undefined),
      seq: ev.kind === "delta" || ev.kind === "reasoning_delta" ? 0 : ++seq,
      created_at: "2026-11-02T00:00:00Z",
      text: ev.text ?? (ev.kind === "tool_call" ? "exec {}" : "First answer"),
    })))
    show(state)
  }
  send("first", "user_message")
  return { root, send, emit }
}
