import { Badge } from "@/components/ui/badge"
import { formatChars, skillIsStale, skillLastViewed } from "@/lib/skill-usage"
import type { SkillInfo } from "@/lib/types"
import { useT } from "@/lib/use-t"

import { memoryDate } from "./memory-order"

export function SkillUsage({ skill, staleDays }: { skill: SkillInfo; staleDays?: number }) {
  const t = useT()
  const lastViewed = skillLastViewed(skill)
  const updated = memoryDate(skill.updated_at)
  const locale = t.locale === "zh" ? "zh-CN" : "en-US"
  return (
    <div data-testid="skill-usage" className="flex flex-wrap items-center gap-2 px-2 pb-1.5 text-xs text-muted-foreground">
      <span>{t(skill.views === 1 ? "skill.view" : "skill.views", { n: skill.views ?? 0 })}</span>
      {lastViewed === undefined ? (
        <span>{t("skill.neverViewed")}</span>
      ) : (
        <time dateTime={skill.last_viewed_at}>
          {t("skill.lastViewed", { when: new Date(lastViewed).toLocaleString(locale) })}
        </time>
      )}
      {updated ? <time dateTime={skill.updated_at}>{t("skill.updated", { when: updated.toLocaleString(locale) })}</time> : null}
      {skill.index_chars !== undefined ? (
        <span data-testid="skill-cost">
          {t("skill.cost", { index: formatChars(skill.index_chars), body: formatChars(skill.body_chars) })}
        </span>
      ) : null}
      {skillIsStale(skill, staleDays) ? (
        <Badge variant="warning">{t("skill.stale")}</Badge>
      ) : null}
    </div>
  )
}
