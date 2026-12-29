import { useCallback, useEffect, useLayoutEffect, useRef, useState } from "react"

import { InputThumbs } from "@/components/app/input-thumbs"
import { InlineEditor } from "./inline-editor"
import { Button } from "@/components/ui/button"
import { Textarea } from "@/components/ui/textarea"
import { contentTypeClass } from "@/lib/chrome-type"
import { resizeComposerArea } from "@/lib/composer-chrome"
import { afterImeSettles, enterSendsMessage, imeOwnsKey } from "@/lib/ime"
import { composerDraftFromStored, formatQuotedMessage, parseQuotedMessage } from "@/lib/quote"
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
  const quoted = parseQuotedMessage(block.text, block.uploads)
  const fileNotice = quoted.fileNotice ?? ""
  const editable = editDraft?.text ?? (fileNotice ? block.text.slice(0, -fileNotice.length) : block.text)
  const [items, setItems] = useState(() => composerDraftFromStored(editable).quotes)
  const [draft, setDraft] = useState(() => parseQuotedMessage(editable).body)
  const [removed, setRemoved] = useState<string[]>(() => editDraft?.removeImageIds ?? [])
  const [overflows, setOverflows] = useState(false)
  const images = block.images?.filter((image) => !removed.includes(image.id))
  const areaRef = useRef<HTMLTextAreaElement>(null)
  const composingRef = useRef(false)
  const cancelIme = useRef<(() => void) | null>(null)

  useEffect(() => {
    setRemoved(editDraft?.removeImageIds ?? [])
    const next = composerDraftFromStored(editable)
    setItems(next.quotes)
    setDraft(next.body)
  }, [editDraft, editable])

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
    const payload = items.length ? formatQuotedMessage(items, draft) : draft
    if (!payload.trim() && !images?.length && !fileNotice) return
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
      {quoted.quotes.length ? <InlineEditor value={{ text: draft, quotes: items }}
        initialCaret={draft.length} editLabel={t("transcript.editMessage")}
        className={cn(contentTypeClass, "min-h-[44px] max-h-[320px] overflow-y-auto")}
        change={next => { setDraft(next.text); setItems(next.quotes) }}
        send={submit} cancel={onCancelEdit}
      /> : <Textarea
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
      />}
      {quoted.fileNotice && <div className="whitespace-pre-wrap wrap-anywhere">{quoted.fileNotice.trim()}</div>}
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
            items.length === 0 &&
            !images?.length && !fileNotice
          }
          onClick={submit}
        >
          {t("transcript.resend")}
        </Button>
      </div>
    </div>
  )
}
