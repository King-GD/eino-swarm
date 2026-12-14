import { render, screen } from "@testing-library/react"
import { expect, it, vi } from "vitest"

import { emptyTranscript, reduceEvent } from "@/lib/transcript"
import { Transcript } from "./transcript"

it("keeps the peer source outside formatted content and does not fetch embedded images", () => {
  const state = reduceEvent(emptyTranscript(), {
    kind: "task_message", seq: 1, thread_id: "target", turn_id: "", agent_id: "manager", source_thread_id: "from_id",
    created_at: "2026-01-01T00:00:00Z", text: "## Status\n\n**done** ![image](https://example.invalid/img)",
  })
  const view = render(<Transcript state={state} loaded onSelectAgent={vi.fn()} />)
  expect(screen.getByRole("heading", { name: "Status" })).toBeVisible()
  expect(screen.getByText(/from_id/)).toBeVisible()
  expect(screen.getByRole("strong")).toHaveTextContent("done")
  expect(view.container.querySelector("img")).toBeNull()
})
