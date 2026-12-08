import { GROUP_ATTENTION, OpInboxCheck, type InboxMember, type RemoteResponse } from "./rpc"
import type { RemoteLink } from "./link"
import { inGroup, type InboxWindow } from "./inbox-window"

const maxIDs = 128

type MemberCheck = {
  checked: Set<string>
  members: Map<string, InboxMember>
}

/** A failed check or a catalog change during readback leaves the tail unverified.
 * A later poll can retry using its latest first page. */
export async function checkInboxMembers(
  link: RemoteLink, first: RemoteResponse, prior: InboxWindow, current: () => boolean,
): Promise<MemberCheck | undefined> {
  if (!first.inbox_revision || first.inbox_revision === prior.inboxRevision) return undefined
  const ids = prior.tail.map(({ id }) => id)
  const checked = new Set(ids)
  const members = new Map<string, InboxMember>()
  try {
    for (let i = 0; i < ids.length; i += maxIDs) {
      const batch = ids.slice(i, i + maxIDs)
      const result = await link.rpc({ op: OpInboxCheck, inbox_tail_ids: batch }, { dropOnTimeout: false })
      if (!current() || !result.ok || result.inbox_revision !== first.inbox_revision || !Array.isArray(result.inbox_members)) return undefined
      for (const row of result.inbox_members) {
        if (!batch.includes(row.id) || members.has(row.id)) return undefined
        members.set(row.id, row)
      }
    }
  } catch {
    return undefined
  }
  return { checked, members }
}

/** Keep rows another More already appended. If they missed this check, keep
 * the revision pending so the next poll verifies them against its catalog. */
export function reconcileInboxMembers(window: InboxWindow, page: RemoteResponse, check?: MemberCheck): InboxWindow {
  if (!page.inbox_revision || !check) return window
  const tail = window.tail.flatMap((row) => {
    if (!check.checked.has(row.id)) return [row]
    const member = check.members.get(row.id)
    if (!member) return []
    return [member.project_id === row.project_id ? row : { ...row, project_id: member.project_id }]
  })
  const untouched = tail.some((row) => !check.checked.has(row.id))
  const inboxRevision = untouched ? "" : page.inbox_revision
  const boundary = (rows: typeof tail) => {
    let deepest: InboxMember | undefined
    for (const row of rows) {
      const member = check.members.get(row.id)
      if (member?.cursor && (!deepest || member.position > deepest.position)) deepest = member
    }
    return deepest
  }
  if (!window.grouped) {
    if (untouched) return { ...window, inboxRevision, tail }
    const last = boundary(tail)
    const more = last ? Boolean(last.global_more) : Boolean(page.more)
    const cursor = more ? last?.cursor ?? page.next ?? "" : ""
    return { ...window, inboxRevision, tail, more, cursor }
  }
  const heads = new Map(page.groups?.map((group) => [group.id, group]))
  const groups = window.groups.map((group) => {
    if (group.id === GROUP_ATTENTION) return group
    const rows = tail.filter((row) => inGroup(row, group.id))
    if (rows.some((row) => !check.checked.has(row.id))) return group
    const last = boundary(rows)
    const head = heads.get(group.id)
    const more = last ? Boolean(last.group_more) : Boolean(head?.more)
    const cursor = more ? last?.cursor ?? head?.next ?? "" : ""
    return { id: group.id, more, cursor }
  })
  return { ...window, inboxRevision, tail, groups }
}
