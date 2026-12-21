import { MessageSquareText, Pencil, Trash2, X } from "lucide-react"
import { useEffect, useRef, useState } from "react"

import { Button } from "@/components/ui/button"
import { Textarea } from "@/components/ui/textarea"
import { afterImeSettles } from "@/lib/ime"
import { annotationLabelFor } from "@/lib/i18n"
import { editQuoteNote, removeQuote, type Quote } from "@/lib/quote"
import { useT } from "@/lib/use-t"
import { cn } from "@/lib/utils"

/** Compact count chip at rest inside the composer. Hovering or clicking floats
 *  the annotation list above the composer without stretching its height; the
 *  pencil action edits each annotation's own comment in place. */
export function ComposerQuotes({
  quotes,
  onChange,
  onSubmit,
  onFocusMain,
}: {
  quotes: Quote[]
  onChange: (quotes: Quote[]) => void
  onSubmit?: () => void
  onFocusMain?: () => void
}) {
  const t = useT()
  const rootRef = useRef<HTMLDivElement>(null)
  const [hovered, setHovered] = useState(false)
  const [pinned, setPinned] = useState(false)
  const [editingId, setEditingId] = useState<string>()

  useEffect(() => {
    if (quotes.length === 0) {
      setHovered(false)
      setPinned(false)
      setEditingId(undefined)
    } else if (editingId && !quotes.some((q) => q.id === editingId)) {
      setEditingId(undefined)
    }
  }, [quotes, editingId])

  useEffect(() => {
    if (!pinned && !editingId) return
    const onPointerDown = (event: MouseEvent) => {
      if (rootRef.current?.contains(event.target as Node | null)) return
      setPinned(false)
      setEditingId(undefined)
    }
    document.addEventListener("mousedown", onPointerDown)
    return () => document.removeEventListener("mousedown", onPointerDown)
  }, [pinned, editingId])

  if (quotes.length === 0) return null

  const showDetails = hovered || pinned || Boolean(editingId)
  const label = annotationLabelFor(quotes.length, t.locale)

  const closeIfLeft = (next: EventTarget | null) => {
    if (!rootRef.current?.contains(next as Node | null)) setHovered(false)
  }

  return (
    <div
      ref={rootRef}
      className="relative inline-flex px-3 pt-2.5"
      data-slot="composer-quotes"
      data-testid="composer-quotes"
      onMouseEnter={() => setHovered(true)}
      onMouseLeave={() => setHovered(false)}
    >
      {showDetails ? (
        <div
          id="composer-quote-details"
          data-testid="quote-details"
          className="absolute bottom-full left-3 z-30 w-[min(28rem,calc(100vw-3rem))] pb-2"
        >
          <div className="max-h-72 overflow-y-auto rounded-2xl border border-border/90 bg-popover p-1.5 text-popover-foreground shadow-lg">
            <ul className="flex flex-col divide-y divide-border/50">
              {quotes.map((q, i) => (
                <li key={q.id} className="min-w-0">
                  <FloatingQuoteRow
                    index={i}
                    quote={q}
                    editing={editingId === q.id}
                    onBeginEdit={() => {
                      setPinned(true)
                      setEditingId(q.id)
                    }}
                    onEndEdit={() => setEditingId(undefined)}
                    onChangeNote={(note) => onChange(editQuoteNote(quotes, q.id, note))}
                    onRemove={() => onChange(removeQuote(quotes, q.id))}
                    onSubmit={onSubmit}
                    onFocusMain={onFocusMain}
                  />
                </li>
              ))}
            </ul>
          </div>
        </div>
      ) : null}

      <div className="inline-flex items-center rounded-xl border border-border/80 bg-background text-xs text-foreground shadow-2xs transition-colors hover:border-border">
        <button
          type="button"
          data-testid="quote-chip"
          aria-label={label}
          aria-expanded={showDetails}
          aria-controls={showDetails ? "composer-quote-details" : undefined}
          className="inline-flex cursor-pointer items-center gap-1.5 rounded-l-xl py-1 pl-2.5 pr-1.5 font-medium focus-visible:outline-hidden focus-visible:ring-2 focus-visible:ring-ring"
          onClick={() => setPinned((v) => !v)}
          onFocus={() => setHovered(true)}
          onBlur={(e) => closeIfLeft(e.relatedTarget)}
        >
          <MessageSquareText className="size-3.5 text-muted-foreground" />
          <span>{label}</span>
        </button>
        <button
          type="button"
          data-testid="quote-clear-all"
          aria-label={t("quote.clearAll")}
          className="inline-flex cursor-pointer items-center justify-center rounded-r-xl py-1 pl-1 pr-2 text-muted-foreground transition-colors hover:text-foreground focus-visible:outline-hidden focus-visible:ring-2 focus-visible:ring-ring"
          onClick={() => onChange([])}
        >
          <X className="size-3" />
        </button>
      </div>
    </div>
  )
}

function FloatingQuoteRow({
  index,
  quote,
  editing,
  onBeginEdit,
  onEndEdit,
  onChangeNote,
  onRemove,
  onSubmit,
  onFocusMain,
}: {
  index: number
  quote: Quote
  editing: boolean
  onBeginEdit: () => void
  onEndEdit: () => void
  onChangeNote: (note: string) => void
  onRemove: () => void
  onSubmit?: () => void
  onFocusMain?: () => void
}) {
  const t = useT()
  const n = index + 1
  const inputRef = useRef<HTMLTextAreaElement>(null)
  const composingRef = useRef(false)
  const cancelIme = useRef<(() => void) | null>(null)
  const initialNote = useRef(quote.note ?? "")
  const [draft, setDraft] = useState(quote.note ?? "")
  const trimmedNote = quote.note?.trim()

  useEffect(() => () => cancelIme.current?.(), [])

  useEffect(() => {
    if (!editing) return
    const el = inputRef.current
    if (!el) return
    initialNote.current = quote.note ?? ""
    setDraft(initialNote.current)
    el.focus()
    el.setSelectionRange(el.value.length, el.value.length)
  }, [editing])

  useEffect(() => {
    if (!editing || !inputRef.current) return
    inputRef.current.style.height = "auto"
    inputRef.current.style.height = `${Math.min(inputRef.current.scrollHeight, 96)}px`
  }, [editing, quote.note])

  return (
    <div
      data-testid="quote-snippet"
      className="flex w-full min-w-0 items-start gap-2.5 rounded-xl px-2.5 py-2 transition-colors hover:bg-muted/35"
    >
      <span className="shrink-0 pt-0.5 text-xs tabular-nums text-muted-foreground">
        {n}.
      </span>
      <div className="min-w-0 flex-1 text-left">
        <p
          data-testid="quote-snippet-text"
          className={cn(
            "min-w-0 whitespace-pre-wrap wrap-break-word text-xs leading-5 text-foreground",
            trimmedNote || editing ? "line-clamp-2" : "line-clamp-3",
          )}
        >
          <span className="block text-muted-foreground">{t("quote.selected")}:</span>
          <span>{quote.text}</span>
        </p>
        {editing ? (
          <div className="mt-2">
            <span className="block text-xs text-muted-foreground">{t("quote.userComment")}:</span>
            <Textarea
              ref={inputRef}
              rows={1}
              data-testid="quote-note-input"
              aria-label={t("quote.noteLabel", { n })}
              placeholder={t("quote.notePlaceholder")}
              value={draft}
              className="mt-1 max-h-24 min-h-7 w-full resize-none rounded-lg border border-border bg-background px-2.5 py-1 text-xs leading-5 text-foreground placeholder:text-muted-foreground/70 focus:border-ring focus:outline-hidden"
              onChange={(e) => {
                setDraft(e.target.value)
                onChangeNote(e.target.value)
              }}
              onCompositionStart={() => {
                cancelIme.current?.()
                composingRef.current = true
              }}
              onCompositionEnd={() => {
                cancelIme.current?.()
                cancelIme.current = afterImeSettles(() => {
                  composingRef.current = false
                  cancelIme.current = null
                })
              }}
              onKeyDown={(e) => {
                if (e.key === "Escape") {
                  e.preventDefault()
                  e.stopPropagation()
                  if (draft !== initialNote.current) onChangeNote(initialNote.current)
                  onEndEdit()
                  onFocusMain?.()
                  return
                }
                if (composingRef.current || e.nativeEvent.isComposing || e.keyCode === 229) return
                if (e.key === "Enter" && (e.metaKey || e.ctrlKey)) {
                  e.preventDefault()
                  onEndEdit()
                  onFocusMain?.()
                  onSubmit?.()
                  return
                }
                if (e.key === "Enter" && !e.shiftKey && !e.altKey) {
                  e.preventDefault()
                  onEndEdit()
                  onFocusMain?.()
                }
              }}
            />
          </div>
        ) : trimmedNote ? (
          <p
            data-testid="quote-snippet-note"
            className="mt-2 min-w-0 whitespace-pre-wrap wrap-break-word text-xs leading-5 text-foreground"
          >
            <span className="block text-muted-foreground">{t("quote.userComment")}:</span>
            <span>{trimmedNote}</span>
          </p>
        ) : null}
      </div>
      <div className="flex shrink-0 items-center gap-0.5 text-muted-foreground">
        <Button
          type="button"
          variant="ghost"
          size="icon-2xs"
          aria-label={t("quote.editNote", { n })}
          onClick={(e) => {
            e.stopPropagation()
            if (editing) onEndEdit()
            else onBeginEdit()
          }}
        >
          <Pencil />
        </Button>
        <Button
          type="button"
          variant="ghost"
          size="icon-2xs"
          aria-label={t("quote.remove", { n })}
          onClick={(e) => {
            e.stopPropagation()
            onRemove()
          }}
        >
          <Trash2 />
        </Button>
      </div>
    </div>
  )
}
