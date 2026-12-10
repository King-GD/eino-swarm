import { MarqueeText } from "@/components/app/marquee"
import { cn } from "@/lib/utils"

/** One-line live status viewport. Updates in place without overlapping an
 *  outgoing ghost line when tool/thinking events switch rapidly. */
export function SwapLine({
  itemKey,
  text,
  active,
  className,
}: {
  itemKey: string
  text: string
  active?: boolean
  className?: string
}) {
  return (
    <span
      data-testid="swap-line"
      data-swap-key={itemKey}
      data-find-ignore=""
      className={cn(
        // w-0 flex-1: the slot is the leftover row, not the line's
        // min-content. Without that the letters never overflow and the
        // left-to-right marquee never starts.
        "relative block h-5 w-0 min-w-0 flex-1 overflow-hidden",
        className,
      )}
    >
      <span className="relative flex h-full min-w-0 items-center overflow-hidden">
        <MarqueeText text={text} active={active} className="w-full max-w-full" />
      </span>
    </span>
  )
}
