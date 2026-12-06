export interface GoalVerificationProgress {
  state: "pending" | "failed" | "passed" | "stale"
  exit_code?: number
}

export function parseGoalVerificationProgress(value: unknown): GoalVerificationProgress | null | undefined {
  if (value === null) return null
  if (typeof value !== "object" || !value) return
  const { state, exit_code } = value as Record<string, unknown>
  if (state === "pending" || state === "passed" || state === "stale") return { state }
  if (state === "failed") {
    return typeof exit_code === "number" && Number.isSafeInteger(exit_code) ? { state, exit_code } : { state }
  }
}

export function goalVerificationMessage(progress?: GoalVerificationProgress | null) {
  switch (progress?.state) {
    case "pending": return { key: "goal.verificationWaiting" } as const
    case "failed":
      return typeof progress.exit_code === "number" && Number.isSafeInteger(progress.exit_code)
        ? { key: "goal.verificationFailedExit", values: { exit: progress.exit_code } } as const
        : { key: "goal.verificationFailed" } as const
    case "passed": return { key: "goal.verificationPassed" } as const
    case "stale": return { key: "goal.verificationStale" } as const
  }
}
