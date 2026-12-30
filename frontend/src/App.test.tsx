import { draftText } from "@/test/lexical"
import { act, cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react"
import userEvent from "@testing-library/user-event"
import { useState } from "react"
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest"

import { App } from "./App"
import { Dialog, DialogContent, DialogTitle } from "@/components/ui/dialog"
import { api } from "@/lib/api"
import { setDeskDest } from "@/lib/desk-nav"
import * as filePreview from "@/lib/file-preview"
import type { Meta } from "@/lib/types"
import { useApp } from "@/store/app"
import { useProjects } from "@/store/projects"
import { resetScheduleInboxUI } from "@/store/schedule-inbox-ui"
import { resetToasts, useToasts } from "@/store/toasts"
import { useSideChat } from "@/store/app-side-chat"
import { useTraceFocus } from "@/store/trace-focus"
import { useWorkspaceWorkbench } from "@/store/workspace-workbench"

vi.mock("@/components/app/terminal-panel", () => ({ TerminalPanel: () => null }))

const initialState = useApp.getState()

function Preview() {
  const [open, setOpen] = useState(true)
  return open ? (
    <Dialog open onOpenChange={setOpen}>
      <DialogContent aria-describedby={undefined}>
        <DialogTitle>Image preview</DialogTitle>
      </DialogContent>
    </Dialog>
  ) : null
}

describe("App Escape handling", () => {
  beforeEach(() => {
    vi.spyOn(api, "clients").mockResolvedValue({ enabled: false, tools: [] })
    useApp.setState({
      boot: vi.fn(async () => {}),
      interrupt: vi.fn(async () => {}),
      newThread: vi.fn(async () => undefined),
      startDraft: vi.fn(),
      status: { running: true },
    })
  })

  afterEach(() => {
    cleanup()
    useSideChat.getState().reset()
    useApp.setState(initialState)
    resetScheduleInboxUI()
    setDeskDest("chats")
    vi.unstubAllGlobals()
    vi.restoreAllMocks()
  })

  it("closes an image preview without stopping the turn on another Escape", async () => {
    const interrupt = useApp.getState().interrupt
    render(<><App /><Preview /></>)

    fireEvent.keyDown(screen.getByRole("dialog"), { key: "Escape" })
    expect(interrupt).not.toHaveBeenCalled()
    await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull())

    fireEvent.keyDown(document.body, { key: "Escape" })
    expect(interrupt).not.toHaveBeenCalled()
  })

  it("closes the image dialog before a find bar underneath it", async () => {
    const interrupt = useApp.getState().interrupt
    const { rerender } = render(<><App /></>)
    fireEvent.keyDown(document.body, { key: "f", ctrlKey: true })
    expect(screen.getByTestId("conversation-find")).toBeInTheDocument()

    rerender(<><App /><Preview /></>)
    fireEvent.keyDown(screen.getByRole("dialog"), { key: "Escape" })
    expect(screen.getByTestId("conversation-find")).toBeInTheDocument()
    await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull())
    expect(interrupt).not.toHaveBeenCalled()

    fireEvent.keyDown(screen.getByLabelText("Find in conversation"), { key: "Escape" })
    expect(screen.queryByTestId("conversation-find")).toBeNull()
    expect(interrupt).not.toHaveBeenCalled()
    fireEvent.keyDown(document.body, { key: "Escape" })
    expect(interrupt).not.toHaveBeenCalled()
  })

  it("keeps the running turn after Escape with closed dialog remnants", () => {
    const interrupt = useApp.getState().interrupt
    render(<><App /><div role="dialog" data-state="closed" /></>)

    fireEvent.keyDown(document.body, { key: "Escape" })
    expect(interrupt).not.toHaveBeenCalled()
  })

  it("does not turn plain or repeated Escape into a task stop", () => {
    const interrupt = useApp.getState().interrupt
    render(<App />)
    const input = screen.getByTestId("composer-input")
    fireEvent.keyDown(input, { key: "Escape" })
    fireEvent.keyDown(document.body, { key: "Escape" })
    fireEvent.keyDown(document.body, { key: "Escape", repeat: true })
    expect(interrupt).not.toHaveBeenCalled()
  })

  it("still stops a running turn from its explicit Stop button", () => {
    const interrupt = useApp.getState().interrupt
    render(<App />)
    fireEvent.click(screen.getByRole("button", { name: "Stop" }))
    expect(interrupt).toHaveBeenCalledOnce()
  })

  it("leaves the new-conversation shortcut to the shell after the dialog closes", async () => {
    const { newThread, startDraft } = useApp.getState()
    await act(async () => { render(<><App /><Preview /></>) })

    fireEvent.keyDown(screen.getByRole("dialog"), { key: "n", ctrlKey: true })
    expect(startDraft).not.toHaveBeenCalled()
    fireEvent.keyDown(screen.getByRole("dialog"), { key: "Escape" })
    await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull())
    fireEvent.keyDown(document.body, { key: "n", ctrlKey: true })
    expect(startDraft).toHaveBeenCalledOnce()
    expect(newThread).not.toHaveBeenCalled()
  })

  it("keeps the scheduled task draft when shell shortcuts arrive before and during a refused save", async () => {
    let refuse!: (saved: boolean) => void
    const response = new Promise<boolean>((resolve) => { refuse = resolve })
    const create = vi.fn().mockReturnValue(response)
    const startDraft = vi.fn(initialState.startDraft)
    vi.stubGlobal("innerWidth", 1440)
    useApp.setState({ scheduleInboxOpen: true, createSchedule: create, startDraft, locale: "en" })
    await act(async () => { render(<App />) })
    fireEvent.click(screen.getByTestId("schedule-create"))
    const form = screen.getByRole("dialog", { name: "New scheduled task" })
    const prompt = within(form).getByRole("textbox", { name: "Task" })
    const time = within(form).getByLabelText("Time")
    const confirm = within(form).getByRole("button", { name: "Confirm" })
    fireEvent.change(prompt, { target: { value: "Verify stored state." } })
    fireEvent.change(time, { target: { value: "08:40" } })

    fireEvent.keyDown(prompt, { key: "n", ctrlKey: true })
    fireEvent.keyDown(prompt, { key: "k", ctrlKey: true })
    expect(startDraft).not.toHaveBeenCalled()
    expect(screen.getAllByRole("dialog")).toEqual([form])
    fireEvent.click(confirm)
    expect(confirm).toBeDisabled()
    fireEvent.keyDown(prompt, { key: "n", metaKey: true })
    fireEvent.keyDown(prompt, { key: ",", metaKey: true })

    await act(async () => { refuse(false); await response })
    expect(startDraft).not.toHaveBeenCalled()
    expect(screen.getAllByRole("dialog")).toEqual([form])
    expect(prompt).toHaveValue("Verify stored state.")
    expect(time).toHaveValue("08:40")
    expect(confirm).toBeEnabled()
    expect(create).toHaveBeenCalledExactlyOnceWith({ kind: "standalone", prompt: "Verify stored state.", cron: "40 8 * * *" })
  })

  it("keeps a waiting side reply with its task and restores it after returning", async () => {
    useApp.setState({ activeId: "side-a", locale: "en" })
    vi.spyOn(api, "composerDraft").mockImplementation(async (key) => ({
      key, revision: 1, text: "", files: [], quotes: [], state: "editing",
    }))
    vi.spyOn(api, "library").mockResolvedValue({
      dir: "", enabled: false, memory: { text: "", entries: [], chars: 0, limit: 0, rev: "" }, skills: [],
    })
    vi.spyOn(api, "sideChat").mockResolvedValue([])
    let complete!: (answer: { answer: string }) => void
    const response = new Promise<{ answer: string }>((resolve) => { complete = resolve })
    const ask = vi.spyOn(api, "askSideChat").mockReturnValue(response)
    await act(async () => { render(<App />) })

    fireEvent.click(screen.getByRole("button", { name: "Open side chat" }))
    const question = screen.getByRole("textbox", { name: "Side chat question" })
    expect(question).toHaveFocus()
    fireEvent.change(question, { target: { value: "Check the current evidence" } })
    fireEvent.keyDown(question, { key: "Enter" })
    const [owner, body, signal] = ask.mock.calls[0]
    expect(owner).toBe("side-a")
    expect(body.question).toBe("Check the current evidence")
    expect(signal.aborted).toBe(false)

    await act(async () => { useApp.setState({ activeId: "side-b" }) })
    expect(signal.aborted).toBe(false)
    expect(screen.queryByRole("complementary", { name: "Side chat" })).toBeNull()
    const trigger = screen.getByRole("button", { name: "Open side chat" })
    fireEvent.click(trigger)
    await act(async () => { complete({ answer: "Old task reply" }); await response })
    expect(screen.queryByText("Old task reply")).toBeNull()
    const newQuestion = screen.getByRole("textbox", { name: "Side chat question" })
    expect(newQuestion).toHaveValue("")

    await act(async () => { useApp.setState({ activeId: "side-a" }) })
    expect(screen.getByRole("complementary", { name: "Side chat" })).toBeVisible()
    expect(screen.getByRole("log")).toHaveTextContent("Old task reply")

    fireEvent.click(within(screen.getByRole("complementary", { name: "Side chat" })).getByRole("button", { name: "Close side chat" }))
    expect(screen.queryByRole("complementary", { name: "Side chat" })).toBeNull()
    fireEvent.click(screen.getByRole("button", { name: "Open side chat" }))
    expect(screen.getByRole("log")).toHaveTextContent("Old task reply")
    await act(async () => { useTraceFocus.getState().open("turn-a") })
    expect(screen.queryByRole("complementary", { name: "Side chat" })).toBeNull()
    expect(screen.getByRole("tab", { name: "Trace" })).toHaveAttribute("aria-selected", "true")
    expect(useApp.getState().interrupt).not.toHaveBeenCalled()
    expect(useApp.getState().status.running).toBe(true)
  })

  it("closes the side chat after the conversation becomes active", async () => {
    vi.spyOn(api, "composerDraft").mockImplementation(async (key) => ({
      key, revision: 1, text: "", files: [], quotes: [], state: "editing",
    }))
    vi.spyOn(api, "library").mockResolvedValue({
      dir: "", enabled: false, memory: { text: "", entries: [], chars: 0, limit: 0, rev: "" }, skills: [],
    })
    vi.spyOn(api, "sideChat").mockResolvedValue([])
    await act(async () => { render(<App />) })
    await act(async () => { useApp.setState({ activeId: "side-late", locale: "en" }) })
    fireEvent.click(screen.getByRole("button", { name: "Open side chat" }))
    expect(screen.getByRole("complementary", { name: "Side chat" })).toBeVisible()
    fireEvent.click(within(screen.getByRole("complementary", { name: "Side chat" })).getByRole("button", { name: "Close side chat" }))
    expect(screen.queryByRole("complementary", { name: "Side chat" })).toBeNull()
  })
})

describe("external links from the desktop window", () => {
  beforeEach(() => {
    vi.spyOn(api, "clients").mockResolvedValue({ enabled: false, tools: [] })
    useApp.setState({
      boot: vi.fn(async () => {}),
      interrupt: vi.fn(async () => {}),
      newThread: vi.fn(async () => undefined),
      status: { running: false },
      meta: { capabilities: { open_url: true }, swarm: {} } as Meta,
    })
    // The desktop window advertises open_url; the web shell does not.
    window.history.replaceState({}, "", "/?shell=desktop")
    resetToasts()
  })

  afterEach(() => {
    cleanup()
    document.body.replaceChildren()
    window.history.replaceState({}, "", "/")
    useApp.setState(initialState)
    vi.restoreAllMocks()
  })

  function externalLink() {
    const a = document.createElement("a")
    a.href = "https://example.invalid/docs"
    a.textContent = "Outside"
    document.body.append(a)
    return a
  }

  it("shows the link address when the desktop shell refuses to open it", async () => {
    vi.spyOn(api, "openURL").mockRejectedValue(new Error("no browser"))
    render(<App />)
    const link = externalLink()
    fireEvent.click(link)
    const notice = await screen.findByRole("alert")
    expect(notice).toHaveTextContent("Could not open the link. Copy it into your browser.")
    expect(within(notice).getByText(link.href, { exact: true })).toBeVisible()
  })

  it("hands an accepted link to the system browser without an error", async () => {
    const open = vi.spyOn(api, "openURL").mockResolvedValue({ opened: "https://example.invalid/docs" })
    render(<App />)
    fireEvent.click(externalLink())
    await waitFor(() => expect(open).toHaveBeenCalledWith("https://example.invalid/docs"))
    await act(async () => { await Promise.resolve() })
    expect(useToasts.getState().toasts).toEqual([])
  })
})

describe("project file citations", () => {
  const initialProjects = useProjects.getState()

  afterEach(() => {
    cleanup()
    useApp.setState(initialState)
    useProjects.setState(initialProjects)
    useWorkspaceWorkbench.getState().syncThread(undefined)
    vi.unstubAllGlobals()
    vi.restoreAllMocks()
  })

  it("cites the originally selected workspace even after the project directory changes", async () => {
    const user = userEvent.setup()
    vi.stubGlobal("innerWidth", 1440)
    vi.spyOn(api, "clients").mockResolvedValue({ enabled: false, tools: [] })
    vi.spyOn(api, "composerDraft").mockImplementation(async (key) => ({
      key, revision: 1, text: "", files: [], quotes: [], state: "editing",
    }))
    vi.spyOn(filePreview, "readFilePreview").mockResolvedValue({ kind: "text", text: "Original report" })
    const project = {
      id: "project-for-citation", name: "Project reports", system_prompt: "", memory_enabled: false,
      memory_dir: "", workdir: "/old-workspace", resolved_workdir: "/old-workspace", created_at: "", updated_at: "",
    }
    const report = { path: "report.md", name: "report.md", size: 12, dir: false, modified: "" }
    vi.spyOn(api, "files").mockImplementation(async (_id, _dir, location) => location?.scope === "project"
      ? { workspace: project.workdir, file_view: { root: "old-token", isolated: true, has_project: true }, files: [report] }
      : { workspace: "/task-workspace", file_view: { root: "task-token", isolated: true, has_project: true }, files: [] })
    useProjects.setState({ projects: [project], loadMemory: vi.fn(async () => {}) })
    useApp.setState({
      boot: vi.fn(async () => {}), activeId: "project-file-citation", locale: "en", meta: undefined, status: { running: false },
      threads: [{ id: "project-file-citation", title: "Report", project_id: project.id, provider_id: "",
        reasoning_effort: "", created_at: "", last_active_at: "", archived: false, running: false }],
    })
    await act(async () => { render(<App />) })

    await user.click(screen.getByRole("tab", { name: "Files" }))
    await user.click(await screen.findByRole("button", { name: "Project folder" }))
    await user.click(await screen.findByRole("treeitem", { name: "report.md" }))
    await screen.findByText("Original report")

    await act(async () => {
      useProjects.setState({ projects: [{ ...project, workdir: "/replacement", resolved_workdir: "/replacement" }] })
    })
    await user.click(screen.getByRole("button", { name: "Cite @path in message" }))
    await waitFor(() => expect(draftText(screen.getByTestId("composer-input"))).toBe("@/old-workspace/report.md "))
  })

  it("reveals a previewed task file in the task workspace even while FilesTab is viewing the project folder", async () => {
    const user = userEvent.setup()
    vi.stubGlobal("innerWidth", 1440)
    vi.spyOn(api, "clients").mockResolvedValue({ enabled: false, tools: [] })
    vi.spyOn(api, "composerDraft").mockImplementation(async (key) => ({
      key, revision: 1, text: "", files: [], quotes: [], state: "editing",
    }))
    vi.spyOn(filePreview, "readFilePreview").mockResolvedValue({ kind: "text", text: "Task report" })
    const revealSpy = vi.spyOn(api, "reveal").mockResolvedValue({ revealed: "/task-workspace/report.md" })
    const project = {
      id: "project-reveal-scope", name: "Reveal scope", system_prompt: "", memory_enabled: false,
      memory_dir: "", workdir: "/project-workspace", resolved_workdir: "/project-workspace", created_at: "", updated_at: "",
    }
    const report = { path: "report.md", name: "report.md", size: 12, dir: false, modified: "" }
    vi.spyOn(api, "files").mockImplementation(async (_id, _dir, location) => location?.scope === "project"
      ? { workspace: project.workdir, file_view: { root: "proj-token", isolated: true, has_project: true }, files: [report] }
      : { workspace: "/task-workspace", file_view: { root: "task-token", isolated: true, has_project: true }, files: [report] })
    useProjects.setState({ projects: [project], loadMemory: vi.fn(async () => {}) })
    useApp.setState({
      boot: vi.fn(async () => {}), activeId: "th-reveal", locale: "en",
      meta: { configured: true, capabilities: { reveal: true }, swarm: {} } as Meta,
      status: { running: false },
      threads: [{ id: "th-reveal", title: "Reveal", project_id: project.id, provider_id: "",
        reasoning_effort: "", created_at: "", last_active_at: "", archived: false, running: false }],
    })
    // Simulate a task tab opened from a chat link before switching FilesTab to Project folder.
    useWorkspaceWorkbench.getState().openFile("th-reveal", "report.md")
    await act(async () => { render(<App />) })

    await user.click(screen.getByRole("tab", { name: "Files" }))
    await user.click(await screen.findByRole("button", { name: "Project folder" }))
    await screen.findByText("Task report")

    await user.click(within(screen.getByTestId("file-preview")).getByRole("button", { name: "Show file in file manager" }))
    expect(revealSpy).toHaveBeenCalledWith("th-reveal", "report.md", undefined)
  })
})
