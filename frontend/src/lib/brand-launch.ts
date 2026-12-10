import { desktopProcessID, desktopShellFrom } from "./shell"

const STORAGE_KEY = "fofa-one-launch"
const RECOVERY_PARAMS = ["recovery", "recovery_thread", "recovery_project", "recovery_draft"] as const

export interface RectLike {
  left: number
  top: number
  width: number
  height: number
}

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

/** The final 383 × 100 wordmark is drawn at (127.2, 102.12), scaled 1.738,
 *  within the 920 × 370 launch SVG. Match its optical centre to the sidebar slot. */
export function computeLandingTransform(from: RectLike, to: RectLike) {
  const scale = Math.min(to.width / 383, to.height / 100) / (1.738 * from.width / 920)
  const dx = to.left + to.width / 2 - (from.left + from.width * 0.5)
  const dy = to.top + to.height / 2 - (from.top + from.height * 189.02 / 370)
  return { dx, dy, scale }
}

function safeSessionStorage(): Pick<Storage, "getItem" | "setItem"> | undefined {
  try {
    return window.sessionStorage
  } catch {
    return undefined
  }
}

/** A launch belongs to the native window, skips recovery successors, and can be
 *  dismissed immediately by clicking or pressing Escape. */
export function showBrandLaunch() {
  const motion = window.matchMedia?.("(prefers-reduced-motion: reduce)")
  const reduced = Boolean(motion?.matches)
  const hasWails = (window as Window & { _wails?: unknown })._wails != null
  if (!shouldPlayBrandLaunch(window.location.search, reduced, safeSessionStorage(), hasWails)) return

  const cover = document.createElement("div")
  const image = new Image()
  cover.className = "fofa-one-launch"
  cover.setAttribute("role", "presentation")
  cover.setAttribute("aria-hidden", "true")
  image.alt = ""
  const lockup = document.createElement("div")
  lockup.className = "fofa-launch-lockup"
  const badge = document.createElement("span")
  badge.className = "fofa-alpha"
  badge.textContent = "Alpha"
  lockup.append(image, badge)
  cover.append(lockup)
  document.body.append(cover)

  let started = false
  let finished = false
  let target: HTMLImageElement | undefined
  let frame = 0
  let holdTimer = 0

  const finish = () => {
    if (finished) return
    finished = true
    clearTimeout(deadline)
    clearTimeout(holdTimer)
    cancelAnimationFrame(frame)
    target?.classList.remove("wb-logo-arriving")
    cover.remove()
    window.removeEventListener("resize", onResize)
    window.removeEventListener("keydown", onKeyDown, true)
    window.removeEventListener("pointerdown", onConsume, true)
    window.removeEventListener("click", onConsume, true)
    cover.removeEventListener("pointerdown", onSkip)
    cover.removeEventListener("click", onSkip)
    motion?.removeEventListener("change", finish)
  }

  const onResize = () => { if (started) finish() }
  const onSkip = (event: Event) => {
    event.preventDefault()
    event.stopPropagation()
    finish()
  }
  const onConsume = (event: Event) => {
    if (started) return
    event.preventDefault()
    event.stopPropagation()
    finish()
  }
  const onKeyDown = (event: KeyboardEvent) => {
    if (event.key === "Escape") {
      onSkip(event)
    }
  }

  window.addEventListener("resize", onResize)
  window.addEventListener("keydown", onKeyDown, true)
  window.addEventListener("pointerdown", onConsume, true)
  window.addEventListener("click", onConsume, true)
  cover.addEventListener("pointerdown", onSkip)
  cover.addEventListener("click", onSkip)
  motion?.addEventListener("change", finish)

  function enter() {
    if (started || finished || !cover.isConnected) return
    started = true
    clearTimeout(deadline)
    clearTimeout(holdTimer)
    target = Array.from(document.querySelectorAll<HTMLImageElement>(".wb-brand img"))
      .find(img => img.getBoundingClientRect().width > 0 && img.complete && img.naturalWidth > 0)
    const from = image.getBoundingClientRect()
    const to = target?.getBoundingClientRect()
    cover.classList.add("is-leaving")
    if (!target || !to || !from.width || typeof lockup.animate !== "function") {
      if (typeof cover.animate === "function") {
        cover.animate([{ opacity: 1 }, { opacity: 0 }], { duration: 320, fill: "forwards" })
          .finished.then(finish, finish)
      } else {
        finish()
      }
      return
    }

    const { dx, dy, scale } = computeLandingTransform(from, to)
    const collapsed = !target.matches(".wb-logo-light, .wb-logo-dark")
    if (collapsed) {
      target.animate([{ opacity: 0 }, { opacity: 1 }], { duration: 145, delay: 515, fill: "backwards" })
      image.animate([{ opacity: 1 }, { opacity: 0 }], { duration: 145, delay: 515, fill: "forwards" })
    } else {
      target.classList.add("wb-logo-arriving")
    }
    const landing = lockup.animate([
      { transform: "translate(0,0) scale(1)" },
      { transform: `translate(${dx}px, ${dy}px) scale(${scale})` },
    ], { duration: 660, easing: "cubic-bezier(.42,.03,.16,1)", fill: "forwards" })
    landing.finished.then(finish, finish)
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
  image.onload = () => { holdTimer = window.setTimeout(whenReady, 1920) }
  image.onerror = finish
  const theme = document.documentElement.classList.contains("dark") ? "dark" : "light"
  image.src = "/fofa-one-launch-" + theme + ".svg"
}
