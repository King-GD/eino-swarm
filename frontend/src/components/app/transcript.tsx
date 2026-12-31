import { OCRResult } from "./ocr-result"
import { ocrLabel } from "@/lib/ocr"
import { parseSlashSubmit } from "@/lib/slash"
import { toolDisplayName } from "@/lib/i18n"
import { SpeechReadButton } from "./speech-read-button"
import { IterationLimitCard } from "./iteration-limit-card"
import { BackoffNotice } from "./backoff-notice"
import { GenerationNotice } from "./generation-notice"
import { GoalProgressNotice } from "../goal-progress-notice"
import { GoalVerificationNotice } from "./goal-verification-notice"
import {
  ArrowUpToLine,
  ChevronDown,
  CircleCheck,
  CircleAlert,
  ChevronRight,
  Loader2,
  Users,
} from "lucide-react"
import {
  memo,
  useCallback,
  useEffect,
  useLayoutEffect,
  useMemo,
  useRef,
  useState,
  type ReactNode,
} from "react"
import { AskCardView } from "@/components/app/ask-card"
import { CompactNotice } from "@/components/app/compact-notice"
import { CloudToolNotice } from "@/components/app/cloud-tool-notice"
import { isScheduleNotice, ScheduleNotice } from "@/components/app/schedule-notice"
import { MemoMarkdown } from "@/components/app/markdown"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Skeleton } from "@/components/ui/skeleton"
import { ToolResultBody } from "@/components/app/tool-result"
import { ToolRow } from "@/components/app/tool-row"
import { ReadingTranscript, Reasoning } from "@/components/app/transcript-reasoning"
import { Heartbeat } from "./heartbeat"
import { MarqueeText } from "@/components/app/marquee"
import {
  GoalSessionTurn,
  TurnFooter,
  responseClockBlockId,
} from "@/components/app/transcript-session"
import { hasTurnProcess, lastAnswerBlock } from "@/components/app/work-fold"
import { QueuedSteers } from "@/components/app/queued-steers"
import { QuotedMessageBody } from "@/components/app/quoted-message"
import { TurnNav } from "@/components/app/turn-nav"
import { CopyButton } from "@/components/app/copy-button"
import { Tooltip, TooltipContent, TooltipProvider, TooltipTrigger } from "@/components/ui/tooltip"
import { TranscriptError } from "@/components/app/transcript-error"
import { InputThumbs } from "@/components/app/input-thumbs"
import { GeneratedImageCard } from "@/components/app/generated-image-card"
import { NextStepChips } from "@/components/app/next-step-chips"
import { imageGenerationErrorKey } from "@/lib/messages-image-generation"
import { revealBlockIds } from "@/lib/find"
import { useTranscriptFollow } from "@/lib/follow-scroll"
import { useTranscriptFind } from "@/lib/use-transcript-find"
import { useHistoryWindow } from "@/lib/use-history-window"
import { TURN_NAV_MIN, resolveTurnNavItems } from "@/lib/turn-nav"
import { useTurnJump } from "@/lib/use-turn-jump"
import { cn, formatDuration } from "@/lib/utils"
import { agentRosterLabel, agentRosterText } from "@/lib/agent-label"
import { useRetryInput } from "@/lib/use-retry-input"
import { useT, type Translate } from "@/lib/use-t"
import type { AgentState, Block, Pulse, TranscriptState } from "@/lib/transcript"
import { MANAGER_ID, liveWorkers, splitQueuedSteers } from "@/lib/transcript"
import { useApp } from "@/store/app"
import { foldTurnItems, hasToolRow, isOmittedBlock, openingAnswerId } from "@/lib/work-fold"
import { turnSlices } from "@/lib/turn-boundary"
import { visibleGoalNotices } from "@/lib/goal-notice"
import { projectGatewayDelegations } from "@/lib/gateway-delegations"
import { visibleModelRequestNotices } from "@/lib/model-request-blocked"
import { bindGraphTextSource } from "@/lib/graph/corrections"
import { MessageMeta } from "@/components/app/transcript-message-meta"
import { UserMessage } from "@/components/app/transcript-user-message"

export { Reasoning } from "@/components/app/transcript-reasoning"

const EMPTY_BLOCKS: Block[] = []

function graphEvidenceBody(node: Element | null, threadId: string | undefined, block: Block) {
  bindGraphTextSource(node, threadId && block.turnId && !block.streaming && !block.quiet
    ? { threadId, turnId: block.turnId, seq: block.seq, rawText: block.text }
    : undefined)
}

function visibleGrowthState(blocks: Block[]): { count: number; key: string } {
  let count = 0
  let chars = 0
  let active = 0
  let last = ""
  const visit = (rows: Block[]) => {
    for (const b of rows) {
      if (b.quiet || isOmittedBlock(b) || (b.kind === "notice" && b.backoff?.resolvedAt)) continue
      count++
      const toolLen = (b.tool?.result?.length ?? 0) + (b.tool?.writing ?? 0)
      chars += b.text.length + toolLen
      if (b.tool?.pending || b.question?.pending || b.confirm?.pending ||
        b.cloudTool?.status === "started" || b.cloudTool?.status === "running" ||
        b.imageGeneration?.status === "running") active++
      last = `${b.id}:${b.text.length}:${b.streaming ? 1 : 0}:${typeof b.cloudTool?.status === "string" ? b.cloudTool.status : ""}:${b.imageGeneration?.status ?? ""}:${b.generation?.reason === "output_limit" ? b.generation.recovery : ""}:${b.question?.pending ?? ""}:${b.confirm?.pending ?? ""}:${b.confirm?.continued ?? ""}:${b.tool?.pending ?? ""}:${toolLen}`
      if (b.gatewayChildren?.length) visit(b.gatewayChildren)
    }
  }
  visit(blocks)
  return { count, key: `${count}:${chars}:${active}:${last}` }
}

function findAnswerIdentity(items: ReturnType<typeof foldTurnItems> | undefined, id: string | undefined) {
  if (!id) return undefined
  if (items) {
    for (let i = items.length - 1; i >= 0; i--) {
      const item = items[i]
      if (item?.type === "block" && item.block.id === id) {
        return { id: item.block.id, messageId: item.block.messageId, seq: item.block.seq, turnId: item.block.turnId }
      }
    }
  }
  return { id }
}

function liveProcessPosition(el: HTMLElement): "in" | "above" | "below" | undefined {
  const view = el.getBoundingClientRect()
  if (view.height <= 0) return undefined
  const rows = el.querySelectorAll<HTMLElement>("[data-live=true] [data-slot=process-rows]")
  if (rows.length === 0) return "below"
  let measured = false
  let above = false
  for (const row of Array.from(rows)) {
    const rect = row.getBoundingClientRect()
    if (rect.height <= 0) continue
    measured = true
    if (rect.bottom > view.top && rect.top < view.bottom) return "in"
    if (rect.bottom <= view.top) above = true
  }
  return measured ? (above ? "above" : "below") : undefined
}

function rewindHidesEdit(cut: TranscriptState["rewindCut"], seq: number): boolean {
  return Boolean(cut && seq >= cut.from && seq <= cut.through)
}

/** The middle pane: the manager's conversation, with sub-agent activity folded
 *  in where it happened. */
export function Transcript({
  state,
  loaded,
  onSelectAgent,
  onResendUser,
  onContinueFailed,
  findQuery = "",
  findIndex = 0,
  onFindCount,
  onEditQueuedSteer,
}: {
  state: TranscriptState
  loaded: boolean
  onSelectAgent: (id: string) => void
  /** Edit-and-resend from this user_message seq: the bubble below is cleared
   *  and the turn starts again at that position. */
  onResendUser?: (text: string, seq: number, removeImageIds?: string[], planningOnly?: boolean) => void | Promise<boolean>
  /** Continue the latest failed turn from the context it had when it failed. */
  onContinueFailed?: (turnId: string) => void | Promise<boolean>
  /** Pull one unread steer into the composer. The caller retracts it. */
  onEditQueuedSteer?: (text: string, seq: number) => void
  /** Live find query. Empty means the bar is closed or idle. */
  findQuery?: string
  findIndex?: number
  onFindCount?: (total: number) => void
}) {
  const t = useT()
  const [edit, setEdit] = useState<{ threadId?: string; seq: number; planningOnly?: boolean }>()
  const manager = state.agents[MANAGER_ID]
  const endRef = useRef<HTMLDivElement>(null)
  const scrollerRef = useRef<HTMLDivElement>(null)
  const blocks = useMemo(
    () => projectGatewayDelegations(visibleModelRequestNotices(visibleGoalNotices(manager?.blocks ?? EMPTY_BLOCKS))),
    [manager?.blocks],
  )
  const apiTurns = useApp((s) => s.turns)
  const collapseProcess = useApp((s) => s.transcriptMode === "user")
  const navItems = useMemo(
    () => resolveTurnNavItems(blocks, apiTurns),
    [blocks, apiTurns],
  )
  const liveTurn = state.running ? state.turns.slice().reverse().find((row) => row.status === "running")?.id : undefined
  const { body, queued } = useMemo(
    () => splitQueuedSteers(blocks, state.running, state.steerReceipts, liveTurn),
    [blocks, state.running, state.steerReceipts, liveTurn],
  )
  const groups = useMemo(() => turnSlices(body, state.turns), [body, state.turns])
  // Keep interleaved events in order while sharing the answer and process
  // across slices of the same turn.
  const splitTurns = useMemo(() => {
    const byTurn = new Map<string, Block[][]>()
    for (const group of groups) {
      if (group.afterCompletion) continue
      const slices = byTurn.get(group.turnId)
      if (slices) slices.push(group.blocks)
      else byTurn.set(group.turnId, [group.blocks])
    }
    const split = new Map<string, { answer?: string; items?: ReturnType<typeof foldTurnItems>; hasProcess?: boolean }>()
    for (const [id, slices] of byTurn) {
      if (slices.length < 2) continue
      const all = slices.flat()
      const answer = id === liveTurn ? lastAnswerBlock(all)?.id : responseClockBlockId(all)
      split.set(id, collapseProcess
        ? { answer, items: foldTurnItems(all, "user"), hasProcess: hasTurnProcess(all, answer) }
        : { answer })
    }
    return split
  }, [groups, collapseProcess, liveTurn])
  const [processOpen, setProcessOpen] = useState<Record<string, boolean>>({})
  const turnById = useMemo(
    () => new Map(state.turns.map((row) => [row.id, row])),
    [state.turns],
  )
  const liveAt = liveTurn ? groups.map((group) => group.turnId).lastIndexOf(liveTurn) : -1
  const pulseReceivedAt = useMemo(() => Date.now(), [state.pulse])
  const activity = state.running ? { pulse: state.pulse, workers: liveWorkers(state), receivedAt: pulseReceivedAt } : undefined
  const threadId = useApp((s) => s.activeId)
  const rejectedEdit = useApp((s) => s.rejectedEdit?.threadId === s.activeId ? s.rejectedEdit : undefined)
  const planning = useApp((s) => s.threads.find((row) => row.id === s.activeId)?.plan_mode)
  const currentEdit = rejectedEdit ?? (edit?.threadId === threadId ? edit : undefined)
  const restricted = currentEdit?.planningOnly
  const resendEdit = useMemo(() => {
    if (!restricted || !onResendUser) return onResendUser
    return (text: string, seq: number, removed?: string[]) => onResendUser(text, seq, removed, true)
  }, [onResendUser, restricted])
  const cancelEdit = useCallback(() => {
    setEdit(undefined)
    if (threadId && useApp.getState().rejectedEdit?.threadId === threadId) useApp.setState({ rejectedEdit: undefined })
  }, [threadId])
  const beginEdit = useCallback((seq: number) => {
    cancelEdit()
    // The planning banner can disappear without dismissing this editor.
    setEdit({ threadId, seq, planningOnly: planning })
  }, [cancelEdit, threadId, planning])
  const revealIds = useMemo(
    () => new Set(revealBlockIds(blocks, findQuery)),
    [blocks, findQuery],
  )
  const { count: blockCount, key: visibleKey } = useMemo(
    () => visibleGrowthState(body),
    [body],
  )
  const lastUserId = useMemo(() => {
    for (let i = blocks.length - 1; i >= 0; i--) {
      if (blocks[i]?.kind === "user") return blocks[i].id
    }
    return undefined
  }, [blocks])
  const growthKey = `${threadId}:${visibleKey}:${liveTurn ?? ""}`
  // Post-completion rows stay in the log but do not own a turn or its
  // answer. They may even belong to an older turn than the current one.
  let index = groups.length - 1
  while (groups[index]?.afterCompletion) index--
  const latest = groups[index]
  const latestSplit = latest && splitTurns.get(latest.turnId)
  const latestTurn = latest ? turnById.get(latest.turnId) : undefined
  const latestLive = Boolean(latest && liveTurn === latest.turnId)
  const latestItems = collapseProcess && latest
    ? (latestSplit?.items ?? foldTurnItems(latest.blocks, "user"))
    : undefined
  const latestAnswer = latestSplit ? latestSplit.answer : latest?.showFooter
    ? responseClockBlockId(latest.blocks)
    : lastAnswerBlock(latest?.blocks ?? EMPTY_BLOCKS)?.id
  const answerId = latestItems
    ? openingAnswerId(latestItems, latestAnswer, { running: latestLive, status: latestTurn?.status })
    : latestAnswer
  const trackedAnswerId = answerId ?? latestAnswer
  const answerStreaming = Boolean(
    trackedAnswerId && latestItems?.some((item) => item.type === "block" && item.block.id === trackedAnswerId && item.block.streaming),
  )
  const [heldTurns, setHeldTurns] = useState<string[]>([])
  const holdTurn = useCallback((id: string) => {
    setHeldTurns((prev) => prev.includes(id) ? prev : [...prev, id])
  }, [])
  const releaseTurn = useCallback((id: string) => {
    setHeldTurns((prev) => prev.includes(id) ? prev.filter((item) => item !== id) : prev)
  }, [])
  const liveTurnRef = useRef(liveTurn)
  liveTurnRef.current = liveTurn
  const onUserScroll = useCallback((el: HTMLElement, { atBottom, fromPinned }: { atBottom: boolean; fromPinned: boolean }) => {
    const currentLive = liveTurnRef.current
    if (atBottom || !currentLive) return
    const pos = liveProcessPosition(el)
    if (pos === "in" || (fromPinned && pos === undefined)) holdTurn(currentLive)
    else if (pos === "below") releaseTurn(currentLive)
  }, [holdTurn, releaseTurn])
  const { showJump, jumpToLatest, unpin, pinned, markProgrammaticScroll } = useTranscriptFollow({
    scrollerRef,
    loaded,
    threadId,
    growthKey,
    lastUserId,
    turnId: latest?.turnId,
    smooth: collapseProcess,
    answerId: collapseProcess ? answerId : undefined,
    answerIdentity: collapseProcess ? findAnswerIdentity(latestItems, answerId) : undefined,
    latestAnswerId: collapseProcess ? latestAnswer : undefined,
    latestAnswerIdentity: collapseProcess ? findAnswerIdentity(latestItems, latestAnswer) : undefined,
    answerStreaming: collapseProcess ? answerStreaming : undefined,
    onUserScroll,
  })
  const releaseLiveIfBelow = useCallback(() => {
    const el = scrollerRef.current
    const currentLive = liveTurnRef.current
    if (el && currentLive && liveProcessPosition(el) === "below") releaseTurn(currentLive)
  }, [releaseTurn])
  const onNavScroll = useCallback((before: number, smoothTarget?: number) => {
    markProgrammaticScroll(before, smoothTarget, releaseLiveIfBelow)
  }, [markProgrammaticScroll, releaseLiveIfBelow])
  const onReadAnswer = useCallback((scroll: () => void) => {
    const before = scrollerRef.current?.scrollTop ?? 0
    unpin()
    scroll()
    onNavScroll(before)
  }, [onNavScroll, unpin])
  const onReadThought = useCallback((turnId: string, pendingGrowth = 0) => {
    const el = scrollerRef.current
    if (!el) return
    const style = getComputedStyle(el)
    const pad = (parseFloat(style.paddingTop) || 0) + (parseFloat(style.paddingBottom) || 0)
    const inner = el.firstElementChild as HTMLElement | null
    const contentHeight = inner && inner.offsetHeight > 0 ? inner.offsetHeight + pad : el.scrollHeight
    if (el.scrollHeight <= el.clientHeight && contentHeight + pendingGrowth <= el.clientHeight) return
    unpin()
    if (liveTurnRef.current === turnId) holdTurn(turnId)
  }, [holdTurn, unpin])
  const lastLiveTurn = useRef(liveTurn)
  const isTurnHeld = (id: string) => !pinned && heldTurns.includes(id)
  useLayoutEffect(() => {
    if (pinned) {
      setHeldTurns((prev) => prev.length ? [] : prev)
    } else if (liveTurn && lastLiveTurn.current !== liveTurn) {
      releaseTurn(liveTurn)
    }
    lastLiveTurn.current = liveTurn
  }, [pinned, liveTurn, releaseTurn])
  const historyHasMore = useApp((s) => s.historyHasMore)
  const historyLoading = useApp((s) => s.historyLoading)
  const loadOlder = useApp((s) => s.loadOlder)
  const loadUntilTurn = useApp((s) => s.loadUntilTurn)
  const preempt = useApp((s) => s.preempt)
  const retractSteer = useApp((s) => s.retractSteer)
  const sentinelRef = useHistoryWindow({
    scrollerRef,
    loaded,
    hasMore: historyHasMore,
    loading: historyLoading,
    pinned,
    growthKey,
    loadOlder,
    onLayoutScroll: markProgrammaticScroll,
  })
  // After useHistoryWindow so a prepend restore cannot undo the jump.
  // blockCount + loading, not lastText: a live token must not keep
  // slamming the clicked row to the top of the pane.
  const jumpTo = useTurnJump({
    scrollerRef,
    pinned,
    growthKey: `${blockCount}:${historyLoading}`,
    threadId,
    unpin,
    onProgrammaticScroll: onNavScroll,
    loadUntilTurn,
    startId: navItems[0]?.id,
  })
  const { retryInput, retryingTurn, canRetryInput } = useRetryInput({
    enabled: Boolean(onContinueFailed),
    continueFailed: async (turnId) => (await onContinueFailed?.(turnId)) !== false,
  })

  useTranscriptFind({
    scrollerRef,
    loaded,
    threadId,
    query: findQuery,
    index: findIndex,
    onCount: onFindCount,
    unpin,
    onProgrammaticScroll: onNavScroll,
  })

  if (!loaded) {
    return (
      <div className="flex-1 space-y-4 overflow-hidden px-6 pt-8 pb-composer">
        <Skeleton className="ml-auto h-12 w-64" />
        <Skeleton className="h-4 w-40" />
        <Skeleton className="h-24 w-full max-w-2xl" />
      </div>
    )
  }

  const showLatestText = collapseProcess && t.locale === "zh"
  const renderedTurns = new Set<string>()
  return (
    <div className="relative flex min-h-0 min-w-0 flex-1">
      <TurnNav items={navItems} scrollerRef={scrollerRef} onJump={jumpTo} pinned={pinned} />
      <div
        ref={scrollerRef}
        data-testid="transcript"
        data-quote-source=""
        className={cn(
          // Hidden X: a GFM table's min-content used to stretch this flex
          // item under the side panel. Tables scroll inside .md-table.
          "wb-thread-scroll content-gutter thin-scrollbar min-h-0 min-w-0 flex-1 overflow-x-hidden overflow-y-auto [overflow-anchor:none] pt-6 pb-composer",
          navItems.length >= TURN_NAV_MIN && "wb-turn-rail",
        )}
      >
        <div className="content-column flex min-w-0 flex-col gap-1">
          {historyHasMore ? (
            <div ref={sentinelRef} data-testid="history-sentinel" className="h-4" />
          ) : null}
          {groups.map(({ turnId, blocks: turnBlocks, afterCompletion, showFooter }, i) => {
            const clockAnswerId = responseClockBlockId(turnBlocks)
            const turn = turnById.get(turnId)
            const split = afterCompletion ? undefined : splitTurns.get(turnId)
            const completedAnswer = split ? split.answer : clockAnswerId
            const finalAnswerId = !afterCompletion && turn?.status === "done" && turn.endedAt && !turn.quiet
              ? completedAnswer : undefined
            const inlineCompletion = showFooter && finalAnswerId !== undefined && clockAnswerId === finalAnswerId
            const live = collapseProcess ? !afterCompletion && liveTurn === turnId : i === liveAt
            const managed = collapseProcess && !afterCompletion && (live || (turn?.endedAt && turn.status !== "running"))
            const durationInProcess = Boolean(
              managed && !live && turn?.status === "done" && (split?.hasProcess ?? hasTurnProcess(turnBlocks, completedAnswer)),
            )
            const completion = showFooter
              ? <TurnFooter turn={turn} inline={inlineCompletion} durationInProcess={durationInProcess} />
              : undefined
            // Continuing a failed turn keeps its ID. Each new terminal event
            // starts collapsed even if the reader inspected the earlier failure.
            const choice = JSON.stringify([threadId, turnId, live ? "live" : turn?.completedSeq || turn?.endedAt])
            const turnReading = !pinned && (managed ? isTurnHeld(turnId) : true)
            const shared = managed ? {
              items: split?.items,
              standaloneActivity: i === liveAt,
              reading: turnReading && processOpen[choice] === undefined,
              open: processOpen[choice] ?? live,
              setOpen: (open: boolean) => {
                // Opening is a reading gesture. Release the live edge before
                // the rows mount, including historical details that load later.
                if (open) unpin()
                setProcessOpen((choices) => ({ ...choices, [choice]: open }))
              },
            } : undefined
            // Prepending older messages must preserve the open panel and its
            // pending detail request. Late slices still need distinct keys.
            const sliceKey = renderedTurns.has(turnId) || afterCompletion
              ? `${turnId}:${turnBlocks[0].id}` : turnId
            renderedTurns.add(turnId)
            return (
              <ReadingTranscript.Provider key={sliceKey} value={turnReading}>
              <GoalSessionTurn
                blocks={turnBlocks}
                turn={turn}
                live={live}
                shared={shared}
                activity={live ? activity : undefined}
                completedAnswer={managed && !live ? completedAnswer : inlineCompletion ? clockAnswerId : undefined}
                findQuery={findQuery}
                footer={inlineCompletion ? undefined : completion}
                renderBlock={(b, elapsed, revealHistory) => (
                  <BlockView
                    key={b.id}
                    block={b}
                    dockedQuestion={b.kind === "question"}
                    elapsed={elapsed}
                    collapseProcess={collapseProcess}
                    threadId={threadId}
                    reveal={revealHistory || revealIds.has(b.id)}
                    onReadAnswer={onReadAnswer}
                    onReadThought={(pendingGrowth) => onReadThought(turnId, pendingGrowth)}
                    finalAnswer={b.id === finalAnswerId}
                    completion={inlineCompletion && b.id === finalAnswerId ? completion : undefined}
                    revealIds={b.gatewayChildren?.length ? revealIds : undefined}
                    showClock={b.kind === "user" || b.id === clockAnswerId}
                    onSelectAgent={onSelectAgent}
                    onResendUser={currentEdit?.seq === b.seq ? resendEdit : onResendUser}
                    onRetry={b.kind === "error" && canRetryInput(b.turnId) ? () => void retryInput(b.turnId) : undefined}
                    retrying={retryingTurn === b.turnId}
                    editing={currentEdit?.seq === b.seq && !rewindHidesEdit(state.rewindCut, b.seq)}
                    editDraft={rejectedEdit?.seq === b.seq ? rejectedEdit : undefined}
                    onBeginEdit={beginEdit}
                    onCancelEdit={cancelEdit}
                  />
                )}
                revealIds={revealIds}
              />
              </ReadingTranscript.Provider>
            )
          })}
          {liveAt < 0 && activity && <Heartbeat {...activity} />}
          <QueuedSteers
            blocks={queued}
            revealIds={revealIds}
            threadId={threadId}
            onPreempt={() => void preempt()}
            onRetract={(seq) => void retractSteer(seq)}
            onEdit={onEditQueuedSteer}
          />
          <div ref={endRef} className="h-4" />
        </div>
      </div>
      {showJump ? (
        <Button
          type="button"
          variant="outline"
          size={showLatestText ? "sm" : "icon"}
          data-testid="jump-to-latest"
          aria-label={showLatestText ? undefined : t("transcript.jumpLatest")}
          className="absolute left-1/2 -translate-x-1/2 z-10 rounded-full bg-background shadow-sm motion-safe:animate-pop-in bottom-[calc(var(--composer-pad)+0.75rem)]"
          onClick={jumpToLatest}
        >
          <ChevronDown aria-hidden />
          {showLatestText && t("transcript.viewLatest")}
        </Button>
      ) : null}
    </div>
  )
}

const BlockView = memo(function TranscriptBlockView({
  block,
  dockedQuestion,
  threadId,
  reveal,
  revealIds,
  showClock,
  finalAnswer,
  completion,
  elapsed,
  onReadAnswer,
  onReadThought,
  collapseProcess,
  onSelectAgent,
  onResendUser,
  onRetry,
  retrying,
  editing,
  editDraft,
  onBeginEdit,
  onCancelEdit,
}: {
  block: Block
  dockedQuestion?: boolean
  threadId?: string
  reveal?: boolean
  revealIds?: Set<string>
  showClock?: boolean
  finalAnswer?: boolean
  completion?: ReactNode
  elapsed?: ReactNode
  onReadAnswer: (scroll: () => void) => void
  onReadThought?: (pendingGrowth: number) => void
  collapseProcess?: boolean
  onSelectAgent: (id: string) => void
  onResendUser?: (text: string, seq: number, removeImageIds?: string[]) => void
  onRetry?: () => void
  retrying?: boolean
  editing?: boolean
  editDraft?: { text: string; removeImageIds?: string[] }
  onBeginEdit?: (seq: number) => void
  onCancelEdit?: () => void
}) {
  const t = useT()
  switch (block.kind) {
    case "user":
      return (
        <UserMessage
          block={block}
          reveal={reveal}
          threadId={threadId}
          editing={editing}
          editDraft={editDraft}
          onBeginEdit={parseSlashSubmit(block.text)?.id !== "ocr" && onResendUser && onBeginEdit ? () => onBeginEdit(block.seq) : undefined}
          onCancelEdit={onCancelEdit}
          onResend={onResendUser}
        />
      )

    case "steer":
      return (
        <div className="mb-2 flex justify-end" data-testid="steer">
          <div className="flex max-w-[85%] items-start gap-2 rounded-2xl rounded-br-md border border-dashed border-border px-3 py-2 text-(length:--chrome-font-size) text-muted-foreground">
            <Badge variant="outline" className="mt-0.5 shrink-0">
              {t(block.steerConsumed ? "delivery.consumed" : "transcript.steer")}
            </Badge>
            <div className="min-w-0">
              <InputThumbs
                threadId={threadId}
                images={block.images}
                className={block.text ? "mb-1" : undefined}
              />
              {block.text ? <QuotedMessageBody text={block.text} reveal={reveal} /> : null}
            </div>
          </div>
        </div>
      )

    case "reasoning":
      return <Reasoning elapsed={elapsed} block={block} reveal={reveal} inline={collapseProcess} onRead={onReadThought} />

    case "answer":
      return <Answer block={block} threadId={threadId} showClock={showClock}
        finalAnswer={finalAnswer} completion={completion} onReadAnswer={onReadAnswer} />

    case "ocr_page":
      return block.ocr ? <OCRResult pages={block.ocr} /> : null
    case "image_generation":
      return block.imageGeneration && threadId ? <GeneratedImageCard data={block.imageGeneration} threadId={threadId} /> : null

    case "tool":
      if (!hasToolRow(block.tool)) return null
      // A pending wait is the moment a swarm looks frozen from the outside, so
      // it shows the sub-agents it is waiting on and what each is doing right
      // now rather than a bare "running…".
      if (block.tool?.name === "wait_agents" && (block.tool.pending || collapseProcess)) {
        return <WaitProgress elapsed={elapsed} block={block} onSelect={onSelectAgent} reveal={reveal} />
      }
      return <ToolRow elapsed={elapsed} block={block} reveal={reveal} defaultCollapsed={collapseProcess} />

    case "question": {
      const card = block.question
      if (!card) return null
      if (dockedQuestion && card.pending) {
        return <p className="px-2 py-1 text-(length:--chrome-font-size) text-muted-foreground">
          {t("ask.waiting")}
        </p>
      }
      return <AskCardView card={card} turnId={block.turnId} />
    }

    case "spawn":
      return <SpawnRow block={block} onSelect={onSelectAgent} />

    case "error": {
      const imageError = imageGenerationErrorKey(block.text)
      return (
        <TranscriptError
          text={imageError ? t(imageError) : ocrLabel(t.locale, block.text) ?? block.text}
          turnId={block.turnId}
          onRetry={onRetry}
          retrying={retrying}
        />
      )
    }

    case "confirm":
      return <IterationLimitCard block={block} />

    case "notice":
      if (block.goalProgress) return <GoalProgressNotice progress={block.goalProgress} t={t} />
      if (block.goalVerification) return <GoalVerificationNotice turnId={block.turnId} proof={block.goalVerification} />
      if (block.backoff?.resolvedAt) return null
      if (block.backoff) return <BackoffNotice block={block} />
      if (block.generation) return <GenerationNotice block={block} />
      if (block.gatewayChildren) {
        const lastAnswer = responseClockBlockId(block.gatewayChildren)
        return (
          <div data-testid="gateway-agent-activity" className="my-2 min-w-0 border-l-2 border-border pl-3">
            <CloudToolNotice block={block} reveal={reveal} />
            {block.gatewayChildren.map((row) => (
              <BlockView
                key={row.id}
                block={row}
                reveal={revealIds?.has(row.id)}
                revealIds={row.gatewayChildren?.length ? revealIds : undefined}
                collapseProcess={collapseProcess}
                onSelectAgent={onSelectAgent}
                onReadAnswer={onReadAnswer}
                showClock={row.id === lastAnswer}
              />
            ))}
          </div>
        )
      }
      if (block.cloudTool) return <CloudToolNotice block={block} reveal={reveal} />
      return isScheduleNotice(block) ? <ScheduleNotice block={block} /> : <CompactNotice block={block} />

    case "title":
      // Sidebar metadata. The Trace tab's Full log lists it; the chat does not.
      return null

    case "session_memory":
      // Compact/review briefing. Same Full-log-only treatment as a title.
      return null

    case "trace":
      return null

    default:
      return (
        <p className="px-2 py-1 text-xs text-muted-foreground">{block.text}</p>
      )
  }
})

function Answer({ block, threadId, showClock, finalAnswer, completion, onReadAnswer }: {
  block: Block; threadId?: string; showClock?: boolean; finalAnswer?: boolean; completion?: ReactNode; onReadAnswer: (scroll: () => void) => void
}) {
  const t = useT()
  const answerRef = useRef<HTMLDivElement>(null)
  const [longAnswer, setLongAnswer] = useState(false)
  useEffect(() => {
    const answer = answerRef.current
    const pane = answer?.closest<HTMLElement>(".wb-thread-scroll")
    if (!finalAnswer || !answer || !pane || typeof ResizeObserver === "undefined") return
    const measure = () => {
      const viewport = pane.clientHeight - parseFloat(getComputedStyle(pane).paddingBottom || "0")
      setLongAnswer(viewport > 0 && answer.offsetHeight > viewport)
    }
    const observer = new ResizeObserver(measure)
    observer.observe(answer)
    observer.observe(pane)
    return () => observer.disconnect()
  }, [finalAnswer])
  const copy =
    showClock && !block.streaming && block.text.length > 0 ? (
      <CopyButton text={block.text} size="icon-2xs" className="text-muted-foreground" />
    ) : null
  return (
    <div ref={answerRef} tabIndex={finalAnswer ? -1 : undefined} className="group/msg relative min-w-0 py-2" data-testid="assistant-message" data-slot="assistant-message" data-final-answer={finalAnswer || undefined}>
      <div className="md" ref={(node) => graphEvidenceBody(node, threadId, block)}>
        <MemoMarkdown text={block.text} streaming={block.streaming} />
      </div>
      {showClock ? (
        <MessageMeta at={block.at} timeTestId="assistant-message-time">
          {copy}
          {copy ? <SpeechReadButton id={block.id} text={block.text} /> : null}
          {finalAnswer && longAnswer ? (
            <TooltipProvider delayDuration={200}>
              <Tooltip>
                <TooltipTrigger asChild>
                  <Button type="button" variant="ghost" size="icon-2xs" aria-label={t("transcript.answerStart")} title={t("transcript.answerStart")} className="text-muted-foreground" onClick={() => {
                    onReadAnswer(() => {
                      answerRef.current?.focus({ preventScroll: true })
                      answerRef.current?.scrollIntoView({ block: "start" })
                    })
                  }}>
                    <ArrowUpToLine aria-hidden />
                  </Button>
                </TooltipTrigger>
                <TooltipContent>{t("transcript.answerStart")}</TooltipContent>
              </Tooltip>
            </TooltipProvider>
          ) : null}
          {completion}
        </MessageMeta>
      ) : null}
      {finalAnswer && block.turnId ? <NextStepChips turnId={block.turnId} /> : null}
    </div>
  )
}

function waitResultLabel(raw: string | undefined, t: Translate): string {
  try {
    if (JSON.parse(raw ?? "")?.timed_out === true) return t("transcript.waitTimeout")
  } catch {
    // Older receipts may omit the worker snapshot.
  }
  return t("transcript.waitEnded")
}

export function WaitProgress({
  elapsed,
  block,
  agents,
  pulse,
  reveal,
  onSelect,
}: {
  block: Block
  elapsed?: ReactNode
  agents?: Record<string, AgentState>
  reveal?: boolean
  pulse?: Pulse
  onSelect: (id: string) => void
}) {
  const t = useT()
  const [opened, setOpened] = useState(false)
  const expanded = opened || Boolean(reveal)
  const tool = block.tool
  const pending = Boolean(tool?.pending)
  const storedAgents = useApp((s) => s.transcript.agents)
  const storedPulse = useApp((s) => s.transcript.pulse)
  const liveAgents = agents ?? storedAgents
  const livePulse = pulse ?? storedPulse
  const ids = [...new Set(waitAgentIds(block.tool?.args ?? ""))]
  const watched = ids.map((id) => liveAgents[id]).filter(Boolean) as AgentState[]
  const completed = watched.filter((a) => a.status === "done").length
  const waiting = watched.filter((a) => a.status === "running").length
  const ages = new Map(livePulse?.agents.map((a) => [a.agentId, a.elapsedMs]))
  return (
    <div className="wb-wait-progress" data-pending={pending} data-failed={tool?.failed || undefined}>
      <button type="button" className="wb-wait-toggle" aria-expanded={expanded} onClick={() => setOpened(!expanded)}>
        {pending ? <Loader2 aria-hidden className="wb-wait-glyph motion-safe:animate-spin" />
          : tool?.failed ? <CircleAlert aria-hidden className="wb-wait-glyph" />
          : <CircleCheck aria-hidden className="wb-wait-glyph" />}
        <MarqueeText
          active={false}
          text={
            !pending ? (tool?.failed ? t("transcript.waitFailed") : waitResultLabel(tool?.result, t)) : waiting > 0
              ? t("transcript.waitingFor", {
                  n: waiting,
                  s: waiting === 1 ? "" : "s",
                })
              : t("transcript.collectingWait")
          }
        />
        {pending && watched.length > 0 ? (
          <span className="wb-wait-count">{t("transcript.waitCompleted", { done: completed, total: ids.length })}</span>
        ) : null}
        {elapsed}
        <ChevronRight aria-hidden className="wb-wait-chevron size-3.5 shrink-0" />
      </button>
      {pending ? <div className="wb-wait-rows" hidden={!expanded}>
        {watched.map((a) => {
          const label = agentRosterLabel(a.role, a.id)
          return (
            <button
              key={a.id}
              type="button"
              onClick={() => onSelect(a.id)}
              className="wb-wait-row"
            >
              <StatusDot status={a.status} />
              <span className="wb-wait-name" title={a.id}>
                {label.name}{label.tag ? <small> {label.tag}</small> : null}
              </span>
              <MarqueeText
                text={
                  a.status === "running"
                    ? toolDisplayName(a.activity, t.locale) || t("transcript.workingEllipsis")
                    : a.status === "done"
                      ? t("status.done")
                      : a.status === "failed"
                        ? t("status.failed")
                        : a.status === "cancelled"
                          ? t("status.cancelled")
                          : t("status.running")
                }
                active={a.status === "running"}
                className="text-muted-foreground"
              />
              {/* The age is the honest part of a silent row: it says the work is
                  still being done, and how long it has been going. */}
              <span className="wb-wait-age">
                {ages.has(a.id) ? formatDuration(ages.get(a.id) ?? 0) : null}
              </span>
              <ChevronRight aria-hidden className="wb-worker-open size-3.5 shrink-0" />
            </button>
          )
        })}
      </div> : expanded && tool ? (
        <ToolResultBody name={tool.name} args={tool.args} result={tool.result} failed={tool.failed} />
      ) : null}
    </div>
  )
}

/** Read the agent ids a wait_agents call is blocking on out of its raw args. */
export function waitAgentIds(args: string): string[] {
  try {
    const parsed = JSON.parse(args)
    if (Array.isArray(parsed?.agent_ids)) {
      return parsed.agent_ids.filter((x: unknown): x is string => typeof x === "string")
    }
  } catch {
    // Half-streamed args are not valid JSON yet; the roll-up fills in once the
    // call is complete, which for wait_agents is effectively immediate.
  }
  return []
}

function SpawnRow({
  block,
  agent,
  onSelect,
}: {
  block: Block
  agent?: AgentState
  onSelect: (id: string) => void
}) {
  const t = useT()
  const id = block.spawn?.agentId
  const stored = useApp((s) => (id ? s.transcript.agents[id] : undefined))
  const live = agent ?? stored
  if (!id) return null
  return (
    <button
      type="button"
      onClick={() => onSelect(id)}
      className="my-0.5 flex items-center gap-2 rounded-md px-2 py-1.5 text-left text-(length:--chrome-font-size) transition-colors hover:bg-accent/60"
    >
      <Users className="size-3.5 shrink-0 text-muted-foreground" />
      <span className="text-(length:--chrome-font-size)">
        {t("transcript.started", {
          role: agentRosterText(block.spawn?.role ?? "", id),
        })}
      </span>
      <StatusDot status={live?.status ?? "running"} />
      <MarqueeText
        text={toolDisplayName(live?.activity ?? "", t.locale)}
        active={live?.status === "running"}
        className="text-(length:--chrome-font-size) text-muted-foreground"
      />
    </button>
  )
}

export function StatusDot({ status }: { status: AgentState["status"] }) {
  const t = useT()
  const color =
    status === "running" ? "bg-running" : status === "failed" ? "bg-failed" : status === "cancelled" ? "bg-muted-foreground" : "bg-done"
  const label =
    status === "running"
      ? t("status.running")
      : status === "failed"
        ? t("status.failed")
        : status === "cancelled" ? t("status.cancelled") : t("status.done")
  return (
    <span
      aria-label={label}
      className={cn(
        // Inline spans ignore size-* and pick up the row's line box, so
        // the collapsed-folder overlay (not a flex item) paints a smear
        // instead of a 6px dot.
        "block size-1.5 shrink-0 rounded-full leading-none",
        color,
        status === "running" && "animate-breathe",
      )}
    />
  )
}
