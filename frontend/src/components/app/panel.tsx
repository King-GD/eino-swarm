import { toolDisplayName } from "@/lib/i18n"
import { useTaskPanels } from "@/store/task-panels"
import { Bot, ArrowDownNarrowWide, ArrowLeft, ArrowUpNarrowWide, ChevronDown } from "lucide-react"
import { useEffect, useLayoutEffect, useRef, useState } from "react"

import { AgentPromptButton } from "@/components/app/agent-prompt"
import { AgentFailure } from "@/components/app/agent-failure"
import { ConversationSchedules } from "@/components/app/conversation-schedules"
import { FilesTab } from "@/components/app/files-tab"
import { FileWorkbench } from "@/components/app/file-workbench"
import { MemoryPanel, type MemoryPanelProps } from "@/components/app/memory-panel"
import { ResizeHandle } from "@/components/app/resize-handle"
import { TraceTab } from "@/components/app/trace-tab"
import { isRegisteredInspectorTab, resolveInspectorPanels, type RegisteredInspectorTab } from "./inspector-panels"
import { AgentTranscript } from "@/components/app/agent-transcript"
import { StatusDot } from "@/components/app/transcript"
import { MarqueeText } from "@/components/app/marquee"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select"
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs"
import { useTranscriptFollow } from "@/lib/follow-scroll"
import { MANAGER_ID, type AgentState, type TranscriptState } from "@/lib/transcript"
import type { FileEntry, FileLocation, FileScope, FileView, Meta, Project, Turn, UsageSnapshot } from "@/lib/types"
import { fileListingCiteRoot, fileListingLocation } from "@/lib/file-tree"
import {
  canFitSplitTree,
  isWorkbenchViewport,
  PANEL_PREVIEW_AUTO_TARGET,
  PANEL_WIDTH_MIN,
  panelMaxWidth,
  readPanelWidth,
  readWorkbenchPanelWidth,
  resolvePanelWidth,
  resolveSplitTreeVisible,
  SPLIT_TREE_MIN_WIDTH,
  WORKBENCH_VIEWPORT_QUERY,
  writePanelWidth,
  writeWorkbenchPanelWidth,
} from "@/lib/panel-width"
import { useMediaQuery } from "@/lib/use-media-query"
import { agentRosterLabel } from "@/lib/agent-label"
import {
  defaultAgentRosterSort,
  isAgentSortKey,
  sortAgentIds,
  type AgentRosterSort,
} from "@/lib/agent-roster-sort"
import { useT, type Translate } from "@/lib/use-t"
import { chromeTypeClass } from "@/lib/chrome-type"
import { builtinInspectorScopes } from "@/lib/inspector-scopes"
import { cn } from "@/lib/utils"
import { useTraceFocus } from "@/store/trace-focus"
import { useApp } from "@/store/app"
import {
  activeWorkbenchTab,
  sameFileLocation,
  useWorkspaceWorkbench,
} from "@/store/workspace-workbench"

export type PanelTab = keyof typeof builtinInspectorScopes | RegisteredInspectorTab

/** The right-hand panel: who is working, what they produced, and what
 *  happened — the three questions the transcript alone cannot answer. */
export function RightPanel({
  tab,
  onTabChange,
  transcript,
  selectedAgent,
  onSelectAgent,
  files,
  workspace,
  fileScope,
  fileView,
  onFileScope,
  turns,
  meta,
  threadId,
  memory,
  onUpload,
  onDeleteFile,
  onRefreshFiles,
  onReveal,
  onRevealPreviewFile,
  onCiteFile,
  loadedDirs,
  dirErrors,
  onOpenDir,
  onSearch,
  usage,
  scopeProject,
}: {
  tab: PanelTab
  onTabChange: (tab: PanelTab) => void
  transcript: TranscriptState
  selectedAgent?: string
  onSelectAgent: (id?: string) => void
  files: FileEntry[]
  workspace: string
  fileScope?: FileScope
  fileView?: FileView
  onFileScope?: (scope: FileScope) => void
  turns: Turn[]
  meta?: Meta
  threadId?: string
  /** Absent when nothing is open. A conversation in no project shows the
   *  shared skill library instead of a project's notes. */
  memory?: MemoryPanelProps
  onUpload: (files: File[]) => Promise<unknown>
  onDeleteFile: (path: string) => void
  onRefreshFiles: () => void
  onReveal: (path?: string) => void
  onRevealPreviewFile?: (path: string, location?: FileLocation) => void
  onCiteFile?: (path: string, location?: FileLocation, citeRoot?: string) => void
  loadedDirs?: readonly string[]
  dirErrors?: Record<string, string>
  onOpenDir?: (path: string) => void
  onSearch?: (query: string) => Promise<FileEntry[]>
  usage?: UsageSnapshot | null
  /** The project the open conversation (or the selected project) belongs to. */
  scopeProject?: Project
}) {
  const t = useT()
  const storedTaskPanels = useTaskPanels((state) => state.panels)
  const taskPanelThread = useTaskPanels((state) => state.threadId)
  const registeredPanels = resolveInspectorPanels({
    threadId,
    project: scopeProject,
    dataGeneration: meta?.data_generation,
    graph: meta?.swarm?.graph,
    taskPanels: { threadId: taskPanelThread, panels: storedTaskPanels },
  })
  const tabs = [
    { id: "agents", scope: builtinInspectorScopes.agents, label: t("panel.agents") },
    { id: "files", scope: builtinInspectorScopes.files, label: t("panel.files") },
    { id: "trace", scope: builtinInspectorScopes.trace, label: t("panel.trace") },
    ...(memory ? [{ id: "memory", scope: builtinInspectorScopes.memory, label: t("panel.memory") }] : []),
    ...registeredPanels.map(({ id, scope, label }) => ({ id, scope, label: label(t) })),
  ]
  const visibleTab = isRegisteredInspectorTab(tab) && !registeredPanels.some((panel) => panel.id === tab) ? "agents" : tab
  const traceFocus = useTraceFocus()
  const previousThread = useRef(threadId)
  const changeTab = useRef(onTabChange)
  changeTab.current = onTabChange
  useEffect(() => {
    if (previousThread.current !== threadId) useTraceFocus.getState().clear()
    previousThread.current = threadId
  }, [threadId])
  useEffect(() => {
    if (traceFocus.turnId) changeTab.current("trace")
  }, [traceFocus.request, traceFocus.turnId])
  const [viewportWidth, setViewportWidth] = useState(() =>
    typeof window === "undefined" ? 1280 : window.innerWidth,
  )
  useLayoutEffect(() => {
    const onResize = () => setViewportWidth(window.innerWidth)
    onResize()
    window.addEventListener("resize", onResize)
    return () => window.removeEventListener("resize", onResize)
  }, [])
  const panelRef = useRef<HTMLElement>(null)
  const [sidebarWidth, setSidebarWidth] = useState(0)
  useLayoutEffect(() => {
    // The list and its collapsed rail share this box, including during a drag.
    const sidebar = panelRef.current?.parentElement?.querySelector(":scope > [data-workspace-sidebar]")
    if (!sidebar) return
    const measure = () => setSidebarWidth(sidebar.getBoundingClientRect().width)
    measure()
    const observer = new ResizeObserver(measure)
    observer.observe(sidebar, { box: "border-box" })
    return () => observer.disconnect()
  }, [])
  const workbenchThreadId = useWorkspaceWorkbench((s) => s.threadId)
  const workbenchTabs = useWorkspaceWorkbench((s) => s.tabs)
  const workbenchActiveTabId = useWorkspaceWorkbench((s) => s.activeTabId)
  const workbenchTreeOpen = useWorkspaceWorkbench((s) => s.treeOpen)
  const threadFileTabs = threadId && workbenchThreadId === threadId ? workbenchTabs : []
  const activeFileTab = activeWorkbenchTab(
    { threadId: workbenchThreadId, tabs: threadFileTabs, activeTabId: workbenchActiveTabId },
    threadId,
  )
  const workbenchViewport = useMediaQuery(
    WORKBENCH_VIEWPORT_QUERY,
    () => isWorkbenchViewport(viewportWidth),
  )
  const inFileWorkbench = visibleTab === "files" && workbenchViewport && Boolean(activeFileTab)
  const [compactWidth, setCompactWidth] = useState(readPanelWidth)
  const [workbenchWidth, setWorkbenchWidth] = useState(readWorkbenchPanelWidth)
  const maxWidth = panelMaxWidth(viewportWidth, sidebarWidth)
  const width = resolvePanelWidth({
    inFileWorkbench,
    compactWidth,
    workbenchWidth,
    viewportWidth,
    sidebarWidth,
  })
  const showSplitTree = inFileWorkbench && resolveSplitTreeVisible(width, workbenchTreeOpen)
  const currentFileScope = fileScope ?? "task"
  const currentFileLocation = fileListingLocation(currentFileScope, fileView)
  const currentCiteRoot = fileListingCiteRoot(currentFileScope, workspace)
  const activeFilePath =
    activeFileTab &&
    sameFileLocation(activeFileTab.location, currentFileLocation, activeFileTab.citeRoot, currentCiteRoot)
      ? activeFileTab.path
      : undefined
  const running = countRunning(transcript)
  const [rosterSort, setRosterSort] = useState<AgentRosterSort>(defaultAgentRosterSort)
  return (
    // No overflow clip here: the resize strip hangs 4px over the transcript,
    // and clipping it left a drag there selecting transcript text instead.
    <aside
      ref={panelRef}
      data-testid="side-panel" data-slot="side-panel"
      className="relative flex h-full min-w-0 shrink-0 flex-col border-l border-border bg-card"
      style={{ width }}
    >
      <ResizeHandle
        width={width}
        onWidthChange={(next) => {
          if (inFileWorkbench) setWorkbenchWidth(next)
          else setCompactWidth(next)
        }}
        onWidthCommit={(next) => {
          if (inFileWorkbench) {
            setWorkbenchWidth(next)
            writeWorkbenchPanelWidth(next, viewportWidth)
          } else {
            setCompactWidth(next)
            writePanelWidth(next, viewportWidth)
          }
        }}
        edge="left"
        label={t("panel.resize")}
        min={PANEL_WIDTH_MIN}
        max={maxWidth}
      />
      <ConversationSchedules key={threadId ?? ""} threadId={threadId} />
      <Tabs
        value={visibleTab}
        onValueChange={(v) => {
          if (v === "trace") useTraceFocus.getState().clear()
          onTabChange(v as PanelTab)
        }}
        className="flex min-h-0 min-w-0 flex-1 flex-col overflow-hidden"
      >
        <div className="thin-scrollbar overflow-x-auto border-b border-border px-2 py-1.5">
          <TabsList className="h-auto min-w-full justify-start gap-1 bg-transparent p-0">
            {tabs.map(({ id, scope, label }) => (
              <TabsTrigger
                key={id}
                value={id}
                data-scope={scope}
                title={scope === "thread" ? t("panel.scopeThread") :
                  scopeProject?.name ?? t("panel.scopeShared")}
                className={cn(
                  chromeTypeClass, "px-1.5",
                  scope === "thread" ? "bg-muted/55 data-[state=active]:bg-muted" :
                    "bg-primary/5 data-[state=active]:bg-primary/12",
                )}
              >
                {label}
                {id === "agents" && running > 0 ? (
                  <Badge variant="warning" className="px-1 py-0">{running}</Badge>
                ) : null}
                {id === "files" && threadFileTabs.length > 0 ? (
                  <Badge variant="default" aria-hidden="true" data-testid="panel-files-count" className="px-1 py-0">
                    {threadFileTabs.length}
                  </Badge>
                ) : null}
                {id === "memory" && memory?.unread ? (
                  <Badge variant="warning" className="px-1 py-0">{t("panel.memoryNew")}</Badge>
                ) : null}
              </TabsTrigger>
            ))}
          </TabsList>
        </div>

        <div className="flex min-h-0 flex-1 flex-col overflow-hidden">
          {registeredPanels.map((panel) => (
            <TabsContent
              key={panel.id}
              value={panel.id}
              forceMount={panel.mount === "retained" ? true : undefined}
              className={cn("flex min-h-0 flex-1 flex-col overflow-hidden", panel.mount === "retained" ? "data-[state=inactive]:hidden" : "bg-card")}
            >
              {panel.render({
                visible: visibleTab === panel.id,
                openFiles: () => onTabChange("files"),
                selectAgent: (id) => {
                  onSelectAgent(id)
                  onTabChange("agents")
                },
              })}
            </TabsContent>
          ))}
          <TabsContent
            value="agents"
            className="flex min-h-0 flex-1 flex-col overflow-hidden bg-card"
          >
            <AgentsTab
              transcript={transcript}
              selected={selectedAgent}
              onSelect={onSelectAgent}
              sort={rosterSort}
              onSortChange={setRosterSort}
            />
          </TabsContent>

          <TabsContent
            value="files"
            className="flex min-h-0 flex-1 flex-col overflow-hidden bg-card"
          >
            <FileWorkbench
              threadId={threadId}
              enabled={workbenchViewport}
              panelWidth={width}
              canExpandForTree={canFitSplitTree(maxWidth)}
              onRequestTreeWidth={() => {
                const target = Math.min(maxWidth, Math.max(SPLIT_TREE_MIN_WIDTH, PANEL_PREVIEW_AUTO_TARGET))
                setWorkbenchWidth(target)
                writeWorkbenchPanelWidth(target, viewportWidth)
              }}
              canReveal={Boolean(meta?.capabilities?.reveal)}
              onRevealFile={(path, location) =>
                onRevealPreviewFile ? onRevealPreviewFile(path, location) : onReveal(path)
              }
              onCiteFile={onCiteFile}
              tree={
                <FilesTab
                  key={threadId ?? ""}
                  files={files}
                  workspace={workspace}
                  fileScope={fileScope}
                  fileView={fileView}
                  onFileScope={onFileScope}
                  threadId={threadId}
                  canReveal={Boolean(meta?.capabilities?.reveal)}
                  activePath={activeFilePath}
                  compact={showSplitTree}
                  onUpload={onUpload}
                  onDelete={onDeleteFile}
                  onRefresh={onRefreshFiles}
                  onReveal={(path) => onReveal(path)}
                  loadedDirs={loadedDirs}
                  dirErrors={dirErrors}
                  onOpenDir={onOpenDir}
                  onSearch={onSearch}
                />
              }
            />
          </TabsContent>

          <TabsContent
            value="trace"
            className="thin-scrollbar min-h-0 flex-1 overflow-auto bg-card"
          >
            <TraceTab turns={turns} transcript={transcript} usage={usage} focusedTurnId={traceFocus.turnId} />
          </TabsContent>

          {memory ? (
            <TabsContent
              value="memory"
              className="flex min-h-0 flex-1 flex-col overflow-hidden bg-card"
            >
              <MemoryPanel key={memory.project?.id} {...memory} />
            </TabsContent>
          ) : null}
        </div>
      </Tabs>
    </aside>
  )
}

function AgentsTab({
  transcript,
  selected,
  onSelect,
  sort,
  onSortChange,
}: {
  transcript: TranscriptState
  selected?: string
  onSelect: (id?: string) => void
  sort: AgentRosterSort
  onSortChange: (sort: AgentRosterSort) => void
}) {
  const t = useT()
  const workers = transcript.agentOrder.filter((id) => id !== MANAGER_ID)

  if (selected && transcript.agents[selected]) {
    const agent = transcript.agents[selected]
    // Chrome sits outside the scroller: a sticky bar inside it lets the
    // transcript paint through the back button the moment you drag-scroll.
    return (
      <div className="flex min-h-0 flex-1 flex-col">
        <div
          data-testid="agent-chrome"
          className="flex shrink-0 items-center gap-2 border-b border-border bg-card px-2 py-2"
        >
          <Button
            variant="ghost"
            size="icon-sm"
            onClick={() => onSelect(undefined)}
            aria-label={t("panel.back")}
          >
            <ArrowLeft />
          </Button>
          <div className="flex min-w-0 flex-1 items-center gap-2">
            <StatusDot status={agent.status} />
            <AgentName agent={agent} prominent />
          </div>
          {agent.instruction ? (
            <AgentPromptButton instruction={agent.instruction} />
          ) : null}
        </div>
        <AgentFailure agent={agent} />
        <AgentLog key={agent.id} agent={agent} />
      </div>
    )
  }

  if (workers.length === 0) {
    return (
      <p className="px-4 py-8 text-center text-xs text-muted-foreground">
        {t("panel.noAgents")}
      </p>
    )
  }

  // Stopped tasks have no completion evidence and stay separate from Done.
  // The clock is this worker's own events, so a
  // resume does not look newly created.
  const active = sortAgentIds(
    workers.filter((id) => transcript.agents[id].status === "running"),
    transcript.agents,
    sort,
    t.locale,
  )
  const finished = sortAgentIds(
    workers.filter((id) => ["done", "failed"].includes(transcript.agents[id].status)),
    transcript.agents,
    sort,
    t.locale,
  )
  const stopped = sortAgentIds(
    workers.filter((id) => transcript.agents[id].status === "cancelled"),
    transcript.agents,
    sort,
    t.locale,
  )

  return (
    <div className="flex min-h-0 flex-1 flex-col">
      <RosterSort sort={sort} onChange={onSortChange} />
      <div data-testid="agent-roster" data-slot="agent-roster" className="thin-scrollbar min-h-0 flex-1 overflow-y-auto p-2">
        {active.length > 0 ? (
          <Section title={t("panel.active", { n: active.length })}>
            {active.map((id) => (
              <AgentRow key={id} agent={transcript.agents[id]} onSelect={onSelect} />
            ))}
          </Section>
        ) : null}
        {finished.length > 0 ? (
          <Section title={t("panel.done", { n: finished.length })}>
            {finished.map((id) => (
              <AgentRow key={id} agent={transcript.agents[id]} onSelect={onSelect} />
            ))}
          </Section>
        ) : null}
        {stopped.length > 0 ? (
          <Section title={t("panel.stopped", { n: stopped.length })}>
            {stopped.map((id) => (
              <AgentRow key={id} agent={transcript.agents[id]} onSelect={onSelect} />
            ))}
          </Section>
        ) : null}
      </div>
    </div>
  )
}

function RosterSort({
  sort,
  onChange,
}: {
  sort: AgentRosterSort
  onChange: (sort: AgentRosterSort) => void
}) {
  const t = useT()
  const dirLabel = sortDirLabel(sort, t)
  return (
    <div className="flex shrink-0 items-center gap-1 border-b border-border px-2 py-1.5">
      <Select
        value={sort.key}
        onValueChange={(key) => {
          if (isAgentSortKey(key)) onChange({ ...sort, key })
        }}
      >
        <SelectTrigger
          aria-label={t("panel.sortBy")}
          className={cn(chromeTypeClass, "h-7 w-auto max-w-48 shadow-none")}
        >
          <SelectValue />
        </SelectTrigger>
        <SelectContent>
          <SelectItem value="created">{t("panel.sortCreated")}</SelectItem>
          <SelectItem value="updated">{t("panel.sortUpdated")}</SelectItem>
          <SelectItem value="name">{t("panel.sortName")}</SelectItem>
        </SelectContent>
      </Select>
      <Button
        type="button"
        variant="outline"
        size="sm"
        className={cn(chromeTypeClass, "h-7 gap-1 px-2 shadow-none")}
        aria-label={dirLabel}
        onClick={() => onChange({ ...sort, dir: sort.dir === "asc" ? "desc" : "asc" })}
      >
        {sort.dir === "desc" ? <ArrowDownNarrowWide /> : <ArrowUpNarrowWide />}
        {dirLabel}
      </Button>
    </div>
  )
}

function sortDirLabel(sort: AgentRosterSort, t: Translate): string {
  if (sort.key === "name") return sort.dir === "asc" ? t("panel.sortAz") : t("panel.sortZa")
  return sort.dir === "desc" ? t("panel.sortNewest") : t("panel.sortOldest")
}

function Section({ title, children }: { title: string; children: React.ReactNode }) {
  return (
    <div className="mb-3">
      <p className="px-2 py-1.5 text-(length:--chrome-font-size) font-semibold text-muted-foreground">
        {title}
      </p>
      {children}
    </div>
  )
}

/** One worker's log. Same live-edge contract as the conversation: open at
 *  the latest line, follow while the reader stays there, freeze on wheel-up. */
function AgentLog({ agent }: { agent: AgentState }) {
  const t = useT()
  const loading = useApp((s) => s.agentLogLoading === agent.id)
  const scrollerRef = useRef<HTMLDivElement>(null)
  const last = agent.blocks.at(-1)
  const { showJump, jumpToLatest } = useTranscriptFollow({
    scrollerRef,
    loaded: true,
    threadId: agent.id,
    growthKey: `${agent.blocks.length}:${last?.text.length ?? 0}`,
  })
  return (
    <div className="relative flex min-h-0 flex-1 flex-col">
      <div
        ref={scrollerRef}
        data-testid="agent-scroller"
        data-quote-source=""
        className="thin-scrollbar min-h-0 flex-1 overflow-y-auto [overflow-anchor:none]"
      >
        {loading && agent.blocks.length === 0 ? (
          <p className="px-3 py-6 text-center text-xs text-muted-foreground">
            {t("transcript.agentLoading")}
          </p>
        ) : (
          <AgentTranscript agent={agent} />
        )}
      </div>
      {showJump ? (
        <Button
          type="button"
          variant="outline"
          size="icon"
          data-testid="agent-jump-to-latest"
          aria-label={t("transcript.jumpLatest")}
          className="absolute right-3 bottom-3 z-20 rounded-full bg-background shadow-md"
          onClick={jumpToLatest}
        >
          <ChevronDown />
        </Button>
      ) : null}
    </div>
  )
}

function AgentRow({
  agent,
  onSelect,
}: {
  agent: Pick<AgentState, "id" | "role" | "status" | "activity">
  onSelect: (id: string) => void
}) {
  const t = useT()
  return (
    <button
      type="button"
      data-agent-id={agent.id}
      onClick={() => onSelect(agent.id)}
      className="flex w-full items-center gap-2 rounded-md px-2 py-1.5 text-left transition-colors hover:bg-accent/60"
    >
      <span className="wb-agent-icon"><Bot size={17} aria-hidden="true" /><StatusDot status={agent.status} /></span>
      <span className="wb-agent-copy"><span className="wb-agent-name"><AgentName agent={agent} /></span>
      <MarqueeText
        text={agent.status === "cancelled" ? t("status.cancelled") : agent.status === "failed" ? t("agentFailure.viewReason") : toolDisplayName(agent.activity, t.locale)}
        active={agent.status === "running"}
        className="text-xs text-muted-foreground"
      /></span>
    </button>
  )
}

function AgentName({
  agent,
  prominent,
}: {
  agent: { role: string; id: string }
  prominent?: boolean
}) {
  const { name, tag } = agentRosterLabel(agent.role, agent.id)
  return (
    <>
      <span
        className={
          prominent
            ? "min-w-0 truncate text-sm font-medium"
            : "min-w-0 truncate text-sm"
        }
        title={agent.id}
      >
        {name}
      </span>
      {tag ? (
        <span className="shrink-0 text-xs text-muted-foreground">{tag}</span>
      ) : null}
    </>
  )
}

function countRunning(transcript: TranscriptState): number {
  return transcript.agentOrder.filter(
    (id) => id !== MANAGER_ID && transcript.agents[id].status === "running",
  ).length
}
