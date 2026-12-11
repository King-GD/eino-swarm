import { afterEach, describe, expect, it } from "vitest"

import {
  activeWorkbenchTab,
  dismissWorkbenchOnEscape,
  sameFileLocation,
  useWorkspaceWorkbench,
  workbenchTabId,
} from "./workspace-workbench"

afterEach(() => {
  useWorkspaceWorkbench.getState().syncThread(undefined)
})

describe("workspace workbench store", () => {
  it("reuses a single unpinned preview tab on single click and keeps pinned tabs", () => {
    const store = useWorkspaceWorkbench.getState()
    const first = store.openFile("th_1", "a.md")
    expect(first.pinned).toBe(false)
    expect(useWorkspaceWorkbench.getState().tabs).toHaveLength(1)

    const second = store.openFile("th_1", "b.md")
    expect(second.pinned).toBe(false)
    expect(useWorkspaceWorkbench.getState().tabs.map((t) => t.path)).toEqual(["b.md"])

    store.pinTab(second.id)
    expect(useWorkspaceWorkbench.getState().tabs[0].pinned).toBe(true)

    const third = store.openFile("th_1", "c.md")
    expect(useWorkspaceWorkbench.getState().tabs.map((t) => [t.path, t.pinned])).toEqual([
      ["b.md", true],
      ["c.md", false],
    ])
    expect(useWorkspaceWorkbench.getState().activeTabId).toBe(third.id)

    // Opening an already-open preview tab with pin=true upgrades it in place.
    store.openFile("th_1", "c.md", { pin: true })
    expect(useWorkspaceWorkbench.getState().tabs.map((t) => [t.path, t.pinned])).toEqual([
      ["b.md", true],
      ["c.md", true],
    ])
  })

  it("distinguishes identical paths across task and project scopes", () => {
    const store = useWorkspaceWorkbench.getState()
    const taskTab = store.openFile("th_1", "report.md", {
      location: { scope: "task", root: "task-root" },
      pin: true,
    })
    const projectTab = store.openFile("th_1", "report.md", {
      location: { scope: "project", root: "proj-root" },
      pin: true,
    })
    expect(taskTab.id).not.toBe(projectTab.id)
    expect(workbenchTabId("th_1", "report.md", { scope: "task" })).not.toBe(
      workbenchTabId("th_1", "report.md", { scope: "project" }),
    )
    expect(sameFileLocation({ scope: "task", root: "r1" }, { scope: "task", root: "r1" })).toBe(true)
    expect(sameFileLocation({ scope: "task", root: "r1" }, { scope: "project", root: "r1" })).toBe(false)
    expect(useWorkspaceWorkbench.getState().tabs).toHaveLength(2)
  })

  it("distinguishes same-named project files from listings without a root token", () => {
    const store = useWorkspaceWorkbench.getState()
    const projectLoc = { scope: "project" as const }
    const first = store.openFile("th_1", "report.md", {
      location: projectLoc,
      citeRoot: "/old-workspace",
      pin: true,
    })
    const second = store.openFile("th_1", "report.md", {
      location: projectLoc,
      citeRoot: "/new-workspace",
    })

    expect(second.id).not.toBe(first.id)
    expect(useWorkspaceWorkbench.getState().tabs).toEqual([first, second])
    expect(sameFileLocation(first.location, second.location, first.citeRoot, second.citeRoot)).toBe(false)
    expect(sameFileLocation(first.location, projectLoc, first.citeRoot, "/old-workspace")).toBe(true)
  })

  it("activates a neighbor when closing the active tab and resets expanded when empty", () => {
    const store = useWorkspaceWorkbench.getState()
    const a = store.openFile("th_1", "a.md", { pin: true })
    const b = store.openFile("th_1", "b.md", { pin: true })
    const c = store.openFile("th_1", "c.md", { pin: true })
    store.setExpanded(true)
    expect(useWorkspaceWorkbench.getState().expanded).toBe(true)

    store.selectTab(b.id)
    store.closeTab(b.id)
    expect(useWorkspaceWorkbench.getState().activeTabId).toBe(c.id)

    store.closeOtherTabs(a.id)
    expect(useWorkspaceWorkbench.getState().tabs.map((t) => t.path)).toEqual(["a.md"])
    expect(useWorkspaceWorkbench.getState().activeTabId).toBe(a.id)

    store.closeTab(a.id)
    expect(useWorkspaceWorkbench.getState().tabs).toHaveLength(0)
    expect(useWorkspaceWorkbench.getState().activeTabId).toBeUndefined()
    expect(useWorkspaceWorkbench.getState().expanded).toBe(false)
  })

  it("clears tabs and fullscreen state when switching threads", () => {
    const store = useWorkspaceWorkbench.getState()
    store.openFile("th_1", "a.md", { pin: true })
    store.setExpanded(true)
    expect(activeWorkbenchTab(useWorkspaceWorkbench.getState(), "th_1")?.path).toBe("a.md")
    expect(activeWorkbenchTab(useWorkspaceWorkbench.getState(), "th_2")).toBeUndefined()

    store.syncThread("th_2")
    expect(useWorkspaceWorkbench.getState().tabs).toHaveLength(0)
    expect(useWorkspaceWorkbench.getState().expanded).toBe(false)
  })

  it("stores split-tree user preference independently of layout width", () => {
    const store = useWorkspaceWorkbench.getState()
    store.openFile("th_1", "a.md")
    expect(useWorkspaceWorkbench.getState().treeOpen).toBe(true)

    store.toggleTree()
    expect(useWorkspaceWorkbench.getState().treeOpen).toBe(false)

    store.setTreeOpen(true)
    expect(useWorkspaceWorkbench.getState().treeOpen).toBe(true)
  })

  it("dismisses inline workbench on Escape except when an input or open menu owns Escape", () => {
    const store = useWorkspaceWorkbench.getState()
    store.openFile("th_1", "a.md")

    const input = document.createElement("textarea")
    expect(dismissWorkbenchOnEscape(input, "th_1")).toBe(false)
    expect(useWorkspaceWorkbench.getState().tabs).toHaveLength(1)

    const openMenu = document.createElement("div")
    openMenu.setAttribute("role", "menu")
    openMenu.setAttribute("data-state", "open")
    document.body.appendChild(openMenu)
    try {
      const button = document.createElement("button")
      expect(dismissWorkbenchOnEscape(button, "th_1")).toBe(false)
      expect(useWorkspaceWorkbench.getState().tabs).toHaveLength(1)
    } finally {
      openMenu.remove()
    }

    const button = document.createElement("button")
    expect(dismissWorkbenchOnEscape(button, "th_1")).toBe(true)
    expect(useWorkspaceWorkbench.getState().tabs).toHaveLength(0)
  })

  it("closes tabs matching a deleted workspace file without affecting other scopes or threads", () => {
    const store = useWorkspaceWorkbench.getState()
    const projectTab = store.openFile("th_1", "uploads/a.md", {
      location: { scope: "project", root: "proj-root" },
      pin: true,
    })
    store.openFile("th_1", "uploads/a.md", {
      location: { scope: "task", root: "task-root" },
      pin: true,
    })
    const implicitTaskTab = store.openFile("th_1", "uploads/b.md", { pin: true })
    store.setExpanded(true)

    // Deleting task uploads/a.md closes only the task tab, keeping project uploads/a.md and task uploads/b.md.
    store.closeDeletedPath("th_1", "uploads/a.md", { scope: "task", root: "task-root" })
    expect(useWorkspaceWorkbench.getState().tabs.map((t) => t.id)).toEqual([
      projectTab.id,
      implicitTaskTab.id,
    ])

    // Deleting task uploads/b.md also matches a task tab opened before fileView.root was populated.
    store.closeDeletedPath("th_1", "uploads/b.md", { scope: "task", root: "task-root" })
    expect(useWorkspaceWorkbench.getState().tabs.map((t) => t.id)).toEqual([projectTab.id])
  })
})
