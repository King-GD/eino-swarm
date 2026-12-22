import { desktopProcessID, desktopShellFrom } from "./shell"

const STORAGE_KEY = "fofa-one-launch"
const RECOVERY_PARAMS = ["recovery", "recovery_thread", "recovery_project", "recovery_draft"] as const
/** Hard stop: the cover always closes, even if an animation never settles. */
const CEILING_MS = 5000
/** Exit: the wordmark and its badge leave together, then the cover dissolves
 *  over a workbench that is already in place. Nothing travels across the page. */
const MARK_EXIT = { duration: 200, easing: "cubic-bezier(.22,1,.36,1)", fill: "forwards" } as const
const COVER_EXIT = { duration: 280, delay: 140, easing: "cubic-bezier(.65,0,.35,1)", fill: "forwards" } as const

/** Recovery successors and reloads within the same desktop window skip the splash. */
export function isRecoveryLaunch(search: string): boolean {
  const params = new URLSearchParams(search)
  return RECOVERY_PARAMS.some(key => params.has(key))
}

export function launchWindowKey(search: string): string {
  const params = new URLSearchParams(search)
  return String(desktopProcessID(search) ?? params.get("presence") ?? "window")
}

export function shouldPlayBrandLaunch(
  search: string,
  reducedMotion: boolean,
  storage?: Pick<Storage, "getItem" | "setItem">,
  hasWails = false,
): boolean {
  if (!desktopShellFrom(search, hasWails) || reducedMotion || isRecoveryLaunch(search)) return false
  const key = launchWindowKey(search)
  try {
    if (storage?.getItem(STORAGE_KEY) === key) return false
    storage?.setItem(STORAGE_KEY, key)
  } catch {
    // Storage may be disabled. A launch can still play once in the current document.
  }
  return true
}

function safeSessionStorage(): Pick<Storage, "getItem" | "setItem"> | undefined {
  try {
    return window.sessionStorage
  } catch {
    return undefined
  }
}

let pendingRestores: Set<() => void> | null = null

/** Runs `restore` once the launch cover has closed, or now if none is open.
 *  The page behind the cover is inert, so focusing it fails silently until then.
 *  Returns a cancel function. */
export function afterBrandLaunch(restore: () => void): () => void {
  const queue = pendingRestores
  if (!queue) {
    restore()
    return () => {}
  }
  queue.add(restore)
  return () => { queue.delete(restore) }
}

const isDismissal = (event: KeyboardEvent) =>
  event.key === "Escape" || event.key === "Enter" || event.key === " " || event.code === "Space"

/** A launch belongs to the native window and skips recovery successors.
 *
 *  The cover is a modal dialog opened before React mounts, so the browser keeps
 *  the whole page behind it inert: nothing there can take focus, text, IME
 *  input, paste, or clicks, and nothing needs to be judged key by key. Escape,
 *  Enter, Space, or a click skips it. Other keys are held back from the app's
 *  shortcuts until it closes. */
export function showBrandLaunch() {
  const motion = window.matchMedia?.("(prefers-reduced-motion: reduce)")
  const reduced = Boolean(motion?.matches)
  const hasWails = (window as Window & { _wails?: unknown })._wails != null
  if (!shouldPlayBrandLaunch(window.location.search, reduced, safeSessionStorage(), hasWails)) return

  const cover = document.createElement("dialog")
  if (typeof cover.showModal !== "function") return
  const image = new Image()
  cover.className = "fofa-one-launch"
  cover.tabIndex = -1
  cover.setAttribute("aria-label", "FOFA One")
  image.alt = ""
  const lockup = document.createElement("div")
  lockup.className = "fofa-launch-lockup"
  const badge = document.createElement("span")
  badge.className = "fofa-alpha"
  badge.textContent = "Alpha"
  lockup.append(image, badge)
  cover.append(lockup)
  document.body.append(cover)
  try {
    cover.showModal()
  } catch {
    cover.remove()
    return
  }
  cover.focus({ preventScroll: true })

  const restores = new Set<() => void>()
  pendingRestores = restores
  const keys = new window.AbortController()

  let started = false
  let finished = false
  let frame = 0
  let holdTimer = 0
  const themeWatch = new MutationObserver(() => {
    if (finished) return
    const next = wordmark()
    if (image.getAttribute("src") === next) return
    // A swapped wordmark replays from its first frame. Once the exit has
    // started the cover already shows the new theme, so close instead of
    // leaving an old-theme mark on it.
    if (started) finish()
    else {
      // The hold belongs to the wordmark that was loading; restart it when
      // the swapped one loads.
      clearTimeout(holdTimer)
      cancelAnimationFrame(frame)
      image.src = next
    }
  })

  const finish = () => {
    if (finished) return
    finished = true
    clearTimeout(deadline)
    clearTimeout(ceiling)
    clearTimeout(holdTimer)
    cancelAnimationFrame(frame)
    try {
      cover.close()
    } catch {
      // Already closed.
    }
    cover.remove()
    motion?.removeEventListener("change", finish)
    themeWatch.disconnect()
    if (pendingRestores === restores) pendingRestores = null
    for (const restore of restores) {
      try {
        restore()
      } catch (error) {
        console.error(error)
      }
    }
    restores.clear()
  }

  // Physical keys pressed while covered. One held through the launch keeps
  // repeating into the composer that takes focus once it closes, so its
  // repeats are dropped until that same key is released. Letting go of a
  // modifier first (Alt+Enter, then Alt up) must not let Enter through.
  const held = new Set<string>()
  const keyID = (event: KeyboardEvent) => event.code || event.key

  // Registered before React mounts, so it runs ahead of the app's own
  // capture-phase shortcuts on window.
  const onKeyDown = (event: KeyboardEvent) => {
    if (finished) {
      if (event.repeat && held.has(keyID(event))) {
        event.preventDefault()
        event.stopImmediatePropagation()
        return
      }
      // A fresh press goes to the app. It also ends this, in case a held
      // key's keyup was lost.
      if (!event.repeat) keys.abort()
      return
    }
    held.add(keyID(event))
    event.stopImmediatePropagation()
    if (!isDismissal(event)) return
    // Also keeps the dialog's own Escape handling from closing it mid-frame.
    event.preventDefault()
    finish()
  }
  const onKeyUp = (event: KeyboardEvent) => {
    held.delete(keyID(event))
    if (finished && held.size === 0) keys.abort()
  }
  const onBlur = () => {
    held.clear()
    if (finished) keys.abort()
  }

  window.addEventListener("keydown", onKeyDown, { capture: true, signal: keys.signal })
  window.addEventListener("keyup", onKeyUp, { capture: true, signal: keys.signal })
  window.addEventListener("blur", onBlur, { signal: keys.signal })
  motion?.addEventListener("change", finish)
  cover.addEventListener("click", finish)
  cover.addEventListener("cancel", event => {
    event.preventDefault()
    finish()
  })
  cover.addEventListener("close", finish)

  function enter() {
    if (started || finished || !cover.isConnected) return
    started = true
    clearTimeout(deadline)
    clearTimeout(holdTimer)
    if (typeof lockup.animate !== "function" || typeof cover.animate !== "function") {
      finish()
      return
    }
    try {
      lockup.animate([
        { opacity: 1, transform: "scale(1)" },
        { opacity: 0, transform: "scale(0.96)" },
      ], MARK_EXIT)
      cover.animate([{ opacity: 1 }, { opacity: 0 }], COVER_EXIT).finished.then(finish, finish)
    } catch (error) {
      console.error(error)
      finish()
    }
  }

  function whenReady() {
    if (!cover.isConnected || started || finished) return
    const root = document.getElementById("root")
    if (!root?.firstElementChild) {
      frame = requestAnimationFrame(whenReady)
      return
    }
    // Give the mounted shell one paint behind the cover before revealing it.
    frame = requestAnimationFrame(() => { frame = requestAnimationFrame(enter) })
  }

  const deadline = window.setTimeout(enter, 3500)
  const ceiling = window.setTimeout(finish, CEILING_MS)
  // A swapped wordmark plays from the start, so the hold restarts with it.
  image.onload = () => {
    clearTimeout(holdTimer)
    holdTimer = window.setTimeout(whenReady, 1920)
  }
  image.onerror = finish
  image.src = wordmark()
  // The cover opens before /api/meta answers, so it starts on the cached or
  // system theme. When the theme config.yaml recorded differs, the cover's
  // background follows the root class at once; the wordmark has to follow too,
  // or a light mark sits on a dark cover.
  themeWatch.observe(document.documentElement, { attributes: true, attributeFilter: ["class"] })
}

function wordmark() {
  const theme = document.documentElement.classList.contains("dark") ? "dark" : "light"
  return "/fofa-one-launch-" + theme + ".svg"
}
