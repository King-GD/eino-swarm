import { applyGoalDetail } from "./goal"
import { parseIterationConfirmation } from "./iteration-limit"
import {
  OpEvent,
  OpReady,
  type FollowupSnapshot,
  type RemoteEvent,
  type FollowupView,
  type HistoryWork,
  type RemoteResponse,
  type RunningView,
  type ThreadDetail,
  type WatchStatus,
} from "./rpc"
import { applyWakeDetail, laterScheduleDue } from "./schedule"
import { applyEvent, pendingAsk, type CompactBlock } from "./transcript"
import { retainTurnsAfterRewind } from "../../../frontend/src/lib/rewind-turns"
import { parseGoalVerificationProgress } from "../../../frontend/src/lib/goal-verification-progress"

/** One open thread on the phone. threadId is set before watch returns,
 *  because catch-up events can beat React's setState. Events that arrive
 *  before ready are queued, not painted — otherwise the transcript plays
 *  from the first user message and then yanks to the tail. */
export type PhoneView = {
  threadId: string | null
  lastSeq: number
  /** Watch's last authoritative observation of the manager's execution. */
  managerSeq: number
  oldestSeq: number
  hasMore: boolean
  caughtUp: boolean
  retryableTurnId?: string
  queued: { event: RemoteEvent; status?: WatchStatus }[]
  events: RemoteEvent[]
  /** Spawned identities for workers still running outside the loaded page.
   *  They are not part of the history cursor. */
  roster: RemoteEvent[]
  blocks: CompactBlock[]
  historyWork: HistoryWork[]
  detail: ThreadDetail | null
  followups: FollowupView[]
  followupSnapshot?: FollowupSnapshot
}

export function emptyView(): PhoneView {
  return {
    threadId: null,
    lastSeq: 0,
    managerSeq: 0,
    oldestSeq: 0,
    hasMore: false,
    caughtUp: false,
    queued: [],
    events: [],
    roster: [],
    blocks: [],
    historyWork: [],
    detail: null,
    followups: [],
  }
}

/** Queue snapshots travel through both RPC and Watch, independently of the
 * chat sequence. A fresh Watch ready can establish a replacement engine. */
export function withFollowupSnapshot(
  view: PhoneView,
  update: Pick<RemoteResponse, "followups" | "followup_snapshot"> | undefined,
  ready = false,
): PhoneView {
  if (!update?.followups) return view
  const incoming = update.followup_snapshot
  const current = view.followupSnapshot
  if (!incoming && current && !ready) return view
  if (incoming && current && current.epoch !== incoming.epoch && !ready) return view
  if (incoming && current?.epoch === incoming.epoch && current.seq >= incoming.seq) return view
  return { ...view, followups: update.followups, followupSnapshot: incoming }
}

export function openView(detail: ThreadDetail): PhoneView {
  return { ...emptyView(), threadId: detail.id, detail }
}

export function applyOpenDetail(view: PhoneView, detail: ThreadDetail): PhoneView {
  if (view.threadId === detail.id && view.detail) {
    return { ...view, detail }
  }
  return openView(detail)
}

/** A legacy header arrives after ready. Fill metadata without replaying the
 * snapshot or replacing actual live changes, including fields changed twice. */
export function applyPendingOpenDetail(view: PhoneView, detail: ThreadDetail, before: PhoneView): PhoneView {
  let merged = { ...detail }
  const known = new Set(before.events.map((event) => `${event.thread_id}:${event.seq}`))
  for (const event of view.events) {
    // Identity excludes already-present rows; the snapshot boundary separately
    // excludes historical pages, which cannot change the current header.
    if (known.has(`${event.thread_id}:${event.seq}`) || event.seq < before.lastSeq) continue
    merged = patchDetail(merged, event, view.blocks, isManagerControl(event))
  }
  if (before.detail && view.detail) {
    for (const key of Object.keys({ ...before.detail, ...view.detail }) as (keyof ThreadDetail)[]) {
      if (view.detail[key] !== before.detail[key]) Object.assign(merged, { [key]: view.detail[key] })
    }
  }
  return applyOpenDetail(view, removeRewoundTurns(merged, view.events, before.events)!)
}

export function markRunning(view: PhoneView, turn?: Pick<RunningView, "turn_id" | "graph_replay_mode">): PhoneView {
  if (!view.detail || view.detail.running) return view
  return {
    ...view,
    detail: {
      ...view.detail,
      running: { thread_id: view.detail.id, title: view.detail.title, ...turn },
    },
  }
}

export function applyPush(view: PhoneView, resp: RemoteResponse): PhoneView {
  if (!view.threadId) return view
  if (resp.thread_id && resp.thread_id !== view.threadId) return view
  if (resp.op === OpReady) return applyReady(view, resp)
  if (resp.op === OpEvent && resp.event) {
    if (!view.caughtUp) {
      return { ...view, queued: view.queued.concat({ event: resp.event, status: resp.status }) }
    }
    return applyLiveEvent(view, resp.event, resp.status)
  }
  return view
}

export function prependOlder(
  view: PhoneView,
  events: RemoteEvent[],
  more: boolean,
  cursor = 0,
  work: HistoryWork[] = [],
): PhoneView {
  const incoming = events
    .filter((ev) => {
      if (ev.seq <= 0) return false
      if (view.threadId && ev.thread_id && ev.thread_id !== view.threadId) return false
      return view.oldestSeq === 0 || ev.seq < view.oldestSeq
    })
    .sort((a, b) => a.seq - b.seq)
  const next = cursor > 0 && (!view.oldestSeq || cursor < view.oldestSeq) ? cursor : 0
  if (incoming.length === 0 && work.length === 0)
    return { ...view, oldestSeq: next || view.oldestSeq, hasMore: more && next > 0 }
  const merged = mergeEvents(view.events, incoming)
  const roster = pageRoster(view.roster, merged)
  const markers = incoming.filter((ev) => ev.kind === "rewound")
  const live = view.blocks.filter((block) => !markers.some((marker) => rewindRemoves(marker, block.sourceSeq ?? 0, block.turnId)))
  const blocks = restoreStreaming(foldPage(merged, roster), live)
  return {
    ...view,
    events: merged,
    roster,
    oldestSeq: next || merged[0]?.seq || view.oldestSeq,
    hasMore: more,
    historyWork: mergeHistoryWork(view.historyWork, work, merged),
    blocks,
    detail: askDetail(removeRewoundTurns(view.detail, markers, view.events), blocks),
  }
}

function applyReady(view: PhoneView, resp: RemoteResponse): PhoneView {
  const fromReady = resp.events ?? []
  const stored = mergeEvents(view.events, fromReady)
  // A ready that carries roster replaces it, including an explicit empty list.
  // An older host omits the field; keep the sidecar already on screen.
  const roster = pageRoster(Array.isArray(resp.roster) ? resp.roster : view.roster, stored)
  const blocks = foldPage(stored, roster)
  let detail = removeRewoundTurns(view.detail, fromReady, view.events)
  let lastSeq = Math.max(view.lastSeq, resp.seq ?? 0)
  let managerSeq = Math.max(view.managerSeq, resp.status ? resp.seq ?? 0 : 0)
  for (const ev of stored) {
    const controls = isManagerControl(ev)
    if (controls && ev.seq > managerSeq) managerSeq = ev.seq
    if (detail) detail = patchDetail(detail, ev, blocks, controls)
    if (ev.seq > lastSeq) lastSeq = ev.seq
  }
  if (resp.status && detail) {
    detail = askDetail(applyGoalVerificationStatus(applyWatchStatus(detail, resp.status, true), resp.status), blocks)
  }
  const oldest = oldestOf(stored, lastSeq, Boolean(resp.more), view.oldestSeq)
  return releaseWatchQueue({
    ...withFollowupSnapshot(view, resp.status, true),
    lastSeq,
    managerSeq,
    retryableTurnId: resp.status?.retryable_turn_id,
    oldestSeq: resp.history_before ? Math.min(resp.history_before, oldest || Infinity) : oldest,
    hasMore: resp.history_before ? Boolean(resp.more) :
      Boolean(resp.more) ||
      (fromReady.length === 0 && view.hasMore) ||
      (stored[0]?.seq ?? 0) > 1,
    events: stored,
    roster,
    blocks,
    historyWork: mergeHistoryWork(view.historyWork, resp.history_work ?? [], stored),
    detail,
  }, resp.seq)
}

/** Ready is the baseline. Pushes received while it was in flight retain both
 * their status and their arrival order, including deltas across a rewind. */
export function releaseWatchQueue(view: PhoneView, coveredThrough = 0): PhoneView {
  let next: PhoneView = { ...view, queued: [], caughtUp: true }
  for (const { event, status } of view.queued) {
    const covered = event.seq > 0 && event.seq <= coveredThrough
    if (covered && status?.followup_snapshot) next = withFollowupSnapshot(next, status)
    next = applyLiveEvent(next, event, covered ? undefined : status, covered)
  }
  return next
}

function mergeHistoryWork(loaded: HistoryWork[], added: HistoryWork[], events: RemoteEvent[]): HistoryWork[] {
  if (!added.length && !loaded.length) return loaded
  const ranges = new Map([...loaded, ...added].map((range) => [range.from, range]))
  for (const event of events) {
    const cut = rewindCut(event)
    if (!cut) continue
    for (const [from, range] of ranges) {
      if (rewindRemoves(event, from)) ranges.delete(from)
      else if (from < cut && range.through >= cut) ranges.set(from, { ...range, through: cut - 1 })
    }
  }
  return [...ranges.values()].sort((left, right) => left.from - right.from)
}

function oldestOf(
  stored: RemoteEvent[],
  lastSeq: number,
  more: boolean,
  fallback: number,
): number {
  let n = fallback
  if (stored[0]?.seq) n = stored[0].seq
  else if (more && lastSeq > 0) n = lastSeq + 1
  // A log cursor that already walked older than this snapshot must not
  // jump forward because a later ready reused lastSeq+1 as the window.
  if (fallback > 0 && (n <= 0 || fallback < n)) return fallback
  return n
}

function applyLiveEvent(view: PhoneView, ev: RemoteEvent, status?: WatchStatus, covered = false): PhoneView {
  const cut = rewindCut(ev)
  // A repeatedly received event does not repaint or change its owning turn.
  // A fresh, separately versioned queue sample may accompany that same row.
  const queue = status?.followup_snapshot ? withFollowupSnapshot(view, status) : undefined
  // Stored rows are sorted and positive. A contiguous push beyond their tail
  // cannot duplicate a stored row or be removed by an earlier rewind marker.
  const append = !covered && !cut && ev.seq > 0 && ev.seq === view.lastSeq + 1 &&
    ev.seq > (view.events.at(-1)?.seq ?? 0)
  // The sidecar already represents this row. Putting it in the page would
  // pull the Earlier cursor back to that older seq.
  if (ev.seq > 0 && (view.roster.some((row) => row.seq === ev.seq) ||
      !append && view.events.some((row) => row.seq === ev.seq || rewindRemoves(row, ev.seq, ev.turn_id)))) return queue ?? view
  const historical = covered || ev.seq > 0 && ev.seq < view.lastSeq
  const managerEvent = isManagerControl(ev)
  const activeTurn = view.detail?.running?.turn_id
  // A worker can finish at a higher sequence while the manager terminal is
  // still in flight. Only newer manager evidence can supersede that terminal.
  const currentManager = managerEvent && !covered && (ev.seq <= 0 || ev.seq > view.managerSeq) &&
    (!isTurnTerminal(ev) || !ev.turn_id || !activeTurn || activeTurn === ev.turn_id)
  if (cut > 0) {
    const next = applyRewind(queue ?? view, ev, cut)
    return next.detail && status && !historical
      ? { ...next, detail: applyGoalVerificationStatus(next.detail, status) }
      : next
  }
  const events = append ? view.events.concat(ev) : rememberEvent(view.events, ev)
  const roster = append ? view.roster : pageRoster(view.roster, events)
  const blocks = historical
    ? restoreStreaming(foldPage(events, roster), view.blocks)
    : applyEvent(view.blocks, ev)
  let detail = view.detail
  if (detail) {
    if (!historical || currentManager) detail = patchDetail(detail, ev, blocks, currentManager)
    if (status && (currentManager || !historical && !managerEvent)) detail = applyWatchStatus(detail, status, false)
    if (status && !historical) detail = applyGoalVerificationStatus(detail, status)
    detail = askDetail(detail, blocks)
  }
  let retryableTurnId = view.retryableTurnId
  if (currentManager) {
    if (ev.kind === "error") retryableTurnId = status?.retryable_turn_id
    if (ev.kind === "turn" || ev.kind === "done" || ev.kind === "failure_continued") retryableTurnId = undefined
  }
  return {
    ...(queue ?? withFollowupSnapshot(view, status)),
    retryableTurnId,
    lastSeq: ev.seq > view.lastSeq ? ev.seq : view.lastSeq,
    managerSeq: currentManager ? Math.max(view.managerSeq, ev.seq) : view.managerSeq,
    oldestSeq:
      ev.seq > 0 && (view.oldestSeq === 0 || ev.seq < view.oldestSeq)
        ? ev.seq
        : view.oldestSeq,
    events,
    roster,
    blocks,
    detail,
  }
}

function isTurnTerminal(event: RemoteEvent): boolean {
  return event.kind === "done" || event.kind === "error"
}

const managerControlKinds = new Set([
  "turn", "user_message", "resumed", "restart_resumed", "failure_continued", "done", "error",
  "max_iterations", "max_iterations_continued", "workers_collection_resumed", "workers_collection_declined",
  "ocr_page",
  "image_generation", "schedule", "schedule_fired", "schedule_skipped", "schedule_cancelled", "goal",
  "goal_progress", "goal_complete", "goal_blocked", "goal_capped", "goal_idle", "goal_resumed", "goal_continued", "goal_edited",
])

function isManagerControl(event: RemoteEvent): boolean {
  return (!event.agent_id || event.agent_id === "manager") && managerControlKinds.has(event.kind)
}

/** An earlier message was resent, so the host removed every row
 *  from the cut on, along with the turn that was streaming. Rows below a cut
 *  at or before the oldest loaded one are still stored and stay pageable. */
function applyRewind(view: PhoneView, ev: RemoteEvent, cut: number): PhoneView {
  const events = ev.seq > 0 ? rememberEvent(view.events, ev) : view.events.filter((row) => !rewindRemoves(ev, row.seq, row.turn_id))
  const roster = pageRoster(view.roster, events).filter((row) => !rewindRemoves(ev, row.seq, row.turn_id))
  const blocks = foldPage(events, roster)
  const unloaded = view.oldestSeq === 0 || view.oldestSeq >= cut
  const detail = removeRewoundTurns(view.detail, [ev], view.events)
  return {
    ...view,
    lastSeq: Math.max(view.lastSeq, ev.seq),
    managerSeq: Math.max(view.managerSeq, ev.seq),
    oldestSeq: unloaded ? cut : view.oldestSeq,
    hasMore: unloaded ? view.hasMore || cut > 1 : view.hasMore,
    events,
    roster,
    blocks,
    retryableTurnId: undefined,
    historyWork: mergeHistoryWork(view.historyWork, [], [ev]),
    detail: askDetail(detail, blocks),
  }
}

function rewindCut(ev: RemoteEvent): number {
  if (ev.kind !== "rewound") return 0
  const cut = Number.parseInt(ev.text ?? "", 10)
  return Number.isFinite(cut) && cut > 0 ? cut : 0
}

function rewindRemoves(marker: RemoteEvent, seq: number, turnId?: string): boolean {
  const cut = rewindCut(marker)
  return cut > 0 && (marker.seq <= 0 || seq < marker.seq) &&
    (seq >= cut || Boolean(turnId && marker.rewind_turns?.includes(turnId)))
}

function removeRewoundTurns(detail: ThreadDetail | null, markers: RemoteEvent[], previous: RemoteEvent[]): ThreadDetail | null {
  if (!detail) return detail
  const removed = new Set<string>()
  const remaining = detail.turns && retainTurnsAfterRewind(detail.turns, markers)
  if (detail.turns && remaining && remaining !== detail.turns) {
    const survivors = new Set(remaining.map((turn) => turn.id))
    for (const turn of detail.turns) if (!survivors.has(turn.id)) removed.add(turn.id)
  }
  for (const marker of markers) {
    if (!rewindCut(marker)) continue
    if (marker.rewind_from_turn) removed.add(marker.rewind_from_turn)
    for (const id of marker.rewind_turns ?? []) removed.add(id)
    // A late worker receipt is not proof that its original turn was removed.
    for (const row of previous) {
      if (row.kind === "user_message" && row.turn_id && rewindRemoves(marker, row.seq, row.turn_id)) removed.add(row.turn_id)
    }
  }
  if (!removed.size) return detail
  return {
    ...detail,
    turns: detail.turns?.filter((turn) => !removed.has(turn.id)),
    running: detail.running?.turn_id && removed.has(detail.running.turn_id) ? undefined : detail.running,
  }
}

/** A stored rewind marker removes the rows from its cut up to itself. */
function withoutRewound(rows: RemoteEvent[]): RemoteEvent[] {
  let kept = rows
  for (const marker of rows) {
    if (rewindCut(marker)) kept = kept.filter((row) => !rewindRemoves(marker, row.seq, row.turn_id))
  }
  return kept
}

function rememberEvent(events: RemoteEvent[], ev: RemoteEvent): RemoteEvent[] {
  if (ev.seq <= 0) return events
  if (events.some((row) => row.seq === ev.seq)) return events
  return mergeEvents(events, [ev])
}

function pageRoster(roster: RemoteEvent[] | undefined, events: RemoteEvent[]): RemoteEvent[] {
  const seen = new Set(events.map((ev) => ev.seq))
  const extra = (roster ?? []).filter((ev) => ev.seq > 0 && !seen.has(ev.seq))
  return withoutRewound(extra.concat(events.filter((ev) => ev.kind === "rewound"))).filter((ev) => ev.kind !== "rewound")
}

function foldPage(events: RemoteEvent[], roster: RemoteEvent[] | undefined): CompactBlock[] {
  return foldEvents(mergeEvents(pageRoster(roster, events), events))
}

function mergeEvents(base: RemoteEvent[], extra: RemoteEvent[]): RemoteEvent[] {
  const bySeq = new Map<number, RemoteEvent>()
  for (const ev of base) {
    if (ev.seq > 0) bySeq.set(ev.seq, ev)
  }
  for (const ev of extra) {
    if (ev.seq > 0) bySeq.set(ev.seq, ev)
  }
  return withoutRewound([...bySeq.values()].sort((a, b) => a.seq - b.seq))
}

function foldEvents(events: RemoteEvent[]): CompactBlock[] {
  let blocks: CompactBlock[] = []
  for (const ev of events) blocks = applyEvent(blocks, ev)
  return blocks
}

function restoreStreaming(blocks: CompactBlock[], prev: CompactBlock[]): CompactBlock[] {
  let next = blocks.slice()
  for (const live of prev.filter((b) => b.streaming || b.messageId && b.sourceSeq === 0)) {
    if (live.messageId && (live.kind === "reasoning" || live.kind === "answer")) {
      next = applyEvent(next, {
        thread_id: "", agent_id: live.agentId, message_id: live.messageId, seq: 0,
        kind: live.kind === "reasoning" ? live.streaming ? "reasoning_delta" : "reasoning" : live.streaming ? "delta" : "agent_message",
        text: live.text, reasoning_segment: live.reasoningSegment, created_at: "",
      })
      continue
    }
    if (next.some((b) => b.generation && b.id === `${live.id}:generation`)) continue
    const i = next.findIndex((b) => b.id === live.id)
    if (i >= 0) next[i] = live
    else next.push(live)
  }
  return next
}

function applyWatchStatus(detail: ThreadDetail, st: WatchStatus, snapshot: boolean): ThreadDetail {
  const next: ThreadDetail = {
    ...detail,
    running: st.running
      ? {
          thread_id: detail.id,
          title: detail.title,
          turn_id: st.turn_id,
          graph_replay_mode: st.graph_replay_mode,
          ask_user: st.awaiting_answer || Boolean(detail.running?.ask_user),
          awaiting_continue: st.awaiting_continue,
          continue_pause_id: st.awaiting_continue ? st.continue_pause_id : undefined,
          waiting: st.waiting,
        }
      : undefined,
  }
  if (snapshot || st.waiting) {
    next.waiting = Boolean(st.waiting)
    if (st.waiting) {
      const existing = detail.wake?.id === st.wake?.id ? detail.wake : undefined
      next.wake = st.wake
        ? {
            id: st.wake.id,
            title: st.wake.title ?? existing?.title,
            prompt: st.wake.prompt ?? existing?.prompt,
            last_run_at: st.wake.last_run_at ?? existing?.last_run_at,
            next_run_at: laterScheduleDue(existing?.next_run_at, st.wake.next_run_at),
          }
        : detail.wake
    } else if (snapshot) {
      next.wake = undefined
    }
  }
  return next
}

function applyGoalVerificationStatus(detail: ThreadDetail, status: WatchStatus): ThreadDetail {
  const progress = parseGoalVerificationProgress(status.goal_verification)
  return progress === undefined ? detail : { ...detail, goal_verification: progress }
}

function patchDetail(
  detail: ThreadDetail,
  ev: RemoteEvent,
  blocks: CompactBlock[],
  controls: boolean,
): ThreadDetail {
  let next = applyGoalDetail(applyWakeDetail(detail, ev), ev)
  if (ev.kind === "title" && ev.text) {
    next = { ...next, title: ev.text }
  }
  if (ev.kind === "plan") {
    next = { ...next, plan_on: true }
  }
  if (ev.kind === "plan_cancelled" || ev.kind === "plan_implemented") {
    next = { ...next, plan_on: false }
  }
  if (controls && (ev.kind === "turn" || ev.kind === "failure_continued")) {
    next = {
      ...next,
      running: {
        thread_id: next.id,
        title: next.title,
        turn_id: ev.turn_id,
        ask_user: false,
      },
    }
  }
  if (controls && isTurnTerminal(ev)) {
    next = { ...next, running: undefined }
  }
  if (controls && next.running && (!ev.turn_id || !next.running.turn_id || ev.turn_id === next.running.turn_id)) {
    if (ev.kind === "max_iterations") {
      const confirmation = parseIterationConfirmation(ev.text)
      let awaiting = Boolean(confirmation)
      let pauseId = confirmation?.pauseId
      try {
        const pause = JSON.parse(ev.text) as { reason?: unknown; automatic_resume?: unknown; wait_id?: unknown } | null
        if (pause?.reason === "workers_uncollected") {
          awaiting = pause.automatic_resume !== true
          pauseId = typeof pause.wait_id === "string" && pause.wait_id ? pause.wait_id : undefined
        }
      } catch { /* Only a recognized pause can change current controls. */ }
      if (awaiting) next = { ...next, running: { ...next.running, awaiting_continue: true, continue_pause_id: pauseId } }
    } else if (["max_iterations_continued", "workers_collection_resumed", "workers_collection_declined"].includes(ev.kind)) {
      next = { ...next, running: { ...next.running, awaiting_continue: false, continue_pause_id: undefined } }
    }
  }
  return askDetail(next, blocks)!
}

function askDetail(detail: ThreadDetail | null, blocks: CompactBlock[]): ThreadDetail | null {
  if (!detail?.running) return detail
  const questions = blocks.filter((b) => !b.agentId && b.kind === "question" && (!detail.running?.turn_id || b.turnId === detail.running.turn_id))
  if (!questions.length) return detail
  return { ...detail, running: { ...detail.running, ask_user: Boolean(pendingAsk(questions)) } }
}
