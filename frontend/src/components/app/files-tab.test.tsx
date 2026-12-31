import { fireEvent, render, screen, waitFor, within } from "@testing-library/react"
import { beforeEach, describe, expect, it, vi } from "vitest"

import { FilesTab } from "./files-tab"
import type { FileEntry } from "@/lib/types"
import { readFilePreview } from "@/lib/file-preview"

vi.mock("@/lib/file-preview", () => ({
  MAX_RENDERED_PREVIEW_CHARS: 256 * 1024,
  readFilePreview: vi.fn(),
}))

beforeEach(() => {
  vi.mocked(readFilePreview).mockReset().mockResolvedValue({ kind: "text", text: "# Local file" })
})

function entry(path: string, extra: Partial<FileEntry> = {}): FileEntry {
  const slash = path.lastIndexOf("/")
  return {
    path,
    name: slash < 0 ? path : path.slice(slash + 1),
    size: extra.dir ? 0 : 12,
    dir: false,
    modified: "2026-01-01T00:00:00Z",
    ...extra,
  }
}

const listing: FileEntry[] = [
  entry("pkg", { dir: true }),
  entry("pkg/a.go"),
  entry("pkg/b.go"),
  entry("readme.md"),
  entry("uploads", { dir: true }),
  entry("uploads/brief.txt", { uploaded: true, size: 40 }),
]

function renderTab(files: FileEntry[] = listing, extra: Partial<Parameters<typeof FilesTab>[0]> = {}) {
  const handlers = {
    onUpload: vi.fn().mockResolvedValue(undefined),
    onDelete: vi.fn(),
    onRefresh: vi.fn(),
    onReveal: vi.fn(),
  }
  render(
    <FilesTab
      files={files}
      workspace="/tmp/ws"
      threadId="th_1"
      canReveal
      {...handlers}
      {...extra}
    />,
  )
  return handlers
}

describe("Files tab", () => {
  it("names the filter so a screen reader and a test can find it", () => {
    renderTab()
    expect(screen.getByLabelText("Filter files")).toBeInTheDocument()
    expect(screen.getByRole("tree", { name: "Workspace files" })).toBeInTheDocument()
  })

  it("asks for an upload when the workspace is empty", () => {
    renderTab([])
    expect(screen.getByText(/Nothing here yet/)).toBeInTheDocument()
    expect(screen.queryByLabelText("Filter files")).not.toBeInTheDocument()
  })

  it("offers the exact empty workspace path only after a denied copy", async ({ onTestFinished }) => {
    const workspace = "/fixture/demo workspace/empty"
    const writeText = vi.fn().mockRejectedValueOnce(new Error("denied")).mockResolvedValue(undefined)
    vi.stubGlobal("navigator", { ...navigator, clipboard: { writeText } })
    onTestFinished(() => { vi.unstubAllGlobals() })
    renderTab([], { workspace })
    const copy = screen.getByRole("button", { name: "Copy" })
    expect(screen.queryByRole("textbox", { name: "Text to copy" })).toBeNull()
    fireEvent.click(copy)
    await screen.findByRole("alert")
    const source = screen.getByRole("textbox", { name: "Text to copy" })
    expect(source).toHaveAttribute("readonly")
    expect(source).toHaveValue(writeText.mock.calls[0][0])
    fireEvent.click(copy)
    await waitFor(() => expect(copy).toHaveAttribute("title", "Copied"))
    expect(screen.queryByRole("textbox", { name: "Text to copy" })).toBeNull()
    expect(screen.queryByRole("alert")).toBeNull()
    expect(writeText.mock.calls).toEqual([[workspace], [workspace]])
  })

  it("shows the empty results section without opening uploads or working files", () => {
    renderTab([entry("results", { dir: true }), entry("uploads", { dir: true }), entry("work", { dir: true })], {
      fileView: { root: "task-root", isolated: true, has_project: true },
      loadedDirs: ["", "results"],
    })
    expect(screen.getByText("No deliverables yet")).toBeVisible()
    expect(screen.getByRole("treeitem", { name: "Results" })).toHaveAttribute("aria-expanded", "true")
    expect(screen.getByRole("treeitem", { name: "Working files" })).toHaveAttribute("aria-expanded", "false")
    expect(screen.getByRole("treeitem", { name: "Uploads" })).toHaveAttribute("aria-expanded", "false")
  })

  it("starts a repository-shaped listing collapsed", () => {
    renderTab()
    const tree = screen.getByTestId("file-tree")
    expect(within(tree).getByRole("treeitem", { name: "pkg" })).toHaveAttribute(
      "aria-expanded",
      "false",
    )
    expect(within(tree).queryByRole("treeitem", { name: "a.go" })).not.toBeInTheDocument()
    expect(within(tree).getByRole("treeitem", { name: "readme.md" })).toBeInTheDocument()
  })

  it("opens a unique nested folder so a small workspace is readable", () => {
    renderTab([
      entry("out", { dir: true }),
      entry("out/alpha.md"),
      entry("out/beta.md"),
    ])
    const tree = screen.getByTestId("file-tree")
    expect(within(tree).getByRole("treeitem", { name: "out" })).toHaveAttribute(
      "aria-expanded",
      "true",
    )
    expect(within(tree).getByRole("treeitem", { name: "alpha.md" })).toBeInTheDocument()
  })

  it("expands and collapses a directory from the row", () => {
    renderTab()
    const tree = screen.getByTestId("file-tree")
    fireEvent.click(within(tree).getByRole("treeitem", { name: "pkg" }))
    expect(within(tree).getByRole("treeitem", { name: "a.go" })).toBeInTheDocument()
    fireEvent.click(within(tree).getByRole("treeitem", { name: "pkg" }))
    expect(within(tree).queryByRole("treeitem", { name: "a.go" })).not.toBeInTheDocument()
  })

  it("filters without needing the parent expanded first", () => {
    renderTab()
    fireEvent.change(screen.getByLabelText("Filter files"), {
      target: { value: "brief" },
    })
    const tree = screen.getByTestId("file-tree")
    expect(within(tree).getByRole("treeitem", { name: "brief.txt" })).toBeInTheDocument()
    expect(within(tree).getByText("yours")).toBeInTheDocument()
    expect(within(tree).queryByRole("treeitem", { name: "readme.md" })).not.toBeInTheDocument()
  })

  it("says when the filter matches nothing", () => {
    renderTab()
    fireEvent.change(screen.getByLabelText("Filter files"), {
      target: { value: "zzz" },
    })
    expect(screen.getByText("No matching files.")).toBeInTheDocument()
    expect(screen.queryByTestId("file-tree")).not.toBeInTheDocument()
  })

  it("keeps download and delete off the directory row", () => {
    renderTab()
    const pkg = screen.getByRole("treeitem", { name: "pkg" })
    expect(within(pkg).queryByTitle("Download")).not.toBeInTheDocument()
    expect(within(pkg).queryByTitle("Delete")).not.toBeInTheDocument()
  })

  it("keeps the selected directory's file-manager button visible and only shows others on hover", () => {
    const { onReveal } = renderTab()
    const tree = screen.getByTestId("file-tree")
    const pkg = within(tree).getByRole("treeitem", { name: "pkg" })
    const uploads = within(tree).getByRole("treeitem", { name: "uploads" })
    const openPkg = within(pkg).getByRole("button", { name: "Show pkg in the file manager" })
    const openUploads = within(uploads).getByRole("button", { name: "Show uploads in the file manager" })
    const tokens = (el: HTMLElement) => el.className.split(/\s+/)
    // Hidden until hover. The slot ignores clicks so it cannot open a folder the pointer has not revealed.
    expect(tokens(openPkg)).toEqual(expect.arrayContaining([
      "opacity-0",
      "pointer-events-none",
      "group-hover:opacity-100",
      "group-hover:pointer-events-auto",
    ]))
    expect(tokens(openPkg)).not.toContain("opacity-100")
    expect(tokens(openUploads)).toContain("opacity-0")

    tree.focus()
    fireEvent.keyDown(tree, { key: "Home" })
    expect(tokens(openPkg)).toEqual(expect.arrayContaining(["opacity-100", "pointer-events-auto"]))
    expect(tokens(openPkg)).not.toContain("opacity-0")
    expect(tokens(openPkg)).not.toContain("pointer-events-none")
    expect(tokens(openUploads)).toContain("opacity-0")
    expect(tokens(openUploads)).not.toContain("opacity-100")

    fireEvent.click(openPkg)
    expect(onReveal).toHaveBeenCalledWith("pkg")
    expect(within(tree).queryByRole("treeitem", { name: "a.go" })).not.toBeInTheDocument()

    fireEvent.click(pkg)
    expect(within(tree).getByRole("treeitem", { name: "a.go" })).toBeInTheDocument()
    fireEvent.click(openPkg)
    expect(onReveal).toHaveBeenCalledTimes(2)
    expect(within(tree).getByRole("treeitem", { name: "a.go" })).toBeInTheDocument()
  })

  it("hides the directory file-manager button when the shell cannot reveal files", () => {
    renderTab(listing, { canReveal: false })
    const tree = screen.getByTestId("file-tree")
    tree.focus()
    fireEvent.keyDown(tree, { key: "Home" })
    expect(
      within(tree).queryByRole("button", { name: "Show pkg in the file manager" }),
    ).not.toBeInTheDocument()
  })

  it("deletes a file from the row without toggling a parent", () => {
    const { onDelete } = renderTab([
      entry("out", { dir: true }),
      entry("out/alpha.md"),
    ])
    fireEvent.click(screen.getByTitle("Delete"))
    expect(onDelete).not.toHaveBeenCalled()
    fireEvent.click(screen.getByRole("button", { name: "Delete file" }))
    expect(onDelete).toHaveBeenCalledWith("out/alpha.md")
    expect(screen.getByRole("treeitem", { name: "alpha.md" })).toBeInTheDocument()
  })

  it("previews a file on Enter and keeps native reveal as an explicit action", async () => {
    const { onReveal } = renderTab()
    const tree = screen.getByTestId("file-tree")
    tree.focus()
    fireEvent.keyDown(tree, { key: "End" })
    fireEvent.keyDown(tree, { key: "Enter" })
    expect(await screen.findByRole("heading", { name: "Local file" })).toBeInTheDocument()
    expect(readFilePreview).toHaveBeenCalledWith("th_1", "readme.md", expect.any(AbortSignal))
    expect(onReveal).not.toHaveBeenCalled()
    fireEvent.click(screen.getByRole("button", { name: "Show file in file manager" }))
    expect(onReveal).toHaveBeenCalledWith("readme.md")
  })

  it("opens files with a single click in the browser shell too", async () => {
    const { onReveal } = renderTab(listing, { canReveal: false })
    fireEvent.click(screen.getByRole("treeitem", { name: "readme.md" }))
    expect(await screen.findByRole("heading", { name: "Local file" })).toBeInTheDocument()
    expect(onReveal).not.toHaveBeenCalled()
    expect(screen.queryByRole("button", { name: "Show file in file manager" })).not.toBeInTheDocument()
  })

  it("aborts and closes the old preview when changing conversations", async () => {
    const { rerender } = render(
      <FilesTab files={listing} workspace="/tmp/ws" threadId="first" canReveal={false}
        onUpload={vi.fn()} onDelete={vi.fn()} onRefresh={vi.fn()} onReveal={vi.fn()} />,
    )
    fireEvent.click(screen.getByRole("treeitem", { name: "readme.md" }))
    await screen.findByRole("heading", { name: "Local file" })
    const signal = vi.mocked(readFilePreview).mock.calls[0][2]
    rerender(<FilesTab files={listing} workspace="/tmp/ws" threadId="second" canReveal={false}
      onUpload={vi.fn()} onDelete={vi.fn()} onRefresh={vi.fn()} onReveal={vi.fn()} />)
    expect(screen.queryByTestId("file-preview")).not.toBeInTheDocument()
    expect(signal.aborted).toBe(true)
  })

  it("expands from the keyboard", () => {
    renderTab()
    const tree = screen.getByTestId("file-tree")
    tree.focus()
    fireEvent.keyDown(tree, { key: "Home" })
    fireEvent.keyDown(tree, { key: "ArrowRight" })
    expect(within(tree).getByRole("treeitem", { name: "a.go" })).toBeInTheDocument()
  })

  it("asks for a directory and shows every child once that listing arrives", () => {
    const onOpenDir = vi.fn()
    const props = {
      workspace: "/tmp/ws",
      threadId: "th_1",
      canReveal: false,
      onOpenDir,
      onUpload: vi.fn(),
      onDelete: vi.fn(),
      onRefresh: vi.fn(),
      onReveal: vi.fn(),
    }
    const { rerender } = render(
      <FilesTab {...props} files={[entry("notes", { dir: true }), entry("other", { dir: true })]} loadedDirs={[]} />,
    )
    fireEvent.click(screen.getByRole("treeitem", { name: "notes" }))
    expect(onOpenDir).toHaveBeenCalledWith("notes")
    expect(screen.getByRole("status")).toHaveTextContent("Loading this directory")
    expect(screen.queryByRole("treeitem", { name: "a.md" })).not.toBeInTheDocument()
    rerender(
      <FilesTab
        {...props}
        loadedDirs={["notes"]}
        files={[
          entry("notes", { dir: true }),
          entry("other", { dir: true }),
          entry("notes/a.md"),
          entry("notes/b.md"),
        ]}
      />,
    )
    expect(screen.getByRole("treeitem", { name: "a.md" })).toBeInTheDocument()
    expect(screen.getByRole("treeitem", { name: "b.md" })).toBeInTheDocument()
    expect(screen.queryByRole("status")).not.toBeInTheDocument()
  })

  it("keeps a file hidden until the complete search result includes it", async () => {
    const onSearch = vi.fn(async () => [entry("notes/hidden.md")])
    renderTab(
      [entry("other.md"), entry("notes", { dir: true }), entry("notes/hidden.md")],
      { onSearch, loadedDirs: ["notes"] },
    )
    fireEvent.change(screen.getByLabelText("Filter files"), { target: { value: "hidden" } })
    expect(screen.queryByRole("treeitem", { name: "hidden.md" })).not.toBeInTheDocument()
    expect(screen.getByRole("status")).toHaveTextContent("Searching")
    expect(await screen.findByRole("treeitem", { name: "hidden.md" })).toBeInTheDocument()
    expect(screen.queryByRole("treeitem", { name: "other.md" })).not.toBeInTheDocument()
    await waitFor(() => expect(onSearch).toHaveBeenCalledWith("hidden"))
  })

  it("offers the scoped file download in a Windows desktop file row", () => {
    const previous = window.location.href
    const platform = vi.spyOn(window.navigator, "platform", "get").mockReturnValue("Win32")
    window.history.replaceState({}, "", "?shell=desktop")
    try {
      renderTab([entry("rows.csv")], { fileView: { root: "selected", isolated: true, has_project: false } })
      const row = screen.getByRole("treeitem", { name: "rows.csv" })
      const download = within(row).getByTitle("Download")
      expect(download).toHaveAttribute("download")
      expect(download).toHaveAttribute("href", "/api/threads/th_1/download/rows.csv?file_root=selected")
    } finally {
      platform.mockRestore()
      window.history.replaceState({}, "", previous)
    }
  })

  it("hides the row download link in other desktop shells", () => {
    const prev = window.location.search
    const platform = vi.spyOn(window.navigator, "platform", "get").mockReturnValue("MacIntel")
    const agent = vi.spyOn(window.navigator, "userAgent", "get").mockReturnValue("Mac OS X")
    window.history.replaceState({}, "", "?shell=desktop")
    try {
      renderTab([entry("readme.md")])
      const row = screen.getByRole("treeitem", { name: "readme.md" })
      expect(within(row).queryByTitle("Download")).not.toBeInTheDocument()
      expect(within(row).getByTitle("Delete")).toBeInTheDocument()
    } finally {
      platform.mockRestore()
      agent.mockRestore()
      window.history.replaceState({}, "", prev || "/")
    }
  })

  it("does not bubble double-clicks on row Download or Delete controls to open a preview", () => {
    renderTab([entry("readme.md")])
    const row = screen.getByRole("treeitem", { name: "readme.md" })
    const download = within(row).getByTitle("Download")
    download.addEventListener("click", (e) => e.preventDefault())
    fireEvent.doubleClick(download)
    expect(screen.queryByTestId("file-preview")).not.toBeInTheDocument()
  })
})
