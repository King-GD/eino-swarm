import type { AgentState, Block, BlockKind, TranscriptState } from "./transcript"
import type { SwarmEvent } from "./types"

export const MANAGER_ID = "manager"

export function block(ev: SwarmEvent, kind: BlockKind, text: string): Block {
  return {
    id: `${ev.turn_id}:${ev.agent_id || MANAGER_ID}:${kind}:${ev.seq || `d${ev.created_at}`}:${text.length}`,
    kind,
    agentId: ev.agent_id || MANAGER_ID,
    role: ev.role,
    text,
    messageId: ev.message_id,
    reasoningSegment: ev.reasoning_segment,
    turnId: ev.turn_id,
    seq: ev.seq,
    at: ev.created_at,
    images: ev.images,
  }
}

export function append(agent: AgentState, b: Block) {
  agent.blocks = [...agent.blocks, b]
}

export function touchAgent(
  state: TranscriptState,
  id: string,
  role?: string,
): AgentState {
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

/** Replace the open streaming block of this kind, or open one. */
export function replaceStreaming(
  agent: AgentState,
  ev: SwarmEvent,
  kind: "reasoning" | "answer",
) {
  if (replaceIdentified(agent, ev, kind, true)) return
  const blocks = agent.blocks.slice()
  const i = lastOpenIndex(blocks, kind)
  if (i === -1) {
    // The coalesce timer can lose the race and deliver this snapshot again
    // after the tool row. A delta is the text so far, not a second sentence,
    // so an exact copy of the bubble already on screen is dropped.
    if (echoesSealed(blocks, ev, kind)) {
      agent.blocks = blocks
      return
    }
    // A cloud tool can arrive mid-thought. Drop stale echoes of the sealed
    // prefix, and if the same stream appends new reasoning after cloud tools,
    // open only the newly added tail below the cloud tools so order never flips.
    const stripped = stripCloudReasoningPrefix(blocks, ev, kind)
    if (stripped.afterCloud) {
      if (!stripped.text) {
        agent.blocks = blocks
        return
      }
      blocks.push({ ...block(ev, kind, stripped.text), streaming: true, id: openId(ev, kind) })
      agent.blocks = blocks
      return
    }
    const draft = unfinishedDraft(blocks, ev, kind)
    if (draft !== -1) {
      blocks[draft] = { ...blocks[draft], text: ev.text ?? "", streaming: true }
      agent.blocks = blocks
      return
    }
    blocks.push({ ...block(ev, kind, ev.text ?? ""), streaming: true, id: openId(ev, kind) })
  } else {
    const stripped = stripCloudReasoningPrefix(blocks.slice(0, i), ev, kind)
    if (stripped.afterCloud && !stripped.text) {
      agent.blocks = blocks
      return
    }
    blocks[i] = { ...blocks[i], text: stripped.text, streaming: true }
  }
  agent.blocks = blocks
}

/** Replace the open streaming block with the server's complete text, or add
 *  it if nothing was streamed (a non-streaming model, or a replay). */
export function replaceComplete(
  agent: AgentState,
  ev: SwarmEvent,
  kind: "reasoning" | "answer",
) {
  if (replaceIdentified(agent, ev, kind, false)) return
  const blocks = agent.blocks.slice()
  const i = lastOpenIndex(blocks, kind)
  if (i === -1) {
    // tool_call seals the open bubble before this flush arrives. The draft
    // still has no stored seq; the flush belongs in it. A later message that
    // happens to repeat the same words is a new sentence and stays.
    // A cloud tool can arrive mid-thought. Drop stale echoes of the sealed
    // prefix, and if the same stream appends new reasoning after cloud tools,
    // open only the newly added tail below the cloud tools so order never flips.
    const stripped = stripCloudReasoningPrefix(blocks, ev, kind)
    if (stripped.afterCloud) {
      clearCloudStreamPrefixes(blocks, stripped.prefixIndices)
      if (!stripped.text) {
        const lastMatched = stripped.matchedIndices.at(-1)
        if (lastMatched !== undefined && ev.seq > 0) {
          blocks[lastMatched] = { ...blocks[lastMatched], seq: ev.seq }
        }
        agent.blocks = blocks
        return
      }
      blocks.push({ ...block(ev, kind, stripped.text), streaming: false })
      agent.blocks = blocks
      return
    }
    const draft = unfinishedDraft(blocks, ev, kind)
    if (draft === -1) {
      blocks.push({ ...block(ev, kind, ev.text ?? "") })
    } else {
      blocks[draft] = {
        ...blocks[draft],
        text: ev.text ?? "",
        streaming: false,
        seq: ev.seq,
      }
    }
  } else {
    const stripped = stripCloudReasoningPrefix(blocks.slice(0, i), ev, kind)
    if (stripped.afterCloud) {
      clearCloudStreamPrefixes(blocks, stripped.prefixIndices)
    }
    if (stripped.afterCloud && !stripped.text) {
      agent.blocks = blocks
      return
    }
    blocks[i] = { ...blocks[i], text: stripped.text, streaming: false, seq: ev.seq }
  }
  agent.blocks = blocks
}

/** A manager checkpoint is durable evidence of the same worker output, not a
 *  new message. Keep the first block's position while extending its content. */
function replaceIdentified(agent: AgentState, ev: SwarmEvent, kind: "reasoning" | "answer", streaming: boolean): boolean {
  if (!ev.message_id) return false
  const blocks = agent.blocks.slice()
  const i = blocks.findIndex((b) => b.kind === kind && b.messageId === ev.message_id && sameReasoningSegment(b, ev, kind))
  const interrupted = blocks.findIndex((b) => b.generation && b.messageId === ev.message_id)
  if (interrupted !== -1) streaming = false
  const text = ev.text ?? ""
  if (i === -1) {
    for (let n = 0; n < blocks.length; n++) {
      if (interrupted === -1 && blocks[n].kind === kind && blocks[n].streaming) {
        blocks[n] = { ...blocks[n], streaming: false }
      }
    }
    const row = { ...block(ev, kind, text), streaming }
    if (interrupted === -1) blocks.push(row)
    else blocks.splice(interrupted, 0, row)
  } else {
    const prev = blocks[i]
    if (ev.seq > 0 && prev.seq > ev.seq) return true
    if (streaming && blocks.slice(i + 1).some((b) => b.kind === kind && b.messageId && (b.messageId !== ev.message_id || !sameReasoningSegment(b, ev, kind)))) return true
    // A queued delta can arrive after a longer durable snapshot, and an HTTP
    // snapshot can lag live tokens. Neither may roll back visible content.
    if (text.length < prev.text.length) {
      if (ev.seq > prev.seq) blocks[i] = { ...prev, seq: ev.seq }
    } else if (!(streaming && !prev.streaming && text === prev.text)) {
      blocks[i] = { ...prev, text, streaming, seq: ev.seq || prev.seq }
    }
  }
  agent.blocks = blocks
  return true
}

/** A live snapshot of an output whose durable checkpoint already holds at
 *  least this much text. Deltas carry no seq, so this identity is the only
 *  way to tell a late broadcast from new work. */
export function supersededDelta(agent: AgentState, ev: SwarmEvent, kind: "reasoning" | "answer"): boolean {
  if (!ev.message_id) return false
  const prev = agent.blocks.find((b) => b.kind === kind && b.messageId === ev.message_id && sameReasoningSegment(b, ev, kind))
  return Boolean(prev && prev.seq > 0 && !prev.streaming && (ev.text ?? "").length <= prev.text.length)
}

function sameReasoningSegment(block: Block, ev: SwarmEvent, kind: "reasoning" | "answer"): boolean {
  if (kind !== "reasoning") return true
  return (block.reasoningSegment ?? 0) === (ev.reasoning_segment ?? 0)
}

/** Exact copy of a sealed paragraph, with only tool rows after it. */
function echoesSealed(
  blocks: Block[],
  ev: SwarmEvent,
  kind: "reasoning" | "answer",
): boolean {
  const hit = paragraphBeforeTools(blocks, ev, kind)
  return hit !== -1 && blocks[hit].text === (ev.text ?? "")
}

/** A streamed paragraph that a tool call closed before the flush arrived.
 *  It has no stored seq yet, and the incoming text is that paragraph finished. */
function unfinishedDraft(
  blocks: Block[],
  ev: SwarmEvent,
  kind: "reasoning" | "answer",
): number {
  const text = ev.text ?? ""
  const hit = paragraphBeforeTools(blocks, ev, kind)
  if (hit === -1) return -1
  const prev = blocks[hit].text
  if (blocks[hit].seq !== 0 || !prev || !text.startsWith(prev)) return -1
  return hit
}

function paragraphBeforeTools(
  blocks: Block[],
  ev: SwarmEvent,
  kind: "reasoning" | "answer",
): number {
  for (let i = blocks.length - 1; i >= 0; i--) {
    const b = blocks[i]
    if (b.kind === "tool" || b.kind === "spawn" || b.kind === "question") continue
    if (b.kind === kind && !b.streaming && b.turnId === ev.turn_id) return i
    return -1
  }
  return -1
}

function clearCloudStreamPrefixes(blocks: Block[], indices: number[]) {
  for (const idx of indices) {
    if (blocks[idx]?.cloudStreamPrefix) {
      blocks[idx] = { ...blocks[idx], cloudStreamPrefix: undefined }
    }
  }
}

function stripCloudReasoningPrefix(
  blocks: Block[],
  ev: SwarmEvent,
  kind: "reasoning" | "answer",
): { afterCloud: boolean; text: string; matchedIndices: number[]; prefixIndices: number[] } {
  const incoming = ev.text ?? ""
  if (kind !== "reasoning") {
    return { afterCloud: false, text: incoming, matchedIndices: [], prefixIndices: [] }
  }
  const prior: { index: number; text: string }[] = []
  let sawCloudTool = false
  for (let i = blocks.length - 1; i >= 0; i--) {
    const b = blocks[i]
    if (b.turnId !== ev.turn_id) break
    if (b.cloudTool) {
      sawCloudTool = true
      continue
    }
    // Only unfinished live fragments sealed by applyCloudToolReceipt belong to
    // the same cumulative stream. Independent stored thoughts (seq > 0) must
    // never be stripped by text prefix matching.
    if (b.kind === "reasoning" && !b.streaming && b.cloudStreamPrefix && b.seq === 0) {
      if (!sawCloudTool) break
      prior.push({ index: i, text: b.text })
      continue
    }
    break
  }
  if (!sawCloudTool || prior.length === 0) {
    return { afterCloud: false, text: incoming, matchedIndices: [], prefixIndices: [] }
  }
  prior.reverse()
  const prefixIndices = prior.map((entry) => entry.index)
  const matchedIndices: number[] = []
  let rest = incoming
  for (const segment of prior) {
    if (!segment.text || !rest.startsWith(segment.text)) {
      return {
        afterCloud: true,
        text: matchedIndices.length > 0 ? rest : incoming,
        matchedIndices,
        prefixIndices,
      }
    }
    rest = rest.slice(segment.text.length).replace(/^\n+/, "")
    matchedIndices.push(segment.index)
  }
  return { afterCloud: true, text: rest, matchedIndices, prefixIndices }
}

export function closeStreaming(
  agent: AgentState,
  kind: "reasoning" | "answer",
  markCloudPrefix = false,
) {
  const i = lastOpenIndex(agent.blocks, kind)
  if (i === -1) return
  const blocks = agent.blocks.slice()
  const cloudStreamPrefix =
    markCloudPrefix && kind === "reasoning" && !blocks[i].messageId && blocks[i].seq === 0
      ? true
      : blocks[i].cloudStreamPrefix
  blocks[i] = { ...blocks[i], streaming: false, cloudStreamPrefix }
  agent.blocks = blocks
}

function lastOpenIndex(blocks: Block[], kind: BlockKind): number {
  for (let i = blocks.length - 1; i >= 0; i--) {
    if (blocks[i].kind === kind && blocks[i].streaming) return i
    // Argument previews sit in front of the still-open commentary. They are
    // not a finished call, so they must not hide that answer from the flush.
    if (
      kind === "answer" &&
      blocks[i].kind === "tool" &&
      blocks[i].tool?.pending &&
      blocks[i].tool?.writing !== undefined &&
      blocks[i].tool?.result === undefined
    ) {
      continue
    }
    // A block of another kind closes the run: thinking then a tool call then
    // more thinking is two separate thinking blocks, not one. Cloud-tool
    // receipts only seal reasoning, so legacy answer streams still reconcile.
    if (
      blocks[i].kind === "tool" ||
      blocks[i].kind === "spawn" ||
      blocks[i].kind === "question" ||
      (kind === "reasoning" && Boolean(blocks[i].cloudTool))
    ) return -1
  }
  return -1
}

function openId(ev: SwarmEvent, kind: string): string {
  return `${ev.turn_id}:${ev.agent_id || MANAGER_ID}:${kind}:open:${ev.created_at}`
}
