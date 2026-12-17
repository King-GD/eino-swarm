import { Activity, useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState, useSyncExternalStore, type ReactNode } from "react"

import { AccountModelsSync } from "@/components/app/account-models-sync"
import { EngineStartupBanner } from "@/components/app/engine-startup"
import {
  AppHeader,
  AppPalette,
  AppSettings,
  ConfiguredBanner,
  ErrorBanner,
  isDark,
  SettingsIdleChrome,
} from "@/components/app/app-chrome"
import { CompletionReader } from "@/components/app/completion-reader"
import { Composer } from "@/components/app/composer"
import { displayedModel, rememberedCatalogModel } from "@/lib/models"
import { DeleteProjectDialog } from "@/components/app/delete-project-dialog"
import { EmptyState } from "@/components/app/empty-state"
import { ExternalSkillsDialog } from "@/components/app/external-skills-dialog"
import { FindBar, useFindController } from "@/components/app/find-bar"
import { ConversationExportHost } from "@/components/app/conversation-export"
import { GraphCorrectionHost } from "@/components/app/graph/graph-correction-host"
import type { PanelTab } from "@/components/app/panel"
import { AppPanel } from "@/components/app/app-panel"
import { useRegisteredInspectorAutoOpen } from "@/components/app/inspector-panels"
import { ProjectDialog } from "@/components/app/project-dialog"
import { SelectionMenu } from "@/components/app/selection-menu"
import { SideChat } from "@/components/app/side-chat"
import { ScheduleDetail } from "@/components/app/schedule-inbox"
import { useVisibleDest } from "@/components/app/dest-rail"
import { Sidebar } from "@/components/app/sidebar"
import { ToastStack } from "@/components/app/toast-stack"
import { TerminalPanel } from "@/components/app/terminal-panel"
import { WelcomeGate } from "@/components/app/welcome-gate"
import { Transcript } from "@/components/app/transcript"
import { WorkspaceFilePreview } from "@/components/app/workspace-file-preview"
import { TooltipProvider } from "@/components/ui/tooltip"
import { api } from "@/lib/api"
import { toggleContentWidth, toggleTranscriptMode } from "@/lib/appearance"
import { attachExternalLinkHandler } from "@/lib/external-links"
import { findShortcut } from "@/lib/find"
import type { GraphCorrectionSourceDraft } from "@/lib/graph/corrections"
import { appendQuote } from "@/lib/quote"
import { composerDraftKey, composerDraftSession, type ComposerSelection } from "@/lib/composer-draft"
import { installComposerRecoveryAttribution } from "@/lib/composer-recovery"
import { liveWorkers } from "@/lib/transcript"
import { terminalShortcut, terminalTarget } from "@/lib/terminal"
import { officialModelLock, showLoginGate } from "@/lib/account-models"
import { isWelcomePane, visibleManagerBlockCount } from "@/lib/welcome"
import type { FileLocation, Project, SkillInfo } from "@/lib/types"
import { startSidebarSync } from "@/lib/sidebar-sync"
import { observeSystemTheme } from "@/lib/system-theme"
import { askingThreadIds } from "@/lib/thread-title"
import { installWindowsCaption } from "@/lib/titlebar"
import { useSideChatScope } from "@/lib/use-side-chat"
import { toggleLocalePref, useT } from "@/lib/use-t"
import { cn, isMac, readSidebarOpen, writeSidebarOpen } from "@/lib/utils"
import { COMPACT_WORKSPACE_MAX, COMPACT_WORKSPACE_QUERY, WIDE_WORKSPACE_MIN, WIDE_WORKSPACE_QUERY } from "@/lib/breakpoints"
import { useMediaQuery } from "@/lib/use-media-query"
import { choosePanel, panelOpenFor, settlePanel, type PanelChoice } from "@/lib/panel-choice"
import { appendFileReference, formatFileReference } from "@/lib/panel-width"
import { desktopShell, openLinksNatively } from "@/lib/shell"
import { applyTheme, useApp } from "@/store/app"
import { waitingThreadIds } from "@/store/app-schedule"
import { stopIsPending } from "@/store/app-turn-controls"
import { useSideChat } from "@/store/app-side-chat"
import { canCorrectWorkRecords, useGraphCorrections } from "@/store/graph-corrections"
import { useTraceFocus } from "@/store/trace-focus"
import { useProjects } from "@/store/projects"
import { useTerminal } from "@/store/terminal"
import { dismissWorkbenchOnEscape } from "@/store/workspace-workbench"
import { openSettings, useCoveredTranscript, useSettingsSheet } from "@/store/settings-sheet"
import { errorMessage, toastError, useToasts } from "@/store/toasts"

export function App() {
  const t = useT()
  useEffect(installComposerRecoveryAttribution, [])
  const boot = useApp((s) => s.boot)
  const openNative = openLinksNatively(useApp((s) => s.meta?.capabilities?.open_url), desktopShell())
  const booted = useRef(false)
  useEffect(() => {
    // StrictMode double-mount must not open two event streams.
    if (booted.current) return
    booted.current = true
    void boot()
  }, [boot])
  useEffect(installWindowsCaption, [])
  useEffect(
    () =>
      startSidebarSync(async () => {
        const s = useApp.getState()
        await s.syncThreads()
        // The listing tick used to skip waits. An armed chip then kept the
        // first next_run_at until a full reload, so a fired interval looked
        // overdue.
        await s.refreshSchedules({ silent: true })
      }),
    [],
  )
  useEffect(() => {
    // WKWebView loads a clicked http(s) href in this window, target=_blank
    // included. Catch every <a>, not just markdown, so the app is never
    // replaced by a third-party page.
    return attachExternalLinkHandler({
      openNative: openNative ? (url) => api.openURL(url) : undefined,
      // A desktop window has no address bar to fall back to.
      onOpenFailed: openNative ? (url) => toastError(url, { title: t("header.linkFailed") }) : undefined,
    })
  }, [openNative, t])

  return (
    <TooltipProvider delayDuration={400}>
      <div className="flex h-screen w-screen flex-col overflow-hidden bg-background text-foreground">
        <AppShell />
      </div>
      <ToastStack />
    </TooltipProvider>
  )
}

/** Subscribes to the inbox on its own. AppShell must not: a click here
 *  used to re-parse the conversation that stays mounted underneath. */
function ShellColumns({ children }: { children: ReactNode }) {
  const scheduled = useApp((s) => s.scheduleInboxOpen)
  return (
    <div
      className="wb-columns relative flex min-h-0 min-w-0 flex-1 overflow-hidden"
      data-testid={scheduled ? "schedule-page" : undefined}
      aria-labelledby={scheduled ? "schedule-page-title" : undefined}
    >
      {children}
    </div>
  )
}

function TaskBody({ chat }: { chat: ReactNode }) {
  const pane = useVisibleDest()
  if (pane === "scheduled") return <ScheduleDetail />
  return <><CompletionReader />{chat}</>
}

/** Chrome that must not re-render on every streamed token: sidebar, header,
 *  composer, and the panel subscribe to the slices they actually show.
 *  The composer's usage ring subscribes in a child so a token/usage pulse
 *  cannot rewrite the textarea while a CJK IME is composing. */
function AppShell() {
  const t = useT()
  const loginWall = useApp((s) => showLoginGate(s.meta))
  // A window that only briefly narrows must not overwrite the desktop layout.
  // Each width range keeps its own pick; only the desktop list choice is a
  // stored preference.
  const wideWorkspace = useMediaQuery(WIDE_WORKSPACE_QUERY, () => window.innerWidth >= WIDE_WORKSPACE_MIN)
  const compactWorkspace = useMediaQuery(COMPACT_WORKSPACE_QUERY, () => window.innerWidth <= COMPACT_WORKSPACE_MAX)
  const [widePanel, setWidePanel] = useState<PanelChoice>(null)
  const [smallPanel, setSmallPanel] = useState<PanelChoice>(null)
  const panelChoice = wideWorkspace ? widePanel : smallPanel
  const setPanelChoice = wideWorkspace ? setWidePanel : setSmallPanel
  const [desktopList, setDesktopList] = useState(() => readSidebarOpen(true))
  const [smallList, setSmallList] = useState(false)
  const sidebarOpen = compactWorkspace ? smallList : desktopList
  useEffect(() => { if (!compactWorkspace) setSmallList(false) }, [compactWorkspace])
  useEffect(() => { if (wideWorkspace) setSmallPanel(null) }, [wideWorkspace])
  const [panelTab, setPanelTab] = useState<PanelTab>("agents")
  const [paletteOpen, setPaletteOpen] = useState(false)
  const [projectDialog, setProjectDialog] = useState<ProjectDialogState>()
  const projectLoad = useRef<AbortController | null>(null)
  useEffect(() => () => projectLoad.current?.abort(), [])
  const openProjectDialog = async (project?: Project) => {
    projectLoad.current?.abort()
    useToasts.getState().dismiss("project:load")
    if (!project) {
      setProjectDialog({ open: true })
      return
    }
    // The sidebar snapshot can predate edits by an agent or another window.
    const load = new AbortController()
    projectLoad.current = load
    try {
      const fresh = await api.project(project.id, load.signal)
      if (!load.signal.aborted) setProjectDialog({ open: true, project: fresh })
    } catch (error) {
      if (!load.signal.aborted) {
        toastError(errorMessage(error), { id: "project:load", title: t("settings.loadFailed") })
      }
    } finally {
      if (projectLoad.current === load) projectLoad.current = null
    }
  }
  const [doomedProject, setDoomedProject] = useState<Project>()
  const [externalSkillsProject, setExternalSkillsProject] = useState<Project>()
  const [prefill, setPrefill] = useState("")
  const [prefillToken, setPrefillToken] = useState(0)
  const [focusSignal, setFocusSignal] = useState(0)
  const [focusSkill, setFocusSkill] = useState<{
    projectId: string
    name?: string
  }>()
  const find = useFindController()
  const {
    open: findOpen,
    query: findQuery,
    index: findIndex,
    total: findTotal,
    inputRef: findInputRef,
    setQuery: setFindQuery,
    setTotal: setFindTotal,
    openFind,
    close: closeFind,
    next: nextFind,
    selectQuery: selectFindQuery,
  } = find

  const newThread = useApp((s) => s.newThread)
  const setTheme = useApp((s) => s.setTheme)
  const theme = useApp((s) => s.theme)
  useEffect(() => observeSystemTheme(theme, applyTheme), [theme])
  const setLocale = useApp((s) => s.setLocale)
  const setAppearance = useApp((s) => s.setAppearance)
  const selectAgent = useApp((s) => s.selectAgent)
  const activeId = useApp((s) => s.activeId)
  const canCorrectGraph = useApp((s) => canCorrectWorkRecords(s.meta))
  const openGraphCorrection = useCallback((source: GraphCorrectionSourceDraft) => {
    const { activeId: currentThread, meta } = useApp.getState()
    if (activeId && currentThread === activeId && canCorrectWorkRecords(meta)) {
      useGraphCorrections.getState().open(activeId, meta?.data_generation ?? 0, { action: "add", source })
    }
  }, [activeId])
  const scheduledPane = useApp((s) => s.scheduleInboxOpen)
  const showThreadInspector = useApp((s) => Boolean(s.activeId && (
    s.activeId !== s.freshThreadId || s.status.running || s.transcript.running ||
    visibleManagerBlockCount(s.transcript) > 0 || s.historyHasMore || liveWorkers(s.transcript) > 0
  )))
  const panelOpen = panelOpenFor(panelChoice, activeId, wideWorkspace && (showThreadInspector || scheduledPane))
  // ⌘\ right after ⌘N lands before the new thread has an id; hold the pick
  // until creation has opened that thread.
  const creatingThread = useApp((s) => s.creatingThread)
  useEffect(() => {
    if (!creatingThread) {
      const settle = (choice: PanelChoice) => settlePanel(choice, useApp.getState().activeId)
      setWidePanel(settle)
      setSmallPanel(settle)
    }
  }, [creatingThread])
  // Width changes swap which state setter a panel action uses. Holding the
  // current one in a ref keeps showInspector stable, so a resize cannot replay
  // the pending trace request or re-run the registered inspector auto-open.
  const panelPick = useRef(setPanelChoice)
  useLayoutEffect(() => { panelPick.current = setPanelChoice }, [setPanelChoice])
  const selectInspectorTab = useCallback((tab: PanelTab) => {
    const traceFocus = useTraceFocus.getState()
    if (tab !== "trace" && traceFocus.turnId) traceFocus.clear()
    setPanelTab(tab)
  }, [])
  const showInspector = useCallback((tab: PanelTab) => {
    useSideChat.getState().close()
    const app = useApp.getState()
    panelPick.current(choosePanel(app.activeId, true, app.creatingThread))
    selectInspectorTab(tab)
  }, [selectInspectorTab])
  useRegisteredInspectorAutoOpen(activeId, showInspector)
  const traceRequest = useTraceFocus((s) => s.request)
  useEffect(() => useTraceFocus.getState().clear(), [activeId])
  useEffect(() => {
    if (useTraceFocus.getState().turnId) showInspector("trace")
  }, [traceRequest, showInspector])
  const trafficLights = desktopShell() && isMac()
  const side = useSideChatScope(activeId)
  const inlineFilesVisible = wideWorkspace && panelOpen && !side.shown && !scheduledPane && panelTab === "files"

  const togglePanel = useCallback(() => {
    const chat = useSideChat.getState()
    if (chat.session) chat.close()
    const app = useApp.getState()
    setPanelChoice(choosePanel(app.activeId, Boolean(chat.session) || !panelOpen, app.creatingThread))
  }, [panelOpen, setPanelChoice])

  const toggleSidebar = useCallback(() => {
    if (compactWorkspace) {
      setSmallList((open) => !open)
      return
    }
    const next = !desktopList
    writeSidebarOpen(next)
    setDesktopList(next)
  }, [compactWorkspace, desktopList])

  const focusComposer = useCallback(() => setFocusSignal((n) => n + 1), [])

  const spawnTerminal = useCallback(() => {
    const target = terminalTarget(
      useApp.getState().activeId,
      useProjects.getState().selectedId,
    )
    if (!target) return
    useTerminal.getState().spawn(target)
  }, [])

  const toggleTerminal = useCallback(() => {
    const target = terminalTarget(
      useApp.getState().activeId,
      useProjects.getState().selectedId,
    )
    useTerminal.getState().toggle(target)
  }, [])

  const addQuote = useCallback(
    (text: string) => {
      const draft = currentComposerDraft()
      void draft.load().then(() => draft.update({ quotes: appendQuote(draft.getSnapshot().draft.quotes, text) })).catch(() => undefined)
      focusComposer()
    },
    [focusComposer],
  )

  const citeWorkspaceFile = useCallback((path: string, location?: FileLocation, citeRoot?: string) => {
    if (!formatFileReference(path, location, citeRoot)) return
    const draft = currentComposerDraft()
    void draft.load().then(() => draft.update({ text: appendFileReference(draft.getSnapshot().draft.text, path, location, citeRoot) })).catch(() => undefined)
    focusComposer()
  }, [focusComposer])

  const startThread = useCallback(() => {
    useApp.getState().startDraft()
    focusComposer()
  }, [focusComposer])

  const startThreadInProject = useCallback(
    (project: Project) => {
      useApp.getState().startDraft(project.id)
      focusComposer()
    },
    [focusComposer],
  )

  const toggleTheme = useCallback(() => {
    setTheme(isDark(theme) ? "light" : "dark")
  }, [setTheme, theme])

  const toggleLocale = useCallback(() => {
    setLocale(toggleLocalePref(useApp.getState().locale))
  }, [setLocale])

  const toggleWidth = useCallback(() => {
    setAppearance({
      contentWidth: toggleContentWidth(useApp.getState().contentWidth),
    })
  }, [setAppearance])

  const toggleMode = useCallback(() => {
    setAppearance({
      transcriptMode: toggleTranscriptMode(useApp.getState().transcriptMode),
    })
  }, [setAppearance])

  const openAgent = useCallback(
    (id: string) => {
      selectAgent(id)
      showInspector("agents")
    },
    [selectAgent, showInspector],
  )

  const pickIdea = useCallback(
    (text: string) => {
      setPrefill(text)
      setPrefillToken((n) => n + 1)
      focusComposer()
    },
    [focusComposer],
  )

  const editWaitingInput = useCallback(
    (text: string, seq: number, queuedId?: string) => {
      const { activeId: threadId, threads } = useApp.getState()
      const planning = threads.find((row) => row.id === threadId)?.plan_mode
      const draft = currentComposerDraft()
      const source = queuedId !== undefined ? { id: queuedId, seq } : { steerSeq: seq }
      const remove = async () => {
        const state = useApp.getState()
        if (state.activeId !== threadId) return false
        return queuedId !== undefined ? state.deleteFollowup(queuedId, seq) : state.retractSteer(seq)
      }
      void draft.importQueuedDraft(text, remove, source, planning).then(() => {
        if (useApp.getState().activeId === threadId) focusComposer()
      }).catch((error: unknown) => {
        if (useApp.getState().activeId !== threadId) return
        if (queuedId !== undefined) void useApp.getState().refreshFollowups()
        useApp.getState().setError(error instanceof Error ? error.message : String(error))
      })
    },
    [focusComposer],
  )

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      // A local dialog or the focused side chat owns Escape.
      if (
        e.key === "Escape" &&
        (document.querySelector('[role="dialog"][data-state="open"]') ||
          (e.target instanceof Element && e.target.closest("#side-chat")))
      ) return
      const dialogOpen =
        paletteOpen ||
        useSettingsSheet.getState().open ||
        Boolean(projectDialog) ||
        Boolean(doomedProject) ||
        useApp.getState().scheduleInboxOpen
      if (e.key === "Escape" && !e.defaultPrevented && !findOpen && !dialogOpen && inlineFilesVisible && dismissWorkbenchOnEscape(e.target, activeId)) {
        e.preventDefault()
        return
      }
      const findAction = findShortcut(e, findOpen)
      if (findAction && !dialogOpen) {
        e.preventDefault()
        if (findAction.action === "open") openFind()
        else if (findAction.action === "select-query") selectFindQuery()
        else if (findAction.action === "next") nextFind(findAction.delta)
        else closeFind()
        return
      }
      const mod = e.metaKey || e.ctrlKey
      if (!mod) return
      if (showLoginGate(useApp.getState().meta) && e.key !== ",") return
      if (e.key === "k") {
        e.preventDefault()
        setPaletteOpen((open) => !open)
      } else if (e.key === "n") {
        e.preventDefault()
        void startThread()
      } else if (e.key === "b") {
        e.preventDefault()
        toggleSidebar()
      } else if (e.key === "\\") {
        e.preventDefault()
        togglePanel()
      } else if (terminalShortcut(e)) {
        e.preventDefault()
        toggleTerminal()
      } else if (e.key === ",") {
        e.preventDefault()
        openSettings()
      }
    }
    // Capture: ⌘F has to beat the webview's own find bar.
    window.addEventListener("keydown", onKey, true)
    return () => window.removeEventListener("keydown", onKey, true)
  }, [
    closeFind,
    doomedProject,
    findOpen,
    inlineFilesVisible,
    nextFind,
    openFind,
    paletteOpen,
    projectDialog,
    selectFindQuery,
    startThread,
    togglePanel,
    toggleSidebar,
    toggleTerminal,
    activeId,
  ])

  return (
    <WorkspaceFilePreview
      workbench={{ wide: wideWorkspace, visible: inlineFilesVisible, open: () => showInspector("files") }}
      onCiteFile={citeWorkspaceFile}>
    <>
      <SettingsIdleChrome>
      <AppHeader
        panelOpen={panelOpen && !side.shown}
        sidebarOpen={sidebarOpen}
        trafficInset={trafficLights}
        onTogglePanel={togglePanel}
        onToggleSidebar={toggleSidebar}
        onOpenTerminal={spawnTerminal}
        sideChat={side.toggle}
      />
      <ShellColumns>
        <AppSidebar
            listOpen={sidebarOpen}
            onSearch={() => setPaletteOpen(true)}
            onNew={() => void startThread()}
            onSettings={openSettings}
            onToggleTheme={toggleTheme}
            onToggleLocale={toggleLocale}
            onNewProject={() => void openProjectDialog()}
            onNewInProject={(project) => void startThreadInProject(project)}
            onHistoryReport={(project) => {
              if (useApp.getState().creatingThread) return
              useProjects.getState().select(project.id)
              void (async () => {
                const id = await newThread(project.id, undefined, t("projects.historyTitle"))
                if (id) await useApp.getState().send(t("projects.historyPrompt"), undefined, { threadId: id, historyReport: true })
              })()
            }}
            onEditProject={(project) => void openProjectDialog(project)}
            onDeleteProject={(project) => {
              projectLoad.current?.abort()
              setDoomedProject(project)
            }}
            onOpenExternalSkills={setExternalSkillsProject}
            onOpenSkill={(project, skill) => {
              // The list is the directory; the Memory tab is the document.
              // Selecting the project loads its notes so the panel is not
              // still showing whatever conversation happened to be open.
              void useApp.getState().selectProject(project.id)
              useProjects.getState().seeMemory()
              showInspector("memory")
              setFocusSkill({ projectId: project.id, name: skill?.name })
            }}
          />

        <div className="flex min-w-0 flex-1">
        {/* Keep the sign-in layer above chat but below menus extending from the icon rail. */}
        <main className={cn("wb-conversation-surface relative flex min-w-0 flex-1 flex-col", loginWall && "isolate")}>
          <EngineStartupBanner />
          <ConfiguredBanner onConfigure={() => openSettings("models")} />
          <AccountModelsSync />
          <WelcomeGate />
          <ErrorBanner />
          <TaskBody
            chat={
          <div
            data-composer-stage=""
            data-testid="composer-stage"
            className="relative min-h-0 min-w-0 flex-1"
            inert={loginWall || undefined}
          >
            <div className="absolute inset-0 flex min-h-0 min-w-0 flex-col overflow-hidden">
                <TranscriptPane
                  onSelectAgent={openAgent}
                  onPickIdea={pickIdea}
                  onEditQueuedSteer={editWaitingInput}
                  findQuery={findOpen ? findQuery : ""}
                  findIndex={findIndex}
                  onFindCount={setFindTotal}
                />
            </div>
            <AppComposer
              prefill={prefill}
              prefillToken={prefillToken}
              focusSignal={focusSignal}
              onEditFollowup={(id, text, seq) => editWaitingInput(text, seq, id)}
              onEditProviders={() => openSettings("models")}
              onOpenSideChat={side.fromComposer}
            />
            {findOpen ? (
              <FindBar
                query={findQuery}
                index={findIndex}
                total={findTotal}
                inputRef={findInputRef}
                onQuery={setFindQuery}
                onNext={nextFind}
                onClose={closeFind}
              />
            ) : null}
          </div>
            }
          />
          <TerminalPanel onNew={spawnTerminal} />
        </main>

          {side.shown && side.owner ? (
            <SideChat key={side.owner} threadId={side.owner} onClose={side.close} />
          ) : null}
        </div>

        {/* Keep unsaved notes in the editor when the inspector folds. */}
        {!side.shown && (panelOpen || panelTab === "memory") ? (
          <Activity mode={panelOpen ? "visible" : "hidden"}>
            <AppPanel
              tab={panelTab}
              onTabChange={(tab) => {
                if (tab !== "memory") setFocusSkill(undefined)
                selectInspectorTab(tab)
              }}
              focusSkill={focusSkill}
              onCiteFile={citeWorkspaceFile}
            />
          </Activity>
        ) : null}
      </ShellColumns>

      <SelectionMenu key={`${activeId ?? ""}:${side.owner ?? ""}`} threadId={activeId ?? undefined} onAdd={addQuote} onAsk={side.fromQuote}
        onGraphCorrection={canCorrectGraph && !loginWall ? openGraphCorrection : undefined} />
      <ConversationExportHost blocked={loginWall} />
      <GraphCorrectionHost threadId={loginWall ? undefined : activeId} onOpenGraph={() => showInspector("graph")} />

      <AppPalette
        open={paletteOpen}
        onOpenChange={setPaletteOpen}
        onNew={() => void startThread()}
        onSettings={openSettings}
        onToggleTheme={toggleTheme}
        onToggleLocale={toggleLocale}
        onToggleContentWidth={toggleWidth}
        onToggleTranscriptMode={toggleMode}
        onToggleSidebar={toggleSidebar}
        onFind={openFind}
        onOpenTerminal={spawnTerminal}
      />

      <AppProjectDialog
        state={projectDialog}
        onOpenChange={(open) =>
          setProjectDialog((s) => (open ? s : undefined))
        }
      />

      {externalSkillsProject ? (
        <ExternalSkillsDialog
          key={externalSkillsProject.id}
          project={externalSkillsProject}
          onClose={() => setExternalSkillsProject(undefined)}
        />
      ) : null}

      <AppDeleteProject
        project={doomedProject}
        onOpenChange={(open) => {
          if (!open) setDoomedProject(undefined)
        }}
      />
      </SettingsIdleChrome>

      <AppSettings trafficInset={trafficLights} />
    </>
    </WorkspaceFilePreview>
  )
}

function AppDeleteProject({
  project,
  onOpenChange,
}: {
  project?: Project
  onOpenChange: (open: boolean) => void
}) {
  const remove = useProjects((s) => s.remove)
  const refreshThreads = useApp((s) => s.refreshThreads)
  return (
    <DeleteProjectDialog
      project={project}
      onOpenChange={onOpenChange}
      onConfirm={(p) => {
        void remove(p.id).then(() => refreshThreads())
      }}
    />
  )
}

interface ProjectDialogState {
  open: boolean
  project?: Project
}

function AppProjectDialog({
  state,
  onOpenChange,
}: {
  state?: ProjectDialogState
  onOpenChange: (open: boolean) => void
}) {
  const create = useProjects((s) => s.create)
  const update = useProjects((s) => s.update)
  const memoryAvailable = useApp((s) => s.meta?.capabilities?.memory ?? false)
  const selectProject = useApp((s) => s.selectProject)
  const project = state?.project
  return (
    <ProjectDialog
      open={Boolean(state?.open)}
      project={project}
      memoryAvailable={memoryAvailable}
      onOpenChange={onOpenChange}
      onSave={project ? (patch) => update(project.id, patch) : create}
      onCreated={selectProject}
    />
  )
}

function AppSidebar({
  listOpen,
  onNew,
  onSearch,
  onSettings,
  onToggleTheme,
  onToggleLocale,
  onNewProject,
  onNewInProject,
  onHistoryReport,
  onEditProject,
  onDeleteProject,
  onOpenSkill,
  onOpenExternalSkills,
}: {
  listOpen: boolean
  onNew: () => void
  onSearch: () => void
  onSettings: () => void
  onToggleTheme: () => void
  onToggleLocale: () => void
  onNewProject: () => void
  onNewInProject: (project: Project) => void
  onHistoryReport?: (project: Project) => void
  onEditProject: (project: Project) => void
  onDeleteProject: (project: Project) => void
  onOpenSkill: (project: Project, skill?: SkillInfo) => void
  onOpenExternalSkills: (project: Project) => void
}) {
  const threads = useApp((s) => s.threads)
  const activeId = useApp((s) => s.activeId)
  const running = useApp((s) => s.status.running)
  const awaitingAnswer = useApp((s) => Boolean(s.status.awaiting_answer))
  const overlayRunningId = threads.find((t) => t.running && t.id !== activeId)?.id
  const schedules = useApp((s) => s.schedules)
  const waitingIds = useMemo(
    () => waitingThreadIds(schedules, threads),
    [schedules, threads],
  )
  const askingIds = useMemo(
    () => askingThreadIds(threads, activeId, awaitingAnswer),
    [threads, activeId, awaitingAnswer],
  )
  const openThread = useApp((s) => s.openThread)
  const renameThread = useApp((s) => s.renameThread)
  const deleteThread = useApp((s) => s.deleteThread)
  const reorderThreads = useApp((s) => s.reorderThreads)
  const selectProject = useApp((s) => s.selectProject)
  const projects = useProjects((s) => s.projects)
  const projectsLoaded = useProjects((s) => s.projectsLoaded)
  const selectedProjectId = useProjects((s) => s.selectedId)
  const reorderProjects = useProjects((s) => s.reorder)
  const pinThread = useApp((s) => s.pinThread)
  return (
    <Sidebar
      listOpen={listOpen}
      threads={threads}
      activeId={activeId}
      runningId={running ? activeId : overlayRunningId}
      waitingIds={waitingIds}
      askingIds={askingIds}
      onNew={onNew}
      onSearch={onSearch}
      onOpen={(id) => {
        void openThread(id)
      }}
      onRename={(id, title) => void renameThread(id, title)}
      onDelete={(id) => void deleteThread(id)}
      onReorder={(ids) => void reorderThreads(ids)}
      onSettings={onSettings}
      onToggleTheme={onToggleTheme}
      onToggleLocale={onToggleLocale}
      projects={projects}
      projectsLoaded={projectsLoaded}
      selectedProjectId={selectedProjectId}
      onSelectProject={(id) => void selectProject(id)}
      onNewProject={onNewProject}
      onNewInProject={onNewInProject}
      onHistoryReport={onHistoryReport}
      onEditProject={onEditProject}
      onDeleteProject={onDeleteProject}
      onOpenSkill={onOpenSkill}
      onOpenExternalSkills={onOpenExternalSkills}
      onReorderProjects={(ids) => void reorderProjects(ids)}
      onPin={(id, pinned) => void pinThread(id, pinned)}
    />
  )
}

function TranscriptPane({
  onSelectAgent,
  onPickIdea,
  onEditQueuedSteer,
  findQuery,
  findIndex,
  onFindCount,
}: {
  onSelectAgent: (id: string) => void
  onPickIdea: (text: string) => void
  onEditQueuedSteer: (text: string, seq: number) => void
  findQuery: string
  findIndex: number
  onFindCount: (total: number) => void
}) {
  const activeId = useApp((s) => s.activeId)
  const loaded = useApp((s) => s.loaded)
  const fresh = useApp((s) => Boolean(s.activeId && s.activeId === s.freshThreadId))
  const transcript = useCoveredTranscript()
  const running = useApp((s) => s.status.running || s.transcript.running)
  const historyHasMore = useApp((s) => s.historyHasMore)
  const send = useApp((s) => s.send)
  const continueFailed = useApp((s) => s.continueFailed)
  const resendUser = useCallback(
    (text: string, seq: number, removeImageIds?: string[], planningOnly?: boolean) => {
      return send(text, undefined, { fromEventSeq: seq, removeImageIds, planningOnly })
    },
    [send],
  )
  const showEmptyState = isWelcomePane({
    activeId,
    loaded: loaded || fresh,
    visibleManagerBlocks: visibleManagerBlockCount(transcript),
    running,
    workerCount: liveWorkers(transcript),
    historyHasMore,
  })
  useEffect(() => {
    if (showEmptyState) onFindCount(0)
  }, [showEmptyState, onFindCount])
  if (showEmptyState) {
    return <EmptyState onPick={onPickIdea} />
  }
  return (
    <Transcript
      key={activeId}
      state={transcript}
      loaded={loaded}
      onSelectAgent={onSelectAgent}
      onResendUser={resendUser}
      onContinueFailed={continueFailed}
      onEditQueuedSteer={onEditQueuedSteer}
      findQuery={findQuery}
      findIndex={findIndex}
      onFindCount={onFindCount}
    />
  )
}

function currentComposerDraft() {
  return composerDraftSession(composerDraftKey(useApp.getState().activeId, useProjects.getState().selectedId))
}

function AppComposer({
  prefill,
  prefillToken,
  focusSignal,
  onEditFollowup,
  onEditProviders,
  onOpenSideChat,
}: {
  prefill: string
  prefillToken: number
  focusSignal: number
  onEditFollowup: (id: string, text: string, seq: number) => void
  onEditProviders: () => void
  onOpenSideChat: (question: string) => boolean
}) {
  // Do not select `usage` here. That pulse is one object per model call and
  // would re-render the controlled textarea while a CJK IME is composing.
  const running = useApp((s) => s.status.running)
  const compressing = useApp((s) => Boolean(s.status.compressing))
  const goalVerification = useApp((s) => s.status.goal_verification)
  const models = useApp((s) => s.models)
  const thread = useApp((s) => s.threads.find((row) => row.id === s.activeId))
  const activeId = useApp((s) => s.activeId)
  const meta = useApp((s) => s.meta)
  const send = useApp((s) => s.send)
  const interrupt = useApp((s) => s.interrupt)
  const stopping = useApp(stopIsPending)
  const followups = useApp((s) => s.followups)
  const steerFollowup = useApp((s) => s.steerFollowup)
  const activeTurnId = useApp((s) => s.status.running ? s.status.turn_id : undefined)
  const waitingForAnswer = useApp((s) => s.status.awaiting_answer)
  const deleteFollowup = useApp((s) => s.deleteFollowup)
  const clearFollowups = useApp((s) => s.clearFollowups)
  const upload = useApp((s) => s.upload)
  const refreshThreads = useApp((s) => s.refreshThreads)
  const refreshCatalogs = useApp((s) => s.refreshCatalogs)
  const newThread = useApp((s) => s.newThread)
  const creatingThread = useApp((s) => s.creatingThread)
  const projectId = useProjects((s) => s.selectedId)
  const lockedModel = officialModelLock(meta?.account_models, meta?.model_policy)
  const draftKey = composerDraftKey(activeId, projectId)
  const draft = composerDraftSession(draftKey)
  // Subscribe to choices alone. Text input and attachment saves must not
  // rerender the whole composer or interrupt an IME composition.
  const selection = useSyncExternalStore(draft.subscribe, () => draft.getSnapshot().draft.selection)
  const choice = activeId ? thread : selection
  const provider = (lockedModel ? undefined : choice?.provider_id) || meta?.default_provider
  const model = lockedModel ? undefined : choice?.model
  const modelSettingsWrite = useRef(false)
  const modelSettingsPending = useApp((s) => s.modelSettingsPending)
  const setModelSettingsPending = useApp((s) => s.setModelSettingsPending)
  const changeModelSettings = async (patch: ComposerSelection) => {
    if (modelSettingsWrite.current || creatingThread) return
    modelSettingsWrite.current = true
    setModelSettingsPending(true)
    try {
      if (activeId) {
        await api.patchThread(activeId, patch)
        await refreshThreads()
      } else {
        await draft.chooseModel(patch)
      }
    } catch (err) {
      useApp.getState().setError(errorMessage(err))
    } finally {
      modelSettingsWrite.current = false
      setModelSettingsPending(false)
    }
  }
  const pinnedCatalog = useRef("")
  useEffect(() => {
    if (!thread || lockedModel || modelSettingsPending) return
    const remember = rememberedCatalogModel(
      displayedModel(models, thread.provider_id || meta?.default_provider, thread.model),
      thread.model,
    )
    if (!remember) return
    const key = `${thread.id}\t${remember.providerId}\t${remember.model}`
    if (pinnedCatalog.current === key) return
    pinnedCatalog.current = key
    void api.patchThread(thread.id, { provider_id: remember.providerId, model: remember.model }).then(() => refreshThreads())
  }, [thread, lockedModel, modelSettingsPending, models, meta?.default_provider, refreshThreads])
  const setGoal = useApp((s) => s.setGoal)
  const editGoal = useApp((s) => s.editGoal)
  const resumeGoal = useApp((s) => s.resumeGoal)
  const compactThread = useApp((s) => s.compactThread)
  const setPlan = useApp((s) => s.setPlan)
  const savePlan = useApp((s) => s.savePlan)
  const implementPlan = useApp((s) => s.implementPlan)
  const leavePlan = useApp((s) => s.leavePlan)
  const awaitingAnswer = useApp((s) => Boolean(s.status.awaiting_answer))
  return (
    <Composer
      draftKey={draftKey}
      onResolveThread={async () => activeId ?? await newThread(projectId, draftKey)}
      running={running}
      compressing={compressing}
      models={models}
      provider={provider}
      model={model}
      modelSettingsPending={modelSettingsPending}
      onModelChange={(providerId, name) => void changeModelSettings({ provider_id: providerId, model: name })}
      reasoning={choice?.reasoning_effort ?? ""}
      reasoningLevels={meta?.reasoning_levels ?? []}
      onReasoningChange={(level) => void changeModelSettings({ reasoning_effort: level })}
      onSend={(text, images, opts) => send(text, images, opts)}
      onStop={() => void interrupt()}
      stopping={stopping}
      onUpload={upload}
      onRefreshModels={() => refreshCatalogs()}
      onEditProviders={onEditProviders}
      onOpenSideChat={onOpenSideChat}
      restoring={meta?.startup === "restoring"}
      canStopWhileRestoring={Boolean(activeId)}
      creatingThread={creatingThread}
      prefill={prefill}
      prefillToken={prefillToken}
      focusSignal={focusSignal}
      followups={followups}
      activeTurnId={activeTurnId}
      waitingForAnswer={waitingForAnswer}
      onSteerFollowup={(item, mode) => void steerFollowup(item.id, mode, activeTurnId, item.seq)}
      onDeleteFollowup={(item) => void deleteFollowup(item.id, item.seq)}
      onEditFollowup={(item) => onEditFollowup(item.id, item.text, item.seq)}
      onClearFollowups={(items) => void clearFollowups(items)}
      goal={thread?.goal}
      goalComplete={thread?.goal_complete}
      goalBlocked={thread?.goal_blocked}
      goalBlockReason={thread?.goal_block_reason}
      goalVerification={goalVerification}
      goalCapped={thread?.goal_capped}
      goalIdle={thread?.goal_idle}
      goalPauseReason={thread?.goal_pause_reason}
      goalStartedAt={thread?.goal_started_at}
      contextChars={thread?.context_chars}
      contextBudget={thread?.context_budget ?? meta?.swarm.context_char_budget}
      onSetGoal={(text, id) => thread?.plan_mode
        ? send(`/goal ${text}`, undefined, { threadId: id ?? thread.id, command: "goal", planningOnly: true })
        : setGoal(text, id)}
      onClearGoal={() => setGoal("")}
      onEditGoal={(text) => editGoal(text)}
      onResumeGoal={() => void resumeGoal()}
      onCompact={() => void compactThread()}
      planMode={thread?.plan_mode}
      planMarkdown={thread?.plan_markdown}
      awaitingAnswer={awaitingAnswer}
      onSetPlan={(text, id) => setPlan(text, id)}
      onSavePlan={thread ? (text, original) => savePlan(text, thread.id, original) : undefined}
      onImplementPlan={thread ? () => void implementPlan(thread) : undefined}
      onLeavePlan={() => void leavePlan()}
    />
  )
}
