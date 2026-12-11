import { api } from "@/lib/api"
import { appearanceToUI, beginThemeRepaint, type Appearance } from "@/lib/appearance"
import { resolveLocale, t, type LocalePref } from "@/lib/i18n"
import { toastError } from "@/store/toasts"

export type Theme = "light" | "dark" | "system"

type UIPatch = NonNullable<Parameters<typeof api.saveSettings>[0]["ui"]>

// Each chrome action sends only what it changed; the server keeps the rest.
// Writing this tab's whole cache would undo a palette or language another
// window saved since this one loaded.
export function persistUI(ui: UIPatch) {
  if (!Object.keys(ui).length) return
  void api.saveSettings({ ui }).catch(() => undefined)
}

const UI_FIELD: Record<keyof Appearance, keyof ReturnType<typeof appearanceToUI>> = {
  font: "font",
  uiFontSize: "ui_font_size",
  contentFont: "content_font",
  fontSize: "font_size",
  codeFont: "code_font",
  codeFontSize: "code_font_size",
  contentWidth: "content_width",
  transcriptMode: "transcript_mode",
  palette: "palette",
}

export function changedUI(patch: Partial<Appearance>, next: Appearance): UIPatch {
  const ui = appearanceToUI(next, "system")
  const out: Record<string, string> = {}
  for (const key of Object.keys(patch) as Array<keyof Appearance>) {
    if (patch[key] === undefined || !UI_FIELD[key]) continue
    out[UI_FIELD[key]] = ui[UI_FIELD[key]]
  }
  return out
}

/** What theme persistence reads from and writes back to the app store. It is
 *  passed in rather than imported so this module does not import app.ts. */
export interface ThemeStore {
  theme: () => Theme
  locale: () => LocalePref
  /** Applies a theme the server recorded, without writing it back. */
  adopt: (theme: Theme) => void
}

const THEME_KEY = "zwai.theme"
const THEME_RETRY_MS = 2000
const THEME_ATTEMPTS = 5

/** Counts the user's theme picks, so a boot read that started earlier can
 *  tell it is stale. */
let choices = 0
let themeQueue: Promise<void> = Promise.resolve()
let themePending: Theme | undefined
let themeRetry: ReturnType<typeof setTimeout> | undefined

export function themeChoices(): number {
  return choices
}

/** A first-paint cache. config.yaml is the record that survives the desktop
 *  origin changing. */
export function cacheTheme(theme: Theme) {
  try {
    localStorage.setItem(THEME_KEY, theme)
  } catch {
    // Not remembering the choice is better than refusing to apply it.
  }
}

/** Records a pick the user made, after the store has applied it. */
export function recordTheme(theme: Theme, store: ThemeStore) {
  choices++
  saveTheme(theme, store)
}

/** Desktop binds a fresh loopback port per engine, so localStorage alone
 *  forgets the theme. config.yaml wins once it has one; until then an explicit
 *  light/dark from this origin is carried over so an upgrade does not reset it.
 *  `choice` is themeChoices() from before the read: a pick made meanwhile is
 *  newer than whatever the reply carries. */
export function reconcileBootTheme(
  ui: { theme?: string } | null | undefined,
  choice: number,
  store: ThemeStore,
) {
  if (choices !== choice) return
  const theme = parseTheme(ui?.theme)
  if (theme) store.adopt(theme)
  else if (ui && store.theme() !== "system") migrateTheme(store.theme(), choice, store)
}

// Writes go one at a time and only the newest unsent pick is sent, so the
// last choice is the one config.yaml keeps. A failed write (409 while the
// engine restores) is retried; after the last attempt the user is told the
// theme only applies to this window.
function saveTheme(theme: Theme, store: ThemeStore) {
  themePending = theme
  if (themeRetry !== undefined) {
    clearTimeout(themeRetry)
    themeRetry = undefined
  }
  themeQueue = themeQueue.then(() => flushTheme(1, store))
}

async function flushTheme(attempt: number, store: ThemeStore) {
  const theme = themePending
  if (theme === undefined) return
  themePending = undefined
  try {
    await api.saveSettings({ ui: { theme } })
  } catch {
    if (themePending !== undefined) return
    if (attempt >= THEME_ATTEMPTS) {
      toastError(t(resolveLocale(store.locale()), "theme.saveFailed"), { id: "theme-save" })
      return
    }
    themePending = theme
    themeRetry = setTimeout(() => {
      themeRetry = undefined
      themeQueue = themeQueue.then(() => flushTheme(attempt + 1, store))
    }, THEME_RETRY_MS)
  }
}

// The server stores the carried-over theme only while it still has none, and
// answers with what it kept, so a choice another window saved wins.
function migrateTheme(theme: Theme, choice: number, store: ThemeStore) {
  void api
    .saveSettings({ ui: { theme, theme_if_unset: true } })
    .then((settings) => {
      const kept = parseTheme(settings?.ui?.theme)
      if (kept && kept !== store.theme() && choices === choice) store.adopt(kept)
    })
    .catch(() => undefined)
}

/** A recorded theme, or undefined when config.yaml has none yet. */
function parseTheme(value: string | undefined): Theme | undefined {
  return value === "light" || value === "dark" || value === "system"
    ? value
    : undefined
}

export function readTheme(): Theme {
  // Storage can be missing or throw outright (private browsing, an embedded
  // webview). The theme is a preference, not something worth failing to start
  // the app over.
  try {
    const stored = localStorage.getItem(THEME_KEY)
    return stored === "light" || stored === "dark" ? stored : "system"
  } catch {
    return "system"
  }
}

export function applyTheme(theme: Theme) {
  if (typeof document === "undefined") return
  const dark =
    theme === "dark" ||
    (theme === "system" &&
      window.matchMedia?.("(prefers-color-scheme: dark)").matches)
  const next = Boolean(dark)
  const root = document.documentElement
  if (root.classList.contains("dark") === next) return
  beginThemeRepaint(root)
  root.classList.toggle("dark", next)
}
