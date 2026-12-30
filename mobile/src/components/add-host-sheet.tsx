import { Sheet, SheetTitle } from "@/components/ui/sheet"
import { X } from "lucide-react"

import { AccountPcList } from "@/components/account-pc-list"
import { usePhoneAccount } from "@/components/gateway-account-shell"
import { ScanScreen } from "@/components/scan-screen"
import { Button } from "@/components/ui/button"
import { t } from "@/lib/i18n"

export function AddHostSheet({
  onURI,
  busy,
  error,
  onClose,
}: {
  onURI: (uri: string) => void
  busy?: boolean
  error?: string
  onClose: () => void
}) {
  const pcs = usePhoneAccount().pcs
  return (
    <Sheet onClose={onClose}
      className="relative z-10 max-h-[85%] overflow-y-auto rounded-t-2xl border border-border bg-background pb-[env(safe-area-inset-bottom)]"
    >
      <div className="flex items-center justify-between px-5 pb-1 pt-3">
        <SheetTitle className="text-lg font-semibold tracking-tight">
          {t("home.addHost")}
        </SheetTitle>
        <Button
          type="button"
          variant="ghost"
          className="size-10 shrink-0 px-0"
          aria-label={t("home.close")}
          onClick={onClose}
        >
          <X className="size-5" aria-hidden />
        </Button>
      </div>
      {pcs?.hosts.length ? (
        <section aria-labelledby="add-host-pcs" className="flex flex-col gap-2 px-5 pb-4">
          <h3 id="add-host-pcs" className="text-sm font-semibold">{t("account.addPcs")}</h3>
          <p className="text-xs text-muted-foreground">{t("account.addPcsHint")}</p>
          <AccountPcList hosts={pcs.hosts} onConnect={pcs.connect} />
        </section>
      ) : null}
      <ScanScreen embedded onURI={onURI} busy={busy} error={error} />
    </Sheet>
  )
}
