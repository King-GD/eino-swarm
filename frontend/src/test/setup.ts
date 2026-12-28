import { afterEach } from "vitest"

import "@testing-library/jest-dom/vitest"
import { applyLocale } from "@/lib/i18n"

/** Node 25 exposes a global `localStorage` that is not Web Storage (it wants
 *  `--localstorage-file`) and it shadows jsdom's. The app talks to
 *  `localStorage` for chrome preferences; give tests a Map. */
const memory = new Map<string, string>()
const storage: Storage = {
  getItem: (key) => memory.get(key) ?? null,
  setItem: (key, value) => {
    memory.set(key, value)
  },
  removeItem: (key) => {
    memory.delete(key)
  },
  clear: () => memory.clear(),
  key: (index) => [...memory.keys()][index] ?? null,
  get length() {
    return memory.size
  },
}
Object.defineProperty(globalThis, "localStorage", {
  value: storage,
  configurable: true,
  writable: true,
})
if (typeof window !== "undefined") {
  Object.defineProperty(window, "localStorage", {
    value: storage,
    configurable: true,
    writable: true,
  })
}

class ResizeObserverStub {
  observe() {}
  unobserve() {}
  disconnect() {}
}
if (typeof globalThis.ResizeObserver === "undefined") {
  globalThis.ResizeObserver = ResizeObserverStub as typeof ResizeObserver
}

if (typeof Element !== "undefined") {
  Element.prototype.scrollIntoView = function () {}

  // jsdom has no native modal/fullscreen top layer. nwsapi 2.2.27 tries to
  // delegate these exact selectors back to Element.matches, which delegates
  // straight back to nwsapi. Floating UI probes :modal while positioning a
  // menu, so that recursion otherwise stalls real Radix interactions here.
  const matches = Element.prototype.matches
  Element.prototype.matches = function (selector: string) {
    if (selector === ":modal" || selector === ":fullscreen") return false
    return matches.call(this, selector)
  }
}

afterEach(async () => {
  memory.clear()
  applyLocale("en")
  // Imported lazily so a store test's `vi.mock("@/lib/api")` still wins.
  // A static import here would bind the real client before the mock exists.
  const { useApp } = await import("@/store/app")
  const { applyAppearance, defaultAppearance } = await import("@/lib/appearance")
  const { resetToasts } = await import("@/store/toasts")
  applyAppearance(defaultAppearance())
  const { act } = await import("@testing-library/react")
  const { setDeskDest } = await import("@/lib/desk-nav")
  const { resetScheduleInboxUI } = await import("@/store/schedule-inbox-ui")
  const { resetClientCatalog } = await import("@/components/app/local-clients")
  const { closeClient } = await import("@/lib/client-open")
  act(() => {
    resetToasts()
    closeClient()
    setDeskDest("projects")
    resetScheduleInboxUI()
    resetClientCatalog()
    useApp.setState({
      locale: "en",
      theme: "system",
      ...defaultAppearance(),
      schedules: [],
      scheduleListStatus: "loading",
      runningNowIds: new Set(),
      scheduleUnread: 0,
      scheduleInboxOpen: false,
    })
  })
})
