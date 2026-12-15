import { fireEvent, render, screen } from "@testing-library/react"
import { describe, expect, it, vi } from "vitest"

import { ComposerAttachments } from "./composer-attachments"
import { draftFile } from "@/lib/composer-draft"

const notes = draftFile(new File([new Uint8Array([1, 2, 3])], "notes.txt", {
  type: "text/plain",
}), "file")

describe("ComposerAttachments", () => {
  it("shows a removable chip for each pending file", () => {
    const onRemove = vi.fn()
    render(<ComposerAttachments files={[notes]} onRemove={onRemove} />)
    expect(screen.getByTestId("composer-attachments")).toHaveTextContent("notes.txt")
    fireEvent.click(screen.getByRole("button", { name: "Remove notes.txt" }))
    expect(onRemove).toHaveBeenCalledWith(notes.id)
  })

  it("removes the selected thumbnail by identity even with matching names", () => {
    const onRemove = vi.fn()
    const photo = { ...notes, kind: "image" as const, name: "clip.png", previewUrl: "blob:preview" }
    render(<ComposerAttachments files={[photo, { ...photo, id: "second" }]} onRemove={onRemove} />)
    expect(screen.getAllByAltText("clip.png")[1]).toHaveAttribute("src", "blob:preview")
    fireEvent.click(screen.getAllByRole("button", { name: "Remove clip.png" })[1])
    expect(onRemove).toHaveBeenCalledWith("second")
  })

  it("marks the chips busy while they are being added to the workspace", () => {
    render(<ComposerAttachments files={[notes]} uploading onRemove={vi.fn()} />)
    expect(screen.getByTestId("composer-selection")).toHaveAttribute("aria-busy", "true")
    expect(screen.getByRole("button", { name: "Remove notes.txt" })).toBeDisabled()
  })

  it("renders nothing when nothing is attached", () => {
    const { container } = render(
      <ComposerAttachments files={[]} onRemove={vi.fn()} />,
    )
    expect(container).toBeEmptyDOMElement()
  })
})
