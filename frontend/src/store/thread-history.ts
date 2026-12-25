import { api } from "@/lib/api"
import {
  extraRosterEvents,
  historyNewestSeq as newestOf,
  historyOldestSeq as oldestOf,
  LOG_LIMIT_MAX,
  LOG_ROW_PX,
  logPageSize,
  mergeLogEvents,
  uniqueStoredEvents,
  type HistoryWork,
  type ThreadLog,
} from "@/lib/thread-log"
import {
  emptyTranscript,
  MANAGER_ID,
  PENDING_EDIT_ID,
  placePendingEdit,
  reduceEvent,
  rewindTranscript,
  type TranscriptState,
} from "@/lib/transcript"
import { managerHasVisibleBlocks } from "@/lib/welcome"
import { append, replaceStreaming, touchAgent } from "@/lib/transcript-blocks"
import { completeAskAnswers } from "@/lib/transcript-ask"
import type { SwarmEvent, Turn } from "@/lib/types"
import { retainTurnsAfterRewind } from "@/lib/rewind-turns"

/** Stored events for the open conversation, oldest first. Live deltas stay
 *  on the transcript; a prepend rebuilds from this list. Roster rows that
 *  fell out of the viewport sit beside it so paging `before` still walks
 *  the tool log, not a spawned seq from an hour ago. Worker logs fetched
 *  on click sit beside it the same way. */
let threadId = ""
let events: SwarmEvent[] = []
let roster: SwarmEvent[] = []
let agentLogs: SwarmEvent[] = []
let deferredWork: HistoryWork[] = []
let scannedBefore = 0
let tailSeq = 0
let messageHistory = false
let storedSeqs = new Set<number>()
// A response begun before a rewind may contain deleted rows newer than the
// client's cursor. Their seq cannot identify that stale snapshot.
let historyGeneration = 0
const loadedAgents = new Set<string>()
const rewoundTurns = new Set<string>()

type AskSubmission = {
  turnId: string
  callId: string
  waitSeq: number
  answers: Record<string, string>
  accepted?: true
}
const askSubmissions = new Map<string, AskSubmission[]>()

export function trackAskSubmission(id: string, submission: AskSubmission) {
  const previous = askSubmissions.get(id) ?? []
  askSubmissions.set(id, [...previous.filter((r) => r.turnId !== submission.turnId || r.callId !== submission.callId), submission])
}

export function finishAskSubmission(id: string, submission: AskSubmission, accepted: boolean): boolean {
  const previous = askSubmissions.get(id)
  if (!previous?.includes(submission)) return false
  if (accepted) submission.accepted = true
  else keepAskSubmissions(id, previous.filter((r) => r !== submission))
  return true
}

export function clearAskSubmissions(id?: string) {
  if (id) askSubmissions.delete(id)
  else askSubmissions.clear()
}

function keepAskSubmissions(id: string, remaining?: AskSubmission[]) {
  if (remaining?.length) askSubmissions.set(id, remaining)
  else askSubmissions.delete(id)
}

/** A local HTTP receipt covers the gap before its stored tool result.
 * A newer wait for the same call expires that receipt and any in-flight response. */
export function applyAcceptedAsks(id: string, state: TranscriptState): TranscriptState {
  const receipts = askSubmissions.get(id)
  const manager = state.agents[MANAGER_ID]
  if (!receipts || !manager) return state
  const retired = new Set<AskSubmission>()
  let changed = false
  const blocks = manager.blocks.map((row) => {
    const question = row.question
    if (!question) return row
    const receipt = receipts.find((r) => r.turnId === row.turnId && r.callId === question.callId)
    if (!receipt) return row
    const complete = completeAskAnswers(question.questions, question.answers)
    if ((question.waitSeq ?? 0) > receipt.waitSeq || (complete && question.result)) {
      retired.add(receipt)
      return row
    }
    if (question.waitSeq !== receipt.waitSeq || complete || !receipt.accepted ||
      !completeAskAnswers(question.questions, receipt.answers)) return row
    changed = true
    return { ...row, question: { ...question, pending: false, answers: receipt.answers, result: undefined } }
  })
  if (retired.size) keepAskSubmissions(id, receipts.filter((r) => !retired.has(r)))
  return changed ? { ...state, agents: { ...state.agents, [MANAGER_ID]: { ...manager, blocks } } } : state
}

/** One in-flight older page. A jump must join this instead of seeing
 *  `historyLoading` and treating the busy sentinel as the end of the log. */
let olderLoad: { generation: number; promise: Promise<void> } | undefined

/** Stored seqs inside a resent cut. A late replay must not put them back. */
let cutFrom = 0
let cutThrough = 0
/** A rewind at or below the page's oldest row leaves nothing loaded under
 *  it, yet the rows before the cut are still stored. Paging continues from
 *  the cut instead of reading an empty page as the start of the log. */
let unloadedBelow = 0

export function resetThreadHistory() {
  historyGeneration++
  threadId = ""
  events = []
  roster = []
  agentLogs = []
  deferredWork = []
  scannedBefore = 0
  tailSeq = 0
  messageHistory = false
  storedSeqs.clear()
  loadedAgents.clear()
  rewoundTurns.clear()
  cutFrom = 0
  cutThrough = 0
  unloadedBelow = 0
}

export function historyNewestSeq(): number {
  return Math.max(tailSeq, newestOf(events))
}

export function historyOldestSeq(): number {
  const oldest = scannedBefore || oldestOf(events)
  return unloadedBelow > 0 && (oldest === 0 || oldest > unloadedBelow) ? unloadedBelow : oldest
}

export function reconcileTurnRail(turns: Turn[]): Turn[] {
  return retainTurnsAfterRewind(turns, events)
}

export function agentLogIsLoaded(agentId: string): boolean {
  return loadedAgents.has(agentId)
}

/** Deferred work is a view of stored rows, with no event identity or live side effects. */
function appendHistoryWork(state: TranscriptState, work: HistoryWork): TranscriptState {
  if (state.quietTurns?.includes(work.turn_id)) return state
  const next = { ...state, agents: { ...state.agents } }
  append(touchAgent(next, MANAGER_ID), {
    id: `history-work:${work.from}:${work.through}`,
    kind: "history_work",
    agentId: MANAGER_ID,
    text: "",
    turnId: work.turn_id,
    seq: work.from,
    at: work.created_at,
    historyWork: work,
  })
  return next
}

function foldedTranscript(current?: TranscriptState): TranscriptState {
  // The page is contiguous from its oldest row to the live edge. A worker-log
  // row inside that span belongs to the timeline even though its SSE copy
  // will now be refused as already stored; only older rows are roster-only.
  const oldest = historyOldestSeq()
  // The open roster omits spawned and finished bodies. The worker log is the
  // stored copy of those same seqs, so it has to win; first-wins would keep
  // the blank sidecar and hide the prompt after the worker is opened.
  const merged = mergeLogEvents(uniqueStoredEvents([...agentLogs, ...roster]), events)
  storedSeqs = new Set(merged.map((ev) => ev.seq))
  let state = emptyTranscript()
  let workIndex = 0
  for (const ev of merged) {
    while (workIndex < deferredWork.length && deferredWork[workIndex]!.from < ev.seq) {
      state = appendHistoryWork(state, deferredWork[workIndex++]!)
    }
    state = reduceEvent(state, ev, oldest > 0 && ev.seq >= oldest ? "full" : "roster")
  }
  while (workIndex < deferredWork.length) {
    state = appendHistoryWork(state, deferredWork[workIndex++]!)
  }
  state.lastSeq = Math.max(state.lastSeq, tailSeq)
  if (current && !current.rewindCut?.live) preserveLiveOutput(state, current)
  if (!current?.rewindCut) return applyAcceptedAsks(threadId, state)
  const cut = current.rewindCut
  let restored = cut.live ? rewindTranscript(state, cut.from) : state
  const pending = current.agents[MANAGER_ID]?.blocks.find((b) => b.id === PENDING_EDIT_ID)
  if (pending) restored = placePendingEdit(restored, pending.text, pending.images)
  return applyAcceptedAsks(threadId, { ...restored, lastSeq: Math.max(state.lastSeq, current.lastSeq), rewindCut: cut })
}

/** HTTP can finish after newer tokens. Reuse explicit output identity while
 *  respecting newer outputs and the durable worker lifecycle. */
function preserveLiveOutput(state: TranscriptState, current: TranscriptState) {
  for (const id of current.agentOrder) {
    const previous = current.agents[id]
    const agent = state.agents[id]
    if (previous.status !== "running" || agent?.status !== "running") continue
    for (const b of previous.blocks) {
      if (!b.streaming || !b.messageId || (b.kind !== "reasoning" && b.kind !== "answer")) continue
      const index = agent.blocks.findIndex((stored) => stored.kind === b.kind && stored.messageId === b.messageId && (b.kind !== "reasoning" || (stored.reasoningSegment ?? 0) === (b.reasoningSegment ?? 0)))
      if (index === -1) {
        // A first token has an identity before it has a checkpoint. Retain it
        // unless HTTP has advanced to a different output beyond the live cursor.
        if (agent.blocks.some((later) => later.seq > current.lastSeq && later.messageId !== b.messageId)) continue
      } else if (agent.blocks.slice(index + 1).some((later) => later.messageId && later.messageId !== b.messageId)) continue
      replaceStreaming(agent, {
        thread_id: threadId, turn_id: b.turnId, agent_id: id, role: b.role,
        kind: b.kind === "reasoning" ? "reasoning_delta" : "delta", seq: 0,
        text: b.text, message_id: b.messageId, reasoning_segment: b.reasoningSegment, created_at: b.at,
      }, b.kind)
    }
  }
}

export function applyTail(
  id: string,
  page: SwarmEvent[],
  extra: SwarmEvent[] = [],
  bounds?: ThreadLog,
): TranscriptState {
  historyGeneration++
  threadId = id
  rewoundTurns.clear()
  events = page.filter((ev) => (ev.seq ?? 0) > 0)
  roster = extraRosterEvents(extra, events)
  agentLogs = []
  deferredWork = bounds?.history_work ?? []
  scannedBefore = bounds?.before ?? 0
  tailSeq = bounds?.seq ?? 0
  messageHistory = bounds?.before !== undefined
  loadedAgents.clear()
  unloadedBelow = 0
  for (const ev of page) if (ev.kind === "rewound") discardRewoundTurns(ev.rewind_turns)
  return foldedTranscript()
}

export function prependOlder(
  id: string, older: SwarmEvent[], current?: TranscriptState, page?: ThreadLog,
): TranscriptState | undefined {
  if (threadId !== id) return undefined
  const have = new Set(events.map((ev) => ev.seq))
  const add = older.filter((ev) => (ev.seq ?? 0) > 0 && !have.has(ev.seq) && outsideRewind(ev))
  events = [...add, ...events]
  if (page?.before) {
    scannedBefore = page.before
    unloadedBelow = 0
  }
  deferredWork = [...(page?.history_work ?? []).filter((range) => !rewoundTurns.has(range.turn_id)), ...deferredWork]
  for (const ev of add) if (ev.kind === "rewound") discardRewoundTurns(ev.rewind_turns)
  roster = extraRosterEvents(roster, events)
  agentLogs = extraRosterEvents(agentLogs, events)
  return foldedTranscript(current)
}

/** Claim a live event before reducing it or running its side effects. An
 *  agent-log response can contain a stored event whose SSE is still in flight.
 *  The highest seq is only a cursor: an older, unloaded event is still new. */
export function rememberStored(id: string, ev: SwarmEvent): boolean {
  // The log endpoint may be unavailable; the SSE fallback still owns history.
  if (!threadId) threadId = id
  if (threadId !== id) return false
  if (!outsideRewind(ev)) return false
  if ((ev.seq ?? 0) <= 0) return true
  if (storedSeqs.has(ev.seq)) return false
  storedSeqs.add(ev.seq)
  events.push(ev)
  roster = extraRosterEvents(roster, [ev])
  agentLogs = extraRosterEvents(agentLogs, [ev])
  return true
}

export function rememberRewind(id: string, cut: number, through = 0, marker = 0, turns?: string[]) {
  if (threadId !== id) return
  historyGeneration++
  const oldest = historyOldestSeq()
  if (oldest === 0 || oldest >= cut) unloadedBelow = unloadedBelow > 0 ? Math.min(unloadedBelow, cut) : cut
  cutFrom = cut
  if (through > cutThrough) cutThrough = through
  // The stored marker stays a known row: once a later cut moves cutFrom past
  // it, a replayed copy would otherwise look new and cut again.
  const keep = (seq: number) => seq < cut || (cutThrough > 0 && seq > cutThrough) || (marker > 0 && seq === marker)
  keepAskSubmissions(id, askSubmissions.get(id)?.filter((r) => keep(r.waitSeq)))
  events = events.filter((ev) => keep(ev.seq))
  deferredWork = deferredWork.filter((range) => range.through < cut)
  if (scannedBefore >= cut) scannedBefore = 0
  if (tailSeq >= cut) tailSeq = marker
  // A sidecar row past the cut is either truncated or newer than the marker.
  // The latter is still ahead of SSE, which delivers it again.
  roster = roster.filter((ev) => ev.seq < cut)
  agentLogs = agentLogs.filter((ev) => ev.seq < cut)
  discardRewoundTurns(turns)
  storedSeqs = new Set([...events, ...roster, ...agentLogs].map((ev) => ev.seq))
}

/** Some durable metadata belongs to the removed turn before its user row.
 * The marker names those turn owners without widening the chronological cut. */
function discardRewoundTurns(turns?: string[]) {
  if (!turns?.length) return
  for (const id of turns) rewoundTurns.add(id)
  const submissions = askSubmissions.get(threadId)
  if (submissions) keepAskSubmissions(threadId, submissions.filter((r) => !rewoundTurns.has(r.turnId)))
  const kept = (ev: SwarmEvent) => !rewoundTurns.has(ev.turn_id)
  events = events.filter(kept)
  roster = roster.filter(kept)
  agentLogs = agentLogs.filter(kept)
  deferredWork = deferredWork.filter((range) => !rewoundTurns.has(range.turn_id))
}

/** A rendered output may combine checkpoints on both sides of the cut. Only
 *  the original events can recover its earlier text rather than drop it whole. */
export function rewindStoredTranscript(id: string, cut: number, current: TranscriptState, marker = 0, turns?: string[]): TranscriptState {
  if (threadId !== id) return rewindTranscript(current, cut)
  // SSE is ordered: the page and every streamed row predate this marker. A
  // worker log may already hold rows stored after the truncation, so its
  // seqs must not stretch the cut over the turn that replaced it.
  rememberRewind(id, cut, historyNewestSeq(), marker, turns)
  return foldedTranscript(rewindTranscript(current, cut, cutThrough))
}

export function applyAgentLog(id: string, extra: SwarmEvent[], current?: TranscriptState): TranscriptState | undefined {
  if (threadId !== id) return undefined
  agentLogs = uniqueStoredEvents([...agentLogs, ...extra.filter(outsideRewind)])
  return foldedTranscript(current)
}

function outsideRewind(ev: SwarmEvent): boolean {
  return !rewoundTurns.has(ev.turn_id) && !(cutThrough > 0 && ev.seq >= cutFrom && ev.seq <= cutThrough)
}

type HistorySlice = {
  activeId?: string
  turns?: Turn[]
  historyLoading: boolean
  historyHasMore: boolean
  transcript: TranscriptState
  loadOlder: (clientHeight?: number) => Promise<void>
}

export async function loadOlderHistory(
  get: () => HistorySlice,
  set: (partial: {
    turns?: Turn[]
    historyLoading?: boolean
    historyHasMore?: boolean
    transcript?: TranscriptState
    error?: string
  }) => void,
  fail: (e: unknown) => string,
  clientHeight?: number,
): Promise<void> {
  const want = get().activeId
  if (!want) return
  const generation = historyGeneration
  if (olderLoad?.generation === generation) return olderLoad.promise
  if (!get().historyHasMore) return
  const before = historyOldestSeq()
  if (before <= 0) {
    set({ historyHasMore: false })
    return
  }
  let release: () => void = () => {}
  const mine = new Promise<void>((resolve) => {
    release = resolve
  })
  olderLoad = { generation, promise: mine }
  set({ historyLoading: true })
  try {
    const page = await api.threadLog(want, {
      before,
      limit: logPageSize(clientHeight ?? 0),
      view: "messages",
    })
    if (get().activeId !== want) return
    if (generation !== historyGeneration) {
      if (!olderLoad || olderLoad.promise === mine) set({ historyLoading: false })
      return
    }
    const transcript = prependOlder(want, page.events ?? [], get().transcript, page)
    if (!transcript) {
      set({ historyLoading: false })
      return
    }
    // Empty body with has_more still true never moved the cursor, so the
    // sentinel stayed hot and the reader could not get past this page.
    const advanced = historyOldestSeq() < before
    const turns = get().turns
    set({
      transcript,
      ...(turns ? { turns: reconcileTurnRail(turns) } : {}),
      historyHasMore: advanced && Boolean(page.has_more),
      historyLoading: false,
    })
  } catch (e) {
    if (get().activeId !== want || (olderLoad && olderLoad.promise !== mine)) return
    set({ historyLoading: false, ...(generation === historyGeneration ? { error: fail(e) } : {}) })
  } finally {
    if (olderLoad?.promise === mine) olderLoad = undefined
    release()
  }
}

export async function loadUntilTurnHistory(
  get: () => HistorySlice,
  turnId: string,
  clientHeight?: number,
): Promise<boolean> {
  const id = get().activeId
  if (!id || !turnId) return false
  const hasTurn = () =>
    (get().transcript.agents[MANAGER_ID]?.blocks ?? []).some(
      (b) => b.turnId === turnId && b.kind === "user",
    )
  if (hasTurn()) return true
  // The rail already knows the turn exists. Crawl max pages, not the
  // 24-row viewport, or a tool-heavy gap looks like a dead click.
  const page = Math.max(clientHeight ?? 0, LOG_LIMIT_MAX * LOG_ROW_PX)
  while (get().activeId === id && !hasTurn()) {
    if (!get().historyHasMore) break
    const before = historyOldestSeq()
    await get().loadOlder(page)
    if (get().activeId !== id) return false
    if (historyOldestSeq() >= before) break
  }
  return hasTurn()
}

/** Keep paging until the manager has a chat row, or the log runs out.
 *  A long-running tail is often only worker tool events; stopping at that
 *  page would leave the pane looking brand new. */
export async function loadUntilVisibleHistory(get: () => HistorySlice): Promise<void> {
  const id = get().activeId
  while (
    get().activeId === id &&
    get().historyHasMore &&
    !managerHasVisibleBlocks(get().transcript)
  ) {
    const before = historyOldestSeq()
    await get().loadOlder()
    if (get().activeId !== id || historyOldestSeq() >= before) break
  }
}

type AgentLogSlice = {
  activeId?: string
  historyHasMore: boolean
  transcript: TranscriptState
}

export async function loadAgentHistory(
  get: () => AgentLogSlice,
  set: (partial: {
    transcript?: TranscriptState
    agentLogLoading?: string
    error?: string
  }) => void,
  fail: (e: unknown) => string,
  agentId: string,
): Promise<void> {
  const id = get().activeId
  if (!id || !agentId || agentId === MANAGER_ID) return
  if (loadedAgents.has(agentId)) return
  const agent = get().transcript.agents[agentId]
  const hasBody = (agent?.blocks ?? []).some((b) => b.kind !== "user")
  // Message pages omit worker work even after the conversation cursor is
  // exhausted. A live delta or roster event cannot complete that worker log.
  if (!messageHistory && !get().historyHasMore && hasBody) {
    loadedAgents.add(agentId)
    return
  }
  set({ agentLogLoading: agentId })
  const generation = historyGeneration
  try {
    const page = await api.agentLog(id, agentId)
    if (get().activeId !== id) return
    if (generation !== historyGeneration) {
      set({ agentLogLoading: undefined })
      return
    }
    loadedAgents.add(agentId)
    const transcript = applyAgentLog(id, page.events ?? [], get().transcript)
    set({
      transcript: transcript ?? get().transcript,
      agentLogLoading: undefined,
    })
  } catch (e) {
    if (get().activeId !== id) return
    set({ agentLogLoading: undefined, ...(generation === historyGeneration ? { error: fail(e) } : {}) })
  }
}
