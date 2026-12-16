import { cloudToolSummary, gatewayToolIdentity, parseCloudTool } from "./cloud-tool"
import type { AgentState, Block } from "./transcript"
import { append, block, closeStreaming } from "./transcript-blocks"
import type { SwarmEvent } from "./types"

function gatewayAgentChannel(tool: Record<string, unknown> | undefined): "reasoning" | "answer" | undefined {
  if (tool?.type !== "aigateway.tool" || tool.agent !== true ||
      typeof tool.text !== "string" || !tool.text ||
      typeof tool.event_index !== "number" || !Number.isSafeInteger(tool.event_index) ||
      tool.event_index < 0 || tool.event_index > 256) return undefined
  if (tool.schema === "agent_reasoning.v2") return "reasoning"
  if (tool.schema === "agent_output.v2") return "answer"
}

export function applyCloudToolReceipt(manager: AgentState, ev: SwarmEvent) {
  if (!ev.agent_id || ev.agent_id === manager.id) {
    closeStreaming(manager, "reasoning", ev.turn_id)
  }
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
    append(manager, row)
  } else if (!content) {
    const prior = manager.blocks[existing]
    manager.blocks[existing] = { ...prior, text, cloudTool: metadata, detail: ev.text, receiptSeq: ev.seq, receiptAt: ev.created_at }
  }
}

type Delegation = Block & { gatewayChildren: Block[] }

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
