import { fireEvent, render, screen, within } from "@testing-library/react"
import { expect, it, vi } from "vitest"
import { PhoneAccountContext } from "./gateway-account-shell"
import { PcConnectionGate } from "./pc-connection-gate"
import { setLocale } from "@/lib/i18n"

it("keeps the selected PC's connection, timeout and retries out of User center", () => {
  setLocale("en")
  const host = { fingerprint: "selected", label: "Selected PC", hubURL: "https://hub.invalid", ticket: "ticket", hostPub: "pub", sessionID: "session" }
  const onRetry = vi.fn()
  const page = (connecting: boolean, connected: boolean, ready: boolean, error?: string, activeFingerprint = host.fingerprint) => (
    <PhoneAccountContext.Provider value={{ providers: [], mode: "account", empty: <button>Sign out</button> }}>
      <PcConnectionGate hosts={[host]} activeFingerprint={activeFingerprint} connecting={connecting} connected={connected}
        ready={ready} error={error} onRetry={onRetry} onSelectHost={() => undefined} onOpenChat={() => undefined}><p>PC inbox</p></PcConnectionGate>
    </PhoneAccountContext.Provider>
  )
  const timeout = "The PC did not respond in time."
  const view = render(page(true, false, false))
  expect(screen.getByRole("tab", { name: "Chat" })).toBeVisible()
  expect(screen.getByRole("status")).toHaveTextContent("Connecting to Selected PC…")
  view.rerender(page(false, false, false, timeout))
  const notice = screen.getByTestId("pc-connection")
  expect(within(notice).getByRole("alert")).toHaveTextContent(timeout)
  expect(screen.queryByRole("button", { name: "Sign out" })).not.toBeInTheDocument()
  fireEvent.click(within(notice).getByRole("button", { name: "Retry connection" }))
  expect(onRetry).toHaveBeenCalledOnce()
  view.rerender(page(true, false, false, timeout))
  expect(within(notice).getByRole("status")).toHaveTextContent("Retrying connection to Selected PC…")
  expect(within(notice).queryByRole("button", { name: "Retry connection" })).not.toBeInTheDocument()
  expect(within(notice).queryByRole("alert")).not.toBeInTheDocument()
  view.rerender(page(false, true, false))
  expect(within(notice).getByRole("status")).toHaveTextContent("Connected to Selected PC. Waiting for the desktop app to be ready…")
  view.rerender(page(false, true, true))
  expect(screen.getByText("PC inbox")).toBeVisible()
  expect(screen.queryByTestId("pc-connection")).not.toBeInTheDocument()
  view.rerender(page(false, false, false))
  expect(screen.getByRole("status")).toHaveTextContent("Disconnected from Selected PC.")
  expect(screen.getByRole("button", { name: "Retry connection" })).toBeVisible()
  view.rerender(page(false, false, false, undefined, ""))
  expect(screen.getByRole("button", { name: "Sign out" })).toBeVisible()
})
