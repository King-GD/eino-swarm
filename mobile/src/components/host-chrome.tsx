import { usePhoneSettings } from "./phone-settings"
import { AccountButton } from "@/components/account-button"
import { usePhoneAccount } from "@/components/gateway-account-shell"
import { Capacitor } from "@capacitor/core"
import { Cable, Cloud, CloudOff, Menu, MessageSquare, Monitor, RefreshCw } from "lucide-react"
import { useEffect, useRef, useState } from "react"

import { Button } from "@/components/ui/button"
import { PCTimeoutSheet } from "@/components/pc-timeout-sheet"
import type { RemoteLink } from "@/lib/link"
import { VersionCheck } from "@/components/version-check"
import { cn } from "@/lib/cn"
import { webShellVersion } from "@/lib/app-update"
import { scrollBehavior } from "@/lib/motion"
import { localeSwitchLabel, t } from "@/lib/i18n"
import {
  pathIndicatorIcon,
  pathIndicatorKind,
  pathIndicatorTitleKey,
} from "@/lib/path-indicator"
import { linkLabel, type SavedLink } from "@/lib/store"
import { phonePCChoices } from "@/lib/phone-pcs"

export function HostChrome({
  hosts,
  activeFingerprint,
  path,
  connected = true,
  reconnecting = false,
  onSelect,
  onAdd,
  onUnlink,
  onToggleLocale,
  showChat = false,
  chatSelected = false,
  onSelectChat,
  onModels,
  onOpenAccount,
  onCheckHostUpdate,
  pcLink,
  onProjects,
}: {
  hosts: SavedLink[]
  activeFingerprint: string
  path: string
  connected?: boolean
  reconnecting?: boolean
  onSelect: (fingerprint: string) => void
  onAdd?: () => void
  onUnlink?: () => void
  onToggleLocale?: () => void
  /** Direct chat is enabled on this device and available in this mode. */
  showChat?: boolean
  chatSelected?: boolean
  onSelectChat?: () => void
  onModels?: () => void
  onOpenAccount?: () => void
  onCheckHostUpdate?: () => void
  onProjects?: () => void
  pcLink?: RemoteLink | null
}) {
  const account = usePhoneAccount()
  const { openSettings } = usePhoneSettings()
  const openAccount = onOpenAccount ?? account.openAccount
  const [menu, setMenu] = useState(false)
  const [versionCheck, setVersionCheck] = useState(false)
  const [timeoutsOpen, setTimeoutsOpen] = useState(false)
  useEffect(() => setTimeoutsOpen(false), [pcLink, activeFingerprint])
  const rail = useRef<HTMLDivElement>(null)
  const pathKind = pathIndicatorKind({ path, connected, reconnecting })
  const activeHost = hosts.find((host) => host.fingerprint === activeFingerprint)
  const canCheckUpdates = Capacitor.getPlatform() !== "ios"

  // Enough PCs and the row scrolls. A header that leaves the one you are
  // actually on past its edge names no PC at all.
  useEffect(() => {
    const chip = rail.current?.querySelector('[aria-selected="true"]')
    chip?.scrollIntoView?.({ behavior: scrollBehavior(), block: "nearest", inline: "nearest" })
  }, [activeFingerprint, hosts.length, chatSelected, showChat])

  return (
    // One row: which PC this is beats repeating the app's own name.
    <header className="relative flex h-12 shrink-0 items-center gap-1 border-b border-border px-1.5">
      <Button
        type="button"
        variant="ghost"
        className="size-9 shrink-0 px-0"
        aria-label={t("home.menu")}
        aria-expanded={menu}
        onClick={() => setMenu((open) => !open)}
      >
        <Menu className="size-5" aria-hidden />
      </Button>
      {menu ? (
        <>
          <button
            type="button"
            className="fixed inset-0 z-20 bg-foreground/20"
            aria-label={t("home.close")}
            onClick={() => setMenu(false)}
          />
          <div
            role="menu"
            className="absolute left-2 top-12 z-30 max-h-[calc(100dvh-4rem-env(safe-area-inset-top)-env(safe-area-inset-bottom))] w-56 overflow-y-auto rounded-xl border border-border bg-card p-1 shadow-lg"
          >
            {openAccount ? <MenuRow onClick={() => { setMenu(false); openAccount() }}>{t("account.title")}</MenuRow> : null}
            {openSettings ? <MenuRow onClick={() => { setMenu(false); openSettings() }}>{t("device.title")}</MenuRow> : null}
            {account.mode !== "account" && onAdd ? <MenuRow
              onClick={() => {
                setMenu(false)
                onAdd()
              }}
            >
              {t("home.addHost")}
            </MenuRow> : null}
            {pcLink && activeHost && !chatSelected ? <MenuRow onClick={() => { setMenu(false); setTimeoutsOpen(true) }}>{t("pcTimeouts.title")}</MenuRow> : null}
            {onProjects && !chatSelected ? <MenuRow onClick={() => { setMenu(false); onProjects() }}>{t("projects.manage")}</MenuRow> : null}
            {onCheckHostUpdate && activeHost && !chatSelected ? <MenuRow onClick={() => { setMenu(false); onCheckHostUpdate() }}>{t("hostUpdate.check")}</MenuRow> : null}
            {onModels && account.mode !== "account" ? (
              <MenuRow
                onClick={() => {
                  setMenu(false)
                  onModels()
                }}
              >
                {t("chat.models")}
              </MenuRow>
            ) : null}
            {account.mode !== "account" && onUnlink ? <MenuRow
              onClick={() => {
                setMenu(false)
                onUnlink()
              }}
            >
              {t("home.unlink")}
            </MenuRow> : null}
            {canCheckUpdates ? (
              <MenuRow
                onClick={() => {
                  setMenu(false)
                  setVersionCheck(true)
                }}
              >
                {t("update.check")}
              </MenuRow>
            ) : null}
            {onToggleLocale ? (
              <MenuRow
                onClick={() => {
                  setMenu(false)
                  onToggleLocale()
                }}
              >
                {localeSwitchLabel()}
              </MenuRow>
            ) : null}
            <p
              data-testid="app-version"
              className="px-3 pb-1 pt-2 text-xs text-muted-foreground"
            >
              {t("home.version", { version: webShellVersion() })}
            </p>
          </div>
        </>
      ) : null}
      {timeoutsOpen && pcLink && activeHost ? <PCTimeoutSheet link={pcLink} hostLabel={linkLabel(activeHost, hosts)} onClose={() => setTimeoutsOpen(false)} /> : null}
      {versionCheck ? <VersionCheck onClose={() => setVersionCheck(false)} /> : null}
      <h1 className="sr-only">{t("home.app")}</h1>
      <div
        ref={rail}
        role="tablist"
        aria-label={showChat ? t("home.nav") : t("home.hosts")}
        className="rail flex min-w-0 flex-1 items-center gap-1 overflow-x-auto"
      >
        {showChat ? (
          <button
            type="button"
            role="tab"
            aria-label={t("chat.tab")}
            aria-selected={chatSelected}
            className={cn(
              "inline-flex h-8 shrink-0 items-center gap-1.5 rounded-full px-2.5 text-[13px] font-medium",
              chatSelected
                ? "bg-primary text-primary-foreground"
                : "bg-muted text-muted-foreground",
            )}
            onClick={onSelectChat}
          >
            <MessageSquare className="size-3.5 shrink-0" aria-hidden />
            <span className="max-w-28 truncate">{t("chat.tab")}</span>
          </button>
        ) : null}
        {phonePCChoices(hosts, account.pcs?.hosts, account.pcs?.origin).map((host) => {
            const selected = !chatSelected && Boolean(host.fingerprint) && host.fingerprint === activeFingerprint
            const label = host.label || t("account.unnamedPC")
            return (
              <button
                key={host.id}
                type="button"
                role="tab"
                aria-label={label}
                aria-selected={selected}
                className={cn(
                  "inline-flex h-8 shrink-0 items-center gap-1.5 rounded-full px-2.5 text-[13px] font-medium",
                  selected
                    ? "bg-primary text-primary-foreground"
                    : "bg-muted text-muted-foreground",
                )}
                disabled={!host.enabled || host.online === false}
                onClick={() => {
                  if (host.fingerprint) onSelect(host.fingerprint)
                  else if (host.hostID) void account.pcs?.connect(host.hostID).catch(() => undefined)
                }}
              >
                <Monitor className="size-3.5 shrink-0" aria-hidden />
                <span className="max-w-28 truncate">{label}</span>
                {selected || host.online !== undefined ? (
                  // Color is liveness. The glyph distinguishes direct vs relay.
                  <span
                    className={cn(
                      "inline-flex size-3.5 shrink-0 items-center justify-center rounded-full",
                      selected && pathKind === "reconnecting"
                        ? "animate-pulse text-destructive"
                        : selected ? connected ? "text-[hsl(var(--online))]" : "text-muted-foreground" : host.online
                          ? "text-[hsl(var(--online))]"
                          : "text-muted-foreground",
                    )}
                    title={
                      !selected
                        ? t(host.online ? "account.online" : "account.offline")
                        : t(pathIndicatorTitleKey(pathKind))
                    }
                    aria-label={selected ? `path=${pathKind}` : t(host.online ? "account.online" : "account.offline")}
                  >
                    {selected ? <PathGlyph kind={pathKind} /> : (
                      <span className={cn("size-1.5 rounded-full", host.online ? "bg-[hsl(var(--online))]" : "bg-muted-foreground")} />
                    )}
                  </span>
                ) : null}
              </button>
            )
        })}
      </div>
      {openAccount ? <AccountButton onClick={openAccount} /> : null}
    </header>
  )
}

function PathGlyph({ kind }: { kind: ReturnType<typeof pathIndicatorKind> }) {
  const name = pathIndicatorIcon(kind)
  if (name === "cable") return <Cable className="size-3" aria-hidden />
  if (name === "refresh-cw") return <RefreshCw className="size-3" aria-hidden />
  if (name === "cloud-off") return <CloudOff className="size-3" aria-hidden />
  return <Cloud className="size-3" aria-hidden />
}

function MenuRow({ children, onClick }: { children: string; onClick: () => void }) {
  return (
    <button
      type="button"
      role="menuitem"
      className="flex h-10 w-full items-center rounded-lg px-3 text-left text-sm hover:bg-accent"
      onClick={onClick}
    >
      {children}
    </button>
  )
}
