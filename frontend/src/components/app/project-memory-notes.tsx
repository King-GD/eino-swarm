import { ChevronRight, Pencil } from "lucide-react"
import { useCallback, useId, useRef, useState, type ReactNode } from "react"

import { MemoryNoteActivity } from "@/components/app/memory-note-activity"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Textarea } from "@/components/ui/textarea"
import type { MemoryEntries } from "@/lib/types"
import { useT } from "@/lib/use-t"

interface ProjectMemoryNotesProps {
  projectId: string
  snapshot?: MemoryEntries
  loading: boolean
  onSave: (text: string, rev?: string) => Promise<void>
  actions?: ReactNode
}

interface NoteDraft {
  text: string
  baseText: string
  baseRevision?: string
}

export function ProjectMemoryNotes({ projectId, snapshot, loading, onSave, actions }: ProjectMemoryNotesProps) {
  const t = useT()
  const heading = useId()
  const [draft, setDraft] = useState<NoteDraft>()
  const [activityOpen, setActivityOpen] = useState(false)
  const [saving, setSaving] = useState(false)
  const [error, setError] = useState<string>()
  const [saveConflict, setSaveConflict] = useState(false)
  const returnFocus = useRef(false)
  const editButtonRef = useCallback((button: HTMLButtonElement | null) => {
    if (button && returnFocus.current) {
      returnFocus.current = false
      button.focus()
    }
  }, [])
  const text = snapshot?.text ?? ""
  const revision = snapshot?.rev
  const chars = snapshot?.chars ?? 0
  const limit = snapshot?.limit ?? 0
  const records = snapshot?.records ?? []
  const entries = snapshot?.entries?.length ? snapshot.entries : text.split("\n\n").filter(Boolean)
  const edited = draft && draft.text !== draft.baseText ? draft : undefined
  const dirty = edited !== undefined && edited.text !== text
  const conflict = saveConflict || Boolean(dirty && edited && (edited.baseText !== text || edited.baseRevision !== revision))

  const resetEditor = (open: boolean) => {
    returnFocus.current = !open
    setDraft(open ? { text, baseText: text, baseRevision: revision } : undefined)
    setError(undefined)
    setSaveConflict(false)
  }

  const save = async () => {
    if (!edited || !dirty || saving) return
    setSaving(true)
    setError(undefined)
    try {
      // Saving after a displayed conflict is an explicit choice to replace
      // that saved version. A later unseen revision must still refuse it.
      await onSave(edited.text, conflict ? revision : edited.baseRevision)
      resetEditor(false)
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e))
      if (e && typeof e === "object" && "code" in e && e.code === "conflict") setSaveConflict(true)
    } finally {
      setSaving(false)
    }
  }

  return (
    <section aria-labelledby={heading} className="grid shrink-0 gap-2">
      <div className="flex flex-wrap items-center gap-2">
        <h3 id={heading} className="text-(length:--chrome-font-size) font-semibold text-muted-foreground">
          {t("memory.notes")}
        </h3>
        {snapshot ? <Badge variant={chars > limit * 0.9 ? "warning" : "outline"}>{chars}/{limit}</Badge> : null}
        {!draft ? (
          <div className="ml-auto flex flex-wrap items-center gap-1">
            {actions}
            <Button ref={editButtonRef} type="button" variant="ghost" size="sm" disabled={!snapshot || loading} onClick={() => {
              setActivityOpen(false)
              resetEditor(true)
            }}>
              <Pencil />
              {t("memory.editNotes")}
            </Button>
            {records.length > 0 ? (
              <Button
                type="button" variant="ghost" size="sm"
                aria-expanded={activityOpen} onClick={() => setActivityOpen(!activityOpen)}
              >
                {t("memory.noteActivity")}
              </Button>
            ) : null}
          </div>
        ) : null}
      </div>
      <p className="text-xs text-muted-foreground">{t("memory.notesHint")}</p>
      {draft ? (
        <>
          <Textarea
            aria-label={t("memory.notesLabel")}
            autoFocus
            rows={6}
            className="max-h-[35dvh] overflow-y-auto"
            value={edited?.text ?? text}
            disabled={loading || saving}
            onChange={(e) => {
              const next = e.target.value
              setDraft(next === text || !edited
                ? { text: next, baseText: text, baseRevision: revision }
                : { ...edited, text: next })
            }}
          />
          {conflict ? (
            <div className="rounded-md border border-border bg-muted/60 p-2 text-xs">
              <p role="status">{t("memory.conflict")}</p>
              <details className="mt-1">
                <summary className="cursor-pointer text-muted-foreground">{t("memory.savedNotes")}</summary>
                {entries.length ? <NoteList entries={entries} label={t("memory.savedNotes")} /> : (
                  <p className="m-1">{t("memory.noNotes")}</p>
                )}
              </details>
            </div>
          ) : null}
          {error ? <p role="alert" className="text-xs text-destructive">{error}</p> : null}
          <div className="flex flex-wrap items-center gap-2">
            {dirty ? (
              <Button type="button" size="sm" disabled={loading || saving} onClick={() => void save()}>
                {t("memory.saveNotes")}
              </Button>
            ) : null}
            {dirty || conflict ? (
              <Button type="button" size="sm" variant="ghost" disabled={saving} onClick={() => resetEditor(true)}>
                {t(conflict ? "memory.reloadNotes" : "memory.revert")}
              </Button>
            ) : null}
            <Button type="button" size="sm" variant="ghost" disabled={saving} onClick={() => resetEditor(false)}>
              {t("confirm.cancel")}
            </Button>
          </div>
        </>
      ) : activityOpen && records.length > 0 ? (
        <MemoryNoteActivity projectId={projectId} notes={records} />
      ) : entries.length ? (
        <NoteList entries={entries} label={t("memory.notesLabel")} />
      ) : (
        <p role="status" className="text-xs text-muted-foreground">
          {t(loading ? "memory.loading" : "memory.noNotes")}
        </p>
      )}
    </section>
  )
}

function NoteList({ entries, label }: { entries: string[]; label: string }) {
  return (
    <ul role="list" aria-label={label} className="thin-scrollbar mt-1 grid max-h-[min(14rem,35dvh)] min-w-0 gap-2 overflow-y-auto p-0.5">
      {entries.map((entry, index) => (
        <li key={JSON.stringify([entry, index])} data-testid="project-memory-note" className="min-w-0">
          <details className="group rounded-md border border-border bg-card">
            <summary className="flex cursor-pointer list-none items-start gap-2 rounded-md px-2 py-1.5 text-(length:--chrome-font-size) leading-relaxed focus-visible:outline-2 focus-visible:outline-ring [&::-webkit-details-marker]:hidden">
              <ChevronRight aria-hidden="true" className="mt-0.5 size-4 shrink-0 text-muted-foreground group-open:rotate-90" />
              <span className="line-clamp-2 min-w-0 select-text whitespace-pre-wrap [overflow-wrap:anywhere] group-open:line-clamp-none">{entry}</span>
            </summary>
          </details>
        </li>
      ))}
    </ul>
  )
}
