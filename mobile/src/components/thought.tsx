import { useId, useState } from "react"
import { ChevronRight } from "lucide-react"

import { cn } from "@/lib/cn"
import { t } from "@/lib/i18n"
import { MarqueeText } from "../../../frontend/src/components/app/marquee"

export function PhoneThought({ text, className, preview }: { text: string; className?: string; preview?: string }) {
  const [open, setOpen] = useState(false)
  const contentId = useId()
  const showPreview = Boolean(preview && !open)
  return (
    <div className="min-w-0 max-w-full">
      <button
        type="button"
        data-testid="phone-thought-toggle"
        className={cn("flex min-w-0 max-w-full items-center gap-1 text-left text-xs text-muted-foreground", showPreview && "w-full")}
        aria-label={t("thread.thought")}
        aria-expanded={open}
        aria-controls={contentId}
        onClick={() => setOpen((value) => !value)}
      >
        <ChevronRight aria-hidden className={cn("size-3 shrink-0 transition-transform", open && "rotate-90")} />
        <span className="shrink-0">{t("thread.thought")}</span>
        {preview && showPreview ? (
          <span aria-hidden className="ml-1 flex min-w-0 flex-1">
            <MarqueeText text={preview} active />
          </span>
        ) : null}
      </button>
      {open ? (
        <p
          id={contentId}
          data-testid="phone-thought"
          data-quote-text=""
          className={cn("whitespace-pre-wrap text-xs text-muted-foreground", className)}
        >
          {text}
        </p>
      ) : null}
    </div>
  )
}
