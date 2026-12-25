import type { Locale, MessageKey, Vars } from "@/lib/i18n"
import { cadenceAmount, isScheduleDue, scheduleCadenceSpec, trimCronWhitespace, type CadenceUnit } from "@/lib/schedule-view"
import type { Schedule, SchedulePatch } from "@/lib/types"

export const scheduleRepeatKeys = {
  daily: "schedule.repeatDaily",
  weekdays: "schedule.repeatWeekdays",
  weekly: "schedule.repeatWeekly",
  monthly: "schedule.repeatMonthly",
  interval: "schedule.repeatEvery",
  once: "schedule.repeatOnce",
  custom_cron: "schedule.repeatCustomCron",
} as const satisfies Record<string, MessageKey>

export const scheduleWeekdayKeys = [
  "schedule.sunday", "schedule.monday", "schedule.tuesday", "schedule.wednesday",
  "schedule.thursday", "schedule.friday", "schedule.saturday",
] as const satisfies readonly MessageKey[]

export const scheduleUnitKeys = {
  second: "schedule.unitSeconds",
  minute: "schedule.unitMinutes",
  hour: "schedule.unitHours",
} as const satisfies Record<CadenceUnit, MessageKey>

const singularUnitKeys = {
  second: "schedule.unitSecond",
  minute: "schedule.unitMinute",
  hour: "schedule.unitHour",
} as const satisfies Record<CadenceUnit, MessageKey>

const secondsPerUnit: Record<CadenceUnit, number> = { second: 1, minute: 60, hour: 3600 }
const cronWhitespace = /\p{White_Space}+/u
const cronFieldBounds = [[0, 59], [0, 23], [1, 31], [1, 12], [0, 7]] as const
// Largest whole-second duration that fits the engine's signed nanosecond duration.
const maxDurationSeconds = 9_223_372_036

export type ScheduleRepeat = keyof typeof scheduleRepeatKeys
export type SchedulePlanDraft = {
  prompt: string
  repeat: ScheduleRepeat
  time: string
  weekday: number
  monthDay: number
  intervalValue: string
  intervalUnit: CadenceUnit
  onceValue: string
  onceUnit: CadenceUnit
  customCron: string
}

export type ScheduleCadence = { cron: string } | { every_s: number } | { delay_s: number }
type PlanRow = Pick<Schedule, "prompt" | "cron" | "every_s" | "delay_s">
type PlanTranslate = ((key: MessageKey, vars?: Vars) => string) & { locale?: Locale }

export function defaultSchedulePlanDraft(): SchedulePlanDraft {
  return {
    prompt: "", repeat: "daily", time: "09:00", weekday: 1, monthDay: 1,
    intervalValue: "30", intervalUnit: "minute", onceValue: "10", onceUnit: "minute",
    customCron: "",
  }
}

function inRange(value: number, min: number, max: number) {
  return Number.isInteger(value) && value >= min && value <= max
}

function cronInteger(text: string) {
  return /^[+-]?\d+$/.test(text) ? Number(text) : NaN
}

function cronUnsignedInteger(text: string) {
  return text?.startsWith("-") ? NaN : cronInteger(text)
}

function parseCronPreset(cron: string): Partial<SchedulePlanDraft> {
  const fields = cron.split(cronWhitespace)
  const [minute, hour, dom, month, dow] = fields
  const m = cronUnsignedInteger(minute)
  const h = cronUnsignedInteger(hour)
  if (fields.length !== 5 || month !== "*" || !inRange(m, 0, 59) || !inRange(h, 0, 23)) {
    return { repeat: "custom_cron", customCron: cron }
  }
  const time = `${String(h).padStart(2, "0")}:${String(m).padStart(2, "0")}`
  if (dom === "*") {
    if (dow === "*") return { repeat: "daily", time }
    if (dow === "1-5") return { repeat: "weekdays", time }
    const weekday = cronUnsignedInteger(dow)
    if (inRange(weekday, 0, 7)) return { repeat: "weekly", time, weekday: weekday % 7 }
  }
  const monthDay = cronUnsignedInteger(dom)
  if (dow === "*" && inRange(monthDay, 1, 31)) return { repeat: "monthly", time, monthDay }
  return { repeat: "custom_cron", customCron: cron }
}

export function planDraftFromSchedule(row: PlanRow): SchedulePlanDraft {
  const draft = { ...defaultSchedulePlanDraft(), prompt: row.prompt ?? "" }
  const spec = scheduleCadenceSpec(row)
  if (spec.kind === "cron") return { ...draft, ...parseCronPreset(spec.expr) }
  if (spec.kind === "none") return { ...draft, repeat: "once", onceValue: "" }
  const { n, unit } = cadenceAmount(spec.seconds)
  return spec.kind === "every"
    ? { ...draft, repeat: "interval", intervalValue: String(n), intervalUnit: unit }
    : { ...draft, repeat: "once", onceValue: String(n), onceUnit: unit }
}

function durationSeconds(value: string, unit: CadenceUnit): number | undefined {
  if (!/^(?:\d+\.?\d*|\.\d+)(?:e[+-]?\d+)?$/i.test(value.trim())) return undefined
  const seconds = Number(value) * secondsPerUnit[unit]
  const whole = Math.round(seconds)
  const roundingError = Number.EPSILON * seconds
  return inRange(whole, 1, maxDurationSeconds) && Math.abs(seconds - whole) <= roundingError
    ? whole : undefined
}

function validCronField(field: string, min: number, max: number): boolean {
  return field.split(",").every((atom) => {
    const [base, step, ...extra] = atom.split("/")
    if (extra.length || (step !== undefined && !inRange(cronInteger(step), 1, max))) return false
    if (base === "*") return true
    // The engine accepts numeric values, inclusive ranges, lists and steps.
    const range = /^(\+?\d+)-([+-]?\d+)$/.exec(base)
    if (!range) return inRange(cronUnsignedInteger(base), min, max)
    const from = cronInteger(range[1])
    const to = cronInteger(range[2])
    return inRange(from, min, max) && inRange(to, from, max)
  })
}

export function buildScheduleCadence(draft: SchedulePlanDraft): ScheduleCadence | undefined {
  if (draft.repeat === "interval") {
    const seconds = durationSeconds(draft.intervalValue, draft.intervalUnit)
    return seconds === undefined ? undefined : { every_s: seconds }
  }
  if (draft.repeat === "once") {
    const seconds = durationSeconds(draft.onceValue, draft.onceUnit)
    return seconds === undefined ? undefined : { delay_s: seconds }
  }
  if (draft.repeat === "custom_cron") {
    const cron = trimCronWhitespace(draft.customCron)
    const fields = cron.split(cronWhitespace)
    return fields.length === 5 && cronFieldBounds.every(([min, max], i) => validCronField(fields[i], min, max))
      ? { cron } : undefined
  }
  if (!/^(?:[01]\d|2[0-3]):[0-5]\d$/.test(draft.time)) return undefined
  const [hour, minute] = draft.time.split(":").map(Number)
  const time = `${minute} ${hour}`
  switch (draft.repeat) {
    case "daily": return { cron: `${time} * * *` }
    case "weekdays": return { cron: `${time} * * 1-5` }
    case "weekly":
      return inRange(draft.weekday, 0, 6) ? { cron: `${time} * * ${draft.weekday}` } : undefined
    case "monthly":
      return inRange(draft.monthDay, 1, 31) ? { cron: `${time} ${draft.monthDay} * *` } : undefined
  }
}

function canonicalCron(cron: string): string {
  const trimmed = trimCronWhitespace(cron)
  const plan = parseCronPreset(trimmed)
  if (plan.repeat === "custom_cron") return trimmed.split(cronWhitespace).join(" ")
  const cadence = buildScheduleCadence({ ...defaultSchedulePlanDraft(), ...plan })
  return cadence && "cron" in cadence ? cadence.cron : cron
}

function sameCadenceFields(a: SchedulePlanDraft, b: SchedulePlanDraft): boolean {
  if (a.repeat !== b.repeat) return false
  switch (a.repeat) {
    case "daily":
    case "weekdays": return a.time === b.time
    case "weekly": return a.time === b.time && a.weekday === b.weekday
    case "monthly": return a.time === b.time && a.monthDay === b.monthDay
    case "interval": return a.intervalValue === b.intervalValue && a.intervalUnit === b.intervalUnit
    case "once": return a.onceValue === b.onceValue && a.onceUnit === b.onceUnit
    case "custom_cron": return a.customCron === b.customCron
  }
}

export function schedulePlanPatchDiff(row: PlanRow, draft: SchedulePlanDraft): SchedulePatch | undefined {
  const prompt = draft.prompt.trim()
  const promptPatch = prompt !== (row.prompt ?? "").trim() ? { prompt } : undefined
  // An untouched stored cadence can be kept even when this client cannot validate it.
  if (sameCadenceFields(draft, planDraftFromSchedule(row))) return promptPatch

  const cadence = buildScheduleCadence(draft)
  if (!cadence) return undefined
  const current = scheduleCadenceSpec(row)
  const unchanged = "cron" in cadence
    ? current.kind === "cron" && canonicalCron(cadence.cron) === canonicalCron(current.expr)
    : "every_s" in cadence
      ? current.kind === "every" && current.seconds === cadence.every_s
      : current.kind === "delay" && current.seconds === cadence.delay_s
  return unchanged ? promptPatch : { ...promptPatch, ...cadence }
}

export function formatSchedulePlan(row: PlanRow, t: PlanTranslate): string {
  const plan = planDraftFromSchedule(row)
  const { time, weekday, monthDay } = plan
  switch (plan.repeat) {
    case "daily": return t("schedule.planDaily", { time })
    case "weekdays": return t("schedule.planWeekdays", { time })
    case "weekly": return t("schedule.planWeekly", { weekday: t(scheduleWeekdayKeys[weekday]), time })
    case "monthly": return t("schedule.planMonthly", { day: monthDay, time })
    case "custom_cron": return plan.customCron
    case "interval":
    case "once": {
      const interval = plan.repeat === "interval"
      const n = Number(interval ? plan.intervalValue : plan.onceValue)
      const unit = interval ? plan.intervalUnit : plan.onceUnit
      if (!n) return ""
      return t(interval ? "schedule.metaEvery" : "schedule.metaDelay", {
        n, unit: t(n === 1 ? singularUnitKeys[unit] : scheduleUnitKeys[unit]),
      })
    }
  }
}

function scheduleCalendar(timeZone?: string): Intl.DateTimeFormat {
  const options = {
    calendar: "iso8601", year: "numeric", month: "numeric", day: "numeric",
  } as const
  const zone = timeZone?.trim()
  try {
    return new Intl.DateTimeFormat("en", {
      ...options, timeZone: zone === "" ? "UTC" : zone && !/^[+-]/.test(zone) ? zone : undefined,
    })
  } catch {
    return new Intl.DateTimeFormat("en", options)
  }
}

function civilDay(formatter: Intl.DateTimeFormat, at: Date | number): number {
  const parts = formatter.formatToParts(at)
  const year = Number(parts.find((part) => part.type === "year")?.value)
  const month = Number(parts.find((part) => part.type === "month")?.value)
  const day = Number(parts.find((part) => part.type === "day")?.value)
  // Compare calendar dates in UTC to avoid the selected zone's clock changes.
  return new Date(0).setUTCFullYear(year, month - 1, day) / 86_400_000
}

export function formatScheduleNextRun(
  row: Pick<Schedule, "status" | "next_run_at">,
  t: PlanTranslate,
  nowMs = Date.now(),
  timeZone?: string,
): string {
  const status = (row.status ?? "").trim()
  if (status === "paused") return t("schedule.statusPaused")
  if (status === "done") return t("schedule.statusDone")
  if (status === "cancelled") return t("schedule.statusCancelled")
  if (!row.next_run_at || !Number.isFinite(Date.parse(row.next_run_at))) return ""
  if (isScheduleDue(row.next_run_at, nowMs)) return t("schedule.nextRunNow")

  // Older WebViews only accept named zones. Shift both instants and format
  // the resulting wall clock in UTC for offsets published by the engine.
  const fixed = /^UTC([+-])([01]\d|2[0-3]):([0-5]\d)$/.exec(timeZone?.trim() ?? "")
  const offsetMs = fixed
    ? (fixed[1] === "-" ? -1 : 1) * (Number(fixed[2]) * 60 + Number(fixed[3])) * 60_000
    : 0
  const calendar = scheduleCalendar(fixed ? "UTC" : timeZone)
  const zone = calendar.resolvedOptions().timeZone
  const at = new Date(Date.parse(row.next_run_at) + offsetMs)
  const time = at.toLocaleTimeString(t.locale, { timeZone: zone, hour: "2-digit", minute: "2-digit", hourCycle: "h23" })
  const daysAway = civilDay(calendar, at) - civilDay(calendar, nowMs + offsetMs)
  if (daysAway === 0) return t("schedule.metaToday", { time })
  if (daysAway === 1) return t("schedule.metaTomorrow", { time })
  const date = at.toLocaleDateString(t.locale, { timeZone: zone, month: "short", day: "numeric" })
  return t("schedule.metaOn", { date, time })
}

export function scheduleMetaLine(
  row: PlanRow & Pick<Schedule, "status" | "next_run_at">,
  t: PlanTranslate,
  nowMs?: number,
  timeZone?: string,
): string {
  return [formatScheduleNextRun(row, t, nowMs, timeZone), formatSchedulePlan(row, t)].filter(Boolean).join(" · ")
}

export function localTimeZoneLabel(locale: string, timeZone?: string): string {
  const zone = timeZone?.trim()
  if (zone === "") return ""
  try {
    const formatter = new Intl.DateTimeFormat(locale, { timeZone: zone, timeZoneName: "longGeneric" })
    return formatter.formatToParts().find((part) => part.type === "timeZoneName")?.value
      ?? formatter.resolvedOptions().timeZone
      ?? ""
  } catch {
    return zone ?? ""
  }
}
