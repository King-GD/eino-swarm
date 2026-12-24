import { ApiError, api } from "@/lib/api"
import { unreadFindings } from "@/lib/schedule-view"
import type { Schedule, Thread } from "@/lib/types"

export type ScheduleConversationNotice = "schedule.noConversationYet" | "schedule.conversationUnavailable"

const MAX_UNCATALOGED_ACTIONABLE_PROBES = 2
const MAX_CATALOGED_PROBES = 4

function scheduleTarget(row: Schedule): string {
  return row.target_thread_id?.trim() || (row.kind === "thread" ? row.thread_id?.trim() ?? "" : "")
}

async function available(id: string): Promise<boolean> {
  if (!id) return false
  try {
    return !(await api.thread(id)).thread.archived
  } catch (error) {
    if (error instanceof ApiError && error.status === 404) return false
    throw error
  }
}

function uniqueNonEmpty(ids: (string | undefined)[], exclude?: string): string[] {
  const out: string[] = []
  const seen = new Set<string>(exclude ? [exclude] : [])
  for (const raw of ids) {
    const id = raw?.trim()
    if (!id || seen.has(id)) continue
    seen.add(id)
    out.push(id)
  }
  return out
}

export async function resolveScheduleConversation(
  row: Schedule,
  knownThreads: readonly Pick<Thread, "id" | "archived">[] = [],
): Promise<{ id: string; unreadRunIds: string[] } | { notice: ScheduleConversationNotice }> {
  let detail: Awaited<ReturnType<typeof api.schedule>>
  try {
    detail = await api.schedule(row.id)
  } catch (error) {
    if (error instanceof ApiError && error.status === 404) return { notice: "schedule.conversationUnavailable" }
    const cachedTarget = scheduleTarget(row)
    if (await available(cachedTarget)) return { id: cachedTarget, unreadRunIds: [] }
    throw error
  }

  const { schedule, runs } = detail
  if (schedule.status === "cancelled") return { notice: "schedule.conversationUnavailable" }
  const unread = unreadFindings(runs)
  const target = scheduleTarget(schedule)
  if (target && await available(target)) {
    return { id: target, unreadRunIds: unread.filter((run) => run.thread_id.trim() === target).map((run) => run.id) }
  }

  // The engine lists runs oldest first. Resolve historical runs against the
  // live conversation catalog instead of probing every archived quiet run.
  const newest = [...runs].reverse()
  const actionable = uniqueNonEmpty([
    ...unread.map((run) => run.thread_id),
    ...newest.filter((run) => run.status === "running" || run.status === "findings" || run.status === "error").map((run) => run.thread_id),
  ], target)
  const quiet = uniqueNonEmpty(
    newest.filter((run) => run.status === "quiet").map((run) => run.thread_id),
    target,
  )
  const liveIds = new Set(knownThreads.filter((thread) => !thread.archived).map((thread) => thread.id.trim()).filter(Boolean))
  // Preserve strict unread/actionable priority over quiet candidates even when
  // a brand-new actionable thread has not yet appeared in the cached catalog.
  const actionableCandidates: string[] = []
  let catalogedCount = 0
  let uncatalogedCount = 0
  for (const id of actionable) {
    if (liveIds.has(id)) {
      if (catalogedCount < MAX_CATALOGED_PROBES) {
        actionableCandidates.push(id)
        catalogedCount++
      }
    } else if (uncatalogedCount < MAX_UNCATALOGED_ACTIONABLE_PROBES) {
      actionableCandidates.push(id)
      uncatalogedCount++
    }
  }
  const quietCandidates = quiet.filter((id) => liveIds.has(id)).slice(0, MAX_CATALOGED_PROBES)

  for (const id of [...actionableCandidates, ...quietCandidates]) {
    if (await available(id)) {
      return { id, unreadRunIds: unread.filter((run) => run.thread_id.trim() === id).map((run) => run.id) }
    }
  }
  return { notice: schedule.kind === "standalone" && schedule.run_count === 0
    ? "schedule.noConversationYet" : "schedule.conversationUnavailable" }
}
