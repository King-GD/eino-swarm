import type { TranscriptState, TurnState } from "./transcript"

/** Older spawned events stored the role in `text`. The instruction only
 *  exists when `role` is set and `text` is something else — the system prompt
 *  that worker actually received. */
export function recordedInstruction(role?: string, text?: string): string | undefined {
  const prompt = (text ?? "").trim()
  const name = (role ?? "").trim()
  if (!prompt || !name || prompt === name) return undefined
  return prompt
}

export function upsertTurn(
  state: TranscriptState,
  turnId: string,
  patch: Partial<TurnState>,
) {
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

export function addAgentToTurn(state: TranscriptState, turnId: string, agentId: string) {
  const i = state.turns.findIndex((t) => t.id === turnId)
  if (i === -1) {
    state.turns = [
      ...state.turns,
      { id: turnId, userText: "", status: "running", agentIds: [agentId] },
    ]
    return
  }
  if (state.turns[i].agentIds.includes(agentId)) return
  const turns = state.turns.slice()
  turns[i] = { ...turns[i], agentIds: [...turns[i].agentIds, agentId] }
  state.turns = turns
}
