import { ChevronDown } from "lucide-react"
import { useEffect, useRef, useState } from "react"

import { Popover, PopoverAnchor, PopoverContent, PopoverTrigger } from "@/components/ui/popover"
import { useT } from "@/lib/use-t"
import { cn } from "@/lib/utils"

const HOURS = Array.from({ length: 24 }, (_, i) => String(i).padStart(2, "0"))
const MINUTES = Array.from({ length: 60 }, (_, i) => String(i).padStart(2, "0"))

function parseParts(value: string): { hour: string; minute: string } {
  const match = /^([01]\d|2[0-3]):([0-5]\d)$/.exec(value.trim())
  return match ? { hour: match[1], minute: match[2] } : { hour: "09", minute: "00" }
}

function centerItem(list: HTMLDivElement | null, selector: string) {
  if (!list) return
  const item = list.querySelector<HTMLElement>(selector)
  if (!item) return
  list.scrollTop = Math.max(0, item.offsetTop - list.clientHeight / 2 + item.clientHeight / 2)
}

export function ScheduleTimePicker({
  id,
  value,
  disabled,
  invalid,
  ariaDescribedBy,
  title,
  container,
  onChange,
}: {
  id: string
  value: string
  disabled?: boolean
  invalid?: boolean
  ariaDescribedBy?: string
  title?: string
  container?: HTMLElement | null
  onChange: (value: string) => void
}) {
  const t = useT()
  const [open, setOpen] = useState(false)
  const hoursRef = useRef<HTMLDivElement>(null)
  const minutesRef = useRef<HTMLDivElement>(null)
  const { hour, minute } = parseParts(value)

  useEffect(() => {
    if (!open) return
    const frame = requestAnimationFrame(() => {
      centerItem(hoursRef.current, `[data-time-hour="${hour}"]`)
      centerItem(minutesRef.current, `[data-time-minute="${minute}"]`)
    })
    return () => cancelAnimationFrame(frame)
  }, [open, hour, minute])

  const hourLabel = t.locale === "zh" ? "时" : "Hour"
  const minuteLabel = t.locale === "zh" ? "分" : "Min"

  return (
    <Popover open={!disabled && open} onOpenChange={(next) => { if (!disabled) setOpen(next) }}>
      <PopoverAnchor asChild>
        <div
          className={cn(
            "inline-flex h-8 items-center gap-1 rounded-[var(--radius-surface,var(--radius-md))] px-2.5 py-1 transition-colors",
            !disabled && "hover:bg-accent/50",
            invalid && "ring-1 ring-destructive",
          )}
        >
          <input
            id={id}
            type="text"
            inputMode="numeric"
            placeholder="09:00"
            maxLength={5}
            aria-describedby={ariaDescribedBy}
            aria-invalid={invalid}
            title={title}
            value={value}
            disabled={disabled}
            onMouseDown={(event) => {
              if (!disabled && !open) {
                event.preventDefault()
                setOpen(true)
              }
            }}
            onKeyDown={(event) => {
              if (event.key === "ArrowDown" && !disabled) {
                event.preventDefault()
                setOpen(true)
              } else if (event.key === "Escape" && open) {
                event.preventDefault()
                event.stopPropagation()
                setOpen(false)
              }
            }}
            onChange={(event) => onChange(event.target.value)}
            className="w-10 cursor-pointer bg-transparent text-right text-xs tabular-nums text-foreground outline-none disabled:cursor-not-allowed disabled:opacity-50"
          />
          <PopoverTrigger asChild>
            <button
              type="button"
              tabIndex={-1}
              disabled={disabled}
              data-testid="schedule-time-trigger"
              aria-hidden="true"
              className="inline-flex size-4 items-center justify-center rounded-sm text-foreground outline-none disabled:cursor-not-allowed disabled:opacity-50"
            >
              <ChevronDown className={cn("size-3.5 opacity-60 transition-transform", open && "rotate-180")} />
            </button>
          </PopoverTrigger>
        </div>
      </PopoverAnchor>
      <PopoverContent
        align="end"
        side="bottom"
        sideOffset={4}
        container={container}
        data-testid="schedule-time-popover"
        onOpenAutoFocus={(event) => event.preventDefault()}
        onEscapeKeyDown={(event) => {
          event.stopPropagation()
          setOpen(false)
        }}
        className="toast-layer w-36 overflow-hidden rounded-[var(--radius-surface,var(--radius-md))] border bg-[var(--menu-bg,hsl(var(--popover)))] p-0 text-popover-foreground shadow-md"
      >
        <div className="grid grid-cols-2 divide-x divide-border border-b border-border text-center text-[11px] font-medium text-muted-foreground">
          <span className="py-1.5">{hourLabel}</span>
          <span className="py-1.5">{minuteLabel}</span>
        </div>
        <div className="grid grid-cols-2 divide-x divide-border">
          <div ref={hoursRef} className="thin-scrollbar relative h-52 overflow-y-auto p-1">
            {HOURS.map((hh) => {
              const selected = hh === hour
              return (
                <button
                  key={hh}
                  type="button"
                  data-time-hour={hh}
                  data-state={selected ? "checked" : "unchecked"}
                  aria-pressed={selected}
                  onClick={() => onChange(`${hh}:${minute}`)}
                  className={cn(
                    "relative flex w-full cursor-default select-none items-center justify-center rounded-[var(--radius-menu-item,var(--radius-sm))] py-1.5 text-xs tabular-nums outline-hidden transition-colors",
                    selected
                      ? "bg-accent font-medium text-[var(--menu-item-checked-ink,hsl(var(--accent-foreground)))]"
                      : "text-[var(--menu-item-ink,inherit)] hover:bg-accent hover:text-[var(--menu-item-ink,hsl(var(--accent-foreground)))] focus-visible:bg-accent",
                  )}
                >
                  {hh}
                </button>
              )
            })}
          </div>
          <div ref={minutesRef} className="thin-scrollbar relative h-52 overflow-y-auto p-1">
            {MINUTES.map((mm) => {
              const selected = mm === minute
              return (
                <button
                  key={mm}
                  type="button"
                  data-time-minute={mm}
                  data-state={selected ? "checked" : "unchecked"}
                  aria-pressed={selected}
                  onClick={() => onChange(`${hour}:${mm}`)}
                  className={cn(
                    "relative flex w-full cursor-default select-none items-center justify-center rounded-[var(--radius-menu-item,var(--radius-sm))] py-1.5 text-xs tabular-nums outline-hidden transition-colors",
                    selected
                      ? "bg-accent font-medium text-[var(--menu-item-checked-ink,hsl(var(--accent-foreground)))]"
                      : "text-[var(--menu-item-ink,inherit)] hover:bg-accent hover:text-[var(--menu-item-ink,hsl(var(--accent-foreground)))] focus-visible:bg-accent",
                  )}
                >
                  {mm}
                </button>
              )
            })}
          </div>
        </div>
      </PopoverContent>
    </Popover>
  )
}
