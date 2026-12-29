import { Pencil, Trash2 } from "lucide-react"

import { InputThumbs } from "@/components/app/input-thumbs"
import { splitFileNotice } from "@/lib/quote"
import { QuotedMessageBody } from "@/components/app/quoted-message"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import type { Block } from "@/lib/transcript"
import { useT } from "@/lib/use-t"

/** Unread steering sits under the working line until the manager's next
 *  model round. Interrupt aborts the current manager tool so every bubble
 *  here lands now. The pencil pulls one caption into the composer and the
 *  caller retracts that bubble; Enter then queues it. Delete retracts one
 *  bubble so the model never sees it. An image-only steer has no words to
 *  queue, so it stays delete-only. */
export function QueuedSteers({
  blocks,
  revealIds,
  threadId,
  onPreempt,
  onRetract,
  onEdit,
}: {
  blocks: Block[]
  revealIds?: ReadonlySet<string>
  threadId?: string
  onPreempt: () => void
  onRetract: (seq: number) => void
  onEdit?: (text: string, seq: number) => void
}) {
  const t = useT()
  if (blocks.length === 0) return null
  return (
    <div
      data-testid="queued-steers"
      role="status"
      aria-label={t("transcript.queuedSteering")}
      className="mt-1 flex flex-col gap-1"
    >
      <div className="flex items-center justify-between">
        <span className="text-xs text-muted-foreground">{t("delivery.pending")}</span>
        <Button
          type="button"
          variant="ghost"
          size="sm"
          className="h-7 px-2"
          data-testid="queued-steer-interrupt"
          aria-label={t("transcript.interruptSteerNamed")}
          onClick={onPreempt}
        >
          {t("transcript.interruptSteer")}
        </Button>
      </div>
      {blocks.map((block) => (
        <QueuedSteerRow
          key={block.id}
          block={block}
          reveal={revealIds?.has(block.id)}
          threadId={threadId}
          onRetract={block.seq > 0 ? () => onRetract(block.seq) : undefined}
          onEdit={
            onEdit && block.seq > 0 && block.text.trim()
              ? () => onEdit(splitFileNotice(block.text, block.uploads).body, block.seq)
              : undefined
          }
        />
      ))}
    </div>
  )
}

function QueuedSteerRow({
  block,
  reveal,
  threadId,
  onRetract,
  onEdit,
}: {
  block: Block
  reveal?: boolean
  threadId?: string
  onRetract?: () => void
  onEdit?: () => void
}) {
  const t = useT()
  return (
    <div className="mb-2 flex w-full min-w-0 justify-end" data-testid="steer">
      <div className="flex min-w-0 max-w-[85%] items-start gap-2 rounded-2xl rounded-br-md border border-dashed border-border px-3 py-2 text-sm text-muted-foreground">
        <Badge variant="outline" className="mt-0.5 shrink-0">
          {t("transcript.steer")}
        </Badge>
        <div className="min-w-0 flex-1">
          <InputThumbs
            threadId={threadId}
            images={block.images}
            className={block.text ? "mb-1" : undefined}
          />
          {block.text ? <QuotedMessageBody text={block.text} uploads={block.uploads} reveal={reveal} /> : null}
        </div>
        {onEdit ? (
          <Button
            type="button"
            variant="ghost"
            size="icon-sm"
            data-testid="queued-steer-edit"
            aria-label={t("transcript.editSteer")}
            onClick={onEdit}
          >
            <Pencil />
          </Button>
        ) : null}
        {onRetract ? (
          <Button
            type="button"
            variant="ghost"
            size="icon-sm"
            data-testid="queued-steer-delete"
            aria-label={t("transcript.deleteSteerNamed")}
            onClick={onRetract}
          >
            <Trash2 />
          </Button>
        ) : null}
      </div>
    </div>
  )
}
