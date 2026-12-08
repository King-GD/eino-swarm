import type { MouseEvent } from "react"

import { cn } from "@/lib/cn"
import { t } from "@/lib/i18n"
import type { ScheduleSource } from "@/lib/rpc"
import { timeAgo } from "@/lib/when"

export type RowState = "idle" | "running" | "waiting" | "ask" | "unread"

/** A row has to answer "does this need me" before it is read. State is a
 *  badge, not a two-pixel dot, and the age sits opposite the title. */
export function InboxRow({
  id,
  title,
  detail,
  scheduleSource,
  state,
  at,
  onOpen,
  preserveSearchFocus,
}: {
  id: string
  title: string
  detail?: string
  scheduleSource?: ScheduleSource
  state: RowState
  at?: string
  onOpen: (id: string) => void
  preserveSearchFocus?: boolean
}) {
  const age = timeAgo(at)
  const origin = scheduleSource?.origin_thread_id
  const originTitle = scheduleSource?.origin_title || origin || ""
  const originLabel = t("home.scheduleOrigin", { title: originTitle })
  // WebKit blurs the search field between mouse-down and click. That can
  // move the keyboard-adjusted inbox before the tap reaches its button.
  const keepFocus = preserveSearchFocus ? (event: MouseEvent<HTMLButtonElement>) => event.preventDefault() : undefined
  return (
    <li>
      <button
        type="button"
        aria-label={t("home.open", { title })}
        className={cn(
          "flex w-full flex-col gap-0.5 px-3 py-2 text-left",
          "transition-colors active:bg-accent",
        )}
        onMouseDown={keepFocus}
        onClick={() => onOpen(id)}
      >
        <span className="flex w-full min-w-0 items-baseline gap-2">
          <span className="min-w-0 flex-1 truncate text-sm font-medium leading-5">
            {title}
          </span>
          {age ? (
            <span className="shrink-0 text-[11px] tabular-nums text-muted-foreground">
              {age}
            </span>
          ) : null}
        </span>
        <span className="flex w-full min-w-0 items-center gap-2">
          {state === "idle" ? null : <StatusBadge state={state} />}
          {detail ? (
            <span className="min-w-0 flex-1 truncate text-xs leading-4 text-muted-foreground">
              {detail}
            </span>
          ) : null}
        </span>
        {scheduleSource ? (
          <span className="break-all text-xs text-muted-foreground">
            {t("home.scheduledResult", { id: scheduleSource.schedule_id })}
          </span>
        ) : null}
      </button>
      {origin && (scheduleSource?.origin_available ? (
        <button type="button" className="block w-full truncate px-3 pb-2 text-left text-xs text-primary underline"
          aria-label={originLabel} onMouseDown={keepFocus} onClick={() => onOpen(origin)}>
          {originLabel}
        </button>
      ) : (
        <span className="block truncate px-3 pb-2 text-xs text-muted-foreground">{originLabel}</span>
      ))}
    </li>
  )
}

function StatusBadge({ state }: { state: RowState }) {
  const text =
    state === "unread" ? t("home.unread") :
    state === "ask"
      ? t("home.ask")
      : state === "waiting"
        ? t("home.waiting")
        : t("home.running")
  return (
    <span
      data-testid="row-state"
      data-state={state}
      className={cn(
        "inline-flex shrink-0 items-center gap-1 rounded-full px-2 py-0.5 text-[11px] font-medium",
        state === "unread"
          ? "bg-[hsl(var(--done)/0.14)] text-[hsl(var(--done))]"
          : state === "ask"
          ? "bg-[hsl(var(--running))] text-background"
          : "bg-[hsl(var(--running)/0.14)] text-[hsl(var(--running))]",
      )}
    >
      {state === "running" ? (
        <span
          className="size-1.5 rounded-full bg-current motion-safe:animate-pulse"
          aria-hidden
        />
      ) : null}
      {text}
    </span>
  )
}
