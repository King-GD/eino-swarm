import { beforeEach, describe, expect, it, vi } from "vitest"
import {
  computeLandingTransform,
  isRecoveryLaunch,
  shouldPlayBrandLaunch,
  showBrandLaunch,
} from "./brand-launch"

describe("brand-launch", () => {
  beforeEach(() => {
    document.body.innerHTML = `<div id="root"></div>`
    sessionStorage.clear()
    window.history.replaceState({}, "", "/")
  })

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

  it("computes optical landing transform cleanly", () => {
    const result = computeLandingTransform(
      { left: 100, top: 100, width: 920, height: 370 },
      { left: 16, top: 40, width: 108, height: 28 },
    )
    expect(Number.isFinite(result.dx)).toBe(true)
    expect(Number.isFinite(result.dy)).toBe(true)
    expect(result.scale).toBeGreaterThan(0)
    expect(result.scale).toBeLessThan(1)
  })

  it("dismisses immediately on click or Escape so the splash never traps input", () => {
    window.history.replaceState({}, "", "/?shell=desktop&pid=303")
    showBrandLaunch()
    const lockup = document.querySelector(".fofa-launch-lockup")
    expect(lockup).not.toBeNull()
    lockup!.dispatchEvent(new MouseEvent("click", { bubbles: true, cancelable: true }))
    expect(document.querySelector(".fofa-one-launch")).toBeNull()

    window.history.replaceState({}, "", "/?shell=desktop&pid=304")
    showBrandLaunch()
    expect(document.querySelector(".fofa-one-launch")).not.toBeNull()
    window.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape", cancelable: true }))
    window.dispatchEvent(new KeyboardEvent("keyup", { key: "Escape", cancelable: true }))
    expect(document.querySelector(".fofa-one-launch")).toBeNull()
  })

  const press = (type: "keydown" | "keyup", init: KeyboardEventInit) => {
    const event = new KeyboardEvent(type, { cancelable: true, ...init })
    window.dispatchEvent(event)
    return event.defaultPrevented
  }
  const covered = () => document.querySelector(".fofa-one-launch") !== null

  for (const mod of ["altKey", "metaKey", "ctrlKey"] as const) {
    it(`waits for the key after ${mod} and consumes a modified Enter through release`, () => {
      window.history.replaceState({}, "", `/?shell=desktop&pid=31${["altKey", "metaKey", "ctrlKey"].indexOf(mod)}`)
      showBrandLaunch()
      const modifier = { altKey: "Alt", metaKey: "Meta", ctrlKey: "Control" }[mod]
      expect(press("keydown", { key: modifier, code: `${modifier}Left`, [mod]: true })).toBe(false)
      expect(covered()).toBe(true)
      expect(press("keydown", { key: "Enter", code: "Enter", [mod]: true })).toBe(true)
      expect(covered()).toBe(false)
      expect(press("keyup", { key: "Enter", code: "Enter", [mod]: true })).toBe(true)
      expect(press("keydown", { key: "Enter", code: "Enter" })).toBe(false)
    })
  }

  it("lets an app shortcut through and reveals the workspace", () => {
    window.history.replaceState({}, "", "/?shell=desktop&pid=313")
    showBrandLaunch()
    expect(press("keydown", { key: "Meta", code: "MetaLeft", metaKey: true })).toBe(false)
    expect(covered()).toBe(true)
    expect(press("keydown", { key: "k", code: "KeyK", metaKey: true })).toBe(false)
    expect(covered()).toBe(false)
  })

  it("reveals the workspace before an Option edit reaches the draft", () => {
    window.history.replaceState({}, "", "/?shell=desktop&pid=314")
    showBrandLaunch()
    expect(press("keydown", { key: "Alt", code: "AltLeft", altKey: true })).toBe(false)
    expect(covered()).toBe(true)
    expect(press("keydown", { key: "Backspace", code: "Backspace", altKey: true })).toBe(false)
    expect(covered()).toBe(false)
  })

  it("consumes Option+Space by its physical key even when it types a no-break space", () => {
    window.history.replaceState({}, "", "/?shell=desktop&pid=315")
    showBrandLaunch()
    expect(press("keydown", { key: "Alt", code: "AltLeft", altKey: true })).toBe(false)
    expect(covered()).toBe(true)
    // macOS US/ABC layouts report Option+Space as key U+00A0, code Space.
    expect(press("keydown", { key: " ", code: "Space", altKey: true })).toBe(true)
    expect(covered()).toBe(false)
    expect(press("keyup", { key: " ", code: "Space", altKey: true })).toBe(true)
    expect(press("keydown", { key: " ", code: "Space" })).toBe(false)
  })

  for (const [label, init] of [
    ["Backspace", { key: "Backspace", code: "Backspace" }],
    ["Delete", { key: "Delete", code: "Delete" }],
    ["a printable character", { key: "a", code: "KeyA" }],
  ] as const) {
    it(`reveals the draft before ${label} edits it`, () => {
      window.history.replaceState({}, "", `/?shell=desktop&pid=32${label.length}`)
      showBrandLaunch()
      expect(covered()).toBe(true)
      expect(press("keydown", init)).toBe(false)
      expect(covered()).toBe(false)
      expect(press("keyup", init)).toBe(false)
    })
  }

  it("reveals on compositionstart so WebKit's confirming Enter reaches the composer", () => {
    window.history.replaceState({}, "", "/?shell=desktop&pid=330")
    showBrandLaunch()
    const start = new CompositionEvent("compositionstart", { bubbles: true, cancelable: true })
    window.dispatchEvent(start)
    expect(start.defaultPrevented).toBe(false)
    expect(covered()).toBe(false)
    window.dispatchEvent(new CompositionEvent("compositionend", { bubbles: true, data: "abc" }))
    // WebKit: compositionend first, then Enter with isComposing=false, keyCode 13.
    expect(press("keydown", { key: "Enter", code: "Enter", keyCode: 13 })).toBe(false)
    expect(press("keyup", { key: "Enter", code: "Enter", keyCode: 13 })).toBe(false)
  })

  it("cleans up when the launch image fails to load", () => {
    window.history.replaceState({}, "", "/?shell=desktop&pid=305")
    const spy = vi.spyOn(window, "setTimeout")
    showBrandLaunch()
    const img = document.querySelector(".fofa-one-launch img") as HTMLImageElement | null
    expect(img).not.toBeNull()
    img!.onerror?.(new Event("error"))
    expect(document.querySelector(".fofa-one-launch")).toBeNull()
    spy.mockRestore()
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
      expect(document.querySelector(".fofa-one-launch")).toBeNull()

      window.history.replaceState({}, "", "/?shell=desktop&pid=306")
      expect(() => showBrandLaunch()).not.toThrow()
      expect(document.querySelector(".fofa-one-launch")).not.toBeNull()
      window.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape", cancelable: true }))
      window.dispatchEvent(new KeyboardEvent("keyup", { key: "Escape", cancelable: true }))
      expect(document.querySelector(".fofa-one-launch")).toBeNull()
    } finally {
      if (desc) Object.defineProperty(window, "sessionStorage", desc)
    }
  })

  it("consumes dismissal clicks so obscured controls underneath are not activated", () => {
    const under = document.createElement("button")
    const onUnderClick = vi.fn()
    under.addEventListener("click", onUnderClick)
    document.body.append(under)

    window.history.replaceState({}, "", "/?shell=desktop&pid=307")
    showBrandLaunch()
    expect(document.querySelector(".fofa-one-launch")).not.toBeNull()

    const ev = new MouseEvent("click", { bubbles: true, cancelable: true })
    under.dispatchEvent(ev)
    expect(ev.defaultPrevented).toBe(true)
    expect(onUnderClick).not.toHaveBeenCalled()
    expect(document.querySelector(".fofa-one-launch")).toBeNull()
  })

  it("consumes a pointer release after the cover has finished", () => {
    const under = document.createElement("button")
    const onUnderClick = vi.fn()
    under.addEventListener("click", onUnderClick)
    document.body.append(under)

    window.history.replaceState({}, "", "/?shell=desktop&pid=308")
    showBrandLaunch()
    const cover = document.querySelector(".fofa-one-launch")!
    const pointer = (type: string) => Object.assign(
      new MouseEvent(type, { bubbles: true, cancelable: true, detail: 1 }),
      { isPrimary: true, pointerId: 21 },
    )
    cover.dispatchEvent(pointer("pointerdown"))
    cover.querySelector("img")?.onerror?.(new Event("error"))
    expect(cover.isConnected).toBe(false)

    const up = pointer("pointerup")
    under.dispatchEvent(up)
    expect(up.defaultPrevented).toBe(true)
    const click = pointer("click")
    under.dispatchEvent(click)
    expect(click.defaultPrevented).toBe(true)
    expect(onUnderClick).not.toHaveBeenCalled()

    under.click()
    expect(onUnderClick).toHaveBeenCalledOnce()
  })
})
