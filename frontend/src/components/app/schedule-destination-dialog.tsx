import { useId, useRef, useState, type FormEvent } from "react"

import { Button } from "@/components/ui/button"
import { Dialog, DialogClose, DialogContent, DialogFooter, DialogTitle, DialogTrigger } from "@/components/ui/dialog"
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select"
import { destinationPatch, pickerThreadLabel, runsInFromSchedule, runsInThreadId } from "@/lib/schedule-dest"
import { isLiveSchedule } from "@/lib/schedule-view"
import type { Schedule, SchedulePatch } from "@/lib/types"
import { useT } from "@/lib/use-t"
import { useApp } from "@/store/app"
import { useProjects } from "@/store/projects"
import { ScheduleRunsInPicker } from "./schedule-runs-in"

type Props = {
  schedule: Schedule
  disabled: boolean
  onUpdate: (id: string, patch: SchedulePatch) => Promise<boolean>
}

export function ScheduleDestinationDialog(props: Props) {
  const t = useT()
  const [open, setOpen] = useState(false)
  const pending = useRef(false)

  return (
    <Dialog open={open} onOpenChange={(next) => { if (!pending.current) setOpen(next) }}>
      <DialogTrigger asChild>
        <Button type="button" variant="ghost" size="sm" disabled={props.disabled}>
          {t("schedule.runsIn")}
        </Button>
      </DialogTrigger>
      {open && <DestinationForm {...props} pending={pending} onSaved={() => setOpen(false)} />}
    </Dialog>
  )
}

function DestinationForm({
  schedule, disabled, onUpdate, pending, onSaved,
}: Props & { pending: { current: boolean }; onSaved: () => void }) {
  const t = useT()
  const id = useId()
  const projects = useProjects((s) => s.projects)
  const [runsIn, setRunsIn] = useState(() => runsInFromSchedule(schedule))
  const [projectId, setProjectId] = useState(() => schedule.project_id?.trim() || "none")
  const [submitting, setSubmitting] = useState(false)
  const [failed, setFailed] = useState(false)
  const patch = destinationPatch(schedule, runsIn, projectId)
  const locked = disabled || submitting || !isLiveSchedule(schedule)

  const submit = async (event: FormEvent) => {
    event.preventDefault()
    event.stopPropagation()
    if (!patch || locked || pending.current) return
    pending.current = true
    setSubmitting(true)
    setFailed(false)
    try {
      if (await onUpdate(schedule.id, patch)) onSaved()
      else setFailed(true)
    } finally {
      pending.current = false
      setSubmitting(false)
    }
  }

  return (
    <DialogContent hideClose aria-describedby={undefined} className="w-[calc(100%-1rem)] rounded-xl">
      <DialogTitle>{t("schedule.runsIn")}</DialogTitle>
      <form className="space-y-4" onSubmit={submit}>
        <div className="flex items-center justify-between gap-2">
          <label htmlFor={`${id}-destination`}>{t("schedule.runsIn")}</label>
          <ScheduleRunsInPicker id={`${id}-destination`} value={runsIn} disabled={locked} onChange={setRunsIn} />
        </div>
        {!runsInThreadId(runsIn) && (
          <div className="flex items-center justify-between gap-2">
            <label htmlFor={`${id}-project`}>{t("schedule.project")}</label>
            <Select value={projectId} onValueChange={setProjectId} disabled={locked}>
              <SelectTrigger id={`${id}-project`} className="w-auto"><SelectValue /></SelectTrigger>
              <SelectContent>
                <SelectItem value="none">{t("schedule.projectNone")}</SelectItem>
                {projects.map((project) => <SelectItem key={project.id} value={project.id}>{project.name}</SelectItem>)}
              </SelectContent>
            </Select>
          </div>
        )}
        {failed && <p role="alert" className="text-sm text-destructive">{t("schedule.formFailed")}</p>}
        <DialogFooter className="flex-row justify-end">
          <DialogClose asChild>
            <Button type="button" variant="outline" disabled={submitting}>{t("schedule.formCancel")}</Button>
          </DialogClose>
          <Button type="submit" disabled={locked || !patch}>{t("schedule.formSave")}</Button>
        </DialogFooter>
      </form>
    </DialogContent>
  )
}

export function ScheduleDestinationSummary({ schedule }: { schedule: Schedule }) {
  const t = useT()
  const threadId = (schedule.thread_id ?? "").trim()
  const projectId = (schedule.project_id ?? "").trim()
  const thread = useApp((state) => state.threads.find((row) => row.id === threadId))
  const project = useProjects((state) => state.projects.find((row) => row.id === projectId))
  const destination = thread
    ? pickerThreadLabel(thread, t("sidebar.untitled"))
    : threadId || t("schedule.runsInNew")

  return (
    <dl className="grid grid-cols-[auto_minmax(0,1fr)] gap-x-4 gap-y-2 rounded-xl border border-border bg-muted/50 px-3 py-2 text-sm">
      <dt>{t("schedule.runsIn")}</dt>
      <dd className="break-words text-right text-muted-foreground">{destination}</dd>
      {!threadId && projectId && (
        <>
          <dt>{t("schedule.project")}</dt>
          <dd className="break-words text-right text-muted-foreground">{project?.name || projectId}</dd>
        </>
      )}
    </dl>
  )
}
