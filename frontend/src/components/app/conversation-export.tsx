import { ArrowLeft, Check, FileDown, FileText, Link2, Loader2, RefreshCw } from "lucide-react"
import { useEffect, useState } from "react"

import { Button } from "@/components/ui/button"
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle } from "@/components/ui/dialog"
import type { ConversationPreview } from "@/lib/conversation-export"
import { useExportDialog } from "@/lib/use-conversation-export"
import { useT } from "@/lib/use-t"
import { closeConversationExport, useConversationExport } from "@/store/conversation-export"
import { SharePanel } from "./conversation-share"

export function ConversationExportHost({ blocked = false }: { blocked?: boolean }) {
  const target = useConversationExport(s => s.target)
  useEffect(() => {
    if (blocked && target) closeConversationExport()
  }, [blocked, target])
  if (!target || blocked) return null
  return <ExportDialog key={target.threadID ?? "manage"} threadID={target.threadID} />
}

function ExportDialog({ threadID }: { threadID?: string }) {
  const t = useT()
  const {
    view, published, preview, chosen, includeTitle, pending, error, notice, total, busy, title, stale, disabled,
    switchTo, reload, download, toggle, selectAll, review, setIncludeTitle, setSharing, onPublished,
  } = useExportDialog(threadID)
  const back = threadID && view !== "select" ? (
    <Button variant="ghost" size="sm" disabled={busy} onClick={() => switchTo("select")}>
      <ArrowLeft />{t("export.back")}
    </Button>
  ) : null

  return (
    <Dialog open onOpenChange={open => { if (!open && !busy) closeConversationExport() }}>
      <DialogContent hideClose={busy} data-testid="conversation-export"
        className="flex max-h-[90dvh] w-[calc(100%-2rem)] max-w-2xl flex-col gap-3 overflow-y-auto p-4 text-sm sm:p-6">
        <DialogHeader className="shrink-0 gap-2 pr-5">
          <DialogTitle>{t((published || view === "manage") ? "export.manage" : view === "review" ? "export.review" : "export.open")}</DialogTitle>
          <DialogDescription>{t((published || view === "manage") ? "export.manageHint" : view === "review" ? "export.warning" : "export.scope")}</DialogDescription>
        </DialogHeader>
        {view === "select" ? (
          <>
            {!preview ? !error && <p role="status">{t("export.loading")}</p> : total === 0 ? (
              <p className="py-4 text-muted-foreground">{t("export.empty")}</p>
            ) : (
              <>
                <div className="flex flex-wrap items-center justify-between gap-1">
                  <span className="text-muted-foreground">{t("export.count", { n: chosen.size, total })}</span>
                  <div className="flex items-center gap-1">
                    <Button variant="ghost" size="sm" disabled={busy || chosen.size === total}
                      onClick={() => selectAll(true)}>{t("export.all")}</Button>
                    <Button variant="ghost" size="sm" disabled={busy || !chosen.size}
                      onClick={() => selectAll(false)}>{t("export.clear")}</Button>
                  </div>
                </div>
                <div className="min-h-32 max-h-[48dvh] overflow-y-auto rounded-lg border">
                  {preview.title && (
                    <label className="flex cursor-pointer items-start gap-3 border-b bg-muted/40 p-3">
                      <input type="checkbox" className="mt-1 size-4 shrink-0 accent-primary" aria-label={t("export.include")}
                        checked={includeTitle} disabled={busy} onChange={e => setIncludeTitle(e.target.checked)} />
                      <span className="min-w-0">
                        <span className="block text-xs text-muted-foreground">{t("export.include")}</span>
                        <span className="font-semibold whitespace-pre-wrap [overflow-wrap:anywhere]">{preview.title}</span>
                      </span>
                    </label>
                  )}
                  <MessageList preview={preview} chosen={chosen} disabled={busy} toggle={toggle} />
                </div>
              </>
            )}
            {error && (
              <div className="flex items-center justify-between gap-2">
                <span role="alert" className="text-destructive">{t(error)}</span>
                {(stale || !preview) && <Button variant="outline" size="sm" onClick={reload}><RefreshCw />{t("export.reload")}</Button>}
              </div>
            )}
            {notice && <p role="status" className="flex items-center gap-1.5 text-muted-foreground"><Check className="size-4" />{t(notice)}</p>}
            <div className="flex shrink-0 flex-wrap items-center justify-end gap-2">
              <Button variant="ghost" className="mr-auto" size="sm" disabled={busy} onClick={() => switchTo("manage")}>
                {t("export.manage")}
              </Button>
              {!!total && (
                <>
                  <Button variant="outline" size="sm" disabled={disabled} onClick={() => void download("pdf")}>
                    {pending === "pdf" ? <Loader2 className="animate-spin" /> : <FileDown />}{t("export.pdf")}
                  </Button>
                  <Button variant="outline" size="sm" disabled={disabled} onClick={() => void download("markdown")}>
                    {pending === "markdown" ? <Loader2 className="animate-spin" /> : <FileText />}{t("export.md")}
                  </Button>
                  <Button size="sm" disabled={disabled} onClick={() => switchTo("review")}><Link2 />{t("export.share")}</Button>
                </>
              )}
            </div>
          </>
        ) : (
          <SharePanel key={view} target={review}
            busy={busy} setBusy={setSharing}
            onPublished={onPublished} onManage={() => switchTo("manage")} onReload={reload} back={back}>
            {review && preview && (
              <div className="min-h-24 max-h-[39dvh] overflow-y-auto rounded-lg border">
                {title && <p className="border-b bg-muted/40 p-3 font-semibold whitespace-pre-wrap [overflow-wrap:anywhere]">{title}</p>}
                <MessageList preview={preview} chosen={chosen} />
              </div>
            )}
          </SharePanel>
        )}
      </DialogContent>
    </Dialog>
  )
}

// The review renders inert source text, including URLs and HTML, so reading
// the selection never contacts a server named in a message.
function MessageList({ preview, chosen, disabled, toggle }: {
  preview: ConversationPreview
  chosen: Set<number>
  disabled?: boolean
  toggle?: (index: number) => void
}) {
  const t = useT()
  const [limit, setLimit] = useState(100)
  const indices = toggle ? preview.messages.map((_, i) => i) : [...chosen].sort((a, b) => a - b)
  return (
    <div className="divide-y">
      {indices.slice(0, limit).map(i => {
        const message = preview.messages[i]
        const label = t(message.role === "user" ? "export.user" : "export.assistant") + " " + (i + 1)
        return (
          <div key={i} className="flex items-start gap-3 p-3">
            {toggle && <input type="checkbox" aria-label={label} className="mt-0.5 size-4 shrink-0 cursor-pointer accent-primary"
              checked={chosen.has(i)} disabled={disabled} onChange={() => toggle(i)} />}
            <div className="min-w-0 flex-1">
              <div className="mb-1 text-xs font-medium text-muted-foreground">{label}</div>
              <p dir="auto" className="select-text whitespace-pre-wrap [overflow-wrap:anywhere]">{message.text}</p>
            </div>
          </div>
        )
      })}
      {limit < indices.length && (
        <Button variant="ghost" className="w-full" onClick={() => setLimit(n => n + 100)}>{t("export.more")}</Button>
      )}
    </div>
  )
}
