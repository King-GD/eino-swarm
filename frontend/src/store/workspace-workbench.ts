import { create } from "zustand"

import type { FileLocation } from "@/lib/types"

export type WorkbenchFileTab = {
  id: string
  threadId: string
  path: string
  location?: FileLocation
  /** Frozen project directory from the listing that opened this project file. */
  citeRoot?: string
  pinned: boolean
}

type OpenOptions = {
  location?: FileLocation
  citeRoot?: string
  pin?: boolean
}

export type DeletedWorkspaceFile = {
  seq: number
  threadId: string
  path: string
  location?: FileLocation
}

type WorkbenchState = {
  threadId?: string
  tabs: WorkbenchFileTab[]
  activeTabId?: string
  /** User preference for whether the split file tree is open when panel width permits. */
  treeOpen: boolean
  expanded: boolean
  lastDeleted?: DeletedWorkspaceFile
  syncThread: (threadId?: string) => void
  openFile: (threadId: string, path: string, options?: OpenOptions) => WorkbenchFileTab
  selectTab: (id: string) => void
  pinTab: (id: string) => void
  closeTab: (id: string) => void
  closeDeletedPath: (threadId: string, path: string, location?: FileLocation) => void
  closeOtherTabs: (id: string) => void
  closeAll: () => void
  setTreeOpen: (open: boolean) => void
  toggleTree: () => void
  setExpanded: (expanded: boolean) => void
}

function fileLocationIdentity(location?: FileLocation, citeRoot?: string): string {
  return location?.root || citeRoot || ""
}

export function workbenchTabId(
  threadId: string,
  path: string,
  location?: FileLocation,
  citeRoot?: string,
): string {
  return JSON.stringify([threadId, location?.scope ?? "task", fileLocationIdentity(location, citeRoot), path])
}

export function sameFileLocation(
  a?: FileLocation,
  b?: FileLocation,
  aCiteRoot?: string,
  bCiteRoot?: string,
): boolean {
  return (
    (a?.scope ?? "task") === (b?.scope ?? "task") &&
    fileLocationIdentity(a, aCiteRoot) === fileLocationIdentity(b, bCiteRoot)
  )
}

export function matchesDeletedFile(
  item: { threadId: string; path: string; location?: FileLocation },
  deleted: { threadId: string; path: string; location?: FileLocation },
): boolean {
  if (item.threadId !== deleted.threadId) return false
  if ((item.location?.scope ?? "task") !== (deleted.location?.scope ?? "task")) return false
  if (item.location?.root && deleted.location?.root && item.location.root !== deleted.location.root) {
    return false
  }
  return item.path === deleted.path || item.path.startsWith(`${deleted.path}/`)
}

export function activeWorkbenchTab(
  state: Pick<WorkbenchState, "threadId" | "tabs" | "activeTabId">,
  threadId?: string,
): WorkbenchFileTab | undefined {
  if (!threadId || state.threadId !== threadId || state.tabs.length === 0) return undefined
  return state.tabs.find((tab) => tab.id === state.activeTabId) ?? state.tabs[0]
}

/** Close the active inline workbench tab on Escape unless an input or overlay owns it. */
export function dismissWorkbenchOnEscape(
  target: EventTarget | null,
  threadId?: string,
): boolean {
  const el = target instanceof Element ? target : null
  if (el?.closest("input, textarea, [contenteditable='true'], [role='menu'], [role='listbox'], [role='dialog'], [role='alertdialog']")) {
    return false
  }
  const doc = el?.ownerDocument ?? (typeof document !== "undefined" ? document : null)
  if (doc?.querySelector('[role="menu"][data-state="open"], [role="listbox"][data-state="open"], [role="alertdialog"][data-state="open"]')) {
    return false
  }
  const state = useWorkspaceWorkbench.getState()
  const activeTab = activeWorkbenchTab(state, threadId)
  if (state.expanded || !activeTab) return false
  state.closeTab(activeTab.id)
  return true
}

const emptyReset = {
  tabs: [] as WorkbenchFileTab[],
  activeTabId: undefined as string | undefined,
  treeOpen: true,
  expanded: false,
}

export const useWorkspaceWorkbench = create<WorkbenchState>((set, get) => ({
  threadId: undefined,
  ...emptyReset,

  syncThread: (threadId) => {
    if (get().threadId === threadId) return
    set({ threadId, ...emptyReset })
  },

  openFile: (threadId, path, options) => {
    const pin = Boolean(options?.pin)
    const location = options?.location
    const citeRoot = options?.citeRoot
    const id = workbenchTabId(threadId, path, location, citeRoot)
    let opened: WorkbenchFileTab = { id, threadId, path, location, citeRoot, pinned: pin }
    set((state) => {
      const sameThread = state.threadId === threadId
      const currentTabs = sameThread ? state.tabs : []
      const base = sameThread ? {} : { treeOpen: true, expanded: false }
      const existingIndex = currentTabs.findIndex((tab) => tab.id === id)
      if (existingIndex >= 0) {
        const existing = currentTabs[existingIndex]
        const nextPinned = existing.pinned || pin
        const nextCiteRoot = citeRoot ?? existing.citeRoot
        opened =
          nextPinned === existing.pinned && nextCiteRoot === existing.citeRoot
            ? existing
            : { ...existing, pinned: nextPinned, citeRoot: nextCiteRoot }
        const tabs =
          opened === existing
            ? currentTabs
            : currentTabs.map((tab, i) => (i === existingIndex ? opened : tab))
        return { ...base, threadId, tabs, activeTabId: id }
      }
      if (!pin) {
        const previewIndex = currentTabs.findIndex((tab) => !tab.pinned)
        if (previewIndex >= 0) {
          const tabs = currentTabs.map((tab, i) => (i === previewIndex ? opened : tab))
          return { ...base, threadId, tabs, activeTabId: id }
        }
      }
      return {
        ...base,
        threadId,
        tabs: [...currentTabs, opened],
        activeTabId: id,
      }
    })
    return opened
  },

  selectTab: (id) => {
    set((state) => (
      state.tabs.some((tab) => tab.id === id) ? { activeTabId: id } : state
    ))
  },

  pinTab: (id) => {
    set((state) => {
      const target = state.tabs.find((tab) => tab.id === id)
      if (!target || target.pinned) return state
      return {
        tabs: state.tabs.map((tab) => (tab.id === id ? { ...tab, pinned: true } : tab)),
      }
    })
  },

  closeTab: (id) => {
    set((state) => {
      const index = state.tabs.findIndex((tab) => tab.id === id)
      if (index < 0) return state
      const tabs = state.tabs.filter((tab) => tab.id !== id)
      if (tabs.length === 0) {
        return { tabs: [], activeTabId: undefined, expanded: false }
      }
      const activeTabId = state.activeTabId === id
        ? tabs[Math.min(index, tabs.length - 1)].id
        : state.activeTabId
      return { tabs, activeTabId }
    })
  },

  closeDeletedPath: (threadId, path, location) => {
    if (!threadId || !path) return
    set((state) => {
      const seq = (state.lastDeleted?.seq ?? 0) + 1
      const lastDeleted: DeletedWorkspaceFile = { seq, threadId, path, location }
      if (state.threadId !== threadId || state.tabs.length === 0) {
        return { lastDeleted }
      }
      const tabs: WorkbenchFileTab[] = []
      let closedActiveIndex = -1
      state.tabs.forEach((tab) => {
        if (matchesDeletedFile(tab, lastDeleted)) {
          if (tab.id === state.activeTabId) closedActiveIndex = tabs.length
          return
        }
        tabs.push(tab)
      })
      if (tabs.length === state.tabs.length) {
        return { lastDeleted }
      }
      if (tabs.length === 0) {
        return { tabs: [], activeTabId: undefined, expanded: false, lastDeleted }
      }
      const activeTabId = closedActiveIndex >= 0
        ? tabs[Math.min(closedActiveIndex, tabs.length - 1)].id
        : state.activeTabId
      return { tabs, activeTabId, lastDeleted }
    })
  },

  closeOtherTabs: (id) => {
    set((state) => {
      const kept = state.tabs.find((tab) => tab.id === id)
      if (!kept) return state
      return { tabs: [kept], activeTabId: kept.id }
    })
  },

  closeAll: () => {
    set({ tabs: [], activeTabId: undefined, expanded: false })
  },

  setTreeOpen: (open) => {
    set((state) => (state.treeOpen === open ? state : { treeOpen: open }))
  },

  toggleTree: () => {
    set((state) => ({ treeOpen: !state.treeOpen }))
  },

  setExpanded: (expanded) => {
    set((state) => {
      const next = expanded && state.tabs.length > 0
      return state.expanded === next ? state : { expanded: next }
    })
  },
}))
