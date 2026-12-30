import { cleanup, fireEvent, render, screen } from "@testing-library/react"
import { afterEach, beforeEach, describe, expect, it } from "vitest"

import { saveProviders } from "@/lib/direct-provider"
import { t } from "@/lib/i18n"
import { savePhoneMode } from "@/lib/phone-mode"
import { App } from "./app"

describe("Local app before pairing", () => {
  beforeEach(() => savePhoneMode("local"))
  afterEach(cleanup)

  it("does not offer an app update in the browser", () => {
    render(<App />)
    expect(screen.queryByRole("button", { name: t("update.upgrade") })).not.toBeInTheDocument()
  })

  it("keeps a saved local model out of the pairing flow until Chat is enabled", async () => {
    saveProviders([
      {
        id: "p-1",
        label: "Desk",
        baseURL: "https://endpoint.invalid/v1",
        apiKey: "",
        api: "chat",
        model: "one",
        catalog: ["one"],
        timeoutSeconds: 300,
      },
    ])
    render(<App />)
    expect(screen.queryByRole("tab", { name: t("chat.tab") })).not.toBeInTheDocument()
    fireEvent.click(screen.getByRole("button", { name: t("welcome.other") }))
    expect(screen.getByRole("button", { name: t("scan.camera") })).toBeVisible()
    fireEvent.click(screen.getByRole("button", { name: "Device settings" }))
    fireEvent.click(screen.getByRole("switch", { name: "Show Chat tab" }))
    fireEvent.click(screen.getByRole("button", { name: "Close" }))
    expect(screen.getByRole("tab", { name: t("chat.tab") })).toHaveAttribute("aria-selected", "true")
    expect(screen.queryByRole("button", { name: t("scan.camera") })).not.toBeInTheDocument()
    fireEvent.focus(screen.getByLabelText(t("thread.message")))
    expect(screen.getByRole("button", { name: t("composer.model") })).toHaveAccessibleDescription("one")
    expect(screen.getByLabelText(t("composer.thinking"))).toBeInTheDocument()
    fireEvent.click(screen.getByRole("button", { name: t("composer.add") }))
    expect(screen.getByRole("menuitem", { name: t("composer.attach") })).toBeInTheDocument()
    expect(screen.queryByTestId("composer-command-goal")).not.toBeInTheDocument()
  })
})
