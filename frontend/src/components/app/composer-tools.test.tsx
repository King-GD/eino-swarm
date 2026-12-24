import { act, render, screen, waitFor, within } from "@testing-library/react"
import userEvent from "@testing-library/user-event"
import { beforeEach, describe, expect, it, vi } from "vitest"

import { api } from "@/lib/api"
import type { MCPServerInput, MCPServerView } from "@/lib/mcp-settings"
import type { Settings, ToolDescriptor } from "@/lib/types"
import { useApp } from "@/store/app"
import { useSettingsSheet } from "@/store/settings-sheet"

import { useState } from "react"
import { TooltipProvider } from "@/components/ui/tooltip"
import { ComposerAddMenu } from "./composer-add-menu"

function Harness() {
  const [open, setOpen] = useState(false)
  return <TooltipProvider><ComposerAddMenu open={open} onOpenChange={setOpen} onAttach={() => undefined} /></TooltipProvider>
}

async function openTools(user: ReturnType<typeof userEvent.setup>) {
  await user.click(screen.getByTestId("composer-add"))
  await user.click(await screen.findByTestId("composer-tools"))
}

vi.mock("@/lib/api", () => ({ api: {
  tools: vi.fn(), mcpServers: vi.fn(), settings: vi.fn(), saveSettings: vi.fn(), saveMCPServer: vi.fn(),
  inspectMCPServer: vi.fn(),
} }))

const catalog: ToolDescriptor[] = [
  { name: "read", title: "Read file", summary: "Read a file", group: "files", network: false, default_off: false },
  { name: "python_runner", title: "Run Python", summary: "Run Python", group: "shell", network: false, default_off: true },
  { name: "web_search", title: "Web search", summary: "Search", group: "web", network: true, default_off: false },
]

const server: MCPServerView = {
  id: "desk", name: "Desk", transport: "stdio", command: "runner", args: ["--serve"],
  url: "", enabled: true, timeout_seconds: 30, disabled_tools: [], env_keys: ["TOKEN"], header_keys: [],
}

const hidden: MCPServerView = {
  ...server, id: "off", name: "Hidden", enabled: false, env_keys: [],
}

function toolSettings(patch: Partial<Settings["tools"]> = {}): Settings["tools"] {
  return {
    disabled: [], enabled: [], proxy: { http: "http://127.0.0.1:9", https: "", no_proxy: "" },
    web_search_max_results: 8, web_execution: "local", result_max_chars: 12000, ...patch,
  }
}

describe("Composer tool switches", () => {
  beforeEach(() => {
    useApp.setState({ locale: "en" })
    useSettingsSheet.setState({ open: false, section: "general", focus: "" })
    vi.mocked(api.tools).mockReset().mockResolvedValue({ catalog, enabled: ["read", "web_search"] })
    vi.mocked(api.mcpServers).mockReset().mockResolvedValue([server, hidden])
    vi.mocked(api.settings).mockReset().mockResolvedValue({ tools: toolSettings() } as Settings)
    vi.mocked(api.saveSettings).mockReset().mockImplementation(async (patch) => ({ tools: patch.tools } as Settings))
    vi.mocked(api.inspectMCPServer).mockReset().mockResolvedValue({ tools: [{ name: "lookup", description: "Look up" }] })
    vi.mocked(api.saveMCPServer).mockReset().mockImplementation(async (input: MCPServerInput) => ({
      ...server, ...input, env_keys: server.env_keys, header_keys: [],
    }))
  })

  it("starts checked and writes the next request's tool list when one is cleared", async () => {
    const user = userEvent.setup()
    render(<Harness />)
    await openTools(user)
    const read = await screen.findByRole("menuitemcheckbox", { name: "Read file (read)" })
    const python = screen.getByRole("menuitemcheckbox", { name: "Run Python (python_runner)" })
    expect(screen.queryByRole("menuitemcheckbox", { name: "Desk (lookup)" })).toBeNull()
    expect(screen.getByRole("button", { name: "Built-in" })).toHaveAttribute("aria-expanded", "true")
    expect(screen.getByRole("button", { name: "Desk" })).toHaveAttribute("aria-expanded", "false")
    expect(screen.getByText("Read file", { exact: true })).toBeVisible()
    const detail = screen.getByRole("menuitem", { name: "Details for Read file" })
    await user.hover(detail)
    expect(await screen.findByRole("tooltip")).toHaveTextContent("read")
    expect(screen.getByRole("tooltip")).toHaveTextContent("Read a file")
    await user.click(detail)
    expect(api.saveSettings).not.toHaveBeenCalled()
    expect(read).toHaveAttribute("aria-checked", "true")
    await user.click(screen.getByRole("button", { name: "Desk" }))
    const lookup = await screen.findByRole("menuitemcheckbox", { name: "Desk (lookup)" })
    expect(read).toHaveAttribute("aria-checked", "true")
    expect(python).toHaveAttribute("aria-checked", "false")
    expect(lookup).toHaveAttribute("aria-checked", "true")
    expect(screen.getByRole("group", { name: "Built-in" })).toBeVisible()
    expect(screen.getByRole("group", { name: "Desk" })).toBeVisible()
    expect(screen.queryByRole("group", { name: "Files" })).toBeNull()
    expect(screen.queryByRole("group", { name: "Hidden" })).toBeNull()
    expect(screen.queryByRole("menuitemcheckbox", { name: "Desk" })).toBeNull()
    expect(screen.queryByRole("menuitemcheckbox", { name: "Hidden" })).toBeNull()
    expect(screen.getByText("Servers switched off in Settings are not listed.")).toBeVisible()
    expect(api.inspectMCPServer).toHaveBeenCalledWith("desk", expect.any(AbortSignal))
    expect(api.inspectMCPServer).not.toHaveBeenCalledWith("off", expect.anything())
    expect(read).toHaveAttribute("data-state", "checked")
    expect(read).toHaveClass("h-3.5")
    expect(python).toHaveAttribute("data-state", "unchecked")
    expect(lookup).toHaveAttribute("data-state", "checked")
    expect(read.querySelector("svg")).toBeNull()
    expect(screen.queryByText(/next model request/)).toBeNull()
    expect(screen.getByTestId("composer-tools-list")).toHaveClass("thin-scrollbar")

    await user.click(read)
    await waitFor(() => expect(api.saveSettings).toHaveBeenCalledWith({
      tools: expect.objectContaining({
        disabled: ["read"], enabled: [], web_execution: "local",
        proxy: { http: "http://127.0.0.1:9", https: "", no_proxy: "" },
      }),
    }))
    expect(read).toHaveAttribute("aria-checked", "false")

    await user.click(lookup)
    await waitFor(() => expect(api.saveMCPServer).toHaveBeenCalledWith(expect.objectContaining({
      id: "desk", enabled: true, command: "runner", args: ["--serve"], disabled_tools: ["lookup"],
    })))
    expect(api.saveMCPServer).toHaveBeenCalledWith(expect.not.objectContaining({ env: expect.anything(), headers: expect.anything() }))
    expect(lookup).toHaveAttribute("aria-checked", "false")
  })

  it("opens tool settings after both queued writes finish", async () => {
    const user = userEvent.setup()
    let finishBuiltin!: () => void
    let finishRemote!: () => void
    const builtinSaved = new Promise<void>((resolve) => { finishBuiltin = resolve })
    const remoteSaved = new Promise<void>((resolve) => { finishRemote = resolve })
    vi.mocked(api.saveSettings).mockImplementationOnce(async (patch) => {
      await builtinSaved
      return { tools: patch.tools } as Settings
    })
    vi.mocked(api.saveMCPServer).mockImplementationOnce(async (input) => {
      await remoteSaved
      return { ...server, ...input }
    })
    render(<Harness />)
    await openTools(user)
    await user.click(await screen.findByRole("menuitemcheckbox", { name: "Read file (read)" }))
    await user.click(screen.getByRole("button", { name: "Desk" }))
    await user.click(await screen.findByRole("menuitemcheckbox", { name: "Desk (lookup)" }))
    await user.click(screen.getByRole("button", { name: "Tool settings" }))
    expect(api.saveMCPServer).not.toHaveBeenCalled()
    expect(useSettingsSheet.getState().open).toBe(false)

    await act(async () => finishBuiltin())
    await waitFor(() => expect(api.saveMCPServer).toHaveBeenCalledOnce())
    expect(useSettingsSheet.getState().open).toBe(false)
    expect(screen.getByTestId("composer-tools-menu")).toBeVisible()

    await act(async () => finishRemote())
    expect(useSettingsSheet.getState()).toMatchObject({ open: true, section: "tools", focus: "" })
    await waitFor(() => expect(screen.queryByRole("button", { name: "Tool settings" })).toBeNull())
  })

  it("keeps the rolled-back switch and save error visible when a settings visit waits on a failed write", async () => {
    const user = userEvent.setup()
    let rejectSave!: (error: Error) => void
    const saving = new Promise<never>((_resolve, reject) => { rejectSave = reject })
    vi.mocked(api.saveSettings).mockReturnValueOnce(saving)

    render(<Harness />)
    await openTools(user)
    const read = await screen.findByRole("menuitemcheckbox", { name: "Read file (read)" })
    await user.click(read)
    await waitFor(() => expect(api.saveSettings).toHaveBeenCalledOnce())
    expect(read).toHaveAttribute("aria-checked", "false")
    // A later successful write in the same queue must not hide the first failure.
    const python = screen.getByRole("menuitemcheckbox", { name: "Run Python (python_runner)" })
    await user.click(python)
    await user.click(screen.getByRole("button", { name: "Tool settings" }))
    expect(useSettingsSheet.getState().open).toBe(false)

    await act(async () => rejectSave(new Error("offline")))
    expect(api.saveSettings).toHaveBeenCalledTimes(2)
    expect(useSettingsSheet.getState().open).toBe(false)
    expect(screen.getByTestId("composer-tools-menu")).toBeVisible()
    expect(screen.getByRole("alert")).toHaveTextContent("Could not update tools")
    expect(read).toHaveAttribute("aria-checked", "true")
    expect(python).toHaveAttribute("aria-checked", "true")

    // A new click after the queue settles can open Settings.
    await user.click(screen.getByRole("button", { name: "Tool settings" }))
    expect(useSettingsSheet.getState()).toMatchObject({ open: true, section: "tools" })
  })

  it("filters the built-in group and one group per connection", async () => {
    const user = userEvent.setup()
    render(<Harness />)
    await openTools(user)
    const filter = await screen.findByRole("textbox", { name: "Filter tools" })
    await screen.findByRole("menuitemcheckbox", { name: "Read file (read)" })
    await user.type(filter, "python")
    expect(screen.queryByRole("menuitemcheckbox", { name: "Read file (read)" })).toBeNull()
    expect(screen.getByRole("menuitemcheckbox", { name: "Run Python (python_runner)" })).toBeVisible()
    expect(screen.queryByRole("group", { name: "Desk" })).toBeNull()
    await user.click(screen.getByRole("button", { name: "Clear search" }))
    expect(filter).toHaveFocus()
    expect(screen.getByRole("menuitemcheckbox", { name: "Read file (read)" })).toBeVisible()
    await user.type(filter, "desk")
    expect(screen.getByRole("group", { name: "Desk" })).toBeVisible()
    expect(screen.getByRole("menuitemcheckbox", { name: "Desk (lookup)" })).toBeVisible()
    expect(screen.queryByRole("group", { name: "Built-in" })).toBeNull()
    await user.clear(filter)
    await user.type(filter, "zzz")
    expect(screen.getByText("No matching tools")).toBeVisible()
    expect(screen.queryByRole("menuitemcheckbox")).toBeNull()
  })

  it("gives each tool menu one Tab stop and moves between its switches and details", async () => {
    const user = userEvent.setup()
    render(<Harness />)
    await openTools(user)
    const desk = screen.getByRole("button", { name: "Desk" })
    await user.click(desk)
    const builtin = within(await screen.findByRole("menu", { name: "Built-in" }))
    const remote = within(await screen.findByRole("menu", { name: "Desk" }))
    const [read, python, search] = builtin.getAllByRole("menuitemcheckbox")
    const readInfo = builtin.getByRole("menuitem", { name: "Details for Read file" })
    const pythonInfo = builtin.getByRole("menuitem", { name: "Details for Run Python" })
    const lookup = await remote.findByRole("menuitemcheckbox")
    const lookupInfo = remote.getByRole("menuitem", { name: "Details for lookup" })

    screen.getByRole("textbox", { name: "Filter tools" }).focus()
    for (const [key, item] of [
      ["ArrowDown", read], ["ArrowDown", pythonInfo], ["ArrowDown", python],
      ["End", search], ["Home", readInfo], ["ArrowUp", search],
      ["Tab", desk], ["Tab", lookup], ["ArrowUp", lookupInfo], ["Tab", screen.getByRole("button", { name: "Tool settings" })],
      ["Shift+Tab", lookupInfo],
    ] as const) {
      await user.keyboard(key === "Shift+Tab" ? "{Shift>}{Tab}{/Shift}" : `{${key}}`)
      expect(item).toHaveFocus()
    }
    for (const menu of screen.getAllByRole("menu")) {
      expect(menu.querySelectorAll('button[tabindex="0"]')).toHaveLength(1)
      expect(menu.querySelector("button:not([role=menuitem],[role=menuitemcheckbox])")).toBeNull()
    }
  })

  it.each(["saved", "failed"] as const)("merges the %s built-in snapshot with only pending local switches", async (outcome) => {
    const user = userEvent.setup()
    const initial = toolSettings()
    const fresh = toolSettings({ disabled: outcome === "saved" ? ["read"] : [], enabled: ["python_runner"] })
    let finishFirst!: () => void
    const first = new Promise<void>((resolve) => { finishFirst = resolve })
    let finishSecond!: () => void
    const second = new Promise<void>((resolve) => { finishSecond = resolve })
    vi.mocked(api.settings).mockResolvedValueOnce({ tools: initial } as Settings)
      .mockResolvedValueOnce({ tools: initial } as Settings).mockResolvedValue({ tools: fresh } as Settings)
    vi.mocked(api.saveSettings).mockImplementationOnce(async () => {
      await first
      if (outcome === "failed") throw new Error("offline")
      return { tools: fresh } as Settings
    }).mockImplementationOnce(async (patch) => {
      await second
      return { tools: patch.tools } as Settings
    })
    render(<Harness />)
    await openTools(user)
    const read = await screen.findByRole("menuitemcheckbox", { name: "Read file (read)" })
    const python = screen.getByRole("menuitemcheckbox", { name: "Run Python (python_runner)" })
    const search = screen.getByRole("menuitemcheckbox", { name: "Web search (web_search)" })

    await user.click(read)
    await user.click(search)
    expect(python).toHaveAttribute("aria-checked", "false")
    expect(search).toHaveAttribute("aria-checked", "false")
    await act(async () => finishFirst())
    await waitFor(() => expect(api.saveSettings).toHaveBeenCalledTimes(2))
    expect(python).toHaveAttribute("aria-checked", "true")
    expect(read).toHaveAttribute("aria-checked", outcome === "saved" ? "false" : "true")
    expect(search).toHaveAttribute("aria-checked", "false")
    expect(api.saveSettings).toHaveBeenLastCalledWith({ tools: {
      ...fresh, disabled: [...fresh.disabled, "web_search"],
    } })
    await act(async () => finishSecond())
  })

  it.each(["saved", "failed"] as const)("keeps another tool's external change in the %s MCP snapshot", async (outcome) => {
    const user = userEvent.setup()
    const fresh = { ...server, disabled_tools: outcome === "saved" ? ["lookup", "status"] : ["status"] }
    let finish!: () => void
    const first = new Promise<void>((resolve) => { finish = resolve })
    vi.mocked(api.inspectMCPServer).mockResolvedValue({ tools: [{ name: "lookup" }, { name: "status" }] })
    vi.mocked(api.mcpServers).mockResolvedValueOnce([server, hidden])
      .mockResolvedValueOnce([server, hidden]).mockResolvedValue([fresh, hidden])
    vi.mocked(api.saveMCPServer).mockImplementationOnce(async () => {
      await first
      if (outcome === "failed") throw new Error("offline")
      return fresh
    })
    render(<Harness />)
    await openTools(user)
    await user.click(await screen.findByRole("button", { name: "Desk" }))
    const lookup = await screen.findByRole("menuitemcheckbox", { name: "Desk (lookup)" })
    const status = screen.getByRole("menuitemcheckbox", { name: "Desk (status)" })
    await user.click(lookup)
    expect(status).toHaveAttribute("aria-checked", "true")
    await act(async () => finish())
    expect(status).toHaveAttribute("aria-checked", "false")
    expect(lookup).toHaveAttribute("aria-checked", outcome === "saved" ? "false" : "true")
  })

  it.each(["built-in", "MCP"])("rolls back two unreadable %s writes to the loaded server value", async (kind) => {
    const user = userEvent.setup()
    render(<Harness />)
    await openTools(user)
    if (kind === "MCP") await user.click(await screen.findByRole("button", { name: "Desk" }))
    const toggle = await screen.findByRole("menuitemcheckbox", { name: kind === "MCP" ? "Desk (lookup)" : "Read file (read)" })
    const read = kind === "MCP" ? vi.mocked(api.mcpServers) : vi.mocked(api.settings)
    const save = kind === "MCP" ? api.saveMCPServer : api.saveSettings
    let rejectRead!: (reason: Error) => void
    const firstRead = new Promise<never>((_resolve, reject) => { rejectRead = reject })
    const offline = new Error("offline")
    read.mockImplementationOnce(() => firstRead).mockRejectedValue(offline)
    await user.click(toggle)
    expect(toggle).toHaveAttribute("aria-checked", "false")
    await user.click(toggle)
    expect(toggle).toHaveAttribute("aria-checked", "true")
    await act(async () => rejectRead(offline))
    expect(read).toHaveBeenCalledTimes(5) // initial load, then admission and readback for both writes
    expect(save).not.toHaveBeenCalled()
    expect(screen.getByRole("alert")).toHaveTextContent("Could not update tools")
    expect(toggle).toHaveAttribute("aria-checked", "true")
  })

  it("rolls back a superseding write to the last value observed by a failed write", async () => {
    const user = userEvent.setup()
    render(<Harness />)
    await openTools(user)
    const read = await screen.findByRole("menuitemcheckbox", { name: "Read file (read)" })
    let rejectSave!: (reason: Error) => void
    const save = new Promise<never>((_resolve, reject) => { rejectSave = reject })
    const offline = new Error("offline")
    vi.mocked(api.settings).mockResolvedValueOnce({ tools: toolSettings({ disabled: ["read"] }) } as Settings)
      .mockRejectedValue(offline)
    vi.mocked(api.saveSettings).mockImplementationOnce(() => save)

    await user.click(read)
    await user.click(read)
    expect(read).toHaveAttribute("aria-checked", "true")
    await act(async () => rejectSave(offline))
    expect(api.saveSettings).toHaveBeenCalledOnce()
    expect(read).toHaveAttribute("aria-checked", "false")
  })

  it("shows a load failure instead of inventing remote tools", async () => {
    vi.mocked(api.inspectMCPServer).mockRejectedValueOnce(new Error("offline"))
    const user = userEvent.setup()
    render(<Harness />)
    await openTools(user)
    expect(await screen.findByRole("alert")).toHaveTextContent("Could not list tools")
    expect(screen.queryByRole("menuitemcheckbox", { name: "Desk (lookup)" })).toBeNull()
  })

  it("keeps the previous check when the save fails", async () => {
    vi.mocked(api.saveSettings).mockRejectedValueOnce(new Error("offline"))
    const user = userEvent.setup()
    render(<Harness />)
    await openTools(user)
    const read = await screen.findByRole("menuitemcheckbox", { name: "Read file (read)" })
    await user.click(read)
    expect(await screen.findByRole("alert")).toHaveTextContent("Could not update tools")
    await waitFor(() => expect(read).toHaveAttribute("aria-checked", "true"))
  })
})
