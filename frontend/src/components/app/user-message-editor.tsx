import { useCallback, useEffect, useLayoutEffect, useRef, useState } from "react"

import { InputThumbs } from "@/components/app/input-thumbs"
import { QuoteSnippet } from "@/components/app/quoted-message"
import { Button } from "@/components/ui/button"
import { Textarea } from "@/components/ui/textarea"
import { contentTypeClass } from "@/lib/chrome-type"
import { resizeComposerArea } from "@/lib/composer-chrome"
import { afterImeSettles, enterSendsMessage, imeOwnsKey } from "@/lib/ime"
import { formatQuotedMessage, parseQuotedMessage } from "@/lib/quote"
import type { Block } from "@/lib/transcript"
import { useT } from "@/lib/use-t"
import { cn } from "@/lib/utils"

export const USER_MESSAGE_EDITOR_MAX_PX = 320

export function UserMessageEditor({
  block,
  threadId,
  editDraft,
  onCancelEdit,
  onResend,
}: {
  block: Block
  threadId?: string
  editDraft?: { text: string; removeImageIds?: string[] }
  onCancelEdit?: () => void
  onResend?: (text: string, seq: number, removeImageIds?: string[]) => void
}) {
  const t = useT()
  const quoted = parseQuotedMessage(block.text)
  const [draft, setDraft] = useState(() => {
    const text = editDraft?.text ?? block.text
    const next = parseQuotedMessage(text)
    return next.quotes.length > 0 ? next.body : text
  })
  const [removed, setRemoved] = useState<string[]>(() => editDraft?.removeImageIds ?? [])
  const [overflows, setOverflows] = useState(false)
  const images = block.images?.filter((image) => !removed.includes(image.id))
  const areaRef = useRef<HTMLTextAreaElement>(null)
  const composingRef = useRef(false)
  const cancelIme = useRef<(() => void) | null>(null)

  useEffect(() => {
    setRemoved(editDraft?.removeImageIds ?? [])
    const text = editDraft?.text ?? block.text
    const next = parseQuotedMessage(text)
    setDraft(next.quotes.length > 0 ? next.body : text)
  }, [editDraft, block.text])

  useEffect(() => () => cancelIme.current?.(), [])

  const resizeArea = useCallback(() => {
    const capped = resizeComposerArea(areaRef.current, {
      composing: composingRef.current,
      maxPx: USER_MESSAGE_EDITOR_MAX_PX,
    })
    if (capped != null) setOverflows(capped)
  }, [])

  useLayoutEffect(() => {
    resizeArea()
    const el = areaRef.current
    if (!el || typeof ResizeObserver === "undefined") return
    const observer = new ResizeObserver(resizeArea)
    observer.observe(el)
    return () => observer.disconnect()
  }, [draft, resizeArea])

  const submit = () => {
    const next = parseQuotedMessage(block.text)
    const payload =
      next.quotes.length > 0 ? formatQuotedMessage(next.quotes, draft) : draft
    if (!payload.trim() && !images?.length) return
    onCancelEdit?.()
    if (removed.length) onResend?.(payload, block.seq, removed)
    else onResend?.(payload, block.seq)
  }

  return (
    <div
      data-testid="user-message-editor"
      className="w-full min-w-0 rounded-2xl border border-border/60 bg-secondary/80 px-4 py-3"
    >
      <InputThumbs
        threadId={threadId}
        images={images}
        onRemove={(id) => setRemoved((ids) => [...ids, id])}
        className={draft || quoted.quotes.length > 0 ? "mb-2" : undefined}
      />
      {quoted.quotes.length > 0 ? (
        <ul className="mb-2 flex flex-col gap-1.5">
          {quoted.quotes.map((q, i) => (
            <li key={`${i}-${q.text.slice(0, 24)}`}>
              <QuoteSnippet index={i} text={q.text} note={q.note} />
            </li>
          ))}
        </ul>
      ) : null}
      <Textarea
        ref={areaRef}
        autoFocus
        data-edit-draft="true"
        aria-label={t("transcript.editMessage")}
        value={draft}
        rows={1}
        className={cn(
          contentTypeClass,
          "max-h-[320px] min-h-[44px] overflow-y-auto rounded-none border-0 bg-transparent px-0 py-0 text-secondary-foreground shadow-none focus-visible:ring-0",
          overflows ? "thin-scrollbar" : "composer-scroll-fit",
        )}
        onChange={(e) => setDraft(e.target.value)}
        onCompositionStart={() => {
          cancelIme.current?.()
          composingRef.current = true
        }}
        onCompositionEnd={() => {
          cancelIme.current?.()
          cancelIme.current = afterImeSettles(() => {
            composingRef.current = false
            cancelIme.current = null
            resizeArea()
          })
        }}
        onKeyDown={(e) => {
          if (imeOwnsKey(e.nativeEvent, composingRef.current)) return
          if (e.key === "Escape") {
            e.preventDefault()
            onCancelEdit?.()
            return
          }
          if (!enterSendsMessage(e.nativeEvent, composingRef.current)) return
          e.preventDefault()
          submit()
        }}
      />
      <div className="mt-2.5 flex justify-end gap-2">
        <Button
          type="button"
          variant="ghost"
          size="sm"
          className="rounded-full px-3.5 text-muted-foreground hover:bg-background/70 hover:text-foreground"
          onClick={onCancelEdit}
        >
          {t("transcript.cancelEdit")}
        </Button>
        <Button
          type="button"
          size="sm"
          className="rounded-full px-4"
          disabled={
            !draft.trim() &&
            quoted.quotes.length === 0 &&
            !images?.length
          }
          onClick={submit}
        >
          {t("transcript.resend")}
        </Button>
      </div>
    </div>
  )
}
