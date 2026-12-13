import { fireEvent, render, screen } from "@testing-library/react"
import { afterEach, expect, it, vi } from "vitest"
import { api, ApiError } from "@/lib/api"
import { ProjectKnowledge } from "./project-knowledge"

afterEach(() => { vi.restoreAllMocks() })

it("retains a stale draft until the user deliberately reloads", async () => {
  const request = vi.spyOn(api, "projectKnowledge")
    .mockResolvedValueOnce({ rev: "base", text: "Old" })
    .mockRejectedValueOnce(new ApiError("conflict", 409))
    .mockResolvedValueOnce({ rev: "new", text: "Edited elsewhere" })
  render(<ProjectKnowledge projectId="mine" />)
  expect(request).not.toHaveBeenCalled()
  fireEvent.click(screen.getByText("Long-term knowledge"))
  const editor = await screen.findByRole("textbox", { name: "Long-term knowledge" })
  fireEvent.change(editor, { target: { value: "My changes" } })
  fireEvent.click(screen.getByText("Save knowledge"))
  expect(await screen.findByRole("alert")).toHaveTextContent("Copy your edits")
  expect(editor).toHaveValue("My changes")
  expect(request).toHaveBeenLastCalledWith("mine", { rev: "base", text: "My changes" })
  fireEvent.click(screen.getByText("Reload knowledge"))
  expect(await screen.findByDisplayValue("Edited elsewhere")).toBeVisible()
})
