import type { ProjectView, RunningView, ThreadView, ThreadDetail } from "./rpc"

// Live rows come from the running roster *and* the listing flag. A host
// that only sets thread.running still has to look in-progress on the phone.
// A parked wait is live too: the next turn is that check, not a dead inbox.
export function collectLive(running: RunningView[], threads: ThreadView[]): RunningView[] {
  const out: RunningView[] = []
  const seen = new Set<string>()
  const push = (row: RunningView) => {
    if (!row.thread_id || seen.has(row.thread_id)) return
    seen.add(row.thread_id)
    // Copy so a project backfill cannot mutate the roster the caller holds.
    out.push({ ...row })
  }
  for (const r of running) push(r)
  for (const th of threads) {
    if (!th.running && !th.waiting) continue
    // A host that flags the wait on the thread and leaves the roster empty
    // still owes the row a line and a date; the thread carries both.
    push({
      thread_id: th.id,
      title: th.title,
      project_id: th.project_id,
      schedule_source: th.schedule_source,
      waiting: th.waiting,
      action: th.summary,
      last_active_at: th.last_active_at,
    })
  }
  const byId = new Map(threads.map((th) => [th.id, th]))
  for (const row of out) {
    const thread = byId.get(row.thread_id)
    row.project_id ||= thread?.project_id
    row.schedule_source ??= thread?.schedule_source
  }
  return out
}

// Jump into a live turn after bind, else the thread this phone last
// opened. An idle first bind stays on the inbox so Start is still there;
// Back is not a trap (resumedRef). Last may be older than the slim list —
// open still keys off the id; a missing thread clears it.
export function pickResumeThread(
  lastId: string,
  running: RunningView[],
  threads: ThreadView[],
): string {
  const live = collectLive(running, threads)
  if (lastId && live.some((r) => r.thread_id === lastId)) return lastId
  if (live[0]) return live[0].thread_id
  return lastId
}

// Inbox poll used to setState a new array every 2s even when nothing
// changed, which replaces the row mid-tap and eats the click. Fingerprint
// the tappable bits so a quiet roster does not remount.
export function rosterFingerprint(
  projects: ProjectView[],
  threads: ThreadView[],
  running: RunningView[],
  more: boolean,
  cursor: string,
  attention: ThreadView[] = [],
  inboxRevision = "",
): string {
  const ps = projects.map((p) => `${p.id}\0${p.name}`).join("|")
  const live = running
    .map((r) =>
      [r.thread_id, r.title, r.action ?? "", r.waiting ? "1" : "", r.turn_id ?? "", r.ask_user ? "1" : "", r.project_id ?? "", JSON.stringify(r.schedule_source)].join(
        "\0",
      ),
    )
    .join("|")
  const th = threads
    .map((t) =>
      [
        t.id,
        t.title,
        t.summary ?? "",
        t.waiting ? "1" : "",
        t.running ? "1" : "",
        t.project_id ?? "",
        t.last_active_at,
        t.unread ? "1" : "",
        t.completed_seq ?? 0,
        JSON.stringify(t.schedule_source),
      ].join("\0"),
    )
    .join("|")
  const unread = attention
    .map((t) => [t.id, t.title, t.summary, t.unread, t.completed_seq, t.running ? "1" : "", t.waiting ? "1" : "", JSON.stringify(t.schedule_source)].join("\0"))
    .join("|")
  return [ps, live, th, unread, more ? "1" : "0", cursor, inboxRevision].join("#")
}

export function detailFromListing(
  id: string,
  running: RunningView[],
  threads: ThreadView[],
  searchTitle = "",
): ThreadDetail {
  const live = running.find((r) => r.thread_id === id)
  const th = threads.find((t) => t.id === id)
  const title = (th?.title || live?.title || searchTitle).trim() || id
  const waiting = Boolean(live?.waiting || th?.waiting)
  // A parked wait also carries a line now, so a line alone no longer means
  // a turn is running. Painting one anyway swaps the Waiting header and the
  // schedule banner for Stop until `open` comes back and undoes it.
  const liveTurn = Boolean(live && (live.turn_id || live.ask_user || (live.action && !waiting)))
  return {
    id,
    title,
    unread: th?.unread,
    completed_seq: th?.completed_seq,
    ...(waiting ? { waiting: true } : {}),
    ...(liveTurn
      ? {
          running: {
            thread_id: id,
            title: live?.title || title,
            ...(live?.turn_id ? { turn_id: live.turn_id } : {}),
            ...(live?.action ? { action: live.action } : {}),
            ...(live?.ask_user ? { ask_user: true } : {}),
            ...(live?.waiting ? { waiting: true } : {}),
          },
        }
      : {}),
  }
}
