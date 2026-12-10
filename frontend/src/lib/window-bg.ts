import { desktopShell } from "./shell"

let lastSentKey = ""

/** Save the computed desktop canvas colour for the next native window. */
export async function syncWindowBackground(): Promise<void> {
  if (typeof window === "undefined" || window.top !== window || !desktopShell()) return
  const colour = getComputedStyle(document.documentElement).backgroundColor
  const channels = /^rgb\((\d+),\s*(\d+),\s*(\d+)\)$/.exec(colour)
  if (!channels) return
  const rgb = channels.slice(1).map(Number)
  const key = rgb.join(",")
  if (key === lastSentKey) return
  lastSentKey = key
  try {
    const response = await fetch("/api/desktop/window-background", {
      method: "PUT",
      mode: "same-origin",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ colour: rgb }),
      keepalive: true,
    })
    if (response.ok) return
  } catch {
    // The startup window cache is optional when the engine is unavailable.
  }
  if (lastSentKey === key) lastSentKey = ""
}

export function resetWindowBackgroundSyncForTest(): void {
  lastSentKey = ""
}
