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
}: {
  disabled: boolean
  emptyDraft: boolean
  onSend: () => void
}) {
  const t = useT()
  const fofa = useApp((s) => s.palette === "fofa")
  if (fofa) {
    return (
      <Button
        size="icon"
        variant="ghost"
        className="wb-submit"
        data-empty-draft={emptyDraft || undefined}
        disabled={disabled}
        onClick={onSend}
        aria-label={t("composer.send")}
        title={t("composer.sendHint")}
      >
        <span className="wb-submit-icon" aria-hidden="true" />
      </Button>
    )
  }
  return (
    <Button
      size="icon"
      className="size-8 rounded-[var(--send-radius,9999px)] motion-safe:animate-pop-in"
      disabled={disabled}
      onClick={onSend}
      aria-label={t("composer.send")}
      title={t("composer.sendHint")}
    >
      <ArrowUp />
    </Button>
  )
}
