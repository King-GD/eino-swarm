import { MessageSquareText, Pencil, Trash2, X } from "lucide-react"
import { useEffect, useRef, useState } from "react"

import { QuoteCommentSheet } from "@/components/quote-comment-sheet"
import { installAndroidBack } from "@/lib/android-back"
import { t } from "@/lib/i18n"
import type { QuoteInput, QuotedItem } from "@/lib/quote"

export function normalizeQuoteItem(item: QuoteInput): QuotedItem {
  return typeof item === "string" ? { text: item } : item
}

function quoteChipLabel(count: number): string {
  return count === 1 ? t("quote.chipOne") : t("quote.chipMany", { n: count })
}

/** Compact mobile annotation chip with an upward floating popover card.
 *  Tapping the pencil opens the keyboard-safe QuoteCommentSheet. */
export function MobileComposerQuotes({
  quotes,
  onChange,
}: {
  quotes: QuoteInput[]
  onChange?: (quotes: QuoteInput[]) => void
}) {
  const items = quotes.map(normalizeQuoteItem)
  const rootRef = useRef<HTMLDivElement>(null)
  const [open, setOpen] = useState(false)
  const [editingIndex, setEditingIndex] = useState<number | null>(null)

  useEffect(() => {
    if (items.length === 0) {
      setOpen(false)
      setEditingIndex(null)
    } else if (editingIndex !== null && editingIndex >= items.length) {
      setEditingIndex(null)
    }
  }, [items.length, editingIndex])

  useEffect(() => {
    if (!open || editingIndex !== null) return
    const onPointerDown = (event: MouseEvent) => {
      if (rootRef.current?.contains(event.target as Node | null)) return
      setOpen(false)
    }
    document.addEventListener("mousedown", onPointerDown)
    return () => document.removeEventListener("mousedown", onPointerDown)
  }, [open, editingIndex])

  useEffect(() => {
    if (!open) return
    return installAndroidBack(() => {
      setOpen(false)
      return true
    })
  }, [open])

  if (items.length === 0) return null
  const label = quoteChipLabel(items.length)
  const editingItem = editingIndex !== null ? items[editingIndex] : undefined

  const saveNote = (index: number, note: string) => {
    const clean = note.trim()
    const next = items.map((item, i) => {
      if (i !== index) return item
      return clean ? { text: item.text, note: clean } : { text: item.text }
    })
    onChange?.(next)
    setEditingIndex(null)
  }

  return (
    <div ref={rootRef} className="relative mb-2 inline-flex" data-testid="quote-drafts">
      {open ? (
        <div
          data-testid="quote-details"
          className="absolute bottom-full left-0 z-30 w-[min(22rem,calc(100vw-1.5rem))] pb-2"
        >
          <div className="max-h-64 overflow-y-auto rounded-2xl border border-border/90 bg-card p-1.5 text-card-foreground shadow-xl">
            <ul className="flex flex-col divide-y divide-border/50">
              {items.map((item, i) => {
                const n = i + 1
                const note = item.note?.trim()
                return (
                  <li
                    key={i}
                    data-testid="quote-snippet"
                    className="flex min-w-0 items-start gap-2 rounded-xl px-2.5 py-2 text-xs leading-5"
                  >
                    <span className="shrink-0 tabular-nums text-muted-foreground">{n}.</span>
                    <div className="min-w-0 flex-1 text-left">
                      <p className="min-w-0 whitespace-pre-wrap wrap-break-word line-clamp-2 text-foreground">
                        <span className="block text-muted-foreground">{t("quote.selected")}:</span>
                        <span>{item.text}</span>
                      </p>
                      {note ? (
                        <p className="mt-1.5 min-w-0 whitespace-pre-wrap wrap-break-word text-foreground">
                          <span className="block text-muted-foreground">{t("quote.userComment")}:</span>
                          <span>{note}</span>
                        </p>
                      ) : null}
                    </div>
                    <div className="flex shrink-0 items-center gap-0.5 text-muted-foreground">
                      <button
                        type="button"
                        aria-label={t("quote.editNote", { n })}
                        className="inline-flex size-8 items-center justify-center rounded-lg hover:bg-muted"
                        onClick={() => setEditingIndex(i)}
                      >
                        <Pencil className="size-3.5" aria-hidden />
                      </button>
                      <button
                        type="button"
                        aria-label={t("quote.remove", { n })}
                        className="inline-flex size-8 items-center justify-center rounded-lg hover:bg-muted"
                        onClick={() => onChange?.(items.filter((_, j) => j !== i))}
                      >
                        <Trash2 className="size-3.5" aria-hidden />
                      </button>
                    </div>
                  </li>
                )
              })}
            </ul>
          </div>
        </div>
      ) : null}
      <div className="inline-flex items-center rounded-full border border-border/80 bg-background text-xs font-medium text-foreground shadow-2xs">
        <button
          type="button"
          data-testid="quote-chip"
          aria-label={label}
          aria-expanded={open}
          className="inline-flex items-center gap-1.5 rounded-l-full py-1.5 pl-3 pr-2"
          onClick={() => setOpen((v) => !v)}
        >
          <MessageSquareText className="size-3.5 text-muted-foreground" aria-hidden />
          <span>{label}</span>
        </button>
        <button
          type="button"
          data-testid="quote-clear-all"
          aria-label={t("quote.clearAll")}
          className="inline-flex items-center justify-center rounded-r-full py-1.5 pl-1 pr-2.5 text-muted-foreground"
          onClick={() => onChange?.([])}
        >
          <X className="size-3.5" aria-hidden />
        </button>
      </div>
      {editingItem && editingIndex !== null ? (
        <QuoteCommentSheet
          text={editingItem.text}
          initialNote={editingItem.note ?? ""}
          onSave={(note) => saveNote(editingIndex, note)}
          onCancel={() => setEditingIndex(null)}
        />
      ) : null}
    </div>
  )
}
