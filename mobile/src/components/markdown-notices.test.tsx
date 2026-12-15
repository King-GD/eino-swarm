import { render, screen } from "@testing-library/react"
import { expect, it } from "vitest"
import { applyEvent } from "@/lib/transcript"
import { ThreadLog } from "./thread-blocks"

it.each(["plan_updated", "task_message"])("formats %s without treating it as an assistant answer", kind => {
  const blocks = applyEvent([], {
    kind, seq: 4, thread_id: "target", source_thread_id: "from_id", created_at: "2026-01-01T00:00:00Z",
    text: "## Steps\n\n| Stage |\n| --- |\n| **First** |",
  })
  expect(blocks[0].kind).toBe("notice")
  render(<ThreadLog blocks={blocks} />)
  expect(screen.getByRole("heading", { name: "Steps" })).toBeVisible()
  expect(screen.getByRole("cell").querySelector("strong")).toHaveTextContent("First")
  if (kind === "task_message") expect(screen.getByText(/from_id/)).toBeVisible()
})
