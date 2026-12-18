import { scheduledResultNotice } from "../../../frontend/src/lib/scheduled-result-notice"
import { BackoffNotice } from "./backoff-notice"
import { GenerationNotice, ModelRequestBlockedNotice } from "./generation-notice"
import { IterationLimitCard } from "./iteration-limit-card"
import { useCallback, useEffect, useRef, useState } from "react"
import { ChevronRight, Loader2, MessageSquareText, Pencil, RotateCcw } from "lucide-react"
import { Button } from "@/components/ui/button"

import { GoalProgressNotice } from "../../../frontend/src/components/goal-progress-notice"
import { PeerMessage } from "../../../frontend/src/lib/static-markdown"
import { PhoneMarkdown } from "@/components/markdown"
import { PhoneThought } from "@/components/thought"
import { installAndroidBack } from "@/lib/android-back"
import { getLocale, localizeModelFailure, t } from "@/lib/i18n"
import { continuePauseTarget, type ContinuePauseDecision } from "@/lib/iteration-limit"
import { parseQuotedMessage } from "@/lib/quote"
import {
  foldPhoneItems,
  formatPhoneTicker,
  gatewayAgentRows,
  phonePlanningTail,
  phoneWorkTicker,
  type CompactBlock,
} from "@/lib/transcript"
import { PROJECT_TOPIC_TOOL, scheduleToolNotice } from "@/lib/inbox-preview"
import {
  dropPackedJson,
  jsonPreview,
  looksPacked,
  rosterCounts,
  rosterLines,
  type RosterCounts,
} from "@/lib/tool-preview"
import { cn } from "@/lib/cn"
import { SpeechActions } from "./speech-actions"
import { GeneratedImageResult } from "./generated-image-result"
import { TranscriptImage, type TranscriptImageOwner } from "./transcript-image"
import { HistoryInputEditor } from "./history-input-editor"
import { readGeneratedImage } from "@/lib/remote-files"
import type { RemoteLink } from "@/lib/link"
import type { HistoryWork } from "@/lib/rpc"
import { LazyHistoryWork } from "@/components/lazy-history-work"
import { gatewayImageCode } from "@/lib/paired-image-generation"
import { MarqueeText } from "../../../frontend/src/components/app/marquee"
import { bindGraphTextSource } from "../../../frontend/src/lib/graph/corrections"
import { cloudToolArguments } from "../../../frontend/src/lib/cloud-tool-arguments"
import { isModelRequestBlocked, visibleModelRequestNotices } from "../../../frontend/src/lib/model-request-blocked"
import { isOutputBudgetError } from "../../../frontend/src/lib/output-budget"
import { CompletionLimitEditor } from "./completion-limit-editor"
import { GoalVerificationReceipt } from "./goal-verification-receipt"

export function renderBlock(b: CompactBlock, imageOwner?: TranscriptImageOwner, providerId?: string, thoughtPreview?: string, hostLink?: RemoteLink | null) {
  const graphSource = b.streaming || b.graphSource?.rawText !== b.text ? undefined : b.graphSource
  if (b.kind === "turn_end") {
    const at = new Date(b.text)
    const valid = Number.isFinite(at.getTime())
    return (
      <div data-testid="turn-boundary" className="mt-3 flex items-center justify-end border-t border-border pt-2 text-[11px] text-muted-foreground">
        {valid ? <time dateTime={b.text} className="tabular-nums">{at.toLocaleString(getLocale() === "zh" ? "zh-CN" : "en-US", {
          year: "numeric", month: "short", day: "numeric", hour: "2-digit", minute: "2-digit", second: "2-digit",
        })}</time> : null}
      </div>
    )
  }
  if (b.kind === "user" || b.kind === "steer") {
    const text = dropPackedJson(b.text)
    const images = imageOwner ? b.imageIDs : undefined
    const steer = b.kind === "steer"
    if (!text && !b.hasImages && !images?.length) return null
    const parsed = text ? parseQuotedMessage(text) : { quotes: [], body: "" }
    if (parsed.quotes.length > 0) {
      const hasBody = Boolean(parsed.body)
      const hasImages = Boolean((imageOwner && images?.length) || b.hasImages)
      return (
        <div data-quote-text="" ref={(node) => bindGraphTextSource(node, graphSource)} className="ml-auto flex w-fit min-w-0 max-w-[85%] flex-col items-end gap-1.5">
          <QuotedPhoneChip quotes={parsed.quotes} />
          {hasBody || hasImages || (steer && b.pending !== undefined) ? (
            <div className={cn("w-fit min-w-0 max-w-full wrap-break-word rounded-2xl px-3 py-2 text-sm",
              steer ? "bg-accent" : "bg-secondary text-secondary-foreground")}>
              {imageOwner && images?.length ? (
                <div className={cn("flex flex-col gap-2", hasBody && "mb-2")}>
                  {images.map(id => <TranscriptImage key={id} id={id} owner={imageOwner} />)}
                </div>
              ) : b.hasImages ? (
                <p className="mt-1 text-xs text-muted-foreground">{t("thread.image")}</p>
              ) : null}
              {hasBody ? <PhoneMarkdown text={parsed.body} /> : null}
              {steer && b.pending !== undefined ? <p className="mt-1 text-xs text-muted-foreground">{t(b.pending ? "delivery.pending" : "delivery.consumed")}</p> : null}
            </div>
          ) : null}
        </div>
      )
    }
    return (
      // A bubble as wide as the screen for three words reads as a banner.
      // What you said hugs its own text and sits on the side you typed from.
      <div data-quote-text="" ref={(node) => bindGraphTextSource(node, graphSource)} className={cn("ml-auto w-fit min-w-0 max-w-[85%] wrap-break-word rounded-2xl px-3 py-2 text-sm",
        steer ? "bg-accent" : "bg-secondary text-secondary-foreground")}>
        {imageOwner && images?.length ? (
          <div className={cn("flex flex-col gap-2", text && "mb-2")}>
            {images.map(id => <TranscriptImage key={id} id={id} owner={imageOwner} />)}
          </div>
        ) : b.hasImages ? (
          <p className="mt-1 text-xs text-muted-foreground">{t("thread.image")}</p>
        ) : null}
        {text ? <PhoneMarkdown text={text} /> : null}
        {steer && b.pending !== undefined ? <p className="mt-1 text-xs text-muted-foreground">{t(b.pending ? "delivery.pending" : "delivery.consumed")}</p> : null}
      </div>
    )
  }
  if (b.kind === "answer") {
    const text = dropPackedJson(b.text)
    if (!text) return null
    return (
      <div data-quote-text="" ref={(node) => bindGraphTextSource(node, graphSource)} className={cn("mr-4 min-w-0 wrap-break-word text-sm leading-snug", b.streaming && "opacity-90")}>
        <PhoneMarkdown text={text} streaming={b.streaming} />
        {!b.streaming ? <SpeechActions id={b.id} text={text} providerId={providerId} /> : null}
      </div>
    )
  }
  if (b.kind === "reasoning") {
    const text = dropPackedJson(b.text)
    if (!text) return null
    return <PhoneThought text={text} preview={thoughtPreview} />
  }
  if (b.kind === "tool") {
    if (b.gatewayAgent) return <GatewayAgentActivity block={b} providerId={providerId} />
    if (b.gatewayActivity) return <ToolChip block={b} />
    if (b.toolName === "close_agent" || (b.toolName === "generate_image" && !b.failed && !b.text.includes('"ok":false'))) return null
    const notice = scheduleToolNotice(b.toolName || "", b.args || b.text)
    if (notice !== undefined) {
      if (!notice) return null
      return <p className="text-[11px] text-muted-foreground">{localizeNotice(notice)}</p>
    }
    return <ToolChip block={b} />
  }
  if (b.kind === "spawn") {
    return null
  }
  if (b.kind === "error" || (b.kind === "finish" && b.failed)) {
    if (isModelRequestBlocked(b.text)) return <ModelRequestBlockedNotice />
    return (
      <div>
        <p className="text-sm text-destructive">{localizeNotice(b.text)}</p>
        {hostLink && isOutputBudgetError(b.text) ? <CompletionLimitEditor link={hostLink} /> : null}
      </div>
    )
  }
  if (b.kind === "finish" && b.cancelled) {
    return <p className="text-[11px] text-muted-foreground">{b.text || t("thread.agent.cancelled")}</p>
  }
  if (b.kind === "notice") {
    if (b.goalProgress) return <GoalProgressNotice progress={b.goalProgress} t={t} />
    if (b.peerTask) return <PeerMessage source={t("notice.peerTask", { id: b.peerTask.threadId ?? "", text: "" })} body={b.peerTask.body} />
    if (b.planMarkdown) return <PhoneMarkdown text={b.text} className="wrap-anywhere" />
    if (b.backoff?.recovered || b.backoff?.resolvedAt) return null
    if (b.generation) return <GenerationNotice block={b} hostLink={hostLink} />
    if (b.backoff) return <BackoffNotice block={b} text={localizeNotice(b.text)} />
    const text = localizeNotice(b.text)
    if (!text) return null
    if (b.goalVerification && b.turnId && b.sourceSeq) {
      return <GoalVerificationReceipt text={text} proof={b.goalVerification} turnId={b.turnId} completionSeq={b.sourceSeq} owner={imageOwner} />
    }
    return <p className="text-[11px] text-muted-foreground">{text}</p>
  }
  return null
}

function GatewayAgentActivity({ block, providerId }: { block: CompactBlock; providerId?: string }) {
  return (
    <section data-testid="gateway-agent" className="my-1 flex min-w-0 flex-col gap-2 rounded-lg border border-border px-3 py-2">
      <ToolChip block={block} />
      {gatewayAgentRows(block).map((row) => <div key={row.id}>{renderBlock(row, undefined, providerId)}</div>)}
    </section>
  )
}

function QuotedPhoneChip({ quotes }: { quotes: { text: string; note?: string }[] }) {
  const [open, setOpen] = useState(false)
  const [place, setPlace] = useState<"above" | "below">("above")
  const rootRef = useRef<HTMLDivElement>(null)
  const label = quotes.length === 1 ? t("quote.chipOne") : t("quote.chipMany", { n: quotes.length })

  useEffect(() => {
    if (!open) return
    if (rootRef.current) {
      const top = rootRef.current.getBoundingClientRect().top
      setPlace(top > 0 && top < 220 ? "below" : "above")
    }
    const onPointerDown = (event: MouseEvent) => {
      if (rootRef.current?.contains(event.target as Node | null)) return
      setOpen(false)
    }
    document.addEventListener("mousedown", onPointerDown)
    const releaseBack = installAndroidBack(() => {
      setOpen(false)
      return true
    })
    return () => {
      document.removeEventListener("mousedown", onPointerDown)
      releaseBack()
    }
  }, [open])

  return (
    <div ref={rootRef} className="relative inline-flex" data-testid="quoted-message">
      {open ? (
        <div
          data-testid="quoted-message-popover"
          data-placement={place}
          className={cn(
            "absolute right-0 z-10 w-[min(20rem,calc(100vw-2rem))]",
            place === "above" ? "bottom-full pb-2" : "top-full pt-2",
          )}
        >
          <div className="max-h-64 overflow-y-auto rounded-2xl border border-border/90 bg-card p-1.5 text-card-foreground shadow-xl">
            <ul className="flex flex-col divide-y divide-border/50">
              {quotes.map((q, i) => (
                <li key={`${i}-${q.text.slice(0, 24)}`} className="flex items-start gap-2 px-2.5 py-2 text-left text-xs leading-5">
                  <span className="shrink-0 tabular-nums text-muted-foreground">{i + 1}.</span>
                  <div className="min-w-0 flex-1">
                    <p className="min-w-0 whitespace-pre-wrap wrap-break-word line-clamp-3 text-foreground">
                      <span className="block text-muted-foreground">{t("quote.selected")}:</span>
                      <span>{q.text}</span>
                    </p>
                    {q.note ? (
                      <p className="mt-2 min-w-0 whitespace-pre-wrap wrap-break-word text-foreground">
                        <span className="block text-muted-foreground">{t("quote.userComment")}:</span>
                        <span>{q.note}</span>
                      </p>
                    ) : null}
                  </div>
                </li>
              ))}
            </ul>
          </div>
        </div>
      ) : null}
      <button
        type="button"
        data-testid="quoted-message-chip"
        aria-label={label}
        aria-expanded={open}
        className="inline-flex items-center gap-1.5 rounded-full border border-border/80 bg-background px-3 py-1 text-xs font-medium text-foreground shadow-2xs"
        onClick={() => setOpen((v) => !v)}
      >
        <MessageSquareText className="size-3.5 text-muted-foreground" aria-hidden />
        <span>{label}</span>
      </button>
    </div>
  )
}

function ToolChip({ block }: { block: CompactBlock }) {
  const [open, setOpen] = useState(false)
  const name = block.toolName || t("thread.tool")
  const summary = toolChipSummary(block)
  const body = packedBody(block)
  if (block.gatewayActivity) {
    const status = block.cancelled ? t("thread.gatewayToolCancelled") : block.failed ? t("thread.gatewayToolFailed") :
      block.pending ? t("thread.gatewayToolRunning") : t("thread.gatewayToolCompleted")
    const detail = block.text || cloudToolArguments(block.args)
    const failure = block.failed && (block.errorMessage || block.errorCode)
    return (
      <div role="status" className="min-w-0 break-words text-xs text-muted-foreground">
        <span>{name} · {status}</span>
        {detail ? <span className="block break-words">{detail}</span> : null}
        {failure ? <span className="block break-words text-destructive">{failure}</span> : null}
      </div>
    )
  }
  return (
    <div className="min-w-0 max-w-full">
      <button
        type="button"
        className="flex min-w-0 max-w-full items-center gap-1.5 text-left text-xs text-muted-foreground"
        aria-expanded={open}
        onClick={() => setOpen((v) => !v)}
      >
        <span
          className={cn(
            "size-1.5 shrink-0 rounded-full",
            block.pending
              ? "animate-pulse bg-[hsl(var(--running))]"
              : block.failed
                ? "bg-destructive"
                : "bg-muted-foreground/40",
          )}
          aria-hidden
        />
        <span className="shrink-0 font-mono">{name}</span>
        {summary && !open ? <span className="min-w-0 truncate">{summary}</span> : null}
      </button>
      {open && body ? (
        <pre className="mt-1 max-h-24 overflow-auto whitespace-pre-wrap text-[11px] text-muted-foreground">
          {body}
        </pre>
      ) : null}
    </div>
  )
}

function toolChipSummary(b: CompactBlock): string {
  if (b.toolName === PROJECT_TOPIC_TOOL) return ""
  if (b.pending && b.toolProgress) return clip(lastLine(b.toolProgress), 72)
  const roster = formatRoster(rosterCounts(b.text) || rosterCounts(b.args))
  if (roster) return roster
  const line = lastLine(b.text)
  if (line && !looksPacked(line) && line !== b.toolName) return clip(line, 72)
  return clip(jsonPreview(b.text) || jsonPreview(b.args), 72)
}

function packedBody(block: CompactBlock): string {
  if (block.toolName === PROJECT_TOPIC_TOOL) {
    return block.pending || block.writing || block.text === block.toolName ? "" : clip(block.text, 400)
  }
  if (block.pending && block.toolProgress) return clip(block.toolProgress, 400)
  const roster = rosterLines(block.text)
  if (roster.length) return roster.join("\n")
  const preview = jsonPreview(block.text)
  if (preview) return clip(preview, 400)
  const raw = block.text.trim()
  if (raw && raw !== block.toolName && !looksPacked(raw)) return clip(raw, 400)
  const argsPreview = jsonPreview(block.args)
  if (argsPreview) return clip(argsPreview, 400)
  if (!raw || raw === block.toolName || rosterCounts(raw)) return ""
  return clip(raw, 400)
}

function formatRoster(counts: RosterCounts | null): string {
  if (!counts) return ""
  const parts: string[] = []
  if (counts.done) parts.push(t("thread.rosterDone", { n: counts.done }))
  if (counts.failed) parts.push(t("thread.rosterFailed", { n: counts.failed }))
  if (counts.running) parts.push(t("thread.rosterRunning", { n: counts.running }))
  if (counts.undelivered) parts.push(t("thread.rosterUndelivered", { n: counts.undelivered }))
  return parts.join(" · ")
}

function lastLine(text: string): string {
  const lines = text.split("\n").map((row) => row.trim()).filter(Boolean)
  return lines[lines.length - 1] ?? ""
}

function clip(s: string, n: number): string {
  if (!s) return ""
  if (s.length <= n) return s
  return s.slice(0, n) + "…"
}

function localizeNotice(text: string): string {
  const result = scheduledResultNotice(text)
  if (result) return t(result.key, result.vars)
  const backoff = /^Waiting (\d+)s before retrying the model request\.$/.exec(text)
  if (backoff) return t("notice.modelBackoff", { seconds: backoff[1] })
  const answerBackoff = /^Waiting (\d+)s before checking the unpublished answer again\.$/.exec(text)
  if (answerBackoff) return t("notice.scheduleAnswerBackoff", { seconds: answerBackoff[1] })
  switch (text) {
    case "stopped before collecting worker results":
      return t("notice.collectionStopped")
    case "Waiting before retrying the model request.":
      return t("notice.modelBackoffUnknown")
    case "Waiting to check the unpublished answer again.":
      return t("notice.scheduleAnswerBackoffUnknown")
    case "Answer verification was deferred. The unpublished answer is retained.":
      return t("notice.scheduleAnswerDeferred")
    case "The verification response was invalid. The unpublished answer is retained.":
      return t("notice.scheduleAnswerDeferredInvalid")
    case "The verification request failed. The unpublished answer is retained.":
      return t("notice.scheduleAnswerDeferredUnavailable")
    case "A wait is armed.":
      return t("notice.scheduleArmed")
    case "A wait was cancelled.":
      return t("notice.scheduleCancelled")
    case "Scheduled check.":
      return t("notice.scheduleFired")
    case "The prompt exceeds the model window. Compressing and trying once.":
      return t("notice.contextOverflowRetry")
    case "The model returned a tool call that was not valid JSON. Retrying.":
      return t("notice.modelRetryToolJSON")
    case "The model service is rate limiting requests. Retrying.":
      return t("notice.modelRetryRateLimited")
    case "The model service returned a response that could not be decoded. Retrying.":
      return t("notice.modelRetryResponse")
    case "the model service returned a response that could not be decoded":
      return t("notice.modelServiceResponse")
    case "The model service is unavailable. Retrying.":
      return t("notice.modelRetryUnavailable")
    case "The connection to the model service dropped. Retrying.":
      return t("notice.modelRetryTransport")
    case "Model response read timed out. Retrying.":
      return t("notice.modelRetryReadTimeout")
    case "The model service stopped sending data. Retrying.":
      return t("notice.modelRetryIdle")
    case "Continuing from the failed step.":
      return t("notice.failureContinued")
    case "Checking the schedule before reporting it as arranged.":
      return t("notice.scheduleClaimCheck")
    case "The model printed a tool call as text. The call did not run. Requesting a correction.":
      return t("notice.scheduledToolProseRetry")
    case "the model printed a tool call as text again, so that call did not run":
      return t("notice.scheduledToolProseFailed")
    case "Collecting delegated work before completing this turn.":
      return t("notice.workerCollection")
    case "the model request failed because a tool call was not valid JSON":
    case "the model returned a tool call that was not valid JSON":
      return t("notice.invalidToolJSON")
    case "the model service is rate limiting requests":
      return t("notice.modelServiceRateLimited")
    case "the model service is unavailable":
      return t("notice.modelServiceUnavailable")
    case "the connection to the model service dropped":
      return t("notice.modelServiceTransport")
    case "the prompt plus the requested output exceeds this model's context window; automatic compact could not free enough space. Lower Max completion tokens in Settings → Swarm, or shorten the request, then retry":
      return t("notice.contextOverflow")
    case "the prompt plus the requested output exceeds this model's context window; automatic compact could not free enough space. Lower Max completion tokens in Settings → Swarm, or shorten the request, then retry. The scheduled check is paused":
      return t("notice.contextOverflowPaused")
    default:
      return looksPacked(text) ? "" : localizeModelFailure(text)
  }
}

function PairedImageResult({ data, link, threadId }: {
  data: NonNullable<CompactBlock["imageGeneration"]>
  link?: RemoteLink
  threadId?: string
}) {
  const id = data.media?.id
  const load = useCallback((signal: AbortSignal) => {
    if (!link || !threadId || !id) return Promise.reject(new Error("image_unavailable"))
    return readGeneratedImage(link, threadId, id, signal)
  }, [link, threadId, id])
  return <GeneratedImageResult status={data.status} code={gatewayImageCode(data.code)} media={data.media} load={load} />
}

export type FailureRetry = {
  turnId: string
  submit: (turnId: string) => Promise<void>
}

function RetryFailedTurn({ retry, disabled }: { retry: FailureRetry; disabled: boolean }) {
  const inFlight = useRef(false)
  const [submitted, setSubmitted] = useState(false)
  const [error, setError] = useState("")
  const submit = async () => {
    if (inFlight.current || disabled) return
    inFlight.current = true
    setSubmitted(true)
    setError("")
    try {
      // Keep the button disabled until the watch delivers the continuation.
      await retry.submit(retry.turnId)
    } catch (e) {
      inFlight.current = false
      setSubmitted(false)
      setError(e instanceof Error ? e.message : String(e))
    }
  }
  return (
    <div className="mt-2">
      <Button type="button" variant="outline" className="h-11 gap-2"
        disabled={disabled || submitted} onClick={() => void submit()}>
        <RotateCcw className="size-4" aria-hidden />
        {t("chat.retry")}
      </Button>
      {error ? <p role="alert" className="mt-1 text-xs text-destructive">{error}</p> : null}
    </div>
  )
}

/** Phone default is compact: adjacent thoughts and tools are one row.
 *  Answers stay outside that row. */
export function ThreadLog({
  blocks,
  running = false,
  onContinue,
  continueDisabled,
  activeTurnId,
  activePauseId,
  failureRetry,
  retryDisabled,
  imageOwner,
  hostLink,
  providerId,
  historyWork = [],
  historyAgent = "manager",
  allowInputEdit,
  planning,
  reasoningMarquee = false,
}: {
  blocks: CompactBlock[]
  running?: boolean
  onContinue?: ContinuePauseDecision
  continueDisabled?: boolean
  activeTurnId?: string
  activePauseId?: string
  failureRetry?: FailureRetry
  retryDisabled?: boolean
  imageOwner?: TranscriptImageOwner
  hostLink?: RemoteLink | null
  providerId?: string
  historyWork?: HistoryWork[]
  historyAgent?: string
  allowInputEdit?: boolean
  planning?: boolean
  reasoningMarquee?: boolean
}) {
  const [edit, setEdit] = useState<{ seq: number; planning?: boolean }>()
  const editSeq = edit?.seq ?? 0
  const closeEditor = useCallback((seq: number) => setEdit((current) => current?.seq === seq ? undefined : current), [])
  const editing = allowInputEdit && blocks.some((block) => block.kind === "user" && block.sourceSeq === editSeq)
  const deferred = historyWork.filter((range) => !range.agent_ids || range.agent_ids.includes(historyAgent))
  const visible = visibleModelRequestNotices(blocks)
  const retryBlock = failureRetry && visible.filter((block) => block.kind === "error" &&
    !block.agentId && block.turnId === failureRetry.turnId && !isModelRequestBlocked(block.text)).at(-1)
  const items = foldPhoneItems(deferred.length ? visible.filter((block) => {
    if (block.kind !== "reasoning" && block.kind !== "tool") return true
    const seq = block.sourceSeq ?? 0
    return !deferred.some((range) => seq >= range.from && seq <= range.through)
  }) : visible)
  let lastWork = -1
  items.forEach((item, i) => {
    if (item.type === "block" && item.block.kind === "turn_end") {
      lastWork = -1
      return
    }
    if (item.type === "work") lastWork = i
  })
  const laterAnswer =
    lastWork >= 0 &&
    items.slice(lastWork + 1).some((item) => item.type === "block" && item.block.kind === "answer")
  const planningTail = phonePlanningTail(items, running)
  let workIndex = 0
  const renderWorkBefore = (seq: number) => {
    if (!imageOwner) return null
    const rows = []
    while (workIndex < deferred.length && deferred[workIndex].from < seq) {
      const range = deferred[workIndex++]
      rows.push(<LazyHistoryWork key={`work:${imageOwner.threadId}:${range.from}:${range.through}`}
        owner={imageOwner} range={range} agentId={historyAgent} renderTool={renderBlock} />)
    }
    return rows
  }
  return (
    <>
      {items.flatMap((item, i) => {
        const first = item.type === "work" ? item.blocks[0] : item.block
        const lazy = renderWorkBefore(first?.sourceSeq || Infinity)
        if (item.type === "work") {
          return [...(lazy ?? []),
            <WorkFold key={first?.id ?? `work-${i}`} blocks={item.blocks}
              live={running && i === lastWork && !laterAnswer} reasoningMarquee={reasoningMarquee} />,
          ]
        }
        const pause = item.block.confirm
        const target = continuePauseTarget(item.block.turnId, pause?.pauseId)
        const actionable = running && pause?.pending &&
          (!activeTurnId || !item.block.turnId || item.block.turnId === activeTurnId) &&
          (!activePauseId || target?.continue_pause_id === activePauseId) &&
          (!pause.pauseId || Boolean(target))
        const seq = item.block.sourceSeq ?? 0
        const canEdit = allowInputEdit && imageOwner && item.block.kind === "user" && seq > 0
        const node = canEdit && editing && seq === editSeq
          ? <HistoryInputEditor owner={imageOwner} seq={seq} planning={edit?.planning || planning} disabled={continueDisabled} onClose={closeEditor} />
          : item.block.imageGeneration
          ? <PairedImageResult data={item.block.imageGeneration} link={imageOwner?.link} threadId={imageOwner?.threadId} />
          : pause ? <IterationLimitCard pause={pause} target={target}
              onContinue={actionable ? onContinue : undefined} disabled={continueDisabled} /> : renderBlock(item.block, imageOwner, providerId, undefined, hostLink)
        return [...(lazy ?? []), ...(node ? [
          <div key={item.block.id} className="min-w-0 max-w-full"
            data-phone-turn={item.block.turnId} data-phone-prompt={item.block.kind === "user" ? "" : undefined}
            data-phone-event-seq={item.block.sourceSeq}>
            {node}
            {failureRetry && item.block === retryBlock ? (
              <RetryFailedTurn retry={failureRetry} disabled={Boolean(retryDisabled || editing)} />
            ) : null}
            {canEdit && !editing ? (
              <button type="button" aria-label={t("editInput.title")} disabled={continueDisabled}
                className="ml-auto flex size-11 items-center justify-center rounded-md text-muted-foreground active:bg-accent disabled:opacity-50"
                onClick={() => setEdit({ seq, planning })}>
                <Pencil className="size-4" aria-hidden />
              </button>
            ) : null}
          </div>,
        ] : [])]
      })}
      {renderWorkBefore(Infinity)}
      {planningTail ? <PlanningTail /> : null}
    </>
  )
}

function PlanningTail() {
  return (
    <p
      data-testid="planning-tail"
      role="status"
      className="flex min-w-0 items-center gap-1.5 text-xs text-muted-foreground"
    >
      <Loader2 aria-hidden className="size-3 shrink-0 motion-safe:animate-spin motion-reduce:animate-none" />
      {t("thread.planningMoves")}
    </p>
  )
}

function WorkFold({ blocks, live, reasoningMarquee }: { blocks: CompactBlock[]; live: boolean; reasoningMarquee: boolean }) {
  const hasTools = blocks.some((block) => block.kind === "tool")
  const [open, setOpen] = useState(!hasTools)
  // A thought already has its own disclosure. Keep its mounted identity when
  // tools join, leave, or rejoin instead of adding a second thinking-only fold.
  useEffect(() => {
    if (!hasTools) setOpen(true)
  }, [hasTools])
  const frame = phoneWorkTicker(blocks, live)
  const preview = reasoningMarquee && frame?.kind === "thinking" ? dropPackedJson(frame.detail) : ""
  const previewBlock = preview && !hasTools ? blocks.reduce<CompactBlock | undefined>(
    (last, block) => block.kind === "reasoning" && block.streaming ? block : last, undefined,
  ) : undefined
  const failed = blocks.some((b) => b.failed)
  const label = frame ? formatPhoneTicker(frame) : foldLabel(blocks)
  return (
    <div className="min-w-0 max-w-full" data-phone-turn={blocks[0]?.turnId}>
      {hasTools ? <button
        type="button"
        data-testid="work-fold"
        className={cn(
          "flex min-w-0 max-w-full items-center gap-1 text-left text-xs text-muted-foreground",
          preview && !open && "w-full",
          failed && "text-destructive",
        )}
        aria-expanded={open}
        onClick={() => setOpen((v) => !v)}
      >
        <ChevronRight
          aria-hidden
          className={cn("size-3 shrink-0 transition-transform", open && "rotate-90")}
        />
        {preview && !open ? <MarqueeText text={preview} active /> : <span className="min-w-0 truncate">{label}</span>}
      </button> : null}
      {!hasTools || open ? (
        <div className={cn("flex flex-col gap-1", hasTools && "mt-1 pl-4")}>
          {blocks.map((b) => {
            const node = renderBlock(b, undefined, undefined, b === previewBlock ? preview : undefined)
            if (!node) return null
            return (
              <div key={b.id} className="min-w-0 max-w-full">
                {node}
              </div>
            )
          })}
        </div>
      ) : null}
    </div>
  )
}

function foldLabel(blocks: CompactBlock[]): string {
  let thoughts = 0
  let tools = 0
  for (const b of blocks) {
    if (b.kind === "reasoning") thoughts++
    if (b.kind === "tool") tools++
  }
  const toolLabel =
    tools === 1 ? t("thread.workFoldTool") : t("thread.workFoldTools", { n: tools })
  if (thoughts > 0 && tools > 0) return t("thread.workFoldBoth", { tools: toolLabel })
  if (tools > 0) return toolLabel
  return t("thread.thought")
}
