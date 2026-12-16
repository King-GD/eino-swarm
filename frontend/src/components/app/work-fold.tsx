import { Brain, ChevronRight, CircleAlert, Cloud, Loader2, Wrench } from "lucide-react"
import { useEffect, useMemo, useState, type ReactNode } from "react"

import { ProcessRows } from "./process-rows"
import { Heartbeat, type TurnActivity } from "./heartbeat"
import { SwapLine } from "@/components/app/swap-line"
import { Button } from "@/components/ui/button"
import { Disclosure } from "@/components/ui/collapsible"
import type { TranscriptModePref } from "@/lib/appearance"
import { chromeTypeClass } from "@/lib/chrome-type"
import { matchesProcessFind, revealBlockIds } from "@/lib/find"
import { speechText } from "@/lib/speech-text"
import type { Block } from "@/lib/transcript"
import { isArmedWaitNotice, isGoalHoldNotice } from "@/lib/transcript-notices"
import { cn } from "@/lib/utils"
import { useT, type Translate } from "@/lib/use-t"
import { useHistoryWork } from "@/lib/use-history-work"
import { useApp } from "@/store/app"
import {
  activeWorkStep,
  cloudWorkSteps,
  foldTurnItems,
  formatWorkTicker,
  hasToolRow,
  isOmittedBlock,
  liveWorkIndex,
  needsHeartbeat,
  planningTailAfterAnswer,
  stepCallBlocks,
  stepHasPendingTool,
  workFoldStats,
  workTickerFrames,
  type WorkFoldStats,
  type WorkStep,
  type WorkTickerFrame,
} from "@/lib/work-fold"

const EMPTY_REVEAL = new Set<string>()

export interface SharedTurnFold {
  items?: ReturnType<typeof foldTurnItems>
  standaloneActivity?: boolean
  onInspect?: () => void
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
  renderBlock: (b: Block, activitySuffix?: ReactNode, revealHistory?: boolean) => ReactNode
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
  const live = running && shared?.standaloneActivity !== false
  const liveAt = liveWorkIndex(items, live)
  const planningTail = planningTailAfterAnswer(processItems, live)
  const liveItem = items[liveAt]
  const activitySuffix = live && activity && activity.workers > 0 && <Heartbeat {...activity} inline />
  const t = useT()
  const [historyOpen, setHistoryOpen] = useState(false)
  const turnFold = view === "user" && (running || Boolean(completedAnswer || completedWithoutAnswer))
  const isProcess = (item: typeof items[number]) =>
    item.type === "work" || (!(running && item.block.kind === "answer") && !keepOutsideProcess(item.block, completedAnswer))
  const first = turnFold ? processItems.find(isProcess) : undefined
  const anchor = first?.type === "work" ? first.blocks[0].id : first?.block.id
  const opened = shared?.open ?? historyOpen
  const needle = findQuery?.trim().toLowerCase()
  const matches = (block: Block) => Boolean(needle && matchesProcessFind(block, needle, revealIds, t.locale))
  const found = turnFold && !running && Boolean(needle && processItems.some((item) => isProcess(item) &&
    (item.type === "work" ? item.blocks.some(matches) : matches(item.block))))
  const expanded = running || opened || found
  const onlyGroup = processItems.filter((item) => item.type === "work").length === 1
  const setOpen = shared?.setOpen ?? setHistoryOpen
  const seconds = elapsedMs !== undefined && Number.isFinite(elapsedMs) && elapsedMs >= 0
    ? Math.round(elapsedMs / 1000) : undefined
  let label = t("transcript.processDetails")
  if (seconds !== undefined) {
    label = seconds < 60
      ? t("transcript.processSeconds", { n: String(seconds) })
      : t("transcript.processMinutesSeconds", { m: String(Math.floor(seconds / 60)), s: String(seconds % 60) })
  }
  let lastWorkAt = -1
  for (let i = items.length - 1; i >= 0; i--) {
    if (items[i].type === "work") { lastWorkAt = i; break }
  }
  let tailFrame: WorkTickerFrame | undefined
  const renderItem = (item: typeof items[number], itemIndex: number) => {
    if (item.type === "block") {
      const { block } = item
      const message = block.kind === "user" || block.kind === "answer"
      const commentary = view === "user" && block.kind === "answer" && !block.streaming &&
        ((!running && turnFold && isProcess(item)) || (running && itemIndex < lastWorkAt))
      return <div key={block.id} className="min-w-0" data-process-commentary={commentary ? "" : undefined} data-history-message={message ? block.id : undefined}>{renderBlock(block)}</div>
    }
    const renderSingle = (block: Block, suffix?: ReactNode) => (
      <div key={block.id} data-testid="single-work" data-slot="single-work" className="relative min-w-0 pl-[var(--work-rail-pad,0px)] before:absolute before:inset-y-1 before:left-px before:border-l-[length:var(--work-rail,0px)] before:border-dashed before:border-border">
        {renderBlock(block, suffix)}
      </div>
    )
    const visible = item.blocks.filter(block => block.kind !== "tool" || hasToolRow(block.tool))
    const hasPendingHidden = item.blocks.some(block => block.kind === "tool" && !hasToolRow(block.tool) && block.tool?.pending)
    const single = visible.length === 1 ? visible[0] : undefined
    if (single && (single.kind === "reasoning" || single.kind === "tool")) {
      const activeSingle = item === liveItem && live
      const selfLive = Boolean(single.streaming || single.tool?.pending)
      if (activeSingle && (!selfLive || hasPendingHidden)) {
        tailFrame = workTickerFrames(item.blocks, running, t.locale)[0]
      }
      return renderSingle(single, activeSingle && selfLive && !hasPendingHidden ? activitySuffix : undefined)
    }
    const deferred = single?.historyWork
    const singleDetail = deferred && deferred.tools + Number(deferred.thinking) === 1
    const steps: WorkStep[] = turnFold && expanded ? cloudWorkSteps(item.blocks) : [item]
    const singleStepBlock = (step: WorkStep) => {
      const stepVisible = step.blocks.filter(block => !block.quiet && (block.kind !== "tool" || hasToolRow(block.tool)))
      const hasPendingHidden = step.blocks.some(block => block.kind === "tool" && !hasToolRow(block.tool) && block.tool?.pending)
      return !step.note && !hasPendingHidden && stepVisible.length === 1 &&
        (stepVisible[0].kind === "reasoning" || stepVisible[0].kind === "tool")
        ? stepVisible[0]
        : undefined
    }
    const inline = turnFold && !running && steps.length === 1 && !steps[0].note && (onlyGroup || Boolean(singleDetail))
    const active = item === liveItem ? activeWorkStep(steps) : -1
    return steps.map((step, index) => {
      const only = singleStepBlock(step)
      if (only) {
        const activeOnly = index === active && live
        const selfLive = Boolean(only.streaming || only.tool?.pending)
        if (activeOnly && !selfLive) {
          tailFrame = workTickerFrames(step.blocks, running, t.locale)[0]
        }
        return renderSingle(only, activeOnly && selfLive ? activitySuffix : undefined)
      }
      const stepVisible = step.blocks.filter(block => !block.quiet && (block.kind !== "tool" || hasToolRow(block.tool)))
      const stepDeferred = stepVisible.length === 1 ? stepVisible[0].historyWork : undefined
      const stepInline = inline || (turnFold && !running && !step.note && Boolean(stepDeferred && (onlyGroup || stepDeferred.tools + Number(stepDeferred.thinking) === 1)))
      const activeStep = index === active && live
      // `continued` only merges this batch visually into the next narrated
      // one; it is not a completion receipt. A still-running call keeps its
      // live frame so an earlier batch never claims "N calls completed".
      const pendingStep = Boolean(running && stepHasPendingTool(step))
      const activeInFold = activeStep && pendingStep
      if (activeStep && !activeInFold) {
        tailFrame = workTickerFrames(step.blocks, running, t.locale)[0]
      }
      return (
        <WorkFold
          key={index === 0 ? item.key : steps[index - 1].continued ? step.note?.id : step.blocks[0].id}
          blocks={step.blocks}
          note={step.note}
          continued={step.continued}
          completed={!running}
          frame={pendingStep ? workTickerFrames(step.blocks, running, t.locale)[0] : undefined}
          activitySuffix={activeInFold ? activitySuffix : undefined}
          onInspect={shared?.onInspect}
          reveal={step.blocks.some(matches) || step.blocks.some((block) => revealIds.has(block.id))}
          inline={stepInline}
          searchOnly={stepInline && !opened}
          findQuery={findQuery}
          renderBlock={renderBlock}
        />
      )
    })
  }
  const rows: ReactNode[] = []
  for (let i = 0; i < items.length; i++) {
    const item = items[i]
    if (!turnFold || !isProcess(item)) {
      rows.push(renderItem(item, i))
      continue
    }
    const startBlock = item.type === "work" ? item.blocks[0] : item.block
    if (startBlock.id === anchor && !running) {
      rows.push(<Disclosure key="process-heading" open={expanded} onOpenChange={setOpen}
        testId="turn-process" className="wb-thread-work"
        summary={<><ChevronRight aria-hidden className={cn("size-3.5 motion-safe:transition-transform", expanded && "rotate-90")} />{label}</>} />)
    }
    const start = i
    while (i + 1 < items.length && isProcess(items[i + 1])) i++
    const key = item.type === "work" ? item.key : item.block.id
    rows.push(<ProcessRows key={key} open={expanded}>{items.slice(start, i + 1).map((entry, offset) => renderItem(entry, start + offset))}</ProcessRows>)
  }
  return <div className="contents">
    {rows}
    {tailFrame && (tailFrame.pending || tailFrame.waitingSince) && view === "user" ? (
      <LiveTail frame={tailFrame}>{activitySuffix}</LiveTail>
    ) : planningTail && view === "user" ? (
      <div data-testid="planning-tail" data-find-ignore="" className="wb-heartbeat text-xs">
        <Loader2 aria-hidden className="size-3.5 animate-spin" />
        {t("transcript.planningMoves")}{activitySuffix}
      </div>
    ) : activity && !liveItem && live && (view !== "user" || needsHeartbeat(processItems)) && <Heartbeat {...activity} />}
  </div>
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
    case "error":
    case "image_generation":
      return true
    case "answer": return block.id === visibleAnswer
    case "question": return Boolean(block.question?.pending)
    case "confirm": return Boolean(block.confirm?.pending || !block.confirm?.continued)
    case "notice": return Boolean(block.peerTask || block.generation || block.goalNoticeKind || block.goalProgress || block.scheduleFired) ||
      isArmedWaitNotice(block.text) || isGoalHoldNotice(block.text) || block.text === "Standing objective completed."
    default: return false
  }
}

function cloudCallRows(children: Block[]): Block[] {
  const rows: Block[] = []
  for (const child of children) {
    if (child.quiet || !child.cloudTool) continue
    if (child.gatewayChildren) {
      rows.push({ ...child, gatewayChildren: undefined }, ...cloudCallRows(child.gatewayChildren))
    } else {
      rows.push(child)
    }
  }
  return rows
}

export function WorkFold({
  blocks,
  note,
  continued,
  completed = false,
  frame,
  activitySuffix,
  onInspect,
  reveal,
  inline = false,
  searchOnly = false,
  findQuery = "",
  renderBlock,
}: {
  completed?: boolean
  frame?: WorkTickerFrame
  activitySuffix?: ReactNode
  onInspect?: () => void
  reveal?: boolean
  inline?: boolean
  searchOnly?: boolean
  findQuery?: string
  renderBlock: (b: Block, activitySuffix?: ReactNode, revealHistory?: boolean) => ReactNode
} & WorkStep) {
  const t = useT()
  const threadId = useApp((s) => s.activeId)
  const ranges = useMemo(() => blocks.flatMap((b) => b.historyWork ? [b.historyWork] : []), [blocks])
  const owner = note && blocks[0]
  const stats = workFoldStats(stepCallBlocks({ blocks, note }))
  if (owner && !continued && owner.cloudTool?.status === "failed") stats.failed = true
  const [localOpen, setLocalOpen] = useState(false)
  const loadHistory = localOpen || (inline && !searchOnly)
  const { detail, retry } = useHistoryWork(threadId, ranges, loadHistory)
  const detailBlocks = useMemo(
    () => detail && "blocks" in detail ? detail.blocks.filter((b) => !isOmittedBlock(b)) : [],
    [detail],
  )
  const historyMatch = useMemo(() => {
    const needle = findQuery.trim().toLowerCase()
    if (!needle || !detailBlocks.length) return
    const ids = new Set(revealBlockIds(detailBlocks, needle))
    return {
      visible: detailBlocks.some((block) => matchesProcessFind(block, needle, ids, t.locale)),
      ids,
    }
  }, [detailBlocks, findQuery, t.locale])
  const expanded = inline || localOpen || Boolean(reveal || historyMatch?.visible)
  const progress = useMemo(() => note && speechText(note.text), [note?.text])
  const stepCalls = !reveal && owner?.gatewayChildren
  const rows = ranges.length === 0 ? blocks : [
    ...blocks.filter((b) => !b.historyWork),
    ...detailBlocks,
  ].sort((a, b) => a.seq - b.seq)

  const disclosure = (
    <Disclosure
      open={expanded}
      onOpenChange={(open) => {
        if (open) onInspect?.()
        setLocalOpen(open)
      }}
      failed={stats.failed}
      summaryClassName={stats.failed && !(frame && frame.failed) ? "text-muted-foreground hover:text-foreground" : undefined}
      className={inline ? undefined : cn("wb-thread-work", frame && "wb-live-work")}
      testId="work-fold"
      summary={inline ? null :
        <>
          {!frame && (stats.tools > 0
            ? <Wrench aria-hidden className="size-3.5 shrink-0" />
            : <Brain aria-hidden className="size-3.5 shrink-0" />)}
          {frame ? <><LiveTicker frame={frame} />{activitySuffix}</> :
            <span className={cn("min-w-0 truncate", chromeTypeClass)}>{foldLabel(stats, t)}</span>}
          {stats.failed && <>
            <CircleAlert aria-hidden className="size-3.5 shrink-0 text-destructive" />
            <span className="sr-only">{t("transcript.workFailures")}</span>
          </>}
          <ChevronRight aria-hidden className={cn("size-3.5 shrink-0 opacity-60 motion-safe:transition-transform", expanded && "rotate-90")} />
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
          {(stepCalls ? [...cloudCallRows(stepCalls), ...rows.slice(1)] : rows).map((b) => (
            <div key={b.id} className="min-w-0">{renderBlock(b, undefined, historyMatch?.ids.has(b.id))}</div>
          ))}
          {completed && stepCalls && owner && note && (
            <CloudStepDetails owner={owner} note={note} renderBlock={renderBlock} />
          )}
        </div>
      ) : null}
    </Disclosure>
  )
  return <>
    {stepCalls && progress && (
      <div data-testid="cloud-progress" data-find-ignore="" className="flex min-w-0 items-start gap-2 px-2 py-1 text-muted-foreground">
        <Cloud className="mt-1 size-3.5 shrink-0" role="img" aria-label={t("transcript.cloudProgress")} />
        <p className="min-w-0 leading-relaxed whitespace-pre-wrap wrap-anywhere">{progress}</p>
      </div>
    )}
    {disclosure}
  </>
}

function CloudStepDetails({ owner, note, renderBlock }: {
  owner: Block
  note: Block
  renderBlock: (block: Block) => ReactNode
}) {
  const t = useT()
  const [open, setOpen] = useState(false)
  const gatewayChildren = open ? owner.gatewayChildren?.filter(child =>
    child.id !== note.id && (!child.cloudTool || child.gatewayChildren)) : undefined
  return (
    <Disclosure open={open} onOpenChange={setOpen} testId="cloud-step-details"
      summary={<><ChevronRight aria-hidden className={cn("size-3.5", open && "rotate-90")} />{t("transcript.cloudStepDetails")}</>}>
      {open && <div>{renderBlock({ ...owner, gatewayChildren })}</div>}
    </Disclosure>
  )
}

function LiveTicker({ frame }: { frame: WorkTickerFrame }) {
  const t = useT()
  return <SwapLine itemKey={frame.id} text={formatWorkTicker(frame, t)} active={!frame.failed} />
}

function LiveTail({ frame, children }: { frame: WorkTickerFrame; children: ReactNode }) {
  const t = useT()
  const since = Date.parse(frame.waitingSince ?? "")
  const [quietSince, setQuietSince] = useState<number>()
  useEffect(() => {
    if (!Number.isFinite(since)) return
    const remaining = Math.max(1000, Math.min(5000, since + 5000 - Date.now()))
    const timer = window.setTimeout(() => setQuietSince(since), remaining)
    return () => window.clearTimeout(timer)
  }, [since])
  if (Number.isFinite(since) && quietSince !== since) return null
  return (
    <div
      data-testid="live-activity"
      data-find-ignore=""
      className="wb-live-work flex min-w-0 items-center gap-2 px-2 py-1 text-(length:--chrome-font-size) text-muted-foreground"
    >
      <Loader2 aria-hidden className="size-3.5 shrink-0 animate-spin" />
      {quietSince === since
        ? <SwapLine itemKey="waiting" text={t("transcript.cloudWaiting")} active />
        : <LiveTicker frame={frame} />}
      {children}
    </div>
  )
}

function foldLabel(stats: WorkFoldStats, t: Translate): string {
  if (stats.tools > 0) {
    return stats.tools === 1
      ? t("transcript.workFoldTool")
      : t("transcript.workFoldTools", { n: String(stats.tools) })
  }
  return t("transcript.thought")
}
