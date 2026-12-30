import { Activity, useState } from "react"
import { cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react"
import userEvent from "@testing-library/user-event"
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest"

import { FilesTab } from "./files-tab"
import { RightPanel } from "./panel"
import { WorkspaceFilePreview } from "./workspace-file-preview"
import { readFilePreview } from "@/lib/file-preview"
import { emptyTranscript } from "@/lib/transcript"
import type { FileEntry } from "@/lib/types"
import { useApp } from "@/store/app"
import { useWorkspaceWorkbench } from "@/store/workspace-workbench"

vi.mock("@/lib/file-preview", async (importOriginal) => {
  const actual = await importOriginal<typeof import("@/lib/file-preview")>()
  return { ...actual, readFilePreview: vi.fn() }
})

function entry(path: string, dir = false): FileEntry {
  const slash = path.lastIndexOf("/")
  return {
    path,
    name: slash < 0 ? path : path.slice(slash + 1),
    size: dir ? 0 : 12,
    dir,
    modified: "2026-01-01T00:00:00Z",
  }
}

const files: FileEntry[] = [
  entry("alpha.md"),
  entry("beta.ts"),
  entry("gamma.md"),
]

function setViewport(width: number) {
  Object.defineProperty(window, "innerWidth", { configurable: true, writable: true, value: width })
  window.matchMedia = vi.fn().mockImplementation((query: string) => {
    const match = /\(min-width:\s*(\d+)px\)/.exec(query)
    const matches = match ? width >= Number(match[1]) : false
    return {
      matches,
      media: query,
      onchange: null,
      addEventListener: vi.fn(),
      removeEventListener: vi.fn(),
      addListener: vi.fn(),
      removeListener: vi.fn(),
      dispatchEvent: vi.fn(),
    } as unknown as MediaQueryList
  })
}

beforeEach(() => {
  localStorage.clear()
  setViewport(1280)
  useWorkspaceWorkbench.getState().syncThread(undefined)
  useApp.setState({
    activeId: "th_wb",
    locale: "en",
    fileScope: "task",
    fileView: undefined,
    files,
    meta: undefined,
  })
  vi.mocked(readFilePreview).mockReset().mockImplementation(async (_tid, path) => ({
    kind: "text",
    text: path.endsWith(".md") ? `# Heading ${path}\n` : `export const file = "${path}"\n`,
  }))
})

afterEach(() => {
  cleanup()
  vi.restoreAllMocks()
  useWorkspaceWorkbench.getState().syncThread(undefined)
  useApp.setState({ activeId: undefined, files: [], fileView: undefined, fileScope: "task", meta: undefined })
})

function renderWorkbench(extra?: {
  onCiteFile?: (path: string, location?: unknown, citeRoot?: string) => void
  onOpenWorkbench?: () => void
}) {
  const onCiteFile = extra?.onCiteFile ?? vi.fn()
  const onOpenWorkbench = extra?.onOpenWorkbench ?? vi.fn()
  const view = render(
    <WorkspaceFilePreview workbench={{ wide: true, visible: true, open: onOpenWorkbench }} onCiteFile={onCiteFile}>
      <RightPanel
        tab="files"
        onTabChange={vi.fn()}
        transcript={emptyTranscript()}
        onSelectAgent={vi.fn()}
        files={files}
        workspace="/tmp/ws"
        turns={[]}
        threadId="th_wb"
        onUpload={vi.fn().mockResolvedValue(undefined)}
        onDeleteFile={vi.fn()}
        onRefreshFiles={vi.fn()}
        onReveal={vi.fn()}
        onCiteFile={onCiteFile}
      />
    </WorkspaceFilePreview>,
  )
  return { ...view, onCiteFile, onOpenWorkbench }
}

describe("Right-panel multi-tab file workbench", () => {
  it("opens preview tabs inline, pins via button or double-click, toggles split tree, cites and expands", async () => {
    const { onCiteFile, onOpenWorkbench } = renderWorkbench()

    // Single click from the file tree opens a preview tab while keeping the split tree visible
    // so a real double-click gesture still hits the clicked row.
    fireEvent.click(screen.getByRole("treeitem", { name: "alpha.md" }))
    expect(onOpenWorkbench).toHaveBeenCalledTimes(1)
    const preview = await screen.findByTestId("file-preview")
    expect(within(preview).getByRole("heading", { name: "Heading alpha.md" })).toBeInTheDocument()
    expect(screen.queryByRole("dialog")).not.toBeInTheDocument()
    expect(screen.getByTestId("panel-files-count")).toHaveTextContent("1")
    expect(screen.getByTestId("workbench-tree-pane")).toBeInTheDocument()

    const tabs = screen.getAllByTestId("workbench-tab")
    expect(tabs).toHaveLength(1)
    expect(tabs[0]).toHaveAttribute("data-pinned", "false")
    expect(within(tabs[0]).getByRole("button", { name: "Pin alpha.md" })).toHaveAttribute("data-button-variant", "ghost")
    expect(within(tabs[0]).getByRole("button", { name: "Close alpha.md" })).toHaveAttribute("data-button-variant", "ghost")

    // Toggle split tree closed and back open, then single-click another file -> reuses preview tab.
    fireEvent.click(screen.getByTestId("workbench-toggle-tree"))
    expect(screen.queryByTestId("workbench-tree-pane")).not.toBeInTheDocument()
    fireEvent.click(screen.getByTestId("workbench-toggle-tree"))
    expect(screen.getByTestId("workbench-tree-pane")).toBeInTheDocument()
    fireEvent.click(screen.getByRole("treeitem", { name: "beta.ts" }))
    expect(await screen.findByTestId("file-source")).toHaveTextContent('export const file = "beta.ts"')
    expect(screen.getAllByTestId("workbench-tab")).toHaveLength(1)
    expect(screen.getByTestId("workbench-tab")).toHaveAttribute("data-path", "beta.ts")

    // Pin beta.ts via its pin button, then single-click alpha.md -> 2 tabs coexist.
    fireEvent.click(screen.getByTestId("workbench-tab-pin"))
    expect(screen.getByTestId("workbench-tab")).toHaveAttribute("data-pinned", "true")
    fireEvent.click(screen.getByRole("treeitem", { name: "alpha.md" }))
    await screen.findByRole("heading", { name: "Heading alpha.md" })
    expect(screen.getAllByTestId("workbench-tab")).toHaveLength(2)
    expect(screen.getByTestId("panel-files-count")).toHaveTextContent("2")

    // Double-click gamma.md in the tree -> opens directly as pinned (3 tabs total).
    fireEvent.doubleClick(screen.getByRole("treeitem", { name: "gamma.md" }))
    await screen.findByRole("heading", { name: "Heading gamma.md" })
    expect(screen.getAllByTestId("workbench-tab")).toHaveLength(3)
    expect(screen.getAllByTestId("workbench-tab")[2]).toHaveAttribute("data-pinned", "true")

    // Cite button inserts @path with its location without closing the tab.
    fireEvent.click(screen.getByRole("button", { name: "Cite @path in message" }))
    expect(onCiteFile).toHaveBeenCalledWith("gamma.md", undefined, undefined)
    expect(screen.getAllByTestId("workbench-tab")).toHaveLength(3)

    // Full-screen expand opens exactly one data-testid="file-preview" inside the dialog,
    // and Escape returns focus inside the inline workbench so Ctrl+W closes the active tab.
    fireEvent.click(screen.getByRole("button", { name: "Open full-screen preview" }))
    expect(await screen.findByRole("dialog")).toBeInTheDocument()
    expect(screen.getAllByTestId("file-preview")).toHaveLength(1)
    fireEvent.keyDown(document.activeElement ?? document.body, { key: "Escape" })
    await waitFor(() => expect(screen.queryByRole("dialog")).not.toBeInTheDocument())
    expect(screen.getAllByTestId("workbench-tab")).toHaveLength(3)
    expect(screen.getAllByTestId("file-preview")).toHaveLength(1)
    await waitFor(() =>
      expect(screen.getByRole("button", { name: "Open full-screen preview" })).toHaveFocus(),
    )

    // Cmd/Ctrl+W on the currently focused element inside the workbench closes the active tab.
    fireEvent.keyDown(document.activeElement!, { key: "w", ctrlKey: true })
    expect(screen.getAllByTestId("workbench-tab")).toHaveLength(2)

    // Middle-click closes a tab.
    fireEvent.mouseDown(screen.getAllByTestId("workbench-tab")[0], { button: 1 })
    expect(screen.getAllByTestId("workbench-tab")).toHaveLength(1)

    // Closing the last tab exits workbench mode back to the file tree.
    fireEvent.click(screen.getByTestId("workbench-tab-close"))
    expect(screen.queryByTestId("file-workbench")).not.toBeInTheDocument()
    expect(screen.queryByTestId("file-preview")).not.toBeInTheDocument()
  })

  it("moves focus and selection together when navigating file tabs with the keyboard", async () => {
    const user = userEvent.setup()
    renderWorkbench()
    fireEvent.doubleClick(screen.getByRole("treeitem", { name: "alpha.md" }))
    fireEvent.doubleClick(screen.getByRole("treeitem", { name: "beta.ts" }))
    const strip = within(screen.getByRole("tablist", { name: "Open files" }))
    const first = strip.getByRole("tab", { name: "alpha.md" })
    const second = strip.getByRole("tab", { name: "beta.ts" })

    await user.click(first)
    expect(first).toHaveFocus()
    await user.keyboard("{ArrowRight}")
    await waitFor(() => expect(second).toHaveFocus())
    expect(second).toHaveAttribute("aria-selected", "true")

    await user.keyboard("{Enter}")
    const preview = await screen.findByRole("tabpanel", { name: "beta.ts" })
    expect(within(preview).getByTestId("file-source")).toHaveTextContent('export const file = "beta.ts"')
  })

  it("keeps repeated close shortcuts in the workbench and returns focus to the tree after the last file", async () => {
    const user = userEvent.setup()
    renderWorkbench()
    const tree = screen.getByRole("tree")
    for (const name of ["alpha.md", "beta.ts", "gamma.md"]) {
      fireEvent.doubleClick(within(tree).getByRole("treeitem", { name }))
    }
    const pane = screen.getByRole("tabpanel", { name: "gamma.md" })
    const refresh = within(pane).getByRole("button", { name: "Refresh" })
    refresh.focus()
    expect(refresh).toHaveFocus()

    await user.keyboard("{Control>}w{/Control}")
    expect(screen.getByRole("tab", { name: "beta.ts", selected: true })).toHaveFocus()
    await user.keyboard("{Meta>}w{/Meta}")
    expect(screen.getByRole("tab", { name: "alpha.md", selected: true })).toHaveFocus()
    await user.keyboard("{Control>}w{/Control}")
    expect(screen.queryByTestId("file-workbench")).not.toBeInTheDocument()
    expect(tree).toHaveFocus()
  })

  it("leaves focus on a surviving control when closing a file does not remove it", async () => {
    const user = userEvent.setup()
    renderWorkbench()
    fireEvent.doubleClick(screen.getByRole("treeitem", { name: "alpha.md" }))
    fireEvent.doubleClick(screen.getByRole("treeitem", { name: "beta.ts" }))
    const toggle = screen.getByTestId("workbench-toggle-tree")
    toggle.focus()
    await user.keyboard("{Control>}w{/Control}")
    expect(screen.getByRole("tab", { name: "alpha.md", selected: true })).toBeInTheDocument()
    expect(toggle).toHaveFocus()
  })

  it("falls back to the full-screen modal below the docked side-panel breakpoint (< 1120px)", async () => {
    setViewport(1024)
    render(
      <WorkspaceFilePreview workbench={{ wide: false, visible: false }}>
        <FilesTab
          files={files}
          workspace="/tmp/ws"
          threadId="th_wb"
          canReveal={false}
          onUpload={vi.fn()}
          onDelete={vi.fn()}
          onRefresh={vi.fn()}
          onReveal={vi.fn()}
        />
      </WorkspaceFilePreview>,
    )
    fireEvent.click(screen.getByRole("treeitem", { name: "alpha.md" }))
    expect(await screen.findByRole("dialog")).toBeInTheDocument()
    expect(screen.getByTestId("file-preview")).toBeInTheDocument()
    expect(await screen.findByRole("heading", { name: "Heading alpha.md" })).toBeInTheDocument()
  })

  it("opens immediately on single click, pins when a shifted second click lands outside the tree, and forwards project citeRoot", async () => {
    const onCiteFile = vi.fn()
    render(
      <WorkspaceFilePreview workbench={{ wide: true, visible: true }} onCiteFile={onCiteFile}>
        <RightPanel
          tab="files"
          onTabChange={vi.fn()}
          transcript={emptyTranscript()}
          onSelectAgent={vi.fn()}
          files={files}
          workspace="/work/my-proj"
          fileScope="project"
          fileView={{ root: "proj-root", isolated: false, has_project: true }}
          turns={[]}
          threadId="th_wb"
          onUpload={vi.fn().mockResolvedValue(undefined)}
          onDeleteFile={vi.fn()}
          onRefreshFiles={vi.fn()}
          onReveal={vi.fn()}
          onCiteFile={onCiteFile}
        />
      </WorkspaceFilePreview>,
    )
    const row = screen.getByRole("treeitem", { name: "alpha.md" })
    vi.spyOn(row, "getBoundingClientRect").mockReturnValue(new DOMRect(1000, 186, 300, 28))
    // First click opens synchronously in 0ms without waiting on a timer.
    fireEvent.click(row, { detail: 1, clientX: 1100, clientY: 200 })
    expect(screen.getByTestId("workbench-tab")).toHaveAttribute("data-pinned", "false")
    expect(screen.getByTestId("workbench-tree-pane")).toBeInTheDocument()

    // Second click of the double-click lands on the newly mounted preview toolbar at the same coordinates:
    // it pins alpha.md and swallows the stray click so the button underneath is not activated.
    const citeButton = await screen.findByRole("button", { name: "Cite @path in message" })
    fireEvent.mouseDown(citeButton, { button: 0, detail: 2, clientX: 1100, clientY: 200 })
    fireEvent.mouseUp(citeButton, { button: 0, detail: 2, clientX: 1100, clientY: 200 })
    fireEvent.click(citeButton, { button: 0, detail: 2, clientX: 1100, clientY: 200 })
    expect(screen.getByTestId("workbench-tab")).toHaveAttribute("data-pinned", "true")
    expect(onCiteFile).not.toHaveBeenCalled()

    // Intentional click on Cite works and forwards frozen citeRoot separately from API FileLocation.
    fireEvent.click(citeButton)
    expect(onCiteFile).toHaveBeenCalledWith(
      "alpha.md",
      { scope: "project", root: "proj-root" },
      "/work/my-proj",
    )
  })

  it("hides the split tree when the docked panel is clamped narrow (< 520px) and widens when manually toggled if room permits", async () => {
    setViewport(1120)
    let sidebarBoxWidth = 480
    class StubResizeObserver {
      private cb: ResizeObserverCallback
      constructor(cb: ResizeObserverCallback) {
        this.cb = cb
      }
      observe() {}
      unobserve() {}
      disconnect() {}
      trigger() {
        this.cb([], this as unknown as ResizeObserver)
      }
    }
    const observers: StubResizeObserver[] = []
    vi.stubGlobal(
      "ResizeObserver",
      class extends StubResizeObserver {
        constructor(cb: ResizeObserverCallback) {
          super(cb)
          observers.push(this)
        }
      },
    )

    render(
      <WorkspaceFilePreview workbench={{ wide: true, visible: true }}>
        <div>
          <aside
            data-workspace-sidebar=""
            ref={(el) => {
              if (el) {
                el.getBoundingClientRect = () =>
                  ({ width: sidebarBoxWidth, height: 800, top: 0, left: 0, right: sidebarBoxWidth, bottom: 800, x: 0, y: 0, toJSON: () => ({}) }) as DOMRect
              }
            }}
          />
          <RightPanel
            tab="files"
            onTabChange={vi.fn()}
            transcript={emptyTranscript()}
            onSelectAgent={vi.fn()}
            files={files}
            workspace="/tmp/ws"
            turns={[]}
            threadId="th_wb"
            onUpload={vi.fn().mockResolvedValue(undefined)}
            onDeleteFile={vi.fn()}
            onRefreshFiles={vi.fn()}
            onReveal={vi.fn()}
          />
        </div>
      </WorkspaceFilePreview>,
    )

    // At 1120px viewport with 480px sidebar, RightPanel clamps to 280px (< 520px).
    // Opening a file must NOT mount the 196px split tree or leave an 84px preview.
    expect(screen.getByTestId("side-panel")).toHaveStyle({ width: "280px" })
    fireEvent.click(screen.getByRole("treeitem", { name: "alpha.md" }))
    expect(await screen.findByTestId("file-preview")).toBeInTheDocument()
    expect(screen.queryByTestId("workbench-tree-pane")).not.toBeInTheDocument()
    expect(screen.getByTestId("workbench-toggle-tree")).toBeDisabled()

    // Collapsing the sidebar to 48px raises maxWidth to 712px; panel widens to 620px and reveals the split tree.
    sidebarBoxWidth = 48
    fireEvent(window, new Event("resize"))
    for (const obs of observers) obs.trigger()
    await waitFor(() => expect(screen.getByTestId("side-panel")).toHaveStyle({ width: "620px" }))
    expect(screen.getByTestId("workbench-tree-pane")).toBeInTheDocument()
    expect(screen.getByTestId("workbench-toggle-tree")).toBeEnabled()
  })

  it("keeps aria-controls targets mounted, disambiguates colliding tab names across scopes, and preserves scope-switch focus", async () => {
    function StatefulScopePanel() {
      const [scope, setScope] = useState<"task" | "project">("task")
      return (
        <WorkspaceFilePreview workbench={{ wide: true, visible: true }}>
          <RightPanel
            tab="files"
            onTabChange={vi.fn()}
            transcript={emptyTranscript()}
            onSelectAgent={vi.fn()}
            files={[entry("report.md")]}
            workspace="/work/my-proj"
            fileScope={scope}
            fileView={{
              root: scope === "project" ? "proj-root" : "task-root",
              isolated: scope === "task",
              has_project: true,
            }}
            onFileScope={setScope}
            turns={[]}
            threadId="th_wb"
            onUpload={vi.fn().mockResolvedValue(undefined)}
            onDeleteFile={vi.fn()}
            onRefreshFiles={vi.fn()}
            onReveal={vi.fn()}
          />
        </WorkspaceFilePreview>
      )
    }

    render(<StatefulScopePanel />)
    fireEvent.doubleClick(screen.getByRole("treeitem", { name: "report.md" }))
    await screen.findByTestId("file-preview")

    const projectScopeBtn = screen.getByRole("button", { name: "Project folder" })
    projectScopeBtn.focus()
    expect(projectScopeBtn).toHaveFocus()
    fireEvent.click(projectScopeBtn)
    // Switching scopes does not unmount the focused scope button.
    expect(projectScopeBtn).toHaveFocus()

    fireEvent.doubleClick(screen.getByRole("treeitem", { name: "report.md" }))
    const tabControls = screen.getAllByRole("tab", { name: /report\.md/ })
    expect(tabControls).toHaveLength(2)
    expect(tabControls.map((el) => el.textContent)).toEqual([
      "report.mdTask files",
      "report.mdProject folder",
    ])
    for (const tab of tabControls) {
      const targetId = tab.getAttribute("aria-controls")
      expect(targetId).toBeTruthy()
      expect(document.getElementById(targetId!)).not.toBeNull()
    }
    expect(screen.getByRole("button", { name: "Close report.md Task files" })).toBeInTheDocument()
    expect(screen.getByRole("button", { name: "Close report.md Project folder" })).toBeInTheDocument()

    // Two project roots sharing the same leaf folder name ("reports") still disambiguate by parent segments.
    const store = useWorkspaceWorkbench.getState()
    store.closeAll()
    store.openFile("th_wb", "report.md", {
      location: { scope: "project", root: "r-east" },
      citeRoot: "/clients/east/reports",
      pin: true,
    })
    store.openFile("th_wb", "report.md", {
      location: { scope: "project", root: "r-west" },
      citeRoot: "/clients/west/reports",
      pin: true,
    })
    expect(await screen.findByRole("button", { name: "Close report.md east/reports" })).toBeInTheDocument()
    expect(screen.getByRole("button", { name: "Close report.md west/reports" })).toBeInTheDocument()

    // Generated "#2" suffix never collides with a literal directory named "Q4 #2".
    store.closeAll()
    store.openFile("th_wb", "Q4 #2/report.md", {
      location: { scope: "task", root: "r-literal" },
      pin: true,
    })
    store.openFile("th_wb", "Q4/report.md", {
      location: { scope: "task", root: "r-q4-a" },
      pin: true,
    })
    store.openFile("th_wb", "Q4/report.md", {
      location: { scope: "task", root: "r-q4-b" },
      pin: true,
    })
    expect(await screen.findByRole("button", { name: "Close report.md Q4 #2" })).toBeInTheDocument()
    expect(screen.getByRole("button", { name: "Close report.md Q4" })).toBeInTheDocument()
    expect(screen.getByRole("button", { name: "Close report.md Q4 #3" })).toBeInTheDocument()
  })

  it("does not mis-pin or swallow a rapid second click that lands on an adjacent file row", async () => {
    renderWorkbench()
    const alpha = screen.getByRole("treeitem", { name: "alpha.md" })
    const beta = screen.getByRole("treeitem", { name: "beta.ts" })
    vi.spyOn(alpha, "getBoundingClientRect").mockReturnValue(new DOMRect(1000, 174, 300, 28))

    fireEvent.click(alpha, { detail: 1, clientX: 1100, clientY: 200 })
    expect(screen.getByTestId("workbench-tab")).toHaveAttribute("data-path", "alpha.md")
    expect(screen.getByTestId("workbench-tab")).toHaveAttribute("data-pinned", "false")

    // Four pixels away, but below the original row's lower edge at y=202.
    fireEvent.mouseDown(beta, { button: 0, detail: 2, clientX: 1100, clientY: 204 })
    fireEvent.mouseUp(beta, { button: 0, detail: 2, clientX: 1100, clientY: 204 })
    fireEvent.click(beta, { button: 0, detail: 2, clientX: 1100, clientY: 204 })

    expect(screen.getAllByTestId("workbench-tab")).toHaveLength(1)
    expect(screen.getByTestId("workbench-tab")).toHaveAttribute("data-path", "beta.ts")
  })

  it("exits full-screen preview and transfers focus to composer when citing @path from the modal", async () => {
    const onCiteFile = vi.fn()
    render(
      <WorkspaceFilePreview workbench={{ wide: true, visible: true }} onCiteFile={onCiteFile}>
        <div contentEditable role="textbox" data-testid="composer-input" />
        <RightPanel
          tab="files"
          onTabChange={vi.fn()}
          transcript={emptyTranscript()}
          onSelectAgent={vi.fn()}
          files={files}
          workspace="/tmp/ws"
          turns={[]}
          threadId="th_wb"
          onUpload={vi.fn().mockResolvedValue(undefined)}
          onDeleteFile={vi.fn()}
          onRefreshFiles={vi.fn()}
          onReveal={vi.fn()}
          onCiteFile={onCiteFile}
        />
      </WorkspaceFilePreview>,
    )

    fireEvent.click(screen.getByRole("treeitem", { name: "alpha.md" }))
    await screen.findByTestId("file-preview")
    fireEvent.click(screen.getByRole("button", { name: "Open full-screen preview" }))
    const dialog = await screen.findByRole("dialog")
    fireEvent.click(within(dialog).getByRole("button", { name: "Cite @path in message" }))

    await waitFor(() => expect(screen.queryByRole("dialog")).not.toBeInTheDocument())
    expect(screen.getAllByTestId("workbench-tab")).toHaveLength(1)
    await waitFor(() => expect(onCiteFile).toHaveBeenCalledWith("alpha.md", undefined, undefined))
    expect(screen.getByTestId("composer-input")).toHaveFocus()
  })

  it("resamples viewport width immediately when resuming RightPanel from hidden Activity", async () => {
    setViewport(1600)
    localStorage.setItem("zwai.panel.workbenchWidth", "850")
    useWorkspaceWorkbench.getState().openFile("th_wb", "alpha.md", { pin: true })

    const view = (visible: boolean) => (
      <Activity mode={visible ? "visible" : "hidden"}>
        <RightPanel
          tab="files"
          onTabChange={vi.fn()}
          transcript={emptyTranscript()}
          onSelectAgent={vi.fn()}
          files={files}
          workspace="/tmp/ws"
          turns={[]}
          threadId="th_wb"
          onUpload={vi.fn().mockResolvedValue(undefined)}
          onDeleteFile={vi.fn()}
          onRefreshFiles={vi.fn()}
          onReveal={vi.fn()}
        />
      </Activity>
    )

    const { rerender } = render(view(true))
    expect(screen.getByTestId("side-panel")).toHaveStyle({ width: "850px" })

    rerender(view(false))
    setViewport(1120)
    rerender(view(true))

    // 1120 * 0.65 = 728px max width — sampled immediately on Activity resume without a resize event.
    await waitFor(() => expect(screen.getByTestId("side-panel")).toHaveStyle({ width: "728px" }))
  })
})
