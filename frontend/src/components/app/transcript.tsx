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
  Pencil,
  Users,
} from "lucide-react"
import {
  Children,
  memo,
  useCallback,
  useEffect,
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
import { bindGraphTextSource } from "@/lib/graph/corrections"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Skeleton } from "@/components/ui/skeleton"
import { ToolResultBody } from "@/components/app/tool-result"
import { ToolRow } from "@/components/app/tool-row"
import { Reasoning } from "@/components/app/transcript-reasoning"
import { Heartbeat } from "./heartbeat"
import { MarqueeText } from "@/components/app/marquee"
import {
  GoalSessionTurn,
  TurnFooter,
  responseClockBlockId,
} from "@/components/app/transcript-session"
import { hasTurnProcess } from "@/components/app/work-fold"
import { QueuedSteers } from "@/components/app/queued-steers"
import { QuotedMessageBody, QuotedMessageChip, QuoteSnippet } from "@/components/app/quoted-message"
import { TurnNav } from "@/components/app/turn-nav"
import { CopyButton } from "@/components/app/copy-button"
import { TranscriptError } from "@/components/app/transcript-error"
import { InputThumbs } from "@/components/app/input-thumbs"
import { GeneratedImageCard } from "@/components/app/generated-image-card"
import { NextStepChips } from "@/components/app/next-step-chips"
import { imageGenerationErrorKey } from "@/lib/messages-image-generation"
import { matchesProcessFind, revealBlockIds } from "@/lib/find"
import { useTranscriptFollow } from "@/lib/follow-scroll"
import { useTranscriptFind } from "@/lib/use-transcript-find"
import { useHistoryWindow } from "@/lib/use-history-window"
import { TURN_NAV_MIN, resolveTurnNavItems } from "@/lib/turn-nav"
import { useTurnJump } from "@/lib/use-turn-jump"
import { cn, formatDuration, formatMessageTime } from "@/lib/utils"
import { contentTypeClass } from "@/lib/chrome-type"
import { afterImeSettles, enterSendsMessage } from "@/lib/ime"
import { displayQuotedText, formatQuotedMessage, parseQuotedMessage, quotedBodyOffset } from "@/lib/quote"
import { agentRosterLabel, agentRosterText } from "@/lib/agent-label"
import { useRetryInput } from "@/lib/use-retry-input"
import { useT, type Translate } from "@/lib/use-t"
import { Textarea } from "@/components/ui/textarea"
import type { AgentState, Block, Pulse, TranscriptState } from "@/lib/transcript"
import { MANAGER_ID, liveWorkers, splitQueuedSteers } from "@/lib/transcript"
import { useApp } from "@/store/app"
import { foldTurnItems, hasToolRow } from "@/lib/work-fold"
import { turnSlices } from "@/lib/turn-boundary"
import { visibleGoalNotices } from "@/lib/goal-notice"
import { projectGatewayDelegations } from "@/lib/gateway-delegations"
import { visibleModelRequestNotices } from "@/lib/model-request-blocked"

export { Reasoning } from "@/components/app/transcript-reasoning"

const EMPTY_BLOCKS: Block[] = []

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
      const answer = responseClockBlockId(all)
      split.set(id, collapseProcess
        ? { answer, items: foldTurnItems(all, "user"), hasProcess: hasTurnProcess(all, answer) }
        : { answer })
    }
    return split
  }, [groups, collapseProcess])
  const [processOpen, setProcessOpen] = useState<Record<string, boolean>>({})
  const turnById = useMemo(
    () => new Map(state.turns.map((row) => [row.id, row])),
    [state.turns],
  )
  const liveAt = liveTurn ? groups.map((group) => group.turnId).lastIndexOf(liveTurn) : -1
  const pulseReceivedAt = useMemo(() => Date.now(), [state.pulse])
  const activity = state.running ? { pulse: state.pulse, workers: liveWorkers(state), receivedAt: pulseReceivedAt } : undefined
  const findNeedle = findQuery.trim().toLowerCase()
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
  const blockCount = manager?.blocks.length ?? 0
  const lastText = manager?.blocks.at(-1)?.text.length ?? 0
  const lastUserId = useMemo(() => {
    for (let i = blocks.length - 1; i >= 0; i--) {
      if (blocks[i]?.kind === "user") return blocks[i].id
    }
    return undefined
  }, [blocks])
  const growthKey = `${threadId}:${blockCount}:${lastText}`
  const { showJump, jumpToLatest, unpin, pinned } = useTranscriptFollow({
    scrollerRef,
    loaded,
    threadId,
    growthKey,
    lastUserId,
  })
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
    loadUntilTurn,
    startId: navItems[0]?.id,
  })
  const { retryInput, retryingTurn, canRetryInput } = useRetryInput({
    enabled: Boolean(onContinueFailed),
    continueFailed: async (turnId) => (await onContinueFailed?.(turnId)) !== false,
  })

  useTranscriptFind({ scrollerRef, loaded, threadId, query: findQuery, index: findIndex, onCount: onFindCount, unpin })

  if (!loaded) {
    return (
      <div className="flex-1 space-y-4 overflow-hidden px-6 pt-8 pb-composer">
        <Skeleton className="ml-auto h-12 w-64" />
        <Skeleton className="h-4 w-40" />
        <Skeleton className="h-24 w-full max-w-2xl" />
      </div>
    )
  }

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
            const shared = managed ? {
              items: split?.items,
              standaloneActivity: i === liveAt,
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
              <GoalSessionTurn
                key={sliceKey}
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
                    questionDisplay={b.kind === "question" ? (live ? "live" : "history") : undefined}
                    elapsed={elapsed}
                    collapseProcess={collapseProcess}
                    threadId={threadId}
                    reveal={revealHistory || revealIds.has(b.id) || (
                      live && b.kind === "question" && b.question?.answers !== undefined &&
                      findNeedle !== "" && matchesProcessFind(b, findNeedle, revealIds, t.locale)
                    )}
                    onReadAnswer={unpin}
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
          size="icon"
          data-testid="jump-to-latest"
          aria-label={t("transcript.jumpLatest")}
          className="absolute left-1/2 -translate-x-1/2 z-10 rounded-full bg-background shadow-sm motion-safe:animate-pop-in bottom-[calc(var(--composer-pad)+0.75rem)]"
          onClick={jumpToLatest}
        >
          <ChevronDown />
        </Button>
      ) : null}
    </div>
  )
}

const BlockView = memo(function TranscriptBlockView({
  block,
  questionDisplay,
  threadId,
  reveal,
  revealIds,
  showClock,
  finalAnswer,
  completion,
  elapsed,
  onReadAnswer,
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
  questionDisplay?: "live" | "history"
  threadId?: string
  reveal?: boolean
  revealIds?: Set<string>
  showClock?: boolean
  finalAnswer?: boolean
  completion?: ReactNode
  elapsed?: ReactNode
  onReadAnswer: () => void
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
          onBeginEdit={onResendUser && onBeginEdit ? () => onBeginEdit(block.seq) : undefined}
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
      return <Reasoning elapsed={elapsed} block={block} reveal={reveal} defaultCollapsed={collapseProcess} />

    case "answer":
      return <Answer block={block} threadId={threadId} showClock={showClock}
        finalAnswer={finalAnswer} completion={completion} onReadAnswer={onReadAnswer} />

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
      if ((questionDisplay && card.pending) || (questionDisplay === "live" && card.answers && !reveal)) {
        return <p className="px-2 py-1 text-(length:--chrome-font-size) text-muted-foreground">
          {t(card.pending ? "ask.waiting" : "ask.answered")}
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
          text={imageError ? t(imageError) : block.text}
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

/** Clock + actions sit under the request and the last finished answer.
 *  Height is reserved; pointers fade the ink in. Touch keeps it up.
 *  Named `/msg` because Disclosure already owns `group`. */
const MESSAGE_META_CLASS =
  "mt-0.5 flex h-5 shrink-0 items-center gap-0 overflow-hidden whitespace-nowrap text-[10px] leading-none text-muted-foreground pointer-events-none opacity-0 transition-opacity group-hover/msg:pointer-events-auto group-hover/msg:opacity-100 group-focus-within/msg:pointer-events-auto group-focus-within/msg:opacity-100 [@media(hover:none)]:pointer-events-auto [@media(hover:none)]:opacity-100"

function MessageMeta({
  at,
  timeTestId,
  timeFirst,
  children,
}: {
  at: string
  timeTestId: string
  timeFirst?: boolean
  children?: ReactNode
}) {
  const stamped = formatMessageTime(at)
  const stamp = stamped ? (
    <time
      data-testid={timeTestId} data-slot="message-time"
      dateTime={at}
      title={at}
      className="px-0.5 tabular-nums"
    >
      {stamped}
    </time>
  ) : null
  // Two `{cond ? node : null}` children are an array of nulls, which is
  // truthy. Children.toArray drops those so an empty row does not mount.
  const hasActions = Children.toArray(children).length > 0
  if (!stamp && !hasActions) return null
  return (
    <div data-testid="message-meta" data-slot="message-meta" data-find-ignore="" className={MESSAGE_META_CLASS}>
      {timeFirst ? stamp : null}
      {children}
      {timeFirst ? null : stamp}
    </div>
  )
}

function graphEvidenceBody(node: Element | null, threadId: string | undefined, block: Block, display?: { text: string; start: number }) {
  bindGraphTextSource(node, threadId && block.turnId && !block.streaming && !block.quiet
    ? { threadId, turnId: block.turnId, seq: block.seq, rawText: block.text, displayText: display?.text, displayStart: display?.start }
    : undefined)
}

function Answer({ block, threadId, showClock, finalAnswer, completion, onReadAnswer }: {
  block: Block; threadId?: string; showClock?: boolean; finalAnswer?: boolean; completion?: ReactNode; onReadAnswer: () => void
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
            <Button type="button" variant="ghost" size="sm" onClick={() => {
              onReadAnswer()
              answerRef.current?.focus({ preventScroll: true })
              answerRef.current?.scrollIntoView({ block: "start" })
            }}>
              <ArrowUpToLine aria-hidden />{t("transcript.answerStart")}
            </Button>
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

function UserMessage({
  block,
  reveal,
  threadId,
  editing,
  editDraft,
  onBeginEdit,
  onCancelEdit,
  onResend,
}: {
  block: Block
  reveal?: boolean
  threadId?: string
  editing?: boolean
  editDraft?: { text: string; removeImageIds?: string[] }
  onBeginEdit?: () => void
  onCancelEdit?: () => void
  onResend?: (text: string, seq: number, removeImageIds?: string[]) => void
}) {
  const t = useT()
  const quoted = parseQuotedMessage(block.text)
  const [draft, setDraft] = useState(
    quoted.quotes.length > 0 ? quoted.body : block.text,
  )
  const [removed, setRemoved] = useState<string[]>([])
  const images = block.images?.filter((image) => !removed.includes(image.id))
  const composingRef = useRef(false)
  const cancelIme = useRef<(() => void) | null>(null)
  useEffect(() => {
    if (!editing) return
    setRemoved(editDraft?.removeImageIds ?? [])
    const text = editDraft?.text ?? block.text
    const next = parseQuotedMessage(text)
    setDraft(next.quotes.length > 0 ? next.body : text)
  }, [editing, editDraft, block.text])
  useEffect(() => () => cancelIme.current?.(), [])

  const submit = () => {
    const next = parseQuotedMessage(block.text)
    const payload =
      next.quotes.length > 0 ? formatQuotedMessage(next.quotes, draft) : draft
    if (!payload.trim() && !images?.length) return
    onCancelEdit?.()
    if (removed.length) onResend?.(payload, block.seq, removed)
    else onResend?.(payload, block.seq)
  }

  return (
    <div className="mb-2 mt-6 flex w-full min-w-0 justify-end first:mt-0" data-turn-nav={block.turnId}>
      <div className="group/msg flex min-w-0 max-w-[85%] flex-col items-end">
        {editing ? (
          <div
            data-testid="user-message-editor"
            className="w-[min(100%,28rem)] rounded-2xl border border-border bg-secondary px-3 py-2"
          >
            <InputThumbs
              threadId={threadId}
              images={images}
              onRemove={(id) => setRemoved((ids) => [...ids, id])}
              className={draft || quoted.quotes.length > 0 ? "mb-2" : undefined}
            />
            {quoted.quotes.length > 0 ? (
              <ul className="mb-2 flex flex-col gap-1.5">
                {quoted.quotes.map((q, i) => (
                  <li key={`${i}-${q.text.slice(0, 24)}`}>
                    <QuoteSnippet index={i} text={q.text} note={q.note} />
                  </li>
                ))}
              </ul>
            ) : null}
            <Textarea
              autoFocus
              data-edit-draft="true"
              aria-label={t("transcript.editMessage")}
              value={draft}
              rows={4}
              className={cn(
                contentTypeClass,
                "min-h-18 border-0 bg-transparent px-1 py-1 text-secondary-foreground shadow-none focus-visible:ring-0",
              )}
              onChange={(e) => setDraft(e.target.value)}
              onCompositionStart={() => {
                cancelIme.current?.()
                composingRef.current = true
              }}
              onCompositionEnd={() => {
                cancelIme.current?.()
                cancelIme.current = afterImeSettles(() => {
                  composingRef.current = false
                  cancelIme.current = null
                })
              }}
              onKeyDown={(e) => {
                if (e.key === "Escape") {
                  e.preventDefault()
                  onCancelEdit?.()
                  return
                }
                if (!enterSendsMessage(e.nativeEvent, composingRef.current)) return
                e.preventDefault()
                submit()
              }}
            />
            <div className="mt-2 flex justify-end gap-2">
              <Button type="button" variant="outline" size="sm" onClick={onCancelEdit}>
                {t("transcript.cancelEdit")}
              </Button>
              <Button
                type="button"
                size="sm"
                disabled={
                  !draft.trim() &&
                  quoted.quotes.length === 0 &&
                  !images?.length
                }
                onClick={submit}
              >
                {t("transcript.resend")}
              </Button>
            </div>
          </div>
        ) : (
          <>
            {quoted.quotes.length > 0 ? (
              <div data-testid="user-message" className="flex min-w-0 max-w-full flex-col items-end gap-1.5">
                <QuotedMessageChip quotes={quoted.quotes} align="right" reveal={reveal} />
                {quoted.body || (block.images && block.images.length > 0) ? (
                  <div className={cn(contentTypeClass, "wb-user-message min-w-0 max-w-full rounded-2xl rounded-br-md px-4 py-2.5")}>
                    <InputThumbs threadId={threadId} images={block.images} className={quoted.body ? "mb-2" : undefined} />
                    {quoted.body ? <div ref={(node) => {
                      const start = quotedBodyOffset(block.text)
                      graphEvidenceBody(node, threadId, block, start === undefined ? undefined : { text: quoted.body, start })
                    }} className="md wrap-anywhere [&_p]:whitespace-pre-wrap"><MemoMarkdown text={quoted.body} /></div> : null}
                  </div>
                ) : null}
              </div>
            ) : (
              <div
                data-testid="user-message"
                className={cn(
                  contentTypeClass,
                  "wb-user-message min-w-0 max-w-full rounded-2xl rounded-br-md px-4 py-2.5",
                )}
              >
                <InputThumbs
                  threadId={threadId}
                  images={block.images}
                  className={block.text ? "mb-2" : undefined}
                />
                {block.text ? <div ref={(node) => graphEvidenceBody(node, threadId, block)}><QuotedMessageBody text={block.text} /></div> : null}
              </div>
            )}
            <MessageMeta at={block.at} timeTestId="user-message-time" timeFirst>
              {block.text ? (
                <CopyButton
                  text={displayQuotedText(block.text)}
                  aria-label={t("transcript.copyMessage")}
                  size="icon-2xs"
                  className="text-muted-foreground"
                />
              ) : null}
              {onBeginEdit && block.seq > 0 ? (
                <Button
                  type="button"
                  variant="ghost"
                  size="icon-2xs"
                  aria-label={t("transcript.editMessage")}
                  title={t("transcript.editMessage")}
                  className="text-muted-foreground"
                  onClick={onBeginEdit}
                >
                  <Pencil className="size-3" />
                </Button>
              ) : null}
            </MessageMeta>
          </>
        )}
      </div>
    </div>
  )
}
