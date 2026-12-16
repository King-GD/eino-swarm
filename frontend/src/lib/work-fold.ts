import { cloudToolSummary, gatewayToolDisplay, gatewayToolHeading } from "./cloud-tool"
import { toolDisplayName, type Locale, type MessageKey, type Vars } from "./i18n"
import { formatMCPProgress, isMCPTool } from "./mcp-progress"
import { execCommand, imageToolFailed, summariseToolCall, viewTool } from "./tool-view"
import type { Block } from "./transcript"
import type { TranscriptModePref } from "./appearance"
import { ASK_TOOL, visibleAskCard } from "./transcript-ask"
import { isGoalHoldNotice } from "./transcript-notices"

const CHROME_TOOLS = new Set(["spawn_agent", "close_agent"])

export function hasToolRow(tool: Block["tool"]): boolean {
  return Boolean(tool && tool.name !== ASK_TOOL && !CHROME_TOOLS.has(tool.name) &&
    (tool.name !== "generate_image" || toolFailed(tool)))
}

export type TurnItem =
  | { type: "block"; block: Block }
  | { type: "work"; blocks: Block[]; key: string }

export type WorkTickerKind =
  | "thinking"
  | "planning"
  | "editing"
  | "reading"
  | "exec"
  | "using"
  | "returned"
  | "cloud"
  | "writing"

export type WorkTickerFrame = {
  id: string
  kind: WorkTickerKind
  detail: string
  pending: boolean
  failed: boolean
  mcpProgress?: string
  waitingSince?: string
}

export type WorkFoldStats = {
  thoughts: number
  tools: number
  failed: boolean
  live: boolean
}

/** Bookkeeping rows that BlockView already drops. Folding them would open
 *  an empty group for a spawn_agent the chat never showed. */
export function isOmittedBlock(block: Block): boolean {
  if (block.kind === "question") return !visibleAskCard(block.question)
  if (block.kind === "tool" && block.tool?.name === ASK_TOOL) return true
  // Omit blank answers before their wrappers add padding and flex gaps.
  if (block.kind === "answer" && !block.text.trim()) return true
  if (block.kind === "title" || block.kind === "session_memory" || block.kind === "trace") return true
  // A finished spawn_agent is bookkeeping: the roster row is the signal.
  // While its arguments are still streaming the call has not started, and
  // hiding it is what makes a long compose look like a frozen planner.
  if (block.kind === "tool" && !hasToolRow(block.tool)) {
    return !block.tool?.pending
  }
  return false
}

export function isFoldableBlock(block: Block): boolean {
  if (isOmittedBlock(block)) return false
  return block.kind === "reasoning" || block.kind === "tool" || block.kind === "spawn" ||
    block.kind === "history_work" || Boolean(block.cloudTool)
}

/** User mode folds consecutive thinking, tools, and spawns. Answers stay
 *  visible — they split the group so 正文 is never behind the ticker. */
export function foldTurnItems(
  blocks: Block[],
  mode: TranscriptModePref,
): TurnItem[] {
  const visible = blocks.filter((b) => !b.quiet && !isOmittedBlock(b))
  if (mode !== "user") {
    return visible.map((block) => block.historyWork ? { type: "work", blocks: [block], key: block.id } : { type: "block", block })
  }

  const items: TurnItem[] = []
  let group: Block[] = []
  let boundary = "start"
  const flush = () => {
    if (group.length === 0) return
    const key = group[0].historyWork ? group[0].id : `work-after:${boundary}`
    items.push({ type: "work", blocks: group, key })
    group = []
  }

  visible.forEach((block) => {
    if (isFoldableBlock(block)) {
      group.push(block)
      return
    }
    flush()
    if (items.at(-1)?.type === "work" || (block.kind !== "user" && block.kind !== "steer")) {
      boundary = block.id
    }
    items.push({ type: "block", block })
  })
  flush()
  return items
}

const failureCache = new WeakMap<NonNullable<Block["tool"]>, boolean>()

function toolFailed(tool: NonNullable<Block["tool"]>): boolean {
  if (tool.name === "generate_image") return imageToolFailed(tool.result, tool.failed)
  if (tool.failed) return true
  if (tool.pending || !tool.result) return false
  const cached = failureCache.get(tool)
  if (cached !== undefined) return cached
  const failed = viewTool(tool.name, tool.args, tool.result).failed
  failureCache.set(tool, failed)
  return failed
}

function cloudPending(block: Block) {
  return block.cloudTool?.status === "started" || block.cloudTool?.status === "running"
}

function cloudInvocationKey(block: Block): string | undefined {
  const tool = block.cloudTool
  if (!tool || tool.type === "aigateway.tool") return undefined
  const id = typeof tool.id === "string" && tool.id ? tool.id : undefined
  if (!id) return undefined
  const call = typeof tool.llm_call_id === "number" || typeof tool.llm_call_id === "string"
    ? String(tool.llm_call_id)
    : ""
  const type = typeof tool.type === "string" ? tool.type : ""
  return JSON.stringify([block.turnId, call, type, id])
}

export function workFoldStats(blocks: Block[]): WorkFoldStats {
  let thoughts = 0
  let tools = 0
  let failed = false
  let live = false
  const seenCloud = new Set<string>()
  for (const b of blocks) {
    if (b.quiet) continue
    if (b.historyWork) {
      if (b.historyWork.thinking) thoughts++
      tools += b.historyWork.tools
      failed ||= Boolean(b.historyWork.failed)
    }
    if (b.kind === "reasoning") {
      thoughts++
      if (b.streaming) live = true
    }
    if (b.kind === "tool") {
      tools++
      if (b.tool?.pending) live = true
      if (b.tool && toolFailed(b.tool)) failed = true
    }
    if (b.cloudTool) {
      const key = cloudInvocationKey(b)
      if (!key || !seenCloud.has(key)) {
        if (key) seenCloud.add(key)
        tools++
      }
      live ||= cloudPending(b)
      failed ||= b.cloudTool.status === "failed"
      if (b.gatewayChildren?.length) {
        const nested = workFoldStats(b.gatewayChildren)
        tools += nested.tools
        failed ||= nested.failed
      }
    }
    if (b.kind === "spawn") {
      tools++
      if (b.streaming) live = true
    }
  }
  return { thoughts, tools, failed, live }
}

/** Cursor paints `appearance.ts`, not a workspace path. */
export function fileLeaf(path: string): string {
  const s = path.trim().replace(/\\/g, "/")
  if (!s) return ""
  const i = s.lastIndexOf("/")
  return i >= 0 ? s.slice(i + 1) : s
}

function flattenLine(text: string): string {
  return text.replace(/\s+/g, " ").trim()
}

function thinkingFrame(block: Block): WorkTickerFrame {
  return {
    id: `think:${block.id}`,
    kind: "thinking",
    detail: "",
    pending: Boolean(block.streaming),
    failed: false,
  }
}

function planningFrame(anchor: string): WorkTickerFrame {
  return {
    id: `planning:${anchor}`,
    kind: "planning",
    detail: "",
    pending: true,
    failed: false,
  }
}

function toolFrame(block: Block, locale: Locale): WorkTickerFrame | undefined {
  const tool = block.tool
  if (!tool) return undefined
  const name = toolDisplayName(tool.name, locale)
  const pending = Boolean(tool.pending)
  const failed = Boolean(tool.failed)
  const id = `tool:${tool.callId || block.id}`
  if (tool.writing !== undefined) {
    return {
      id,
      kind: "writing",
      detail: `${name}\n${tool.writing}`,
      pending: true,
      failed: false,
    }
  }
  if (pending && isMCPTool(tool.name)) {
    return { id, kind: "using", detail: name, pending, failed, mcpProgress: tool.progress ?? "" }
  }
  if (tool.name === "read") {
    return {
      id,
      kind: "reading",
      detail: fileLeaf(summariseToolCall(tool.name, tool.args)) || name,
      pending,
      failed,
    }
  }
  if (tool.name === "edit" || tool.name === "write") {
    return {
      id,
      kind: "editing",
      detail: fileLeaf(summariseToolCall(tool.name, tool.args)) || name,
      pending,
      failed,
    }
  }
  if (tool.name === "exec" || tool.name === "python_runner") {
    const cmd =
      tool.name === "exec"
        ? execCommand(tool.args)
        : summariseToolCall(tool.name, tool.args)
    return {
      id,
      kind: "exec",
      detail: flattenLine(cmd) || name,
      pending,
      failed,
    }
  }
  return { id, kind: "using", detail: name, pending, failed }
}

function activitySeq(block: Block) {
  return block.receiptSeq || block.seq
}

type CloudActivity = { block: Block; receipt?: Block; waitingSince?: string }

function cloudActivitySeq(activity: CloudActivity) {
  return activitySeq(activity.receipt ?? activity.block)
}

function activeCloudCall(block: Block): CloudActivity {
  let active: CloudActivity | undefined
  let latest: Block | undefined
  for (const child of block.gatewayChildren ?? []) {
    if (child.quiet) continue
    if (!latest || activitySeq(child) >= activitySeq(latest)) latest = child
    if (!cloudPending(child)) continue
    const next = activeCloudCall(child)
    if (!active || cloudActivitySeq(next) > cloudActivitySeq(active)) active = next
  }
  if (!active && latest?.kind === "reasoning" && latest.streaming) return { block: latest }
  if (latest?.cloudTool && !cloudPending(latest)) {
    const stage = block.cloudTool?.stage
    // A stage receipt on the delegation itself is fresh cloud activity: the
    // wait hint must restart from it, not from the child it last received.
    const candidates = [block.receiptAt ?? block.at, latest.receiptAt ?? latest.at]
    const waitingSince = !active ? candidates.filter(Boolean).sort().at(-1) : undefined
    if (latest.cloudTool.status === "failed" && active) return active
    if (!active && stage === "using_tools") return { block: latest, waitingSince }
    if ((!stage || stage === "using_tools") && activitySeq(latest) > activitySeq(block) &&
        (!active || activitySeq(latest) > cloudActivitySeq(active))) {
      return { block: active?.block ?? block, receipt: latest, waitingSince }
    }
  }
  return active ?? { block }
}

export type WorkStep = {
  blocks: Block[]
  note?: Block
  continued?: boolean
}

export function stepCallBlocks({ blocks, note }: WorkStep): Block[] {
  const children = note && blocks[0]?.gatewayChildren
  return children ? [...children, ...blocks.slice(1)] : blocks
}

/** True while a step still has an in-flight tool call (local or cloud).
 *  Once every tool in the batch has finished, the fold settles to its
 *  completed-calls label and any post-tool wait/thinking moves to the
 *  standalone live status row at the bottom. */
export function stepHasPendingTool(step: WorkStep): boolean {
  for (const block of stepCallBlocks(step)) {
    if (block.quiet) continue
    if (block.kind === "tool" && block.tool?.pending) return true
    if (block.cloudTool) {
      const children = block.gatewayChildren?.filter(child => !child.quiet && Boolean(child.cloudTool)) ?? []
      if (children.length > 0) {
        if (children.some(child => stepHasPendingTool({ blocks: [child] }))) return true
      } else if (cloudPending(block)) {
        return true
      }
    }
  }
  return false
}

export function cloudWorkSteps(blocks: Block[]): WorkStep[] {
  const steps: WorkStep[] = []
  let current: WorkStep | undefined
  for (const owner of blocks) {
    if (owner.kind === "reasoning") {
      current = undefined
      steps.push({ blocks: [owner] })
      continue
    }
    const children = owner.gatewayChildren ?? []
    const starts: { from: number; note: Block }[] = []
    let candidate = -1
    for (const [index, child] of children.entries()) {
      if (child.quiet) continue
      if (child.kind === "answer" && !child.streaming && child.text.trim()) candidate = index
      if (child.cloudTool && candidate >= 0) {
        const from = children[candidate - 1]?.kind === "reasoning" ? candidate - 1 : candidate
        starts.push({ from, note: children[candidate] })
        candidate = -1
      }
    }
    if (!starts.length) {
      if (!current) {
        current = { blocks: [] }
        steps.push(current)
      }
      current.blocks.push(owner)
      continue
    }
    const prefix = children.slice(0, starts[0].from)
    const hasPrefixCalls = prefix.some(child => !child.quiet && Boolean(child.cloudTool))
    if (hasPrefixCalls) {
      const prefixOwner = { ...owner, gatewayChildren: prefix }
      if (current && !current.note) {
        current.blocks.push(prefixOwner)
        current.continued = true
      } else {
        steps.push({ blocks: [prefixOwner], continued: true })
      }
    }
    for (const [index, start] of starts.entries()) {
      const next = starts[index + 1]
      const gatewayChildren = children.slice(index === 0 && !hasPrefixCalls ? 0 : start.from, next?.from)
      current = { blocks: [{ ...owner, gatewayChildren }], note: start.note, continued: Boolean(next) }
      steps.push(current)
    }
  }
  return steps
}

export function activeWorkStep(steps: WorkStep[]): number {
  if (steps.length < 2) return 0
  let selected = steps.length - 1
  let newest = -1
  for (const [index, step] of steps.entries()) {
    if (step.continued) continue
    for (const block of step.blocks) {
      if (block.tool?.pending) return index
      if (!cloudPending(block)) continue
      const seq = cloudActivitySeq(activeCloudCall(block))
      if (seq > newest) {
        newest = seq
        selected = index
      }
    }
  }
  return selected
}

function cloudFrame(block: Block, locale: Locale): WorkTickerFrame {
  if (block.kind === "reasoning") return thinkingFrame(block)
  const tool = block.cloudTool!
  const heading = gatewayToolHeading(tool, locale)
  const name = gatewayToolDisplay(tool)?.title[locale] ?? heading?.name
  return {
    id: `cloud:${block.id}:${tool.status}:${tool.stage ?? ""}`,
    kind: "cloud",
    detail: heading ? `${name} · ${heading.status}` : cloudToolSummary(tool, locale),
    failed: tool.status === "failed",
    pending: cloudPending(block),
  }
}

/** Index of the work row that may show the live ticker. An answer that
 *  already follows that row is the tail — ticking the fold paints
 *  Planning next moves above the text it is supposed to follow. */
export function liveWorkIndex(items: TurnItem[], running: boolean): number {
  if (!running) return -1
  let last = -1
  for (let i = 0; i < items.length; i++) {
    const item = items[i]!
    if (item.type === "work" && item.blocks.some((b) => !b.historyWork)) last = i
  }
  if (last < 0) return -1
  for (let i = last + 1; i < items.length; i++) {
    const item = items[i]!
    if (item.type === "block" && (item.block.kind === "answer" || item.block.kind === "question" ||
      item.block.kind === "confirm" || blocksActivity(item.block))) return -1
  }
  return last
}

function blocksActivity(block: Block) {
  return (block.kind === "question" && Boolean(block.question?.pending)) ||
    (block.kind === "confirm" && !block.confirm?.continued) || block.kind === "error" ||
    (block.kind === "notice" && isGoalHoldNotice(block.text))
}

export function needsHeartbeat(items: TurnItem[]): boolean {
  for (let index = items.length - 1; index >= 0; index--) {
    const item = items[index]
    if (item.type === "work") return true
    if (blocksActivity(item.block)) return false
    if (item.block.kind === "answer") return !item.block.streaming
  }
  return true
}

/** Quiet gap after a closed answer, used by the shared activity summary.
 *  A streaming answer is the activity; a question, confirm, or error is
 *  the tail instead. A pending tool is not this gap. */
export function planningTailAfterAnswer(
  items: TurnItem[],
  running: boolean,
): boolean {
  if (!running) return false
  let last = -1
  let blocks: Block[] | undefined
  for (let i = 0; i < items.length; i++) {
    const item = items[i]!
    if (item.type !== "work" || item.blocks.every((b) => b.historyWork)) continue
    last = i
    blocks = item.blocks
  }
  if (!blocks) return false
  let sawAnswer = false
  for (let i = last + 1; i < items.length; i++) {
    const item = items[i]!
    if (item.type !== "block") continue
    const kind = item.block.kind
    if (blocksActivity(item.block)) return false
    if (kind !== "answer") continue
    if (item.block.streaming) return false
    sawAnswer = true
  }
  if (!sawAnswer) return false
  return !workFoldStats(blocks).live
}

/** One current activity. Execution beats thinking; a quiet gap between
 *  model turns is Planning next moves, not a frozen empty row. Idle turns
 *  keep the finished fold label even if a leftover tool is still pending. */
export function workTickerFrames(
  blocks: Block[],
  running = false,
  locale: Locale = "en",
): WorkTickerFrame[] {
  if (!running) return []
  let pendingTool: Block | undefined
  let pendingCloud: CloudActivity | undefined
  let streamingThought: Block | undefined
  let last: Block | undefined
  for (let i = blocks.length - 1; i >= 0; i--) {
    const b = blocks[i]!
    if (b.quiet) continue
    if (!last || activitySeq(b) > activitySeq(last)) last = b
    if (cloudPending(b)) {
      const active = activeCloudCall(b)
      if (!pendingCloud || cloudActivitySeq(active) > cloudActivitySeq(pendingCloud)) pendingCloud = active
    }
    if (!pendingTool && b.kind === "tool" && b.tool?.pending) pendingTool = b
    if (!streamingThought && b.kind === "reasoning" && b.streaming) {
      streamingThought = b
    }
  }
  if (pendingTool) {
    const frame = toolFrame(pendingTool, locale)
    return frame ? [frame] : []
  }
  if (pendingCloud) {
    const current = cloudFrame(pendingCloud.block, locale)
    if (pendingCloud.waitingSince) current.waitingSince = pendingCloud.waitingSince
    if (!pendingCloud.receipt || current.kind === "thinking") return [current]
    const receipt = cloudFrame(pendingCloud.receipt, locale)
    return [{ ...current, id: `${receipt.id}:${current.id}`, detail: `${receipt.detail} · ${current.detail}` }]
  }
  if (streamingThought) return [thinkingFrame(streamingThought)]
  if (last?.cloudTool) return [cloudFrame(last, locale)]
  if (last?.tool?.result !== undefined || last?.tool?.failed) {
    return [{
      id: `result:${last.id}`, kind: "returned", detail: toolDisplayName(last.tool.name, locale),
      pending: false, failed: toolFailed(last.tool),
    }]
  }
  return [planningFrame(last?.id ?? "work")]
}

export function formatWorkTicker(
  frame: WorkTickerFrame,
  t: (key: MessageKey, vars?: Vars) => string,
): string {
  switch (frame.kind) {
    case "planning":
      return t("transcript.planningMoves")
    case "thinking":
      return t("transcript.thinking")
    case "returned":
      return `${frame.detail} · ${t(frame.failed ? "notice.gatewayToolFailed" : "transcript.workReturned")}`
    case "editing":
      return t("transcript.workEditing", { name: frame.detail })
    case "reading":
      return t("transcript.workReading", { name: frame.detail })
    case "exec":
      return t("transcript.workExec", { name: frame.detail })
    case "writing": {
      const [name, n] = frame.detail.split("\n")
      return t("transcript.writingTool", { name: name || "", n: n || "0" })
    }
    case "using":
      return frame.mcpProgress === undefined
        ? frame.detail : `${formatMCPProgress(frame.mcpProgress, t)} · ${frame.detail}`
    default:
      return frame.detail
  }
}
