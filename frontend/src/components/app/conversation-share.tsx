import { Check, Copy, Link2, Link2Off, Loader2, RefreshCw } from "lucide-react"
import { useState, type ReactNode } from "react"

import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select"
import type { CreatedLink } from "@/lib/conversation-export"
import { remoteAccountName } from "@/lib/remote-account-name"
import { useConversationShare, type ShareActions } from "@/lib/use-conversation-share"
import { copyText } from "@/lib/copy-text"
import { useT } from "@/lib/use-t"

interface SharePanelProps extends ShareActions {
  onManage: () => void
  onReload: () => void
  back: ReactNode
  children: ReactNode
}

// Re-entering review mounts a fresh panel. No checked consent, account
// binding or link survives a change to the selected document.
export function SharePanel({ target, busy, setBusy, onPublished, onManage, onReload, back, children }: SharePanelProps) {
  const t = useT()
  const {
    account, days, confirmed, created, error, revoked, revoking, stale, uncertain,
    refresh, create, revoke, setConfirmed, setRevoking, changeExpiry,
  } = useConversationShare({ target, busy, setBusy, onPublished })
  const showReview = target !== undefined
  const date = (time: string) => new Date(time).toLocaleString(t.locale)
  return (
    <>
      {account ? (
        <p className="text-xs text-muted-foreground [overflow-wrap:anywhere]">
          <bdi className="font-medium text-foreground">{remoteAccountName({ state: "authorized", username: account.username, display_name: account.display_name })}</bdi> · {account.origin}
        </p>
      ) : !error && <p role="status">{t("export.connecting")}</p>}
      {showReview && !stale && children}
      {error && (
        <div className="flex flex-wrap items-center justify-between gap-2">
          <p role="alert" className="text-destructive">{t(error)}</p>
          {stale ? (
            <Button variant="outline" size="sm" onClick={onReload}><RefreshCw />{t("export.reload")}</Button>
          ) : !uncertain || !target ? (
            <Button variant="outline" size="sm" onClick={refresh}><RefreshCw />{t("export.retry")}</Button>
          ) : null}
        </div>
      )}
      {showReview && !error && account && (
        <>
          <div className="flex flex-wrap items-center justify-between gap-2">
            <span className="text-muted-foreground">{t("export.sharingCount", { n: target.selection.indices.length })}</span>
            <div className="flex items-center gap-2">
              {t("export.expiry")}
              <Select value={String(days)} disabled={busy} onValueChange={changeExpiry}>
                <SelectTrigger aria-label={t("export.expiry")} className="w-28"><SelectValue /></SelectTrigger>
                <SelectContent>
                  {[1, 7, 30].map(n => <SelectItem key={n} value={String(n)}>{n === 1 ? t("export.day") : t("export.days", { n })}</SelectItem>)}
                </SelectContent>
              </Select>
            </div>
          </div>
          <label className="flex cursor-pointer items-start gap-2">
            <input type="checkbox" className="mt-0.5 size-4 shrink-0 accent-primary" checked={confirmed}
              disabled={busy} onChange={e => setConfirmed(e.target.checked)} />
            {t("export.ack")}
          </label>
        </>
      )}
      {created && <LinkReceipt link={created} />}
      {revoked && <p role="status" className="flex items-center gap-2"><Check className="size-4" />{t("export.revoked")}</p>}
      {!showReview && account && (
        <div className="min-h-20 max-h-[48dvh] overflow-y-auto rounded-lg border">
          <h3 className="bg-muted/40 px-3 py-2 font-medium">{t("export.active")} · {account.shares.length}</h3>
          {account.shares.length === 0 && <p className="p-4 text-center text-muted-foreground">{t("export.none")}</p>}
          {account.shares.map(item => (
            <div className="flex flex-wrap items-center justify-between gap-2 border-t p-3" key={item.id}>
              <div className="min-w-0">
                <p className="font-medium [overflow-wrap:anywhere]">{item.title || t("sidebar.untitled")}</p>
                <p className="text-xs text-muted-foreground">{t("export.createdAt", { date: date(item.created_at) })}</p>
                <p className="text-xs text-muted-foreground">{t("export.expires", { date: date(item.expires_at) })}</p>
              </div>
              {item.id === revoking ? (
                <div className="flex gap-2">
                  <Button variant="ghost" size="sm" disabled={busy} onClick={() => setRevoking("")}>{t("project.cancel")}</Button>
                  <Button variant="destructive" size="sm" disabled={busy} onClick={() => void revoke(item)}>
                    {busy && <Loader2 className="animate-spin" />}{t("export.revokeConfirm")}
                  </Button>
                </div>
              ) : (
                <Button variant="outline" size="sm" disabled={busy} onClick={() => setRevoking(item.id)}>
                  <Link2Off />{t("export.revoke")}
                </Button>
              )}
            </div>
          ))}
        </div>
      )}
      <div className="flex shrink-0 flex-wrap items-center justify-between gap-2">
        {back}
        {showReview && account && !error && (
          <Button disabled={!confirmed || busy} onClick={() => void create()}>
            {busy ? <Loader2 className="animate-spin" /> : <Link2 />}{t("export.create")}
          </Button>
        )}
        {showReview && uncertain && <Button variant="outline" onClick={onManage}>{t("export.manage")}</Button>}
        {!showReview && !created && !error && account && <Button variant="ghost" size="sm" disabled={busy} onClick={refresh}><RefreshCw />{t("export.refresh")}</Button>}
      </div>
    </>
  )
}

function LinkReceipt({ link }: { link: CreatedLink }) {
  const t = useT()
  const [copied, setCopied] = useState<boolean>()
  return (
    <div className="space-y-2 rounded-lg border p-3">
      <p role="status" className="flex items-center gap-1.5 font-medium"><Check className="size-4" />{t("export.receipt")}</p>
      <div className="flex items-center gap-2">
        <Input readOnly aria-label={t("export.share")} value={link.url} onFocus={event => event.target.select()} />
        <Button size="sm" onClick={async () => setCopied(await copyText(link.url))}>
          {copied ? <Check /> : <Copy />}{t(copied ? "panel.copied" : "export.copy")}
        </Button>
      </div>
      <p className="text-xs text-muted-foreground">{t(copied === false ? "export.copyFailed" : "export.once")}</p>
    </div>
  )
}
