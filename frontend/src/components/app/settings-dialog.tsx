import { CapabilityNotice } from "./capability-notice"
import { refreshCapabilities } from "@/lib/refresh-capabilities"
import {
  Archive,
  ArrowLeft,
  Cpu,
  Library,
  Loader2,
  Palette,
  Search,
  Smartphone,
  UserRound,
  Workflow,
  Wrench,
} from "lucide-react"
import { useEffect, useMemo, useRef, useState } from "react"

import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select"
import { MemorySettings, memorySettingsSearch } from "@/components/app/memory-settings"
import { ModelsTab } from "@/components/app/model-settings"
import { speechSettingsSearch, speechVoiceLabels } from "@/components/app/settings-speech"
import { GeneralTab } from "@/components/app/settings-general"
import { PersonalityTab } from "@/components/app/settings-personality"
import { BackupTab } from "@/components/app/settings-backup"
import { RemoteTab } from "@/components/app/settings-remote"
import { SwarmTab } from "@/components/app/settings-swarm"
import { matchesBuiltinTool, ToolsSettings } from "@/components/app/settings-tools"
import { mcpSettingsSearch } from "@/components/app/settings-mcp"
import { SettingsPage, SettingsSection, settingsMatch } from "@/components/app/settings-field"
import { Button } from "@/components/ui/button"
import { SurfaceProvider } from "@/components/ui/surface"
import {
  Dialog,
  DialogContent,
  DialogTitle,
} from "@/components/ui/dialog"
import { Input } from "@/components/ui/input"
import { api } from "@/lib/api"
import { normalizeAppearance, normalizeUISettings, type Appearance } from "@/lib/appearance"
import { chromeTypeClass } from "@/lib/chrome-type"
import type { LocalePref } from "@/lib/i18n"
import { SettingsPersist } from "@/lib/settings-persist"
import { resolveProviderToolsDrafts, type ProviderToolsDrafts } from "@/lib/provider-tools"
import { defaultRemoteSettings, type Meta, type RemoteSettings, type RemoteStatus, type Settings, type ToolDescriptor } from "@/lib/types"
import { cn } from "@/lib/utils"
import { useT, type Translate } from "@/lib/use-t"
import { useApp, type Theme } from "@/store/app"
import { errorMessage, toastError, useToasts } from "@/store/toasts"

/** Scrollport for the right-hand page.
 *  `overflow-y-auto` does not replace TabsContent's `overflow-hidden`
 *  (twMerge treats them as different groups), so a 1px outline at the
 *  bottom is clipped. `overflow-auto` does replace it; `pb-1` keeps the
 *  last outline inside the clip edge. `relative` keeps the hidden native
 *  `<select>` Radix adds inside the form positioned in this scrollport;
 *  otherwise one below the fold overflows the fixed sheet and scrolls the
 *  rail with Back to app off screen. */
const settingsScrollTab = cn(
  "thin-scrollbar relative flex min-h-0 flex-1 flex-col overflow-auto overscroll-contain pb-1",
  "text-(length:--chrome-font-size) text-card-foreground",
)

/** How long "Saved" stays after a write lands. A failure or an unsaved
 *  draft keeps its notice until the next edit answers it. */
const SAVED_NOTICE_MS = 2500

/** How long a deep-linked settings row keeps its landing wash before fading out. */
const LANDED_HIGHLIGHT_MS = 2200

function sections(t: Translate) {
  const speechKeys = `${speechSettingsSearch} ${speechVoiceLabels.map(label => t(label)).join(" ")} ${t("speech.advanced")} ${t("speech.recordingFormat")} ${t("speech.duration")} ${t("speech.inputTimeout")} ${t("speech.outputTimeout")} ${t("speech.outputFormat")} ${t("speech.streamFormat")} ${t("speech.speed")}`
  return [
    {
      id: "general",
      label: t("settings.nav.general"),
      icon: Palette,
      keys: "appearance theme light dark palette zwai fofa fofa one font size serif mono width full wide standard comfortable transcript user developer compact 语言 中文 english 外观 主题 配色 字体 字号 UI 正文 代码 铺满 宽屏 标准 宽度 用户 开发 精简",
    },
    {
      id: "personality",
      label: t("settings.nav.personality"),
      icon: UserRound,
      keys: "personality preferences tone style 人设 个性化 偏好 语气",
    },
    {
      id: "models",
      label: t("settings.nav.models"),
      icon: Cpu,
      keys: `provider endpoint api key base url responses cloud builtin tools discover auxiliary title compact context window timeout first byte model embedding semantic search 模型 提供商 云端 内置 工具 嵌入 语义 搜索 首字节 等待 超时 ${speechKeys} translation prediction suggestion graph title naming 翻译 建议 图谱 自动命名 知识库`,
    },
    {
      id: "swarm",
      label: t("settings.nav.swarm"),
      icon: Workflow,
      keys: `sub-agent timeout rounds manager compact context goal title concurrent max completion tokens output 集群 输出 上限 ${t("settings.swarm.firstByteTimeout")} ${t("settings.swarm.streamIdleTimeout")} ${t("settings.swarm.agentTimeout")}`,
    },
    {
      id: "tools",
      label: t("settings.nav.tools"),
      icon: Wrench,
      keys: `proxy http https search fetch exec shell 工具 代理 ${mcpSettingsSearch}`,
    },
    {
      id: "memory",
      label: t("settings.nav.memory"),
      icon: Library,
      keys: memorySettingsSearch(t),
    },
    {
      id: "remote",
      label: t("settings.nav.remote"),
      icon: Smartphone,
      keys: "phone remote pair awake sleep model device account sign in account gateway 手机 远程 配对 唤醒 休眠 型号 账号 登录 网关",
    },
    {
      id: "backup",
      label: t("settings.nav.backup"),
      icon: Archive,
      keys: "backup restore snapshot credentials project 备份 还原 凭据 项目",
    },
  ] as const
}

export type SettingsSectionId = ReturnType<typeof sections>[number]["id"] | "speech"

/** Sidebar, ⌘, and ⌘K open here. Model picker / unconfigured banner pass
 *  `models` because that is the page they were already talking about. */
export const SETTINGS_HOME_SECTION: SettingsSectionId = "general"

/** Matches the left rail. The desktop title-bar strip paints the same
 *  column so the sidebar colour runs under the traffic lights. */
const RAIL_WIDTH = "w-56"

/** Empty strip matching native InvisibleTitleBarHeight.
 *  Settings covers the app header, so without this the lights sit on Back to
 *  app. */
function SettingsTitlebar() {
  return (
    <div
      data-drag-region
      data-testid="settings-titlebar" data-slot="settings-titlebar"
      className="flex h-(--macos-titlebar-height) shrink-0"
    >
      <div
        className={cn(
          RAIL_WIDTH,
          "shrink-0 border-r border-sidebar-border bg-sidebar",
        )}
      />
      <div className="min-w-0 flex-1 bg-background" />
    </div>
  )
}

function publishComposerPredictions(settings: Settings) {
  const value = settings.swarm.composer_predictions
  if (typeof value !== "boolean") return
  const meta = useApp.getState().meta
  if (!meta) return
  useApp.setState({
    meta: { ...meta, swarm: { ...meta.swarm, composer_predictions: value } },
  })
}

export function SettingsDialog({
  open,
  onOpenChange,
  meta,
  theme,
  onThemeChange,
  onSaved,
  trafficInset,
  locale,
  onLocaleChange,
  appearance,
  onAppearanceChange,
  initialSection = SETTINGS_HOME_SECTION,
  focusKey = "",
}: {
  open: boolean
  onOpenChange: (open: boolean) => void
  meta?: Meta
  theme: Theme
  onThemeChange: (t: Theme) => void
  onSaved: () => void
  /** Desktop macOS: reserve the native title bar so Back to app is below
   *  the traffic lights, the way Codex does. */
  trafficInset?: boolean
  locale: LocalePref
  onLocaleChange: (l: LocalePref) => void
  appearance: Appearance
  onAppearanceChange: (patch: Partial<Appearance>) => void
  initialSection?: SettingsSectionId
  /** data-settings-key to scroll into view. Empty leaves focus alone. */
  focusKey?: string
}) {
  const t = useT()
  const tRef = useRef(t)
  tRef.current = t
  const nav = useMemo(() => sections(t), [t.locale])
  const [settings, setSettings] = useState<Settings>()
  const settingsRef = useRef(settings)
  settingsRef.current = settings
  const [accountUpdating, setAccountUpdating] = useState(false)
  const [accountRemoteUnknown, setAccountRemoteUnknown] = useState(false)
  const accountUpdatingRef = useRef(false)
  const accountOperation = useRef<Promise<RemoteStatus> | undefined>(undefined)
  const [toolsDrafts, setToolsDrafts] = useState<ProviderToolsDrafts>({})
  const toolsDraftsRef = useRef<ProviderToolsDrafts>({})
  const [catalog, setCatalog] = useState<ToolDescriptor[]>([])
  const [query, setQuery] = useState("")
  const [section, setSection] = useState<Exclude<SettingsSectionId, "speech">>(initialSection === "speech" ? "models" : initialSection)
  const formRef = useRef<HTMLFormElement>(null)
  // One landing per open. Settings writes and the search box both re-render
  // this sheet; focusing again would yank the caret back to the deep link.
  const landedFocus = useRef("")
  const landedRow = useRef<HTMLElement | null>(null)
  const landedTimer = useRef<number | undefined>(undefined)

  const clearLanded = () => {
    if (landedTimer.current !== undefined) {
      window.clearTimeout(landedTimer.current)
      landedTimer.current = undefined
    }
    if (landedRow.current) {
      delete landedRow.current.dataset.settingsLanded
      landedRow.current = null
    }
  }

  // `invalid` is a draft the sheet refuses to submit (a rejected tool JSON,
  // for example). It reads the same as a failed write, but it must not claim a
  // request was made, and it clears as soon as the draft is valid again.
  const [saveState, setSaveState] = useState<"saving" | "saved" | "failed" | "invalid">()
  useEffect(() => {
    if (saveState !== "saved") return
    const timer = window.setTimeout(() => setSaveState(undefined), SAVED_NOTICE_MS)
    return () => window.clearTimeout(timer)
  }, [saveState])

  const onSavedRef = useRef(onSaved)
  onSavedRef.current = onSaved
  const localeRef = useRef(locale)
  localeRef.current = locale
  const persistRef = useRef<SettingsPersist | null>(null)
  const seenProviderIds = useRef(new Set<string>())
  const openEpoch = useRef(0)
  const leavingRef = useRef(false)
  if (!persistRef.current) {
    persistRef.current = new SettingsPersist(async (patch) => {
      try {
        await api.saveSettings(patch)
        useToasts.getState().dismiss("settings:save")
        onSavedRef.current()
      } catch (e) {
        toastError(errorMessage(e), {
          id: "settings:save",
          title: tRef.current("settings.saveFailed"),
        })
        throw e
      }
    })
    persistRef.current.onStatus = setSaveState
  }

  useEffect(() => {
    if (!open) return
    useToasts.getState().dismiss("settings:save")
    useToasts.getState().dismiss("settings:load")
    setSaveState(undefined)
    setQuery("")
    setSection(initialSection === "speech" ? "models" : initialSection)
    setSettings(undefined)
    setAccountRemoteUnknown(false)
    let cancelled = false
    openEpoch.current++
    // Reopening must read after this dialog's older writes settle. A late GET
    // from a previous open must not replace the new draft or its baseline.
    void Promise.resolve(accountOperation.current).catch(() => undefined)
      .then(() => persistRef.current!.flush().catch(() => undefined))
      .then(() => cancelled ? undefined : refreshCapabilities().catch(() => undefined))
      .then(() => cancelled ? undefined : Promise.all([api.settings(), api.tools()]))
      .then((loaded) => {
        if (cancelled || !loaded) return
        const [s, tools] = loaded
        const loadedSettings = resolveProviderToolsDrafts(s, {}).settings
        persistRef.current!.seed(loadedSettings)
        seenProviderIds.current = new Set(loadedSettings.models.providers.map((provider) => provider.id))
        toolsDraftsRef.current = {}
        setToolsDrafts({})
        setSettings(loadedSettings)
        setCatalog(tools.catalog)
      })
      .catch((e) => {
        if (cancelled) return
        toastError(errorMessage(e), {
          id: "settings:load",
          title: tRef.current("settings.loadFailed"),
        })
      })
    return () => { cancelled = true; openEpoch.current++ }

  }, [open, initialSection])

  useEffect(() => {
    persistRef.current?.setLocale(locale)
  }, [locale])

  useEffect(() => {
    return () => {
      clearLanded()
      persistRef.current?.dispose()
    }
  }, [])

  const apply = (next: Settings, nextLocale = localeRef.current) => {
    if (accountUpdatingRef.current) return
    const providerIds = new Set(next.models.providers.map((provider) => provider.id))
    for (const id of providerIds) seenProviderIds.current.add(id)
    if (settingsRef.current) {
      for (const provider of settingsRef.current.models.providers) seenProviderIds.current.add(provider.id)
    }
    toolsDraftsRef.current = Object.fromEntries(
      Object.entries(toolsDraftsRef.current).filter(([id]) => providerIds.has(id)),
    )
    setToolsDrafts(toolsDraftsRef.current)
    const resolved = resolveProviderToolsDrafts(next, toolsDraftsRef.current)
    settingsRef.current = resolved.settings
    setSettings(resolved.settings)
    publishComposerPredictions(resolved.settings)
    useToasts.getState().dismiss("settings:save")
    if (Object.keys(resolved.errors).length) {
      persistRef.current?.dispose()
      setSaveState("invalid")
    } else persistRef.current?.schedule(resolved.settings, nextLocale)
  }

  const changeLocale = (next: LocalePref) => {
    const draft = settingsRef.current
    if (!draft || accountUpdatingRef.current) return
    onLocaleChange(next)
    apply({ ...draft, ui: normalizeUISettings(draft.ui, next) }, next)
  }

  const adoptAccountRemote = (remote: RemoteSettings, epoch: number) => {
    if (openEpoch.current !== epoch || !settingsRef.current) return
    const next = { ...settingsRef.current, remote }
    persistRef.current!.acceptRemote(remote)
    settingsRef.current = next
    setAccountRemoteUnknown(false)
    setSettings(next)
  }

  const reloadAccountRemote = async () => {
    if (accountUpdatingRef.current) return
    accountUpdatingRef.current = true
    setAccountUpdating(true)
    const epoch = openEpoch.current
    try {
      // Unknown remote state can coexist with edits on another settings page.
      // Drain their old baseline before adopting the authoritative remote slice.
      await persistRef.current!.flush().catch(() => undefined)
      adoptAccountRemote(defaultRemoteSettings((await api.settings()).remote), epoch)
    } catch (error) {
      if (openEpoch.current === epoch) toastError(errorMessage(error), {
        id: "settings:load", title: tRef.current("settings.loadFailed"),
      })
    } finally {
      accountUpdatingRef.current = false
      setAccountUpdating(false)
    }
  }

  const accountLogin = (newDevice: boolean): Promise<RemoteStatus> => {
    if (accountUpdatingRef.current || !settingsRef.current) {
      return Promise.reject(new Error(tRef.current("settings.loadFailed")))
    }
    accountUpdatingRef.current = true
    setAccountUpdating(true)
    const epoch = openEpoch.current
    const adoptRemote = (remote: RemoteSettings) => adoptAccountRemote(remote, epoch)
    const operation = (async () => {
      try {
        // An older debounced PUT must finish before Go enables account mode.
        await persistRef.current!.flush()
        try {
          const status = await api.startRemoteLogin(newDevice, true)
          const previous = defaultRemoteSettings(settingsRef.current?.remote)
          adoptRemote({ ...previous, enabled: status.enabled,
            hub_url: status.hub_url, auth_mode: status.auth_mode ?? "account" })
          return status
        } catch (error) {
          // Enabling may have committed before start failed or its reply was
          // lost. Reconcile only remote, without acknowledging other drafts.
          try { adoptRemote(defaultRemoteSettings((await api.settings()).remote)) } catch {
            if (openEpoch.current === epoch) setAccountRemoteUnknown(true)
          }
          throw error
        }
      } finally {
        accountUpdatingRef.current = false
        accountOperation.current = undefined
        setAccountUpdating(false)
      }
    })()
    accountOperation.current = operation
    return operation
  }

  const leave = async () => {
    if (accountUpdatingRef.current || leavingRef.current) return
    const draft = settingsRef.current
    if (draft && Object.keys(resolveProviderToolsDrafts(draft, toolsDraftsRef.current).errors).length) {
      setQuery("")
      setSection("models")
      return
    }
    const epoch = openEpoch.current
    const persist = persistRef.current!
    leavingRef.current = true
    try {
      if (saveState === "failed" && draft) persist.schedule(draft, localeRef.current)
      await persist.flush()
      if (openEpoch.current === epoch && settingsRef.current === draft && !accountUpdatingRef.current) {
        onOpenChange(false)
      }
    } catch (e) {
      toastError(errorMessage(e), {
        id: "settings:save",
        title: tRef.current("settings.saveFailed"),
      })
    } finally {
      leavingRef.current = false
    }
  }

  const modelPolicy = useApp((s) => s.meta?.model_policy)
  const visibleNav = useMemo(() => nav.filter((s) =>
    settingsMatch(query, s.label, s.keys)
    || (s.id === "tools" && catalog.some((tool) => matchesBuiltinTool(query, tool, t.locale))),
  ), [nav, query, catalog, t.locale])
  // Radix used to fire an empty value when the panes were not TabsContent.
  // An unknown id paints a blank sheet with no rail highlight.
  const page: SettingsSectionId =
    visibleNav.find((s) => s.id === section)?.id ??
    visibleNav[0]?.id ??
    SETTINGS_HOME_SECTION

  useEffect(() => {
    if (!open) {
      landedFocus.current = ""
      clearLanded()
      return
    }
    if (!focusKey || !settings || landedFocus.current === focusKey) return
    const row = formRef.current?.querySelector(
      `[data-settings-key="${CSS.escape(focusKey)}"]`,
    )
    if (!(row instanceof HTMLElement)) return
    clearLanded()
    row.dataset.settingsLanded = "true"
    landedRow.current = row
    landedTimer.current = window.setTimeout(clearLanded, LANDED_HIGHLIGHT_MS)
    row.scrollIntoView({ block: "center" })
    const control = row.querySelector("input, textarea") ?? row.querySelector("[role=combobox], button")
    if (control instanceof HTMLElement) control.focus({ preventScroll: true })
    landedFocus.current = focusKey
  }, [open, focusKey, settings, page])

  useEffect(() => {
    if (!query.trim()) return
    const first = visibleNav[0]
    if (first && !visibleNav.some((s) => s.id === section)) setSection(first.id)
  }, [query, section, visibleNav])

  return (
    <Dialog
      // Full-page sheet, not a popup. modal's hideOthers walks every node
      // under the conversation; a long transcript made opening Settings
      // stall for seconds before the spinner even meant anything.
      modal={false}
      open={open}
      onOpenChange={(next) => {
        if (next) onOpenChange(true)
        else void leave()
      }}
    >
      <DialogContent
        hideClose
        data-settings-workbench=""
        aria-describedby={undefined}
        onPointerDownOutside={(e) => e.preventDefault()}
        className="inset-0 left-0 top-0 flex h-dvh max-h-dvh w-full max-w-none translate-x-0 translate-y-0 flex-col gap-0 overflow-hidden rounded-none border-0 p-0 shadow-none sm:rounded-none data-[state=open]:zoom-in-100 data-[state=closed]:zoom-out-100"
      >
        <SurfaceProvider value="settings">
        {trafficInset ? <SettingsTitlebar /> : null}
        {/* A form, so the API key field belongs to one and browsers stop
            warning about a stray password input. Enter must not close the
            sheet — there is no Save; edits already write themselves. */}
        <form
          ref={formRef}
          className="flex min-h-0 flex-1 overflow-hidden"
          aria-busy={accountUpdating}
          onSubmit={(e) => e.preventDefault()}
        >
          <fieldset disabled={accountUpdating} className="contents">
          <div className="settings-layout flex min-h-0 flex-1">
            <aside data-settings-rail=""
              className={cn(
                RAIL_WIDTH,
                "flex shrink-0 flex-col gap-2 border-r border-sidebar-border bg-sidebar py-3 text-sidebar-foreground",
              )}
            >
              <div className="settings-navigation-head flex flex-col gap-2 px-3">
                <Button
                  type="button"
                  variant="ghost"
                  size="sm"
                  className={cn(
                    chromeTypeClass,
                    "h-7 justify-start gap-1.5 px-2 text-muted-foreground",
                  )}
                  onClick={() => void leave()}
                >
                  <ArrowLeft />
                  <span>{t("settings.back")}</span>
                </Button>
                <DialogTitle className="settings-heading">{t("settings.title")}</DialogTitle>
                <div className="settings-search relative">
                  <Search className="pointer-events-none absolute left-2.5 top-1/2 size-3.5 -translate-y-1/2 text-muted-foreground" />
                  <Input
                    value={query}
                    onChange={(e) => setQuery(e.target.value)}
                    onKeyDown={(e) => {
                      if (e.key === "Enter") e.preventDefault()
                    }}
                    aria-label={t("settings.search")}
                    placeholder={t("settings.searchPlaceholder")}
                    spellCheck={false}
                    className={cn(
                      chromeTypeClass,
                      "h-8 border-transparent bg-sidebar-accent pl-8 shadow-none placeholder:text-muted-foreground",
                    )}
                  />
                </div>
              </div>

              {visibleNav.length > 0 && <div className="settings-category-select">
                <Select value={page} onValueChange={id => {
                  const next = visibleNav.find(item => item.id === id)
                  if (next) setSection(next.id)
                }}>
                  <SelectTrigger aria-label={t("settings.title")}><SelectValue /></SelectTrigger>
                  <SelectContent>{visibleNav.map(s => <SelectItem value={s.id} key={s.id}>{s.label}</SelectItem>)}</SelectContent>
                </Select>
              </div>}
              <div
                role="tablist"
                aria-orientation="vertical"
                aria-label={t("settings.title")}
                onKeyDown={event => {
                  const tabs = Array.from(event.currentTarget.querySelectorAll<HTMLButtonElement>('[role="tab"]'))
                  const i = tabs.indexOf(event.target as HTMLButtonElement)
                  if (i < 0) return
                  const next = { ArrowDown: (i + 1) % tabs.length, ArrowUp: (i + tabs.length - 1) % tabs.length,
                    Home: 0, End: tabs.length - 1 }[event.key]
                  if (next === undefined) return
                  event.preventDefault()
                  tabs[next].focus()
                  tabs[next].click()
                }}
                className="flex h-auto w-full flex-col items-stretch gap-0.5 px-2"
              >
                {visibleNav.map((s) => {
                  const on = s.id === page
                  return (
                    <button
                      key={s.id}
                      type="button"
                      role="tab"
                      aria-selected={on}
                      tabIndex={on ? 0 : -1}
                      aria-controls="workbench-settings-panel"
                      data-state={on ? "active" : "inactive"}
                      className={cn(
                        chromeTypeClass,
                        "inline-flex h-8 w-full items-center justify-start gap-2 rounded-md px-2 shadow-none",
                        on
                          ? "bg-sidebar-accent text-foreground"
                          : "text-muted-foreground hover:bg-sidebar-accent/60 hover:text-foreground",
                      )}
                      onClick={() => setSection(s.id)}
                    >
                      <s.icon
                        className="size-4 text-muted-foreground"
                        aria-hidden
                      />
                      {s.label}
                    </button>
                  )
                })}
              </div>
              <div
                className="settings-save-status"
                role="status"
                data-state={saveState}
              >
                {saveState === "saving" ? t("settings.savingNow")
                  : saveState === "saved" ? t("settings.savedNow")
                  : saveState ? t("settings.unsavedNow") : null}
              </div>
            </aside>

            <div className="settings-main flex min-h-0 min-w-0 flex-1 flex-col bg-card">
              {!settings ? (
                <div className="flex flex-1 items-center justify-center text-muted-foreground">
                  <Loader2 className="size-5 animate-spin" />
                </div>
              ) : visibleNav.length === 0 ? (
                <p className={cn(chromeTypeClass, "px-8 py-12 text-muted-foreground")}>
                  {t("settings.noMatch")}
                </p>
              ) : (
                <div
                  key={page}
                  id="workbench-settings-panel"
                  tabIndex={0}
                  aria-label={nav.find(s => s.id === page)?.label}
                  role="tabpanel"
                  data-state="active"
                  className={settingsScrollTab}
                >
                  <CapabilityNotice />
                  {page === "general" ? (
                    <GeneralTab
                      theme={theme}
                      onThemeChange={onThemeChange}
                      locale={locale}
                      onLocaleChange={changeLocale}
                      appearance={normalizeAppearance(appearance)}
                      onAppearanceChange={onAppearanceChange}
                      meta={meta}
                      settings={settings}
                      onChange={apply}
                      query={query}
                    />
                  ) : null}
                  {page === "personality" ? (
                    <PersonalityTab
                      settings={settings}
                      onChange={apply}
                      query={query}
                    />
                  ) : null}
                  {page === "models" ? (
                    <ModelsTab
                      settings={{ ...settings, model_policy: modelPolicy ?? settings.model_policy }}
                      onChange={apply}
                      onFlush={() => persistRef.current!.flush()}
                      query={query}
                      toolsDrafts={toolsDrafts}
                      toolsErrors={resolveProviderToolsDrafts(settings, toolsDrafts).errors}
                      onToolsDraftChange={(id, text) => {
                        toolsDraftsRef.current = { ...toolsDraftsRef.current, [id]: text }
                        setToolsDrafts(toolsDraftsRef.current)
                        apply(settings)
                      }}
                      focusKey={focusKey}
                      reservedProviderIds={[...seenProviderIds.current]}
                    />
                  ) : null}
                  {page === "swarm" ? (
                    <SwarmTab
                      settings={settings}
                      onChange={apply}
                      query={query}
                    />
                  ) : null}
                  {page === "tools" ? (
                    <ToolsSettings
                      settings={settings}
                      catalog={catalog}
                      onChange={apply}
                      query={query}
                    />
                  ) : null}
                  {page === "memory" ? (
                    <MemorySettings
                      settings={settings}
                      onChange={apply}
                      query={query}
                    />
                  ) : null}
                  {page === "remote" ? accountRemoteUnknown ? (
                    <SettingsPage title={t("settings.remote.title")}>
                      <SettingsSection title={t("desktopAccount.title")}>
                        <div role="alert" data-settings-row="" className="flex flex-col gap-3 px-4 py-3">
                          <p className="text-(length:--chrome-font-size) text-muted-foreground">{t("desktopAccount.settingsUnknown")}</p>
                          <Button type="button" variant="outline" disabled={accountUpdating} onClick={() => void reloadAccountRemote()}>
                            {t("desktopAccount.reloadSettings")}
                          </Button>
                        </div>
                      </SettingsSection>
                    </SettingsPage>
                  ) : (
                    <RemoteTab
                      settings={settings}
                      onChange={apply}
                      onAccountLogin={accountLogin}
                      query={query}
                    />
                  ) : null}
                  {page === "backup" ? <BackupTab query={query} /> : null}
                </div>
              )}
            </div>
          </div>
          </fieldset>
        </form>
        </SurfaceProvider>
      </DialogContent>
    </Dialog>
  )
}
