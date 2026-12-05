import { Shield } from "lucide-react"

import { Button } from "@/components/ui/button"
import { localizeNotice } from "@/lib/i18n"
import { MODEL_REQUEST_BLOCKED } from "@/lib/model-request-blocked"
import { MAX_COMPLETION_SETTINGS_KEY } from "@/lib/output-budget"
import { generationNotice } from "@/lib/transcript-generation"
import type { Block } from "@/lib/transcript"
import { useT } from "@/lib/use-t"
import { openSettings } from "@/store/settings-sheet"

export function ModelRequestBlockedNotice() {
  const t = useT()
  return (
    <div role="status" className="my-2 flex items-start gap-2 rounded-lg border border-border bg-muted/50 px-3 py-2 text-(length:--chrome-font-size) text-foreground">
      <Shield aria-hidden className="mt-0.5 size-4 shrink-0 text-muted-foreground" />
      <p>{t("generation.requestBlocked")}</p>
    </div>
  )
}

/** Recovery updates this output's receipt, never its worker's failure state. */
export function GenerationNotice({ block }: { block: Block }) {
  const t = useT()
  const generation = block.generation
  if (!generation) return null
  if (generation.reason === MODEL_REQUEST_BLOCKED) return <ModelRequestBlockedNotice />
  const detail = localizeNotice(generation.detail, t.locale)
  // Partial answers can finish without a turn-level ErrOutputBudget card.
  // Web and Linux hosts still need a path to raise the completion cap.
  const offerCap = generation.reason === "output_limit" && generation.recovery === "none"
  return (
    <div data-testid="generation-notice" role="status" className="px-2 py-1 text-xs text-muted-foreground">
      <p>
        {generationNotice(generation, t.locale)}
        {detail ? <span className="ml-1 whitespace-pre-wrap wrap-break-word">{detail}</span> : null}
      </p>
      {offerCap ? (
        <p className="mt-1">
          {t("transcript.outputBudgetHint")}{" "}
          <Button
            type="button"
            variant="link"
            className="h-auto px-0 py-0 text-xs text-muted-foreground underline underline-offset-4"
            onClick={() => openSettings("swarm", MAX_COMPLETION_SETTINGS_KEY)}
          >
            {t("transcript.outputBudgetSettings")}
          </Button>
        </p>
      ) : null}
    </div>
  )
}
