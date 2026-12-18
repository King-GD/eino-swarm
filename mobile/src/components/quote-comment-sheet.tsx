import { useEffect, useLayoutEffect, useRef, useState } from "react"

import { installAndroidBack } from "@/lib/android-back"
import { t } from "@/lib/i18n"

/** Mobile bottom sheet for writing an optional comment on a selected passage.
 *  Tracks `visualViewport` (height + offsetTop) against the overlay frame so
 *  the top handle stays below the status bar and the Save bar stays flush
 *  above the iOS/Android software keyboard. */
export function QuoteCommentSheet({
  text,
  initialNote = "",
  onSave,
  onCancel,
}: {
  text: string
  initialNote?: string
  onSave: (note: string) => void
  onCancel: () => void
}) {
  const [note, setNote] = useState(initialNote)
  const [viewportTop, setViewportTop] = useState(0)
  const [keyboardInset, setKeyboardInset] = useState(0)
  const backdropRef = useRef<HTMLDivElement>(null)
  const inputRef = useRef<HTMLTextAreaElement>(null)

  useEffect(() => {
    setNote(initialNote)
  }, [initialNote, text])

  useEffect(() => {
    inputRef.current?.focus()
    const el = inputRef.current
    if (el) el.setSelectionRange(el.value.length, el.value.length)
  }, [])

  useEffect(() => installAndroidBack(() => {
    onCancel()
    return true
  }), [onCancel])

  useLayoutEffect(() => {
    const viewport = window.visualViewport
    const frame = backdropRef.current
    if (!viewport || !frame) return
    const measure = () => {
      if (viewport.scale !== 1) {
        setViewportTop(0)
        setKeyboardInset(0)
        return
      }
      const frameBottom = frame.getBoundingClientRect().bottom || window.innerHeight
      const visibleBottom = viewport.offsetTop + viewport.height
      setViewportTop(Math.max(0, Math.round(viewport.offsetTop)))
      setKeyboardInset(Math.max(0, Math.round(frameBottom - visibleBottom)))
    }
    measure()
    viewport.addEventListener("resize", measure)
    viewport.addEventListener("scroll", measure)
    window.addEventListener("resize", measure)
    window.addEventListener("scroll", measure)
    return () => {
      viewport.removeEventListener("resize", measure)
      viewport.removeEventListener("scroll", measure)
      window.removeEventListener("resize", measure)
      window.removeEventListener("scroll", measure)
    }
  }, [])

  useEffect(() => {
    const el = inputRef.current
    if (!el) return
    el.style.height = "auto"
    el.style.height = `${Math.max(96, Math.min(el.scrollHeight, 220))}px`
  }, [note])

  return (
    <div
      ref={backdropRef}
      className="fixed inset-0 z-50"
      data-testid="quote-comment-sheet"
      role="dialog"
      aria-modal="true"
      aria-label={t("quote.userComment")}
    >
      <div
        className="absolute inset-0 bg-black/25"
        aria-hidden
        onClick={onCancel}
      />
      <div
        data-testid="quote-comment-sheet-panel"
        className="fixed inset-x-0 flex flex-col rounded-t-[1.75rem] border-t border-border/60 bg-background text-foreground shadow-2xl"
        style={{
          top: `calc(${viewportTop}px + max(3rem, env(safe-area-inset-top)))`,
          bottom: keyboardInset,
        }}
      >
        <div className="flex justify-center pt-2.5 pb-2">
          <span className="h-1 w-10 rounded-full bg-muted-foreground/30" aria-hidden />
        </div>

        <div className="min-h-0 flex-1 overflow-y-auto overscroll-contain px-5 pt-1 pb-4">
          <p className="mb-2 text-xs text-muted-foreground">{t("quote.selected")}:</p>
          <div className="max-h-36 overflow-y-auto border-l-2 border-border pl-3 text-sm leading-relaxed whitespace-pre-wrap wrap-break-word text-foreground">
            {text}
          </div>

          <label
            htmlFor="phone-quote-comment-input"
            className="mt-5 mb-2 block text-xs text-muted-foreground"
          >
            {t("quote.userComment")}:
          </label>
          <textarea
            id="phone-quote-comment-input"
            ref={inputRef}
            data-testid="selection-note-input"
            placeholder={t("quote.notePlaceholder")}
            rows={3}
            value={note}
            className="min-h-24 w-full resize-none rounded-2xl bg-muted/65 px-3.5 py-3 text-base leading-relaxed text-foreground placeholder:text-muted-foreground/70 focus:outline-hidden"
            onChange={(e) => setNote(e.target.value)}
            onKeyDown={(e) => {
              if (e.nativeEvent.isComposing) return
              if (e.key === "Escape") {
                e.preventDefault()
                onCancel()
              } else if (e.key === "Enter" && (e.metaKey || e.ctrlKey)) {
                e.preventDefault()
                onSave(note)
              }
            }}
          />
        </div>

        <div
          className="flex shrink-0 items-center justify-between border-t border-border/60 px-5 pt-2.5"
          style={{
            paddingBottom: keyboardInset > 0 ? "0.625rem" : "max(0.75rem, env(safe-area-inset-bottom))",
          }}
        >
          <button
            type="button"
            className="rounded-full px-3 py-1.5 text-sm text-muted-foreground active:bg-muted"
            onClick={onCancel}
          >
            {t("editInput.cancel")}
          </button>
          <button
            type="button"
            data-testid="selection-note-confirm"
            className="rounded-full bg-secondary px-5 py-1.5 text-sm font-medium text-secondary-foreground active:opacity-80"
            onClick={() => onSave(note)}
          >
            {t("quote.save")}
          </button>
        </div>
      </div>
    </div>
  )
}
