import { act, fireEvent, render, screen, waitFor } from "@testing-library/react"
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest"

import { FilesTab } from "./files-tab"
import { MemoMarkdown } from "./markdown"
import { WorkspaceFilePreview } from "./workspace-file-preview"
import { api } from "@/lib/api"
import { readFilePreview } from "@/lib/file-preview"
import type { FileEntry, Meta } from "@/lib/types"
import { useApp } from "@/store/app"
import { useSettingsSheet } from "@/store/settings-sheet"
import { useWorkspaceWorkbench } from "@/store/workspace-workbench"

vi.mock("@/lib/file-preview", async (importOriginal) => {
  const actual = await importOriginal<typeof import("@/lib/file-preview")>()
  return { ...actual, readFilePreview: vi.fn() }
})

function file(path: string, dir = false): FileEntry {
  const slash = path.lastIndexOf("/")
  return {
    path,
    name: slash < 0 ? path : path.slice(slash + 1),
    size: dir ? 0 : 12,
    dir,
    modified: "2026-01-01T00:00:00Z",
  }
}

beforeEach(() => {
  useWorkspaceWorkbench.getState().syncThread(undefined)
  useSettingsSheet.setState({ open: false })
  useApp.setState({
    activeId: "th_1",
    locale: "en",
    fileScope: "task",
    fileView: undefined,
    files: [],
    meta: undefined,
  })
  vi.mocked(readFilePreview).mockReset().mockResolvedValue({ kind: "text", text: "# Notes\n" })
  vi.spyOn(api, "searchFiles").mockResolvedValue({
    workspace: "/tmp/task",
    files: [file("work/notes/a.md")],
  })
})

describe("narrow workspace preview visibility", () => {
  it("transfers a visible file when narrowing and leaves hidden tabs alone", async () => {
    const store = useWorkspaceWorkbench.getState()
    store.openFile("th_1", "first.md", { pin: true })
    store.openFile("th_1", "second.md", { pin: true })
    const preview = (wide: boolean, visible: boolean) => (
      <WorkspaceFilePreview workbench={{ wide, visible }}><div /></WorkspaceFilePreview>
    )
    const { rerender } = render(preview(true, true))
    rerender(preview(true, false))
    rerender(preview(false, false))
    expect(screen.queryByRole("dialog")).not.toBeInTheDocument()
    expect(useWorkspaceWorkbench.getState().tabs.map((tab) => tab.path)).toEqual(["first.md", "second.md"])

    rerender(preview(true, true))
    rerender(preview(false, false))
    expect(await screen.findByRole("dialog", { name: "second.md" })).toBeInTheDocument()
    fireEvent.keyDown(document.activeElement ?? document.body, { key: "Escape" })
    await waitFor(() => expect(screen.queryByRole("dialog")).not.toBeInTheDocument())
    expect(useWorkspaceWorkbench.getState().tabs.map((tab) => tab.path)).toEqual(["first.md"])
  })

  it("opens a narrow preview as an independent modal without mutating workbench tabs or forcing Files open on resize", async () => {
    useWorkspaceWorkbench.getState().openFile("th_1", "pinned.md", { pin: true })
    const openFiles = vi.fn()
    const preview = (wide: boolean) => (
      <WorkspaceFilePreview workbench={{ wide, visible: false, open: openFiles }}>
        <MemoMarkdown text="Saved notes/a.md." />
      </WorkspaceFilePreview>
    )
    const { rerender } = render(preview(false))
    expect(screen.queryByRole("dialog")).not.toBeInTheDocument()
    const link = screen.getByRole("button", { name: "Preview notes/a.md" })
    link.focus()
    fireEvent.click(link)
    expect(await screen.findByRole("dialog", { name: "a.md" })).toBeInTheDocument()
    expect(useWorkspaceWorkbench.getState().tabs.map((tab) => tab.path)).toEqual(["pinned.md"])

    // Widening while a narrow-opened dialog is up does not auto-pop the side panel or alter tabs.
    rerender(preview(true))
    expect(openFiles).not.toHaveBeenCalled()
    expect(useWorkspaceWorkbench.getState().tabs.map((tab) => tab.path)).toEqual(["pinned.md"])

    fireEvent.keyDown(document.activeElement ?? document.body, { key: "Escape" })
    await waitFor(() => expect(link).toHaveFocus())
    expect(screen.queryByRole("dialog")).not.toBeInTheDocument()
  })

  it("does not transfer a visible tab into a different conversation when narrowing", () => {
    const store = useWorkspaceWorkbench.getState()
    store.openFile("th_1", "notes.md", { pin: true })
    const preview = (wide: boolean) => (
      <WorkspaceFilePreview workbench={{ wide, visible: wide }}><div /></WorkspaceFilePreview>
    )
    const { rerender } = render(preview(true))

    act(() => {
      useApp.setState({ activeId: "th_2" })
      store.openFile("th_2", "notes.md", { pin: true })
      rerender(preview(false))
    })

    expect(screen.queryByRole("dialog")).not.toBeInTheDocument()
    expect(useWorkspaceWorkbench.getState().tabs[0]).toMatchObject({ threadId: "th_2", path: "notes.md" })
  })

  it("does not pop a background modal when narrowing under Settings and preserves an independent narrow modal across wide->narrow resizes", async () => {
    const store = useWorkspaceWorkbench.getState()
    store.openFile("th_1", "alpha.md", { pin: true })
    const preview = (wide: boolean, visible: boolean) => (
      <WorkspaceFilePreview workbench={{ wide, visible }}>
        <MemoMarkdown text="Saved notes/a.md." />
      </WorkspaceFilePreview>
    )
    const { rerender } = render(preview(true, true))

    // Settings covering the workspace suppresses inline->narrow modal transfer.
    act(() => {
      useSettingsSheet.setState({ open: true })
    })
    rerender(preview(true, true))
    rerender(preview(false, false))
    expect(screen.queryByRole("dialog")).not.toBeInTheDocument()

    // Open an independent narrow modal (notes/a.md), widen while it stays open, then narrow again:
    // background tab alpha.md must NOT overwrite notes/a.md.
    act(() => {
      useSettingsSheet.setState({ open: false })
    })
    fireEvent.click(screen.getByRole("button", { name: "Preview notes/a.md" }))
    expect(await screen.findByRole("dialog", { name: "a.md" })).toBeInTheDocument()

    rerender(preview(true, true))
    expect(screen.getByRole("dialog", { name: "a.md" })).toBeInTheDocument()
    rerender(preview(false, false))
    expect(screen.getByRole("dialog", { name: "a.md" })).toBeInTheDocument()
  })

  it("keeps Settings uncovered when narrowing from expanded preview, protects multi-match choices across resize and batched deletes, and retains opener focus after wide->narrow->wide roundtrip", async () => {
    const store = useWorkspaceWorkbench.getState()
    store.openFile("th_1", "alpha.md", { pin: true })
    store.setExpanded(true)
    const preview = (wide: boolean, visible: boolean) => (
      <WorkspaceFilePreview workbench={{ wide, visible }}>
        <MemoMarkdown text="Saved notes/a.md and dup.md." />
      </WorkspaceFilePreview>
    )
    const { rerender } = render(preview(true, true))
    expect(await screen.findByRole("dialog", { name: "alpha.md" })).toBeInTheDocument()

    // Opening Settings on wide immediately dismisses expanded preview (even if a deletion switches tabs)
    // and narrowing must not remount a file dialog on top of Settings.
    store.openFile("th_1", "beta.md", { pin: true })
    store.setExpanded(true)
    act(() => {
      useSettingsSheet.setState({ open: true })
      store.closeDeletedPath("th_1", "beta.md", { scope: "task" })
    })
    expect(screen.queryByRole("dialog", { name: "alpha.md" })).not.toBeInTheDocument()
    rerender(preview(false, false))
    expect(screen.queryByRole("dialog", { name: "alpha.md" })).not.toBeInTheDocument()
    expect(useWorkspaceWorkbench.getState().expanded).toBe(false)

    // Restore wide view and open a multi-match choices dialog even while expanded was true before choices resolved:
    // choices stays in the foreground across narrow->wide resizes, and batched deletions prune both matching choices.
    act(() => {
      useSettingsSheet.setState({ open: false })
    })
    rerender(preview(true, true))
    let resolveDupSearch!: (res: { workspace: string; files: FileEntry[] }) => void
    vi.mocked(api.searchFiles).mockImplementationOnce(
      () => new Promise((resolve) => { resolveDupSearch = resolve }),
    )
    fireEvent.click(screen.getByRole("button", { name: "Preview dup.md" }))
    act(() => {
      store.setExpanded(true)
    })
    expect(await screen.findByRole("dialog", { name: "alpha.md" })).toBeInTheDocument()
    await act(async () => {
      resolveDupSearch({
        workspace: "/tmp/task",
        files: [file("one/dup.md"), file("two/dup.md"), file("three/dup.md")],
      })
    })
    expect(screen.getByTestId("workspace-file-choices")).toBeInTheDocument()
    expect(screen.queryByRole("dialog", { name: "alpha.md" })).not.toBeInTheDocument()

    rerender(preview(false, false))
    expect(screen.getByTestId("workspace-file-choices")).toBeInTheDocument()
    rerender(preview(true, true))
    expect(screen.getByTestId("workspace-file-choices")).toBeInTheDocument()
    expect(screen.queryByRole("dialog", { name: "alpha.md" })).not.toBeInTheDocument()

    act(() => {
      store.closeDeletedPath("th_1", "one/dup.md", { scope: "task" })
      store.closeDeletedPath("th_1", "two/dup.md", { scope: "task" })
    })
    expect(screen.queryByRole("button", { name: "Preview one/dup.md" })).not.toBeInTheDocument()
    expect(screen.queryByRole("button", { name: "Preview two/dup.md" })).not.toBeInTheDocument()
    expect(screen.getByRole("button", { name: "Preview three/dup.md" })).toBeInTheDocument()
    fireEvent.keyDown(document.activeElement ?? document.body, { key: "Escape" })
    await waitFor(() => expect(screen.queryByTestId("workspace-file-choices")).not.toBeInTheDocument())

    // Starting from full-screen expanded preview on wide -> narrowing -> widening back preserves opener focus when closing the last tab.
    store.closeAll()
    rerender(preview(true, true))
    const link = screen.getByRole("button", { name: "Preview notes/a.md" })
    link.focus()
    fireEvent.click(link)
    await waitFor(() => expect(useWorkspaceWorkbench.getState().tabs).toHaveLength(1))
    act(() => {
      store.setExpanded(true)
    })
    expect(await screen.findByRole("dialog", { name: "a.md" })).toBeInTheDocument()

    rerender(preview(false, false))
    expect(await screen.findByRole("dialog", { name: "a.md" })).toBeInTheDocument()
    rerender(preview(true, true))
    await waitFor(() => expect(screen.queryByRole("dialog", { name: "a.md" })).not.toBeInTheDocument())

    // Simulate focus dropping to document.body when the last inline tab is closed.
    ;(document.activeElement as HTMLElement | null)?.blur?.()
    act(() => {
      store.closeAll()
    })
    expect(link).toHaveFocus()
  })

  it("preserves focus on an unrelated outside button when closing the last tab and closes deleted previews", async () => {
    vi.spyOn(api, "deleteFile").mockResolvedValue(undefined)
    vi.spyOn(api, "files").mockResolvedValue({ workspace: "/tmp/task", files: [] })

    render(
      <WorkspaceFilePreview workbench={{ wide: true, visible: true }}>
        <button type="button" data-testid="header-btn">Header</button>
        <button type="button" data-testid="opener-btn" onClick={(e) => {
          useWorkspaceWorkbench.getState().openFile("th_1", "work/notes/a.md")
          void e.currentTarget
        }}>
          Open
        </button>
        <MemoMarkdown text="Saved notes/a.md." />
      </WorkspaceFilePreview>,
    )

    const link = screen.getByRole("button", { name: "Preview notes/a.md" })
    fireEvent.click(link)
    await waitFor(() => expect(useWorkspaceWorkbench.getState().tabs).toHaveLength(1))

    // Focus an unrelated outside control, then delete the open task file:
    // the tab closes AND focus stays on header-btn instead of yanking back to link.
    const headerBtn = screen.getByTestId("header-btn")
    headerBtn.focus()
    expect(headerBtn).toHaveFocus()

    await act(async () => {
      await useApp.getState().removeFile("work/notes/a.md")
    })
    expect(useWorkspaceWorkbench.getState().tabs).toHaveLength(0)
    expect(headerBtn).toHaveFocus()
  })
})

afterEach(() => {
  vi.restoreAllMocks()
  useSettingsSheet.setState({ open: false })
  useApp.setState({ activeId: undefined, files: [], fileView: undefined, fileScope: "task", meta: undefined })
})

describe("answer file links open the workspace preview", () => {
  it("previews and downloads the resolved Windows path even when Results is empty", async () => {
    const previous = window.location.href
    window.history.replaceState({}, "", "?shell=desktop")
    vi.spyOn(window.navigator, "platform", "get").mockReturnValue("Win32")
    try {
      const resolved = "work/results/清单.csv"
      vi.mocked(api.searchFiles).mockResolvedValue({
        workspace: "C:\\task",
        file_view: { root: "task-root", isolated: true, has_project: false },
        files: [file(resolved)],
      })
      vi.mocked(readFilePreview).mockResolvedValue({ kind: "text", text: "id,label\n1,测试\n" })
      useApp.setState({ meta: { capabilities: { reveal: true } } as Meta })
      render(<WorkspaceFilePreview><MemoMarkdown text={"`results\\清单.csv`"} /></WorkspaceFilePreview>)
      fireEvent.click(screen.getByRole("button", { name: "Preview results/清单.csv" }))
      expect(await screen.findByTestId("table-preview")).toHaveTextContent("测试")
      expect(api.searchFiles).toHaveBeenCalledWith("th_1", "results/清单.csv", undefined)
      expect(readFilePreview).toHaveBeenCalledWith("th_1", resolved, expect.any(AbortSignal), { scope: "task", root: "task-root" })
      expect(screen.getByRole("button", { name: "Show file in file manager" })).toBeVisible()
      const download = screen.getByRole("link", { name: "Download" })
      expect(download).toHaveAttribute("download")
      expect(download).toHaveAttribute("href", "/api/threads/th_1/download/work/results/%E6%B8%85%E5%8D%95.csv?file_root=task-root")
    } finally {
      window.history.replaceState({}, "", previous)
    }
  })

  it("opens the task file when the answer used a work-relative path", async () => {
    render(
      <WorkspaceFilePreview>
        <MemoMarkdown text="Saved notes/a.md." />
      </WorkspaceFilePreview>,
    )
    fireEvent.click(screen.getByRole("button", { name: "Preview notes/a.md" }))
    expect(await screen.findByRole("heading", { name: "Notes" })).toBeInTheDocument()
    expect(screen.getByText("work/notes/a.md")).toBeInTheDocument()
    expect(api.searchFiles).toHaveBeenCalledWith("th_1", "notes/a.md", undefined)
    expect(readFilePreview).toHaveBeenCalledWith("th_1", "work/notes/a.md", expect.any(AbortSignal))
  })

  it("keeps a project-folder root and project listing off a task path lookup", async () => {
    vi.mocked(api.searchFiles).mockResolvedValue({
      workspace: "/tmp/task",
      file_view: { root: "task-root", isolated: true, has_project: true },
      files: [file("work/notes/a.md")],
    })
    useApp.setState({
      fileScope: "project",
      fileView: { root: "project-root", isolated: false, has_project: true },
      // Even if the project listing has a same-named path, task link resolution must still search task files.
      files: [file("notes/a.md")],
    })
    render(
      <WorkspaceFilePreview workbench={{ wide: true, visible: true }}>
        <MemoMarkdown text="Saved notes/a.md." />
      </WorkspaceFilePreview>,
    )
    fireEvent.click(screen.getByRole("button", { name: "Preview notes/a.md" }))
    await waitFor(() => expect(api.searchFiles).toHaveBeenCalledWith("th_1", "notes/a.md", undefined))
    await waitFor(() =>
      expect(useWorkspaceWorkbench.getState().tabs[0]).toMatchObject({
        path: "work/notes/a.md",
        location: { scope: "task", root: "task-root" },
      }),
    )
  })

  it("opens a file-tree row without searching for another path", async () => {
    useApp.setState({
      fileScope: "task",
      fileView: { root: "task-root", isolated: true, has_project: false },
    })
    render(
      <WorkspaceFilePreview>
        <FilesTab
          files={[file("readme.md")]}
          workspace="/tmp/task"
          threadId="th_1"
          fileScope="task"
          fileView={{ root: "task-root", isolated: true, has_project: false }}
          canReveal={false}
          onUpload={vi.fn()}
          onDelete={vi.fn()}
          onRefresh={vi.fn()}
          onReveal={vi.fn()}
        />
      </WorkspaceFilePreview>,
    )
    fireEvent.click(screen.getByRole("treeitem", { name: "readme.md" }))
    expect(await screen.findByRole("heading", { name: "Notes" })).toBeInTheDocument()
    expect(api.searchFiles).not.toHaveBeenCalled()
    expect(readFilePreview).toHaveBeenCalledWith(
      "th_1",
      "readme.md",
      expect.any(AbortSignal),
      { scope: "task", root: "task-root" },
    )
  })

  it("lists each matching file when the answer names one that exists in more than one place", async () => {
    vi.mocked(api.searchFiles).mockResolvedValue({
      workspace: "/tmp/task",
      files: [file("report/list/a.md"), file("recon/notes/a.md"), file("recon/notes/a.md")],
    })
    render(
      <WorkspaceFilePreview>
        <MemoMarkdown text="See a.md." />
      </WorkspaceFilePreview>,
    )
    fireEvent.click(screen.getByRole("button", { name: "Preview a.md" }))
    expect(await screen.findByRole("heading", { name: "a.md" })).toBeInTheDocument()
    expect(screen.getByText("Choose which file to preview")).toBeInTheDocument()
    expect(readFilePreview).not.toHaveBeenCalled()
    fireEvent.click(screen.getByRole("button", { name: "Preview report/list/a.md" }))
    expect(await screen.findByRole("heading", { name: "Notes" })).toBeInTheDocument()
    expect(screen.getByText("report/list/a.md")).toBeInTheDocument()
    expect(readFilePreview).toHaveBeenCalledTimes(1)
    expect(readFilePreview).toHaveBeenCalledWith("th_1", "report/list/a.md", expect.any(AbortSignal))
  })

  it("closes the preview when the conversation changes", async () => {
    render(
      <WorkspaceFilePreview>
        <MemoMarkdown text="Saved notes/a.md." />
      </WorkspaceFilePreview>,
    )
    fireEvent.click(screen.getByRole("button", { name: "Preview notes/a.md" }))
    await screen.findByRole("heading", { name: "Notes" })
    useApp.setState({ activeId: "th_2" })
    await waitFor(() => {
      expect(screen.queryByTestId("file-preview")).not.toBeInTheDocument()
    })
  })
})
