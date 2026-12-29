import { MemoMarkdown } from "@/components/app/markdown"
import { CopyButton } from "@/components/app/copy-button"
import { QuotedMessageBody, SentQuotes } from "@/components/app/quoted-message"
import { UserMessageEditor } from "@/components/app/user-message-editor"
import { Button } from "@/components/ui/button"
import { InputThumbs } from "@/components/app/input-thumbs"
import { MessageMeta } from "@/components/app/transcript-message-meta"
import { bindGraphTextSource } from "@/lib/graph/corrections"
import { contentTypeClass } from "@/lib/chrome-type"
import { displayQuotedText, parseQuotedMessage, quotedBodyOffset } from "@/lib/quote"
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

  threadId,
  reveal,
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
  const quoted = parseQuotedMessage(block.text, block.uploads)

  return (
    <div className="mb-2 mt-6 flex w-full min-w-0 justify-end first:mt-0" data-turn-nav={block.turnId}>
      <div className={cn("group/msg flex min-w-0 max-w-[85%] flex-col items-end", editing && "w-full")}>
        {editing ? (
          <UserMessageEditor
            block={block}
            threadId={threadId}
            editDraft={editDraft}
            onCancelEdit={onCancelEdit}
            onResend={onResend}
          />
        ) : (
          <>
            {quoted.quotes.length > 0 ? (
              <div data-testid="user-message" data-reveal-quotes={reveal} className="flex min-w-0 max-w-full flex-col items-end gap-1.5">
                <div className={cn(contentTypeClass, "wb-user-message min-w-0 max-w-full rounded-2xl rounded-br-md px-4 py-2.5")}>
                  <InputThumbs threadId={threadId} images={block.images} className={quoted.body ? "mb-2" : undefined} />
                  {quoted.body ? <div ref={(node) => {
                    const start = quotedBodyOffset(block.text)
                    graphEvidenceBody(node, start === undefined ? undefined : threadId, block, start === undefined ? undefined : { text: quoted.body, start })
                  }} className="md inline-request wrap-anywhere [&_p]:whitespace-pre-wrap"><MemoMarkdown text={quoted.body} /></div> : null}
                  <SentQuotes quotes={quoted.quotes} />
                  {quoted.fileNotice && <div className="whitespace-pre-wrap wrap-anywhere">{quoted.fileNotice.trim()}</div>}
                </div>
              </div>
            ) : (
              <div data-testid="user-message" className={cn(contentTypeClass, "wb-user-message min-w-0 max-w-full rounded-2xl rounded-br-md px-4 py-2.5")}>
                <InputThumbs threadId={threadId} images={block.images} className={block.text ? "mb-2" : undefined} />
                {block.text ? <div ref={(node) => graphEvidenceBody(node, threadId, block)}><QuotedMessageBody text={block.text} /></div> : null}
              </div>
            )}
            <MessageMeta at={block.at} timeTestId="user-message-time" timeFirst>
              {block.text ? <CopyButton text={displayQuotedText(block.text, block.uploads)} aria-label={t("transcript.copyMessage")} size="icon-2xs" className="text-muted-foreground" /> : null}
              {onBeginEdit && block.seq > 0 ? <Button type="button" variant="ghost" size="icon-2xs" aria-label={t("transcript.editMessage")} title={t("transcript.editMessage")} className="text-muted-foreground" onClick={onBeginEdit}><Pencil className="size-3" /></Button> : null}
            </MessageMeta>
          </>
        )}
      </div>
    </div>
  )
}
