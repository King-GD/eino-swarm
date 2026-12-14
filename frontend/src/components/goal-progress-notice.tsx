import { Circle, CircleCheck } from "lucide-react"
import type { GoalProgress } from "../lib/goal-progress"

type Label = "goal.checklist" | "goal.nextStep" | "goal.clipped" | "goal.met" | "goal.pending"

export function GoalProgressNotice({ progress, t }: {
  progress: GoalProgress
  t: (key: Label, vars?: Record<string, string | number>) => string
}) {
  const label = t("goal.checklist", { passed: progress.passed, total: progress.total })
  return (
    <section data-testid="goal-progress" className="my-1 min-w-0 rounded-lg border border-border bg-muted/20 px-3 py-2 text-xs leading-relaxed text-muted-foreground">
      {progress.clipped ? (
        <p>{label} · {t("goal.clipped")}</p>
      ) : (
        <details>
          <summary className="w-fit cursor-pointer font-medium text-foreground">{label}</summary>
          <ul className="mt-2 space-y-2">
            {progress.items.map((item, index) => (
              <li key={index} className="flex min-w-0 items-start gap-2">
                {item.done
                  ? <CircleCheck aria-label={t("goal.met")} className="mt-0.5 shrink-0 text-emerald-600 dark:text-emerald-400" size={14} />
                  : <Circle aria-label={t("goal.pending")} className="mt-0.5 shrink-0" size={14} />}
                <div className="min-w-0 flex-1 [overflow-wrap:anywhere]">
                  <span className="text-foreground">{item.criterion}</span>
                  {item.expected !== undefined && <span className="ml-2 whitespace-nowrap tabular-nums">{item.observed} / {item.at_least && "≥"}{item.expected}</span>}
                  {item.evidence && <p className="mt-0.5 whitespace-pre-wrap">{item.evidence}</p>}
                </div>
              </li>
            ))}
          </ul>
        </details>
      )}
      {progress.nextStep && <p className="mt-1 [overflow-wrap:anywhere]"><span className="font-medium">{t("goal.nextStep")}</span> · {progress.nextStep}</p>}
    </section>
  )
}
