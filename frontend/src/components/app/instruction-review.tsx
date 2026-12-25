import { useState } from "react"
import type { InstructionDecision, InstructionProposal, InstructionVersion, instructionsEn } from "../../lib/project-instructions"

type Props = {
  t: (key: keyof typeof instructionsEn) => string
  project: { instruction_proposal?: InstructionProposal; instruction_revision?: number; system_prompt: string }
  disabled: boolean
  dirty: boolean
  load: (revision: number) => Promise<InstructionVersion>
  decide: (decision: InstructionDecision) => void
}

const action = "rounded-md bg-primary px-3 py-2 font-medium text-primary-foreground disabled:opacity-50"
const secondary = "rounded-md border border-border px-3 py-2 font-medium disabled:opacity-50"

export function InstructionReview({ project, t, disabled, dirty, load, decide }: Props) {
  const [version, setVersion] = useState<InstructionVersion>()
  const [loading, setLoading] = useState(false)
  const [failed, setFailed] = useState(false)
  const revision = project.instruction_revision ?? 0
  const proposal = project.instruction_proposal
  if (!proposal && !revision) return null

  async function preview(index: number) {
    setVersion(undefined)
    setFailed(false)
    if (index < 0) return
    setLoading(true)
    try {
      const result = await load(index)
      if (result.revision !== index) throw new Error()
      setVersion(result)
    } catch {
      setFailed(true)
    } finally {
      setLoading(false)
    }
  }

  const body = (text: string) => <div className="max-h-48 overflow-y-auto whitespace-pre-wrap break-words rounded-md border border-border bg-background p-2 text-sm" dir="auto">
    {text || <strong className="text-destructive">{t("instructions.empty")}</strong>}
  </div>
  const locked = disabled || dirty
  return <div className="grid min-w-0 gap-2 text-xs">
    {proposal && <section className="grid min-w-0 gap-2 rounded-lg border border-primary/40 bg-muted/30 p-3">
      <strong>{t("instructions.proposal")}</strong>
      <time className="text-muted-foreground">{new Date(proposal.created_at).toLocaleString()}</time>
      {body(proposal.text)}
      <p className="text-muted-foreground">{t("instructions.replace")}</p>
      <div className="flex flex-wrap justify-end gap-2">
        <button type="button" className={secondary} disabled={locked}
          onClick={() => decide({ action: "reject", revision, proposal_id: proposal.id })}>{t("instructions.reject")}</button>
        <button type="button" className={action} disabled={locked}
          onClick={() => decide({ action: "approve", revision, proposal_id: proposal.id })}>{t("instructions.approve")}</button>
      </div>
    </section>}
    {revision > 0 && <div className="grid min-w-0 gap-2">
      <label className="flex items-center gap-2 font-medium">{t("instructions.history")}
        <select className="rounded-md border border-border bg-background px-2 py-1" disabled={loading || disabled}
          value={version?.revision ?? -1} onChange={(e) => void preview(Number(e.target.value))}>
          <option value={-1}>—</option>
          {Array.from({ length: revision }, (_, i) => <option key={i} value={revision - i - 1}>v{revision - i}</option>)}
        </select>
      </label>
      {failed && <p role="alert" className="text-destructive">{t("instructions.error")}</p>}
      {version && <>
        <time className="text-muted-foreground">{t("instructions.archived")} {new Date(version.archived_at).toLocaleString()}</time>
        {body(version.text)}
        <p className="text-muted-foreground">{t("instructions.replace")}</p>
        <button className={secondary + " justify-self-end"} type="button" disabled={locked || version.text === project.system_prompt}
          onClick={() => decide({ action: "restore", revision, restore: version.revision })}>{t("instructions.restore")}</button>
      </>}
    </div>}
    {dirty && (version || proposal) && <p className="text-muted-foreground">{t("instructions.dirty")}</p>}
  </div>
}
