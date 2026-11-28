import { Laptop, RefreshCw } from "lucide-react"
import { useCallback, useEffect, useRef, useState } from "react"

import { Button } from "@/components/ui/button"
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle, DialogTrigger } from "@/components/ui/dialog"
import { Input } from "@/components/ui/input"
import { api } from "@/lib/api"
import { peerInboxDownloadPath, type DesktopPeer, type DesktopPeerRoster, type PeerHistoryEntry, type PeerTask, type PeerTaskStatus } from "@/lib/desktop-peers"
import { useT } from "@/lib/use-t"
import { cn } from "@/lib/utils"
import { useApp } from "@/store/app"
import { PeerActions } from "./desktop-peer-actions"
import { PeerFileList, PeerFiles } from "./desktop-peer-files"
import { usePeerPage } from "./desktop-peer-query"

type ArchiveFilter = "active" | "archived" | "all"

const taskStatuses = {
  idle: "peers.stateIdle",
  running: "peers.stateRunning",
  done: "peers.stateCompleted",
  error: "peers.stateFailed",
  cancelled: "peers.stateCancelled",
} as const

const stateMessages = {
  sign_in_required: "peers.signIn",
  unsupported: "peers.unsupported",
  unavailable: "peers.unavailable",
  offline: "peers.offline",
} as const

function stateMessage(state: string) {
  return stateMessages[state as keyof typeof stateMessages] ?? "peers.syncing"
}

export function DesktopPeersControl() {
  const t = useT()
  const [open, setOpen] = useState(false)
  return (
    <Dialog open={open} onOpenChange={setOpen}>
      <DialogTrigger asChild>
        <Button
          type="button"
          size="icon-sm"
          variant="ghost"
          aria-label={t("peers.title")}
          title={t("peers.title")}
          className="text-sidebar-foreground hover:bg-sidebar-accent hover:text-sidebar-foreground"
          style={{ width: "var(--sidebar-row-height)", height: "var(--sidebar-row-height)" }}
        >
          <Laptop />
        </Button>
      </DialogTrigger>
      {open && <DialogContent className="flex max-h-[88vh] w-[calc(100%_-_1rem)] max-w-4xl flex-col overflow-hidden p-4 sm:p-6">
        <DialogHeader>
          <DialogTitle>{t("peers.title")}</DialogTitle>
          <DialogDescription>{t("peers.description")}</DialogDescription>
        </DialogHeader>
        <DesktopPeersPanel />
      </DialogContent>}
    </Dialog>
  )
}

function DesktopPeersPanel() {
  const t = useT()
  const [roster, setRoster] = useState<DesktopPeerRoster>()
  const [pending, setPending] = useState(true)
  const [error, setError] = useState("")
  const [selection, setSelection] = useState<string>()
  const current = useRef<AbortController>(undefined)
  const read = useCallback((enabled?: boolean) => {
    current.current?.abort()
    const request = new AbortController()
    current.current = request
    setPending(true)
    setError("")
    const readRoster = enabled === undefined ? api.desktopPeers(request.signal) : api.setDesktopPeers(enabled, request.signal)
    void readRoster.then(
      (result) => {
        if (!request.signal.aborted) {
          setRoster(result)
          if (!result.enabled) setSelection(undefined)
          setPending(false)
        }
      },
      (err) => {
        if (!request.signal.aborted) {
          setError(String(err.message ?? err))
          setPending(false)
        }
      },
    )
  }, [])
  useEffect(() => {
    read()
    return () => current.current?.abort()
  }, [read])
  useEffect(() => {
    if (roster?.state !== "connecting" || pending || error) return
    const retry = window.setTimeout(() => read(), 2000)
    return () => window.clearTimeout(retry)
  }, [roster, pending, error, read])

  const devices = roster?.devices ?? []
  const device = devices.find(({ id }) => id === selection)
  return (
    <div className="thin-scrollbar min-h-0 space-y-3 overflow-y-auto">
      <div className="flex flex-wrap items-center gap-2">
        {roster && (roster.enabled || roster.state !== "unsupported") && <Button type="button" variant="outline" size="sm" disabled={pending}
          onClick={() => read(!roster.enabled)}>{t(roster.enabled ? "peers.disable" : "peers.enable")}</Button>}
        <Button type="button" variant="ghost" size="sm" disabled={pending} onClick={() => read()}>
          <RefreshCw aria-hidden="true" className="size-4" />{t("peers.refresh")}
        </Button>
      </div>
      {pending && <p role="status" className="text-sm text-muted-foreground">{t("peers.loading")}</p>}
      {error && <p role="alert" className="text-sm text-destructive">{error}</p>}
      {roster && !roster.enabled && (
        <p className="text-sm text-muted-foreground">{t(roster.state === "unsupported" ? "peers.unsupported" : "peers.disabled")}</p>
      )}
      {roster?.enabled && (
        <div className="grid gap-4 md:grid-cols-[minmax(10rem,1fr)_minmax(0,3fr)]">
          <nav className="space-y-1" aria-label={t("peers.devices")}>
            <Button type="button" variant="ghost" size="sm" className="w-full justify-start"
              aria-pressed={selection === "received"} onClick={() => setSelection("received")}>{t("peers.localInbox")}</Button>
            {devices.length === 0 && <p className="px-2 py-1 text-sm text-muted-foreground">{t("peers.noDevices")}</p>}
            {devices.map((item) => (
              <Button key={item.id} type="button" variant="ghost" size="sm" disabled={!item.online}
                className={cn("flex h-auto w-full min-w-0 flex-wrap justify-between py-2 text-left", selection === item.id && "bg-muted")}
                aria-pressed={selection === item.id} onClick={() => setSelection(item.id)}>
                <span className="min-w-0 break-all">{item.name}</span>
                <span className="text-xs text-muted-foreground">{t(item.online ? "peers.online" : "peers.offline")}</span>
              </Button>
            ))}
          </nav>
          {selection === "received" ? <LocalPeerInbox key={selection} /> :
            device?.online && roster.online ? <PeerWorkspace key={device.id + device.pub} device={device} /> :
              <p className="text-sm text-muted-foreground">
                {t(!roster.online ? stateMessage(roster.state) : device ? "peers.offline" : "peers.selectDevice")}
              </p>}
        </div>
      )}
    </div>
  )
}

function PeerWorkspace({ device }: { device: DesktopPeer }) {
  const t = useT()
  const [project, setProject] = useState("")
  const [archive, setArchive] = useState<ArchiveFilter>("all")
  const [status, setStatus] = useState<PeerTaskStatus | "">("")
  const [taskSearch, setTaskSearch] = useState("")
  const [searchDraft, setSearchDraft] = useState("")
  const [task, setTask] = useState<PeerTask>()
  const [showFiles, setShowFiles] = useState(false)
  const localThreadId = useApp((state) => state.activeId)
  const load = useCallback(async (cursor: string | undefined, signal: AbortSignal) => {
    const data = await api.desktopPeerCommand(device.id, "projects", { cursor }, signal)
    return { items: data.projects ?? [], next: data.next_cursor }
  }, [device.id])
  const projects = usePeerPage(load)
  return (
    <div className="min-w-0 space-y-4">
      <h3 className="break-all font-medium">{device.name}</h3>
      <div className="flex flex-wrap gap-2">
        <label className="grid min-w-0 flex-1 gap-1 text-sm">
          {t("peers.projects")}
          <select className="rounded-md border bg-background px-2 py-1.5" value={project}
            onChange={(event) => { setProject(event.target.value); setTask(undefined) }}>
            <option value="">{t("peers.allProjects")}</option>
            {projects.items.map((item) => <option value={item.id} key={item.id}>{item.name}</option>)}
          </select>
        </label>
        <label className="grid gap-1 text-sm">
          {t("peers.filter")}
          <select className="rounded-md border bg-background px-2 py-1.5" value={archive}
            onChange={(event) => { setArchive(event.target.value as ArchiveFilter); setTask(undefined) }}>
            <option value="all">{t("peers.all")}</option>
            <option value="active">{t("peers.active")}</option>
            <option value="archived">{t("peers.archived")}</option>
          </select>
        </label>
        <label className="grid gap-1 text-sm">
          {t("peers.executionStatus")}
          <select className="rounded-md border bg-background px-2 py-1.5" value={status}
            onChange={(event) => { setStatus(event.target.value as PeerTaskStatus | ""); setTask(undefined) }}>
            <option value="">{t("peers.all")}</option>
            {Object.entries(taskStatuses).map(([value, label]) => <option value={value} key={value}>{t(label)}</option>)}
          </select>
        </label>
      </div>
      {projects.next && <Button type="button" variant="outline" size="sm" disabled={projects.pending}
        onClick={() => projects.read(projects.next)}>{t("peers.moreProjects")}</Button>}
      {projects.error && <p role="alert" className="text-sm text-destructive">{projects.error}</p>}
      <form className="flex items-end gap-2" onSubmit={(event) => {
        event.preventDefault()
        setTask(undefined)
        setTaskSearch(searchDraft.trim())
      }}>
        <label className="grid min-w-0 flex-1 gap-1 text-sm">
          {t("peers.searchTasks")}
          <Input type="search" value={searchDraft} onChange={(event) => setSearchDraft(event.target.value)} />
        </label>
        <Button type="submit" size="sm" variant="outline">{t("peers.search")}</Button>
      </form>
      <PeerTaskList key={JSON.stringify([project, archive, status, taskSearch])} device={device.id} project={project}
        archive={archive} status={status} query={taskSearch} selected={task?.id} onSelect={setTask} />
      {task && <PeerTaskHistory key={JSON.stringify(["history", task.id])} device={device.id} task={task} />}
      <PeerActions key={JSON.stringify(["actions", project, task?.id ?? ""])} device={device} projectId={project}
        projectName={projects.items.find((item) => item.id === project)?.name}
        threadId={task?.id} sourceThreadId={localThreadId ?? undefined} />
      <Button type="button" variant="outline" size="sm" aria-expanded={showFiles} onClick={() => setShowFiles(!showFiles)}>
        {t("peers.files")}
      </Button>
      {showFiles && (
        <div className="space-y-3">
          {task && <PeerFiles key={task.id} scope={{ scope: "task", thread_id: task.id }} device={device.id} title={t("peers.taskFiles")} />}
          {project && <PeerFiles key={project} scope={{ scope: "project", project_id: project }} device={device.id} title={t("peers.projectFiles")} />}
          <PeerFiles key="remote-inbox" scope={{ scope: "inbox" }} device={device.id} title={t("peers.remoteInbox", { device: device.name })} />
        </div>
      )}
    </div>
  )
}

function PeerTaskList({ device, project, archive, status, query, selected, onSelect }: {
  device: string
  project: string
  archive: ArchiveFilter
  status: PeerTaskStatus | ""
  query: string
  selected?: string
  onSelect: (task: PeerTask) => void
}) {
  const t = useT()
  const load = useCallback(async (cursor: string | undefined, signal: AbortSignal) => {
    const data = await api.desktopPeerCommand(device, "tasks", {
      project_id: project || undefined, archive, cursor, status: status || undefined, query: query || undefined,
    }, signal)
    return { items: data.tasks ?? [], next: data.next_cursor }
  }, [archive, device, project, query, status])
  const page = usePeerPage(load)
  return (
    <section className="space-y-2" aria-label={t("peers.tasks")}>
      <h3 className="text-sm font-medium">{t("peers.tasks")}</h3>
      <ul className="divide-y rounded-md border empty:hidden">
        {page.items.map((task) => (
          <li key={task.id}>
            <button type="button" aria-pressed={selected === task.id} onClick={() => onSelect(task)}
              className={cn("flex w-full items-center gap-2 px-3 py-2 text-left text-sm hover:bg-muted", selected === task.id && "bg-muted")}>
              <span className="min-w-0 flex-1 break-all">{task.title || task.id}</span>
              {task.status && taskStatuses[task.status] && <span className="text-xs text-muted-foreground">{t(taskStatuses[task.status])}</span>}
              {task.archived && <span className="text-xs text-muted-foreground">{t("peers.archived")}</span>}
            </button>
          </li>
        ))}
      </ul>
      {page.pending && <p role="status" className="text-sm text-muted-foreground">{t("peers.loading")}</p>}
      {page.error && <p role="alert" className="text-sm text-destructive">{page.error}</p>}
      {!page.pending && !page.error && page.items.length === 0 && <p className="text-sm text-muted-foreground">{t("peers.noTasks")}</p>}
      {page.next && !page.pending && <Button type="button" variant="outline" size="sm" onClick={() => page.read(page.next)}>{t("peers.more")}</Button>}
      {page.error && !page.next && <Button type="button" variant="outline" size="sm" onClick={() => page.read()}>{t("peers.refresh")}</Button>}
    </section>
  )
}

function PeerTaskHistory({ device, task }: { device: string; task: PeerTask }) {
  const t = useT()
  const load = useCallback(async (before: number | undefined, signal: AbortSignal) => {
    const data = await api.desktopPeerCommand(device, "history", { thread_id: task.id, before }, signal)
    return { items: (data.events ?? []).sort((a, b) => a.seq - b.seq), next: data.next_before }
  }, [device, task.id])
  const page = usePeerPage(load, true)
  return (
    <section className="space-y-2" aria-label={t("peers.history")}>
      <h3 className="text-sm font-medium">{t("peers.history")}</h3>
      {page.next && !page.pending && <Button type="button" variant="outline" size="sm" onClick={() => page.read(page.next)}>{t("peers.older")}</Button>}
      {page.pending && <p role="status" className="text-sm text-muted-foreground">{t("peers.loading")}</p>}
      {page.error && <p role="alert" className="text-sm text-destructive">{page.error}</p>}
      {page.error && !page.next && <Button type="button" variant="outline" size="sm" onClick={() => page.read()}>{t("peers.refresh")}</Button>}
      {!page.pending && !page.error && page.items.length === 0 && <p className="text-sm text-muted-foreground">{t("peers.noHistory")}</p>}
      <ol className="divide-y rounded-md border empty:hidden">
        {page.items.map((event) => <PeerHistoryRow key={event.event_id ?? event.seq} event={event} device={device} thread={task.id} />)}
      </ol>
    </section>
  )
}

function PeerHistoryRow({ event, device, thread }: { event: PeerHistoryEntry; device: string; thread: string }) {
  const t = useT()
  const [text, setText] = useState(event.text)
  const [offset, setOffset] = useState(event.next_offset)
  const [pending, setPending] = useState(false)
  const [error, setError] = useState("")
  const current = useRef<AbortController>(undefined)
  useEffect(() => () => current.current?.abort(), [])

  async function readMore() {
    if (!offset || !event.event_id || current.current) return
    const request = new AbortController()
    current.current = request
    setPending(true)
    setError("")
    try {
      const page = await api.desktopPeerCommand(device, "history", {
        thread_id: thread, seq: event.seq, event_id: event.event_id, offset,
      }, request.signal)
      if (request.signal.aborted) return
      const part = page.events?.[0]
      if (part?.seq !== event.seq || part.event_id !== event.event_id || part.content_bytes !== event.content_bytes) {
        throw new Error(t("peers.unavailable"))
      }
      const end = offset + new TextEncoder().encode(part.text).length
      if (end <= offset || end > (event.content_bytes ?? 0) || (part.next_offset ?? event.content_bytes) !== end) {
        throw new Error(t("peers.unavailable"))
      }
      setText((previous) => previous + part.text)
      setOffset(part.next_offset)
    } catch (err) {
      if (!request.signal.aborted) setError(err instanceof Error ? err.message : String(err))
    } finally {
      if (!request.signal.aborted) {
        current.current = undefined
        setPending(false)
      }
    }
  }

  return (
    <li className="space-y-1 px-3 py-2">
      <p className="text-xs text-muted-foreground">{t(event.kind === "user_message" || event.kind === "steer" ? "peers.historyHuman" : "peers.historyAssistant")}
        {event.created_at && <> · {new Date(event.created_at).toLocaleString()}</>}
      </p>
      <p className="whitespace-pre-wrap break-words text-sm">{text}</p>
      {offset && <Button type="button" variant="ghost" size="sm" disabled={pending} onClick={() => void readMore()}>
        {t(pending ? "peers.loading" : "peers.historyReadMore")}
      </Button>}
      {error && <p role="alert" className="text-sm text-destructive">{error}</p>}
    </li>
  )
}

function LocalPeerInbox() {
  const t = useT()
  const load = useCallback(async (cursor: string | undefined, signal: AbortSignal) => {
    const data = await api.desktopPeerInbox(cursor, signal)
    return { items: [data], next: data.next_cursor }
  }, [])
  const page = usePeerPage(load)
  const files = page.items.flatMap((item) => item.files ?? [])
  const messages = page.items[0]?.messages ?? []
  return (
    <div className="space-y-3">
      <Button type="button" variant="outline" size="sm" disabled={page.pending} onClick={() => page.read()}>{t("peers.refresh")}</Button>
      {page.pending && <p role="status" className="text-sm text-muted-foreground">{t("peers.loading")}</p>}
      {page.error && <p role="alert" className="text-sm text-destructive">{page.error}</p>}
      <h3 className="text-sm font-medium">{t("peers.receivedFiles")}</h3>
      <PeerFileList files={files} link={peerInboxDownloadPath} />
      {page.next && !page.pending && <Button type="button" variant="outline" size="sm" onClick={() => page.read(page.next)}>{t("peers.more")}</Button>}
      {!page.pending && !page.error && files.length === 0 && <p className="text-sm text-muted-foreground">{t("peers.noFiles")}</p>}
      <h3 className="text-sm font-medium">{t("peers.receivedMessages")}</h3>
      {!page.pending && !page.error && messages.length === 0 && <p className="text-sm text-muted-foreground">{t("peers.noMessages")}</p>}
      <ul className="divide-y rounded-md border empty:hidden">
        {messages.map((message) => <li key={message.source_device + message.id} className="space-y-1 px-3 py-2">
          <p className="break-all text-xs text-muted-foreground">{message.source_device}
            {message.created_at && <> · {new Date(message.created_at).toLocaleString()}</>}
          </p>
          <p className="whitespace-pre-wrap break-words text-sm">{message.text}</p>
        </li>)}
      </ul>
    </div>
  )
}
