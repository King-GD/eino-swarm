export function emptyPredictionDraft(text: string, quoteCount: number, fileCount: number): boolean {
  return text === "" && quoteCount === 0 && fileCount === 0
}

export const predictionResetKinds: ReadonlySet<string> = new Set([
  "user_message",
  "goal_continued",
  "plan_implemented",
  "schedule_fired",
  "resumed",
  "failure_continued",
  "restart_resumed",
  "compacted",
])
