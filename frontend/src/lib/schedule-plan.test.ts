import { describe, expect, it } from "vitest"

import { t, type Locale, type MessageKey, type Vars } from "./i18n"
import {
  buildScheduleCadence,
  defaultSchedulePlanDraft,
  formatScheduleNextRun,
  formatSchedulePlan,
  localTimeZoneLabel,
  planDraftFromSchedule,
  schedulePlanPatchDiff,
  scheduleMetaLine,
  type ScheduleCadence,
  type SchedulePlanDraft,
} from "./schedule-plan"

function row(cadence: Partial<ScheduleCadence> = {}) {
  return { cron: "", every_s: 0, delay_s: 0, prompt: "Check the current state.", ...cadence }
}

function translate(locale: Locale) {
  return Object.assign((key: MessageKey, vars?: Vars) => t(locale, key, vars), { locale })
}

describe("schedule plan draft", () => {
  it("starts with the requested defaults", () => {
    expect(defaultSchedulePlanDraft()).toEqual({
      prompt: "", repeat: "daily", time: "09:00", weekday: 1, monthDay: 1,
      intervalValue: "30", intervalUnit: "minute", onceValue: "10", onceUnit: "minute",
      customCron: "",
    })
  })

  it.each([
    [{ cron: "0 9 * * *" }, { repeat: "daily", time: "09:00" }],
    [{ cron: "59 23 * * 1-5" }, { repeat: "weekdays", time: "23:59" }],
    [{ cron: "0 0 * * 0" }, { repeat: "weekly", time: "00:00", weekday: 0 }],
    [{ cron: "0 9 * * 6" }, { repeat: "weekly", time: "09:00", weekday: 6 }],
    [{ cron: "5 22 31 * *" }, { repeat: "monthly", time: "22:05", monthDay: 31 }],
    [{ every_s: 7200 }, { repeat: "interval", intervalValue: "2", intervalUnit: "hour" }],
    [{ every_s: 1800 }, { repeat: "interval", intervalValue: "30", intervalUnit: "minute" }],
    [{ every_s: 45 }, { repeat: "interval", intervalValue: "45", intervalUnit: "second" }],
    [{ every_s: 75 }, { repeat: "interval", intervalValue: "75", intervalUnit: "second" }],
    [{ delay_s: 75 }, { repeat: "once", onceValue: "75", onceUnit: "second" }],
    [{ delay_s: 600 }, { repeat: "once", onceValue: "10", onceUnit: "minute" }],
    [{ cron: "*/15 4,7  3-28/5 1-12 2" }, { repeat: "custom_cron", customCron: "*/15 4,7  3-28/5 1-12 2" }],
  ] satisfies [Partial<ScheduleCadence>, Partial<SchedulePlanDraft>][])("round-trips %j", (cadence, fields) => {
    const schedule = row(cadence)
    const draft = planDraftFromSchedule(schedule)
    expect(draft).toMatchObject({ ...fields, prompt: schedule.prompt })
    expect(buildScheduleCadence(draft)).toEqual(cadence)
    expect(schedulePlanPatchDiff(schedule, draft)).toBeUndefined()
  })

  it.each([
    { time: "9:00" }, { time: "24:00" }, { time: "09:60" },
    { repeat: "weekly", weekday: 7 }, { repeat: "monthly", monthDay: 32 },
    { repeat: "interval", intervalValue: "0" }, { repeat: "interval", intervalValue: "-4" },
    { repeat: "interval", intervalValue: "Infinity" }, { repeat: "interval", intervalValue: "10000000000000" },
    { repeat: "once", onceValue: "" }, { repeat: "once", onceValue: "0.1", onceUnit: "second" },
    { repeat: "custom_cron", customCron: "0 9 * *" },
    { repeat: "custom_cron", customCron: "60 9 * * *" },
    { repeat: "custom_cron", customCron: "*/0 9 * * *" },
    { repeat: "custom_cron", customCron: "0 18-9 * * *" },
    { repeat: "custom_cron", customCron: "0 9 1,,2 * *" },
    { repeat: "custom_cron", customCron: "0 9 * * Mon" },
  ] satisfies Partial<SchedulePlanDraft>[])("rejects invalid cadence %j", (fields) => {
    expect(buildScheduleCadence({ ...defaultSchedulePlanDraft(), ...fields })).toBeUndefined()
  })

  it("omits cadence and title on a prompt-only edit, including equivalent stored presets", () => {
    const schedule = { ...row({ cron: "00  09  * * 7" }), title: "Generated name" }
    const draft = planDraftFromSchedule(schedule)
    expect(draft).toMatchObject({ repeat: "weekly", weekday: 0 })
    expect(schedulePlanPatchDiff(schedule, { ...draft, prompt: "  Updated instruction.  " }))
      .toEqual({ prompt: "Updated instruction." })
    expect(schedulePlanPatchDiff(schedule, { ...draft, prompt: ` ${draft.prompt} ` })).toBeUndefined()
    expect(schedulePlanPatchDiff(schedule, { ...draft, time: "09:30" })).toEqual({ cron: "30 9 * * 0" })
  })

  it("sends exactly one cadence field on a change and omits equivalent units or spacing", () => {
    const schedule = row({ every_s: 3600 })
    const draft = planDraftFromSchedule(schedule)
    expect(schedulePlanPatchDiff(schedule, { ...draft, intervalValue: "60", intervalUnit: "minute" })).toBeUndefined()
    expect(schedulePlanPatchDiff(schedule, { ...draft, repeat: "once", onceValue: "2", onceUnit: "hour" }))
      .toEqual({ delay_s: 7200 })
    const custom = row({ cron: "*/10   9 * * *" })
    const customDraft = planDraftFromSchedule(custom)
    expect(schedulePlanPatchDiff(custom, { ...customDraft, customCron: "*/10 9 * * *" })).toBeUndefined()
    expect(schedulePlanPatchDiff(custom, { ...customDraft, customCron: "*/12  9 * * *" }))
      .toEqual({ cron: "*/12  9 * * *" })
  })
})

describe("stored schedule cadence", () => {
  it("round-trips custom cron with Go whitespace and treats equivalent spacing as unchanged", () => {
    const cron = "*/20\u00857,9 * * *"
    const schedule = row({ cron: "\u0085" + cron + "\u0085" })
    const draft = planDraftFromSchedule(schedule)
    expect(draft).toMatchObject({ repeat: "custom_cron", customCron: cron })
    expect(buildScheduleCadence(draft)).toEqual({ cron })
    expect(schedulePlanPatchDiff(schedule, {
      ...draft, prompt: "Updated instruction.", customCron: "*/20 7,9 * * *",
    })).toEqual({ prompt: "Updated instruction." })

    const preset = row({ cron: "0\u00859 * * *" })
    expect(planDraftFromSchedule(preset)).toMatchObject({ repeat: "daily", time: "09:00" })
  })

  it.each([{ cron: "0 9 * * Mon" }, {}])("keeps an untouched unrecognized cadence %j", (cadence) => {
    const schedule = row(cadence)
    const draft = planDraftFromSchedule(schedule)
    const edit = { ...draft, prompt: "Updated instruction." }
    expect(buildScheduleCadence(draft)).toBeUndefined()
    expect(schedulePlanPatchDiff(schedule, draft)).toBeUndefined()
    expect(schedulePlanPatchDiff(schedule, edit)).toEqual({ prompt: edit.prompt })
    expect(schedulePlanPatchDiff(schedule, {
      ...edit, repeat: "custom_cron", customCron: "0 9 * * Tue",
    })).toBeUndefined()
  })
})

describe("schedule plan display", () => {
  it.each([
    [{ cron: "0 9 * * *" }, "每天 09:00", "Daily 09:00"],
    [{ cron: "0 9 * * 1-5" }, "工作日 09:00", "Weekdays 09:00"],
    [{ cron: "0 9 * * 1" }, "每周一 09:00", "Mon 09:00"],
    [{ cron: "0 9 1 * *" }, "每月 1 日 09:00", "Day 1 · 09:00"],
    [{ every_s: 1800 }, "每 30 分钟", "Every 30 minutes"],
    [{ delay_s: 600 }, "延迟 10 分钟", "In 10 minutes"],
    [{ cron: "0 7,9 * * *" }, "0 7,9 * * *", "0 7,9 * * *"],
    [{}, "", ""],
  ] satisfies [Partial<ScheduleCadence>, string, string][])("formats %j in both languages", (cadence, zh, en) => {
    expect(formatSchedulePlan(row(cadence), translate("zh"))).toBe(zh)
    expect(formatSchedulePlan(row(cadence), translate("en"))).toBe(en)
  })

  it("formats local calendar days and suppresses dates when paused or completed", () => {
    const now = new Date(2026, 10, 30, 22).getTime()
    const active = (at: Date) => ({ status: "active", next_run_at: at.toISOString() })
    const zh = translate("zh")
    const en = translate("en")
    const today = active(new Date(2026, 10, 30, 23, 15))
    expect(formatScheduleNextRun(today, zh, now)).toBe("今天 23:15")
    expect(formatScheduleNextRun(active(new Date(2026, 11, 1, 0, 5)), en, now)).toBe("Tomorrow 00:05")
    expect(formatScheduleNextRun(active(new Date(2026, 11, 2, 9, 0)), en, now)).toBe("Dec 2 09:00")
    expect(formatScheduleNextRun(active(new Date(now)), zh, now)).toBe("即将运行")
    expect(formatScheduleNextRun({ ...today, status: "paused" }, zh, now)).toBe("已暂停")
    expect(formatScheduleNextRun({ ...today, status: "done" }, zh, now)).toBe("已完成")
    expect(formatScheduleNextRun({ ...today, next_run_at: "" }, en, now)).toBe("")
  })

  it("uses the engine clock and local calendar at the same instant", () => {
    const now = Date.parse("2026-11-30T15:50:00Z")
    const schedule = { status: "active", next_run_at: "2026-11-30T16:10:00Z" }
    const en = translate("en")
    expect(formatScheduleNextRun(schedule, en, now, "Asia/Shanghai")).toBe("Tomorrow 00:10")
    expect(formatScheduleNextRun(schedule, en, now, "UTC")).toBe("Today 16:10")
    expect(formatScheduleNextRun(schedule, en, now, "America/New_York")).toBe("Today 11:10")

    const later = { ...schedule, next_run_at: "2026-12-01T16:10:00Z" }
    expect(formatScheduleNextRun(later, en, now, "Asia/Shanghai")).toBe("Dec 2 00:10")
  })

  it.each(["+03:00", "Invalid/Zone"])(
    "uses the browser calendar for a missing or non-IANA timezone (%j)",
    (timeZone) => {
      const now = Date.parse("2026-11-30T15:50:00Z")
      const schedule = { status: "active", next_run_at: "2026-11-30T16:10:00Z" }
      const en = translate("en")
      expect(formatScheduleNextRun(schedule, en, now, timeZone)).toBe(formatScheduleNextRun(schedule, en, now))
    },
  )

  it.each([
    ["UTC+05:30", "2026-11-30T19:00:00Z", "2026-12-01T01:15:00Z", "Today 06:45"],
    ["UTC-03:30", "2026-11-30T23:45:00Z", "2026-12-01T04:00:00Z", "Tomorrow 00:30"],
    ["", "2026-11-30T23:45:00Z", "2026-12-01T04:00:00Z", "Tomorrow 04:00"],
  ])("uses the engine's explicit clock %j for time and day boundaries", (zone, now, next, label) => {
    expect(formatScheduleNextRun({ status: "active", next_run_at: next }, translate("en"), Date.parse(now), zone)).toBe(label)
  })

  it("finds tomorrow across a daylight saving transition", () => {
    const now = Date.parse("2026-03-08T04:00:00Z")
    const schedule = { status: "active", next_run_at: "2026-03-09T03:30:00Z" }
    expect(formatScheduleNextRun(schedule, translate("en"), now, "America/New_York")).toBe("Tomorrow 23:30")
  })

  it("derives the localized label for both the current zone and supplied zones", () => {
    const currentZone = Intl.DateTimeFormat().resolvedOptions().timeZone
    expect(localTimeZoneLabel("en")).toBe(localTimeZoneLabel("en", currentZone))
    const shanghai = localTimeZoneLabel("zh", "Asia/Shanghai")
    expect(shanghai).toMatch(/中国/)
    expect(localTimeZoneLabel("zh", "Asia/Chongqing")).toBe(shanghai)
    expect(localTimeZoneLabel("en", "America/New_York")).not.toBe(localTimeZoneLabel("en", "Asia/Shanghai"))
  })

  it.each(["", "   "])("omits a timezone label when metadata is explicitly blank (%j)", (timeZone) => {
    expect(localTimeZoneLabel("en", timeZone)).toBe("")
  })

  it.each(["UTC+08:00", "Invalid/Zone"])("keeps a non-Intl zone label as text (%j)", (timeZone) => {
    expect(localTimeZoneLabel("en", ` ${timeZone} `)).toBe(timeZone)
  })
})

function metaWait(partial: Partial<Parameters<typeof scheduleMetaLine>[0]> = {}) {
  return { ...row({ every_s: 60 }), status: "active", next_run_at: "2026-09-21T06:00:00.000Z", ...partial }
}

describe("scheduleMetaLine", () => {
  const now = Date.parse("2026-09-21T05:00:00.000Z")
  const tr = translate("en")

  it("puts the clock ahead of the cadence in the conversation rail", () => {
    expect(scheduleMetaLine(metaWait(), tr, now)).toMatch(/^Today .+ · Every 1 minute$/)
    expect(scheduleMetaLine(metaWait({ every_s: 45 }), tr, now)).toMatch(/^Today .+ · Every 45 seconds$/)
    const tomorrow = new Date(now)
    tomorrow.setDate(tomorrow.getDate() + 1)
    expect(
      scheduleMetaLine(metaWait({ next_run_at: tomorrow.toISOString() }), tr, now),
    ).toMatch(/^Tomorrow .+ · Every 1 minute$/)
    expect(
      scheduleMetaLine(
        metaWait({ every_s: 0, delay_s: 120, next_run_at: "2026-09-21T04:00:00.000Z" }),
        tr,
        now,
      ),
    ).toBe("Next run now · In 2 minutes")
    expect(
      scheduleMetaLine(metaWait({ every_s: 0, delay_s: 0, cron: "0 * * * *" }), tr, now),
    ).toMatch(/^Today .+ · 0 \* \* \* \*$/)
    expect(scheduleMetaLine(metaWait({ next_run_at: "" }), tr, now)).toBe("Every 1 minute")
    expect(JSON.stringify(scheduleMetaLine(metaWait(), tr, now))).not.toMatch(/CI|deploy|GitHub/)
  })

  it.each([
    ["paused", "Paused"],
    ["done", "Done"],
    ["cancelled", "Cancelled"],
  ])("shows %s instead of an expired next run", (status, label) => {
    expect(
      scheduleMetaLine(
        metaWait({ status, next_run_at: "2026-09-21T04:00:00.000Z" }),
        tr,
        now,
      ),
    ).toBe(`${label} · Every 1 minute`)
    expect(
      scheduleMetaLine(metaWait({ status, next_run_at: "", every_s: 0 }), tr, now),
    ).toBe(label)
  })
})
