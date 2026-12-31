import * as React from "react"

import { cn } from "@/lib/utils"
import { Tooltip, TooltipContent, TooltipProvider, TooltipTrigger } from "./tooltip"

/** A disclosure row: a summary line that expands. Radix's collapsible brings
 *  animation machinery this UI does not need — the transcript has hundreds of
 *  these and they must be cheap. */
export function Disclosure({
  open,
  onOpenChange,
  summary,
  hint,
  children,
  className,
  summaryClassName,
  failed,
  testId,
  rootTestId,
  rootSlot,
}: {
  open: boolean
  onOpenChange: (open: boolean) => void
  summary: React.ReactNode
  hint?: string
  children?: React.ReactNode
  className?: string
  summaryClassName?: string
  failed?: boolean
  testId?: string
  rootTestId?: string
  rootSlot?: string
}) {
  const button = summary != null && (
    <button
      type="button"
      data-testid={testId}
      onClick={() => onOpenChange(!open)}
      aria-expanded={open}
      aria-invalid={failed || undefined}
      className={cn(
        "flex w-full min-w-0 items-center gap-2 overflow-hidden rounded-md px-2 py-1 text-left text-(length:--chrome-font-size) transition-colors hover:bg-accent/60 focus-visible:outline-hidden focus-visible:ring-2 focus-visible:ring-ring",
        failed
          ? "text-destructive hover:text-destructive"
          : "text-muted-foreground hover:text-foreground",
        summaryClassName,
      )}
    >
      {summary}
    </button>
  )
  return (
    <div data-testid={rootTestId} data-slot={rootSlot} className={cn("group min-w-0", className)}>
      {hint && button ? (
        <TooltipProvider delayDuration={400}>
          <Tooltip>
            <TooltipTrigger asChild>{button}</TooltipTrigger>
            <TooltipContent>{hint}</TooltipContent>
          </Tooltip>
        </TooltipProvider>
      ) : button}
      {open && children ? <div className={cn("min-w-0", summary != null && "mt-1 pl-2")}>{children}</div> : null}
    </div>
  )
}
