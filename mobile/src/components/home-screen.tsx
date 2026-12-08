import { ChevronRight, Loader2, SquarePen } from "lucide-react"
import { Children, useEffect, useLayoutEffect, useState, type ReactNode } from "react"

import { ProjectManager } from "@/components/project-manager"
import { HomeBar } from "@/components/home-bar"
import { HostChrome } from "@/components/host-chrome"
import { InboxRow, type RowState } from "@/components/inbox-row"
import { InboxSkeleton } from "@/components/inbox-skeleton"
import { PullToRefresh } from "@/components/pull-to-refresh"
import { Button } from "@/components/ui/button"
import { cn } from "@/lib/cn"
import { t } from "@/lib/i18n"
import type { MessageKey } from "@/lib/messages-en"
import { groupInbox, type InboxGroup } from "@/lib/inbox-groups"
import { GROUP_RECENT, INBOX_PREVIEW, type InboxGroupState } from "@/lib/inbox-window"
import { inboxPreview } from "@/lib/inbox-preview"
import { searchRunning, searchThreads } from "@/lib/inbox-search"
import { collectLive } from "@/lib/resume"
import { useInboxHistorySearch } from "@/lib/use-inbox-history-search"
import { GROUP_ATTENTION, type ProjectView, type RunningView, type ThreadView } from "@/lib/rpc"
import type { RemoteLink } from "@/lib/link"
import type { SavedLink } from "@/lib/store"

// HomeScreen unmounts when a conversation opens. A fold that resets on
// Back would look like the tap did nothing.
const FOLD_KEY = "zwai.phone.project-folded"

const searchNotices: Partial<Record<ReturnType<typeof useInboxHistorySearch>["status"], MessageKey>> = {
  pending: "home.searchHistoryLoading",
  offline: "home.searchHistoryOffline",
  unsupported: "home.searchHistoryUnsupported",
  failed: "home.searchHistoryFailed",
}

function readFolded(): Set<string> {
  try {
    const raw = localStorage.getItem(FOLD_KEY)
    if (!raw) return new Set()
    const parsed: unknown = JSON.parse(raw)
    if (!Array.isArray(parsed)) return new Set()
    return new Set(parsed.filter((id): id is string => typeof id === "string"))
  } catch {
    return new Set()
  }
}

function writeFolded(ids: Set<string>) {
  try {
    localStorage.setItem(FOLD_KEY, JSON.stringify([...ids]))
  } catch {
    // A preference is not worth failing the inbox.
  }
}

function useSearchViewport(focused: boolean) {
  const [frame, setFrame] = useState({ inset: 0, top: 0 })
  useLayoutEffect(() => {
    const viewport = window.visualViewport
    if (!focused || !viewport) return
    // WebKit can both shrink and pan the visible viewport on focus. Keep the
    // inbox in that viewport without changing the user's zoom.
    const measure = () => {
      const inset = viewport.scale === 1 ? Math.max(0, document.documentElement.clientHeight - viewport.height) : 0
      const top = viewport.scale === 1 ? Math.max(0, viewport.pageTop) : 0
      setFrame((previous) => previous.inset === inset && previous.top === top ? previous : { inset, top })
    }
    measure()
    viewport.addEventListener("resize", measure)
    viewport.addEventListener("scroll", measure)
    window.addEventListener("resize", measure)
    window.addEventListener("scroll", measure)
    return () => {
      viewport.removeEventListener("resize", measure)
      viewport.removeEventListener("scroll", measure)
      window.removeEventListener("resize", measure)
      window.removeEventListener("scroll", measure)
    }
  }, [focused])
  return focused && (frame.inset || frame.top)
    ? { position: "relative" as const, height: `calc(100% - ${frame.inset}px)`, top: frame.top }
    : undefined
}

export function HomeScreen({
  hosts,
  activeFingerprint,
  projects,
  threads,
  running,
  attention = [],
  more,
  loadingMore = false,
  groups = [],
  loadingGroup = "",
  onOpen,
  onMore,
  onNewChat,
  onSelectHost,
  onAddHost,
  onUnlink,
  onRetry,
  onRefresh,
  showChat = false,
  onSelectChat,
  onModels,
  onOpenAccount,
  onCheckHostUpdate,
  pcLink,
  dataGeneration,
  inboxRevision,
  path,
  connected = true,
  reconnecting = false,
  connecting = false,
  error,
  onToggleLocale,
}: {
  hosts: SavedLink[]
  activeFingerprint: string
  projects: ProjectView[]
  threads: ThreadView[]
  running: RunningView[]
  attention?: ThreadView[]
  more: boolean
  loadingMore?: boolean
  groups?: InboxGroupState[]
  loadingGroup?: string
  onOpen: (id: string, searchTitle?: string) => void
  onMore: (group?: string) => void
  onNewChat: (projectId: string) => void
  onSelectHost: (fingerprint: string) => void
  onAddHost: () => void
  onUnlink: () => void
  onRetry?: () => void
  onRefresh?: () => Promise<void> | void
  showChat?: boolean
  onSelectChat?: () => void
  onModels?: () => void
  onOpenAccount?: () => void
  onCheckHostUpdate?: () => void
  pcLink?: RemoteLink | null
  dataGeneration?: number
  inboxRevision?: string
  path: string
  connected?: boolean
  reconnecting?: boolean
  connecting?: boolean
  error?: string
  onToggleLocale?: () => void
}) {
  const [managing, setManaging] = useState(false)
  useEffect(() => setManaging(false), [pcLink, activeFingerprint])
  const [queryText, setQuery] = useState("")
  const query = queryText.trim()
  const history = useInboxHistorySearch(query, {
    link: pcLink, fingerprint: activeFingerprint, dataGeneration, inboxRevision,
    connected: connected && !connecting && !reconnecting,
  })
  const searchNotice = searchNotices[history.status]
  const historyHits = history.status === "done" ? history.hits : []
  const historyIds = new Set(historyHits.map((hit) => hit.thread_id))
  const [searchFocused, setSearchFocused] = useState(false)
  const searchViewport = useSearchViewport(searchFocused)
  const [folded, setFolded] = useState(readFolded)
  const [runningShown, setRunningShown] = useState(INBOX_PREVIEW)
  const sectioned = groups.some((g) => g.id !== GROUP_ATTENTION)
  const roster = collectLive(running, threads)
  const liveById = new Map(roster.map((r) => [r.thread_id, r]))
  const live = searchRunning(roster, query).filter((row) => !historyIds.has(row.thread_id))
  // Current activity owns this ID's display without acknowledging its old result.
  const idleUnread = attention.filter((th) => th.unread && !th.running && !th.waiting && !liveById.has(th.id))
  const unread = searchThreads(idleUnread, query).filter((th) => !historyIds.has(th.id))
  const listedById = new Map([...threads, ...idleUnread].map((th) => [th.id, th]))
  const matched = searchThreads(threads, query).filter((th) => !historyIds.has(th.id))
  const grouped = groupInbox(projects, matched, live).filter(
    // A project with nothing left to show is still a place to start one,
    // unless a search just proved it has no match.
    (g) => g.threads.length > 0 || (!query && g.id !== ""),
  )
  const folders = grouped.filter((g) => g.id)
  const recent = grouped.find((g) => !g.id)
  const folderSection = (g: InboxGroup) => (
    <InboxSection
      key={g.id || "recent"}
      title={g.name}
      onNew={g.id ? () => onNewChat(g.id) : undefined}
      collapsible={Boolean(g.id)}
      // A query paints the folder open so a match is not stuck
      // behind a fold. The saved fold returns when the query goes.
      open={Boolean(query) || !folded.has(g.id)}
      onToggle={() => toggleProject(g.id)}
      more={Boolean(sectionMore(groups, g.id)?.more) && !query}
      moreBusy={loadingGroup === sectionKey(g.id)}
      moreLabel={loadingGroup === sectionKey(g.id) ? t("home.loadingMore") : t("home.more")}
      onMore={() => onMore(sectionKey(g.id))}
    >
      {g.threads.map((th) => {
        const row = projectRow(th, liveById.get(th.id))
        return (
          <InboxRow
            key={th.id}
            id={th.id}
            title={th.title || th.id}
            detail={row.detail}
            scheduleSource={th.schedule_source}
            state={row.state}
            at={row.at}
            onOpen={onOpen}
            preserveSearchFocus={searchFocused}
          />
        )
      })}
    </InboxSection>
  )
  const toggleProject = (id: string) => {
    setFolded((prev) => {
      const next = new Set(prev)
      if (next.has(id)) next.delete(id)
      else next.add(id)
      writeFolded(next)
      return next
    })
  }
  // The skeleton means "nothing has arrived yet", so it reads the roster
  // rather than the filtered rows: a query that matches nothing is an
  // answer, not a reason to paint a dead link as still loading.
  const waiting = connecting || (!connected && running.length === 0 && threads.length === 0 && attention.length === 0)
  const attentionMore = Boolean(sectionMore(groups, GROUP_ATTENTION)?.more) && !query
  const empty = historyHits.length === 0 && live.length === 0 && unread.length === 0 && !attentionMore && grouped.length === 0
  return (
    <main className="mx-auto flex h-full max-w-lg flex-col overflow-hidden" style={searchViewport}>
      <HostChrome
        onOpenAccount={onOpenAccount}
        hosts={hosts}
        activeFingerprint={activeFingerprint}
        path={path}
        connected={connected}
        reconnecting={reconnecting}
        onSelect={onSelectHost}
        onAdd={onAddHost}
        onUnlink={onUnlink}
        onToggleLocale={onToggleLocale}
        showChat={showChat}
        onSelectChat={onSelectChat}
        onModels={onModels}
        onCheckHostUpdate={onCheckHostUpdate}
        onProjects={pcLink?.alive() ? () => setManaging(true) : undefined}
        pcLink={pcLink}
      />

      {managing && pcLink ? <ProjectManager link={pcLink} projects={projects} onClose={() => setManaging(false)} onSaved={() => { void Promise.resolve(onRefresh?.()).catch(() => undefined) }} /> : null}
      {waiting ? (
        <InboxSkeleton pending={connecting || reconnecting} error={error} onRetry={onRetry} />
      ) : (
        <PullToRefresh onRefresh={onRefresh} className="flex-1 px-3 py-2">
          <div className="flex flex-col gap-3" data-testid="inbox-list">
            {error ? (
              <p className="px-1 text-sm text-destructive" role="alert">
                {error}
              </p>
            ) : null}
            {searchNotice ? (
              <p role="status" className="px-1 text-sm text-muted-foreground">{t(searchNotice)}</p>
            ) : null}
            {historyHits.length > 0 ? (
              <InboxSection title={t("home.searchHistoryTitle")}>
                {historyHits.map((hit) => {
                  const th = listedById.get(hit.thread_id)
                  const activity = liveById.get(hit.thread_id)
                  const row = th && projectRow(th, activity)
                  return (
                    <InboxRow key={hit.thread_id} id={hit.thread_id} title={hit.title || hit.thread_id}
                      detail={hit.snippet || row?.detail} scheduleSource={th?.schedule_source ?? activity?.schedule_source}
                      state={row?.state ?? (activity ? liveState(activity) : "idle")}
                      at={row?.at}
                      preserveSearchFocus={searchFocused}
                      onOpen={(id) => onOpen(id, hit.title)} />
                  )
                })}
              </InboxSection>
            ) : null}
            {unread.length > 0 || attentionMore ? (
              <div data-testid="completion-attention">
                <InboxSection title={t("home.completedUnread")}
                  more={attentionMore}
                  moreBusy={loadingGroup === GROUP_ATTENTION}
                  moreLabel={loadingGroup === GROUP_ATTENTION ? t("home.loadingMore") : t("home.more")}
                  onMore={() => onMore(GROUP_ATTENTION)}>
                  {unread.map((th) => (
                    <InboxRow key={th.id} id={th.id} title={th.title || th.id}
                      scheduleSource={th.schedule_source}
                      detail={inboxPreview(th.summary) || undefined} state="unread"
                      preserveSearchFocus={searchFocused}
                      at={th.last_active_at} onOpen={onOpen} />
                  ))}
                </InboxSection>
              </div>
            ) : null}
            {live.length > 0 ? (
              <InboxSection
                title={t("home.inProgress")}
                more={sectioned && live.length > runningShown}
                moreLabel={t("home.more")}
                onMore={() => setRunningShown((n) => n + INBOX_PREVIEW)}
              >
                {(sectioned ? live.slice(0, runningShown) : live).map((r) => (
                  <InboxRow
                    key={r.thread_id}
                    id={r.thread_id}
                    title={r.title || r.thread_id}
                    // A parked wait has no live turn to preview; the host
                    // sends the thread's own summary as the line instead.
                    scheduleSource={r.schedule_source}
                    detail={inboxPreview(r.action) || undefined}
                    state={liveState(r)}
                    // Running is happening now. Only a wait has an age, and
                    // one armed last week must not read like today's work.
                    at={r.waiting && !r.ask_user ? r.last_active_at : undefined}
                    onOpen={onOpen}
                    preserveSearchFocus={searchFocused}
                  />
                ))}
              </InboxSection>
            ) : null}

            {folders.length > 0 ? (
              // Folded projects are a list of names, not a stack of sections.
              // The same gap used around cards left a blank slab between them.
              <div className="flex flex-col gap-0.5" data-testid="project-stack">
                {folders.map((g) => folderSection(g))}
              </div>
            ) : null}
            {recent ? folderSection(recent) : null}
            {empty && !error && !searchNotice ? query ? <NoMatch /> : <EmptyInbox /> : null}
            {more && !sectioned && !query ? (
              <Button
                variant="outline"
                onClick={() => onMore()}
                disabled={loadingMore}
                aria-busy={loadingMore || undefined}
              >
                {loadingMore ? (
                  <Loader2 className="size-4 motion-safe:animate-spin motion-reduce:animate-none" aria-hidden />
                ) : null}
                {loadingMore ? t("home.loadingMore") : t("home.more")}
              </Button>
            ) : null}
          </div>
        </PullToRefresh>
      )}
      <HomeBar query={queryText} onQuery={setQuery} onSearchFocus={setSearchFocused} onNewChat={() => onNewChat("")} />
    </main>
  )
}

function liveState(r: RunningView): RowState {
  if (r.ask_user) return "ask"
  if (r.waiting) return "waiting"
  return "running"
}

function projectRow(th: ThreadView, live?: RunningView): {
  state: RowState
  at?: string
  detail?: string
} {
  if (!live) {
    return { state: th.unread ? "unread" : "idle", at: th.last_active_at, detail: inboxPreview(th.summary) || undefined }
  }
  return {
    state: liveState(live),
    at: live.waiting && !live.ask_user ? live.last_active_at || th.last_active_at : undefined,
    detail: inboxPreview(live.action) || inboxPreview(th.summary) || undefined,
  }
}

function EmptyInbox() {
  return (
    <div className="flex flex-col items-center gap-1 px-6 py-16 text-center">
      <p className="text-sm font-medium">{t("home.emptyTitle")}</p>
      <p className="text-[13px] text-muted-foreground">{t("home.emptyHint")}</p>
    </div>
  )
}

function NoMatch() {
  return (
    <p className="px-6 py-16 text-center text-[13px] text-muted-foreground">
      {t("home.searchEmpty")}
    </p>
  )
}

function sectionKey(id: string): string {
  return id || GROUP_RECENT
}

function sectionMore(groups: InboxGroupState[], id: string): InboxGroupState | undefined {
  return groups.find((g) => g.id === sectionKey(id))
}

function InboxSection({
  title,
  onNew,
  collapsible = false,
  open = true,
  onToggle,
  more = false,
  moreBusy = false,
  moreLabel = "",
  onMore,
  children,
}: {
  title: string
  onNew?: () => void
  collapsible?: boolean
  open?: boolean
  onToggle?: () => void
  more?: boolean
  moreBusy?: boolean
  moreLabel?: string
  onMore?: () => void
  children: ReactNode
}) {
  const label = "truncate text-[11px] font-semibold uppercase tracking-wide text-muted-foreground"
  return (
    <section className="flex flex-col gap-1">
      <div className={cn("flex items-center gap-0.5 px-1", onNew ? "h-8" : "h-6")}>
        {collapsible ? (
          <h2 className="min-w-0 flex-1">
            <button
              type="button"
              aria-expanded={open}
              className="flex w-full min-w-0 items-center gap-1 text-left"
              onClick={onToggle}
            >
              <ChevronRight
                className={cn(
                  "size-3.5 shrink-0 text-muted-foreground transition-transform",
                  open && "rotate-90",
                )}
                aria-hidden
              />
              <span className={cn("min-w-0 flex-1", label)}>{title}</span>
            </button>
          </h2>
        ) : (
          <h2 className={cn("min-w-0 flex-1", label)}>{title}</h2>
        )}
        {onNew ? (
          <Button
            type="button"
            variant="ghost"
            aria-label={t("home.newChatIn", { name: title })}
            className="size-8 shrink-0 rounded-full px-0 text-muted-foreground"
            onClick={onNew}
          >
            <SquarePen className="size-4" aria-hidden />
          </Button>
        ) : null}
      </div>
      {open && (Children.count(children) > 0 || more) ? (
        <ul className="divide-y divide-border overflow-hidden rounded-2xl border border-border bg-card">
          {children}
          {more ? (
            <li>
              <Button
                variant="ghost"
                className="h-9 w-full rounded-none text-muted-foreground"
                onClick={onMore}
                disabled={moreBusy}
                aria-busy={moreBusy || undefined}
              >
                {moreLabel}
              </Button>
            </li>
          ) : null}
        </ul>
      ) : null}
    </section>
  )
}
