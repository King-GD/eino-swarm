import { Archive, Brain, ChevronRight, Gauge } from "lucide-react"
import { useState } from "react"

import { Disclosure } from "@/components/ui/collapsible"
import { Input } from "@/components/ui/input"
import { SelectItem } from "@/components/ui/select"
import { Switch } from "@/components/ui/switch"
import type { MemoryNotify, Settings } from "@/lib/types"
import { useT, type Translate } from "@/lib/use-t"

import {
  Field,
  SettingsChoice,
  SettingsPage,
  SettingsSection,
  settingsMatch,
} from "./settings-field"

const reviewFields = ["autoDream", "after", "reviewThinking", "reviewRounds"] as const
const archiveFields = ["notePruneInactiveDays", "notePruneMaxUses"] as const

export function memorySettingsSearch(t: Translate) {
  const fields = [
    "enabled", "advanced", "when", "autoReview", "relevantContext", ...reviewFields,
    "retention", "autoPruneNotes", ...archiveFields,
    "budget", "charLimit", "entryMax", "skillStaleDays", "skillsIndex",
  ] as const
  return ["remember review notes skills notifications budget 记忆 笔记", ...fields.map(key => t(`settings.memory.${key}`))].join(" ")
}

type MemoryPatch = (patch: Partial<Settings["memory"]>) => void

export function MemorySettings({
  settings,
  onChange,
  query = "",
}: {
  settings: Settings
  onChange: (s: Settings) => void
  query?: string
}) {
  const t = useT()
  const update: MemoryPatch = (patch) =>
    onChange({ ...settings, memory: { ...settings.memory, ...patch } })
  const memoryOn = settings.memory.enabled
  const search = settingsMatch(query, t("settings.memory.title"), t("settings.memory.enabled"), "remember")
    ? "" : query.trim()

  return (
    <SettingsPage title={t("settings.memory.title")}>
      <div className="flex flex-col gap-3">
        <SettingsSection>
          <Field
            label={t("settings.memory.enabled")}
            hint={t(memoryOn ? "settings.memory.enabledHint" : "settings.memory.disabledHint")}
          >
            <Switch checked={memoryOn} onCheckedChange={(enabled) => update({ enabled })} />
          </Field>
        </SettingsSection>
        {memoryOn && (
          <AdvancedMemorySettings key={search} settings={settings} update={update} search={search} />
        )}
      </div>
    </SettingsPage>
  )
}

function AdvancedMemorySettings({
  settings, update, search,
}: {
  settings: Settings
  update: MemoryPatch
  search: string
}) {
  const t = useT()
  const [open, setOpen] = useState(Boolean(search))
  const query = settingsMatch(search, t("settings.memory.advanced")) ? "" : search
  const reviewOn = settings.memory.auto_review
  const when = settingsMatch(query, t("settings.memory.when")) ? "" : query
  const retention = settingsMatch(query, t("settings.memory.retention")) ? "" : query
  const budget = settingsMatch(query, t("settings.memory.budget")) ? "" : query
  // A search for an unavailable option should still reach its prerequisite.
  const needsReview = !reviewOn && settingsMatch(query, "notifications", ...reviewFields.map(key => t(`settings.memory.${key}`)))
  const needsArchive = !settings.memory.auto_prune_notes && settingsMatch(query, ...archiveFields.map(key => t(`settings.memory.${key}`)))

  return (
    <Disclosure
      open={open}
      onOpenChange={setOpen}
      summaryClassName="w-fit py-2"
      summary={<>
        <ChevronRight aria-hidden className={open ? "size-4 rotate-90" : "size-4"} />
        {t("settings.memory.advanced")}
      </>}
    >
      <div className="flex flex-col gap-6 pt-3">
        <SettingsSection icon={<Brain aria-hidden="true" />} title={t("settings.memory.when")}>
          <Field
            query={needsReview ? "" : when}
            label={t("settings.memory.autoReview")}
            hint={t("settings.memory.autoReviewHint")}
          >
            <Switch
              checked={settings.memory.auto_review}
              onCheckedChange={(auto_review) => update({ auto_review })}
            />
          </Field>
          <Field query={when} label={t("settings.memory.relevantContext")} hint={t("settings.memory.relevantContextHint")}>
            <Switch checked={settings.memory.relevant_context === true}
              onCheckedChange={(relevant_context) => update({ relevant_context })} />
          </Field>
          {reviewOn ? (
            <>
              <Field
                query={when}
                label={t("settings.memory.autoDream")}
                hint={t("settings.memory.autoDreamHint")}
              >
                <Switch
                  checked={settings.memory.auto_dream === true}
                  onCheckedChange={(auto_dream) => update({ auto_dream })}
                />
              </Field>
              <SettingsChoice
                query={when}
                search={[t("settings.memory.after"), "notifications", "transcript"]}
                label={t("settings.memory.after")}
                hint={t("settings.memory.afterHint")}
                value={settings.memory.notifications || "on"}
                onValueChange={(notifications) =>
                  update({ notifications: notifications as MemoryNotify })
                }
              >
                <SelectItem value="on">{t("settings.memory.notifyOn")}</SelectItem>
                <SelectItem value="verbose">
                  {t("settings.memory.notifyVerbose")}
                </SelectItem>
                <SelectItem value="off">{t("settings.memory.notifyOff")}</SelectItem>
              </SettingsChoice>
            </>
          ) : null}
        </SettingsSection>

        <SettingsSection icon={<Archive aria-hidden="true" />} title={t("settings.memory.retention")}>
          <Field
            query={needsArchive ? "" : retention}
            label={t("settings.memory.autoPruneNotes")}
            hint={t("settings.memory.autoPruneNotesHint")}
          >
            <Switch
              checked={settings.memory.auto_prune_notes === true}
              onCheckedChange={(auto_prune_notes) => update({ auto_prune_notes })}
            />
          </Field>
          {settings.memory.auto_prune_notes ? (
            <>
              <Field
                query={retention}
                label={t("settings.memory.notePruneInactiveDays")}
                hint={t("settings.memory.notePruneInactiveDaysHint")}
              >
                <Input
                  type="number"
                  min={1}
                  step={1}
                  value={settings.memory.note_prune_inactive_days ?? ""}
                  onChange={(e) => update({ note_prune_inactive_days: Number(e.target.value) })}
                />
              </Field>
              <Field
                query={retention}
                label={t("settings.memory.notePruneMaxUses")}
                hint={t("settings.memory.notePruneMaxUsesHint")}
              >
                <Input
                  type="number"
                  min={0}
                  step={1}
                  value={settings.memory.note_prune_max_uses ?? ""}
                  onChange={(e) => update({ note_prune_max_uses: Number(e.target.value) })}
                />
              </Field>
            </>
          ) : null}
        </SettingsSection>

        <SettingsSection icon={<Gauge aria-hidden="true" />} title={t("settings.memory.budget")}>
          {reviewOn ? (
            <SettingsChoice
              query={budget}
              label={t("settings.memory.reviewThinking")}
              hint={t("settings.memory.reviewThinkingHint")}
              value={settings.memory.review_reasoning_effort || "default"}
              onValueChange={(effort) =>
                update({ review_reasoning_effort: effort === "default" ? "" : effort })
              }
            >
              <SelectItem value="default">{t("settings.memory.reviewThinkingDefault")}</SelectItem>
              <SelectItem value="inherit">{t("settings.memory.reviewThinkingInherit")}</SelectItem>
              <SelectItem value="none">{t("settings.memory.reviewThinkingNone")}</SelectItem>
              <SelectItem value="low">{t("settings.memory.reviewThinkingLow")}</SelectItem>
              <SelectItem value="medium">{t("settings.memory.reviewThinkingMedium")}</SelectItem>
              <SelectItem value="high">{t("settings.memory.reviewThinkingHigh")}</SelectItem>
            </SettingsChoice>
          ) : null}
          <Field
            query={budget}
            label={t("settings.memory.charLimit")}
            hint={t("settings.memory.charLimitHint")}
          >
            <Input
              type="number"
              min={200}
              value={settings.memory.char_limit}
              onChange={(e) => update({ char_limit: Number(e.target.value) })}
            />
          </Field>
          <Field
            query={budget}
            label={t("settings.memory.entryMax")}
            hint={t("settings.memory.entryMaxHint")}
          >
            <Input
              type="number"
              min={80}
              value={settings.memory.entry_max}
              onChange={(e) => update({ entry_max: Number(e.target.value) })}
            />
          </Field>
          {reviewOn ? (
            <Field
              query={budget}
              label={t("settings.memory.reviewRounds")}
              hint={t("settings.memory.reviewRoundsHint")}
            >
              <Input
                type="number"
                min={1}
                value={settings.memory.review_max_iterations}
                onChange={(e) =>
                  update({ review_max_iterations: Number(e.target.value) })
                }
              />
            </Field>
          ) : null}
          <Field
            query={budget}
            label={t("settings.memory.skillStaleDays")}
            hint={t("settings.memory.skillStaleDaysHint")}
          >
            <Input
              type="number"
              min={1}
              value={settings.memory.skill_stale_days ?? ""}
              onChange={(e) => update({ skill_stale_days: Number(e.target.value) })}
            />
          </Field>
          <Field
            query={budget}
            label={t("settings.memory.skillsIndex")}
            hint={t("settings.memory.skillsIndexHint")}
          >
            <Input
              type="number"
              min={1}
              value={settings.memory.skills_index_max}
              onChange={(e) =>
                update({ skills_index_max: Number(e.target.value) })
              }
            />
          </Field>
        </SettingsSection>
      </div>
    </Disclosure>
  )
}
