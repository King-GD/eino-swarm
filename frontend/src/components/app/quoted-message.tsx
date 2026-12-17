import { MessageSquareText, Trash2 } from "lucide-react"
import { useEffect, useLayoutEffect, useRef, useState } from "react"

import { MemoMarkdown } from "./markdown"
import { Button } from "@/components/ui/button"
import { annotationLabelFor } from "@/lib/i18n"
import { parseQuotedMessage, type QuotedItem } from "@/lib/quote"
import { useT } from "@/lib/use-t"
import { cn } from "@/lib/utils"

/** One annotation row inside a floating popover card or history editor.
 *  Uses the exact paired typography: Selected text + optional User comment. */
export function QuoteSnippet({
  index,
  text,
  note,
  onRemove,
  detail = false,
}: {
  index: number
  text: string
  note?: string
  onRemove?: () => void
  detail?: boolean
}) {
  const t = useT()
  const n = index + 1
  const trimmedNote = note?.trim()
  return (
    <div
      data-testid="quote-snippet"
      className={cn(
        "flex w-full min-w-0 max-w-full items-start gap-2.5 text-left text-xs leading-5",
        detail ? "px-2.5 py-2" : "rounded-xl border border-border/70 bg-background/85 px-2.5 py-1.5",
      )}
    >
      <span className="shrink-0 tabular-nums text-muted-foreground">{n}.</span>
      <div className="min-w-0 flex-1">
        <p
          data-testid="quote-snippet-text"
          className="min-w-0 whitespace-pre-wrap wrap-break-word line-clamp-3 text-foreground"
        >
          <span className="block text-muted-foreground">{t("quote.selected")}:</span>
          <span>{text}</span>
        </p>
        {trimmedNote ? (
          <p
            data-testid="quote-snippet-note"
            className="mt-2 min-w-0 whitespace-pre-wrap wrap-break-word text-foreground"
          >
            <span className="block text-muted-foreground">{t("quote.userComment")}:</span>
            <span>{trimmedNote}</span>
          </p>
        ) : null}
      </div>
      {onRemove ? (
        <Button
          type="button"
          variant="ghost"
          size="icon-2xs"
          className="shrink-0"
          aria-label={t("quote.remove", { n })}
          onClick={(e) => {
            e.stopPropagation()
            onRemove()
          }}
        >
          <Trash2 />
        </Button>
      ) : null}
    </div>
  )
}

/** Compact sent-message annotation pill. Hovering or clicking floats the exact
 *  selected-text + user-comment card above the chip without cluttering the stream. */
export function QuotedMessageChip({
  quotes,
  align = "right",
}: {
  quotes: QuotedItem[]
  align?: "left" | "right"
}) {
  const t = useT()
  const rootRef = useRef<HTMLDivElement>(null)
  const [hovered, setHovered] = useState(false)
  const [pinned, setPinned] = useState(false)
  const [place, setPlace] = useState<"above" | "below">("above")

  useEffect(() => {
    if (!pinned) return
    const onPointerDown = (event: MouseEvent) => {
      if (rootRef.current?.contains(event.target as Node | null)) return
      setPinned(false)
    }
    document.addEventListener("mousedown", onPointerDown)
    return () => document.removeEventListener("mousedown", onPointerDown)
  }, [pinned])

  const showDetails = hovered || pinned

  useLayoutEffect(() => {
    if (!showDetails || !rootRef.current) return
    const rect = rootRef.current.getBoundingClientRect()
    // Flip downward when a top-of-transcript bubble would clip under the header.
    setPlace(rect.top > 0 && rect.top < 240 ? "below" : "above")
  }, [showDetails])

  if (quotes.length === 0) return null
  const label = annotationLabelFor(quotes.length, t.locale)

  return (
    <div
      ref={rootRef}
      data-testid="quoted-message"
      className="relative inline-flex"
      onMouseEnter={() => setHovered(true)}
      onMouseLeave={() => setHovered(false)}
    >
      {showDetails ? (
        <div
          data-testid="quoted-message-popover"
          data-placement={place}
          className={cn(
            "absolute z-[15] w-[min(26rem,calc(100vw-3rem))]",
            place === "above" ? "bottom-full pb-2" : "top-full pt-2",
            align === "right" ? "right-0" : "left-0",
          )}
        >
          <div className="max-h-72 overflow-y-auto rounded-2xl border border-border/90 bg-popover p-1.5 text-popover-foreground shadow-lg">
            <ul className="flex flex-col divide-y divide-border/50">
              {quotes.map((q, i) => (
                <li key={`${i}-${q.text.slice(0, 24)}`} className="min-w-0">
                  <QuoteSnippet detail index={i} text={q.text} note={q.note} />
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
        aria-expanded={showDetails}
        className="inline-flex cursor-pointer items-center gap-1.5 rounded-full border border-border/80 bg-background px-3 py-1 text-xs font-medium text-foreground shadow-2xs transition-colors hover:border-border focus-visible:outline-hidden focus-visible:ring-2 focus-visible:ring-ring"
        onClick={() => setPinned((v) => !v)}
        onFocus={() => setHovered(true)}
        onBlur={(e) => {
          if (!rootRef.current?.contains(e.relatedTarget as Node | null)) setHovered(false)
        }}
      >
        <MessageSquareText className="size-3.5 text-muted-foreground" />
        <span>{label}</span>
      </button>
    </div>
  )
}

/** Queued steers & inline message bodies: compact annotation pill + request text. */
export function QuotedMessageBody({
  text,
  className,
  align = "left",
}: {
  text: string
  className?: string
  align?: "left" | "right"
}) {
  const parsed = parseQuotedMessage(text)
  const body = parsed.body ? (
    <div className={cn("md wrap-anywhere [&_p]:whitespace-pre-wrap", !parsed.quotes.length && className)}>
      <MemoMarkdown text={parsed.body} />
    </div>
  ) : null
  if (!parsed.quotes.length) return body
  return (
    <div
      className={cn(
        "flex min-w-0 max-w-full flex-col gap-1.5",
        align === "right" ? "items-end" : "items-start",
        className,
      )}
    >
      <QuotedMessageChip quotes={parsed.quotes} align={align} />
      {body}
    </div>
  )
}
