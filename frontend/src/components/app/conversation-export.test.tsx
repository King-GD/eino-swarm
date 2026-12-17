import { act, fireEvent, render, screen, waitFor } from "@testing-library/react"
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest"

import { ApiError } from "@/lib/api"
import { conversationAPI, type CreatedLink } from "@/lib/conversation-export"
import { useApp } from "@/store/app"
import { closeConversationExport, manageConversationShares, openConversationExport } from "@/store/conversation-export"
import { ConversationExportHost } from "./conversation-export"

const preview = {
  revision: "revision-A", title: "Private title",
  messages: [
    { role: "user" as const, text: "Private question" },
    { role: "assistant" as const, text: "Safe answer <img src=/unwanted>" },
  ],
}
const owner = { origin: "https://account.example", username: "Tester", account: "binding", shares: [] }
const receipt = {
  id: "management-id", title: "", created_at: "2026-11-08T05:06:07Z", expires_at: "2026-11-09T05:06:07Z",
  url: owner.origin + "/share#" + "a".repeat(32),
}

const button = (name: string) => screen.getByRole("button", { name })
const click = (name: string) => fireEvent.click(button(name))

beforeEach(() => {
  useApp.setState({ locale: "en" })
  vi.spyOn(conversationAPI, "preview").mockResolvedValue(preview)
  vi.spyOn(conversationAPI, "list").mockResolvedValue(owner)
  vi.spyOn(conversationAPI, "publish").mockResolvedValue(receipt)
  vi.spyOn(conversationAPI, "revoke").mockResolvedValue()
})

afterEach(() => {
  act(() => closeConversationExport())
  vi.restoreAllMocks()
})

async function open() {
  openConversationExport("saved")
  render(<ConversationExportHost />)
  await screen.findByText(preview.messages[1].text)
}

async function review() {
  click("Share link")
  await screen.findByText(/account\.example/)
}

describe("conversation snapshot consent", () => {
  it("keeps selection local and requires specific, fresh confirmation before posting once", async () => {
    let finish!: (value: CreatedLink) => void
    vi.mocked(conversationAPI.publish).mockImplementation(() => new Promise(resolve => { finish = resolve }))
    await open()
    expect(document.querySelector("img")).toBeNull()
    expect(conversationAPI.list).not.toHaveBeenCalled()
    click("Clear all")
    for (const name of ["Export PDF", "Export Markdown", "Share link"]) expect(button(name)).toBeDisabled()
    fireEvent.click(screen.getByRole("checkbox", { name: "Assistant 2" }))
    fireEvent.click(screen.getByRole("checkbox", { name: "Include title" }))
    await review()
    expect(screen.getByText("Tester")).toBeVisible()
    expect(screen.queryByText("Private title")).toBeNull()
    expect(screen.queryByText("Private question")).toBeNull()
    expect(screen.getByText(preview.messages[1].text)).toBeVisible()
    expect(button("Create link")).toBeDisabled()
    expect(conversationAPI.publish).not.toHaveBeenCalled()
    fireEvent.click(screen.getByRole("checkbox", { name: /reviewed/ }))
    click("Back")
    await review()
    expect(button("Create link")).toBeDisabled()
    fireEvent.click(screen.getByRole("checkbox", { name: /reviewed/ }))
    click("Create link")
    expect(conversationAPI.publish).toHaveBeenCalledTimes(1)
    expect(conversationAPI.publish).toHaveBeenCalledWith("saved", { revision: preview.revision, indices: [1], hide_title: true }, "binding", 1, true)
    expect(button("Create link")).toBeDisabled()
    await act(async () => finish(receipt))
    expect(screen.getByDisplayValue(receipt.url)).toHaveAttribute("readonly")
    click("Revoke")
    expect(conversationAPI.revoke).not.toHaveBeenCalled()
    click("Confirm revocation")
    await waitFor(() => expect(screen.queryByDisplayValue(receipt.url)).toBeNull())
    expect(conversationAPI.revoke).toHaveBeenCalledWith(receipt.id, "binding")
    expect(screen.getByText(/No active links/)).toBeVisible()
  })

  it("does not reuse a previous selection or auto-submit after the document changes", async () => {
    vi.mocked(conversationAPI.publish).mockRejectedValue(new ApiError("untrusted server detail", 409, "export_changed"))
    await open()
    await review()
    fireEvent.click(screen.getByRole("checkbox", { name: /reviewed/ }))
    click("Create link")
    const warning = await screen.findByRole("alert")
    expect(warning).toHaveTextContent(/changed/)
    expect(warning).not.toHaveTextContent("untrusted")
    expect(screen.queryByRole("button", { name: "Create link" })).toBeNull()
    vi.mocked(conversationAPI.preview).mockResolvedValue({ ...preview, revision: "revision-B", messages: [{ role: "user", text: "new message" }] })
    click("Reload preview")
    await screen.findByText("new message")
    expect(button("Share link")).toBeDisabled()
    expect(screen.getByRole("checkbox", { name: "User 1" })).not.toBeChecked()
    expect(screen.getByRole("checkbox", { name: "Include title" })).not.toBeChecked()
    expect(conversationAPI.publish).toHaveBeenCalledTimes(1)
  })

  it("offers local files even if the gateway does not support links", async () => {
    vi.mocked(conversationAPI.list).mockRejectedValue(new ApiError("untrusted", 501, "share_unsupported"))
    await open()
    click("Share link")
    expect(await screen.findByRole("alert")).toHaveTextContent(/does not support/)
    click("Back")
    expect(button("Export PDF")).toBeEnabled()
    expect(conversationAPI.publish).not.toHaveBeenCalled()
  })

  it("makes a lost acknowledgement explicit and sends no retry", async () => {
    vi.mocked(conversationAPI.publish).mockRejectedValue(new TypeError("failed to fetch"))
    await open()
    await review()
    fireEvent.click(screen.getByRole("checkbox", { name: /reviewed/ }))
    click("Create link")
    expect(await screen.findByRole("alert")).toHaveTextContent(/may have been created/)
    expect(screen.queryByRole("button", { name: "Create link" })).toBeNull()
    click("Manage links")
    await screen.findByText(/No active links/)
    expect(conversationAPI.publish).toHaveBeenCalledTimes(1)
  })

  it("lists and revokes grants without opening an original conversation", async () => {
    vi.mocked(conversationAPI.list).mockResolvedValue({ ...owner, shares: [{ ...receipt, title: "Older task" }] })
    manageConversationShares()
    render(<ConversationExportHost />)
    await screen.findByText("Older task")
    expect(screen.queryByDisplayValue(receipt.url)).toBeNull()
    expect(conversationAPI.preview).not.toHaveBeenCalled()
    click("Revoke")
    click("Cancel")
    expect(conversationAPI.revoke).not.toHaveBeenCalled()
    click("Revoke")
    click("Confirm revocation")
    await screen.findByText(/No active links/)
    expect(conversationAPI.revoke).toHaveBeenCalledWith(receipt.id, "binding")
  })
})
