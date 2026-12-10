import type { PalettePref } from "./appearance"

export type RGB = readonly [number, number, number]

/** Exact canvas backgrounds matching styles/palettes.css (`--background`). */
export const WINDOW_BG: Record<PalettePref, { light: RGB; dark: RGB }> = {
  zwai: {
    light: [255, 255, 255],
    dark: [14, 14, 17],
  },
  fofa: {
    light: [249, 250, 251],
    dark: [4, 11, 31],
  },
}

type NativeBridge = {
  _wails?: { invoke?: (msg: string) => void }
  webkit?: { messageHandlers?: { external?: { postMessage?: (msg: string) => void } } }
  chrome?: { webview?: { postMessage?: (msg: string) => void } }
}

let lastSentKey = ""

export function resolveWindowBackground(palette: string | undefined, dark: boolean): RGB {
  const key: PalettePref = palette === "fofa" ? "fofa" : "zwai"
  return dark ? WINDOW_BG[key].dark : WINDOW_BG[key].light
}

/** Notify the native desktop host of the active canvas background colour so the
 *  next launch opens with the matching solid fill without flashing. */
export function syncWindowBackground(win: Window & NativeBridge = window): void {
  if (typeof document === "undefined" || !win) return
  const root = document.documentElement
  const rgb = resolveWindowBackground(root.dataset.palette, root.classList.contains("dark"))
  const key = rgb.join(",")
  if (key === lastSentKey) return
  const send =
    win._wails?.invoke?.bind(win._wails) ??
    win.webkit?.messageHandlers?.external?.postMessage?.bind(win.webkit.messageHandlers.external) ??
    win.chrome?.webview?.postMessage?.bind(win.chrome.webview)
  if (!send) return
  lastSentKey = key
  try {
    send(JSON.stringify({ type: "zwai:window-bg", colour: [...rgb] }))
  } catch {
    lastSentKey = ""
  }
}

export function resetWindowBackgroundSyncForTest(): void {
  lastSentKey = ""
}
