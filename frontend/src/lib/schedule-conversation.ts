import { ApiError, api } from "@/lib/api"
import { unreadFindings } from "@/lib/schedule-view"
import type { Schedule } from "@/lib/types"

export type ScheduleConversationNotice = "schedule.noConversationYet" | "schedule.conversationUnavailable"

function scheduleTarget(row: Schedule): string {
  return row.target_thread_id?.trim() || (row.kind === "thread" ? row.thread_id?.trim() ?? "" : "")
}

export async function resolveScheduleConversation(
  row: Schedule,
): Promise<{ id: string; unreadRunIds: string[] } | { notice: ScheduleConversationNotice }> {
  let detail: Awaited<ReturnType<typeof api.schedule>>
  try {
    detail = await api.schedule(row.id)
  } catch (error) {
    if (error instanceof ApiError && error.status === 404) return { notice: "schedule.conversationUnavailable" }
    throw error
  }

  const { schedule, runs } = detail
  if (schedule.status === "cancelled") return { notice: "schedule.conversationUnavailable" }
  const unread = unreadFindings(runs)
  // The engine lists runs oldest first. Give unread results priority and
  // leave quiet runs reachable after newer actionable results are checked.
  const newest = [...runs].reverse()
  const candidates = [
    scheduleTarget(schedule),
    ...unread.map((run) => run.thread_id),
    ...newest.filter((run) => run.status === "running" || run.status === "findings" || run.status === "error").map((run) => run.thread_id),
    ...newest.filter((run) => run.status === "quiet").map((run) => run.thread_id),
  ]
  // A result thread can be moved after the schedule fired. Historical runs
  // remain valid even when the schedule's current project differs.
  const threads = await api.threads(false)
  const available = new Set(threads.filter((thread) => !thread.archived).map((thread) => thread.id))
  for (const id of new Set(candidates.map((id) => id?.trim()))) {
    if (!id) continue
    if (!available.has(id)) continue
    return { id, unreadRunIds: unread.filter((run) => run.thread_id.trim() === id).map((run) => run.id) }
  }
  return { notice: schedule.kind === "standalone" && schedule.run_count === 0
    ? "schedule.noConversationYet" : "schedule.conversationUnavailable" }
}
