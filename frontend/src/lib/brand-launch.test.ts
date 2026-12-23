import { afterEach, beforeEach, describe, expect, it, vi } from "vitest"
import {
  afterBrandLaunch,
  isRecoveryLaunch,
  shouldPlayBrandLaunch,
  showBrandLaunch,
} from "./brand-launch"

// jsdom 25 has no modal dialogs. Model the open state and the close event the
// launch relies on; inertness itself is covered by the Playwright spec.
type Dialog = { showModal?: () => void; close?: () => void }
const proto = HTMLDialogElement.prototype as unknown as Dialog
const native = { showModal: proto.showModal, close: proto.close }

const cover = () => document.querySelector<HTMLDialogElement>(".fofa-one-launch")
const covered = () => cover() !== null
const launch = (pid: number) => {
  window.history.replaceState({}, "", `/?shell=desktop&pid=${pid}`)
  showBrandLaunch()
}
const press = (type: "keydown" | "keyup", init: KeyboardEventInit) => {
  const event = new KeyboardEvent(type, { cancelable: true, ...init })
  window.dispatchEvent(event)
  return event.defaultPrevented
}

describe("brand-launch", () => {
  const app = vi.fn()

  beforeEach(() => {
    document.body.innerHTML = `<div id="root"></div>`
    sessionStorage.clear()
    window.history.replaceState({}, "", "/")
    proto.showModal = function (this: HTMLDialogElement) { this.setAttribute("open", "") }
    proto.close = function (this: HTMLDialogElement) {
      if (!this.hasAttribute("open")) return
      this.removeAttribute("open")
      this.dispatchEvent(new Event("close"))
    }
    app.mockClear()
  })

  afterEach(() => {
    cover()?.close()
    press("keyup", { key: "Shift" })
    window.removeEventListener("keydown", app, true)
    proto.showModal = native.showModal
    proto.close = native.close
  })

  // The app registers its shortcuts after the launch, as main.tsx does.
  const mountApp = () => window.addEventListener("keydown", app, true)

  it("skips web shells, reduced motion, and recovery launches", () => {
    expect(shouldPlayBrandLaunch("", false, sessionStorage)).toBe(false)
    expect(shouldPlayBrandLaunch("?shell=web", false, sessionStorage)).toBe(false)
    expect(shouldPlayBrandLaunch("?shell=desktop&pid=42", true, sessionStorage)).toBe(false)

    for (const q of [
      "?shell=desktop&pid=42&recovery=1",
      "?shell=desktop&pid=42&recovery_thread=t1",
      "?shell=desktop&pid=42&recovery_project=p1",
      "?shell=desktop&pid=42&recovery_draft=d1",
    ]) {
      expect(isRecoveryLaunch(q)).toBe(true)
      expect(shouldPlayBrandLaunch(q, false, sessionStorage)).toBe(false)
    }
  })

  it("plays once per native window key and skips reloads in the same window", () => {
    expect(shouldPlayBrandLaunch("?shell=desktop&pid=101", false, sessionStorage)).toBe(true)
    expect(shouldPlayBrandLaunch("?shell=desktop&pid=101", false, sessionStorage)).toBe(false)
    expect(shouldPlayBrandLaunch("?shell=desktop&pid=202", false, sessionStorage)).toBe(true)
  })

  // jsdom has no Web Animations. Record exit animations; only the cover's
  // settles, and only when the test says so.
  const stubAnimate = () => {
    const descriptor = Object.getOwnPropertyDescriptor(Element.prototype, "animate")
    let settle!: () => void
    const settled = new Promise<void>((resolve) => { settle = resolve })
    const calls: { target: Element; keyframes: Keyframe[]; options: KeyframeAnimationOptions }[] = []
    Object.defineProperty(Element.prototype, "animate", {
      configurable: true,
      value(this: Element, keyframes: Keyframe[], options: KeyframeAnimationOptions) {
        calls.push({ target: this, keyframes, options })
        return { finished: this.matches(".fofa-one-launch") ? settled : new Promise(() => {}) }
      },
    })
    const restore = () => {
      if (descriptor) Object.defineProperty(Element.prototype, "animate", descriptor)
      else delete (Element.prototype as { animate?: unknown }).animate
    }
    return { calls, settle, restore }
  }

  it("fades the wordmark and badge out together before dissolving the cover in place", async () => {
    vi.useFakeTimers()
    const { calls, settle, restore: unstub } = stubAnimate()
    document.body.insertAdjacentHTML("beforeend", `<div class="wb-brand"><img class="wb-logo-light" alt=""></div>`)
    try {
      launch(380)
      const restore = vi.fn()
      afterBrandLaunch(restore)
      vi.advanceTimersByTime(3500)
      const lockup = calls.find((call) => call.target.matches(".fofa-launch-lockup"))
      const fade = calls.find((call) => call.target.matches(".fofa-one-launch"))
      expect(calls).toHaveLength(2)
      expect(lockup?.target.querySelector(".fofa-alpha")).toBeTruthy()
      expect(lockup?.keyframes.at(-1)).toMatchObject({ opacity: 0 })
      // A slight scale-down, not a fade alone.
      const scale = Number(/^scale\(([\d.]+)\)$/.exec(String(lockup?.keyframes.at(-1)?.transform))?.[1])
      expect(scale).toBeGreaterThan(0.9)
      expect(scale).toBeLessThan(1)
      expect(fade?.keyframes.at(-1)).toMatchObject({ opacity: 0 })
      // The cover starts dissolving only once the wordmark is mostly gone.
      expect(Number(fade?.options.delay)).toBeGreaterThan(0)
      expect(Number(fade?.options.delay)).toBeLessThan(Number(lockup?.options.duration))
      // Nothing travels across the page, and the sidebar artwork stays put.
      expect(JSON.stringify(calls.map((call) => call.keyframes))).not.toContain("translate")
      const sidebarLogo = document.querySelector(".wb-brand img")!
      expect(sidebarLogo.className).toBe("wb-logo-light")
      expect(covered()).toBe(true)
      expect(restore).not.toHaveBeenCalled()

      settle()
      await vi.waitFor(() => expect(covered()).toBe(false))
      expect(restore).toHaveBeenCalledOnce()
    } finally {
      document.querySelector(".wb-brand")?.remove()
      unstub()
      vi.useRealTimers()
    }
  })

  it("closes at the ceiling when the exit animation never settles", () => {
    vi.useFakeTimers()
    const { calls, restore: unstub } = stubAnimate()
    try {
      launch(382)
      vi.advanceTimersByTime(3500)
      expect(calls).toHaveLength(2)
      vi.advanceTimersByTime(1499)
      expect(covered()).toBe(true)
      vi.advanceTimersByTime(1)
      expect(covered()).toBe(false)
    } finally {
      unstub()
      vi.useRealTimers()
    }
  })

  it("restarts the hold when the saved theme swaps the wordmark before the exit", async () => {
    vi.useFakeTimers()
    const root = document.documentElement
    root.classList.remove("dark")
    document.getElementById("root")!.innerHTML = "<div></div>"
    const frames = vi.spyOn(window, "requestAnimationFrame").mockImplementation((callback) => {
      callback(0)
      return 0
    })
    const { calls, restore: unstub } = stubAnimate()
    try {
      launch(384)
      const img = cover()!.querySelector("img")!
      img.onload?.(new Event("load"))
      vi.advanceTimersByTime(1900)
      root.classList.add("dark")
      await Promise.resolve()
      expect(img.getAttribute("src")).toBe("/fofa-one-launch-dark.svg")
      // The light wordmark's hold would have ended at 1920 ms.
      vi.advanceTimersByTime(200)
      expect(calls).toHaveLength(0)
      img.onload?.(new Event("load"))
      vi.advanceTimersByTime(1300)
      expect(calls).toHaveLength(0)
      // The fixed deadline still bounds a slow swapped wordmark.
      vi.advanceTimersByTime(100)
      expect(calls).toHaveLength(2)
    } finally {
      root.classList.remove("dark")
      frames.mockRestore()
      unstub()
      vi.useRealTimers()
    }
  })

  it("closes rather than keeping an old-theme mark when the theme lands during the exit", async () => {
    vi.useFakeTimers()
    const root = document.documentElement
    root.classList.remove("dark")
    const { calls, restore: unstub } = stubAnimate()
    try {
      launch(383)
      const img = cover()!.querySelector("img")!
      vi.advanceTimersByTime(3500)
      expect(calls).toHaveLength(2)
      expect(covered()).toBe(true)
      root.classList.add("dark")
      await vi.waitFor(() => expect(covered()).toBe(false))
      expect(img.getAttribute("src")).toBe("/fofa-one-launch-light.svg")
    } finally {
      root.classList.remove("dark")
      unstub()
      vi.useRealTimers()
    }
  })

  it("closes at once when the platform cannot animate the exit", () => {
    vi.useFakeTimers()
    try {
      launch(381)
      expect(covered()).toBe(true)
      vi.advanceTimersByTime(3500)
      expect(covered()).toBe(false)
    } finally {
      vi.useRealTimers()
    }
  })

  it("opens the cover as a modal dialog", () => {
    launch(300)
    expect(cover()?.tagName).toBe("DIALOG")
    expect(cover()?.hasAttribute("open")).toBe(true)
    expect(document.activeElement).toBe(cover())
  })

  it("skips the launch where modal dialogs are unavailable", () => {
    proto.showModal = undefined
    launch(301)
    expect(covered()).toBe(false)
  })

  it("holds app shortcuts and other keys back while covered", () => {
    launch(302)
    mountApp()
    for (const init of [
      { key: "k", code: "KeyK", metaKey: true },
      { key: "Meta", code: "MetaLeft", metaKey: true },
      { key: "a", code: "KeyA" },
      { key: "Backspace", code: "Backspace", altKey: true },
    ]) {
      press("keydown", init)
      press("keyup", init)
    }
    expect(app).not.toHaveBeenCalled()
    expect(covered()).toBe(true)
  })

  for (const [label, init] of [
    ["Escape", { key: "Escape", code: "Escape" }],
    ["Enter", { key: "Enter", code: "Enter" }],
    ["Space", { key: " ", code: "Space" }],
    ["Option+Space as a no-break space", { key: " ", code: "Space", altKey: true }],
    ["Cmd+Enter", { key: "Enter", code: "Enter", metaKey: true }],
  ] as const) {
    it(`${label} skips the launch without reaching the app`, () => {
      launch(310 + label.length)
      mountApp()
      expect(press("keydown", init)).toBe(true)
      expect(covered()).toBe(false)
      expect(app).not.toHaveBeenCalled()
    })
  }

  it("a click on the cover skips the launch", () => {
    launch(330)
    cover()!.querySelector(".fofa-launch-lockup")!.dispatchEvent(new MouseEvent("click", { bubbles: true }))
    expect(covered()).toBe(false)
  })

  it("a dialog cancel request skips the launch instead of closing it abruptly", () => {
    launch(331)
    const cancel = new Event("cancel", { cancelable: true })
    cover()!.dispatchEvent(cancel)
    expect(cancel.defaultPrevented).toBe(true)
    expect(covered()).toBe(false)
  })

  it("defers focus restores until the cover closes", () => {
    const now = vi.fn()
    afterBrandLaunch(now)
    expect(now).toHaveBeenCalledOnce()

    launch(340)
    const later = vi.fn()
    const cancelled = vi.fn()
    afterBrandLaunch(later)
    afterBrandLaunch(cancelled)()
    expect(later).not.toHaveBeenCalled()
    press("keydown", { key: "Escape" })
    expect(later).toHaveBeenCalledOnce()
    expect(cancelled).not.toHaveBeenCalled()
  })

  it("drops a held key's repeats after the cover closes, until it is released", () => {
    launch(350)
    mountApp()
    press("keydown", { key: "Escape" })
    expect(press("keydown", { key: "Escape", repeat: true })).toBe(true)
    expect(app).not.toHaveBeenCalled()
    press("keyup", { key: "Escape" })
    expect(press("keydown", { key: "Escape", repeat: true })).toBe(false)
    expect(app).toHaveBeenCalledOnce()
  })

  // Alt+Enter skips the launch; people often let go of Alt before Enter. The
  // Enter still repeating must not reach the composer and send the restored
  // draft, while a new key pressed after that goes to the app as usual.
  it("keeps dropping a held key's repeats after another key is released first", () => {
    launch(352)
    mountApp()
    press("keydown", { key: "Alt", code: "AltLeft", altKey: true })
    press("keydown", { key: "Enter", code: "Enter", altKey: true })
    expect(covered()).toBe(false)
    press("keyup", { key: "Alt", code: "AltLeft" })
    expect(press("keydown", { key: "Enter", code: "Enter", repeat: true })).toBe(true)
    expect(app).not.toHaveBeenCalled()
    press("keyup", { key: "Enter", code: "Enter" })
    expect(press("keydown", { key: "Enter", code: "Enter", repeat: true })).toBe(false)
    expect(app).toHaveBeenCalledOnce()
  })

  it("lets an unrelated repeating key reach the app while another is held", () => {
    launch(353)
    mountApp()
    press("keydown", { key: "Escape", code: "Escape" })
    expect(press("keydown", { key: "a", code: "KeyA", repeat: true })).toBe(false)
    expect(app).toHaveBeenCalledOnce()
    expect(press("keydown", { key: "Escape", code: "Escape", repeat: true })).toBe(true)
  })

  it("a fresh press releases the key whose keyup was lost", () => {
    launch(351)
    mountApp()
    press("keydown", { key: "Enter", metaKey: true })
    expect(press("keydown", { key: "Escape" })).toBe(false)
    expect(app).toHaveBeenCalledOnce()
  })

  // The cover opens before /api/meta answers. When the saved theme differs
  // from the system one, the root class flips while covered.
  it("swaps the wordmark when the saved theme lands while covered", async () => {
    const root = document.documentElement
    root.classList.remove("dark")
    launch(370)
    const img = cover()!.querySelector("img")!
    expect(img.getAttribute("src")).toBe("/fofa-one-launch-light.svg")
    root.classList.add("dark")
    await vi.waitFor(() => expect(img.getAttribute("src")).toBe("/fofa-one-launch-dark.svg"))
    root.classList.remove("dark")
  })

  it("cleans up when the launch image fails to load", () => {
    launch(360)
    const img = cover()?.querySelector("img")
    expect(img).toBeTruthy()
    img!.onerror?.(new Event("error"))
    expect(covered()).toBe(false)
  })

  it("always closes at the ceiling even if no animation settles", () => {
    vi.useFakeTimers()
    try {
      launch(361)
      const restore = vi.fn()
      afterBrandLaunch(restore)
      vi.advanceTimersByTime(5000)
      expect(covered()).toBe(false)
      expect(restore).toHaveBeenCalledOnce()
    } finally {
      vi.useRealTimers()
    }
  })

  it("survives when reading window.sessionStorage throws SecurityError", () => {
    const desc = Object.getOwnPropertyDescriptor(window, "sessionStorage")
    Object.defineProperty(window, "sessionStorage", {
      configurable: true,
      get() {
        throw new DOMException("blocked", "SecurityError")
      },
    })
    try {
      window.history.replaceState({}, "", "/")
      expect(() => showBrandLaunch()).not.toThrow()
      expect(covered()).toBe(false)

      expect(() => launch(370)).not.toThrow()
      expect(covered()).toBe(true)
      press("keydown", { key: "Escape" })
      expect(covered()).toBe(false)
    } finally {
      if (desc) Object.defineProperty(window, "sessionStorage", desc)
    }
  })
})
