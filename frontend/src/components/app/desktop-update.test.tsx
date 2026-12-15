import { act, fireEvent, render, screen, waitFor } from "@testing-library/react"
import { beforeEach, describe, expect, it, vi } from "vitest"

import { DesktopUpdateControl, requestDesktopUpdateCheck } from "./desktop-update"

const desktopUpdate = vi.fn()
const installDesktopUpdate = vi.fn()
const desktopUpdateProgress = vi.fn()
let isDesktop = true

vi.mock("@/lib/api", async () => {
  const actual = await vi.importActual<typeof import("@/lib/api")>("@/lib/api")
  return {
    ...actual,
    api: {
      ...actual.api,
      desktopUpdate: (...args: unknown[]) => desktopUpdate(...args),
      installDesktopUpdate: (...args: unknown[]) => installDesktopUpdate(...args),
      desktopUpdateProgress: (...args: unknown[]) => desktopUpdateProgress(...args),
    },
  }
})

vi.mock("@/lib/shell", () => ({
  desktopShell: () => isDesktop,
}))

describe("DesktopUpdateControl", () => {
  beforeEach(() => {
    desktopUpdate.mockReset()
    installDesktopUpdate.mockReset()
    desktopUpdateProgress.mockReset().mockResolvedValue({ stage: "idle", downloaded_bytes: 0, total_bytes: 0 })
    isDesktop = true
    localStorage.clear()
  })

  it("shows only a compact update icon on background discovery and installs on confirm", async () => {
    desktopUpdate.mockResolvedValue({
      status: "available",
      offer: { version: "1.2.4" },
    })
    installDesktopUpdate.mockResolvedValue({ status: "restarting" })
    render(<DesktopUpdateControl />)
    const trigger = await screen.findByTestId("desktop-update-trigger")
    expect(trigger).toHaveAttribute("aria-label", "Version 1.2.4 is available. Update?")
    expect(screen.queryByTestId("desktop-update-popover")).toBeNull()
    fireEvent.click(trigger)
    expect(screen.getByRole("status")).toHaveTextContent("Update v1.2.4")
    fireEvent.click(screen.getByRole("button", { name: "Update" }))
    expect(screen.queryByTestId("desktop-update-popover")).toBeNull()
    await waitFor(() => expect(installDesktopUpdate).toHaveBeenCalledWith("1.2.4"))
    expect(await screen.findByRole("status")).toHaveTextContent("Installing the update")
  })

  it("hides a dismissed version until a manual check", async () => {
    localStorage.setItem("zwai.desktop.update.dismissed", "1.2.4")
    desktopUpdate.mockResolvedValue({
      status: "available",
      offer: { version: "1.2.4" },
    })
    render(<DesktopUpdateControl />)
    await waitFor(() => expect(desktopUpdate).toHaveBeenCalled())
    expect(screen.queryByTestId("desktop-update")).toBeNull()
    await act(async () => {
      requestDesktopUpdateCheck()
    })
    expect(await screen.findByRole("status")).toHaveTextContent("Update v1.2.4")
  })

  it("keeps a failed background network request quiet", async () => {
    desktopUpdate.mockRejectedValue(new Error("network unavailable"))
    render(<DesktopUpdateControl />)
    await act(async () => { await Promise.resolve() })
    expect(screen.queryByTestId("desktop-update")).toBeNull()
  })

  it("explains why this app cannot update after a manual check", async () => {
    desktopUpdate.mockResolvedValue({ status: "unsupported", message: "Use the packaged Mac app" })
    render(<DesktopUpdateControl />)
    await act(async () => { await Promise.resolve() })
    await act(async () => { requestDesktopUpdateCheck() })
    expect(await screen.findByRole("status")).toHaveTextContent("Use the packaged Mac app")
    fireEvent.click(screen.getByRole("button", { name: "Close update notice" }))
    expect(screen.queryByTestId("desktop-update")).toBeNull()
  })

  it("retries a manual error and closes the recovered current-version notice", async () => {
    desktopUpdate.mockResolvedValueOnce({ status: "current" })
      .mockRejectedValueOnce(new Error("GitHub request timed out"))
      .mockResolvedValueOnce({ status: "current" })
    render(<DesktopUpdateControl />)
    await act(async () => { await Promise.resolve() })
    await act(async () => { requestDesktopUpdateCheck() })
    expect(await screen.findByRole("alert")).toHaveTextContent("GitHub request timed out")
    fireEvent.click(screen.getByRole("button", { name: "Retry update check" }))
    expect(await screen.findByRole("status")).toHaveTextContent("This is the latest version")
    fireEvent.click(screen.getByRole("button", { name: "Close update notice" }))
    expect(screen.queryByTestId("desktop-update")).toBeNull()
  })

  it("does not check for updates in a browser window", async () => {
    isDesktop = false
    render(<DesktopUpdateControl />)
    await act(async () => { await Promise.resolve() })
    window.dispatchEvent(new Event("online"))
    window.dispatchEvent(new Event("focus"))
    expect(desktopUpdate).not.toHaveBeenCalled()
    expect(screen.queryByTestId("desktop-update")).toBeNull()
  })

  it("shows a red installation error and retries that version without a new check", async () => {
    desktopUpdate.mockResolvedValue({ status: "available", offer: { version: "1.2.4" } })
    installDesktopUpdate.mockRejectedValueOnce(new Error("download timed out"))
      .mockReturnValueOnce(new Promise(() => {}))
    render(<DesktopUpdateControl />)
    fireEvent.click(await screen.findByTestId("desktop-update-trigger"))
    fireEvent.click(screen.getByRole("button", { name: "Update" }))
    expect(await screen.findByRole("alert")).toHaveTextContent("download timed out")
    expect(screen.getByTestId("desktop-update")).toHaveClass("text-destructive")
    expect(screen.getByTestId("desktop-update-trigger")).toHaveAttribute("data-tone", "danger")
    fireEvent.click(screen.getByRole("button", { name: "Retry update installation" }))
    await waitFor(() => expect(installDesktopUpdate.mock.calls).toEqual([["1.2.4"], ["1.2.4"]]))
    expect(desktopUpdate).toHaveBeenCalledTimes(1)
    expect(screen.queryByRole("alert")).not.toBeInTheDocument()
  })

  it.each([1024, 0])("shows downloaded bytes with total %s on the progress ring without inventing a percentage", async (total) => {
    desktopUpdate.mockResolvedValue({ status: "available", offer: { version: "1.2.4" } })
    installDesktopUpdate.mockReturnValue(new Promise(() => {}))
    desktopUpdateProgress.mockResolvedValue({
      stage: "downloading", version: "1.2.4", downloaded_bytes: 512, total_bytes: total,
    })
    render(<DesktopUpdateControl />)
    fireEvent.click(await screen.findByTestId("desktop-update-trigger"))
    fireEvent.click(screen.getByRole("button", { name: "Update" }))
    expect(screen.queryByTestId("desktop-update-popover")).toBeNull()
    const ring = await screen.findByRole("progressbar", { name: "Update download progress" })
    await waitFor(() => expect(screen.getByRole("status")).toHaveTextContent("512 B"))
    if (total) {
      expect(ring).toHaveAttribute("aria-valuenow", "50")
      expect(screen.getByRole("status")).toHaveTextContent("50%")
      expect(screen.getByRole("status")).toHaveTextContent("1.0 KB")
    } else {
      expect(ring).not.toHaveAttribute("aria-valuenow")
      expect(screen.getByRole("status")).not.toHaveTextContent("%")
    }
    // Clicking the icon lets the user peek at status text, and Escape/outside click closes it.
    fireEvent.click(screen.getByTestId("desktop-update-trigger"))
    expect(screen.getByTestId("desktop-update-popover")).toBeInTheDocument()
    fireEvent.pointerDown(document.body)
    expect(screen.queryByTestId("desktop-update-popover")).toBeNull()
    expect(screen.getByRole("progressbar", { name: "Update download progress" })).toBeInTheDocument()
    fireEvent.click(screen.getByTestId("desktop-update-trigger"))
    const popover = screen.getByTestId("desktop-update-popover")
    expect(popover).toHaveAttribute("data-state", "open")
    fireEvent.keyDown(window, { key: "Escape" })
    expect(screen.queryByTestId("desktop-update-popover")).toBeNull()
    expect(screen.getByTestId("desktop-update-trigger")).toHaveFocus()
  })

  it("keeps the checking ring (not the complete ring) while preparing before download", async () => {
    desktopUpdate.mockResolvedValue({ status: "available", offer: { version: "1.2.4" } })
    installDesktopUpdate.mockReturnValue(new Promise(() => {}))
    desktopUpdateProgress.mockResolvedValue({
      stage: "checking", version: "1.2.4", downloaded_bytes: 0, total_bytes: 0,
    })
    render(<DesktopUpdateControl />)
    fireEvent.click(await screen.findByTestId("desktop-update-trigger"))
    fireEvent.click(screen.getByRole("button", { name: "Update" }))
    await waitFor(() => expect(screen.getByRole("status")).toHaveTextContent("Preparing the update"))
    expect(screen.getByTestId("desktop-update-trigger").querySelector('[data-ring="checking"]')).not.toBeNull()
    expect(screen.getByTestId("desktop-update-trigger").querySelector('[data-ring="complete"]')).toBeNull()
  })

  it("consumes Escape before earlier window listeners such as Scheduled", async () => {
    const pageEscape = vi.fn((e: KeyboardEvent) => {
      if (e.key === "Escape" && !e.defaultPrevented) e.preventDefault()
    })
    window.addEventListener("keydown", pageEscape)
    try {
      desktopUpdate.mockResolvedValue({ status: "available", offer: { version: "1.2.4" } })
      render(<DesktopUpdateControl />)
      fireEvent.click(await screen.findByTestId("desktop-update-trigger"))
      expect(screen.getByTestId("desktop-update-popover")).toBeInTheDocument()

      fireEvent.keyDown(window, { key: "Escape" })

      expect(screen.queryByTestId("desktop-update-popover")).toBeNull()
      expect(screen.getByTestId("desktop-update-trigger")).toHaveFocus()
      expect(pageEscape).not.toHaveBeenCalled()
    } finally {
      window.removeEventListener("keydown", pageEscape)
    }
  })

  it("yields Escape to a newer open dialog or when the rail is inert", async () => {
    desktopUpdate.mockResolvedValue({ status: "available", offer: { version: "1.2.4" } })
    const { container } = render(
      <div data-testid="rail-host">
        <DesktopUpdateControl />
      </div>,
    )
    fireEvent.click(await screen.findByTestId("desktop-update-trigger"))
    expect(screen.getByTestId("desktop-update-popover")).toBeInTheDocument()

    // Simulate a newer open dialog (e.g. Command Palette via ⌘K or Settings via ⌘,).
    const dialog = document.createElement("div")
    dialog.setAttribute("role", "dialog")
    dialog.setAttribute("data-state", "open")
    document.body.appendChild(dialog)
    const dialogEscape = vi.fn()
    window.addEventListener("keydown", dialogEscape)
    try {
      fireEvent.keyDown(window, { key: "Escape" })
      expect(dialogEscape).toHaveBeenCalledTimes(1)
      expect(dialogEscape.mock.calls[0]?.[0]?.defaultPrevented).toBe(false)
      expect(screen.getByTestId("desktop-update-popover")).toBeInTheDocument()
    } finally {
      window.removeEventListener("keydown", dialogEscape)
      dialog.remove()
    }

    // Simulate SettingsIdleChrome marking the rail inert without unmounting it.
    const host = container.querySelector('[data-testid="rail-host"]')!
    host.setAttribute("inert", "")
    const settingsEscape = vi.fn()
    window.addEventListener("keydown", settingsEscape)
    try {
      fireEvent.keyDown(window, { key: "Escape" })
      expect(settingsEscape).toHaveBeenCalledTimes(1)
      expect(settingsEscape.mock.calls[0]?.[0]?.defaultPrevented).toBe(false)
      expect(screen.getByTestId("desktop-update-popover")).toBeInTheDocument()
    } finally {
      window.removeEventListener("keydown", settingsEscape)
      host.removeAttribute("inert")
    }
  })
})
