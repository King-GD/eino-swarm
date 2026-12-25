import { useEffect, useId, useRef, useState, type FormEvent, type ReactNode } from "react"
import { Clock, Repeat, X } from "lucide-react"

import { Button } from "@/components/ui/button"
import { Dialog, DialogClose, DialogContent, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog"
import { Input } from "@/components/ui/input"
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select"
import { Textarea } from "@/components/ui/textarea"
import {
  buildScheduleCadence,
  defaultSchedulePlanDraft,
  localTimeZoneLabel,
  planDraftFromSchedule,
  schedulePlanPatchDiff,
  scheduleRepeatKeys,
  scheduleUnitKeys,
  scheduleWeekdayKeys,
  type SchedulePlanDraft,
  type ScheduleRepeat,
} from "@/lib/schedule-plan"
import { isLiveSchedule, scheduleHeadline, type CadenceUnit } from "@/lib/schedule-view"
import type { Schedule, ScheduleCreate, SchedulePatch } from "@/lib/types"
import { useT } from "@/lib/use-t"
import { useApp } from "@/store/app"
import { ScheduleDestinationSummary } from "./schedule-destination-dialog"
import { ScheduleTimePicker } from "./schedule-time-picker"

type ScheduleFormDialogProps = {
  open: boolean
  mode: "create" | "edit"
  schedule?: Schedule
  disabled?: boolean
  error?: string
  onOpenChange: (open: boolean) => void
  onCreate: (body: ScheduleCreate) => Promise<boolean>
  onUpdate: (id: string, patch: SchedulePatch) => Promise<boolean>
  extraActions?: ReactNode
}

const repeatModes = Object.keys(scheduleRepeatKeys) as ScheduleRepeat[]
const intervalUnits = ["minute", "hour"] as const
const allUnits = [...intervalUnits, "second"] as const
const monthDays = Array.from({ length: 31 }, (_, i) => i + 1)

export function ScheduleFormDialog({ open, ...props }: ScheduleFormDialogProps) {
  if (!open) return null
  return <OpenScheduleForm key={props.mode === "create" ? "create" : props.schedule?.id} {...props} />
}

function OpenScheduleForm({
  mode, schedule, disabled, error, onOpenChange, onCreate, onUpdate, extraActions,
}: Omit<ScheduleFormDialogProps, "open">) {
  const t = useT()
  const timeZone = useApp((state) => state.meta?.timezone)
  const editing = mode === "edit"
  const readOnly = editing && (!schedule || !isLiveSchedule(schedule))
  const [original] = useState(() => editing ? schedule : undefined)
  const [initialDraft] = useState(() => original ? planDraftFromSchedule(original) : defaultSchedulePlanDraft())
  const [draft, setDraft] = useState(initialDraft)
  const [submitting, setSubmitting] = useState(false)
  const [failed, setFailed] = useState(false)
  const [dialogEl, setDialogEl] = useState<HTMLDivElement | null>(null)
  const inFlight = useRef(false)
  const mounted = useRef(false)
  const promptRef = useRef<HTMLTextAreaElement>(null)
  const returnFocus = useRef<HTMLElement | null>(null)
  const id = useId()

  useEffect(() => {
    mounted.current = true
    return () => { mounted.current = false }
  }, [])

  const cadence = buildScheduleCadence(draft)
  const patch = original && schedulePlanPatchDiff(original, draft)
  const locked = Boolean(disabled || readOnly || submitting)
  const prompt = draft.prompt.trim()
  const canSubmit = !locked && Boolean(prompt && (editing ? patch : cadence))
  const allowsSeconds = Boolean(original?.every_s && original.every_s % 60 !== 0)
  const duration = draft.repeat === "interval" ? "interval" : draft.repeat === "once" ? "once" : undefined

  const zoneText = !duration ? localTimeZoneLabel(t.locale, timeZone) : ""
  const zoneLabel = !duration && (
    <span id={`${id}-zone`} className="sr-only">
      {zoneText}
    </span>
  )

  const change = (fields: Partial<SchedulePlanDraft>) => {
    setDraft((current) => ({ ...current, ...fields }))
    setFailed(false)
  }

  const submit = async (event: FormEvent) => {
    event.preventDefault()
    if (!canSubmit || inFlight.current) return
    inFlight.current = true
    setSubmitting(true)
    setFailed(false)
    try {
      const saved = editing
        ? Boolean(original && patch && await onUpdate(original.id, patch))
        : cadence && await onCreate({ kind: "standalone", prompt, ...cadence })
      if (!mounted.current) return
      if (saved) onOpenChange(false)
      else setFailed(true)
    } catch {
      if (mounted.current) setFailed(true)
    } finally {
      inFlight.current = false
      if (mounted.current) setSubmitting(false)
    }
  }

  return (
    <Dialog open onOpenChange={(next) => { if (!inFlight.current) onOpenChange(next) }}>
      <DialogContent
        ref={setDialogEl}
        hideClose
        overlayClassName="backdrop-blur-xs"
        aria-describedby={undefined}
        data-testid={editing ? "schedule-edit-dialog" : "schedule-create-dialog"}
        className="max-h-[calc(100dvh-1rem)] w-[calc(100%-1rem)] max-w-2xl overflow-visible rounded-2xl border-border p-0 text-foreground sm:rounded-3xl"
        onOpenAutoFocus={(event) => {
          event.preventDefault()
          returnFocus.current = document.activeElement instanceof HTMLElement ? document.activeElement : null
          promptRef.current?.focus()
        }}
        onCloseAutoFocus={(event) => {
          event.preventDefault()
          returnFocus.current?.focus()
        }}
        onEscapeKeyDown={(event) => { if (inFlight.current) event.preventDefault() }}
        onInteractOutside={(event) => { if (inFlight.current) event.preventDefault() }}
      >
        <form className="flex max-h-[calc(100dvh-1rem)] min-h-0 flex-col overflow-hidden rounded-[inherit]" onSubmit={submit} aria-busy={submitting}>
          <DialogHeader className="shrink-0 flex-row items-center justify-between gap-3 px-4 pt-3 pb-1 sm:px-5 sm:pt-4">
            <DialogTitle className="text-lg">
              {readOnly && schedule ? scheduleHeadline(schedule) || schedule.id : t(editing ? "schedule.formEdit" : "schedule.formCreate")}
            </DialogTitle>
            <DialogClose asChild>
              <Button type="button" variant="ghost" size="icon-sm" aria-label={t("schedule.createClose")} disabled={submitting}>
                <X aria-hidden="true" />
              </Button>
            </DialogClose>
          </DialogHeader>

          <div className="thin-scrollbar min-h-0 space-y-3 overflow-y-auto px-4 py-3 sm:px-5">
            <Textarea
              ref={promptRef}
              data-testid="schedule-prompt"
              aria-label={t("schedule.prompt")}
              placeholder={t("schedule.formPromptPlaceholder")}
              className="min-h-36 rounded-xl border-border bg-transparent p-3 leading-relaxed shadow-none focus-visible:border-foreground/20 focus-visible:ring-0 sm:min-h-48 sm:p-4"
              value={draft.prompt}
              readOnly={locked}
              onChange={(event) => change({ prompt: event.target.value })}
            />
            <div className="divide-y divide-border rounded-xl border border-border bg-transparent px-3 sm:px-4">
              <PlanRow id={`${id}-repeat`} label={t("schedule.repeat")} icon={<Repeat />}>
                <PlanSelect
                  id={`${id}-repeat`}
                  value={draft.repeat}
                  disabled={locked}
                  onChange={(repeat) => change({ repeat: repeat as ScheduleRepeat })}
                  options={repeatModes
                    .filter((mode) => mode !== "custom_cron" || initialDraft.repeat === "custom_cron")
                    .map((mode) => ({ value: mode, label: t(scheduleRepeatKeys[mode]) }))}
                />
              </PlanRow>
              {draft.repeat === "weekly" && (
                <PlanRow id={`${id}-weekday`} label={t("schedule.weekday")}>
                  <PlanSelect
                    id={`${id}-weekday`} value={String(draft.weekday)} disabled={locked}
                    onChange={(value) => change({ weekday: Number(value) })}
                    options={scheduleWeekdayKeys.map((key, i) => ({ value: String(i), label: t(key) }))}
                  />
                </PlanRow>
              )}
              {draft.repeat === "monthly" && (
                <PlanRow id={`${id}-month-day`} label={t("schedule.monthDay")}>
                  <PlanSelect
                    id={`${id}-month-day`} value={String(draft.monthDay)} disabled={locked}
                    onChange={(value) => change({ monthDay: Number(value) })}
                    options={monthDays.map((day) => ({ value: String(day), label: String(day) }))}
                  />
                </PlanRow>
              )}
              {duration && (
                <PlanRow id={`${id}-duration`} label={t(duration === "interval" ? "schedule.interval" : "schedule.delayAmount")}>
                  <Input
                    id={`${id}-duration`} className="w-24" type="number" min="0" step="any"
                    aria-invalid={!cadence} value={draft[`${duration}Value`]} disabled={locked}
                    onChange={(event) => change({ [`${duration}Value`]: event.target.value })}
                  />
                  <PlanSelect
                    id={`${id}-unit`} label={t("schedule.durationUnit")}
                    value={draft[`${duration}Unit`]} disabled={locked}
                    onChange={(unit) => change({ [`${duration}Unit`]: unit as CadenceUnit })}
                    options={(duration === "once" || allowsSeconds ? allUnits : intervalUnits)
                      .map((unit) => ({ value: unit, label: t(scheduleUnitKeys[unit]) }))}
                  />
                </PlanRow>
              )}
              {draft.repeat === "custom_cron" && (
                <PlanRow id={`${id}-cron`} label={t("schedule.cron")}>
                  {zoneLabel}
                  <Input
                    id={`${id}-cron`} aria-describedby={`${id}-zone`} className="min-w-0 max-w-64 font-mono"
                    placeholder={t("schedule.cronPlaceholder")} aria-invalid={!cadence}
                    value={draft.customCron} disabled={locked}
                    onChange={(event) => change({ customCron: event.target.value })}
                  />
                </PlanRow>
              )}
              {!duration && draft.repeat !== "custom_cron" && (
                <PlanRow id={`${id}-time`} label={t("schedule.time")} icon={<Clock />}>
                  {zoneLabel}
                  <ScheduleTimePicker
                    id={`${id}-time`}
                    value={draft.time}
                    disabled={locked}
                    invalid={!cadence}
                    ariaDescribedBy={`${id}-zone`}
                    title={zoneText || undefined}
                    container={dialogEl}
                    onChange={(time) => change({ time })}
                  />
                </PlanRow>
              )}
            </div>
            {readOnly && schedule && <ScheduleDestinationSummary schedule={schedule} />}
            {(error || failed) && (
              <p role="alert" aria-label={t("schedule.error")} className="text-sm text-destructive">
                {error || t("schedule.formFailed")}
              </p>
            )}
          </div>

          <DialogFooter className="shrink-0 flex-row flex-wrap items-center justify-end gap-2 px-4 pt-1 pb-3 sm:px-5 sm:pb-4">
            {extraActions && (
              <fieldset disabled={submitting} className="mr-auto flex min-w-0 flex-wrap items-center gap-1">
                {extraActions}
              </fieldset>
            )}
            <DialogClose asChild>
              <Button type="button" variant="outline" className="rounded-full bg-transparent px-5" disabled={submitting}>
                {t("schedule.formCancel")}
              </Button>
            </DialogClose>
            {!readOnly && (
              <Button type="submit" className="rounded-full px-5 disabled:bg-muted disabled:text-muted-foreground disabled:opacity-100" disabled={!canSubmit}>
                {t(editing ? "schedule.formSave" : "schedule.formConfirm")}
              </Button>
            )}
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  )
}

function PlanRow({ id, icon, label, children }: { id: string; icon?: ReactNode; label: string; children: ReactNode }) {
  return (
    <div className="flex min-h-12 items-center justify-between gap-2 py-2 text-sm sm:min-h-14">
      <label htmlFor={id} className="flex items-center gap-2">
        {icon && <span aria-hidden="true" className="text-muted-foreground [&>svg]:size-4">{icon}</span>}
        {label}
      </label>
      <div className="flex min-w-0 items-center justify-end gap-2">{children}</div>
    </div>
  )
}

function PlanSelect({
  id, label, value, disabled, options, onChange,
}: {
  id: string
  label?: string
  value: string
  disabled: boolean
  options: { value: string; label: string }[]
  onChange: (value: string) => void
}) {
  return (
    <Select value={value} disabled={disabled} onValueChange={onChange}>
      <SelectTrigger id={id} aria-label={label} className="w-auto border-transparent bg-transparent shadow-none focus:ring-0 focus-visible:border-transparent focus-visible:ring-0">
        <SelectValue />
      </SelectTrigger>
      <SelectContent className="max-h-[min(24rem,var(--radix-select-content-available-height))] overflow-y-auto">
        {options.map((option) => <SelectItem key={option.value} value={option.value}>{option.label}</SelectItem>)}
      </SelectContent>
    </Select>
  )
}
