import { AlertTriangle, X } from "lucide-react"
import { type ReactNode, useCallback } from "react"
import { useShallow } from "zustand/react/shallow"

import { AccountSignIn } from "@/components/app/account-sign-in"
import { Header, type SideChatToggle } from "@/components/app/header"
import { Palette } from "@/components/app/palette"
import { SettingsDialog } from "@/components/app/settings-dialog"
import { Button } from "@/components/ui/button"
import { useT } from "@/lib/use-t"
import { useApp } from "@/store/app"
import { refreshMetaAndModels } from "@/store/app-models"
import { activeWake } from "@/store/app-schedule"
import { projectOf, useProjects } from "@/store/projects"
import { closeSettings, useSettingsSheet } from "@/store/settings-sheet"
import { useTerminal } from "@/store/terminal"

/** Settings is a full-page sheet. Keeping `open` off AppShell's state is
 *  the difference between painting the conversation and not: a setState
 *  there used to re-parse a 10k-block transcript on the same click.
 *  The tree stays mounted, and useCoveredTranscript stops streamed tokens
 *  from reconciling it until the sheet closes. */
export function SettingsIdleChrome({ children }: { children: ReactNode }) {
  const open = useSettingsSheet((s) => s.open)
  return (
    <div
      className="flex min-h-0 min-w-0 flex-1 flex-col overflow-hidden"
      hidden={open}
      inert={open || undefined}
    >
      {children}
    </div>
  )
}

export function isDark(theme: string): boolean {
  if (theme === "dark") return true
  if (theme === "light") return false
  return Boolean(window.matchMedia?.("(prefers-color-scheme: dark)").matches)
}

export function AppHeader({
  panelOpen,
  sidebarOpen,
  trafficInset,
  onTogglePanel,
  onToggleSidebar,
  onOpenTerminal,
  sideChat,
}: {
  panelOpen: boolean
  sidebarOpen: boolean
  trafficInset: boolean
  onTogglePanel: () => void
  onToggleSidebar: () => void
  onOpenTerminal: () => void
  sideChat?: SideChatToggle
}) {
  const threads = useApp((s) => s.threads)
  const activeId = useApp((s) => s.activeId)
  const status = useApp((s) => s.status)
  const schedules = useApp((s) => s.schedules)
  const connected = useApp((s) => s.connected)
  const projects = useProjects((s) => s.projects)
  const selectedId = useProjects((s) => s.selectedId)
  const terminalOpen = useTerminal((s) => s.open)
  const thread = threads.find((t) => t.id === activeId)
  // A draft belongs to the project the user picked; an open conversation
  // belongs to its own project, never to whatever is selected in the list.
  const scopeId = activeId ? thread?.project_id : selectedId
  const project = projectOf(projects, scopeId)
  return (
    <Header
      thread={thread}
      project={project}
      scopePending={Boolean(activeId && !thread) || Boolean(scopeId && !project)}
      status={status}
      waiting={Boolean(status.waiting) || Boolean(activeWake(schedules, activeId))}
      connected={connected || !activeId}
      panelOpen={panelOpen}
      sidebarOpen={sidebarOpen}
      trafficInset={trafficInset}
      onTogglePanel={onTogglePanel}
      onToggleSidebar={onToggleSidebar}
      onOpenTerminal={onOpenTerminal}
      sideChat={sideChat}
      terminalOpen={terminalOpen}
      terminalEnabled={Boolean(activeId || selectedId)}
    />
  )
}

export function ConfiguredBanner({ onConfigure }: { onConfigure: () => void }) {
  const t = useT()
  const meta = useApp((s) => s.meta)
  if (!meta || meta.configured) return null
  const fofa = meta.product_mode === "fofa"
  const state = meta.account_models?.state
  if (fofa && (!state || state === "signed_out")) return null
  // The server account leads; a model service of your own stays one click away.
  return (
    <div className="flex flex-wrap items-center gap-2 border-b border-border bg-running/10 px-4 py-2 text-(length:--chrome-font-size) motion-safe:animate-rise-in">
      <AlertTriangle className="size-4 shrink-0 text-running" />
      <span className="min-w-0 flex-1">
        {t("banner.unconfigured")}
      </span>
      <AccountSignIn compact />
      {fofa ? null : (
        <Button size="sm" variant="outline" onClick={onConfigure}>
          {t("banner.configure")}
        </Button>
      )}
    </div>
  )
}

export function ErrorBanner() {
  const t = useT()
  const error = useApp((s) => s.error)
  const setError = useApp((s) => s.setError)
  if (!error) return null
  return (
    <div className="flex items-start gap-2 border-b border-destructive/40 bg-destructive/10 px-4 py-2 text-(length:--chrome-font-size) text-destructive motion-safe:animate-rise-in">
      <AlertTriangle className="mt-0.5 size-4 shrink-0" />
      <span className="min-w-0 flex-1">{error}</span>
      <Button
        size="icon-sm"
        variant="ghost"
        aria-label={t("banner.dismiss")}
        onClick={() => setError(undefined)}
      >
        <X />
      </Button>
    </div>
  )
}

export function AppPalette({
  open,
  onOpenChange,
  onNew,
  onSettings,
  onToggleTheme,
  onToggleLocale,
  onToggleContentWidth,
  onToggleTranscriptMode,
  onToggleSidebar,
  onFind,
  onOpenTerminal,
}: {
  open: boolean
  onOpenChange: (open: boolean) => void
  onNew: () => void
  onSettings: () => void
  onToggleTheme: () => void
  onToggleLocale: () => void
  onToggleContentWidth: () => void
  onToggleTranscriptMode: () => void
  onToggleSidebar: () => void
  onFind: () => void
  onOpenTerminal: () => void
}) {
  const threads = useApp((s) => s.threads)
  const openThread = useApp((s) => s.openThread)
  return (
    <Palette
      open={open}
      onOpenChange={onOpenChange}
      threads={threads}
      onOpen={(id) => void openThread(id)}
      onNew={onNew}
      onSettings={onSettings}
      onToggleTheme={onToggleTheme}
      onToggleLocale={onToggleLocale}
      onToggleContentWidth={onToggleContentWidth}
      onToggleTranscriptMode={onToggleTranscriptMode}
      onToggleSidebar={onToggleSidebar}
      onFind={onFind}
      onOpenTerminal={onOpenTerminal}
    />
  )
}

export function AppSettings({
  trafficInset,
}: {
  trafficInset: boolean
}) {
  const open = useSettingsSheet((s) => s.open)
  const section = useSettingsSheet((s) => s.section)
  const focus = useSettingsSheet((s) => s.focus)
  const onOpenChange = useCallback((next: boolean) => {
    if (next) useSettingsSheet.setState({ open: true })
    else closeSettings()
  }, [])
  const meta = useApp((s) => s.meta)
  const theme = useApp((s) => s.theme)
  const setTheme = useApp((s) => s.setTheme)
  const locale = useApp((s) => s.locale)
  const setLocale = useApp((s) => s.setLocale)
  // A fresh object every snapshot is React 19 error 185: the window
  // never paints. Shallow keeps the same fields without a new identity.
  const appearance = useApp(
    useShallow((s) => ({
      font: s.font,
      uiFontSize: s.uiFontSize,
      contentFont: s.contentFont,
      fontSize: s.fontSize,
      codeFont: s.codeFont,
      codeFontSize: s.codeFontSize,
      contentWidth: s.contentWidth,
      transcriptMode: s.transcriptMode,
      palette: s.palette,
    })),
  )
  const setAppearance = useApp((s) => s.setAppearance)
  const refreshAfterSettings = useCallback(() => {
    // boot() reloads the thread list and reapplies chrome. Settings only
    // changed meta and models.
    void refreshMetaAndModels().catch(() => undefined)
  }, [])
  return (
    <SettingsDialog
      open={open}
      onOpenChange={onOpenChange}
      meta={meta}
      theme={theme}
      onThemeChange={setTheme}
      locale={locale}
      onLocaleChange={(next) => setLocale(next, { persist: false })}
      appearance={appearance}
      onAppearanceChange={(patch) => setAppearance(patch, { persist: false })}
      onSaved={refreshAfterSettings}
      trafficInset={trafficInset}
      initialSection={section}
      focusKey={focus}
    />
  )
}
