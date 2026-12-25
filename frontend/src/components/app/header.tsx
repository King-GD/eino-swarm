import { Folder, MessageSquare, PanelLeft, PanelRight, Plus, Share2, SquareTerminal, WifiOff } from "lucide-react"
import { useEffect, useState, type RefObject } from "react"

import { AskMark } from "@/components/app/ask-mark"
import { WaitMark } from "@/components/app/wait-mark"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import {
  Tooltip,
  TooltipContent,
  TooltipTrigger,
} from "@/components/ui/tooltip"
import {
  SIDEBAR_WIDTH_DEFAULT,
  SIDEBAR_WIDTH_VAR,
} from "@/lib/sidebar-width"
import { chromeTypeClass } from "@/lib/chrome-type"
import { desktopShell } from "@/lib/shell"
import type { Project, Thread, ThreadStatus } from "@/lib/types"
import { cn, formatDuration } from "@/lib/utils"
import { useT } from "@/lib/use-t"
import { useApp } from "@/store/app"
import { openConversationExport } from "@/store/conversation-export"
import { useScheduleInboxUI } from "@/store/schedule-inbox-ui"

export interface SideChatToggle {
  open: boolean
  buttonRef: RefObject<HTMLButtonElement | null>
  toggle: () => void
}

const actionClass = "size-(--titlebar-control) shrink-0 [&_svg]:size-(--titlebar-icon)"

/** The full-width window title bar. On desktop its blank areas drag the
 *  window and a double-click zooms like Finder. */
export function Header({
  thread,
  project,
  status,
  waiting,
  connected,
  panelOpen,
  sidebarOpen,
  trafficInset,
  onTogglePanel,
  onToggleSidebar,
  onOpenTerminal,
  terminalOpen,
  terminalEnabled,
  sideChat,
}: {
  thread?: Thread
  /** The active conversation's project, or the selected project of a draft.
   *  It trails the title: the conversation name is what the reader looks for. */
  project?: Project
  status: ThreadStatus
  /** True while an active thread wake is parked. Still not `running`. */
  waiting?: boolean
  connected: boolean
  panelOpen: boolean
  sidebarOpen: boolean
  /** Desktop macOS: the native traffic lights sit on this bar. */
  trafficInset?: boolean
  onTogglePanel: () => void
  onToggleSidebar: () => void
  onOpenTerminal: () => void
  terminalOpen: boolean
  terminalEnabled: boolean
  sideChat?: SideChatToggle
}) {
  const t = useT()
  const scheduled = useApp((s) => s.scheduleInboxOpen)
  const restoring = useApp((s) => s.meta?.startup === "restoring")
  const creatingSchedule = useScheduleInboxUI((s) => s.drawer?.mode === "create")
  const openCreate = useScheduleInboxUI((s) => s.openCreate)
  // The elapsed clock ticks here, not in App: a once-a-second setState in
  // the shell used to re-parse every markdown block in the conversation.
  const [now, setNow] = useState(() => Date.now())
  useEffect(() => {
    if (!status.running || scheduled) return
    const id = window.setInterval(() => setNow(Date.now()), 1000)
    return () => window.clearInterval(id)
  }, [status.running, scheduled])
  const elapsedMs =
    status.running && status.started_at
      ? Math.max(0, now - new Date(status.started_at).getTime())
      : 0
  const title = thread?.title.trim()
  const listLabel = sidebarOpen
    ? t("header.hideConversations")
    : t("header.showConversations")
  return (
    <header
      data-scheduled={scheduled || undefined}
      data-drag-region
      className={cn(
        "wb-titlebar flex shrink-0 items-center bg-background",
        trafficInset ? "h-(--macos-titlebar-height)" : "h-(--titlebar-height)",
      )}
    >
      <div
        data-testid="titlebar-leading" data-slot="titlebar-leading"
        data-expanded={sidebarOpen}
        className={cn(
          "flex h-full min-w-(--dest-rail-width) shrink-0 items-center pr-2 text-muted-foreground",
          trafficInset ? "pl-traffic" : "pl-3",
        )}
        style={{ width: sidebarOpen ? `var(${SIDEBAR_WIDTH_VAR}, ${SIDEBAR_WIDTH_DEFAULT}px)` : undefined }}
      >
        <Button
          variant="ghost"
          size="icon-sm"
          className={actionClass}
          data-sidebar-toggle=""
          aria-controls="workspace-sidebar"
          onClick={onToggleSidebar}
          aria-label={listLabel}
          aria-expanded={sidebarOpen}
          title={`${listLabel} (⌘B)`}
        >
          <PanelLeft />
        </Button>
      </div>
      <div className={cn("flex min-w-0 flex-1 items-center gap-2 px-3",
        scheduled && "self-stretch border-b border-border sm:px-6!")}>
        <div className="flex min-w-0 flex-1 items-center gap-1.5">
          {scheduled ? (
            <h1 id="schedule-page-title" className="min-w-0 truncate text-lg font-semibold sm:text-2xl">
              {t("schedule.inboxTitle")}
            </h1>
          ) : title ? <p
            className={cn(chromeTypeClass, "wb-chat-title min-w-0 truncate font-medium")}
            title={title}
            data-testid="thread-title"
          >
            {title}
          </p> : null}
          {!scheduled && project ? (
            <Tooltip>
              <TooltipTrigger asChild>
                <span className={cn(chromeTypeClass, "wb-scope wb-scope-project")} data-testid="thread-project">
                  <Folder aria-hidden="true" />
                  <span className="truncate">{project.name}</span>
                </span>
              </TooltipTrigger>
              <TooltipContent>
                {project.workdir ? t("header.projectFolder", { path: project.workdir }) : t("header.managedProjectFolder")}
              </TooltipContent>
            </Tooltip>
          ) : null}
        </div>

        {scheduled ? null : status.running ? (
          <Badge
            variant={status.awaiting_answer ? "ask" : "warning"}
            data-testid="status-badge"
          >
            {status.awaiting_answer ? (
              <AskMark />
            ) : (
              <span className="size-1.5 animate-breathe rounded-full bg-running" />
            )}
            {/* A running clock counts in seconds; "Working · 0ms" reads like a
                bug even when it is the truth. Missing started_at used to
                clamp to 1s forever — that is a lie, not a clock. */}
            {status.awaiting_answer
              ? t("header.yourTurn")
              : status.awaiting_continue
                ? t("header.waiting")
                : status.compressing
                  ? t("header.compressing")
                  : t("header.working")}
            {status.started_at
              ? ` · ${formatDuration(Math.max(elapsedMs, 1000))}`
              : null}
          </Badge>
        ) : waiting ? (
          <Badge variant="warning" data-testid="status-badge">
            <WaitMark />
            {t("header.waiting")}
          </Badge>
        ) : (
          <Badge variant="outline" data-testid="status-badge">
            {t("header.idle")}
          </Badge>
        )}

        {!connected && !scheduled ? (
          <Tooltip>
            <TooltipTrigger asChild>
              <Badge variant="danger">
                <WifiOff className="size-3" />
                {t("header.reconnecting")}
              </Badge>
            </TooltipTrigger>
            <TooltipContent>
              {desktopShell()
                ? t("header.lostStreamDesktop")
                : t("header.lostStreamWeb")}
            </TooltipContent>
          </Tooltip>
        ) : null}

        <div className="flex shrink-0 items-center gap-1" data-no-drag>
          {scheduled ? (
            <Button
              type="button"
              variant="outline"
              className="rounded-full border-primary/40 bg-primary/10 text-(--wb-ink)"
              data-testid="schedule-create"
              aria-haspopup="dialog"
              aria-expanded={creatingSchedule}
              disabled={restoring}
              onClick={openCreate}
            >
              <Plus aria-hidden="true" />
              {t("schedule.createOpen")}
            </Button>
          ) : (
            <>
              {thread?.id && (
                <Button type="button" variant="ghost" size="icon-sm"
                  className={cn(actionClass, "text-muted-foreground")}
                  aria-label={t("export.open")} title={t("export.open")}
                  onClick={() => openConversationExport(thread.id)}>
                  <Share2 />
                </Button>
              )}
              <Button
                variant="ghost"
                size="icon-sm"
                onClick={onOpenTerminal}
                disabled={!terminalEnabled}
                aria-label={t("header.terminal")}
                title={
                  terminalEnabled
                    ? `${t("header.terminal")} (⌘J)`
                    : t("header.terminalDisabled")
                }
                aria-pressed={terminalOpen}
                className={cn(
                  actionClass,
                  terminalOpen ? "text-foreground" : "text-muted-foreground",
                )}
              >
                <SquareTerminal />
              </Button>
              {sideChat ? (
                <Button
                  ref={sideChat.buttonRef}
                  type="button"
                  variant="ghost"
                  size="icon-sm"
                  onClick={sideChat.toggle}
                  aria-label={t(sideChat.open ? "sideChat.close" : "sideChat.open")}
                  title={t(sideChat.open ? "sideChat.close" : "sideChat.open")}
                  aria-expanded={sideChat.open}
                  aria-controls={sideChat.open ? "side-chat" : undefined}
                  className={cn(
                    actionClass,
                    sideChat.open ? "text-foreground" : "text-muted-foreground",
                  )}
                >
                  <MessageSquare />
                </Button>
              ) : null}
              <Button
                variant="ghost"
                size="icon-sm"
                onClick={onTogglePanel}
                aria-label={t("header.togglePanel")}
                aria-expanded={panelOpen}
                title={`${t("header.togglePanel")} (⌘\\)`}
                className={cn(actionClass, panelOpen ? "text-foreground" : "text-muted-foreground")}
              >
                <PanelRight />
              </Button>
            </>
          )}
        </div>
      </div>
    </header>
  )
}
