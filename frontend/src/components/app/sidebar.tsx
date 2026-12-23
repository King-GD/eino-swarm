import { MessageSquarePlus, Search, SquarePen } from "lucide-react"
import { useLayoutEffect, useMemo, useRef, useState } from "react"
import railLight from "@/assets/fofa-rail-light.svg"
import railDark from "@/assets/fofa-rail-dark.svg"
import fofaLight from "@/assets/fofa-one-light.svg"
import fofaDark from "@/assets/fofa-one-dark.svg"

import { Button } from "@/components/ui/button"
import { ProjectList } from "@/components/app/project-list"
import { ConfirmDeleteDialog } from "@/components/app/confirm-delete-dialog"
import { ResizeHandle } from "@/components/app/resize-handle"
import { SidebarSection } from "@/components/app/sidebar-section"
import { SidebarThreadGroup } from "@/components/app/sidebar-thread-group"
import { SidebarThreadRow } from "@/components/app/sidebar-thread-row"
import { DestRail, useVisibleDest } from "@/components/app/dest-rail"
import { ScheduleListPane } from "@/components/app/schedule-inbox"
import {
  isProjectExpanded,
  readProjectExpanded,
  readSectionExpanded,
  runningProjectIds,
  writeProjectExpanded,
  writeSectionExpanded,
  type SectionId,
} from "@/lib/sidebar-collapse"
import { chromeTypeClass } from "@/lib/chrome-type"
import { sidebarBuckets } from "@/lib/sidebar-groups"
import {
  SIDEBAR_WIDTH_MAX,
  SIDEBAR_WIDTH_MIN,
  SIDEBAR_WIDTH_VAR,
  applySidebarWidth,
  hydrateSidebarWidth,
  paintSidebarWidth,
} from "@/lib/sidebar-width"
import type { Project, SkillInfo, Thread } from "@/lib/types"
import { useT } from "@/lib/use-t"
import { cn } from "@/lib/utils"

function deleteDisplayName(name: string) {
  const characters = Array.from(name)
  if (characters.length <= 48) return name
  return `${characters.slice(0, 35).join("")}…${characters.slice(-12).join("")}`
}

/** The active rail item selects projects, conversations without a project or waits. */
export function Sidebar({
  threads,
  activeId,
  runningId,
  waitingIds,
  askingIds,
  onNew,
  onSearch,
  onOpen,
  onRename,
  onDelete,
  onSettings,
  onToggleTheme,
  onToggleLocale,
  projects,
  projectsLoaded,
  selectedProjectId,
  onSelectProject,
  onNewProject,
  onNewInProject,
  onHistoryReport,
  onEditProject,
  onDeleteProject,
  onOpenSkill,
  onOpenExternalSkills,
  onReorder,
  onReorderProjects,
  onPin,
  listOpen = true,
}: {
  threads: Thread[]
  activeId?: string
  runningId?: string
  waitingIds?: ReadonlySet<string>
  askingIds?: ReadonlySet<string>
  onNew: () => void
  onSearch: () => void
  onOpen: (id: string) => void
  onRename: (id: string, title: string) => void
  onDelete: (id: string) => void
  onSettings: () => void
  onToggleTheme: () => void
  onToggleLocale: () => void
  projects: Project[]
  projectsLoaded: boolean
  selectedProjectId?: string
  onSelectProject: (id?: string) => void
  onNewProject: () => void
  onNewInProject: (project: Project) => void
  onHistoryReport?: (project: Project) => void
  onEditProject: (project: Project) => void
  onDeleteProject: (project: Project) => void
  onOpenSkill: (project: Project, skill?: SkillInfo) => void
  onOpenExternalSkills?: (project: Project) => void
  onReorder: (ids: string[]) => void
  onReorderProjects: (ids: string[]) => void
  onPin: (id: string, pinned: boolean) => void
  listOpen?: boolean
}) {
  const t = useT()
  const pane = useVisibleDest()
  const currentId = pane === "projects" || pane === "chats" ? activeId : undefined
  const buckets = useMemo(() => sidebarBuckets(threads), [threads])
  const [startWidth] = useState(hydrateSidebarWidth)
  const [doomed, setDoomed] = useState<Thread>()
  const [expanded, setExpanded] = useState(readProjectExpanded)
  const [sections, setSections] = useState(readSectionExpanded)
  const setSectionOpen = (id: SectionId, open: boolean) => {
    if (sections[id] === open) return
    const next = { ...sections, [id]: open }
    setSections(next)
    writeSectionExpanded(next)
  }
  const toggleSection = (id: SectionId) => setSectionOpen(id, !sections[id])
  const pinRecent = (id: string, pinned: boolean) => {
    if (pinned) setSectionOpen("pinnedRecents", true)
    onPin(id, pinned)
  }
  const pinnedSection = pane === "chats" ? "pinnedRecents" : "pinned"
  const pinnedThreads = buckets[pinnedSection]
  const threadScroll = useRef<HTMLDivElement>(null)
  const pendingPinFocus = useRef<{
    id: string
    projectId?: string
    section: "pinned" | "pinnedRecents"
    trigger: HTMLButtonElement
    menu: HTMLElement | null
  } | null>(null)
  useLayoutEffect(() => {
    const pending = pendingPinFocus.current
    if (!pending) return
    if (!listOpen || pending.section !== pinnedSection || pane === "scheduled") {
      pendingPinFocus.current = null
      return
    }
    if (pinnedThreads.some((thread) => thread.id === pending.id)) return
    pendingPinFocus.current = null
    const focused = document.activeElement
    if (focused !== document.body && focused !== pending.trigger && !pending.menu?.contains(focused)) return

    const section = threadScroll.current?.querySelector(
      pending.projectId ? '[data-sidebar-section="project-list"]' : '[data-sidebar-section="recents-list"]',
    )
    const project = Array.from(section?.querySelectorAll<HTMLElement>("[data-sidebar-project]") ?? [])
      .find((element) => element.dataset.sidebarProject === pending.projectId)
    const group = pending.projectId ? project : section
    const more = Array.from(group?.querySelectorAll<HTMLButtonElement>("[data-sidebar-thread-more]") ?? [])
      .find((button) => button.dataset.sidebarThreadMore === pending.id)
    const next = more
      ?? project?.querySelector<HTMLButtonElement>("[data-sidebar-project-toggle]")
      ?? section?.querySelector<HTMLButtonElement>("[data-sidebar-section-toggle]")
    next?.focus()
  }, [listOpen, pane, pinnedSection, pinnedThreads])
  const activeProjectId = threads.find((th) => th.id === currentId)?.project_id
  const busyProjects = useMemo(
    () => runningProjectIds(threads, runningId, waitingIds),
    [threads, runningId, waitingIds],
  )
  const openByProject = useMemo(() => {
    const next: Record<string, boolean> = {}
    for (const project of projects) {
      next[project.id] = isProjectExpanded(project.id, {
        activeProjectId,
        selectedId: selectedProjectId,
        runningProjectIds: busyProjects,
        overrides: expanded,
      })
    }
    return next
  }, [projects, activeProjectId, selectedProjectId, expanded, busyProjects])
  const askDelete = (id: string) => {
    const hit = threads.find((th) => th.id === id)
    if (hit) setDoomed(hit)
  }

  return (
    // The resize strip hangs 4px into the transcript. This column is the
    // earlier flex sibling; without a stacking context the main column
    // paints over that overlap and the drag dies.
    <aside
      id="workspace-sidebar"
      data-testid="conversation-list"
      data-expanded={listOpen}
      data-workspace-sidebar=""
      className="relative z-10 flex h-full shrink-0 bg-sidebar"
      style={{
        width: listOpen
          ? `var(${SIDEBAR_WIDTH_VAR}, ${startWidth}px)`
          : "var(--dest-rail-width)",
      }}
    >
      {listOpen ? (
        <ResizeHandle
          width={startWidth}
          onWidthChange={paintSidebarWidth}
          onWidthCommit={applySidebarWidth}
          edge="right"
          label={t("sidebar.resize")}
          min={SIDEBAR_WIDTH_MIN}
          max={SIDEBAR_WIDTH_MAX}
        />
      ) : null}
      <div className="wb-brand">
        <div role="img" aria-label={`${t("app.name")} Alpha`} title={`${t("app.name")} Alpha`}>
          {listOpen ? <>
            <img className="wb-logo-light" src={fofaLight} alt="" width={108} height={28} />
            <img className="wb-logo-dark" src={fofaDark} alt="" width={108} height={28} />
          </> : <>
            <img className="wb-mark-light" src={railLight} alt="" width={24} height={24} />
            <img className="wb-mark-dark" src={railDark} alt="" width={24} height={24} />
          </>}
          <span className="fofa-alpha">Alpha</span>
        </div>
        {listOpen && (
          <Button variant="ghost" size="icon-sm" className="ml-auto" onClick={onSearch}
            aria-label={t("sidebar.searchLabel")} title={t("sidebar.searchLabel")}>
            <Search />
          </Button>
        )}
      </div>
      <div className="wb-new-row">
        <Button onClick={onNew} aria-label={t("sidebar.newConversation")} title={t("sidebar.newConversation")}
          variant="ghost" className="wb-new-chat">
          <SquarePen />{listOpen ? <span>{t("sidebar.newConversation")}</span> : null}
        </Button>
      </div>
      <DestRail
        edge={listOpen}
        onSettings={onSettings}
        onToggleTheme={onToggleTheme}
        onToggleLocale={onToggleLocale}
      />
      {listOpen ? (
      <div className="wb-nav-content flex min-h-0 min-w-0 flex-1 flex-col">
        {pane === "projects" || pane === "chats" ? (
          <div
            key={pane}
            ref={threadScroll}
            data-sidebar-thread-scroll
            className="thin-scrollbar min-h-0 flex-1 overflow-y-auto px-(--sidebar-list-px) pb-3 pt-1"
          >
            {pinnedThreads.length > 0 ? (
              <SidebarSection
                testId={pane === "projects" ? "pinned-list" : "pinned-recents-list"}
                label={t("sidebar.pinned")}
                open={sections[pinnedSection]}
                onToggle={() => toggleSection(pinnedSection)}
              >
                {pinnedThreads.map((thread) => (
                  <SidebarThreadRow
                    key={thread.id}
                    thread={thread}
                    active={thread.id === currentId}
                    running={thread.running || thread.id === runningId}
                    waiting={waitingIds?.has(thread.id)}
                    asking={Boolean(askingIds?.has(thread.id) || thread.awaiting_answer)}
                    onOpen={onOpen}
                    onRename={onRename}
                    onDelete={askDelete}
                    onPin={pane === "projects" ? onPin : pinRecent}
                    onKeyboardUnpin={(trigger) => {
                      pendingPinFocus.current = {
                        id: thread.id,
                        projectId: thread.project_id,
                        section: pinnedSection,
                        trigger,
                        menu: document.getElementById(trigger.getAttribute("aria-controls") ?? ""),
                      }
                    }}
                  />
                ))}
              </SidebarSection>
            ) : null}
            {pane === "projects" ? (
              <ProjectList
                projects={projects}
                showEmptyHint={projectsLoaded}
                threadsByProject={buckets.byProject}
                expanded={openByProject}
                activeId={currentId}
                runningId={runningId}
                waitingIds={waitingIds}
                askingIds={askingIds}
                sectionOpen={sections.projects}
                onToggleSection={() => toggleSection("projects")}
                onSelect={onSelectProject}
                onToggle={(id) => {
                  const next = { ...expanded, [id]: !openByProject[id] }
                  setExpanded(next)
                  writeProjectExpanded(next)
                }}
                onNew={onNewProject}
                onNewConversation={onNewInProject}
                onHistoryReport={onHistoryReport}
                onEdit={onEditProject}
                onDelete={onDeleteProject}
                onOpenSkill={onOpenSkill}
                onOpenExternalSkills={onOpenExternalSkills}
                onReorder={onReorderProjects}
                onOpenThread={onOpen}
                onRenameThread={onRename}
                onDeleteThread={askDelete}
                onReorderThreads={onReorder}
                onPinThread={onPin}
              />
            ) : buckets.recents.length > 0 ? (
              <SidebarSection
                testId="recents-list"
                label={t("sidebar.recents")}
                open={sections.recents}
                onToggle={() => toggleSection("recents")}
                actions={
                  <Button
                    variant="ghost"
                    size="icon-xs"
                    data-testid="recents-new"
                    onClick={onNew}
                    aria-label={t("sidebar.newInRecents")}
                    title={t("sidebar.newInRecents")}
                  >
                    <MessageSquarePlus />
                  </Button>
                }
              >
                <SidebarThreadGroup
                  threads={buckets.recents}
                  activeId={currentId}
                  runningId={runningId}
                  waitingIds={waitingIds}
                  askingIds={askingIds}
                  onOpen={onOpen}
                  onRename={onRename}
                  onDelete={askDelete}
                  onPin={pinRecent}
                  onReorder={onReorder}
                />
              </SidebarSection>
            ) : (
              <p className={cn(chromeTypeClass, "px-(--sidebar-row-px) py-6 text-sidebar-foreground/70")}>
                {t("sidebar.empty")}
              </p>
            )}
          </div>
        ) : null}
        {pane === "scheduled" ? <ScheduleListPane /> : null}

      </div>
      ) : null}
      <ConfirmDeleteDialog
        open={Boolean(doomed)}
        title={t("thread.deleteTitle", {
          name: deleteDisplayName(doomed?.title?.trim() || t("sidebar.untitled")),
        })}
        description={t("thread.deleteDesc")}
        confirmLabel={t("thread.deleteConfirm")}
        cancelLabel={t("confirm.cancel")}
        onOpenChange={(open) => {
          if (!open) setDoomed(undefined)
        }}
        onConfirm={() => {
          if (doomed) onDelete(doomed.id)
        }}
      />
    </aside>
  )
}
