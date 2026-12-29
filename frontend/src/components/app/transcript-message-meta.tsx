import { Children, type ReactNode } from "react"

import { formatMessageTime } from "@/lib/utils"

export const MESSAGE_META_CLASS =
  "mt-0.5 flex min-h-[24px] shrink-0 flex-wrap items-center gap-0 text-[10px] leading-none text-muted-foreground pointer-events-none opacity-0 transition-opacity has-[[role=alert]]:opacity-100 has-[[role=alert]]:pointer-events-auto group-hover/msg:pointer-events-auto group-hover/msg:opacity-100 group-focus-within/msg:pointer-events-auto group-focus-within/msg:opacity-100 [@media(hover:none)]:pointer-events-auto [@media(hover:none)]:opacity-100"

export function MessageMeta({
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
  const hasActions = Children.toArray(children).length > 0
  if (!stamp && !hasActions) return null
  return (
    <div data-testid="message-meta" data-slot="message-meta" data-find-ignore="" className={timeFirst ? `${MESSAGE_META_CLASS} justify-end [&>[role=alert]]:order-first` : MESSAGE_META_CLASS}>
      {timeFirst ? stamp : null}
      {children}
      {timeFirst ? null : stamp}
    </div>
  )
}
