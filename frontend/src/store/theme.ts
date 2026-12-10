import { beginThemeRepaint } from "@/lib/appearance"
import { syncWindowBackground } from "@/lib/window-bg"

export type Theme = "light" | "dark" | "system"

export const THEME_KEY = "zwai.theme"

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
  if (root.classList.contains("dark") === next) {
    void syncWindowBackground()
    return
  }
  beginThemeRepaint(root)
  root.classList.toggle("dark", next)
  void syncWindowBackground()
}
