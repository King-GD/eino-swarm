export const scheduledResultEn = {
  "notice.scheduledResultUnavailable": "The check could not read its execution records. The reply was withheld.",
  "notice.scheduledPreamble": "The assistant announced what it would do but gave no result.",
  "notice.scheduledPreambleCount": "The assistant announced work but gave no result. The check pauses after {limit} incomplete replies in a row ({count} so far).",
  "notice.scheduledPreamblePaused": "This check was paused after {count} consecutive replies announced work without a result. Review the task or model, then resume the schedule.",
  "notice.scheduledPreambleStorage": "The assistant announced work without a result. The count could not be saved. Check the schedule before it runs again.",
}

export const scheduledResultZh: Record<keyof typeof scheduledResultEn, string> = {
  "notice.scheduledResultUnavailable": "无法读取本次检查的执行记录，答复未发布。",
  "notice.scheduledPreamble": "助手只说明了要做什么，未给出检查结果。",
  "notice.scheduledPreambleCount": "助手只说明了要做什么，未给出检查结果。已连续发生 {count} 次，达到 {limit} 次会自动暂停这项计划。",
  "notice.scheduledPreamblePaused": "助手连续 {count} 次只预告要做什么，未给出检查结果。已暂停这项计划，请检查任务说明或模型设置后再恢复。",
  "notice.scheduledPreambleStorage": "助手只说明了要做什么，未给出检查结果。连续次数保存失败，请在下次执行前检查计划状态。",
}

// Translate only the engine's exact error formats. Unknown diagnostics
// remain readable, including any extra storage or transport detail.
const prefix = "scheduled_preamble_only: The scheduled response only announced work and gave no result."

export function scheduledResultNotice(text: string): {
  key: keyof typeof scheduledResultEn
  vars?: Record<string, string>
} | undefined {
  if (text === `scheduled_result_unavailable: ${scheduledResultEn["notice.scheduledResultUnavailable"]}`) {
    return { key: "notice.scheduledResultUnavailable" }
  }
  if (!text.startsWith(prefix)) return
  const suffix = text.slice(prefix.length)
  if (!suffix) return { key: "notice.scheduledPreamble" }
  const count = /^ Consecutive incomplete replies: (\d+) of (\d+) before automatic pause\.$/.exec(suffix)
  if (count) return { key: "notice.scheduledPreambleCount", vars: { count: count[1], limit: count[2] } }
  const paused = /^ This recurring check is paused after (\d+) consecutive incomplete replies\. Review the task or model and resume the schedule\.$/.exec(suffix)
  if (paused) return { key: "notice.scheduledPreamblePaused", vars: { count: paused[1] } }
  if (suffix === " The failure count could not be saved. Check the schedule before it runs again.") {
    return { key: "notice.scheduledPreambleStorage" }
  }
}
