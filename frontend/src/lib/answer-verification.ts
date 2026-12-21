// Desktop and paired phones project the same closed receipts. Never interpolate
// an upstream message, a candidate or an unknown detail into a notice.
export const blockedDetails = ["security_guard", "forbidden", "content_filter"] as const
type BlockedDetail = typeof blockedDetails[number]
export type VerificationDetail = BlockedDetail | "unavailable" | "attempts"

export function verificationDetail(value: unknown): VerificationDetail | undefined {
  if (value === "unavailable" || value === "attempts") return value
  return blockedDetails.find((detail) => detail === value)
}

export function isBlockedVerificationDetail(detail?: VerificationDetail): detail is BlockedDetail {
  return detail !== undefined && blockedDetails.some((item) => item === detail)
}

export const verificationEn = {
  "verification.deferred": "Answer verification was deferred.",
  "verification.security_guard": "This reply couldn’t be sent due to safety restrictions.",
  "verification.forbidden": "This reply couldn’t be sent due to safety restrictions.",
  "verification.content_filter": "This reply couldn’t be sent due to safety restrictions.",
  "verification.unavailable": "Answer verification was deferred after repeated request failures.",
  "verification.attempts": "Answer verification was deferred after several unsuccessful attempts.",
  "verification.ask": "{reason} Continue this turn or stop?",
  "verification.continued": "{reason} Work resumed.",
  "verification.stopped": "{reason} This turn was stopped.",
  "notice.scheduleAnswerBlocked": "Verification was blocked. The answer was not published.",
  "backoff.classification_deferred.security_guard": "The upstream security policy blocked verification (HTTP 403). This answer will not be retried automatically.",
  "backoff.classification_deferred.forbidden": "The upstream service refused verification (HTTP 403). This answer will not be retried automatically.",
  "backoff.classification_deferred.content_filter": "The upstream content filter blocked verification. This answer will not be retried automatically.",
}

export const verificationZh: Record<keyof typeof verificationEn, string> = {
  "verification.deferred": "答复核对已暂缓。",
  "verification.security_guard": "这条答复因安全限制未能发出。",
  "verification.forbidden": "这条答复因安全限制未能发出。",
  "verification.content_filter": "这条答复因安全限制未能发出。",
  "verification.unavailable": "核对请求连续失败，答复核对已暂缓。",
  "verification.attempts": "多次核对未成功，答复核对已暂缓。",
  "verification.ask": "{reason}继续本轮，还是停止？",
  "verification.continued": "{reason}已继续本轮。",
  "verification.stopped": "{reason}本轮已停止。",
  "notice.scheduleAnswerBlocked": "核对被拦截，答复未发布。",
  "backoff.classification_deferred.security_guard": "上游安全策略拦截了核对请求（HTTP 403）。不会自动重试这份答复。",
  "backoff.classification_deferred.forbidden": "上游拒绝了核对请求（HTTP 403）。不会自动重试这份答复。",
  "backoff.classification_deferred.content_filter": "上游内容过滤阻止了答复核对。不会自动重试这份答复。",
}

export function verificationPauseText(
  t: (key: keyof typeof verificationEn, vars?: Record<string, string>) => string,
  pause: { pending: boolean; continued?: boolean; detail?: VerificationDetail },
): string {
  const reason = t(`verification.${pause.detail ?? "deferred"}`)
  return t(pause.pending ? "verification.ask" : pause.continued ? "verification.continued" : "verification.stopped", { reason })
}
