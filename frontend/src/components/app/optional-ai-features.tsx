import { ChevronDown, Sparkles } from "lucide-react"
import { useId, useState, type ReactNode } from "react"
import { Button } from "@/components/ui/button"
import { Switch } from "@/components/ui/switch"
import { policyAllows } from "@/lib/model-policy"
import type { Settings } from "@/lib/types"
import { useT } from "@/lib/use-t"
import { useApp } from "@/store/app"
import { FunctionalModelField } from "./functional-models"
import { settingsMatch, SettingsSection } from "./settings-field"
import { editableSpeech, SpeechSettings, speechFeatureEnabled, speechReadyOrUnsettled, speechSettingsSearch, speechVoiceLabels } from "./settings-speech"

type Props = {
  settings: Settings
  onChange: (settings: Settings) => void
  onFlush: () => Promise<void>
  query: string
}

export function OptionalAIFeatures({ settings, onChange, onFlush, query }: Props) {
  const t = useT()
  const snapshot = useApp(state => state.meta?.speech)
  const mode = useApp(state => state.meta?.product_mode)
  const configured = useApp(state => state.meta?.configured)
  const { swarm, model_policy: policy } = settings
  const gateway = (policy?.mode ?? (mode === "fofa" ? "gateway" : "local")) === "gateway"
  const speech = editableSpeech(settings, mode === "local" && !policy)
  const update = (patch: Partial<Settings["swarm"]>) => onChange({ ...settings, swarm: { ...swarm, ...patch } })
  const title = swarm.auto_title !== false
  const prediction = swarm.composer_predictions !== false
  const graph = swarm.graph !== false
  const translation = swarm.selection_translation !== false
  return <SettingsSection icon={<Sparkles aria-hidden="true" />} title={t("aiFeatures.title")}>
    <FeatureSwitch query={query} label={t("settings.swarm.autoTitle")}
      description={t("aiFeatures.titleHint")} note={gateway ? t("aiFeatures.gatewayNamingModel") : undefined}
      enabled={title} ready={configured !== false} onChange={auto_title => update({ auto_title })} />
    <FeatureSwitch query={query} label={t("settings.swarm.predictions")} description={t("aiFeatures.predictionHint")}
      enabled={prediction} ready={configured !== false} onChange={composer_predictions => update({ composer_predictions })}>
      {!policy?.configurable && <FunctionalModelField role="conversation" prediction settings={settings} onChange={onChange} />}
    </FeatureSwitch>
    <FeatureSwitch query={query} label={t("aiFeatures.graph")} description={t("aiFeatures.graphHint")}
      enabled={graph} onChange={graph => update({ graph })} />
    <FeatureSwitch query={query} label={t("modelPolicy.translation")} description={t("aiFeatures.translationHint")}
      enabled={translation} ready={configured !== false && policyAllows(policy, "translation")}
      onChange={selection_translation => update({ selection_translation })}>
      {!policy?.configurable && <FunctionalModelField role="translation" settings={settings} onChange={onChange} />}
    </FeatureSwitch>
    {(["input", "output"] as const).map(kind => {
      const role = kind === "input" ? "transcription" : "speech"
      const enabled = speechFeatureEnabled(speech[kind], gateway, snapshot?.[kind])
      const search = kind === "input" ? speechSettingsSearch : [speechSettingsSearch, ...speechVoiceLabels.map(label => t(label))].join(" ")
      return <SpeechFeature key={kind} query={query} label={t(kind === "input" ? "speech.input" : "speech.output")}
        description={t(kind === "input" ? "aiFeatures.inputHint" : "aiFeatures.outputHint")}
        enabled={enabled} ready={speechReadyOrUnsettled(snapshot?.[kind], gateway)} search={search}
        onChange={checked => onChange({ ...settings, speech: {
          ...speech, [kind]: { ...speech[kind], enabled: checked, gateway_disabled: !checked },
        } })}>
        <SpeechSettings inline settings={settings} onChange={onChange} onFlush={onFlush} kind={kind}
          modelPicker={<FunctionalModelField role={role} settings={settings} onChange={onChange} />} />
      </SpeechFeature>
    })}
  </SettingsSection>
}

function FeatureSwitch({ label, description, note, enabled, ready = true, onChange, query, children }: {
  label: string
  description: string
  note?: string
  enabled: boolean
  ready?: boolean
  onChange: (enabled: boolean) => void
  query: string
  children?: ReactNode
}) {
  const t = useT()
  const status = t(!enabled ? "aiFeatures.off" : ready ? "aiFeatures.on" : "aiFeatures.pending")
  if (!settingsMatch(query, label, description, note, status)) return null
  return (
    <div data-settings-row="" className="settings-feature" role="group" aria-label={label}>
      <div className="flex items-center justify-between gap-5">
        <div className="min-w-0">
          <p className="font-medium">{label}</p>
          <p className="text-muted-foreground">{description}</p>
          {enabled && note ? <p className="text-muted-foreground">{note}</p> : null}
          {enabled && !ready ? <p role="status" className="text-warning">{status}</p> : null}
        </div>
        <Switch aria-label={label} checked={enabled} onCheckedChange={onChange} />
      </div>
      {enabled && children ? <div className="settings-feature-model">{children}</div> : null}
    </div>
  )
}

function SpeechFeature({ label, description, enabled, ready, query, search, onChange, children }: {
  label: string
  description: string
  enabled: boolean
  ready: boolean
  query: string
  search: string
  onChange: (checked: boolean) => void
  children: ReactNode
}) {
  const t = useT()
  const id = useId()
  const [expanded, setExpanded] = useState(false)
  const status = t(!enabled ? "aiFeatures.off" : ready ? "aiFeatures.on" : "aiFeatures.pending")
  if (!settingsMatch(query, label, description, status, search)) return null
  return <div data-settings-row="" className="settings-feature" role="group" aria-label={label}>
    <div className="flex items-center justify-between gap-3">
      <div className="min-w-0 flex-1">
        <p className="font-medium">{label}</p>
        <p className="text-muted-foreground">{description}</p>
        {enabled && !ready ? <p className="text-warning" role="status">{status}</p> : null}
      </div>
      {enabled ? <Button type="button" variant="ghost" size="sm" aria-expanded={expanded} aria-controls={id}
        aria-label={t("aiFeatures.configureFeature", { feature: label })} onClick={() => setExpanded(value => !value)}>
        {expanded ? t("aiFeatures.hideSettings") : t("aiFeatures.configure")}
        <ChevronDown aria-hidden="true" className={expanded ? "rotate-180" : undefined} />
      </Button> : null}
      <Switch aria-label={label} checked={enabled} onCheckedChange={checked => {
        setExpanded(checked)
        onChange(checked)
      }} />
    </div>
    {enabled ? <div id={id} hidden={!expanded} className="settings-speech-inline">
      {expanded ? children : null}
    </div> : null}
  </div>
}
