import { scheduledResultNotice } from "./scheduled-result-notice"
import { goalEn } from "./messages-goal"
import { en } from "./messages-en"
import { zh } from "./messages-zh"
import { firstByteTimeoutDuration, streamIdleTimeoutDuration } from "./model-timeouts"

export type Locale = "en" | "zh"
export type LocalePref = "system" | Locale
export type MessageKey = keyof typeof en
export type Vars = Record<string, string | number>

export const LOCALE_KEY = "zwai.locale"

const catalogs: Record<Locale, Record<MessageKey, string>> = { en, zh }

const NOTICE_EXACT: Record<string, MessageKey> = {
  "stopped before collecting worker results": "transcript.collectionStopped",
  "Stop requested by the user.": "notice.userStopRequested",
  "Preparing task handoff before restarting.": "notice.restartPreparing",
  "Task handoff saved; waiting for the replacement engine.": "notice.restartReady",
  "Saved task progress restored; continuing.": "notice.restartResumed",
  "Standing objective set.": "notice.goalSet",
  "Standing objective cleared.": "notice.goalCleared",
  [goalEn["notice.goalModelExhausted"]]: "notice.goalModelExhausted",
  [goalEn["notice.goalUnchanged"]]: "notice.goalUnchanged",
  [goalEn["notice.goalProgressUnavailable"]]: "notice.goalProgressUnavailable",
  "Standing objective completed.": "notice.goalCompleted",
  "Continuing the standing objective.": "notice.goalContinued",
  "Stopped auto-continuing: the standing objective is still open.":
    "notice.goalCapped",
  "Stopped auto-continuing: the standing objective is still open. Press Start on the goal to keep going.":
    "notice.goalCapped",
  "Stopped auto-continuing: consecutive schedule claims could not be verified. Press Start on the goal to keep going.":
    "notice.goalScheduleClaimCapped",
  "Stopped auto-continuing: the last continuation made no progress.":
    "notice.goalIdle",
  "Stopped auto-continuing: the last continuation made no progress. Press Start on the goal to keep going.":
    "notice.goalIdle",
  "Standing objective paused.": "notice.goalPaused",
  "Standing objective paused. Press Start on the goal to keep going.":
    "notice.goalPaused",
  "Standing objective blocked: progress needs you or an external change.":
    "notice.goalBlocked",
  "Retrying after a model error.": "notice.modelRetry",
  "Continuing from the failed step.": "notice.failureContinued",
  "Waiting before retrying the model request.": "notice.modelBackoffUnknown",
  "Waiting to check the unpublished answer again.": "notice.scheduleAnswerBackoffUnknown",
  "Verification was blocked. The answer was not published.": "notice.scheduleAnswerBlocked",
  "Answer verification was deferred. The unpublished answer is retained.": "notice.scheduleAnswerDeferred",
  "The verification response was invalid. The unpublished answer is retained.": "notice.scheduleAnswerDeferredInvalid",
  "The verification request failed. The unpublished answer is retained.": "notice.scheduleAnswerDeferredUnavailable",
  "The model returned a tool call that was not valid JSON. Retrying.":
    "notice.modelRetryToolJSON",
  "The model service is rate limiting requests. Retrying.":
    "notice.modelRetryRateLimited",
  "The model service is unavailable. Retrying.": "notice.modelRetryUnavailable",
  "The model service returned a response that could not be decoded. Retrying.": "notice.modelRetryResponse",
  "the model service returned a response that could not be decoded": "notice.modelServiceResponse",
  "The connection to the model service dropped. Retrying.":
    "notice.modelRetryTransport",
  "Model response read timed out. Retrying.": "notice.modelRetryReadTimeout",
  "The model service stopped sending data. Retrying.": "notice.modelRetryIdle",
  "Checking the schedule before reporting it as arranged.": "notice.scheduleClaimCheck",
  "The previous answer contained an unverified schedule claim. One correction was requested.": "notice.scheduleClaimCheck",
  "Collecting delegated work before completing this turn.": "notice.workerCollection",
  "the model request failed because a tool call was not valid JSON":
    "notice.invalidToolJSON",
  "the model returned a tool call that was not valid JSON":
    "notice.invalidToolJSON",
  "the model service is rate limiting requests": "notice.modelServiceRateLimited",
  "the model service is unavailable": "notice.modelServiceUnavailable",
  "the connection to the model service dropped": "notice.modelServiceTransport",
  "model response read timed out": "notice.modelServiceReadTimeout",
  "the model service returned an incomplete response without giving a reason": "notice.modelServiceIncompleteNoReason",
  "a hosted tool did not finish before its deadline": "notice.hostedToolTimeout",
  "responses did not complete: upstream did not provide a reason": "notice.modelServiceIncompleteNoReason",
  "the model service stopped the response because of content filtering": "notice.modelServiceContentFiltered",
  "responses did not complete: content_filter": "notice.modelServiceContentFiltered",
  "the model service returned an incomplete response": "notice.modelServiceIncomplete",
  "responses did not complete: upstream provided an unrecognized reason": "notice.modelServiceIncomplete",
  "responses did not complete: max_messages": "notice.modelServiceIncomplete",
  "responses did not complete: steered": "notice.modelServiceIncomplete",
  "The prompt exceeds the model window. Compressing and trying once.":
    "notice.contextOverflowRetry",
  "the prompt plus the requested output exceeds this model's context window; automatic compact could not free enough space. Lower Max completion tokens in Settings → Swarm, or shorten the request, then retry":
    "notice.contextOverflow",
  "the prompt plus the requested output exceeds this model's context window; automatic compact could not free enough space. Lower Max completion tokens in Settings → Swarm, or shorten the request, then retry. The scheduled check is paused":
    "notice.contextOverflowPaused",
  "Continuing the scheduled check.": "notice.scheduleContinue",
  "The model printed a tool call as text. The call did not run. Requesting a correction.": "notice.scheduledToolProseRetry",
  "the model printed a tool call as text again, so that call did not run": "notice.scheduledToolProseFailed",
  "Standing objective updated.": "notice.goalEdited",
  "Resuming the standing objective.": "notice.goalResumed",
  "Work session ended after the time cap.": "notice.goalSessionTime",
  "Work session ended after the tool-round cap.": "notice.goalSessionIters",
  "Work session ended.": "notice.goalSession",
  "Planning.": "notice.planning",
  "Plan updated.": "notice.planUpdated",
  "The human accepted the plan. Execute it.": "notice.planImplemented",
  "Left planning.": "notice.planCancelled",
  "Earlier turns were folded into a briefing. The transcript is unchanged.":
    "notice.compacted",
  "Compressing conversation context…": "notice.compressing",
  "Context compressed. The transcript is unchanged.":
    "notice.autoCompactedPlain",
  "Review finished — nothing new to keep.": "notice.reviewQuiet",
  "Review finished.": "notice.reviewDone",
  "Memory updated.": "notice.memoryUpdated",
  "Saved to the skill library.": "notice.libraryUpdated",
  "A wait is armed.": "notice.scheduleArmed",
  "A wait was cancelled.": "notice.scheduleCancelled",
  "Scheduled check.": "notice.scheduleFired",
}

const REVIEW_FAIL_PREFIX = "Memory review failed: "
const LIBRARY_PREFIX = "Saved to the skill library: "
// Stored worker receipts include Eino's transport wrapper around known Responses errors.
const WORKER_RESPONSES_INCOMPLETE =
  /^(?:\[(?:NodeRunError|GraphRunError)\] )*(?:failed to receive stream chunk: )?(responses did not complete: [^\r\n]+)(?:\r?\n(?:-{2,}\r?\n)?node path: \[[^\]\r\n]*\])?$/
const AUTO_COMPACT_RE =
  /^Context compressed \((\d+) → (\d+) tokens\)\. The transcript is unchanged\.$/

/** Chrome preference: a pinned language, or follow the browser. Junk becomes
 *  system so a hand-edited config cannot blank the UI. */
export function normalizeLocalePref(value: string | undefined | null): LocalePref {
  switch ((value ?? "").trim().toLowerCase()) {
    case "en":
      return "en"
    case "zh":
      return "zh"
    default:
      return "system"
  }
}

/** Which dictionary to paint. `system` is Chinese only when the browser
 *  language is zh*; everything else is English so a French install is not a
 *  surprise half-translation. */
export function resolveLocale(
  pref: LocalePref,
  language = systemLanguage(),
): Locale {
  if (pref === "en" || pref === "zh") return pref
  return language.toLowerCase().startsWith("zh") ? "zh" : "en"
}

export function systemLanguage(): string {
  if (typeof navigator === "undefined") return "en"
  return navigator.language || "en"
}

export function readLocalePref(): LocalePref {
  try {
    return normalizeLocalePref(localStorage.getItem(LOCALE_KEY))
  } catch {
    return "system"
  }
}

export function writeLocalePref(pref: LocalePref): void {
  try {
    localStorage.setItem(LOCALE_KEY, pref)
  } catch {
    // A preference is not worth failing to start over.
  }
}

export function htmlLang(locale: Locale): string {
  return locale === "zh" ? "zh-CN" : "en"
}

export function applyLocale(pref: LocalePref): Locale {
  const locale = resolveLocale(pref)
  if (typeof document !== "undefined") {
    document.documentElement.lang = htmlLang(locale)
  }
  return locale
}

export function t(locale: Locale, key: MessageKey, vars?: Vars): string {
  let out = catalogs[locale][key] || en[key]
  if (!vars) return out
  for (const [name, value] of Object.entries(vars)) {
    out = out.replaceAll(`{${name}}`, () => String(value))
  }
  return out
}

/** Resolve only registered tool IDs. External tools keep their published names. */
export function toolDisplayName(name: string, locale: Locale): string {
  const key = `tool.name.${name}`
  return Object.hasOwn(en, key) ? t(locale, key as MessageKey) : name
}

/** Transcript chrome the reducer still emits in English. Model text and
 *  unknown notices pass through so a translation table cannot swallow them. */
export function localizeNotice(text: string, locale: Locale): string {
  const result = scheduledResultNotice(text)
  if (result) return t(locale, result.key, result.vars)
  const scheduleFailure = /^schedule_claim_unverified: the claimed future check could not be verified; no unverified answer was published \(([a-z_]+)\)$/.exec(text)
  if (scheduleFailure?.[1] === "decision_model_unavailable") return t(locale, "notice.scheduleAnswerDecisionUnavailable")
  if (scheduleFailure) return t(locale, "notice.scheduleClaimFailed", { code: scheduleFailure[1] })
  const backoff = /^Waiting (\d+)s before retrying the model request\.$/.exec(text)
  if (backoff) return t(locale, "notice.modelBackoff", { seconds: backoff[1] })
  const answerBackoff = /^Waiting (\d+)s before checking the unpublished answer again\.$/.exec(text)
  if (answerBackoff) return t(locale, "notice.scheduleAnswerBackoff", { seconds: answerBackoff[1] })
  const firstByteWait = firstByteTimeoutDuration(text)
  if (firstByteWait) return t(locale, "notice.firstByteTimeout", { duration: firstByteWait })
  const idleWait = streamIdleTimeoutDuration(text)
  if (idleWait) return t(locale, "notice.streamIdleTimeout", { duration: idleWait })
  const peer = /^Peer task ([^:]*): ([\s\S]*)$/.exec(text)
  if (peer) return t(locale, "notice.peerTask", { id: peer[1], text: peer[2] })
  const workerResponse = WORKER_RESPONSES_INCOMPLETE.exec(text)?.[1]
  const key = NOTICE_EXACT[workerResponse ?? text]
  if (key) return t(locale, key)
  if (text.startsWith(REVIEW_FAIL_PREFIX)) {
    return t(locale, "notice.reviewFailed", {
      err: text.slice(REVIEW_FAIL_PREFIX.length),
    })
  }
  if (text.startsWith(LIBRARY_PREFIX)) {
    return t(locale, "notice.libraryDetail", {
      detail: text.slice(LIBRARY_PREFIX.length).replace(/\.$/, ""),
    })
  }
  const auto = AUTO_COMPACT_RE.exec(text)
  if (auto) {
    return t(locale, "notice.autoCompacted", {
      before: auto[1],
      after: auto[2],
    })
  }
  return text
}

export function annotationLabelFor(count: number, locale: Locale): string {
  if (count <= 0) return ""
  if (count === 1) return t(locale, "quote.chipOne")
  return t(locale, "quote.chipMany", { n: count })
}

export function findCountLabelFor(
  index: number,
  total: number,
  query: string,
  locale: Locale,
): string {
  if (!query.trim()) return ""
  if (total <= 0) return t(locale, "find.none")
  return t(locale, "find.count", { current: index + 1, total })
}

export function contextHintFor(chars: number, budget: number, locale: Locale): string | undefined {
  if (!(budget > 0) || !(chars >= 0)) return undefined
  const pct = Math.max(0, Math.round((100 * chars) / budget))
  return t(locale, "slash.full", { pct })
}

const DAY_KEYS = {
  today: "time.today",
  yesterday: "time.yesterday",
  week: "time.week",
  month: "time.month",
  earlier: "time.earlier",
} as const satisfies Record<string, MessageKey>

export function dayLabel(
  key: keyof typeof DAY_KEYS,
  locale: Locale,
): string {
  return t(locale, DAY_KEYS[key])
}
