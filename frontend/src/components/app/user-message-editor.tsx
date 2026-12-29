import { useEffect, useState } from "react"

import { InputThumbs } from "@/components/app/input-thumbs"
import { InlineEditor } from "./inline-editor"
import { Button } from "@/components/ui/button"
import { contentTypeClass } from "@/lib/chrome-type"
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
  const quoted = parseQuotedMessage(block.text)
  const editable = editDraft?.text ?? block.text
  const [items, setItems] = useState(() => composerDraftFromStored(editable).quotes)
  const [draft, setDraft] = useState(() => parseQuotedMessage(editable).body)
  const [removed, setRemoved] = useState<string[]>(() => editDraft?.removeImageIds ?? [])
  const images = block.images?.filter((image) => !removed.includes(image.id))

  useEffect(() => {
    setRemoved(editDraft?.removeImageIds ?? [])
    const next = composerDraftFromStored(editable)
    setItems(next.quotes)
    setDraft(next.body)
  }, [editDraft, editable])

  const submit = () => {
    const payload = items.length ? formatQuotedMessage(items, draft) : draft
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
      <InlineEditor value={{ text: draft, quotes: items }}
        initialCaret={draft.length} editLabel={t("transcript.editMessage")}
        className={cn(contentTypeClass, "min-h-[44px] max-h-[320px] overflow-y-auto")}
        change={next => { setDraft(next.text); setItems(next.quotes) }}
        send={submit} cancel={onCancelEdit}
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
            items.length === 0 &&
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
