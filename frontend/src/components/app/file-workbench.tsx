import {
  File as FileIcon,
  FileCode,
  FileImage,
  FileJson,
  FileText,
  Maximize2,
  MoreHorizontal,
  PanelLeft,
  Pin,
  X,
} from "lucide-react"
import { useEffect, useLayoutEffect, useRef, type ReactNode, type RefObject } from "react"

import { FilePreviewPane } from "@/components/app/file-preview"
import { useWorkspaceModalPreviewOpen } from "@/components/app/workspace-file-open"
import { Button } from "@/components/ui/button"
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu"
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs"
import { fileKind, type FileKind } from "@/lib/file-tree"
import { canFitSplitTree, resolveSplitTreeVisible } from "@/lib/panel-width"
import type { FileLocation } from "@/lib/types"
import { useT, type Translate } from "@/lib/use-t"
import { cn } from "@/lib/utils"
import {
  activeWorkbenchTab,
  useWorkspaceWorkbench,
  type WorkbenchFileTab,
} from "@/store/workspace-workbench"

const kindClass: Record<FileKind, string> = {
  folder: "text-file-folder",
  code: "text-file-code",
  doc: "text-file-doc",
  config: "text-file-config",
  image: "text-file-image",
  file: "text-muted-foreground",
}

function tabDomValue(id: string): string {
  return encodeURIComponent(id)
}

export type FileWorkbenchProps = {
  threadId?: string
  /** True when the viewport is wide enough to render inline preview tabs. */
  enabled: boolean
  /** Current rendered width of the right panel, used to derive split-tree fit. */
  panelWidth: number
  /** True when the viewport/sidebar leave enough room to widen the panel to fit the split tree. */
  canExpandForTree: boolean
  onRequestTreeWidth?: () => void
  canReveal: boolean
  onRevealFile: (path: string, location?: FileLocation) => void
  onCiteFile?: (path: string, location?: FileLocation, citeRoot?: string) => void
  /** Persistent FilesTab instance so folder expansion, filter and keyboard
   *  focus survive entering and leaving preview mode. */
  tree: ReactNode
}

export function FileWorkbench({
  threadId,
  enabled,
  panelWidth,
  canExpandForTree,
  onRequestTreeWidth,
  canReveal,
  onRevealFile,
  onCiteFile,
  tree,
}: FileWorkbenchProps) {
  const t = useT()
  const modalPreviewOpen = useWorkspaceModalPreviewOpen()
  const workbenchThreadId = useWorkspaceWorkbench((s) => s.threadId)
  const tabs = useWorkspaceWorkbench((s) => s.tabs)
  const activeTabId = useWorkspaceWorkbench((s) => s.activeTabId)
  const treeOpen = useWorkspaceWorkbench((s) => s.treeOpen)
  const expanded = useWorkspaceWorkbench((s) => s.expanded)
  const selectTab = useWorkspaceWorkbench((s) => s.selectTab)
  const pinTab = useWorkspaceWorkbench((s) => s.pinTab)
  const closeTab = useWorkspaceWorkbench((s) => s.closeTab)
  const closeOtherTabs = useWorkspaceWorkbench((s) => s.closeOtherTabs)
  const closeAll = useWorkspaceWorkbench((s) => s.closeAll)
  const setTreeOpen = useWorkspaceWorkbench((s) => s.setTreeOpen)
  const setExpanded = useWorkspaceWorkbench((s) => s.setExpanded)

  const threadTabs = threadId && workbenchThreadId === threadId ? tabs : []
  const activeTab = activeWorkbenchTab(
    { threadId: workbenchThreadId, tabs: threadTabs, activeTabId },
    threadId,
  )
  const hasWorkbench = enabled && Boolean(activeTab)
  const canSplit = canFitSplitTree(panelWidth)
  const showSplitTree = hasWorkbench && resolveSplitTreeVisible(panelWidth, treeOpen)
  const canToggleTree = canSplit || canExpandForTree
  const showModalPlaceholder = expanded || modalPreviewOpen

  const workbenchRef = useRef<HTMLDivElement>(null)
  const activeTriggerRef = useRef<HTMLButtonElement>(null)
  const ownsFocusRef = useRef(false)

  // Keep focus anchored inside the workbench whenever a tab close (Cmd/Ctrl+W,
  // Escape, X button, middle-click, Close other tabs) or keyboard Pin unmounts
  // the currently focused control.
  useLayoutEffect(() => {
    if (!hasWorkbench || !ownsFocusRef.current) return
    const workbench = workbenchRef.current
    if (!workbench) return
    const doc = workbench.ownerDocument
    const active = doc.activeElement
    if (workbench.contains(active)) return
    if (!active || active === doc.body || active === doc.documentElement) {
      activeTriggerRef.current?.focus({ preventScroll: true })
    } else {
      ownsFocusRef.current = false
    }
  }, [hasWorkbench, threadTabs, activeTab?.id])

  const handleToggleTree = () => {
    if (showSplitTree) {
      setTreeOpen(false)
      return
    }
    if (!canSplit) {
      if (!canExpandForTree) return
      onRequestTreeWidth?.()
    }
    setTreeOpen(true)
  }

  return (
    <Tabs
      ref={workbenchRef}
      value={activeTab ? tabDomValue(activeTab.id) : ""}
      onValueChange={(value) => selectTab(decodeURIComponent(value))}
      data-testid={hasWorkbench ? "file-workbench" : undefined}
      className="flex min-h-0 min-w-0 flex-1 flex-col overflow-hidden"
      onFocusCapture={() => {
        ownsFocusRef.current = true
      }}
      onBlurCapture={(e) => {
        const next = e.relatedTarget
        if (next instanceof Node && !e.currentTarget.contains(next)) {
          ownsFocusRef.current = false
        }
      }}
      onKeyDown={(e) => {
        if (!hasWorkbench || !activeTab || showModalPlaceholder) return
        if ((e.metaKey || e.ctrlKey) && !e.shiftKey && !e.altKey && e.key.toLowerCase() === "w") {
          e.preventDefault()
          e.stopPropagation()
          closeTab(activeTab.id)
        }
      }}
    >
      {hasWorkbench && activeTab ? (
        <WorkbenchTabStrip
          tabs={threadTabs}
          activeTabId={activeTab.id}
          activeTriggerRef={activeTriggerRef}
          showTree={showSplitTree}
          canToggleTree={canToggleTree}
          onToggleTree={handleToggleTree}
          onPinTab={pinTab}
          onCloseTab={closeTab}
          onCloseOtherTabs={closeOtherTabs}
          onCloseAll={closeAll}
        />
      ) : null}

      <div className="flex min-h-0 min-w-0 flex-1 overflow-hidden">
        <div
          data-testid={showSplitTree ? "workbench-tree-pane" : undefined}
          className={cn(
            hasWorkbench
              ? showSplitTree
                ? "flex min-h-0 w-[196px] shrink-0 flex-col overflow-hidden border-r border-border bg-card/50"
                : "hidden"
              : "flex min-h-0 min-w-0 flex-1 flex-col overflow-hidden",
          )}
        >
          {tree}
        </div>

        {hasWorkbench &&
          threadTabs.map((tab) => {
            const isActive = tab.id === activeTab?.id
            return (
              <TabsContent
                key={tab.id}
                value={tabDomValue(tab.id)}
                data-testid={isActive ? "file-workbench-pane" : undefined}
                className="flex min-h-0 min-w-0 flex-1 flex-col overflow-hidden bg-card data-[state=inactive]:hidden"
              >
                {isActive ? (
                  showModalPlaceholder ? (
                    <div className="flex flex-1 flex-col items-center justify-center gap-3 px-6 text-center">
                      <Maximize2 className="size-6 text-muted-foreground" aria-hidden />
                      <p className="text-xs text-muted-foreground">{t("files.expandedHint")}</p>
                      {expanded ? (
                        <Button
                          type="button"
                          size="sm"
                          variant="secondary"
                          onClick={() => setExpanded(false)}
                        >
                          {t("files.returnToWorkbench")}
                        </Button>
                      ) : null}
                    </div>
                  ) : (
                    <FilePreviewPane
                      threadId={tab.threadId}
                      path={tab.path}
                      location={tab.location}
                      citeRoot={tab.citeRoot}
                      canReveal={canReveal}
                      onReveal={(path) => onRevealFile(path, tab.location)}
                      onExpand={() => setExpanded(true)}
                      onCite={onCiteFile}
                      onClose={() => closeTab(tab.id)}
                      showPathBar
                      testId="file-preview"
                    />
                  )
                ) : null}
              </TabsContent>
            )
          })}
      </div>
    </Tabs>
  )
}

function WorkbenchTabStrip({
  tabs,
  activeTabId,
  activeTriggerRef,
  showTree,
  canToggleTree,
  onToggleTree,
  onPinTab,
  onCloseTab,
  onCloseOtherTabs,
  onCloseAll,
}: {
  tabs: readonly WorkbenchFileTab[]
  activeTabId: string
  activeTriggerRef: RefObject<HTMLButtonElement | null>
  showTree: boolean
  canToggleTree: boolean
  onToggleTree: () => void
  onPinTab: (id: string) => void
  onCloseTab: (id: string) => void
  onCloseOtherTabs: (id: string) => void
  onCloseAll: () => void
}) {
  const t = useT()
  const scrollerRef = useRef<HTMLDivElement>(null)
  const labels = workbenchTabLabels(tabs, t)

  useEffect(() => {
    const el = activeTriggerRef.current?.parentElement
    if (!el || typeof el.scrollIntoView !== "function") return
    try {
      el.scrollIntoView({ block: "nearest", inline: "nearest" })
    } catch {
      // jsdom or older engines may reject options.
    }
  }, [activeTabId, activeTriggerRef, tabs.length])

  return (
    <div className="flex h-9 shrink-0 items-stretch border-b border-border bg-muted/25">
      <Button
        type="button"
        variant={showTree ? "secondary" : "ghost"}
        size="sm"
        disabled={!canToggleTree}
        data-testid="workbench-toggle-tree"
        aria-pressed={showTree}
        aria-label={t("files.toggleTree")}
        title={t("files.toggleTree")}
        className="h-auto shrink-0 gap-1 rounded-none border-r border-border px-2.5 text-xs shadow-none"
        onClick={onToggleTree}
      >
        <PanelLeft className="size-3.5" aria-hidden />
        <span>{t("files.treeButton")}</span>
      </Button>

      <TabsList
        ref={scrollerRef}
        aria-label={t("files.openTabs")}
        data-testid="workbench-tabs"
        className="thin-scrollbar flex h-full min-w-0 flex-1 items-stretch justify-start overflow-x-auto overflow-y-hidden rounded-none bg-transparent p-0 text-inherit"
        onWheel={(e) => {
          const el = scrollerRef.current
          if (!el || el.scrollWidth <= el.clientWidth) return
          if (Math.abs(e.deltaY) > Math.abs(e.deltaX)) {
            el.scrollLeft += e.deltaY
            e.preventDefault()
          }
        }}
      >
        {tabs.map((tab) => {
          const active = tab.id === activeTabId
          const meta = labels.get(tab.id) ?? {
            name: fileBasename(tab.path),
            accessibleName: fileBasename(tab.path),
            title: tab.path,
          }
          const tabActionClass = cn(
            "cursor-pointer text-muted-foreground transition-[color,background-color,opacity] focus-visible:opacity-100",
            active ? "opacity-80" : "opacity-0 group-hover:opacity-100",
          )
          return (
            <div
              key={tab.id}
              role="presentation"
              data-testid="workbench-tab"
              data-path={tab.path}
              data-pinned={String(tab.pinned)}
              data-active={String(active)}
              className={cn(
                "group relative flex shrink-0 items-center border-r border-border/60 transition-colors",
                active
                  ? "bg-card text-foreground after:pointer-events-none after:absolute after:inset-x-0 after:bottom-0 after:border-b-2 after:border-primary after:content-['']"
                  : "text-muted-foreground hover:bg-accent/50 hover:text-foreground",
              )}
              onMouseDown={(e) => {
                if (e.button === 1) {
                  e.preventDefault()
                  onCloseTab(tab.id)
                }
              }}
            >
              <TabsTrigger
                ref={active ? activeTriggerRef : undefined}
                value={tabDomValue(tab.id)}
                title={meta.title}
                className="flex h-full max-w-[208px] cursor-pointer justify-start gap-1 rounded-none border-0 bg-transparent py-0 pl-2.5 pr-1 font-normal text-inherit focus-visible:ring-inset data-[state=active]:bg-transparent data-[state=active]:text-inherit data-[state=active]:shadow-none data-[state=active]:after:bg-transparent data-[state=inactive]:hover:text-inherit"
                onDoubleClick={() => onPinTab(tab.id)}
              >
                <TabGlyph path={tab.path} />
                <span className={cn("truncate", !tab.pinned && "italic")}>
                  {meta.name}
                </span>
                {meta.qualifier ? (
                  <span className="max-w-[84px] shrink-0 truncate text-[11px] text-muted-foreground">
                    {meta.qualifier}
                  </span>
                ) : null}
              </TabsTrigger>
              <div className="flex shrink-0 items-center gap-0.5 pr-1">
                {!tab.pinned ? (
                  <Button
                    type="button"
                    variant="ghost"
                    size="icon-2xs"
                    data-testid="workbench-tab-pin"
                    aria-label={t("files.pinTab", { name: meta.accessibleName })}
                    title={t("files.pinTab", { name: meta.accessibleName })}
                    className={tabActionClass}
                    onClick={(e) => {
                      e.stopPropagation()
                      onPinTab(tab.id)
                    }}
                  >
                    <Pin aria-hidden />
                  </Button>
                ) : null}
                <Button
                  type="button"
                  variant="ghost"
                  size="icon-2xs"
                  data-testid="workbench-tab-close"
                  aria-label={t("files.closeTab", { name: meta.accessibleName })}
                  title={t("files.closeTab", { name: meta.accessibleName })}
                  className={tabActionClass}
                  onClick={(e) => {
                    e.stopPropagation()
                    onCloseTab(tab.id)
                  }}
                >
                  <X aria-hidden />
                </Button>
              </div>
            </div>
          )
        })}
      </TabsList>

      {tabs.length > 1 ? (
        <DropdownMenu>
          <DropdownMenuTrigger asChild>
            <Button
              type="button"
              variant="ghost"
              size="icon-sm"
              data-testid="workbench-tab-menu"
              aria-label={t("files.tabActions")}
              title={t("files.tabActions")}
              className="h-auto w-8 shrink-0 rounded-none border-l border-border shadow-none"
            >
              <MoreHorizontal className="size-3.5" aria-hidden />
            </Button>
          </DropdownMenuTrigger>
          <DropdownMenuContent align="end">
            <DropdownMenuItem onSelect={() => onCloseOtherTabs(activeTabId)}>
              {t("files.closeOtherTabs")}
            </DropdownMenuItem>
            <DropdownMenuItem onSelect={onCloseAll}>
              {t("files.closeAllTabs")}
            </DropdownMenuItem>
          </DropdownMenuContent>
        </DropdownMenu>
      ) : null}
    </div>
  )
}

function TabGlyph({ path }: { path: string }) {
  const kind = fileKind({ name: fileBasename(path), dir: false })
  const className = cn("size-3.5 shrink-0", kindClass[kind])
  if (kind === "code") return <FileCode className={className} aria-hidden />
  if (kind === "doc") return <FileText className={className} aria-hidden />
  if (kind === "config") return <FileJson className={className} aria-hidden />
  if (kind === "image") return <FileImage className={className} aria-hidden />
  return <FileIcon className={className} aria-hidden />
}

function fileBasename(path: string): string {
  const normalized = path.replace(/[\\/]+$/, "")
  const slash = Math.max(normalized.lastIndexOf("/"), normalized.lastIndexOf("\\"))
  return slash < 0 ? normalized : normalized.slice(slash + 1)
}

function fileDirname(path: string): string {
  const slash = path.lastIndexOf("/")
  return slash < 0 ? "" : path.slice(0, slash)
}

type TabLabelMeta = {
  name: string
  qualifier?: string
  accessibleName: string
  title: string
}

function shortestUniqueRootSuffixes(roots: readonly string[]): Map<string, string> {
  const distinct = [...new Set(roots.filter(Boolean))]
  const out = new Map<string, string>()
  if (distinct.length === 0) return out
  const split = new Map(
    distinct.map((root) => [
      root,
      root
        .replace(/[\\/]+$/, "")
        .split(/[\\/]+/)
        .filter(Boolean),
    ]),
  )
  const maxDepth = Math.max(1, ...[...split.values()].map((parts) => parts.length))
  for (let depth = 1; depth <= maxDepth; depth++) {
    const candidate = new Map<string, string>()
    const seen = new Set<string>()
    let unique = true
    for (const root of distinct) {
      const parts = split.get(root)!
      const suffix = parts.slice(-depth).join("/") || root
      if (seen.has(suffix)) {
        unique = false
        break
      }
      seen.add(suffix)
      candidate.set(root, suffix)
    }
    if (unique || depth === maxDepth) {
      return candidate
    }
  }
  return out
}

export function workbenchTabLabels(
  tabs: readonly WorkbenchFileTab[],
  t: Translate,
): Map<string, TabLabelMeta> {
  const byName = new Map<string, WorkbenchFileTab[]>()
  for (const tab of tabs) {
    const name = fileBasename(tab.path)
    const list = byName.get(name)
    if (list) list.push(tab)
    else byName.set(name, [tab])
  }

  const out = new Map<string, TabLabelMeta>()
  for (const [name, group] of byName) {
    if (group.length === 1) {
      const tab = group[0]
      out.set(tab.id, {
        name,
        accessibleName: name,
        title: tabTooltip(tab, t, false),
      })
      continue
    }
    const scopes = new Set(group.map((tab) => tab.location?.scope ?? "task"))
    const distinctCiteRoots = new Set(group.map((tab) => tab.citeRoot).filter((root): root is string => Boolean(root)))
    const multiScope = scopes.size > 1
    const multiRoot = distinctCiteRoots.size > 1
    const rootSuffixes = multiRoot
      ? shortestUniqueRootSuffixes([...distinctCiteRoots])
      : new Map<string, string>()
    const allocatedQualifiers = new Set<string>()

    for (const tab of group) {
      const dir = fileDirname(tab.path)
      const scopeText =
        (tab.location?.scope ?? "task") === "project" ? t("files.projectScope") : t("files.taskScope")
      const rootName = tab.citeRoot ? (rootSuffixes.get(tab.citeRoot) ?? fileBasename(tab.citeRoot)) : ""
      const parts: string[] = []
      if (multiScope) parts.push(scopeText)
      if (multiRoot && rootName) parts.push(rootName)
      if (dir) parts.push(dir)
      if (parts.length === 0) parts.push(scopeText)
      const baseQualifier = parts.join(" · ")
      let qualifier = baseQualifier
      let suffixIndex = 2
      while (allocatedQualifiers.has(qualifier)) {
        qualifier = `${baseQualifier} #${suffixIndex}`
        suffixIndex += 1
      }
      allocatedQualifiers.add(qualifier)
      const accessibleName = `${name} ${qualifier}`
      out.set(tab.id, {
        name,
        qualifier,
        accessibleName,
        title: tabTooltip(tab, t, true),
      })
    }
  }
  return out
}

function tabTooltip(tab: WorkbenchFileTab, t: Translate, includeScope: boolean): string {
  if ((tab.location?.scope ?? "task") === "project") {
    const full = tab.citeRoot
      ? `${tab.citeRoot.replace(/\/+$/, "")}/${tab.path}`
      : tab.path
    return includeScope ? `${t("files.projectScope")}: ${full}` : full
  }
  return includeScope ? `${t("files.taskScope")}: ${tab.path}` : tab.path
}
