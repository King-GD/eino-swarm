import { ArrowUp } from "lucide-react"

import { Button } from "@/components/ui/button"
import { useT } from "@/lib/use-t"
import { useApp } from "@/store/app"

/** FOFA's console search box ends in its magnifier glyph. Every other
 *  palette keeps the round arrow, so the glyph font never loads there. */
export function ComposerSendButton({
  disabled,
  emptyDraft,
  onSend,
  label,
  title,
  type = "button",
}: {
  disabled: boolean
  emptyDraft: boolean
  onSend?: () => void
  label?: string
  title?: string
  type?: "button" | "submit"
}) {
  const t = useT()
  const fofa = useApp((s) => s.palette === "fofa")
  const accessibleLabel = label ?? t("composer.send")
  const hint = title ?? t("composer.sendHint")
  if (fofa) {
    return (
      <Button
        type={type}
        size="icon"
        variant="ghost"
        className="wb-submit"
        data-empty-draft={emptyDraft || undefined}
        disabled={disabled}
        onClick={onSend}
        aria-label={accessibleLabel}
        title={hint}
      >
        <span className="wb-submit-icon" aria-hidden="true" />
      </Button>
    )
  }
  return (
    <Button
      type={type}
      size="icon"
      className="size-8 rounded-[var(--send-radius,9999px)] motion-safe:animate-pop-in"
      disabled={disabled}
      onClick={onSend}
      aria-label={accessibleLabel}
      title={hint}
    >
      <ArrowUp />
    </Button>
  )
}
