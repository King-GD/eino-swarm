import { Camera, ChevronLeft, ChevronRight, Code, FilePenLine, FilePlus2, FileText, Globe, Info, Plug, Search, Settings as SettingsIcon, Terminal, Wrench, X } from "lucide-react"
import { useEffect, useId, useState, type ComponentProps, type CSSProperties, type KeyboardEvent, type RefObject } from "react"

import { Input } from "@/components/ui/input"
import { Switch } from "@/components/ui/switch"
import { Tooltip, TooltipContent, TooltipProvider, TooltipTrigger } from "@/components/ui/tooltip"
import { api } from "@/lib/api"
import { builtinToolCopy } from "@/lib/builtin-tool-copy"
import { filterRemoteTools, toolHoverText, toolMenuMatches, toolMenuQuery } from "@/lib/composer-menu"
import type { MCPServerView } from "@/lib/mcp-settings"
import { catalogToolOn, mcpToolOn, withCatalogTool, withMCPTool } from "@/lib/tool-toggle"
import type { Settings, ToolDescriptor } from "@/lib/types"
import { useT } from "@/lib/use-t"
import { cn } from "@/lib/utils"

type RemoteTool = { name: string; description: string }
type RemoteCatalog = { status: "ready" | "error"; tools: RemoteTool[] }
type PendingSwitch =
  | { tool: ToolDescriptor; on: boolean }
  | { serverId: string; name: string; on: boolean }

// Icons decorate catalog entries. The API still controls which entries exist.
const builtinIcons = new Map([
  ["read", FileText], ["write", FilePlus2], ["edit", FilePenLine], ["exec", Terminal],
  ["web_search", Search], ["web_fetch", Globe], ["python_runner", Code], ["screenshot", Camera],
])

const toolSwitchSelector = '[role="menuitemcheckbox"]'
const menuItemSelector = `[role="menuitem"], ${toolSwitchSelector}`

function navigateToolRows(event: KeyboardEvent<HTMLDivElement>) {
  const { key, currentTarget, target } = event
  if (!["ArrowDown", "ArrowUp", "Home", "End"].includes(key) || event.nativeEvent.isComposing) return
  const items = Array.from(currentTarget.querySelectorAll<HTMLElement>(menuItemSelector))
  const active = (target as HTMLElement).closest<HTMLElement>(menuItemSelector)
  const index = active ? items.indexOf(active) : -1
  if (index < 0) return
  const offset = key === "ArrowDown" ? 1 : -1
  const next = key === "Home" ? 0 : key === "End" ? items.length - 1 : (index + offset + items.length) % items.length
  event.preventDefault()
  items[next].focus()
}

type ToolRowProps = {
  title: string
  detail: string
  description: string
  label: string
  checked: boolean
  icon: typeof Wrench
  onChange: (checked: boolean) => void
}

function ToolRows({ label, rows }: { label: string; rows: ToolRowProps[] }) {
  const [focused, setFocused] = useState<{ label: string; info: boolean }>()
  const tabStop = rows.find((row) => row.label === focused?.label) ?? rows[0]
  return (
    <div role="menu" aria-label={label} onKeyDown={navigateToolRows}>
      {rows.map((row) => (
        <ToolRow
          key={row.label}
          {...row}
          tabStop={row === tabStop ? (focused?.label === row.label && focused.info && row.description ? "info" : "switch") : undefined}
          onFocus={(info) => setFocused({ label: row.label, info })}
        />
      ))}
    </div>
  )
}

function ToolRow({ title, detail, description, label, checked, icon: Icon, onChange, tabStop, onFocus }: ToolRowProps & {
  tabStop?: "switch" | "info"
  onFocus: (info: boolean) => void
}) {
  const id = useId()
  return (
    <div role="none" className="flex min-w-0 items-center gap-1 rounded-md px-2 py-1.5 hover:bg-accent/50">
      <label htmlFor={id} aria-hidden="true" className="flex min-w-0 cursor-pointer items-center gap-2 text-xs">
        <Icon aria-hidden className="size-3.5 shrink-0 text-muted-foreground" />
        <span className="truncate">{title}</span>
      </label>
      {description.trim() ? (
        <Tooltip>
          <TooltipTrigger asChild>
            <button
              type="button" role="menuitem" aria-label={detail}
              tabIndex={tabStop === "info" ? 0 : -1} onFocus={() => onFocus(true)}
              className="shrink-0 rounded-sm p-0.5 text-muted-foreground hover:text-foreground"
            >
              <Info aria-hidden className="size-3" />
            </button>
          </TooltipTrigger>
          <TooltipContent side="top" className="z-[90] max-w-64 whitespace-pre-line text-left">{description}</TooltipContent>
        </Tooltip>
      ) : null}
      <Switch
        id={id}
        size="sm"
        role="menuitemcheckbox"
        aria-label={label}
        tabIndex={tabStop === "switch" ? 0 : -1}
        onFocus={() => onFocus(false)}
        checked={checked}
        onCheckedChange={onChange}
        className="ml-auto"
      />
    </div>
  )
}

function GroupToggle({ label, open, onToggle }: { label: string; open: boolean; onToggle: () => void }) {
  return (
    <button
      type="button"
      aria-expanded={open}
      className="flex w-full items-center gap-1 rounded-md px-2 py-1.5 text-left text-xs font-medium text-foreground hover:bg-accent"
      onClick={onToggle}
    >
      <ChevronRight aria-hidden className={cn("size-3.5 shrink-0 transition-transform", open && "rotate-90")} />
      <span className="truncate">{label}</span>
    </button>
  )
}

export function ComposerTools({ id, filterRef, writes, onBack, onSettings, onPointerEnter, onPointerLeave, onInteract, style }: {
  id: string
  filterRef: RefObject<HTMLInputElement | null>
  writes: { tail: Promise<boolean>; pending: number }
  onBack?: () => void
  onSettings: () => void
  onPointerEnter?: ComponentProps<"section">["onPointerEnter"]
  onPointerLeave?: ComponentProps<"section">["onPointerLeave"]
  onInteract: () => void
  style?: CSSProperties
}) {
  const t = useT()
  const [query, setQuery] = useState("")
  const [folded, setFolded] = useState<Record<string, boolean>>({})
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState<"composer.toolsLoadFailed" | "composer.toolsSaveFailed">()
  const [catalog, setCatalog] = useState<ToolDescriptor[]>([])
  const [savedTools, setSavedTools] = useState<Settings["tools"]>()
  const [savedServers, setSavedServers] = useState<MCPServerView[]>([])
  const [remote, setRemote] = useState<Record<string, RemoteCatalog>>({})
  const [pending, setPending] = useState(new Map<string, PendingSwitch>())
  const enabledServerIDs = JSON.stringify(savedServers.filter((server) => server.enabled).map((server) => server.id).sort())

  // Server replies can contain edits to other tools. Preserve only the latest
  // unresolved intent for each switch on top of the confirmed snapshots.
  let toolSettings = savedTools
  let servers = savedServers
  for (const change of pending.values()) {
    if ("tool" in change) {
      if (toolSettings) toolSettings = withCatalogTool(change.tool, change.on, toolSettings)
    } else {
      servers = servers.map((server) => server.id === change.serverId
        ? { ...server, disabled_tools: withMCPTool(server.disabled_tools, change.name, change.on) }
        : server)
    }
  }

  useEffect(() => {
    const controller = new AbortController()
    const { signal } = controller
    async function load() {
      try {
        // A dismissal can unmount the pane while a write is still in flight.
        await writes.tail
        if (signal.aborted) return
        const [tools, list, settings] = await Promise.all([api.tools(), api.mcpServers(), api.settings()])
        if (signal.aborted) return
        setCatalog(tools.catalog)
        setSavedTools(settings.tools)
        setSavedServers(list)
      } catch {
        if (!signal.aborted) setError("composer.toolsLoadFailed")
      } finally {
        if (!signal.aborted) setLoading(false)
      }
    }
    void load()
    return () => controller.abort()
  }, [writes])

  useEffect(() => {
    const controller = new AbortController()
    const { signal } = controller
    setRemote({})
    for (const id of JSON.parse(enabledServerIDs) as string[]) {
      void api.inspectMCPServer(id, signal).then((found) => {
        if (signal.aborted) return
        const tools = (found.tools ?? []).flatMap((tool) => tool.name
          ? [{ name: tool.name, description: tool.description?.trim() ?? "" }] : [])
        setRemote((current) => ({ ...current, [id]: { status: "ready", tools } }))
      }).catch(() => {
        if (!signal.aborted) setRemote((current) => ({ ...current, [id]: { status: "error", tools: [] } }))
      })
    }
    return () => controller.abort()
  }, [enabledServerIDs])

  function enqueue(key: string, change: PendingSwitch, save: () => Promise<void>) {
    setPending((current) => new Map(current).set(key, change))
    if (!writes.pending) setError(undefined)
    // A success later in the same batch must preserve an earlier failure.
    const previous = writes.pending ? writes.tail : Promise.resolve(true)
    writes.pending++
    writes.tail = previous.then(async (earlierSaved) => {
      let saved = earlierSaved
      try {
        await save()
      } catch {
        saved = false
        setError("composer.toolsSaveFailed")
      }
      setPending((current) => {
        if (current.get(key) !== change) return current
        const next = new Map(current)
        next.delete(key)
        return next
      })
      writes.pending--
      return saved
    })
  }

  function toggleTool(tool: ToolDescriptor, on: boolean) {
    enqueue(JSON.stringify([tool.name]), { tool, on }, async () => {
      try {
        const latest = await api.settings()
        setSavedTools(latest.tools)
        const saved = await api.saveSettings({ tools: withCatalogTool(tool, on, latest.tools) })
        setSavedTools(saved.tools)
      } catch (error) {
        const fresh = await api.settings().catch(() => undefined)
        if (fresh) setSavedTools(fresh.tools)
        throw error
      }
    })
  }

  function toggleRemote(serverId: string, name: string, on: boolean) {
    enqueue(JSON.stringify([serverId, name]), { serverId, name, on }, async () => {
      try {
        const latest = await api.mcpServers()
        setSavedServers(latest)
        const current = latest.find((item) => item.id === serverId)
        if (!current) throw new Error("MCP server no longer exists")
        const saved = await api.saveMCPServer({
          id: current.id, name: current.name, transport: current.transport,
          command: current.command, args: current.args, url: current.url,
          enabled: current.enabled, timeout_seconds: current.timeout_seconds,
          disabled_tools: withMCPTool(current.disabled_tools, name, on),
        })
        setSavedServers(latest.map((item) => item.id === serverId ? saved : item))
      } catch (error) {
        const fresh = await api.mcpServers().catch(() => undefined)
        if (fresh) setSavedServers(fresh)
        throw error
      }
    })
  }

  const filtering = toolMenuQuery(query) !== ""
  const groupOpen = (key: string, fallback: boolean) => folded[key] ?? (filtering || fallback)
  const toggleGroup = (key: string, fallback: boolean) => {
    setFolded((current) => ({ ...current, [key]: !groupOpen(key, fallback) }))
  }

  const builtin = catalog.flatMap((tool) => {
    const { title, summary } = builtinToolCopy(tool, t.locale)
    return toolMenuMatches(query, [title, tool.title, tool.name]) ? [{ tool, title, summary }] : []
  })
  const enabledServers = servers.filter((server) => server.enabled)
  const waiting = enabledServers.some((server) => !remote[server.id])
  const remoteGroups = enabledServers.flatMap((server) => {
    const found = remote[server.id]
    const label = server.name || server.id
    const filtered = filterRemoteTools(found?.tools ?? [], query, label, server.id)
    if (!filtered.shown) return []
    return [{ server, label, found, tools: filtered.tools }]
  })
  const showNoMatch = filtering && builtin.length === 0 && remoteGroups.length === 0 && !waiting && !loading && error !== "composer.toolsLoadFailed"

  return (
    <section
      id={id}
      aria-labelledby={`${id}-title`}
      data-testid="composer-tools-menu"
      data-placement={onBack ? "drill-in" : "side"}
      onPointerEnter={onPointerEnter}
      onPointerLeave={onPointerLeave}
      onFocus={onInteract}
      onPointerDown={onInteract}
      style={style}
      className="composer-add-surface flex flex-col overflow-hidden"
    >
      <div className="shrink-0 space-y-1.5 border-b px-2 py-2">
        <div className="flex min-h-6 items-center gap-1 px-0.5">
          {onBack ? (
            <button type="button" aria-label={t("composer.addBack")} onClick={onBack} className="rounded-md p-1 hover:bg-accent">
              <ChevronLeft aria-hidden className="size-4" />
            </button>
          ) : null}
          <h2 id={`${id}-title`} className="text-sm font-semibold">{t("composer.tools")}</h2>
        </div>
        <div className="relative">
          <Search aria-hidden className="pointer-events-none absolute left-2 top-1/2 size-3.5 -translate-y-1/2 text-muted-foreground" />
          <Input
            ref={filterRef}
            value={query}
            onChange={(event) => {
              setQuery(event.target.value)
              setFolded({})
            }}
            onKeyDown={(event) => {
              if (event.key !== "ArrowDown" || event.nativeEvent.isComposing) return
              event.currentTarget.closest("section")?.querySelector<HTMLElement>(toolSwitchSelector)?.focus()
              event.preventDefault()
            }}
            placeholder={t("composer.toolsSearch")}
            aria-label={t("composer.toolsSearch")}
            autoComplete="off"
            className="h-8 pl-7 pr-7 text-xs"
          />
          {query ? (
            <button
              type="button"
              aria-label={t("composer.toolsClearSearch")}
              className="absolute right-1 top-1/2 -translate-y-1/2 rounded-md p-1 text-muted-foreground hover:bg-accent hover:text-foreground"
              onClick={() => {
                setQuery("")
                setFolded({})
                filterRef.current?.focus()
              }}
            >
              <X aria-hidden className="size-3.5" />
            </button>
          ) : null}
        </div>
        {error ? <p role="alert" className="px-0.5 text-xs text-destructive">{t(error)}</p> : null}
      </div>
      <TooltipProvider delayDuration={200}>
        <div
          data-testid="composer-tools-list"
          className="thin-scrollbar min-h-0 flex-1 overflow-y-auto overscroll-contain px-1 py-1"
          style={{ scrollbarGutter: "stable" }}
        >
          {loading ? <p className="px-2 py-1.5 text-xs text-muted-foreground">{t("composer.toolsLoading")}</p> : null}
          {showNoMatch ? <p className="px-2 py-1.5 text-xs text-muted-foreground">{t("composer.toolsNoMatch")}</p> : null}
          {builtin.length > 0 && toolSettings ? (
            <div role="group" aria-label={t("composer.toolsBuiltin")}>
              <GroupToggle label={t("composer.toolsBuiltin")} open={groupOpen("builtin", true)} onToggle={() => toggleGroup("builtin", true)} />
              {groupOpen("builtin", true) ? (
                <ToolRows label={t("composer.toolsBuiltin")} rows={builtin.map(({ tool, title, summary }) => ({
                  title, detail: t("composer.toolsDetail", { name: title }),
                  description: toolHoverText(tool.name, summary), label: `${title} (${tool.name})`,
                  checked: catalogToolOn(tool, toolSettings), icon: builtinIcons.get(tool.name) ?? Wrench,
                  onChange: (on) => toggleTool(tool, on),
                }))} />
              ) : null}
            </div>
          ) : null}
          {servers.length === 0 && !loading && error !== "composer.toolsLoadFailed" && !filtering ? (
            <p className="px-2 py-1.5 text-xs text-muted-foreground">{t("composer.toolsNoMCP")}</p>
          ) : null}
          {remoteGroups.map(({ server, label, found, tools }, index) => {
            const group = `mcp:${server.id}`
            const open = groupOpen(group, false)
            return (
              <div key={server.id} role="group" aria-label={label}>
                {builtin.length > 0 || index > 0 ? <hr aria-hidden="true" className="my-1 border-border" /> : null}
                <GroupToggle label={label} open={open} onToggle={() => toggleGroup(group, false)} />
                {open && !found ? (
                  <p className="px-2 py-1.5 text-xs text-muted-foreground">{t("composer.toolsLoading")}</p>
                ) : null}
                {found?.status === "error" ? (
                  <p role="alert" className="px-2 py-1.5 text-xs text-destructive">{t("composer.toolsMCPFailed")}</p>
                ) : null}
                {open && found?.status === "ready" && found.tools.length === 0 ? (
                  <p className="px-2 py-1.5 text-xs text-muted-foreground">{t("composer.toolsMCPEmpty")}</p>
                ) : null}
                {open && tools.length > 0 ? (
                  <ToolRows label={label} rows={tools.map((tool) => ({
                    title: tool.name, detail: t("composer.toolsDetail", { name: tool.name }),
                    description: tool.description, label: `${label} (${tool.name})`,
                    checked: mcpToolOn(server.disabled_tools, tool.name), icon: Plug,
                    onChange: (on) => toggleRemote(server.id, tool.name, on),
                  }))} />
                ) : null}
              </div>
            )
          })}
          {!filtering && servers.some((server) => !server.enabled) ? (
            <p className="px-2 py-1.5 text-xs text-muted-foreground">{t("composer.toolsMCPOff")}</p>
          ) : null}
        </div>
      </TooltipProvider>
      <div className="shrink-0 border-t p-1">
        <button
          type="button"
          className="flex w-full items-center gap-2 rounded-md px-2 py-1.5 text-left text-xs hover:bg-accent"
          onClick={onSettings}
        >
          <SettingsIcon aria-hidden className="size-3.5 shrink-0" />
          <span>{t("composer.toolsConfigure")}</span>
          <ChevronRight aria-hidden className="ml-auto size-3.5 shrink-0 text-muted-foreground" />
        </button>
      </div>
    </section>
  )
}
