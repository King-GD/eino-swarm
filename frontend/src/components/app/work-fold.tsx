import { Brain, ChevronRight, Loader2 } from "lucide-react"
import { useContext, useMemo, useState, type ReactNode } from "react"

import { ToolPathContext } from "./tool-paths"
import { ProcessRows } from "./process-rows"
import { Heartbeat, type TurnActivity } from "./heartbeat"
import { SwapLine } from "@/components/app/swap-line"
import { Button } from "@/components/ui/button"
import { Disclosure } from "@/components/ui/collapsible"
import type { TranscriptModePref } from "@/lib/appearance"
import { chromeTypeClass } from "@/lib/chrome-type"
import { matchesProcessFind, revealBlockIds } from "@/lib/find"
import type { Block } from "@/lib/transcript"
import { isArmedWaitNotice, isGoalHoldNotice } from "@/lib/transcript-notices"
import { cn } from "@/lib/utils"
import { useT, type Translate } from "@/lib/use-t"
import { useHistoryWork } from "@/lib/use-history-work"
import { useApp } from "@/store/app"
import {
  foldTurnItems,
  formatWorkTicker,
  hasToolRow,
  isOmittedBlock,
  liveWorkIndex,
  planningTailAfterAnswer,
  workFoldStats,
  workTickerFrames,
  type WorkFoldStats,
} from "@/lib/work-fold"

const EMPTY_REVEAL = new Set<string>()

export interface SharedTurnFold {
  items?: ReturnType<typeof foldTurnItems>
  standaloneActivity?: boolean
  reading?: boolean
  open: boolean
  setOpen: (open: boolean) => void
}

export function lastAnswerBlock(blocks: Block[]): Block | undefined {
  for (let i = blocks.length - 1; i >= 0; i--) {
    const block = blocks[i]
    if (block.kind === "answer" && block.text.trim()) return block
  }
}

export function TurnBlockList({
  blocks,
  revealIds = EMPTY_REVEAL,
  renderBlock,
  mode,
  running = false,
  activity, completedAnswer, completedWithoutAnswer, elapsedMs, findQuery, shared,
}: {
  blocks: Block[]
  shared?: SharedTurnFold
  revealIds?: Set<string>
  activity?: TurnActivity
  renderBlock: (b: Block, elapsed?: ReactNode, revealHistory?: boolean) => ReactNode
  completedWithoutAnswer?: boolean
  completedAnswer?: string
  elapsedMs?: number
  findQuery?: string
  mode?: TranscriptModePref
  running?: boolean
}) {
  const stored = useApp((s) => s.transcriptMode)
  const view = mode ?? stored
  const items = useMemo(() => foldTurnItems(blocks, view), [blocks, view])
  const processItems = shared?.items ?? items
  const liveAt = liveWorkIndex(processItems, running)
  const planningTail = planningTailAfterAnswer(processItems, running)
  const liveItem = processItems[liveAt]
  const t = useT()
  const [historyOpen, setHistoryOpen] = useState(false)
  const turnFold = view === "user" && (running || Boolean(completedAnswer || completedWithoutAnswer))
  const turnBlocks = useMemo(
    () => (shared?.items ? flattenTurnItems(shared.items) : blocks),
    [shared?.items, blocks],
  )
  // A later action does not replace the displayed prose. Only a newer
  // answer makes the previous one part of the execution history.
  const visibleAnswer = running ? lastAnswerBlock(turnBlocks)?.id : completedAnswer
  const hasStreamingAnswer = processItems.some((item) =>
    item.type === "block" && item.block.kind === "answer" && Boolean(item.block.streaming),
  )
  const isProcess = (item: typeof items[number]) =>
    item.type === "work" || !keepOutsideProcess(item.block, visibleAnswer)
  const first = turnFold ? processItems.find(isProcess) : undefined
  const anchor = first?.type === "work" ? first.blocks[0].id : first?.block.id
  const opened = shared?.open ?? historyOpen
  const needle = findQuery?.trim().toLowerCase()
  const found = turnFold && Boolean(needle && processItems.some((item) => isProcess(item) &&
    (item.type === "work"
      ? item.blocks.some((block) => matchesProcessFind(block, needle, revealIds, t.locale))
      : matchesProcessFind(item.block, needle, revealIds, t.locale))))
  const expanded = running || opened || found || Boolean(shared?.reading)
  const setOpen = shared?.setOpen ?? setHistoryOpen
  const paths = useContext(ToolPathContext)
  const frame = liveItem?.type === "work" ? workTickerFrames(liveItem.blocks, running, t.locale, paths)[0] : undefined
  const supersededThoughtIds = useMemo(() => findSupersededStreamingThoughts(turnBlocks), [turnBlocks])
  const continuedSupersededThinking = supersededThoughtIds.size > 0 && frame?.kind === "thinking"
  const hiddenPending = liveItem?.type === "work" && hasHiddenPendingTool(liveItem.blocks)
  const activeCloudTool = hasActiveCloudTool(turnBlocks)
  const pendingInteraction = hasPendingInteraction(turnBlocks)
  const inPlanningGap = planningTail || !frame || frame.kind === "planning"
  const showLiveActivity = running && shared?.standaloneActivity !== false && Boolean(first) && !hasStreamingAnswer && !activeCloudTool && !pendingInteraction && (hiddenPending || inPlanningGap || continuedSupersededThinking)
  const renderTimelineBlock = (b: Block, elapsed?: ReactNode, revealHistory?: boolean) =>
    renderBlock(
      supersededThoughtIds.has(b.id) ? { ...b, streaming: false } : b,
      elapsed,
      revealHistory,
    )
  const seconds = elapsedMs !== undefined && Number.isFinite(elapsedMs) && elapsedMs >= 0
    ? Math.round(elapsedMs / 1000) : undefined
  let label = t("transcript.processDetails")
  if (seconds !== undefined) {
    label = seconds < 60
      ? t("transcript.processSeconds", { n: String(seconds) })
      : t("transcript.processMinutesSeconds", { m: String(Math.floor(seconds / 60)), s: String(seconds % 60) })
  }
  const renderItem = (item: typeof items[number], inline: boolean) => {
    if (item.type === "block") {
      const { block } = item
      const message = block.kind === "user" || block.kind === "answer"
      return <div key={block.id} className="min-w-0" data-history-message={message ? block.id : undefined}>{renderTimelineBlock(block)}</div>
    }
    return (
      <WorkFold
        key={item.blocks[0]?.id ?? "work"}
        blocks={item.blocks}
        reveal={item.blocks.some((b) => revealIds.has(b.id))}
        inline={inline}
        allowSingle
        searchOnly={inline && !opened}
        findQuery={findQuery}
        renderBlock={renderTimelineBlock}
      />
    )
  }
  const rows: ReactNode[] = []
  for (let i = 0; i < items.length; i++) {
    const item = items[i]
    if (!turnFold || !isProcess(item)) {
      rows.push(renderItem(item, false))
      continue
    }
    const id = item.type === "block" ? item.block.id : item.blocks[0].id
    if (id === anchor && !running && (!shared?.reading || shared.items)) {
      rows.push(<Disclosure key="process-heading" open={expanded} onOpenChange={setOpen}
        testId="turn-process" className="wb-thread-work"
        summary={<><ChevronRight aria-hidden className={cn("size-3.5 motion-safe:transition-transform", expanded && "rotate-90")} />{label}</>} />)
    }
    const start = i
    // Each work group owns its keyed subtree. Earlier prose joining the
    // process must not remount a thought that the reader has kept open.
    while (i + 1 < items.length && items[i + 1].type !== "work" && isProcess(items[i + 1])) i++
    rows.push(<ProcessRows key={id} open={expanded}>{items.slice(start, i + 1).map((row) => renderItem(row, true))}</ProcessRows>)
  }
  const liveThinking = frame?.kind === "thinking" || (!frame && !planningTail)
  const liveActivityText = liveThinking
    ? (frame?.kind === "thinking" && frame.detail.trim()
        ? `${t("transcript.thinking")} · ${frame.detail.trim()}`
        : t("transcript.thinking"))
    : (frame ? formatWorkTicker(frame, t) : t("transcript.planningMoves"))
  return <div className="contents">
    {rows}
    {showLiveActivity && (
      <div
        data-testid="live-activity"
        className="flex min-w-0 items-center gap-2 px-2 py-1 text-(length:--chrome-font-size) text-muted-foreground"
      >
        {liveThinking ? (
          <Brain aria-hidden className="size-3.5 shrink-0" />
        ) : (
          <Loader2 aria-hidden className="size-3.5 shrink-0 animate-spin text-running motion-reduce:animate-none" />
        )}
        <SwapLine
          itemKey={frame?.id ?? "planning"}
          text={liveActivityText}
          active
        />
      </div>
    )}
    {activity && !first && shared?.standaloneActivity !== false && <Heartbeat {...activity} />}
  </div>
}

function flattenTurnItems(items: ReturnType<typeof foldTurnItems>): Block[] {
  const out: Block[] = []
  for (const item of items) {
    if (item.type === "work") out.push(...item.blocks)
    else out.push(item.block)
  }
  return out
}

function hasHiddenPendingTool(blocks: Block[]): boolean {
  for (let i = blocks.length - 1; i >= 0; i--) {
    const b = blocks[i]!
    if (b.kind === "tool" && b.tool?.pending) return !hasToolRow(b.tool)
  }
  return false
}

function hasActiveCloudTool(blocks: Block[]): boolean {
  return blocks.some(
    (b) =>
      b.cloudTool?.type === "aigateway.tool" &&
      (b.cloudTool.status === "started" || b.cloudTool.status === "running"),
  )
}

function hasPendingInteraction(blocks: Block[]): boolean {
  return blocks.some(
    (b) =>
      Boolean(b.question?.pending) ||
      Boolean(b.confirm && (b.confirm.pending || !b.confirm.continued)),
  )
}

function findSupersededStreamingThoughts(blocks: Block[]): Set<string> {
  const superseded = new Set<string>()
  let seenLaterStep = false
  for (let i = blocks.length - 1; i >= 0; i--) {
    const b = blocks[i]!
    if (isOmittedBlock(b) || b.quiet) continue
    if (b.kind === "reasoning") {
      if (b.streaming && seenLaterStep) superseded.add(b.id)
      continue
    }
    if (
      Boolean(b.cloudTool) ||
      b.kind === "tool" ||
      b.kind === "spawn" ||
      b.kind === "answer"
    ) {
      seenLaterStep = true
    }
  }
  return superseded
}

// Only conversation content and controls that need the reader stay outside.
// A gateway delegation and all of its children are one execution record.
export function hasTurnProcess(blocks: Block[], visibleAnswer?: string): boolean {
  return blocks.some((block) => !isOmittedBlock(block) && !keepOutsideProcess(block, visibleAnswer))
}

function keepOutsideProcess(block: Block, visibleAnswer?: string) {
  switch (block.kind) {
    case "user":
    case "steer":
    case "question":
    case "error":
    case "ocr_page":
    case "image_generation":
      return true
    case "answer": return block.id === visibleAnswer
    case "confirm": return Boolean(block.confirm?.pending || !block.confirm?.continued)
    case "notice": return Boolean(block.peerTask || block.generation || block.goalNoticeKind || block.goalProgress || block.scheduleFired) ||
      isArmedWaitNotice(block.text) || isGoalHoldNotice(block.text) || block.text === "Standing objective completed."
    default: return false
  }
}

export function WorkFold({
  blocks,
  reveal,
  inline = false,
  allowSingle = false,
  searchOnly = false,
  findQuery = "",
  renderBlock,
}: {
  blocks: Block[]
  reveal?: boolean
  inline?: boolean
  allowSingle?: boolean
  searchOnly?: boolean
  findQuery?: string
  renderBlock: (b: Block, elapsed?: ReactNode, revealHistory?: boolean) => ReactNode
}) {
  const t = useT()
  const threadId = useApp((s) => s.activeId)
  const ranges = useMemo(() => blocks.flatMap((b) => b.historyWork ? [b.historyWork] : []), [blocks])
  const visible = useMemo(
    () => blocks.filter((b) => b.kind !== "tool" || hasToolRow(b.tool)),
    [blocks],
  )
  const single = allowSingle && ranges.length === 0 && visible.length === 1 && (visible[0].kind === "reasoning" || visible[0].kind === "tool")
  const hideSummary = inline || single
  const stats = workFoldStats(blocks)
  const [localOpen, setLocalOpen] = useState(false)
  const expanded = hideSummary || localOpen || Boolean(reveal)
  const loadHistory = localOpen || (inline && !searchOnly)
  const { detail, retry } = useHistoryWork(threadId, ranges, loadHistory)
  const detailBlocks = useMemo(
    () => detail && "blocks" in detail ? detail.blocks.filter((b) => !isOmittedBlock(b)) : [],
    [detail],
  )
  const historyMatch = useMemo(() => revealBlockIds(detailBlocks, findQuery)[0], [detailBlocks, findQuery])
  const rows = ranges.length === 0 ? visible : [
    ...visible.filter((b) => !b.historyWork),
    ...detailBlocks,
  ].sort((a, b) => a.seq - b.seq)

  return (
    <Disclosure
      open={expanded}
      onOpenChange={setLocalOpen}
      failed={stats.failed}
      rootTestId={single ? "single-work" : undefined}
      rootSlot={single ? "single-work" : undefined}
      className={single
        ? "relative min-w-0 pl-[var(--work-rail-pad,0px)] before:absolute before:inset-y-1 before:left-px before:border-l-[length:var(--work-rail,0px)] before:border-dashed before:border-border"
        : (inline ? undefined : "wb-thread-work")}
      testId="work-fold"
      summary={hideSummary ? null :
        <>
          <ChevronRight aria-hidden className={cn("size-3.5 shrink-0 opacity-60 transition-transform", expanded && "rotate-90")} />
          <span className={cn("min-w-0 flex-1 truncate", chromeTypeClass)}>{foldLabel(stats, t)}</span>
        </>
      }
    >
      {expanded ? (
        <div className="flex min-w-0 flex-col gap-1">
          {loadHistory && ranges.length > 0 && !detail ? (
            <p role="status" className="px-2 text-muted-foreground">{t("transcript.historyWorkLoading")}</p>
          ) : null}
          {detail && "error" in detail ? (
            <div className="flex flex-wrap items-center gap-2 px-2">
              <span role="alert">{t("transcript.historyWorkFailed")}</span>
              <Button variant="outline" size="sm" onClick={retry}>{t("transcript.historyWorkRetry")}</Button>
            </div>
          ) : null}
          {rows.map((b) => (
            <div key={b.id} className="min-w-0">{renderBlock(b, undefined, b.id === historyMatch)}</div>
          ))}
        </div>
      ) : null}
    </Disclosure>
  )
}

function foldLabel(stats: WorkFoldStats, t: Translate): string {
  const tools =
    stats.tools === 1
      ? t("transcript.workFoldTool")
      : t("transcript.workFoldTools", { n: String(stats.tools) })
  if (stats.thoughts > 0 && stats.tools > 0) {
    return t("transcript.workFoldBoth", { tools })
  }
  if (stats.tools > 0) return tools
  return t("transcript.thought")
}
