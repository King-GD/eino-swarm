import { ChevronRight } from "lucide-react"
import { useMemo, useState, type ReactNode } from "react"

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
  open: boolean
  setOpen: (open: boolean) => void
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
  const [liveOpen, setLiveOpen] = useState(false)
  const [historyOpen, setHistoryOpen] = useState(false)
  const turnFold = view === "user" && (running || Boolean(completedAnswer || completedWithoutAnswer))
  // While running, every prose block renders outside the fold so intermediate
  // updates stay immediately readable; only thinking and tool steps collapse
  // behind a live progress toggle. Once completed, everything before the final
  // answer folds under the turn's elapsed-time summary.
  const tail = processItems.at(-1)
  const visibleAnswer = completedAnswer ?? (running && tail?.type === "block" && tail.block.kind === "answer" ? tail.block.id : undefined)
  const isProcess = (item: typeof items[number]) =>
    item.type === "work" || !keepOutsideProcess(item.block, visibleAnswer, running)
  const itemId = (item: typeof items[number]) =>
    item.type === "work" ? item.blocks[0].id : item.block.id
  let anchor: string | undefined
  if (turnFold) {
    if (running) {
      let lastAnswer = -1
      for (let idx = 0; idx < processItems.length; idx++) {
        const it = processItems[idx]!
        if (it.type === "block" && it.block.kind === "answer") lastAnswer = idx
      }
      const trailing = processItems.slice(lastAnswer + 1).find(isProcess)
      if (trailing) {
        anchor = itemId(trailing)
      } else {
        for (let idx = 0; idx < processItems.length; idx++) {
          if (!isProcess(processItems[idx]!)) continue
          anchor = itemId(processItems[idx]!)
          while (idx + 1 < processItems.length && isProcess(processItems[idx + 1]!)) idx++
        }
      }
    } else {
      const firstProcess = processItems.find(isProcess)
      anchor = firstProcess ? itemId(firstProcess) : undefined
    }
  }
  const hasProcess = Boolean(anchor)
  const opened = shared?.open ?? (running ? liveOpen : historyOpen)
  const needle = findQuery?.trim().toLowerCase()
  const found = turnFold && Boolean(needle && processItems.some((item) => isProcess(item) &&
    (item.type === "work"
      ? item.blocks.some((block) => matchesProcessFind(block, needle, revealIds, t.locale))
      : matchesProcessFind(item.block, needle, revealIds, t.locale))))
  const expanded = opened || found
  const setOpen = shared?.setOpen ?? (running ? setLiveOpen : setHistoryOpen)
  const frame = liveItem?.type === "work" ? workTickerFrames(liveItem.blocks, running, t.locale)[0] : undefined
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
      return <div key={block.id} className="min-w-0" data-history-message={message ? block.id : undefined}>{renderBlock(block)}</div>
    }
    const single = item.blocks.length === 1 ? item.blocks[0] : undefined
    // Pending registry calls have no own row; keep their activity ticker.
    if (
      single &&
      (single.kind === "reasoning" ||
        (single.kind === "tool" &&
          single.tool?.name !== "spawn_agent" &&
          single.tool?.name !== "close_agent"))
    ) {
      return <div key={single.id} data-testid="single-work" data-slot="single-work" className="relative min-w-0 pl-[var(--work-rail-pad,0px)] before:absolute before:inset-y-1 before:left-px before:border-l-[length:var(--work-rail,0px)] before:border-dashed before:border-border">{renderBlock(single)}</div>
    }
    return (
      <WorkFold
        key={item.blocks[0]?.id ?? "work"}
        blocks={item.blocks}
        reveal={item.blocks.some((b) => revealIds.has(b.id))}
        inline={inline}
        searchOnly={inline && !opened}
        findQuery={findQuery}
        renderBlock={renderBlock}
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
    const start = i
    while (i + 1 < items.length && isProcess(items[i + 1])) i++
    const run = items.slice(start, i + 1)
    const id = itemId(item)
    const hasAnswerAfter = items.slice(i + 1).some((row) => row.type === "block" && row.block.kind === "answer")
    if (running && id !== anchor && hasAnswerAfter) {
      const runBlocks = run.flatMap((row) => row.type === "work" ? row.blocks : [row.block])
      // A lone reasoning block already renders its own collapsible toggle;
      // wrapping it in WorkFold would nest "Thought" inside "Thought".
      if (runBlocks.length === 1 && runBlocks[0]!.kind === "reasoning") {
        const lone = runBlocks[0]!
        rows.push(
          <div key={id} className="min-w-0">
            {renderBlock(lone, undefined, revealIds.has(lone.id))}
          </div>,
        )
        continue
      }
      const runFound = Boolean(needle && runBlocks.some((b) => matchesProcessFind(b, needle, revealIds, t.locale)))
      rows.push(
        <WorkFold
          key={id}
          blocks={runBlocks}
          reveal={runFound || runBlocks.some((b) => revealIds.has(b.id))}
          findQuery={findQuery}
          renderBlock={renderBlock}
        />,
      )
      continue
    }
    if (id === anchor) {
      rows.push(<Disclosure key="process-heading" open={expanded} onOpenChange={setOpen}
        testId={running ? "work-fold" : "turn-process"} className={running ? "wb-thread-work wb-live-work" : "wb-thread-work"}
        summary={running ? <>
          <ChevronRight aria-hidden className={cn("size-3.5 shrink-0 opacity-60 motion-safe:transition-transform", expanded && "rotate-90")} />
          <SwapLine itemKey={frame?.id ?? "process"} text={frame ? formatWorkTicker(frame, t) : t(planningTail ? "transcript.planningMoves" : "transcript.processDetails")} active />
        </> : <><ChevronRight aria-hidden className={cn("size-3.5 motion-safe:transition-transform", expanded && "rotate-90")} />{label}</>} />)
    }
    rows.push(<ProcessRows key={id} open={expanded} scrollable={running}>{run.map((row) => renderItem(row, true))}</ProcessRows>)
  }
  return <div className="contents">
    {rows}
    {activity && !hasProcess && shared?.standaloneActivity !== false && <Heartbeat {...activity} />}
  </div>
}

// Only conversation content and controls that need the reader stay outside.
// A gateway delegation and all of its children are one execution record.
export function hasTurnProcess(blocks: Block[], visibleAnswer?: string): boolean {
  return blocks.some((block) => !isOmittedBlock(block) && !keepOutsideProcess(block, visibleAnswer))
}

function keepOutsideProcess(block: Block, visibleAnswer?: string, running = false) {
  switch (block.kind) {
    case "user":
    case "steer":
    case "error":
    case "image_generation":
      return true
    case "answer": return running || block.id === visibleAnswer
    case "question": return Boolean(block.question?.pending)
    case "confirm": return Boolean(block.confirm?.pending || !block.confirm?.continued)
    case "notice": return Boolean(block.generation || block.goalNoticeKind || block.scheduleFired) ||
      isArmedWaitNotice(block.text) || isGoalHoldNotice(block.text) || block.text === "Standing objective completed."
    default: return false
  }
}

export function WorkFold({
  blocks,
  reveal,
  inline = false,
  searchOnly = false,
  findQuery = "",
  renderBlock,
}: {
  blocks: Block[]
  reveal?: boolean
  inline?: boolean
  searchOnly?: boolean
  findQuery?: string
  renderBlock: (b: Block, elapsed?: ReactNode, revealHistory?: boolean) => ReactNode
}) {
  const t = useT()
  const threadId = useApp((s) => s.activeId)
  const ranges = useMemo(() => blocks.flatMap((b) => b.historyWork ? [b.historyWork] : []), [blocks])
  const stats = workFoldStats(blocks)
  const [localOpen, setLocalOpen] = useState(false)
  const expanded = inline || localOpen || Boolean(reveal)
  const loadHistory = localOpen || (inline && !searchOnly)
  const { detail, retry } = useHistoryWork(threadId, ranges, loadHistory)
  const detailBlocks = useMemo(
    () => detail && "blocks" in detail ? detail.blocks.filter((b) => !isOmittedBlock(b)) : [],
    [detail],
  )
  const historyMatch = useMemo(() => revealBlockIds(detailBlocks, findQuery)[0], [detailBlocks, findQuery])
  const rows = ranges.length === 0 ? blocks : [
    ...blocks.filter((b) => !b.historyWork),
    ...detailBlocks,
  ].sort((a, b) => a.seq - b.seq)

  return (
    <Disclosure
      open={expanded}
      onOpenChange={setLocalOpen}
      failed={stats.failed}
      className={inline ? undefined : "wb-thread-work"}
      testId="work-fold"
      summary={inline ? null :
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
