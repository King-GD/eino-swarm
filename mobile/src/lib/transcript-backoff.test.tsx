import { fireEvent, render, screen } from "@testing-library/react"
import { afterEach, expect, it } from "vitest"

import { renderBlock } from "@/components/thread-blocks"
import { setLocale } from "./i18n"
import type { RemoteEvent } from "./rpc"
import { applyEvent, phoneAgents } from "./transcript"

afterEach(() => setLocale("en"))

function event(text: object, seq: number, agent_id = "manager"): RemoteEvent {
  return { thread_id: "thread", turn_id: "turn", seq, kind: "model_backoff", created_at: "2026-01-01T00:00:00Z", agent_id, text: JSON.stringify(text) }
}

it("shows one service cooldown across manager and worker callers on live and history replay", () => {
  const events = [
    event({ scope: "origin", cooldown_id: "service-a:1", wait_ms: 4999 }, 1),
    event({ scope: "origin", cooldown_id: "service-a:1", wait_ms: 2000 }, 2, "worker-a"),
    event({ scope: "origin", cooldown_id: "service-a:1", wait_ms: 0 }, 3, "worker-b"),
    event({ scope: "origin", cooldown_id: "service-a:2", wait_ms: 10000 }, 4),
  ]
  const live = events.reduce(applyEvent, [])
  expect(live.map((block) => block.text)).toEqual([
    "Waiting 5s before retrying the model request.",
    "Waiting 10s before retrying the model request.",
  ])
  expect(phoneAgents(live)).toEqual([])
  expect(events.reduce(applyEvent, [])).toEqual(live)
  expect(applyEvent(live, events[0])).toEqual(live)
  setLocale("zh")
  render(renderBlock(live[0]))
  expect(screen.getByText("等待 5 秒后重试模型请求。")).toBeVisible()
})

it("keeps the active-probe unknown duration out of the phone chat", () => {
  expect(applyEvent([], event({ scope: "origin", cooldown_id: "service:1", wait_ms: 0 }, 1))).toEqual([])
})

it("describes private answer recovery separately and never adds a classifier worker", () => {
  const events = [
    event({ scope: "schedule_answer", candidate_id: "private-answer", code: "classification_unavailable", wait_ms: 5000 }, 1, "schedule-answer-policy"),
    event({ scope: "schedule_answer", candidate_id: "private-answer", code: "classification_deferred", wait_ms: 0 }, 2, "schedule-answer-policy"),
  ]
  const blocks = events.reduce(applyEvent, [])
  expect(blocks.map((block) => block.text)).toEqual([
    "Waiting 5s before checking the unpublished answer again.",
    "Answer verification was deferred. The unpublished answer is retained.",
  ])
  expect(phoneAgents(blocks)).toEqual([])
  expect(JSON.stringify(blocks)).not.toContain("private-answer")
  setLocale("zh")
  render(<>{blocks.map((block) => <div key={block.id}>{renderBlock(block)}</div>)}</>)
  expect(screen.getByText("等待 5 秒后重试未发布答复的核对。")).toBeVisible()
  expect(screen.getByText("答复核对已暂缓，未发布候选已保留。")).toBeVisible()
})

it("uses the released answer as the only visible result after three invalid scope quotes", () => {
  const candidate = { scope: "schedule_answer", candidate_id: "private-answer", code: "classification_invalid", detail: "scope_quote" }
  const events = [
    ...[5_000, 10_000, 0].map((wait_ms, index) => event({ ...candidate, attempt: index + 1, wait_ms }, index + 1, "schedule-answer-policy")),
    event({ ...candidate, code: "classification_deferred", detail: "invalid", attempt: 3, wait_ms: 0, last_failure: candidate }, 4, "schedule-answer-policy"),
  ]
  const waiting = events.reduce(applyEvent, [])
  expect(waiting).toEqual([])
  const reply = { ...events[0], seq: 5, kind: "agent_message", agent_id: "manager", text: "The inspection is complete." }
  expect(applyEvent(waiting, reply)).toEqual([expect.objectContaining({ kind: "answer", text: reply.text })])
  expect(phoneAgents(waiting)).toEqual([])
})

it.each([
  ["unavailable", "连续核对请求失败达到上限，已暂缓。"],
  ["attempts", "这份候选答复的核对总尝试次数达到上限，已暂缓。"],
])("shows the phone retry explanation at the %s limit", (detail, reason) => {
  setLocale("zh")
  const receipt = event({ scope: "schedule_answer", candidate_id: "private-answer", code: "classification_deferred", detail, attempt: 3, wait_ms: 0, cause: "private-fragment" }, 1, "schedule-answer-policy")
  const blocks = applyEvent([], receipt)
  expect(applyEvent(blocks, receipt)).toEqual(blocks)
  expect(phoneAgents(blocks)).toEqual([])
  render(renderBlock(blocks[0]))
  const details = screen.getByRole("button", { name: "重试说明" })
  expect(details).toHaveAttribute("aria-expanded", "false")
  fireEvent.click(details)
  expect(screen.getByText(reason)).toBeVisible()
  expect(screen.getByText("核对尝试次数：3")).toBeVisible()
  expect(JSON.stringify(blocks)).not.toContain("private-")
})

it.each([undefined, "scope_quote", "private-fragment", { message: "private-fragment" }])("keeps invalid phone receipts off the chat for detail %j", (detail) => {
  expect(applyEvent([], event({ scope: "schedule_answer", code: "classification_invalid", detail, wait_ms: 5000 }, 1))).toEqual([])
})

it("removes a recovered candidate's waiting notice and leaves other waits visible", () => {
  const scope = "schedule_answer"
  const recovered = event({ scope, candidate_id: "candidate-a", code: "classification_recovered", wait_ms: 0 }, 3)
  const waiting = event({ scope, candidate_id: "candidate-a", code: "classification_unavailable", wait_ms: 5000 }, 1)
  const other = event({ scope, candidate_id: "candidate-b", code: "classification_unavailable", wait_ms: 10000 }, 2)
  const blocks = [recovered, other, waiting].reduce(applyEvent, [])
  setLocale("zh")
  render(<>{blocks.map((block) => <div key={block.id}>{renderBlock(block)}</div>)}</>)
  expect(screen.queryByText("等待 5 秒后重试未发布答复的核对。")).not.toBeInTheDocument()
  expect(screen.getByText("等待 10 秒后重试未发布答复的核对。")).toBeVisible()
  expect(applyEvent(blocks, { ...recovered, seq: 4, kind: "worker_progress", text: "[]" })).toBe(blocks)
})

it.each([
  ["security_guard", "上游安全策略拦截了核对请求（HTTP 403）。"],
  ["forbidden", "上游拒绝了核对请求（HTTP 403）。"],
  ["content_filter", "上游内容过滤阻止了答复核对。"],
])("explains %s without rendering upstream text or promising a retry", (detail, reason) => {
  const body = { scope: "schedule_answer", code: "classification_deferred", detail, attempt: 1, wait_ms: 0,
    candidate_id: "private-answer", cause: "private-echo", last_failure: { code: "classification_blocked", detail: "private-detail" } }
  setLocale("zh")
  const blocks = applyEvent([], event(body, 1, "schedule-answer-policy"))
  expect(JSON.stringify(blocks)).not.toContain("private-")
  render(renderBlock(blocks[0]))
  expect(screen.getByText("核对被拦截，答复未发布。")).toBeVisible()
  fireEvent.click(screen.getByRole("button", { name: "重试说明" }))
  expect(screen.getByText(reason + "不会自动重试这份答复。")).toBeVisible()
  expect(document.body).not.toHaveTextContent(/private-|等待 .* 秒/)
})
