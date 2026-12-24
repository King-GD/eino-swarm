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
  const liveIds = new Set(knownThreads.filter((thread) => !thread.archived).map((thread) => thread.id.trim()).filter(Boolean))

  const boundCandidates = (ids: string[]): string[] => {
    const out: string[] = []
    let cataloged = 0
    let uncataloged = 0
    for (const id of ids) {
      if (liveIds.has(id)) {
        if (cataloged < MAX_CATALOGED_PROBES) {
          out.push(id)
          cataloged++
        }
      } else if (uncataloged < MAX_UNCATALOGED_ACTIONABLE_PROBES) {
        out.push(id)
        uncataloged++
      }
    }
    return out
  }

  // Open an available conversation with unread findings first so retargeting a
  // schedule cannot strand unread findings in its previous conversation.
  const probed = new Set<string>()
  const check = async (id: string) => {
    if (!id || probed.has(id)) return false
    probed.add(id)
    return available(id)
  }
  if (target && unread.some((run) => run.thread_id.trim() === target) && await check(target)) {
    return { id: target, unreadRunIds: unread.filter((run) => run.thread_id.trim() === target).map((run) => run.id) }
  }
  const otherUnread = boundCandidates(uniqueNonEmpty(unread.map((run) => run.thread_id), target))
  for (const id of otherUnread) {
    if (await check(id)) {
      return { id, unreadRunIds: unread.filter((run) => run.thread_id.trim() === id).map((run) => run.id) }
    }
  }
  if (target && await check(target)) {
    return { id: target, unreadRunIds: [] }
  }

  // The engine lists runs oldest first. Resolve historical runs against the
  // live conversation catalog instead of probing every archived quiet run.
  const newest = [...runs].reverse()
  const actionableCandidates = boundCandidates(uniqueNonEmpty(
    newest.filter((run) => run.status === "running" || run.status === "findings" || run.status === "error").map((run) => run.thread_id),
    target,
  ))
  const quietCandidates = uniqueNonEmpty(
    newest.filter((run) => run.status === "quiet").map((run) => run.thread_id),
    target,
  ).filter((id) => liveIds.has(id)).slice(0, MAX_CATALOGED_PROBES)

  for (const id of [...actionableCandidates, ...quietCandidates]) {
    if (await check(id)) {
      return { id, unreadRunIds: unread.filter((run) => run.thread_id.trim() === id).map((run) => run.id) }
    }
  }
  return { notice: schedule.kind === "standalone" && schedule.run_count === 0
    ? "schedule.noConversationYet" : "schedule.conversationUnavailable" }
}
