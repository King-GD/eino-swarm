import type { MockHost } from "./mock-link"
import type { MockThread } from "./mock-threads"
import type { Step } from "./mock-turn"
import type { WakeView } from "./rpc"

export function quietWaitHistory() {
  return new URLSearchParams(location.search).get("history") === "quiet-wait"
}

export function mockWake(thread: MockThread): WakeView | undefined {
  if (!thread.waiting) return undefined
  return {
    id: `w-${thread.id}`,
    last_run_at: thread.lastCheckAt === undefined ? undefined : new Date(thread.lastCheckAt).toISOString(),
    next_run_at: new Date((thread.lastCheckAt ?? Date.now()) + 9 * 60_000).toISOString(),
  }
}

export function quietCheckSteps(turnID: string, findings: string): Step[] {
  const report = { findings, quiet: !findings }
  return [
    { kind: "schedule_fired", turnID, text: "Scheduled check." },
    { kind: "tool_call", turnID, callID: turnID, text: `report_schedule(${JSON.stringify({ findings })})` },
    { kind: "tool_result", turnID, callID: turnID, text: JSON.stringify({ ok: true, ...report }) },
    { kind: "schedule_report", turnID, text: JSON.stringify(report) },
    { kind: "done", turnID },
  ]
}

export function runQuietCheck(host: MockHost, thread: MockThread): boolean {
  if (!quietWaitHistory() || !thread.waiting) return false
  const lastCheck = Date.now()
  const turnID = `manual-${lastCheck}`
  const [fired, ...steps] = quietCheckSteps(turnID, "")
  const terminal = steps.pop()!
  const completed = thread.completedSeq
  thread.waiting = false
  thread.running = true
  host.push(thread, fired)
  host.push(thread, { kind: "reasoning", turnID, text: "Comparing the two recorded runs." })
  host.push(thread, { kind: "agent_message", turnID, text: "The latest check completed successfully." })
  for (const step of steps) host.push(thread, step)
  host.later(() => {
    thread.lastCheckAt = lastCheck
    thread.waiting = true
    thread.running = false
    host.push(thread, { ...terminal, scheduleQuiet: false })
    thread.completedSeq = completed
  }, 1200)
  return true
}
