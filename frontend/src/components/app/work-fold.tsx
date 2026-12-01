import { ChevronRight, Loader2 } from "lucide-react"
import { Fragment, useMemo, useState, type ReactNode } from "react"

import { Heartbeat, type TurnActivity } from "./heartbeat"
import { SwapLine } from "@/components/app/swap-line"
import { Button } from "@/components/ui/button"
import { Disclosure } from "@/components/ui/collapsible"
import type { TranscriptModePref } from "@/lib/appearance"
import { chromeTypeClass } from "@/lib/chrome-type"
import type { Block } from "@/lib/transcript"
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

export function TurnBlockList({
  blocks,
  revealIds = EMPTY_REVEAL,
  renderBlock,
  mode,
  running = false,
  activity, completedAnswer, completedWithoutAnswer, elapsedMs, finding,
}: {
  blocks: Block[]
  revealIds?: Set<string>
  activity?: TurnActivity
  renderBlock: (b: Block, elapsed?: ReactNode) => ReactNode
  completedWithoutAnswer?: boolean
  completedAnswer?: string
  elapsedMs?: number
  finding?: boolean
  mode?: TranscriptModePref
  running?: boolean
}) {
  const stored = useApp((s) => s.transcriptMode)
  const view = mode ?? stored
  const items = useMemo(() => foldTurnItems(blocks, view), [blocks, view])
  const liveAt = liveWorkIndex(items, running)
  const planningTail = planningTailAfterAnswer(items, running)
  const liveItem = items[liveAt]
  const singleLive = liveItem?.type === "work" && liveItem.blocks.length === 1 ? liveItem.blocks[0] : undefined
  // A finished single row can still be the latest item during a quiet gap.
  // Keep its own finished state and use the standalone running indicator then.
  const activityInWork = liveAt >= 0 && (!singleLive || singleLive.streaming ||
    (singleLive.tool?.pending && singleLive.tool.name !== "generate_image") || singleLive.kind === "spawn")
  const elapsed = activity && <Heartbeat {...activity} inline />
  const t = useT()
  // Keep the reader's choice for the turn as new text splits the tool groups.
  const [liveOpen, setLiveOpen] = useState(true)
  const [historyOpen, setHistoryOpen] = useState(false)
  const answeredQuestion = (item: typeof items[number]) =>
    item.type === "block" && item.block.kind === "question" && Boolean(item.block.question?.answers)
  let end = -1
  if (view === "user") {
    if (completedAnswer) end = items.findIndex(item => item.type === "block" && item.block.id === completedAnswer)
    else if (completedWithoutAnswer) end = items.length
  }
  const isProcess = (item: typeof items[number]) =>
    item.type === "work" || item.block.kind === "answer" || answeredQuestion(item)
  const first = end > 0 ? items.findIndex(isProcess) : -1
  const expanded = historyOpen || Boolean(finding)
  const seconds = elapsedMs !== undefined && Number.isFinite(elapsedMs) && elapsedMs >= 0
    ? Math.round(elapsedMs / 1000) : undefined
  let label = t("transcript.processDetails")
  if (seconds !== undefined) {
    label = seconds < 60
      ? t("transcript.processSeconds", { n: String(seconds) })
      : t("transcript.processMinutesSeconds", { m: String(Math.floor(seconds / 60)), s: String(seconds % 60) })
  }
  const renderItem = (item: typeof items[number], i: number, inline: boolean) => {
    if (item.type === "block") {
      const { block } = item
      const message = block.kind === "user" || block.kind === "answer"
      return <div key={block.id} data-history-message={message ? block.id : undefined}>{renderBlock(block)}</div>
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
      return <div key={single.id} data-testid="single-work" data-slot="single-work" className="relative pl-[var(--work-rail-pad,0px)] before:absolute before:inset-y-1 before:left-px before:border-l-[length:var(--work-rail,0px)] before:border-dashed before:border-border">{renderBlock(single, i === liveAt && activityInWork ? elapsed : undefined)}</div>
    }
    return (
      <WorkFold
        key={item.blocks[0]?.id ?? "work"}
        blocks={item.blocks}
        reveal={item.blocks.some((b) => revealIds.has(b.id))}
        inline={inline}
        liveDisclosure={running && view === "user" && item.blocks.some(b => !b.historyWork)
          ? { open: liveOpen, setOpen: setLiveOpen } : undefined}
        elapsed={i === liveAt ? elapsed : undefined}
        running={i === liveAt}
        renderBlock={renderBlock}
      />
    )
  }
  return (
    <div className="contents">
      {items.map((item, i) => {
        const fold = i < end && isProcess(item)
        return <Fragment key={item.type === "block" ? item.block.id : item.blocks[0].id}>
          {fold && i === first && <Disclosure open={expanded} onOpenChange={setHistoryOpen} testId="turn-process"
            summary={<><ChevronRight aria-hidden className={cn("size-3.5", expanded && "rotate-90")} />{label}</>} />}
          {(!fold || expanded) && renderItem(item, i, fold)}
        </Fragment>
      })}
      {planningTail && <PlanningTail elapsed={elapsed} />}
      {activity && !planningTail && !activityInWork && <Heartbeat {...activity} />}
    </div>
  )
}

function PlanningTail({ elapsed }: { elapsed?: ReactNode }) {
  const t = useT()
  return (
    <div
      data-testid="planning-tail"
      role="status"
      className="flex w-full min-w-0 items-center gap-2 overflow-hidden rounded-md px-2 py-1 text-(length:--chrome-font-size) text-muted-foreground"
    >
      <Loader2 aria-hidden className="size-3.5 shrink-0 animate-spin" />
      <SwapLine itemKey="planning:tail" text={t("transcript.planningMoves")} active />
      {elapsed}
    </div>
  )
}

export function WorkFold({
  blocks,
  reveal,
  inline = false,
  liveDisclosure,
  elapsed,
  running = false,
  renderBlock,
}: {
  blocks: Block[]
  reveal?: boolean
  liveDisclosure?: { open: boolean; setOpen: (open: boolean) => void }
  inline?: boolean
  elapsed?: ReactNode
  running?: boolean
  renderBlock: (b: Block) => ReactNode
}) {
  const t = useT()
  const threadId = useApp((s) => s.activeId)
  const ranges = useMemo(() => blocks.flatMap((b) => b.historyWork ? [b.historyWork] : []), [blocks])
  const stats = workFoldStats(blocks)
  const frames = useMemo(
    () => workTickerFrames(blocks, running),
    [blocks, running],
  )
  const frame = frames[0]
  const live = Boolean(frame)
  const [localOpen, setLocalOpen] = useState(false)
  const expanded = inline || (liveDisclosure?.open ?? localOpen) || Boolean(reveal)
  const tickerText = frame ? formatWorkTicker(frame, t) : ""
  const { detail, retry } = useHistoryWork(threadId, ranges, expanded)
  const rows = ranges.length === 0 ? blocks : [
    ...blocks.filter((b) => !b.historyWork),
    ...(detail && "blocks" in detail ? detail.blocks.filter((b) => !isOmittedBlock(b)) : []),
  ].sort((a, b) => a.seq - b.seq)

  return (
    <Disclosure
      open={expanded}
      onOpenChange={liveDisclosure?.setOpen ?? setLocalOpen}
      failed={stats.failed}
      className={inline ? undefined : cn("wb-thread-work", live && "wb-live-work")}
      testId="work-fold"
      summary={inline ? null :
        <>
          {live ? (
            <Loader2
              aria-hidden
              className="size-3.5 shrink-0 animate-spin"
            />
          ) : (
            <ChevronRight
              aria-hidden
              className={cn(
                "size-3.5 shrink-0 opacity-60 transition-transform",
                expanded && "rotate-90",
              )}
            />
          )}
          {live && frame ? (
            <SwapLine
              itemKey={frame.id}
              text={tickerText}
              active
              className={stats.failed ? "text-destructive" : undefined}
            />
          ) : (
            <span className={cn("min-w-0 flex-1 truncate", chromeTypeClass)}>
              {foldLabel(stats, t)}
            </span>
          )}
          {live && elapsed}
          {live ? (
            <ChevronRight
              aria-hidden
              className={cn(
                "ml-auto size-3.5 shrink-0 opacity-60 transition-transform",
                expanded && "rotate-90",
              )}
            />
          ) : null}
        </>
      }
    >
      {expanded ? (
        <div className="flex flex-col gap-1">
          {ranges.length > 0 && !detail ? (
            <p role="status" className="px-2 text-muted-foreground">{t("transcript.historyWorkLoading")}</p>
          ) : null}
          {detail && "error" in detail ? (
            <div className="flex flex-wrap items-center gap-2 px-2">
              <span role="alert">{t("transcript.historyWorkFailed")}</span>
              <Button variant="outline" size="sm" onClick={retry}>{t("transcript.historyWorkRetry")}</Button>
            </div>
          ) : null}
          {rows.map((b) => (
            <div key={b.id}>{renderBlock(b)}</div>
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
