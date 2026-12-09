import { ChevronRight, Copy, Layers, Loader2, RefreshCw, Sparkles, Trash2 } from "lucide-react"
import { useEffect, useRef, useState } from "react"

import { ProjectDistillMenu, ProjectDistillStatus, type ProjectDistillProps } from "@/components/app/project-distill"
import { ReviewStatus } from "@/components/app/review-status"
import { MemoMarkdown } from "@/components/app/markdown"
import { ConfirmDeleteDialog } from "@/components/app/confirm-delete-dialog"
import { SkillCopyDialog, SkillPullDialog } from "@/components/app/skill-copy-dialog"
import { MemoryNoteActivity } from "@/components/app/memory-note-activity"
import { memoryDate, MemoryOrder } from "@/components/app/memory-order"
import { SkillUsage } from "@/components/app/skill-usage"
import { SkillTidyCard } from "@/components/app/skill-tidy-card"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Textarea } from "@/components/ui/textarea"
import { api } from "@/lib/api"
import { LIBRARY_ID } from "@/lib/library"
import type { Project, ProjectMemory, ReviewOutcome, Skill, SkillInfo, SkillOrigin, SkillTidyReport, TidyLive } from "@/lib/types"
import { formatChars, skillLastViewed } from "@/lib/skill-usage"
import { useT } from "@/lib/use-t"

const skillSortOptions = [
  ["updated", "memory.sortUpdated"],
  ["viewed", "memory.sortViewed"],
  ["views", "memory.sortViews"],
  ["name", "memory.sortName"],
] as const

type SkillOrder = typeof skillSortOptions[number][0]

function compareSkills(order: SkillOrder, a: SkillInfo, b: SkillInfo): number {
  const name = a.name.localeCompare(b.name)
  switch (order) {
    case "updated":
      return (memoryDate(b.updated_at)?.getTime() ?? 0) - (memoryDate(a.updated_at)?.getTime() ?? 0) || name
    case "viewed":
      return (skillLastViewed(b) ?? 0) - (skillLastViewed(a) ?? 0) || name
    case "views":
      return (b.views ?? 0) - (a.views ?? 0) || name
    case "name":
      return name
  }
}

export interface MemoryPanelProps {
  project?: Project
  memory?: ProjectMemory
  loading: boolean
  onSave: (text: string) => Promise<void>
  onDeleteSkill: (name: string) => void
  onRefresh: () => void
  onReview: () => void
  distill?: ProjectDistillProps
  onTidySkills: () => void
  /** A click is in flight; the matching memory_review has not arrived. */
  reviewing?: boolean
  /** What the last click decided, once it has an answer. */
  reviewHint?: string
  reviewOutcome?: ReviewOutcome
  reviewTurnId?: string
  /** True between a tidy click and the response. */
  tidying?: boolean
  /** What the last tidy decided. Absent until a click has an answer. */
  tidyReport?: SkillTidyReport
  tidyError?: string
  /** Model prose and skill writes while the tidy request is still open. */
  tidyLive?: TidyLive
  onDismissTidy?: () => void
  /** Only wired where the host can open a file manager. */
  onReveal?: () => void
  /** A write landed while this tab was not the one on screen. */
  unread?: boolean
  /** Called while the panel is on screen, so a write that lands here is not
   *  also a badge on the tab the user is already looking at. */
  onSeen?: () => void
  /** Skill name the sidebar asked to open. The body is fetched the same way
   *  a click would: it is not in the list payload. */
  focusSkill?: string
  /** The shared library for a conversation that belongs to no project.
   *  Notes stay out; the skills here are copied into a project later. */
  library?: boolean
}

/** What a project has learned: the notes every turn carries, and the
 *  procedures it recorded for itself.
 *
 *  Both are editable here on purpose. Memory a user cannot read and correct is
 *  memory nobody trusts, and a wrong note would otherwise be repeated in every
 *  future conversation with no way to stop it. */
export function MemoryPanel({
  project,
  memory,
  loading,
  onSave,
  onDeleteSkill,
  onRefresh,
  onReview,
  distill,
  onTidySkills,
  reviewing,
  reviewHint,
  reviewOutcome,
  reviewTurnId,
  tidying,
  tidyReport,
  tidyError,
  tidyLive,
  onDismissTidy,
  onReveal,
  onSeen,
  focusSkill,
  library,
}: MemoryPanelProps) {
  const t = useT()
  const [draft, setDraft] = useState("")
  const [dirty, setDirty] = useState(false)
  const [saving, setSaving] = useState(false)
  const [error, setError] = useState<string>()
  const [conflict, setConflict] = useState(false)
  const [noteActivityOpen, setNoteActivityOpen] = useState(false)
  const [skillOrder, setSkillOrder] = useState<SkillOrder>("updated")
  const [doomedSkill, setDoomedSkill] = useState<string>()
  const [copyTarget, setCopyTarget] = useState<{ names?: string[] }>()
  const [copyNotice, setCopyNotice] = useState<string>()

  useEffect(() => {
    setCopyNotice(undefined)
  }, [project?.id])
  const text = memory?.memory.text ?? ""
  const seen = useRef(text)

  useEffect(() => {
    onSeen?.()
  }, [onSeen, memory?.memory.rev])

  useEffect(() => {
    // A review lands while the panel is open, so the stored text has to be
    // adopted — but not over something the user is in the middle of typing,
    // which is the worse of the two failures. That case is a conflict: show
    // both, and let them pick.
    if (dirty) {
      if (seen.current !== text) setConflict(true)
      seen.current = text
      return
    }
    setDraft(text)
    setConflict(false)
    seen.current = text
  }, [text, dirty])

  if (!project && !library) {
    return (
      <p className="p-4 text-(length:--chrome-font-size) text-muted-foreground">
        {t("memory.noProject")}
      </p>
    )
  }

  const save = async () => {
    setSaving(true)
    setError(undefined)
    try {
      await onSave(draft)
      setDirty(false)
      setConflict(false)
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e))
      if (isConflict(e)) setConflict(true)
    } finally {
      setSaving(false)
    }
  }

  const reload = () => {
    setDraft(text)
    setDirty(false)
    setConflict(false)
    setError(undefined)
  }

  const chars = memory?.memory.chars ?? 0
  const limit = memory?.memory.limit ?? 0
  const noteRecords = memory?.memory.records ?? []
  const skills = [...(memory?.skills ?? [])].sort((a, b) => compareSkills(skillOrder, a, b))

  return (
    <div className="flex h-full min-h-0 min-w-0 flex-col gap-3 p-3">
      <div className="flex shrink-0 items-center gap-2">
        <p className="min-w-0 flex-1 truncate text-(length:--chrome-font-size) font-medium">
          {library ? t("memory.libraryTitle") : project?.name}
        </p>
        {distill ? <ProjectDistillMenu {...distill} /> : <Button
          variant="ghost"
          size="icon-sm"
          onClick={onReview}
          disabled={reviewing}
          aria-busy={reviewing}
          aria-label={t("memory.reviewNow")}
          title={t("memory.reviewNow")}
        >
          {reviewing ? <Loader2 className="animate-spin" /> : <Sparkles />}
        </Button>}
        <Button
          variant="ghost"
          size="icon-sm"
          onClick={onRefresh}
          aria-label={t("memory.reload")}
          title={t("memory.reload")}
        >
          <RefreshCw />
        </Button>
      </div>

      {distill ? <ProjectDistillStatus projectId={distill.projectId} /> : null}

      {reviewing ? (
        <p role="status" data-testid="review-status" className="text-xs text-muted-foreground">{t("memory.reviewing")}</p>
      ) : reviewOutcome ? (
        <ReviewStatus outcome={reviewOutcome} turnId={reviewTurnId} panel />
      ) : reviewHint ? (
        <p role="status" data-testid="review-status" className="text-xs text-muted-foreground">{reviewHint}</p>
      ) : null}

      {memory && !memory.enabled ? (
        <p className="rounded-md border border-border p-2 text-xs text-muted-foreground">
          {library ? t("memory.libraryOff") : t("memory.off")}
        </p>
      ) : null}

      {library ? null : (
      <section className="grid shrink-0 gap-2">
        <div className="flex items-center gap-2">
          <h3 className="text-(length:--chrome-font-size) font-semibold text-muted-foreground">
            {t("memory.notes")}
          </h3>
          <Badge variant={chars > limit * 0.9 ? "warning" : "outline"}>
            {chars}/{limit}
          </Badge>
          {noteRecords.length > 0 ? (
            <Button
              type="button"
              variant="ghost"
              size="sm"
              className="ml-auto"
              aria-expanded={noteActivityOpen}
              onClick={() => setNoteActivityOpen(!noteActivityOpen)}
            >
              {t("memory.noteActivity")}
            </Button>
          ) : null}
        </div>
        <p className="text-xs text-muted-foreground">
          {t("memory.notesHint")}
        </p>
        <Textarea
          aria-label={t("memory.notesLabel")}
          // A tall notes box used to push Skills off the window, and the pane
          // could not scroll. Cap the box; leftover notes scroll inside it.
          rows={5}
          className="max-h-36 overflow-y-auto"
          value={draft}
          disabled={loading}
          onChange={(e) => {
            const next = e.target.value
            setDraft(next)
            // Compare to what is stored, not "did a key fire": typing back
            // to the saved text is not an edit, so Save stays gone.
            setDirty(next !== text)
          }}
        />
        {conflict ? (
          <div
            role="status"
            className="rounded-md border border-border bg-muted/60 px-2 py-2 text-xs"
          >
            <p>
              {t("memory.conflict")}
            </p>
            {text && text !== draft ? (
              <p className="mt-1 line-clamp-3 text-muted-foreground">
                {t("memory.storedNow", { text })}
              </p>
            ) : null}
          </div>
        ) : null}
        {error ? <p className="text-xs text-destructive">{error}</p> : null}
        {dirty || conflict ? (
          <div className="flex items-center gap-2">
            {dirty ? (
              <Button size="sm" disabled={saving} onClick={() => void save()}>
                {t("memory.saveNotes")}
              </Button>
            ) : null}
            <Button size="sm" variant="ghost" onClick={reload}>
              {conflict ? t("memory.reloadNotes") : t("memory.revert")}
            </Button>
          </div>
        ) : null}
        {project && noteActivityOpen && noteRecords.length > 0 ? (
          <MemoryNoteActivity projectId={project.id} notes={noteRecords} />
        ) : null}
      </section>
      )}

      <section className="flex min-h-0 flex-1 flex-col gap-2">
        <div className="flex shrink-0 flex-wrap items-center gap-2">
          <h3 className="text-(length:--chrome-font-size) font-semibold text-muted-foreground">
            {t("memory.skills")}
          </h3>
          <Button
            variant={memory?.needs_tidy ? "outline" : "ghost"}
            size="icon-sm"
            onClick={onTidySkills}
            disabled={tidying}
            aria-busy={tidying}
            aria-label={t(library ? "memory.tidyLibrary" : "memory.tidySkills")}
            title={t(library ? "memory.tidyLibrary" : "memory.tidySkills")}
          >
            {tidying ? <Loader2 className="animate-spin" /> : <Layers />}
          </Button>
          {skills.length > 1 ? (
            <Button
              variant="ghost"
              size="icon-sm"
              onClick={() => setCopyTarget({})}
              aria-label={t("skill.copyAll")}
              title={t("skill.copyAll")}
            >
              <Copy />
            </Button>
          ) : null}
          {skills.length > 1 ? (
            <div className="ml-auto">
              <MemoryOrder label="memory.sortSkills" value={skillOrder} options={skillSortOptions} onChange={setSkillOrder} />
            </div>
          ) : null}
        </div>
        <p className="text-xs leading-relaxed text-muted-foreground">
          {library ? t("memory.libraryHint") : t("memory.skillsHint")}
        </p>
        <p className="text-xs leading-relaxed text-muted-foreground">
          {t(library ? "memory.tidyLibraryHint" : "memory.tidyHint")}
        </p>
        {memory?.skill_index && memory.skill_index.listed > 0 ? (
          <p data-testid="skill-index-cost" className="text-xs leading-relaxed text-muted-foreground">
            {t("memory.skillIndexCost", {
              chars: formatChars(memory.skill_index.chars),
              unviewed: formatChars(memory.skill_index.unviewed_chars),
            })}
          </p>
        ) : null}
        {copyNotice ? (
          <p data-testid="skill-copy-notice" className="text-xs text-muted-foreground">
            {copyNotice}
          </p>
        ) : null}
        <SkillTidyCard
          tidying={Boolean(tidying)}
          skillCount={memory?.skills.length ?? 0}
          report={tidyReport}
          error={tidyError}
          live={tidyLive}
          onDismiss={onDismissTidy}
        />
        <div
          data-testid="skills-list"
          className="thin-scrollbar min-h-0 min-w-0 flex-1 overflow-auto"
        >
          {skills.length > 0 ? (
            <div className="grid min-w-0 gap-2">
              {skills.map((skill) => (
                <SkillRow
                  key={skill.name}
                  projectId={project?.id ?? LIBRARY_ID}
                  name={skill.name}
                  description={skill.description}
                  usage={skill}
                  staleDays={memory?.skill_stale_days}
                  origin={skill.origin}
                  startOpen={skill.name === focusSkill}
                  onDelete={() => setDoomedSkill(skill.name)}
                  onCopy={() => setCopyTarget({ names: [skill.name] })}
                  onRefresh={onRefresh}
                />
              ))}
            </div>
          ) : (
            <p className="text-xs text-muted-foreground">
              {t("memory.noSkills")}
            </p>
          )}
        </div>
      </section>

      <p className="shrink-0 break-all text-xs text-muted-foreground">
        {memory?.dir ?? project?.memory_dir}
        {onReveal ? (
          <Button variant="link" size="sm" onClick={onReveal}>
            {t("memory.showInFinder")}
          </Button>
        ) : null}
      </p>
      <ConfirmDeleteDialog
        open={Boolean(doomedSkill)}
        title={t("skill.deleteTitle", { name: doomedSkill ?? "" })}
        description={t("skill.deleteDesc")}
        confirmLabel={t("skill.deleteConfirm")}
        cancelLabel={t("confirm.cancel")}
        onOpenChange={(open) => {
          if (!open) setDoomedSkill(undefined)
        }}
        onConfirm={() => {
          if (doomedSkill) onDeleteSkill(doomedSkill)
        }}
      />
      <SkillCopyDialog
        open={copyTarget !== undefined}
        sourceId={project?.id ?? LIBRARY_ID}
        fromLibrary={Boolean(library)}
        names={copyTarget?.names}
        onOpenChange={(open) => {
          if (!open) setCopyTarget(undefined)
        }}
        onCopied={setCopyNotice}
      />
    </div>
  )
}

function isConflict(e: unknown): boolean {
  return Boolean(e && typeof e === "object" && "code" in e && (e as { code?: string }).code === "conflict")
}

/** One skill, expanded on demand. The body is fetched when it is opened
 *  rather than with the list, for the same reason the prompt does not inline
 *  it: most of them are not what anyone came to read. */
function originLabel(
  origin: SkillOrigin,
  t: (key: "skill.originFrom" | "skill.originLibrary" | "skill.originLocal" | "skill.originDiverged" | "skill.originMissing", vars?: { project: string }) => string,
) {
  // current and update both name the source. local, diverged and missing
  // describe the copy, and that still has to show when the source is the library.
  switch (origin.status) {
    case "local":
      return t("skill.originLocal")
    case "diverged":
      return t("skill.originDiverged")
    case "missing":
      return t("skill.originMissing")
    default:
      if (origin.project_id === LIBRARY_ID) return t("skill.originLibrary")
      return t("skill.originFrom", { project: origin.project_name || origin.project_id })
  }
}

function SkillRow({
  usage,
  staleDays,
  projectId,
  name,
  description,
  origin,
  startOpen,
  onDelete,
  onCopy,
  onRefresh,
}: {
  usage: SkillInfo
  staleDays?: number
  projectId: string
  name: string
  description: string
  origin?: SkillOrigin
  startOpen?: boolean
  onDelete: () => void
  onCopy: () => void
  onRefresh: () => void
}) {
  const t = useT()
  const [open, setOpen] = useState(Boolean(startOpen))
  const [skill, setSkill] = useState<Skill>()
  const [error, setError] = useState<string>()
  const [replacing, setReplacing] = useState(false)
  const canPull = origin?.status === "update" || origin?.status === "diverged"
  const load = () =>
    projectId === LIBRARY_ID ? api.librarySkill(name) : api.skill(projectId, name)

  useEffect(() => {
    // The sidebar sent the user here. Opening without fetching would show
    // "Loading…" forever, and fetching without opening would hide the body
    // they came to read.
    if (!startOpen) return
    let cancelled = false
    setOpen(true)
    void load().then(
      (got) => {
        if (!cancelled) setSkill(got)
      },
      (e) => {
        if (!cancelled) setError(e instanceof Error ? e.message : String(e))
      },
    )
    return () => {
      cancelled = true
    }
  }, [startOpen, projectId, name])

  const pull = async (force: boolean) => {
    try {
      const got = await api.pullSkill(projectId, name, force)
      setSkill(got)
      setError(undefined)
      onRefresh()
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e))
    }
  }

  const toggle = async () => {
    const next = !open
    setOpen(next)
    if (!next || skill) return
    try {
      setSkill(await load())
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e))
    }
  }

  return (
    <div
      data-testid="skill-card"
      className="relative w-full min-w-0 overflow-hidden rounded-md border border-border bg-card"
    >
      <div className="flex items-start gap-1 px-2 py-1.5">
        <button
          type="button"
          onClick={() => void toggle()}
          aria-expanded={open}
          className="flex min-w-0 flex-1 items-start gap-2 text-left"
        >
          <ChevronRight
            className={`mt-0.5 size-3.5 shrink-0 transition-transform ${open ? "rotate-90" : ""}`}
          />
          <span className="min-w-0 flex-1">
            <span className="block truncate text-(length:--chrome-font-size)">{name}</span>
            <span className="block text-xs leading-snug text-muted-foreground">
              {description}
            </span>
          </span>
        </button>
        <Button
          variant="ghost"
          size="icon-sm"
          onClick={onCopy}
          aria-label={t("skill.copyNamed", { name })}
          title={t("skill.copyNamed", { name })}
        >
          <Copy />
        </Button>
        <Button
          variant="ghost"
          size="icon-sm"
          onClick={onDelete}
          aria-label={t("memory.deleteSkill", { name })}
          title={t("memory.delete")}
        >
          <Trash2 />
        </Button>
      </div>
      <SkillUsage skill={usage} staleDays={staleDays} />
      {origin ? (
        <div className="flex items-center gap-2 px-2 pb-1.5">
          <p data-testid="skill-origin" className="min-w-0 flex-1 text-xs text-muted-foreground">
            {originLabel(origin, t)}
          </p>
          {canPull ? (
            <Button
              variant="outline"
              size="sm"
              onClick={() => {
                if (origin.status === "diverged") {
                  setReplacing(true)
                  return
                }
                void pull(false)
              }}
              aria-label={t("skill.updateFrom", { name })}
            >
              {t("skill.update")}
            </Button>
          ) : null}
        </div>
      ) : null}
      <SkillPullDialog
        open={replacing}
        onOpenChange={setReplacing}
        onConfirm={() => void pull(true)}
      />
      {open ? (
        <div
          data-testid="skill-body"
          className="md thin-scrollbar max-h-72 min-w-0 overflow-auto wrap-break-word border-t border-border px-2 py-2 text-(length:--chrome-font-size) *:first:mt-0"
        >
          {error ? (
            <p className="text-xs text-destructive">{error}</p>
          ) : skill ? (
            <MemoMarkdown text={skill.body} />
          ) : (
            <p className="text-xs text-muted-foreground">{t("memory.loading")}</p>
          )}
        </div>
      ) : null}
    </div>
  )
}
