import { cloudToolSummary, gatewayAgentChannel, gatewayToolIdentity, parseCloudTool } from "./cloud-tool"
import type { AgentState, Block } from "./transcript"
import { append, block, closeStreaming } from "./transcript-blocks"
import type { SwarmEvent } from "./types"

export function applyCloudToolReceipt(manager: AgentState, ev: SwarmEvent) {
  const metadata = parseCloudTool(ev.text)
  const content = gatewayAgentChannel(metadata)
  const text = content && typeof metadata.text === "string" ? metadata.text : cloudToolSummary(metadata)
  const row = block(ev, "notice", text)
  row.cloudTool = metadata
  row.detail = ev.text
  const invocation = gatewayToolIdentity(metadata)
  const existing = invocation === undefined ? -1 : manager.blocks.findIndex((entry) =>
    entry.turnId === ev.turn_id && gatewayToolIdentity(entry.cloudTool) === invocation &&
    (content ? entry.cloudTool?.event_index === metadata.event_index : !gatewayAgentChannel(entry.cloudTool)))
  if (existing === -1) {
    if (row.agentId === manager.id && !content && !metadata.parent_call_id) {
      closeStreaming(manager, "reasoning", ev.turn_id)
    }
    append(manager, row)
  } else if (!content) {
    const prior = manager.blocks[existing]
    manager.blocks[existing] = { ...prior, text, cloudTool: metadata, detail: ev.text, receiptSeq: ev.seq, receiptAt: ev.created_at }
  }
}

type Delegation = Block & { gatewayChildren: Block[] }

export function projectGatewayThoughts(blocks: Block[]): Block[] {
  if (!blocks.some(row => row.thoughtBreaks?.length)) return blocks
  const calls = new Set(blocks.filter(row => row.cloudTool && !row.quiet).map(row => row.id))
  const resumed = new Map<string, Block>()
  const rows: Block[] = []
  for (const row of blocks) {
    const breaks = row.thoughtBreaks?.filter(part => calls.has(part.after))
    if (!breaks?.length) {
      rows.push(row)
      const continuation = resumed.get(row.id)
      if (continuation) rows.push(continuation)
      continue
    }
    rows.push({ ...row, text: row.text.slice(0, breaks[0].offset), streaming: false })
    for (const [index, part] of breaks.entries()) {
      const next = breaks[index + 1]
      const text = row.text.slice(part.offset, next?.offset)
      if (text.trim()) resumed.set(part.after, {
        ...row, id: `${row.id}:after:${part.after}`, text, streaming: !next && row.streaming,
      })
    }
  }
  return rows
}

function invocationKey(row: Block, parent = false): string {
  const tool = row.cloudTool
  if (tool?.type !== "aigateway.tool" || typeof tool.request_id !== "string") return ""
  const id = parent ? tool.parent_call_id : tool.id
  return typeof id === "string" && id ? JSON.stringify([row.turnId, tool.request_id, id]) : ""
}

function enclosingDelegation(key: string, parents: Map<string, string>, delegates: Map<string, Delegation>): Delegation | undefined {
  let ancestor = parents.get(key)
  if (!ancestor) return undefined
  const seen = new Set([key])
  while (ancestor && !seen.has(ancestor)) {
    const owner = delegates.get(ancestor)
    if (owner) return owner
    seen.add(ancestor)
    ancestor = parents.get(ancestor)
  }
}

export function projectGatewayDelegations(blocks: Block[]): Block[] {
  const delegates = new Map<string, Delegation>()
  const parents = new Map<string, string>()
  for (const row of blocks) {
    if (row.quiet) continue
    const key = invocationKey(row)
    if (!key) continue
    const parent = invocationKey(row, true)
    if (parent) parents.set(key, parent)
    if (row.cloudTool?.agent !== true) continue
    const content = gatewayAgentChannel(row.cloudTool)
    // A paged replay can begin after the lifecycle start. A typed text
    // receipt still carries enough identity to reconstruct its owner.
    if (!content || !delegates.has(key)) {
      delegates.set(key, { ...row, text: cloudToolSummary(row.cloudTool), gatewayChildren: [] })
    }
  }
  if (!delegates.size) return blocks

  const visible: Block[] = []
  const placed = new Set<string>()
  for (const row of blocks) {
    const key = invocationKey(row)
    const owner = !row.quiet ? delegates.get(key) : undefined
    const parent = !row.quiet ? enclosingDelegation(key, parents, delegates) : undefined
    const destination = parent?.gatewayChildren ?? visible
    if (!owner) {
      destination.push(row)
      continue
    }
    if (!placed.has(key)) {
      destination.push(owner)
      placed.add(key)
    }
    const channel = gatewayAgentChannel(row.cloudTool)
    if (!channel || typeof row.cloudTool?.text !== "string") continue
    // Sibling streams can interleave without breaking a text run in this
    // invocation. A tool row or channel change splits its own run.
    const previous = owner.gatewayChildren.at(-1)
    if (previous?.kind === channel) {
      previous.text += row.cloudTool.text
      const seq = row.receiptSeq || row.seq
      if (seq > (previous.receiptSeq || previous.seq)) {
        previous.receiptSeq = seq
        previous.receiptAt = row.receiptAt ?? row.at
      }
    } else {
      owner.gatewayChildren.push({ ...row, kind: channel, text: row.cloudTool.text, cloudTool: undefined })
    }
  }
  for (const owner of delegates.values()) {
    const status = owner.cloudTool?.status
    const last = owner.gatewayChildren.at(-1)
    if ((status === "started" || status === "running") && (last?.kind === "reasoning" || last?.kind === "answer")) {
      last.streaming = true
    }
  }
  return visible
}
