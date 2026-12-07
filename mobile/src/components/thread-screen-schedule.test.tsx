import { render, screen, within } from "@testing-library/react"
import { afterEach, expect, it, vi } from "vitest"

import { ThreadScreen } from "./thread-screen"

afterEach(() => vi.unstubAllGlobals())

it("omits quiet phone turn previews and partial transcript rows before their reports are loaded", () => {
  vi.stubGlobal("ResizeObserver", class { observe() {} disconnect() {} })
  render(<ThreadScreen
    detail={{ id: "thread", title: "Wait", turns: [
      { id: "old-quiet", status: "done", quiet: true },
      { id: "prior", status: "done", user_text: "Check previous export" },
      { id: "recent-quiet", status: "done", quiet: true },
      { id: "finding", status: "done", user_text: "Read changed export" },
      { id: "latest", status: "done", user_text: "Review results" },
    ] }}
    blocks={[
      { id: "hidden-tool", kind: "notice", turnId: "recent-quiet", text: "Scheduled check." },
      { id: "visible-finding", kind: "answer", turnId: "finding", text: "The export changed." },
    ]}
    onBack={vi.fn()} onSend={vi.fn()} onInsert={vi.fn()} onStop={vi.fn()}
    onAnswer={vi.fn()} onAnswerStructured={vi.fn()}
  />)

  const navigation = within(screen.getByRole("navigation", { name: "Conversation turns" }))
  expect(navigation.getAllByRole("button")).toHaveLength(3)
  expect(navigation.getByRole("button", { name: /Check previous export/ })).toBeVisible()
  expect(navigation.getByRole("button", { name: /Read changed export/ })).toBeVisible()
  expect(navigation.getByRole("button", { name: /Review results/ })).toBeVisible()
  expect(screen.queryByText("Scheduled check.")).not.toBeInTheDocument()
  expect(screen.getByText("The export changed.")).toBeVisible()
})
