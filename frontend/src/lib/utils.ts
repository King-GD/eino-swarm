import { NARROW_SIDEBAR_MAX } from "@/lib/breakpoints"
import { t, type Locale } from "@/lib/i18n"

// cn lives in its own module so shared UI components can use it without
// pulling the i18n tables into every bundle that renders them.
export { cn } from "@/lib/cn"

/** Human-readable byte size for the Files panel. */
export function formatBytes(bytes: number): string {
  if (bytes < 1024) return `${bytes} B`
  const units = ["KB", "MB", "GB", "TB"]
  let value = bytes / 1024
  let i = 0
  while (value >= 1024 && i < units.length - 1) {
    value /= 1024
    i++
  }
  return `${value < 10 ? value.toFixed(1) : Math.round(value)} ${units[i]}`
}

/** Elapsed time the way a person would say it: "12s", "3m 20s". */
export function formatDuration(ms: number): string {
  if (ms < 1000) return `${Math.max(ms, 0)}ms`
  const total = Math.round(ms / 1000)
  if (total < 60) return `${total}s`
  const minutes = Math.floor(total / 60)
  const seconds = total % 60
  if (minutes < 60) return seconds ? `${minutes}m ${seconds}s` : `${minutes}m`
  const hours = Math.floor(minutes / 60)
  return `${hours}h ${minutes % 60}m`
}

/** Sidebar grouping: people look for "yesterday", not for a date. */
export function relativeDay(iso: string, now = new Date(), locale: Locale = "en"): string {
  const date = new Date(iso)
  if (Number.isNaN(date.getTime())) return t(locale, "time.earlier")
  const startOf = (d: Date) => new Date(d.getFullYear(), d.getMonth(), d.getDate()).getTime()
  const days = Math.round((startOf(now) - startOf(date)) / 86_400_000)
  if (days <= 0) return t(locale, "time.today")
  if (days === 1) return t(locale, "time.yesterday")
  if (days < 7) return t(locale, "time.week")
  if (days < 30) return t(locale, "time.month")
  return t(locale, "time.earlier")
}

/** Hidden-inset traffic lights only exist on the macOS desktop window. */
export function isMac(): boolean {
  if (typeof navigator === "undefined") return false
  return /Mac/.test(navigator.platform || "") || /Mac OS X/.test(navigator.userAgent)
}

const SIDEBAR_KEY = "zwai.sidebar"

/** Conversation list visibility. Missing or unreadable storage means open —
 *  hiding the list on first launch would look like the app forgot its chrome.
 *  `defaultOpen` is for a caller whose first window is wider than the narrow
 *  overlay, where the width heuristic would read a phone-sized start as a
 *  desktop choice to keep the list hidden. */
export function readSidebarOpen(defaultOpen?: boolean): boolean {
  try {
    const saved = localStorage.getItem(SIDEBAR_KEY)
    if (saved !== null) return saved !== "0"
    return defaultOpen ?? window.innerWidth > NARROW_SIDEBAR_MAX
  } catch {
    return true
  }
}

export function writeSidebarOpen(open: boolean): void {
  try {
    localStorage.setItem(SIDEBAR_KEY, open ? "1" : "0")
  } catch {
    // A preference is not worth failing to start over.
  }
}

/** Clock time for a timeline row. */
export function formatTime(iso: string): string {
  const date = new Date(iso)
  if (Number.isNaN(date.getTime())) return ""
  return date.toLocaleTimeString([], { hour: "2-digit", minute: "2-digit", second: "2-digit" })
}

/** The turn divider needs a date as well as a clock for scheduled runs on different days. */
export function formatTurnTime(iso: string): string {
  const date = new Date(iso)
  if (Number.isNaN(date.getTime())) return ""
  return date.toLocaleString(undefined, {
    year: "numeric", month: "short", day: "numeric",
    hour: "2-digit", minute: "2-digit", second: "2-digit",
  })
}

/** Calendar time on a transcript row. Seconds belong on the turn footer,
 *  not on every message. */
/** HH:MM for log lines; the full date already sits on the request row. */
export function formatClockTime(iso: string): string {
  const date = new Date(iso)
  if (Number.isNaN(date.getTime())) return ""
  return date.toLocaleTimeString([], { hour: "2-digit", minute: "2-digit" })
}

export function formatMessageTime(iso: string): string {
  const date = new Date(iso)
  if (Number.isNaN(date.getTime())) return ""
  return date.toLocaleString(undefined, {
    month: "short",
    day: "numeric",
    hour: "numeric",
    minute: "2-digit",
  })
}
