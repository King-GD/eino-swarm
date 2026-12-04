import { desktopProcessID, desktopShell } from "./shell"

/** A launch belongs to the native window, including after a renderer reload. */
export function showBrandLaunch() {
  if (!desktopShell() || window.matchMedia("(prefers-reduced-motion: reduce)").matches) return
  const url = new URL(window.location.href)
  const windowKey = String(desktopProcessID(url.search) ?? url.searchParams.get("presence") ?? "window")
  try {
    if (sessionStorage.getItem("fofa-one-launch") === windowKey) return
    sessionStorage.setItem("fofa-one-launch", windowKey)
  } catch {
    // Storage may be disabled. A launch can still play in the current document.
  }

  const cover = document.createElement("div")
  const image = new Image()
  cover.className = "fofa-one-launch"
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
  const motion = window.matchMedia("(prefers-reduced-motion: reduce)")
  let started = false
  let target: HTMLImageElement | undefined
  let frame = 0
  const finish = () => {
    clearTimeout(deadline)
    cancelAnimationFrame(frame)
    target?.classList.remove("wb-logo-arriving")
    cover.remove()
    window.removeEventListener("resize", onResize)
    motion.removeEventListener("change", finish)
  }
  const onResize = () => { if (started) finish() }
  window.addEventListener("resize", onResize)
  motion.addEventListener("change", finish)

  function enter() {
    if (started || !cover.isConnected) return
    started = true
    clearTimeout(deadline)
    target = Array.from(document.querySelectorAll<HTMLImageElement>(".wb-brand img"))
      .find(img => img.getBoundingClientRect().width > 0 && img.complete && img.naturalWidth > 0)
    const from = image.getBoundingClientRect()
    const to = target?.getBoundingClientRect()
    cover.classList.add("is-leaving")
    if (!target || !to || !from.width) {
      cover.animate([{ opacity: 1 }, { opacity: 0 }], { duration: 400, fill: "forwards" })
        .finished.then(finish, finish)
      return
    }

    // The final 383 × 100 wordmark is drawn at (127.2, 102.12), scaled 1.738,
    // within the 920 × 370 launch SVG. Match its optical centre to the real slot.
    const scale = Math.min(to.width / 383, to.height / 100) / (1.738 * from.width / 920)
    const dx = to.left + to.width / 2 - (from.left + from.width * .5)
    const dy = to.top + to.height / 2 - (from.top + from.height * 189.02 / 370)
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
    if (!cover.isConnected || started) return
    if (!document.querySelector("#root [data-workspace-sidebar]")) {
      frame = requestAnimationFrame(whenReady)
      return
    }
    // Give the mounted shell one paint behind the cover before revealing it.
    frame = requestAnimationFrame(() => { frame = requestAnimationFrame(enter) })
  }
  const deadline = window.setTimeout(enter, 4000)
  image.onload = () => window.setTimeout(whenReady, 1920)
  image.onerror = finish
  const theme = document.documentElement.classList.contains("dark") ? "dark" : "light"
  image.src = "/fofa-one-launch-" + theme + ".svg"
}
