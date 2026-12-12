import { api, ApiError } from "@/lib/api"
import { appearanceToUI, beginThemeRepaint, type Appearance } from "@/lib/appearance"
import { resolveLocale, t, type LocalePref } from "@/lib/i18n"
import type { Meta } from "@/lib/types"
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

/** Identifies the current pick for boot reads and asynchronous saves. */
let choices = 0
let themeQueue: Promise<void> = Promise.resolve()
let themeRetry: ReturnType<typeof setTimeout> | undefined
let pendingThemeMigration: { theme: Theme; choice: number } | undefined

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
  const choice = ++choices
  pendingThemeMigration = undefined
  if (themeRetry !== undefined) {
    clearTimeout(themeRetry)
    themeRetry = undefined
  }
  themeQueue = themeQueue.then(() => flushTheme(theme, choice, 1, store))
}

/** Desktop binds a fresh loopback port per engine, so localStorage alone
 *  forgets the theme. config.yaml wins once it has one; until then an explicit
 *  light/dark from this origin is carried over so an upgrade does not reset it.
 *  `choice` is themeChoices() from before the read: a pick made meanwhile is
 *  newer than whatever the reply carries. */
export function reconcileBootTheme(
  meta: Pick<Meta, "ui" | "startup">,
  choice: number,
  store: ThemeStore,
) {
  if (choices !== choice) return
  const theme = parseTheme(meta.ui?.theme)
  if (theme) {
    pendingThemeMigration = undefined
    store.adopt(theme)
    return
  }
  const cached = store.theme()
  if (meta.ui && cached !== "system") {
    pendingThemeMigration = { theme: cached, choice }
    if (meta.startup !== "restoring") void resumeThemeMigration(store)
  }
}

// Serialize writes and skip superseded picks before sending. Each pick owns
// its retry budget, including when the engine refuses writes during restore.
async function flushTheme(theme: Theme, choice: number, attempt: number, store: ThemeStore) {
  if (choices !== choice) return
  try {
    await api.saveSettings({ ui: { theme } })
  } catch {
    if (choices !== choice) return
    if (attempt >= THEME_ATTEMPTS) {
      toastError(t(resolveLocale(store.locale()), "theme.saveFailed"), { id: "theme-save" })
      return
    }
    themeRetry = setTimeout(() => {
      themeRetry = undefined
      themeQueue = themeQueue.then(() => flushTheme(theme, choice, attempt + 1, store))
    }, THEME_RETRY_MS)
  }
}

// Claim the migration before the PUT so concurrent ready snapshots send it
// once. A restoration refusal leaves it for the next ready snapshot.
export async function resumeThemeMigration(store: ThemeStore) {
  const migration = pendingThemeMigration
  if (!migration) return
  pendingThemeMigration = undefined
  const { theme, choice } = migration
  if (choices !== choice) return
  try {
    const settings = await api.saveSettings({ ui: { theme, theme_if_unset: true } })
    const kept = parseTheme(settings.ui?.theme)
    if (kept && kept !== store.theme() && choices === choice) store.adopt(kept)
  } catch (error) {
    if (error instanceof ApiError && error.status === 409 && error.code === "restoring" && choices === choice) {
      pendingThemeMigration = migration
    }
  }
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
