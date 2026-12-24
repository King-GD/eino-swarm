import type { AgentState, Block, BlockKind, TranscriptState, TurnState } from "./transcript"
import type { SwarmEvent } from "./types"

const MANAGER_ID = "manager"

const SCHEDULE_KINDS = new Set([
  "schedule",
  "schedule_fired",
  "schedule_skipped",
  "schedule_report",
  "schedule_cancelled",
])

/** Chat rows a quiet scheduled check must not leave on screen. Trace still
 *  has the events; this list is the reducer's output, not the log. */
const QUIET_DROP = new Set<BlockKind>(["user", "answer", "tool", "reasoning", "history_work", "notice"])

/** Fold one schedule kind. True means reduceEvent should stop: skipped is a
 *  handled no-op, not an unknown kind that becomes a JSON notice. */
export function applyScheduleEvent(state: TranscriptState, ev: SwarmEvent): boolean {
  if (!SCHEDULE_KINDS.has(ev.kind)) return false
  switch (ev.kind) {
    case "schedule": {
      const row = block(ev, "notice", "A wait is armed.")
      const id = scheduleIdFromArmed(ev.text)
      if (id) row.detail = id
      const agent = touchAgent(state, MANAGER_ID)
      // schedule_wake and report_schedule next_in_s both record this.
      // A reload otherwise paints two live cards for one wait. A cancel
      // since the last chip is a different fact.
      if (id && !needsArmedChip(agent, ev.turn_id, id)) {
        return true
      }
      append(agent, row)
      return true
    }
    case "schedule_fired": {
      state.running = true
      stampFired(state, ev.turn_id)
      upsertTurn(state, ev.turn_id, { status: "running", startedAt: ev.created_at })
      const manager = touchAgent(state, MANAGER_ID)
      manager.status = "running"
      const schedulePrompt = ev.schedule_prompt?.trim() || undefined
      append(manager, {
        ...block(ev, "notice", ev.text?.trim() || "Scheduled check."),
        scheduleFired: true,
        ...(schedulePrompt ? { schedulePrompt } : {}),
      })
      return true
    }
    case "schedule_skipped":
      return true
    case "schedule_cancelled": {
      const row = block(ev, "notice", "A wait was cancelled.")
      const id = ev.text?.trim()
      if (id) row.detail = id
      append(touchAgent(state, MANAGER_ID), row)
      return true
    }
    case "schedule_report": {
      upsertTurn(state, ev.turn_id, { scheduleReport: isQuietReport(ev.text) ? "quiet" : "findings" })
      return true
    }
    default:
      return true
  }
}

/** Reports describe findings. Only a successful terminal decides whether
 *  the conversation hides the check, including any late review notice. */
export function sealQuietTurns(state: TranscriptState, ev: SwarmEvent): TranscriptState {
  if (isQuietDone(state, ev)) markQuiet(state, ev.turn_id)
  for (const id of state.quietTurns ?? []) dropQuietChat(state, id)
  hideScheduledCheckUser(state)
  return state
}

function isQuietDone(state: TranscriptState, ev: SwarmEvent): boolean {
  if (ev.kind !== "done" || !ev.turn_id || (ev.agent_id && ev.agent_id !== MANAGER_ID) ||
    (ev.role && ev.role !== MANAGER_ID)) return false
  if (typeof ev.schedule_quiet === "boolean") return ev.schedule_quiet
  // A legacy history page can contain the report and terminal while
  // the earlier fire event is still outside the loaded window.
  const report = state.turns.find((t) => t.id === ev.turn_id)?.scheduleReport
  if (report) return report === "quiet"
  return !ev.text?.trim() && (state.scheduledFiredTurns ?? []).includes(ev.turn_id)
}

function isQuietReport(text?: string): boolean {
  const raw = text?.trim() ?? ""
  if (!raw) return true
  try {
    const body = JSON.parse(raw) as { findings?: unknown; quiet?: unknown }
    if (body.quiet === true) return true
    const findings = typeof body.findings === "string" ? body.findings.trim() : ""
    return findings === ""
  } catch {
    return true
  }
}

/** False when this turn already shows this wait and has not cancelled it. */
function needsArmedChip(agent: AgentState, turnId: string | undefined, id: string): boolean {
  if (!turnId) return true
  const want = id.trim()
  for (let i = agent.blocks.length - 1; i >= 0; i--) {
    const block = agent.blocks[i]
    if (block.turnId !== turnId || block.detail?.trim() !== want) continue
    if (block.text === "A wait was cancelled.") return true
    if (block.text === "A wait is armed.") return false
  }
  return true
}

function scheduleIdFromArmed(text?: string): string {
  const raw = text?.trim() ?? ""
  if (!raw.startsWith("{")) return ""
  try {
    const body = JSON.parse(raw) as { id?: unknown }
    return typeof body.id === "string" ? body.id : ""
  } catch {
    return ""
  }
}

function stampFired(state: TranscriptState, turnId: string) {
  if (!turnId) return
  const ids = state.scheduledFiredTurns ?? []
  if (!ids.includes(turnId)) state.scheduledFiredTurns = [...ids, turnId]
}

function markQuiet(state: TranscriptState, turnId: string) {
  if (!turnId) return
  const ids = state.quietTurns ?? []
  if (!ids.includes(turnId)) state.quietTurns = [...ids, turnId]
  upsertTurn(state, turnId, { quiet: true })
}

function dropQuietChat(state: TranscriptState, turnId: string) {
  if (!turnId) return
  for (const id of Object.keys(state.agents)) {
    const agent = state.agents[id]
    let changed = false
    const blocks = agent.blocks.flatMap((row) => {
      if (row.turnId !== turnId || row.peerTask || !QUIET_DROP.has(row.kind)) return [row]
      // Keep diagnostic rows available to their respective panels.
      if (row.cloudTool || row.review) {
        if (row.quiet) return [row]
        changed = true
        return [{ ...row, quiet: true }]
      }
      changed = true
      return []
    })
    if (changed) {
      state.agents[id] = { ...agent, blocks }
    }
  }
}

/** The durable scheduled-check wrapper is protocol, not a human bubble. */
function hideScheduledCheckUser(state: TranscriptState) {
  if (!state.scheduledFiredTurns?.length) return
  const scheduled = new Set(state.scheduledFiredTurns)
  for (const id of Object.keys(state.agents)) {
    const agent = state.agents[id]
    const blocks = agent.blocks.filter(
      (b) => !(b.kind === "user" && b.turnId && scheduled.has(b.turnId) &&
        b.text.startsWith("This turn is a scheduled check.")),
    )
    if (blocks.length !== agent.blocks.length) {
      state.agents[id] = { ...agent, blocks }
    }
  }
}

function touchAgent(state: TranscriptState, id: string, role?: string): AgentState {
  const existing = state.agents[id]
  if (existing) {
    const updated = { ...existing, blocks: existing.blocks.slice() }
    if (role && !existing.role) updated.role = role
    state.agents[id] = updated
    return updated
  }
  const created: AgentState = {
    id,
    role: role || (id === MANAGER_ID ? "manager" : id),
    status: "running",
    activity: "",
    blocks: [],
  }
  state.agents[id] = created
  state.agentOrder =
    id === MANAGER_ID ? [id, ...state.agentOrder] : [...state.agentOrder, id]
  return created
}

function upsertTurn(state: TranscriptState, turnId: string, patch: Partial<TurnState>) {
  const i = state.turns.findIndex((t) => t.id === turnId)
  if (i === -1) {
    state.turns = [
      ...state.turns,
      { id: turnId, userText: "", status: "running", agentIds: [], ...patch },
    ]
    return
  }
  const turns = state.turns.slice()
  turns[i] = { ...turns[i], ...patch }
  state.turns = turns
}

function block(ev: SwarmEvent, kind: BlockKind, text: string): Block {
  return {
    id: `${ev.turn_id}:${ev.agent_id || MANAGER_ID}:${kind}:${ev.seq || `d${ev.created_at}`}:${text.length}`,
    kind,
    agentId: ev.agent_id || MANAGER_ID,
    role: ev.role,
    text,
    turnId: ev.turn_id,
    seq: ev.seq,
    at: ev.created_at,
    images: ev.images,
  }
}

function append(agent: AgentState, b: Block) {
  agent.blocks = [...agent.blocks, b]
}
