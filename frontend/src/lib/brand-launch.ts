import { desktopProcessID, desktopShellFrom } from "./shell"

const STORAGE_KEY = "fofa-one-launch"
const RECOVERY_PARAMS = ["recovery", "recovery_thread", "recovery_project", "recovery_draft"] as const
/** Keys that only start a chord. Alone they do not dismiss the launch. */
const MODIFIER_KEYS = new Set(["Alt", "AltGraph", "Control", "Meta", "OS", "Shift"])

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
 *  dismissed by click, Escape, Enter, or Space. */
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

  const inputCapture = new window.AbortController()
  let dismissalKey: string | undefined
  let dismissalPointer: number | undefined

  function releaseInputWhenIdle() {
    if (finished && dismissalKey === undefined && dismissalPointer === undefined) inputCapture.abort()
  }

  const finish = () => {
    if (finished) return
    finished = true
    clearTimeout(deadline)
    clearTimeout(holdTimer)
    cancelAnimationFrame(frame)
    target?.classList.remove("wb-logo-arriving")
    cover.remove()
    window.removeEventListener("resize", onResize)
    motion?.removeEventListener("change", finish)
    releaseInputWhenIdle()
  }

  const onResize = () => { if (started) finish() }
  const consume = (event: Event) => {
    event.preventDefault()
    event.stopImmediatePropagation()
  }
  const onKeyDown = (event: KeyboardEvent) => {
    const key = event.code || event.key
    // Only auto-repeat belongs to the dismissal press. A fresh press means its
    // keyup was lost (macOS drops keyup while Command is held), so release it.
    if (key === dismissalKey) {
      if (event.repeat) {
        consume(event)
        return
      }
      dismissalKey = undefined
      releaseInputWhenIdle()
    }
    if (finished) return
    // A modifier on its own starts a chord. Keep the cover so the key that
    // completes it is judged below.
    if (MODIFIER_KEYS.has(event.key)) return
    // IME commits belong to the page. WebKit reports some commits as 229.
    if (event.isComposing || event.keyCode === 229) {
      finish()
      return
    }
    // Match Space by its physical key: Option+Space on US/ABC layouts reports
    // key U+00A0 (no-break space), which would otherwise slip past the cover.
    const dismissal = event.key === "Escape" || event.key === "Enter" || event.key === " " || event.code === "Space"
    // Every other key acts on the workspace (typing, Backspace, app shortcuts,
    // Option edits), so reveal it first: an edit must never land in a draft the
    // cover hides. A modified dismissal key is not one: Cmd/Ctrl/Alt+Enter
    // would send the restored draft.
    if (!dismissal) {
      finish()
      return
    }
    dismissalKey = key
    consume(event)
    finish()
  }
  const onKeyUp = (event: KeyboardEvent) => {
    if ((event.code || event.key) !== dismissalKey) return
    consume(event)
    dismissalKey = undefined
    releaseInputWhenIdle()
  }

  // The fade can finish between pointerdown and click. Retain capture for
  // that gesture, then let the next press reach the now-visible controls.
  const releasePointer = () => {
    dismissalPointer = undefined
    releaseInputWhenIdle()
  }
  const onPointerDown = (event: PointerEvent) => {
    if (finished) {
      if (dismissalPointer === event.pointerId) releasePointer()
      return
    }
    if (event.isPrimary && event.button === 0) dismissalPointer = event.pointerId
    consume(event)
  }
  const onPointerUp = (event: PointerEvent) => {
    if (!finished || dismissalPointer === event.pointerId) consume(event)
  }
  const onPointerCancel = (event: PointerEvent) => {
    if (dismissalPointer === event.pointerId) releasePointer()
  }
  const onClick = (event: MouseEvent) => {
    if (finished) {
      if (dismissalPointer === undefined || event.detail === 0) return
      if ("pointerId" in event && event.pointerId !== dismissalPointer) return
    }
    consume(event)
    releasePointer()
    finish()
  }
  const onBlur = () => {
    dismissalKey = undefined
    releasePointer()
  }
  // WebKit fires compositionend before the Enter that confirms it, with
  // isComposing already false and a real keyCode. Reveal the page as soon as
  // composition starts so that Enter reaches the composer's IME guard instead
  // of being taken as a dismissal. Do not consume: the editor tracks it too.
  const onCompositionStart = () => finish()

  const capture = { capture: true, signal: inputCapture.signal }
  window.addEventListener("resize", onResize)
  window.addEventListener("keydown", onKeyDown, capture)
  window.addEventListener("keyup", onKeyUp, capture)
  window.addEventListener("pointerdown", onPointerDown, capture)
  window.addEventListener("pointerup", onPointerUp, capture)
  window.addEventListener("pointercancel", onPointerCancel, capture)
  window.addEventListener("click", onClick, capture)
  window.addEventListener("blur", onBlur, { signal: inputCapture.signal })
  window.addEventListener("compositionstart", onCompositionStart, capture)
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
