import { CircleCheck } from "lucide-react"
import { useMemo, type ReactNode } from "react"
import { visibleGoalNotices } from "@/lib/goal-notice"
import { projectGatewayDelegations, projectGatewayThoughts } from "@/lib/gateway-delegations"
import { visibleModelRequestNotices } from "@/lib/model-request-blocked"
import type { TurnActivity } from "./heartbeat"
import { TurnBlockList, type SharedTurnFold } from "@/components/app/work-fold"
import { formatClockTime, formatDuration, formatTurnTime } from "@/lib/utils"
import { isArmedWaitNotice, isGoalHoldNotice } from "@/lib/transcript-notices"
import { useT } from "@/lib/use-t"
import type { Block, TurnState } from "@/lib/transcript"

export function useTranscriptBlocks(source: Block[] | undefined, userView: boolean) {
  return useMemo(() => {
    const visible = visibleModelRequestNotices(visibleGoalNotices(source ?? []))
    const blocks = projectGatewayDelegations(visible)
    return userView ? projectGatewayThoughts(blocks) : blocks
  }, [source, userView])
}

export function GoalSessionTurn({
  blocks,
  turn,
  revealIds,
  renderBlock,
  completedAnswer,
  shared,
  findQuery,
  activity,
  live = false,
  footer,
}: {
  blocks: Block[]
  turn?: TurnState
  revealIds?: Set<string>
  activity?: TurnActivity
  renderBlock: (b: Block, activitySuffix?: ReactNode, revealHistory?: boolean) => ReactNode
  /** Live ticker belongs on the newest running turn only. Older sessions
   *  that never got a `done` still look "running" in the store; they must
   *  not keep Planning next moves after the conversation has moved on. */
  shared?: SharedTurnFold
  completedAnswer?: string
  findQuery?: string
  live?: boolean
  footer?: ReactNode
}) {
  // Answer text remains mounted when a session completes. TurnBlockList folds
  // only process rows and keeps their heavier bodies unmounted until opened.
  const split = turn?.status && turn.status !== "running" ? splitSessionBlocks(blocks) : null
  const ordered = split ? [...split.leading, ...split.work, ...split.trailing] : blocks
  return (
    <div data-live={live || undefined} className="wb-chat-turn flex min-w-0 flex-col gap-1">
      <TurnBlockList
        blocks={ordered}
        revealIds={revealIds}
        renderBlock={renderBlock}
        shared={shared}
        running={live}
        activity={activity}
        completedAnswer={completedAnswer}
        completedWithoutAnswer={!completedAnswer && (shared !== undefined && !live || Boolean(footer && turn?.status === "done"))}
        elapsedMs={turn?.endedAt && turn.startedAt ? Date.parse(turn.endedAt) - Date.parse(turn.startedAt) : undefined}
        findQuery={findQuery}
      />
      {footer}
    </div>
  )
}

/** Completed turns keep armed waits and completion controls below their
 *  answers, so a long result cannot bury the next actionable state. */
export function splitSessionBlocks(blocks: Block[]): {
  leading: Block[]
  work: Block[]
  trailing: Block[]
} {
  const leading: Block[] = []
  const rest: Block[] = []
  for (const b of blocks) {
    if (rest.length === 0 && (b.kind === "user" || b.kind === "steer")) leading.push(b)
    else rest.push(b)
  }
  const trailing: Block[] = []
  const work: Block[] = []
  for (const b of rest) {
    if (b.kind === "notice" && (isArmedWaitNotice(b.text) || b.text?.trim() === "Standing objective completed.")) trailing.push(b)
    else work.push(b)
  }
  const holds: Block[] = []
  while (work.length > 0) {
    const last = work[work.length - 1]
    if (last?.kind !== "notice" || !isGoalHoldNotice(last.text)) break
    holds.unshift(work.pop() as Block)
  }
  return { leading, work, trailing: [...trailing, ...holds] }
}

/** The response clock belongs to the turn's last answer. Intermediate answers
 *  keep their own rows with the shared turn timing shown only at the end. */
export function responseClockBlockId(blocks: Block[]): string | undefined {
  let last: Block | undefined
  for (const b of blocks) {
    if (b.kind === "answer" && b.text.trim()) last = b
  }
  if (!last || last.streaming) return undefined
  return last.id
}

export function TurnFooter({ turn, inline = false, durationInProcess = false }: {
  turn?: TurnState
  inline?: boolean
  durationInProcess?: boolean
}) {
  const t = useT()
  if (!turn || turn.status === "running" || !turn.endedAt) return null
  const ms = turn.startedAt ? new Date(turn.endedAt).getTime() - new Date(turn.startedAt).getTime() : NaN
  return (
    <p
      data-find-ignore=""
      data-testid="turn-boundary"
      data-outcome={turn.status}
      data-inline={inline || undefined}
      className="mt-3 flex items-center gap-2 border-t border-border px-2 pt-2 text-xs text-muted-foreground"
    >
      {turn.status === "done" ? (
        <span className="wb-finished"><CircleCheck aria-hidden="true" size={14} />{t("status.done")}</span>
      ) : null}
      {!durationInProcess && Number.isFinite(ms) && ms >= 0 ? (
        <span>
          {t(turn.status === "done" ? "transcript.workedFor" : "transcript.stoppedAfter")} {formatDuration(ms)}
        </span>
      ) : null}
      <time dateTime={turn.endedAt} title={formatTurnTime(turn.endedAt)} className="ml-auto tabular-nums">{inline ? formatClockTime(turn.endedAt) : formatTurnTime(turn.endedAt)}</time>
    </p>
  )
}
