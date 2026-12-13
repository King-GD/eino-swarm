import { useRef, type RefObject } from "react"
import { linkError } from "./client"
import { checkInboxMembers, reconcileInboxMembers } from "./inbox-members"
import { protectConfirmedReads, reduceInbox, type InboxGroupState, type InboxWindow } from "./inbox-window"
import type { RemoteLink } from "./link"
import { GROUP_ATTENTION, OpList, OpMore, type RemoteResponse, type ThreadView } from "./rpc"

type AttentionSnapshot = {
  rows: ThreadView[]
  head: string[]
  priorIds: Set<string>
  identities: Map<string, ThreadView>
  boundary?: ThreadView
  group: InboxGroupState
}

// Go emits RFC3339Nano. Comparing milliseconds or variable-width fractions can
// stop before an already loaded row in the same millisecond has been checked.
export function compareAttention(a: ThreadView, b: ThreadView): number {
  const time = (text: string) => {
    const match = /^(.*:\d{2})(?:\.(\d{1,9}))?(Z|[+-]\d{2}:\d{2})$/.exec(text)
    if (!match) throw new Error("invalid completion timestamp")
    const seconds = Date.parse(match[1] + match[3])
    if (!Number.isFinite(seconds)) throw new Error("invalid completion timestamp")
    return { seconds, fraction: (match[2] ?? "").padEnd(9, "0") }
  }
  const x = time(a.last_active_at), y = time(b.last_active_at)
  if (x.seconds !== y.seconds) return x.seconds - y.seconds
  if (x.fraction !== y.fraction) return x.fraction < y.fraction ? -1 : 1
  return a.id === b.id ? 0 : a.id < b.id ? -1 : 1
}

export async function readAttentionWindow(
  target: RemoteLink, first: RemoteResponse, prior: InboxWindow, current: () => boolean = () => true,
): Promise<AttentionSnapshot | null> {
  const boundary = prior.attention.reduce<ThreadView | undefined>((oldest, row) =>
    !oldest || compareAttention(row, oldest) < 0 ? row : oldest, undefined)
  const expanded = prior.attention.some((row) => !prior.attentionHead.includes(row.id))
  const head = (first.attention ?? []).map((row) => row.id)
  const rows = new Map((first.attention ?? []).map((row) => [row.id, row]))
  let page = first
  const seen = new Set<string>()
  while (expanded && boundary && page.attention_more
    && !(page.attention ?? []).some((row) => compareAttention(row, boundary) <= 0)) {
    const cursor = page.attention_cursor ?? ""
    if (!cursor || seen.has(cursor)) throw new Error("completion page did not advance")
    seen.add(cursor)
    const previous = page.attention?.at(-1)
    page = await target.rpc({ op: OpMore, group: GROUP_ATTENTION, cursor })
    if (!current()) return null
    if (!page.ok) throw new Error(page.error || page.code || "")
    const last = page.attention?.at(-1)
    if (page.attention_more && (!last || (previous && compareAttention(last, previous) >= 0))) {
      throw new Error("completion page did not advance")
    }
    for (const row of page.attention ?? []) rows.set(row.id, row)
  }
  return { rows: [...rows.values()], head, boundary, priorIds: new Set(prior.attention.map((row) => row.id)), identities: completionIdentities(prior),
    group: { id: GROUP_ATTENTION, more: Boolean(page.attention_more), cursor: page.attention_cursor ?? "" } }
}

export function reconcileInbox(current: InboxWindow, first: RemoteResponse, snapshot: AttentionSnapshot): InboxWindow {
  const identities = completionIdentities(current)
  const next = reduceInbox(current, preserveConcurrentCompletions(first, snapshot.identities, identities), "replace")
  const observed = new Map(snapshot.rows.map((row) => [row.id, row]))
  // More may have extended the window while this refresh was awaiting a page.
  // Only the captured range is authoritative; keep the newer extension/cursor.
  const extension = current.attention.filter((row) => !snapshot.priorIds.has(row.id) && !observed.has(row.id)
    && (!snapshot.boundary || compareAttention(row, snapshot.boundary) < 0))
  const group = extension.length > 0 ? current.groups.find((g) => g.id === GROUP_ATTENTION) ?? snapshot.group : snapshot.group
  const newer = [...identities.values()].filter((row) =>
    (row.completed_seq ?? 0) > (snapshot.identities.get(row.id)?.completed_seq ?? 0)
    && (row.completed_seq ?? 0) > (observed.get(row.id)?.completed_seq ?? 0))
  // A later RPC can verify completion14 while this request still holds read12.
  // Capture request-start identities, so that older snapshot cannot erase14.
  for (const row of [...extension, ...newer]) observed.set(row.id, row)
  const rows = [...observed.values()].filter((row) => row.unread).sort((a, b) => compareAttention(b, a))
  return protectConfirmedReads({ ...next, attention: rows,
    attentionHead: snapshot.head, groups: [...next.groups.filter((g) => g.id !== GROUP_ATTENTION), group] })
}

function completionIdentities(window: InboxWindow): Map<string, ThreadView> {
  const rows = new Map<string, ThreadView>()
  for (const row of [...window.attention, ...window.head, ...window.tail]) {
    if ((row.completed_seq ?? 0) >= (rows.get(row.id)?.completed_seq ?? 0)) rows.set(row.id, row)
  }
  return rows
}

function preserveConcurrentCompletions(page: RemoteResponse, prior: Map<string, ThreadView>, current: Map<string, ThreadView>): RemoteResponse {
  const protect = (row: ThreadView) => {
    const latest = current.get(row.id)
    if (!latest?.completed_seq || latest.completed_seq <= (prior.get(row.id)?.completed_seq ?? 0)
      || latest.completed_seq <= (row.completed_seq ?? 0)) return row
    return { ...row, completed_seq: latest.completed_seq, unread: latest.unread }
  }
  return { ...page, threads: page.threads?.map(protect), attention: page.attention?.map(protect),
    groups: page.groups?.map((group) => ({ ...group, threads: group.threads?.map(protect) })) }
}

export async function loadMoreInbox(opts: {
  link: RefObject<RemoteLink | null>
  window: RefObject<InboxWindow>
  busy: RefObject<boolean>
  generation: RefObject<number>
  setLoadingGroup: (group: string) => void
  setLoadingMore: (loading: boolean) => void
  onPage: (page: RemoteResponse, target: RemoteLink, group?: string) => void
  onError: (error: unknown) => void
}, group?: string) {
  const target = opts.link.current
  if (!target?.alive() || opts.busy.current) return
  const { groups, more, cursor, inboxRevision } = opts.window.current
  const section = group ? groups.find((row) => row.id === group) : undefined
  if (group ? !section?.more : !more) return
  const prior = completionIdentities(opts.window.current)
  const generation = opts.generation.current
  const current = () => opts.link.current === target && opts.generation.current === generation
  opts.busy.current = true
  if (group) opts.setLoadingGroup(group)
  else opts.setLoadingMore(true)
  try {
    const page = await target.rpc({ op: OpMore, cursor: group ? section?.cursor : cursor, group })
    if (!current()) return
    // The next List may already have proved deletion while More was in
    // flight. Don't reintroduce rows from its superseded catalog.
    const observedRevision = opts.window.current.inboxRevision
    if (page.inbox_revision && observedRevision && observedRevision !== inboxRevision && page.inbox_revision !== observedRevision) return
    opts.onPage(preserveConcurrentCompletions(page, prior, completionIdentities(opts.window.current)), target, group)
  } catch (error) {
    if (current()) opts.onError(error)
  } finally {
    if (current()) {
      opts.busy.current = false
      opts.setLoadingMore(false)
      opts.setLoadingGroup("")
    }
  }
}

/** One list refresh per host at a time; an old host cannot paint the new inbox. */
export function useInboxRefresh(opts: {
  link: RefObject<RemoteLink | null>
  window: RefObject<InboxWindow>
  generation?: RefObject<number>
  onPage: (page: RemoteResponse, next: InboxWindow, target: RemoteLink) => void
  onError: (message: string) => void
}) {
  const latest = useRef(opts)
  latest.current = opts
  const pending = useRef(new Map<RemoteLink, number>())
  return async (target: RemoteLink, first?: RemoteResponse) => {
    const generation = latest.current.generation?.current ?? 0
    if (latest.current.link.current !== target || pending.current.get(target) === generation) return null
    pending.current.set(target, generation)
    const prior = latest.current.window.current
    const current = () => latest.current.link.current === target && (latest.current.generation?.current ?? 0) === generation
    try {
      const page = first ?? await target.rpc({ op: OpList })
      if (!current()) return null
      if (!page.ok) throw new Error(page.error || page.code || "")
      const snapshot = await readAttentionWindow(target, page, prior, current)
      if (!snapshot || !current()) return null
      const check = await checkInboxMembers(target, page, latest.current.window.current, current)
      if (!current()) return null
      const next = reconcileInbox(latest.current.window.current, page, snapshot)
      latest.current.onPage(page, reconcileInboxMembers(next, page, check), target)
      return page
    } catch (error) {
      if (current()) latest.current.onError(linkError(error))
      return null
    } finally {
      if (pending.current.get(target) === generation) pending.current.delete(target)
    }
  }
}
