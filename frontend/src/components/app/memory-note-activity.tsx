import { ChevronRight } from "lucide-react"
import { useId, useRef, useState } from "react"

import type { MessageKey } from "@/lib/i18n"
import type { NoteRecord } from "@/lib/types"
import { useT } from "@/lib/use-t"
import { useProjects } from "@/store/projects"

import { memoryDate, MemoryOrder } from "./memory-order"

const sortOptions = [
  ["updated", "memory.sortUpdated"],
  ["created", "memory.sortCreated"],
  ["activated", "memory.sortActivated"],
  ["activations", "memory.sortActivations"],
  ["viewed", "memory.sortViewed"],
  ["views", "memory.sortViews"],
] as const

type NoteOrder = typeof sortOptions[number][0]
const sortValue: Record<NoteOrder, (note: NoteRecord) => number> = {
  updated: (note) => memoryDate(note.updated_at)?.getTime() ?? -Infinity,
  created: (note) => memoryDate(note.created_at)?.getTime() ?? -Infinity,
  activated: (note) => memoryDate(note.last_activated_at)?.getTime() ?? -Infinity,
  activations: (note) => note.activations ?? 0,
  viewed: (note) => memoryDate(note.last_viewed_at)?.getTime() ?? -Infinity,
  views: (note) => note.views ?? 0,
}

export function MemoryNoteActivity({ projectId, notes }: {
  projectId: string
  notes: NoteRecord[]
}) {
  const t = useT()
  const [order, setOrder] = useState<NoteOrder>("updated")
  const viewMemoryNote = useProjects((s) => s.viewMemoryNote)
  const value = sortValue[order]
  // Stable sort keeps the saved document order for equal or unknown metrics.
  const rows = [...notes].sort((a, b) => value(b) - value(a) || 0)

  return (
    <section aria-label={t("memory.noteActivity")} className="grid min-w-0 gap-2">
      <div className="flex flex-wrap items-center gap-2">
        <MemoryOrder label="memory.sortNotes" value={order} options={sortOptions} onChange={setOrder} />
        <p className="text-xs text-muted-foreground">{t("memory.noteActivityHint")}</p>
      </div>
      <ul className="thin-scrollbar grid max-h-44 min-w-0 gap-2 overflow-auto">
        {rows.map((note) => <NoteActivityRow key={note.id} note={note} onView={(id) => viewMemoryNote(projectId, id)} />)}
      </ul>
    </section>
  )
}

function NoteActivityRow({ note, onView }: {
  note: NoteRecord
  onView: (noteId: string) => Promise<void>
}) {
  const t = useT()
  const detailId = useId()
  const [expanded, setExpanded] = useState(false)
  const [error, setError] = useState(false)
  const viewAttempt = useRef(0)
  const toggle = () => {
    setExpanded(!expanded)
    if (expanded) return
    setError(false)
    const attempt = ++viewAttempt.current
    void onView(note.id).catch(() => {
      if (viewAttempt.current === attempt) setError(true)
    })
  }

  return (
    <li data-testid="memory-note-card" className="min-w-0 rounded-md border border-border bg-card">
      <button
        type="button"
        aria-controls={detailId}
        aria-expanded={expanded}
        onClick={toggle}
        className="flex w-full min-w-0 items-start gap-2 rounded-md px-2 py-1.5 text-left text-xs focus-visible:ring-2 focus-visible:ring-ring"
      >
        <ChevronRight aria-hidden="true" className={`mt-0.5 size-3.5 shrink-0 transition-transform ${expanded ? "rotate-90" : ""}`} />
        <span className={`min-w-0 whitespace-pre-wrap break-words ${expanded ? "" : "line-clamp-2"}`}>{note.text}</span>
      </button>
      <div className="flex flex-wrap gap-x-2 gap-y-1 px-2 pb-1.5 text-xs text-muted-foreground">
        <span>{t(note.activations === 1 ? "memory.noteActivation" : "memory.noteActivations", { n: note.activations ?? 0 })}</span>
        <span>{t(note.views === 1 ? "skill.view" : "skill.views", { n: note.views ?? 0 })}</span>
      </div>
      <div id={detailId} hidden={!expanded} className="border-t border-border px-2 py-1.5 text-xs">
        <dl className="grid grid-cols-[auto_1fr] gap-x-2 gap-y-1">
          <NoteMetric label="memory.noteCreated" time={note.created_at} />
          <NoteMetric label="memory.noteUpdated" time={note.updated_at} />
          <NoteMetric label="memory.noteLastActivated" time={note.last_activated_at} empty="memory.noteNever" />
          <NoteMetric label="memory.noteLastViewed" time={note.last_viewed_at} empty="memory.noteNever" />
        </dl>
        {note.generated ? <p className="mt-1 text-muted-foreground">{t("memory.generatedNote")}</p> : null}
        {error ? <p role="alert" className="mt-1 text-destructive">{t("memory.noteViewError")}</p> : null}
      </div>
    </li>
  )
}

function NoteMetric({ label, time, empty = "memory.noteUnknown" }: {
  label: MessageKey
  time?: string
  empty?: MessageKey
}) {
  const t = useT()
  const date = memoryDate(time)
  return (
    <>
      <dt className="text-muted-foreground">{t(label)}</dt>
      <dd className="min-w-0 break-words">
        {date ? <time dateTime={time}>{date.toLocaleString(t.locale === "zh" ? "zh-CN" : "en-US")}</time> : t(empty)}
      </dd>
    </>
  )
}
