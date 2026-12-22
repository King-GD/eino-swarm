import { useEffect, useRef, useState } from "react"

import { MemoMarkdown } from "@/components/app/markdown"
import { CopyButton } from "@/components/app/copy-button"
import { QuotedMessageBody, QuotedMessageChip, QuoteSnippet } from "@/components/app/quoted-message"
import { Button } from "@/components/ui/button"
import { Textarea } from "@/components/ui/textarea"
import { InputThumbs } from "@/components/app/input-thumbs"
import { MessageMeta } from "@/components/app/transcript-message-meta"
import { bindGraphTextSource } from "@/lib/graph/corrections"
import { afterImeSettles, enterSendsMessage, imeOwnsKey } from "@/lib/ime"
import { contentTypeClass } from "@/lib/chrome-type"
import { displayQuotedText, formatQuotedMessage, parseQuotedMessage, quotedBodyOffset } from "@/lib/quote"
import type { Block } from "@/lib/transcript"
import { cn } from "@/lib/utils"
import { Pencil } from "lucide-react"
import { useT } from "@/lib/use-t"

function graphEvidenceBody(node: Element | null, threadId: string | undefined, block: Block, display?: { text: string; start: number }) {
  bindGraphTextSource(node, threadId && block.turnId && !block.streaming && !block.quiet
    ? { threadId, turnId: block.turnId, seq: block.seq, rawText: block.text, displayText: display?.text, displayStart: display?.start }
    : undefined)
}

export function UserMessage({
  block,
  reveal,
  threadId,
  editing,
  editDraft,
  onBeginEdit,
  onCancelEdit,
  onResend,
}: {
  block: Block
  reveal?: boolean
  threadId?: string
  editing?: boolean
  editDraft?: { text: string; removeImageIds?: string[] }
  onBeginEdit?: () => void
  onCancelEdit?: () => void
  onResend?: (text: string, seq: number, removeImageIds?: string[]) => void
}) {
  const t = useT()
  const quoted = parseQuotedMessage(block.text)
  const [draft, setDraft] = useState(quoted.quotes.length > 0 ? quoted.body : block.text)
  const [removed, setRemoved] = useState<string[]>([])
  const images = block.images?.filter((image) => !removed.includes(image.id))
  const composingRef = useRef(false)
  const cancelIme = useRef<(() => void) | null>(null)
  useEffect(() => {
    if (!editing) return
    setRemoved(editDraft?.removeImageIds ?? [])
    const text = editDraft?.text ?? block.text
    const next = parseQuotedMessage(text)
    setDraft(next.quotes.length > 0 ? next.body : text)
  }, [editing, editDraft, block.text])
  useEffect(() => () => cancelIme.current?.(), [])

  const submit = () => {
    const next = parseQuotedMessage(block.text)
    const payload = next.quotes.length > 0 ? formatQuotedMessage(next.quotes, draft) : draft
    if (!payload.trim() && !images?.length) return
    onCancelEdit?.()
    if (removed.length) onResend?.(payload, block.seq, removed)
    else onResend?.(payload, block.seq)
  }

  return (
    <div className="mb-2 mt-6 flex w-full min-w-0 justify-end first:mt-0" data-turn-nav={block.turnId}>
      <div className="group/msg flex min-w-0 max-w-[85%] flex-col items-end">
        {editing ? (
          <div data-testid="user-message-editor" className="w-[min(100%,28rem)] rounded-2xl border border-border bg-secondary px-3 py-2">
            <InputThumbs threadId={threadId} images={images} onRemove={(id) => setRemoved((ids) => [...ids, id])} className={draft || quoted.quotes.length > 0 ? "mb-2" : undefined} />
            {quoted.quotes.length > 0 ? (
              <ul className="mb-2 flex flex-col gap-1.5">
                {quoted.quotes.map((q, i) => <li key={`${i}-${q.text.slice(0, 24)}`}><QuoteSnippet index={i} text={q.text} note={q.note} /></li>)}
              </ul>
            ) : null}
            <Textarea
              autoFocus
              data-edit-draft="true"
              aria-label={t("transcript.editMessage")}
              value={draft}
              rows={4}
              className={cn(contentTypeClass, "min-h-18 border-0 bg-transparent px-1 py-1 text-secondary-foreground shadow-none focus-visible:ring-0")}
              onChange={(e) => setDraft(e.target.value)}
              onCompositionStart={() => { cancelIme.current?.(); composingRef.current = true }}
              onCompositionEnd={() => { cancelIme.current?.(); cancelIme.current = afterImeSettles(() => { composingRef.current = false; cancelIme.current = null }) }}
              onKeyDown={(e) => {
                if (imeOwnsKey(e.nativeEvent, composingRef.current)) return
                if (e.key === "Escape") { e.preventDefault(); onCancelEdit?.(); return }
                if (!enterSendsMessage(e.nativeEvent, composingRef.current)) return
                e.preventDefault(); submit()
              }}
            />
            <div className="mt-2 flex justify-end gap-2">
              <Button type="button" variant="outline" size="sm" onClick={onCancelEdit}>{t("transcript.cancelEdit")}</Button>
              <Button type="button" size="sm" disabled={!draft.trim() && quoted.quotes.length === 0 && !images?.length} onClick={submit}>{t("transcript.resend")}</Button>
            </div>
          </div>
        ) : (
          <>
            {quoted.quotes.length > 0 ? (
              <div data-testid="user-message" className="flex min-w-0 max-w-full flex-col items-end gap-1.5">
                <QuotedMessageChip quotes={quoted.quotes} align="right" reveal={reveal} />
                {quoted.body || (block.images && block.images.length > 0) ? (
                  <div className={cn(contentTypeClass, "wb-user-message min-w-0 max-w-full rounded-2xl rounded-br-md px-4 py-2.5")}>
                    <InputThumbs threadId={threadId} images={block.images} className={quoted.body ? "mb-2" : undefined} />
                    {quoted.body ? <div ref={(node) => {
                      const start = quotedBodyOffset(block.text)
                      graphEvidenceBody(node, start === undefined ? undefined : threadId, block, start === undefined ? undefined : { text: quoted.body, start })
                    }} className="md wrap-anywhere [&_p]:whitespace-pre-wrap"><MemoMarkdown text={quoted.body} /></div> : null}
                  </div>
                ) : null}
              </div>
            ) : (
              <div data-testid="user-message" className={cn(contentTypeClass, "wb-user-message min-w-0 max-w-full rounded-2xl rounded-br-md px-4 py-2.5")}>
                <InputThumbs threadId={threadId} images={block.images} className={block.text ? "mb-2" : undefined} />
                {block.text ? <div ref={(node) => graphEvidenceBody(node, threadId, block)}><QuotedMessageBody text={block.text} /></div> : null}
              </div>
            )}
            <MessageMeta at={block.at} timeTestId="user-message-time" timeFirst>
              {block.text ? <CopyButton text={displayQuotedText(block.text)} aria-label={t("transcript.copyMessage")} size="icon-2xs" className="text-muted-foreground" /> : null}
              {onBeginEdit && block.seq > 0 ? <Button type="button" variant="ghost" size="icon-2xs" aria-label={t("transcript.editMessage")} title={t("transcript.editMessage")} className="text-muted-foreground" onClick={onBeginEdit}><Pencil className="size-3" /></Button> : null}
            </MessageMeta>
          </>
        )}
      </div>
    </div>
  )
}
