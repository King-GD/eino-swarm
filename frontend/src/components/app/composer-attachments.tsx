import { Loader2, Paperclip, X } from "lucide-react"

import { Badge } from "@/components/ui/badge"
import type { LocalDraftFile } from "@/lib/composer-draft"
import { formatBytes } from "@/lib/utils"
import { useT } from "@/lib/use-t"

export function ComposerAttachments({
  files,
  uploading,
  disabled,
  onRemove,
}: {
  files: LocalDraftFile[]
  uploading?: boolean
  disabled?: boolean
  onRemove: (id: string) => void
}) {
  const t = useT()
  if (files.length === 0) return null
  return (
    <div
      data-slot="composer-selection"
      data-testid="composer-selection"
      aria-busy={uploading || undefined}
      className="flex max-h-[min(25vh,12rem)] flex-wrap items-center gap-2 overflow-y-auto px-3 pt-3 pb-1"
    >
      {files.map(item => (
        <Badge key={item.id} variant="outline" data-testid={item.kind === "image" ? "composer-images" : "composer-attachments"}
          className="h-auto min-w-0 max-w-full gap-1.5 py-1">
          {item.kind === "image" ? (
            <img src={item.previewUrl} alt={item.name} className="size-10 shrink-0 rounded object-cover" />
          ) : uploading ? (
            <Loader2 className="size-3 shrink-0 animate-spin" aria-hidden />
          ) : (
            <Paperclip className="size-3 shrink-0" aria-hidden />
          )}
          <span className="max-w-48 truncate" title={item.name}>{item.name}</span>
          <span className="shrink-0 text-muted-foreground">{formatBytes(item.size)}</span>
          <button
            type="button"
            aria-label={t("composer.removeNamed", { name: item.name })}
            disabled={disabled || uploading}
            onClick={() => onRemove(item.id)}
            className="grid size-5 shrink-0 place-items-center rounded hover:text-foreground disabled:pointer-events-none"
          >
            <X className="size-3" />
          </button>
        </Badge>
      ))}
    </div>
  )
}
