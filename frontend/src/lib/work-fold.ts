import type { ToolPaths } from "./tool-paths"
import { lastLine } from "./carriage"
import { toolDisplayName, type Locale, type MessageKey, type Vars } from "./i18n"
import { formatMCPProgress, isMCPTool } from "./mcp-progress"
import { execCommand, imageToolFailed, summariseToolCall, toolRowSummary, viewTool } from "./tool-view"
import type { Block } from "./transcript"
import type { TranscriptModePref } from "./appearance"
import { ASK_TOOL, visibleAskCard } from "./transcript-ask"

const CHROME_TOOLS = new Set(["spawn_agent", "close_agent"])

function toolFailed(tool: NonNullable<Block["tool"]>): boolean {
  return tool.name === "generate_image" ? imageToolFailed(tool.result, tool.failed) : Boolean(tool.failed)
}

export function hasToolRow(tool: Block["tool"]): boolean {
  return Boolean(tool && tool.name !== ASK_TOOL && !CHROME_TOOLS.has(tool.name) &&
    (tool.name !== "generate_image" || toolFailed(tool)))
}

export type TurnItem =
  | { type: "block"; block: Block }
  | { type: "work"; blocks: Block[] }

export type WorkTickerKind =
  | "thinking"
  | "planning"
  | "editing"
  | "reading"
  | "exec"
  | "using"
  | "writing"

export type WorkTickerFrame = {
  id: string
  kind: WorkTickerKind
  detail: string
  pending: boolean
  failed: boolean
  mcpProgress?: string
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
  return block.kind === "reasoning" || block.kind === "tool" || block.kind === "spawn" || block.kind === "history_work"
}

function isAlwaysVisible(block: Block): boolean {
  return (
    block.kind === "user" ||
    block.kind === "steer" ||
    block.kind === "question" ||
    block.kind === "confirm" ||
    block.kind === "error" ||
    block.kind === "notice" ||
    block.kind === "answer"
  )
}

/** User mode folds consecutive thinking, tools, and spawns. Answers stay
 *  visible — they split the group so 正文 is never behind the ticker. */
export function foldTurnItems(
  blocks: Block[],
  mode: TranscriptModePref,
): TurnItem[] {
  const visible = blocks.filter((b) => !isOmittedBlock(b))
  if (mode !== "user") {
    return visible.map((block) => block.historyWork ? { type: "work", blocks: [block] } : { type: "block", block })
  }

  const items: TurnItem[] = []
  let group: Block[] = []
  const flush = () => {
    if (group.length === 0) return
    items.push({ type: "work", blocks: group })
    group = []
  }

  visible.forEach((block) => {
    if (isAlwaysVisible(block)) {
      flush()
      items.push({ type: "block", block })
      return
    }
    if (isFoldableBlock(block)) {
      group.push(block)
      return
    }
    flush()
    items.push({ type: "block", block })
  })
  flush()
  return items
}

export function workFoldStats(blocks: Block[]): WorkFoldStats {
  let thoughts = 0
  let tools = 0
  let failed = false
  let live = false
  for (const b of blocks) {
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
    if (b.kind === "spawn" && b.streaming) live = true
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
    detail: lastLine(block.text),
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

function toolFrame(block: Block, locale: Locale, paths?: ToolPaths): WorkTickerFrame | undefined {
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
    const cmd = tool.name === "exec" ? execCommand(tool.args) : summariseToolCall(tool.name, tool.args, paths)
    const preview = tool.name === "exec" && paths ? paths.inline(cmd) : cmd
    return {
      id,
      kind: "exec",
      detail: flattenLine(preview) || name,
      pending,
      failed,
    }
  }
  const view = viewTool(tool.name, tool.args, tool.result, tool.failed, paths)
  const summary = toolRowSummary(view)
  return {
    id,
    kind: "using",
    detail: summary ? `${name}  ${summary}` : name,
    pending,
    failed,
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
    if (item.type === "block" && item.block.kind === "answer") return -1
  }
  return last
}

function isTailAfterAnswer(item: TurnItem): boolean {
  if (item.type !== "block") return false
  const { block } = item
  if (block.kind === "error") return true
  if (block.kind === "question") return Boolean(block.question?.pending)
  if (block.kind === "confirm") return Boolean(block.confirm?.pending || !block.confirm?.continued)
  if (block.kind === "image_generation") return Boolean(block.imageGeneration)
  if (block.kind === "notice" && !block.quiet && block.generation?.reason === "output_limit") {
    return block.generation.recovery !== "recovered"
  }
  return false
}

function isExecutionAfterAnswer(item: TurnItem): boolean {
  if (item.type === "work") return item.blocks.some((b) => !b.historyWork)
  const { block } = item
  if (block.quiet) return false
  return (
    Boolean(block.cloudTool) ||
    Boolean(block.backoff && !block.backoff.resolvedAt) ||
    Boolean(block.retryNotice) ||
    block.kind === "question" ||
    block.kind === "confirm"
  )
}

/** Answer whose opening should anchor the viewport, or undefined when a newer
 *  visible result, active execution, waiting interaction, or failure owns the tail. */
export function openingAnswerId(
  items: TurnItem[],
  latestAnswer: string | undefined,
  { running, status }: { running: boolean; status?: string },
): string | undefined {
  if (!latestAnswer || status === "error") return undefined
  let answerAt = -1
  for (let i = items.length - 1; i >= 0; i--) {
    const item = items[i]!
    if (item.type === "block" && item.block.id === latestAnswer) {
      answerAt = i
      break
    }
  }
  if (answerAt < 0) return latestAnswer
  const answerItem = items[answerAt]!
  if (answerItem.type === "block" && answerItem.block.priorAttempt) return undefined
  const keepTail = running || status === "cancelled"
  for (let i = answerAt + 1; i < items.length; i++) {
    const item = items[i]!
    if (isTailAfterAnswer(item)) return undefined
    if (keepTail && isExecutionAfterAnswer(item)) return undefined
  }
  return latestAnswer
}

const TAIL_BLOCKER = new Set(["question", "confirm", "error"])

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
    if (TAIL_BLOCKER.has(kind)) return false
    if (kind !== "answer") continue
    if (item.block.streaming) return false
    sawAnswer = true
  }
  if (!sawAnswer) return false
  return workTickerFrames(blocks, true)[0]?.kind === "planning"
}

/** One current activity. Execution beats thinking; a quiet gap between
 *  model turns is Planning next moves, not a frozen empty row. Idle turns
 *  keep the finished fold label even if a leftover tool is still pending. */
export function workTickerFrames(
  blocks: Block[],
  running = false,
  locale: Locale = "en",
  paths?: ToolPaths,
): WorkTickerFrame[] {
  if (!running) return []
  let pendingTool: Block | undefined
  let streamingThought: Block | undefined
  for (let i = blocks.length - 1; i >= 0; i--) {
    const b = blocks[i]!
    if (!pendingTool && b.kind === "tool" && b.tool?.pending) pendingTool = b
    if (!streamingThought && b.kind === "reasoning" && b.streaming) {
      streamingThought = b
    }
  }
  if (pendingTool) {
    const frame = toolFrame(pendingTool, locale, paths)
    return frame ? [frame] : []
  }
  if (streamingThought) return [thinkingFrame(streamingThought)]
  return [planningFrame(blocks.at(-1)?.id ?? "work")]
}

export function formatWorkTicker(
  frame: WorkTickerFrame,
  t: (key: MessageKey, vars?: Vars) => string,
): string {
  switch (frame.kind) {
    case "planning":
      return t("transcript.planningMoves")
    case "thinking":
      return frame.detail.trim() || t("transcript.thinking")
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
