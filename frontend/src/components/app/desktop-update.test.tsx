import { act, fireEvent, render, screen, waitFor } from "@testing-library/react"
import { useState } from "react"
import { beforeEach, describe, expect, it, vi } from "vitest"

import { Dialog, DialogContent, DialogTitle } from "@/components/ui/dialog"
import { useApp } from "@/store/app"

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
    expect(trigger).toHaveAttribute("aria-label", "Version 1.2.4 is available.")
    expect(screen.queryByTestId("desktop-update-popover")).toBeNull()
    fireEvent.click(trigger)
    expect(screen.getByRole("status")).toHaveTextContent("Update v1.2.4")
    fireEvent.click(screen.getByRole("button", { name: "Update and restart" }))
    expect(screen.queryByTestId("desktop-update-popover")).toBeNull()
    await waitFor(() => expect(installDesktopUpdate).toHaveBeenCalledWith("1.2.4"))
    expect(await screen.findByRole("status")).toHaveTextContent("Installing the update")
  })

  it("offers a browser download for Windows and explains how to replace the executable", async () => {
    const name = "zwai-1.2.4-windows-amd64.zip"
    const root = "https://github.com/LubyRuffy/eino-swarm/releases/"
    desktopUpdate.mockResolvedValue({
      status: "available",
      offer: { version: "1.2.4", download_only: true, asset_name: name, asset_url: root + "download/v1.2.4/" + name, page_url: root + "tag/v1.2.4" },
    })
    render(<DesktopUpdateControl />)
    fireEvent.click(await screen.findByTestId("desktop-update-trigger"))
    expect(screen.getByRole("status")).toHaveTextContent(/Windows.*1\.2\.4.*zwai\.exe/)
    const link = screen.getByRole("link", { name: "Download ZIP" })
    expect(link).toHaveAttribute("href", root + "download/v1.2.4/" + name)
    expect(link).not.toHaveAttribute("download")
    expect(screen.queryByRole("button", { name: "Update and restart" })).toBeNull()
    fireEvent.click(screen.getByRole("button", { name: "Not now" }))
    expect(screen.queryByTestId("desktop-update-trigger")).toBeNull()
    expect(installDesktopUpdate).not.toHaveBeenCalled()
    expect(desktopUpdateProgress).not.toHaveBeenCalled()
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

  it("checks for a phone restart when opening a previously offered Mac update", async () => {
    desktopUpdate.mockResolvedValue({ status: "available", offer: { version: "1.2.4" } })
    desktopUpdateProgress.mockResolvedValue({ stage: "restarting", version: "1.2.4" })
    render(<DesktopUpdateControl />)
    fireEvent.click(await screen.findByTestId("desktop-update-trigger"))
    await waitFor(() => expect(screen.getByRole("status")).toHaveTextContent("Installing the update"))
    expect(screen.queryByRole("button", { name: "Update and restart" })).toBeNull()
    expect(installDesktopUpdate).not.toHaveBeenCalled()
  })

  it("explains temporary Mac copies only on a manual check", async () => {
    desktopUpdate.mockResolvedValue({ status: "unsupported", reason: "temporary_mac_app" })
    render(<DesktopUpdateControl />)
    await act(async () => { await Promise.resolve() })
    expect(screen.queryByTestId("desktop-update")).toBeNull()
    await act(async () => { requestDesktopUpdateCheck() })
    expect(await screen.findByRole("status")).toHaveTextContent(/temporary copy.*Applications/)
    expect(screen.queryByRole("button", { name: /Retry|^Update and restart$/ })).toBeNull()
    expect(installDesktopUpdate).not.toHaveBeenCalled()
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
    fireEvent.click(screen.getByRole("button", { name: "Update and restart" }))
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
    fireEvent.click(screen.getByRole("button", { name: "Update and restart" }))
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
    await act(async () => { await new Promise((resolve) => setTimeout(resolve, 0)) })
    fireEvent.pointerDown(document.body)
    expect(screen.queryByTestId("desktop-update-popover")).toBeNull()
    expect(screen.getByRole("progressbar", { name: "Update download progress" })).toBeInTheDocument()
    const trigger = screen.getByTestId("desktop-update-trigger")
    trigger.focus()
    fireEvent.click(trigger)
    const popover = screen.getByTestId("desktop-update-popover")
    expect(popover).toHaveAttribute("data-state", "open")
    fireEvent.keyDown(document.activeElement ?? document.body, { key: "Escape" })
    expect(screen.queryByTestId("desktop-update-popover")).toBeNull()
    await waitFor(() => expect(trigger).toHaveFocus())
  })

  it("keeps the checking ring (not the complete ring) while preparing before download", async () => {
    desktopUpdate.mockResolvedValue({ status: "available", offer: { version: "1.2.4" } })
    installDesktopUpdate.mockReturnValue(new Promise(() => {}))
    desktopUpdateProgress.mockResolvedValue({
      stage: "checking", version: "1.2.4", downloaded_bytes: 0, total_bytes: 0,
    })
    render(<DesktopUpdateControl />)
    fireEvent.click(await screen.findByTestId("desktop-update-trigger"))
    fireEvent.click(screen.getByRole("button", { name: "Update and restart" }))
    await waitFor(() => expect(screen.getByRole("status")).toHaveTextContent("Preparing the update"))
    expect(screen.getByTestId("desktop-update-trigger").querySelector('[data-ring="checking"]')).not.toBeNull()
    expect(screen.getByTestId("desktop-update-trigger").querySelector('[data-ring="complete"]')).toBeNull()
  })

  it("shows a short localized neutral notice for development builds instead of an error", async () => {
    desktopUpdate.mockResolvedValue({
      status: "unsupported",
      reason: "development",
      message: "development build",
    })
    render(<DesktopUpdateControl />)
    await act(async () => { await Promise.resolve() })
    expect(screen.queryByTestId("desktop-update")).toBeNull()

    await act(async () => { requestDesktopUpdateCheck() })
    expect(await screen.findByRole("status")).toHaveTextContent("Development build; updates unavailable.")
    expect(screen.queryByRole("alert")).toBeNull()
    expect(screen.queryByRole("button", { name: /Retry/i })).toBeNull()
    expect(screen.getByTestId("desktop-update-trigger")).not.toHaveAttribute("data-tone", "danger")

    act(() => { useApp.setState({ locale: "zh" }) })
    expect(screen.getByRole("status")).toHaveTextContent("开发版本，不支持自动更新")
  })

  it("consumes Escape before earlier window listeners such as Scheduled", async () => {
    const handledByPage = vi.fn()
    const pageEscape = (e: KeyboardEvent) => {
      if (e.key !== "Escape" || e.defaultPrevented) return
      e.preventDefault()
      handledByPage()
    }
    window.addEventListener("keydown", pageEscape)
    try {
      desktopUpdate.mockResolvedValue({ status: "available", offer: { version: "1.2.4" } })
      render(<DesktopUpdateControl />)
      const trigger = await screen.findByTestId("desktop-update-trigger")
      trigger.focus()
      fireEvent.click(trigger)
      expect(screen.getByTestId("desktop-update-popover")).toBeInTheDocument()

      fireEvent.keyDown(document.activeElement ?? document.body, { key: "Escape" })

      expect(screen.queryByTestId("desktop-update-popover")).toBeNull()
      await waitFor(() => expect(trigger).toHaveFocus())
      expect(handledByPage).not.toHaveBeenCalled()
    } finally {
      window.removeEventListener("keydown", pageEscape)
    }
  })

  it("yields Escape to a newer non-modal Dialog and does not steal focus on async error", async () => {
    desktopUpdate.mockResolvedValue({ status: "available", offer: { version: "1.2.4" } })
    let rejectInstall!: (error: Error) => void
    installDesktopUpdate.mockReturnValue(new Promise((_, reject) => { rejectInstall = reject }))
    function Harness() {
      const [dialogOpen, setDialogOpen] = useState(false)
      return (
        <>
          <DesktopUpdateControl />
          <button type="button" onClick={() => setDialogOpen(true)}>Open settings</button>
          <Dialog modal={false} open={dialogOpen} onOpenChange={setDialogOpen}>
            <DialogContent data-settings-workbench="">
              <DialogTitle>Settings</DialogTitle>
            </DialogContent>
          </Dialog>
        </>
      )
    }
    render(<Harness />)
    fireEvent.click(await screen.findByTestId("desktop-update-trigger"))
    expect(screen.getByTestId("desktop-update-popover")).toBeInTheDocument()

    // Opening a newer non-modal dialog while the update pill is open gives Escape to the dialog.
    fireEvent.click(screen.getByRole("button", { name: "Open settings" }))
    expect(screen.getByRole("dialog", { name: "Settings" })).toBeInTheDocument()
    fireEvent.keyDown(document.activeElement ?? document.body, { key: "Escape" })
    expect(screen.queryByRole("dialog", { name: "Settings" })).toBeNull()

    // Start an install, open non-modal Settings, then fail the install asynchronously:
    // Settings must stay open instead of losing focus to the update error popover.
    fireEvent.click(screen.getByTestId("desktop-update-trigger"))
    fireEvent.click(screen.getByRole("button", { name: "Update and restart" }))
    fireEvent.click(screen.getByRole("button", { name: "Open settings" }))
    expect(screen.getByRole("dialog", { name: "Settings" })).toBeInTheDocument()

    await act(async () => {
      rejectInstall(new Error("download timed out"))
      await Promise.resolve()
    })
    expect(screen.getByRole("dialog", { name: "Settings" })).toBeInTheDocument()
    expect(screen.queryByTestId("desktop-update-popover")).toBeNull()
    expect(screen.getByTestId("desktop-update-trigger")).toHaveAttribute("data-tone", "danger")
  })

  it("keeps restart instructions visible when the composer restores focus after reload", async () => {
    desktopUpdate.mockResolvedValue({ status: "pending", restart_version: "1.2.4" })
    render(
      <>
        <DesktopUpdateControl />
        <div contentEditable role="textbox" data-slot="composer-input" />
      </>,
    )
    const notice = await screen.findByTestId("desktop-update-popover")
    const composer = screen.getByRole("textbox")
    await act(async () => { composer.focus() })
    expect(composer).toHaveFocus()
    expect(notice).toBeVisible()
    expect(notice).toHaveTextContent(/zwai\.exe/)
    fireEvent.keyDown(composer, { key: "Escape" })
    await waitFor(() => expect(screen.queryByTestId("desktop-update-popover")).toBeNull())
    expect(installDesktopUpdate).not.toHaveBeenCalled()
  })

  it("does not steal focus from an active composer input when an async install fails", async () => {
    desktopUpdate.mockResolvedValue({ status: "available", offer: { version: "1.2.4" } })
    let rejectInstall!: (error: Error) => void
    installDesktopUpdate.mockReturnValue(new Promise((_, reject) => { rejectInstall = reject }))
    render(
      <>
        <DesktopUpdateControl />
        <input aria-label="Composer" />
      </>,
    )
    fireEvent.click(await screen.findByTestId("desktop-update-trigger"))
    fireEvent.click(screen.getByRole("button", { name: "Update and restart" }), { detail: 1 })
    await act(async () => { await new Promise((resolve) => setTimeout(resolve, 0)) })
    const composer = screen.getByRole("textbox", { name: "Composer" })
    composer.focus()
    expect(composer).toHaveFocus()

    await act(async () => {
      rejectInstall(new Error("download timed out"))
      await Promise.resolve()
    })
    expect(screen.getByRole("alert")).toHaveTextContent("download timed out")
    expect(composer).toHaveFocus()
    fireEvent.keyDown(composer, { key: "Enter" })
    expect(installDesktopUpdate).toHaveBeenCalledTimes(1)
  })
})
