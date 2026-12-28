import { createContext, useEffect, useRef, useState } from "react"
import type { RemoteLink } from "./link"
import type { SavedLink } from "./store"
import { sameLinkAuthority } from "./link-authority"
import { usePhoneVisibility } from "./phone-visibility"
import { inboxThreads, type InboxWindow } from "./inbox-window"
import { collectLive } from "./resume"
import { GROUP_ATTENTION, OpMore, type ThreadView } from "./rpc"

export const PCUnreadContext = createContext<ReadonlyMap<string, number>>(new Map())

export function idleCompletions(rows: ThreadView[], live: { has(id: string): boolean }) {
  return rows.filter(row => row.unread && !row.running && !row.waiting && !live.has(row.id))
}

export async function readPCUnread(link: RemoteLink, signal: AbortSignal) {
  const options = { signal, dropOnTimeout: false }
  let page = await link.rpc({ op: OpMore, group: GROUP_ATTENTION, count_only: true }, options)
  if (!page.ok || signal.aborted) return
  if (page.attention_count !== undefined) {
    const count = page.attention_count
    return Number.isSafeInteger(count) && count >= 0 ? count : undefined
  }

  // Older hosts ignore count_only and return the first attention page.
  // Never publish a partial count or merge these pages into the open inbox.
  const rows = new Map<string, ThreadView>()
  const seen = new Set<string>()
  const live = new Set<string>()
  for (;;) {
    for (const row of page.running ?? []) live.add(row.thread_id)
    for (const row of page.attention ?? []) rows.set(row.id, row)
    if (!page.attention_more) return idleCompletions([...rows.values()], live).length
    const cursor = page.attention_cursor
    if (!cursor || seen.has(cursor) || !link.alive()) return
    seen.add(cursor)
    page = await link.rpc({ op: OpMore, group: GROUP_ATTENTION, cursor }, options)
    if (!page.ok || signal.aborted) return
  }
}

type Snapshot = { owner: SavedLink; count: number }
type Connected = (host: SavedLink) => RemoteLink | undefined

/** The selected inbox supplies complete snapshots. Only partial windows and
 * other PCs need a side read, with one independent request per transport. */
export function usePCUnread(hosts: SavedLink[], connected: Connected, inboxLink: RemoteLink | null) {
  const [counts, setCounts] = useState(new Map<string, Snapshot>())
  const pending = useRef(new Map<RemoteLink, AbortController>())
  const latest = useRef({ hosts, inboxLink })
  latest.current = { hosts, inboxLink }

  function publish(owner: SavedLink, count: number) {
    const fp = owner.fingerprint
    setCounts(prev => {
      const old = prev.get(fp)
      if (old?.count === count && sameLinkAuthority(old.owner, owner)) return prev
      return new Map(prev).set(fp, { owner, count })
    })
  }

  function poll(owner: SavedLink, link: RemoteLink) {
    if (document.hidden || pending.current.has(link)) return
    const request = new AbortController()
    pending.current.set(link, request)
    void readPCUnread(link, request.signal).then(count => {
      if (!request.signal.aborted && count !== undefined && connected(owner) === link) publish(owner, count)
    }).catch(() => {
      // A side read failure keeps the previous count and leaves the PC alone.
    }).finally(() => {
      if (pending.current.get(link) === request) pending.current.delete(link)
    })
  }

  function observeInbox(link: RemoteLink, inbox: InboxWindow, read = false) {
    const owner = latest.current.hosts.find(host => connected(host) === link)
    if (!owner) return
    const partial = inbox.groups.some(group => group.id === GROUP_ATTENTION && group.more)
    if (read || !partial) {
      pending.current.get(link)?.abort()
      pending.current.delete(link)
    }
    if (partial) return poll(owner, link)
    const live = new Set(collectLive(inbox.running, inboxThreads(inbox)).map(row => row.thread_id))
    publish(owner, idleCompletions(inbox.attention, live).length)
  }

  function refresh() {
    if (document.hidden) return
    for (const host of latest.current.hosts) {
      const link = connected(host)
      if (link && link !== latest.current.inboxLink) poll(host, link)
    }
  }
  usePhoneVisibility(refresh)
  useEffect(() => {
    refresh()
    const timer = window.setInterval(refresh, 2000)
    return () => {
      window.clearInterval(timer)
      for (const request of pending.current.values()) request.abort()
      pending.current.clear()
    }
  }, [connected])
  useEffect(() => {
    setCounts(prev => {
      const kept = [...prev].filter(([, entry]) => hosts.some(host => sameLinkAuthority(host, entry.owner)))
      return kept.length === prev.size ? prev : new Map(kept)
    })
  }, [hosts])

  const badges = new Map<string, number>()
  for (const host of hosts) {
    const saved = counts.get(host.fingerprint)
    if (saved?.count && sameLinkAuthority(saved.owner, host)) badges.set(host.fingerprint, saved.count)
  }
  return { badges, observeInbox }
}
