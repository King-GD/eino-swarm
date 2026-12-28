import { en, type MessageKey } from "./messages-en"
import { zh } from "./messages-zh"

export type Locale = "en" | "zh"

const catalogs: Record<Locale, Record<MessageKey, string>> = { en, zh }

const LOCALE_KEY = "zwai.phone.locale"

export function resolveLocale(language = systemLanguage()): Locale {
  return language.toLowerCase().startsWith("zh") ? "zh" : "en"
}

export function systemLanguage(): string {
  if (typeof navigator === "undefined") return "en"
  return navigator.language || "en"
}

function storageGet(key: string): string | null {
  try {
    if (typeof localStorage === "undefined" || typeof localStorage.getItem !== "function") {
      return null
    }
    return localStorage.getItem(key)
  } catch {
    return null
  }
}

function storageSet(key: string, value: string) {
  try {
    if (typeof localStorage === "undefined" || typeof localStorage.setItem !== "function") {
      return false
    }
    localStorage.setItem(key, value)
    return true
  } catch {
    return false
  }
}

function readStored(): Locale | undefined {
  const v = storageGet(LOCALE_KEY)
  if (v === "en" || v === "zh") return v
  return undefined
}

let current: Locale = readStored() ?? resolveLocale()
const localeListeners = new Set<() => void>()

export function setLocale(next: Locale) {
  if (!storageSet(LOCALE_KEY, next)) return false
  current = next
  for (const listener of localeListeners) listener()
  return true
}

export function getLocale(): Locale {
  return current
}

export function subscribeLocale(listener: () => void) {
  localeListeners.add(listener)
  return () => { localeListeners.delete(listener) }
}

export function t(key: MessageKey, vars?: Record<string, string | number>): string {
  let s = catalogs[current][key] || catalogs.en[key] || key
  if (vars) {
    for (const [k, v] of Object.entries(vars)) {
      s = s.replaceAll("{" + k + "}", String(v))
    }
  }
  return s
}

export function localizeModelFailure(text: string): string {
  switch (text) {
    case "model response read timed out":
      return t("notice.modelServiceReadTimeout")
    case "the model service returned an incomplete response without giving a reason":
    case "responses did not complete: upstream did not provide a reason":
      return t("notice.modelServiceIncompleteNoReason")
    case "a hosted tool did not finish before its deadline":
      return t("notice.hostedToolTimeout")
    default:
      return text
  }
}

export function toggleLocale(): Locale {
  const next: Locale = current === "zh" ? "en" : "zh"
  setLocale(next)
  return current
}

export function localeSwitchLabel(): string {
  return current === "zh" ? t("locale.en") : t("locale.zh")
}
