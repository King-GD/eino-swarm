import { fireEvent, render, screen, waitFor, within } from "@testing-library/react"
import { beforeEach, describe, expect, it, vi } from "vitest"

import { MemoryPanel } from "./memory-panel"
import type { Project, ProjectMemory } from "@/lib/types"

vi.mock("@/lib/api", () => ({
  api: {
    skill: vi.fn(),
    projects: vi.fn(),
    copySkills: vi.fn(),
    copyLibrarySkills: vi.fn(),
    librarySkill: vi.fn(),
    pullSkill: vi.fn(),
    viewMemoryNote: vi.fn(),
  },
}))

const { api } = await import("@/lib/api")

const project: Project = {
  id: "pj_1",
  name: "Anchored",
  system_prompt: "",
  workdir: "",
  resolved_workdir: "/data/projects/pj_1/workspace",
  memory_enabled: true,
  memory_dir: "/data/projects/pj_1/memory",
  created_at: new Date().toISOString(),
  updated_at: new Date().toISOString(),
}

const memory: ProjectMemory = {
  dir: "/data/projects/pj_1/memory",
  enabled: true,
  memory: { text: "one note", entries: ["one note"], chars: 8, limit: 2200, rev: "rev1" },
  skills: [{ name: "a-procedure", description: "how to do the thing", updated_at: "" }],
}

function renderPanel(props: Partial<Parameters<typeof MemoryPanel>[0]> = {}) {
  const handlers = {
    onSave: vi.fn().mockResolvedValue(undefined),
    onDeleteSkill: vi.fn(),
    onRefresh: vi.fn(),
    onReview: vi.fn(),
    onTidySkills: vi.fn(),
  }
  render(
    <MemoryPanel
      project={project}
      memory={memory}
      loading={false}
      {...handlers}
      {...props}
    />,
  )
  return handlers
}

describe("Memory panel", () => {
  beforeEach(() => {
    vi.clearAllMocks()
    vi.mocked(api.projects).mockResolvedValue([])
    vi.mocked(api.copySkills).mockResolvedValue({ copied: [], skipped: [] })
    vi.mocked(api.copyLibrarySkills).mockResolvedValue({ copied: [], skipped: [] })
  })

  it("explains the complete memory tidy scope while shared libraries keep skills only", () => {
    renderPanel()
    expect(screen.getByRole("button", { name: "Tidy memory" })).toBeEnabled()
    expect(screen.getByText(/Merge overlapping skills, review stale candidates, and move misplaced information between notes and skills/)).toBeInTheDocument()
  })

  it("keeps shared-library tidy limited to skills", () => {
    renderPanel({ library: true, project: undefined })
    expect(screen.getByRole("button", { name: "Tidy skills" })).toBeEnabled()
    expect(screen.getByText(/The shared library contains skills only/)).toBeInTheDocument()
    expect(screen.queryByText(/move misplaced information/)).not.toBeInTheDocument()
    expect(screen.queryByRole("button", { name: "Edit notes" })).not.toBeInTheDocument()
  })

  it("shows skill views, the actual last view and a stale candidate badge", () => {
    const lastViewed = new Date(Date.now() - 40 * 86_400_000).toISOString()
    renderPanel({ memory: {
      ...memory, skill_stale_days: 30,
      skills: [{ ...memory.skills[0], views: 7, last_viewed_at: lastViewed }],
    } })
    expect(screen.getByTestId("skill-usage")).toHaveTextContent("7 views")
    expect(screen.getByTestId("skill-usage").querySelector("time")).toHaveAttribute("dateTime", lastViewed)
    expect(screen.getByText("Stale candidate")).toBeInTheDocument()
  })

  it("sorts skills by last update or recorded views without changing their data", () => {
    const older = { ...memory.skills[0], views: 5, updated_at: "2026-01-10T01:00:00Z" }
    const newer = { name: "newer-procedure", description: "A different procedure", views: 0, updated_at: "2026-04-10T01:00:00Z" }
    const skills = [older, newer]
    renderPanel({ memory: { ...memory, skills } })
    expect(screen.getAllByTestId("skill-card")[0]).toHaveTextContent(newer.name)
    expect(screen.getAllByTestId("skill-card")[0].querySelector("time")).toHaveAttribute("dateTime", newer.updated_at)
    fireEvent.click(screen.getByRole("combobox", { name: "Sort skills" }))
    fireEvent.click(screen.getByRole("option", { name: "Most viewed" }))
    expect(screen.getAllByTestId("skill-card")[0]).toHaveTextContent(older.name)
    expect(skills).toEqual([older, newer])
  })

  it("sorts the note activity list while keeping draft order and recording only explicit openings", async () => {
    const older = {
      id: "first", text: "First recorded memory", generated: true, views: 2,
      activations: 6, created_at: "2026-01-10T01:00:00Z", updated_at: "2026-02-10T01:00:00Z",
      last_activated_at: "2026-03-10T01:00:00Z", last_viewed_at: "2026-04-10T01:00:00Z",
    }
    const newer = {
      id: "second", text: "Second recorded memory", generated: true, views: 0,
      activations: 0, created_at: "2026-03-10T01:00:00Z", updated_at: "2026-03-10T01:00:00Z",
    }
    vi.mocked(api.viewMemoryNote).mockResolvedValue({ ...older, views: 3 })
    const text = [older.text, newer.text].join("\n\n")
    const { onSave } = renderPanel({ memory: {
      ...memory, memory: { ...memory.memory, text, entries: [older.text, newer.text], records: [older, newer] },
    } })
    expect(screen.getByRole("list", { name: "Project notes" })).toHaveTextContent(older.text)
    fireEvent.click(screen.getByRole("button", { name: "Note activity" }))
    expect(screen.queryByRole("list", { name: "Project notes" })).not.toBeInTheDocument()
    expect(screen.getAllByTestId("memory-note-card")[0]).toHaveTextContent(newer.text)
    fireEvent.click(screen.getByRole("combobox", { name: "Sort notes" }))
    fireEvent.click(screen.getByRole("option", { name: "Most activated" }))
    const first = screen.getAllByTestId("memory-note-card")[0]
    expect(first).toHaveTextContent(older.text)
    expect(first).toHaveTextContent("6 activations")
    expect(first).toHaveTextContent("2 views")
    expect(api.viewMemoryNote).not.toHaveBeenCalled()

    const open = within(first).getByRole("button", { name: older.text })
    fireEvent.click(open)
    expect(open).toHaveAttribute("aria-expanded", "true")
    expect(Array.from(first.querySelectorAll("time"), (time) => time.dateTime)).toEqual([
      older.created_at, older.updated_at, older.last_activated_at, older.last_viewed_at,
    ])
    expect(api.viewMemoryNote).toHaveBeenCalledExactlyOnceWith(project.id, older.id)
    fireEvent.click(open)
    expect(api.viewMemoryNote).toHaveBeenCalledTimes(1)
    fireEvent.click(screen.getByRole("button", { name: "Note activity" }))
    expect(screen.getAllByTestId("project-memory-note").map((note) => note.textContent)).toEqual([older.text, newer.text])
    fireEvent.click(screen.getByRole("button", { name: "Edit notes" }))
    expect(screen.getByRole("textbox", { name: "Project notes" })).toHaveValue(text)
    expect(onSave).not.toHaveBeenCalled()
    await waitFor(() => expect(open).toHaveAttribute("aria-expanded", "false"))
  })

  // Pruning weighs use against cost; a skill that is never opened but rides in
  // every prompt is the one worth removing.
  it("shows what each skill and the whole index cost the prompt", () => {
    renderPanel({ memory: {
      ...memory,
      skills: [{ ...memory.skills[0], views: 0, index_chars: 64, body_chars: 12_400 }],
      skill_index: { listed: 1, chars: 64, unviewed_chars: 64 },
    } })
    expect(screen.getByTestId("skill-cost")).toHaveTextContent("Index 64 chars · body 12K chars")
    expect(screen.getByTestId("skill-index-cost")).toHaveTextContent("adds 64 chars to every prompt; 64 of it")
  })

  it("omits cost lines a server did not report", () => {
    renderPanel()
    expect(screen.queryByTestId("skill-cost")).not.toBeInTheDocument()
    expect(screen.queryByTestId("skill-index-cost")).not.toBeInTheDocument()
  })

  it("uses a never-viewed skill's modification time for the configured age threshold", () => {
    renderPanel({ memory: {
      ...memory, skill_stale_days: 30,
      skills: [{ ...memory.skills[0], views: 0, last_viewed_at: "0001-01-01T00:00:00Z", updated_at: new Date(Date.now() - 31 * 86_400_000).toISOString() }],
    } })
    expect(screen.getByTestId("skill-usage")).toHaveTextContent("0 views")
    expect(screen.getByTestId("skill-usage")).toHaveTextContent("Never viewed")
    expect(screen.getByText("Stale candidate")).toBeInTheDocument()
  })

  it("shows the notes, what they cost, and the skills", () => {
    renderPanel()
    expect(screen.getByRole("list", { name: "Project notes" })).toHaveTextContent("one note")
    expect(screen.queryByRole("textbox", { name: "Project notes" })).not.toBeInTheDocument()
    expect(screen.getByText("8/2200")).toBeInTheDocument()
    expect(screen.getByText("a-procedure")).toBeInTheDocument()
    expect(screen.getByText("how to do the thing")).toBeInTheDocument()
    expect(screen.queryByRole("button", { name: "Save notes" })).not.toBeInTheDocument()
  })

  it("keeps every word and line of a long note available in the default list", () => {
    const content = "Finish the receipt.\nOnly proceed while the operation remains idle.\nNever drop a pending receipt."
    renderPanel({ memory: { ...memory, memory: { ...memory.memory, text: content, entries: [content] } } })
    const note = screen.getByTestId("project-memory-note")
    const summary = within(note).getByText(/Finish the receipt/)
    expect(summary.textContent).toBe(content)
    expect(note.querySelector("details")).not.toHaveAttribute("open")
    fireEvent.click(summary)
    expect(note.querySelector("details")).toHaveAttribute("open")
  })

  it("can open an empty project for editing without blocking the skill list", () => {
    renderPanel({ memory: { ...memory, memory: { ...memory.memory, text: "", entries: [], chars: 0 } } })
    expect(screen.getByText("No notes saved yet.")).toBeInTheDocument()
    expect(screen.getByText("a-procedure")).toBeInTheDocument()
    fireEvent.click(screen.getByRole("button", { name: "Edit notes" }))
    expect(screen.getByRole("textbox", { name: "Project notes" })).toHaveValue("")
  })

  // Memory a user cannot correct is memory that repeats its mistake in every
  // future conversation. Save is not a fixture of the pane: it appears for
  // an edit and leaves once there is nothing left to write.
  it("saves an edit and then has nothing to save", async () => {
    const { onSave } = renderPanel()
    expect(screen.queryByRole("button", { name: "Save notes" })).not.toBeInTheDocument()
    fireEvent.click(screen.getByRole("button", { name: "Edit notes" }))
    fireEvent.change(screen.getByLabelText("Project notes"), {
      target: { value: "a corrected note" },
    })
    fireEvent.click(screen.getByRole("button", { name: "Save notes" }))
    await waitFor(() => expect(onSave).toHaveBeenCalledWith("a corrected note", "rev1"))
    await waitFor(() =>
      expect(screen.queryByRole("textbox", { name: "Project notes" })).not.toBeInTheDocument(),
    )
    expect(screen.getByRole("button", { name: "Edit notes" })).toHaveFocus()
  })

  it("hides Save again when the draft matches what is stored", () => {
    renderPanel()
    fireEvent.click(screen.getByRole("button", { name: "Edit notes" }))
    fireEvent.change(screen.getByLabelText("Project notes"), {
      target: { value: "a corrected note" },
    })
    expect(screen.getByRole("button", { name: "Save notes" })).toBeEnabled()
    fireEvent.change(screen.getByLabelText("Project notes"), {
      target: { value: "one note" },
    })
    expect(screen.queryByRole("button", { name: "Save notes" })).not.toBeInTheDocument()
    expect(screen.queryByRole("button", { name: "Revert" })).not.toBeInTheDocument()
  })

  // A review lands while the panel is open. A textarea that kept its first
  // value would show an empty memory next to a conversation that just filled
  // it, and the user would conclude nothing was remembered.
  it("adopts notes that arrive while it is open", () => {
    const { rerender } = render(
      <MemoryPanel
        project={project}
        memory={memory}
        loading={false}
        onSave={vi.fn()}
        onDeleteSkill={vi.fn()}
        onRefresh={vi.fn()}
        onReview={vi.fn()}
        onTidySkills={vi.fn()}
      />,
    )
    rerender(
      <MemoryPanel
        project={project}
        memory={{
          ...memory,
          memory: { ...memory.memory, text: "what the review kept", entries: ["what the review kept"] },
        }}
        loading={false}
        onSave={vi.fn()}
        onDeleteSkill={vi.fn()}
        onRefresh={vi.fn()}
        onReview={vi.fn()}
        onTidySkills={vi.fn()}
      />,
    )
    expect(screen.getByRole("list", { name: "Project notes" })).toHaveTextContent("what the review kept")
  })

  // The other half of the same rule: a review must not overwrite what the
  // user is typing.
  it("keeps a half-typed edit when notes arrive underneath it", () => {
    const { rerender } = render(
      <MemoryPanel
        project={project}
        memory={memory}
        loading={false}
        onSave={vi.fn()}
        onDeleteSkill={vi.fn()}
        onRefresh={vi.fn()}
        onReview={vi.fn()}
        onTidySkills={vi.fn()}
      />,
    )
    fireEvent.click(screen.getByRole("button", { name: "Edit notes" }))
    const box = screen.getByRole("textbox", { name: "Project notes" })
    fireEvent.change(box, { target: { value: "half-typed" } })
    rerender(
      <MemoryPanel
        project={project}
        memory={{
          ...memory,
          memory: { ...memory.memory, text: "what the review kept" },
        }}
        loading={false}
        onSave={vi.fn()}
        onDeleteSkill={vi.fn()}
        onRefresh={vi.fn()}
        onReview={vi.fn()}
        onTidySkills={vi.fn()}
      />,
    )
    expect(box).toHaveValue("half-typed")
    expect(
      screen.getByText(/updated while you were editing/),
    ).toBeInTheDocument()
  })

  it("puts back the stored notes when an edit is reverted", () => {
    renderPanel()
    fireEvent.click(screen.getByRole("button", { name: "Edit notes" }))
    fireEvent.change(screen.getByLabelText("Project notes"), {
      target: { value: "half-typed" },
    })
    fireEvent.click(screen.getByRole("button", { name: "Revert" }))
    expect(screen.getByLabelText("Project notes")).toHaveValue("one note")
    expect(screen.queryByRole("button", { name: "Save notes" })).not.toBeInTheDocument()
  })

  it("cancels a draft and returns to reading without saving", () => {
    const { onSave } = renderPanel()
    fireEvent.click(screen.getByRole("button", { name: "Edit notes" }))
    fireEvent.change(screen.getByLabelText("Project notes"), { target: { value: "draft only" } })
    fireEvent.click(screen.getByRole("button", { name: "Cancel" }))
    expect(screen.getByRole("list", { name: "Project notes" })).toHaveTextContent("one note")
    expect(screen.getByRole("button", { name: "Edit notes" })).toHaveFocus()
    expect(onSave).not.toHaveBeenCalled()
  })

  it("shows the saved conflict and guards an explicit replacement with the displayed revision", async () => {
    const onSave = vi.fn().mockResolvedValue(undefined)
    const handlers = { onSave, onDeleteSkill: vi.fn(), onRefresh: vi.fn(), onReview: vi.fn(), onTidySkills: vi.fn() }
    const { rerender } = render(<MemoryPanel project={project} memory={memory} loading={false} {...handlers} />)
    fireEvent.click(screen.getByRole("button", { name: "Edit notes" }))
    fireEvent.change(screen.getByRole("textbox", { name: "Project notes" }), { target: { value: "my notes" } })
    const text = "Keep the original.\nOnly apply under the confirmed conditions."
    const refreshed = { ...memory, memory: { ...memory.memory, text, entries: [text], rev: "rev2" } }
    rerender(<MemoryPanel project={project} memory={refreshed} loading={false} {...handlers} />)
    fireEvent.click(screen.getByText("Show saved notes", { selector: "summary" }))
    expect(screen.getByRole("list", { name: "Show saved notes" })).toHaveTextContent(/confirmed conditions/)
    expect(onSave).not.toHaveBeenCalled()
    fireEvent.click(screen.getByRole("button", { name: "Save notes" }))
    await waitFor(() => expect(onSave).toHaveBeenCalledExactlyOnceWith("my notes", "rev2"))
  })

  it("reloads the stored notes from a conflict banner", () => {
    const { rerender } = render(
      <MemoryPanel
        project={project}
        memory={memory}
        loading={false}
        onSave={vi.fn()}
        onDeleteSkill={vi.fn()}
        onRefresh={vi.fn()}
        onReview={vi.fn()}
        onTidySkills={vi.fn()}
      />,
    )
    fireEvent.click(screen.getByRole("button", { name: "Edit notes" }))
    fireEvent.change(screen.getByLabelText("Project notes"), {
      target: { value: "half-typed" },
    })
    rerender(
      <MemoryPanel
        project={project}
        memory={{
          ...memory,
          memory: { ...memory.memory, text: "what the review kept", rev: "rev2" },
        }}
        loading={false}
        onSave={vi.fn()}
        onDeleteSkill={vi.fn()}
        onRefresh={vi.fn()}
        onReview={vi.fn()}
        onTidySkills={vi.fn()}
      />,
    )
    fireEvent.click(screen.getByRole("button", { name: "Reload" }))
    expect(screen.getByLabelText("Project notes")).toHaveValue("what the review kept")
    expect(screen.queryByText(/updated while you were editing/)).not.toBeInTheDocument()
  })

  it("keeps a failed save visible instead of pretending it landed", async () => {
    renderPanel({ onSave: vi.fn().mockRejectedValue(new Error("disk is full")) })
    fireEvent.click(screen.getByRole("button", { name: "Edit notes" }))
    fireEvent.change(screen.getByLabelText("Project notes"), {
      target: { value: "x" },
    })
    fireEvent.click(screen.getByRole("button", { name: "Save notes" }))
    await waitFor(() => expect(screen.getByText("disk is full")).toBeInTheDocument())
    expect(screen.getByRole("button", { name: "Save notes" })).toBeEnabled()
  })

  // The body is not in the list payload, exactly as it is not in the prompt.
  it("fetches a skill's body only when it is opened", async () => {
    vi.mocked(api.skill).mockResolvedValue({
      name: "a-procedure",
      description: "how to do the thing",
      updated_at: "",
      body: "## Steps",
    })
    renderPanel()
    expect(api.skill).not.toHaveBeenCalled()
    fireEvent.click(screen.getByText("a-procedure"))
    await waitFor(() => expect(screen.getByText("Steps")).toBeInTheDocument())
    expect(api.skill).toHaveBeenCalledWith("pj_1", "a-procedure")
  })

  it("opens the named skill when the sidebar sent the user here", async () => {
    vi.mocked(api.skill).mockResolvedValue({
      name: "a-procedure",
      description: "how to do the thing",
      updated_at: "",
      body: "## Steps",
    })
    renderPanel({ focusSkill: "a-procedure" })
    expect(screen.getByRole("button", { expanded: true })).toBeInTheDocument()
    await waitFor(() => expect(screen.getByText("Steps")).toBeInTheDocument())
    expect(api.skill).toHaveBeenCalledWith("pj_1", "a-procedure")
  })

  it("asks for a review and a reload on request", () => {
    const { onReview, onRefresh, onDeleteSkill, onTidySkills } = renderPanel()
    fireEvent.click(
      screen.getByRole("button", { name: "Review this conversation now" }),
    )
    fireEvent.click(screen.getByRole("button", { name: "Reload memory" }))
    fireEvent.click(screen.getByRole("button", { name: "Tidy memory" }))
    fireEvent.click(
      screen.getByRole("button", { name: "Delete the skill a-procedure" }),
    )
    expect(onDeleteSkill).not.toHaveBeenCalled()
    fireEvent.click(screen.getByRole("button", { name: "Delete skill" }))
    expect(onReview).toHaveBeenCalled()
    expect(onRefresh).toHaveBeenCalled()
    expect(onTidySkills).toHaveBeenCalled()
    expect(onDeleteSkill).toHaveBeenCalledWith("a-procedure")
  })

  it("spins and says so while skills are being tidied", () => {
    renderPanel({ tidying: true })
    expect(screen.getByTestId("tidy-status")).toHaveTextContent(/Asking the model/)
    expect(screen.getByText(/Scanning 1 skills/)).toBeInTheDocument()
    expect(screen.getByRole("button", { name: "Tidy memory" })).toBeDisabled()
  })

  it("reports a tidy that folded nothing", () => {
    renderPanel({
      tidyReport: {
        scanned: 1,
        before: 1,
        after: 1,
        families: 0,
        unchanged: 1,
        created: [],
        deleted: [],
        patched: [],
        merged: [],
        reviewed: true,
      },
    })
    expect(screen.getByTestId("tidy-status")).toHaveTextContent(/nothing to change/i)
    expect(screen.getByTestId("tidy-stats")).toHaveTextContent(/1 scanned/)
  })

  it("reports a tidy that folded overlapping skills", () => {
    renderPanel({
      tidyReport: {
        scanned: 2,
        before: 2,
        after: 1,
        families: 1,
        unchanged: 0,
        created: ["a-procedure"],
        deleted: ["a-procedure-notes"],
        patched: [],
        merged: [
          { keep: "a-procedure", dropped: ["a-procedure-notes"], created: true },
        ],
        reviewed: true,
      },
    })
    expect(screen.getByTestId("tidy-status")).toHaveTextContent(/Memory curated/)
    expect(screen.getByText("a-procedure-notes → a-procedure")).toBeInTheDocument()
  })

  it("keeps a failed tidy visible instead of pretending it landed", () => {
    renderPanel({ tidyError: "cannot tidy skills" })
    expect(screen.getByTestId("tidy-status")).toHaveTextContent("cannot tidy skills")
  })

  it("marks the tidy control when the catalog still has a family", () => {
    renderPanel({ memory: { ...memory, needs_tidy: true } })
    expect(screen.getByRole("button", { name: "Tidy memory" })).toHaveClass(
      "border",
    )
  })

  it("spins and says so while a review is in flight", () => {
    renderPanel({ reviewing: true })
    expect(screen.getByTestId("review-status")).toHaveTextContent(/last finished turn/)
    expect(
      screen.getByRole("button", { name: "Review this conversation now" }),
    ).toBeDisabled()
  })

  it("reports a review that kept nothing", () => {
    renderPanel({ reviewHint: "Review finished — nothing new to keep." })
    expect(screen.getByTestId("review-status")).toHaveTextContent(/nothing new to keep/)
  })

  it("sets scroll limits for reading and editing so Skills stay in the pane", () => {
    renderPanel()
    expect(screen.getByRole("list", { name: "Project notes" })).toHaveClass("max-h-[min(14rem,35dvh)]", "overflow-y-auto")
    fireEvent.click(screen.getByRole("button", { name: "Edit notes" }))
    expect(screen.getByRole("textbox", { name: "Project notes" })).toHaveClass("max-h-[35dvh]", "overflow-y-auto")
    expect(screen.getByTestId("skills-list")).toHaveClass("overflow-auto")
  })

  it("keeps an opened skill's body inside its card instead of overlaying the list", async () => {
    vi.mocked(api.skill).mockResolvedValue({
      name: "a-procedure",
      description: "how to do the thing",
      updated_at: "",
      body: "## Steps\n\n`/data/unbroken-token-that-used-to-widen-the-pane`",
    })
    renderPanel({
      memory: {
        ...memory,
        skills: [
          { name: "a-procedure", description: "how to do the thing", updated_at: "" },
          { name: "another-procedure", description: "a later one", updated_at: "" },
        ],
      },
    })
    fireEvent.click(screen.getByText("a-procedure"))
    const body = await screen.findByTestId("skill-body")
    expect(body).toHaveClass("overflow-auto")
    expect(body).toHaveClass("min-w-0")
    expect(body).toHaveClass("wrap-break-word")
    expect(body).toHaveClass("max-h-72")
    const card = body.closest("[data-testid=skill-card]")
    expect(card).toHaveClass("overflow-hidden")
    expect(card).toHaveClass("min-w-0")
    expect(card?.contains(body)).toBe(true)
    // Still in the list, after this card — not a floating layer on top of it.
    const sibling = screen.getByText("another-procedure")
    expect(
      body.compareDocumentPosition(sibling) & Node.DOCUMENT_POSITION_FOLLOWING,
    ).toBeTruthy()
  })

  it("shows the whole skill description instead of clipping it", () => {
    renderPanel({
      memory: {
        ...memory,
        skills: [
          {
            name: "a-procedure",
            description:
              "when the query is slow, decide whether the store or the client is the cause",
            updated_at: "",
          },
        ],
      },
    })
    const description = screen.getByText(/when the query is slow/)
    expect(description).toHaveTextContent(
      "when the query is slow, decide whether the store or the client is the cause",
    )
    expect(description.className).not.toMatch(/\btruncate\b/)
  })

  it("says so when the conversation is not in a project", () => {
    renderPanel({ project: undefined })
    expect(screen.getByText(/not in a project/)).toBeInTheDocument()
    expect(screen.queryByLabelText("Project notes")).not.toBeInTheDocument()
  })

  it("shows the shared library, not project notes, for a conversation outside a project", async () => {
    const other: Project = { ...project, id: "pj_2", name: "Other" }
    vi.mocked(api.projects).mockResolvedValue([other])
    vi.mocked(api.librarySkill).mockResolvedValue({
      name: "a-procedure",
      description: "how to do the thing",
      body: "1. Do the thing.",
      updated_at: "",
    })
    vi.mocked(api.copyLibrarySkills).mockResolvedValue({
      copied: [{ from: "a-procedure", name: "a-procedure", project_id: "pj_2" }],
      skipped: [],
    })
    renderPanel({
      project: undefined,
      library: true,
      memory: { ...memory, dir: "/data/library" },
    })
    expect(screen.getByText("Shared skills")).toBeInTheDocument()
    expect(screen.queryByLabelText("Project notes")).not.toBeInTheDocument()
    expect(screen.getByText(/Copy one into a project/)).toBeInTheDocument()
    fireEvent.click(screen.getByRole("button", { name: "Copy skill a-procedure" }))
    const confirm = await screen.findByRole("button", { name: "Copy skill" })
    await waitFor(() => expect(confirm).toBeEnabled())
    fireEvent.click(confirm)
    await waitFor(() =>
      expect(api.copyLibrarySkills).toHaveBeenCalledWith({
        to_project: "pj_2",
        names: ["a-procedure"],
      }),
    )
  })

  it("warns that stored memory is not being used when the project has it off", () => {
    renderPanel({ memory: { ...memory, enabled: false } })
    expect(screen.getByText(/switched off for this project/)).toBeInTheDocument()
  })

  it("copies one skill into the other project", async () => {
    const other: Project = { ...project, id: "pj_2", name: "Other" }
    vi.mocked(api.projects).mockResolvedValue([project, other])
    vi.mocked(api.copySkills).mockResolvedValue({
      copied: [{ from: "a-procedure", name: "a-procedure", project_id: "pj_2" }],
      skipped: [],
    })
    renderPanel()
    fireEvent.click(screen.getByRole("button", { name: "Copy skill a-procedure" }))
    expect(await screen.findByRole("heading", { name: "Copy a-procedure" })).toBeInTheDocument()
    expect(await screen.findByText("Other")).toBeInTheDocument()
    fireEvent.change(screen.getByLabelText("Name in the destination"), {
      target: { value: "a-procedure-local" },
    })
    const confirm = screen.getByRole("button", { name: "Copy skill" })
    await waitFor(() => expect(confirm).toBeEnabled())
    fireEvent.click(confirm)
    await waitFor(() =>
      expect(api.copySkills).toHaveBeenCalledWith("pj_1", {
        to_project: "pj_2",
        names: ["a-procedure"],
        as: "a-procedure-local",
      }),
    )
    expect(await screen.findByTestId("skill-copy-notice")).toHaveTextContent("Copied 1 to Other.")
  })

  it("copies every skill when more than one is recorded", async () => {
    vi.mocked(api.projects).mockResolvedValue([{ ...project, id: "pj_2", name: "Other" }])
    vi.mocked(api.copySkills).mockResolvedValue({
      copied: [
        { from: "a-procedure", name: "a-procedure", project_id: "pj_2" },
        { from: "another-procedure", name: "another-procedure", project_id: "pj_2" },
      ],
      skipped: [],
    })
    renderPanel({
      memory: {
        ...memory,
        skills: [
          { name: "a-procedure", description: "how to do the thing", updated_at: "" },
          { name: "another-procedure", description: "a later one", updated_at: "" },
        ],
      },
    })
    fireEvent.click(screen.getByRole("button", { name: "Copy all skills" }))
    expect(await screen.findByText("Other")).toBeInTheDocument()
    const confirm = screen.getByRole("button", { name: "Copy skills" })
    await waitFor(() => expect(confirm).toBeEnabled())
    fireEvent.click(confirm)
    await waitFor(() =>
      expect(api.copySkills).toHaveBeenCalledWith("pj_1", { to_project: "pj_2" }),
    )
  })

  it("says to create a project when there is nowhere to copy", async () => {
    renderPanel()
    fireEvent.click(screen.getByRole("button", { name: "Copy skill a-procedure" }))
    expect(await screen.findByText("Create another project first.")).toBeInTheDocument()
    expect(screen.getByRole("button", { name: "Copy skill" })).toBeDisabled()
  })

  it("keeps the copy's own status when the source is the shared library", () => {
    renderPanel({
      memory: {
        ...memory,
        skills: [
          {
            name: "from-library",
            description: "how to do the thing",
            updated_at: "",
            origin: { project_id: "library", name: "from-library", digest: "abc", status: "local" },
          },
          {
            name: "gone-library",
            description: "how to do the thing",
            updated_at: "",
            origin: { project_id: "library", name: "gone-library", digest: "abc", status: "missing" },
          },
          {
            name: "library-current",
            description: "how to do the thing",
            updated_at: "",
            origin: { project_id: "library", name: "library-current", digest: "abc", status: "current" },
          },
        ],
      },
    })
    const origins = screen.getAllByTestId("skill-origin").map((node) => node.textContent)
    expect(origins).toEqual([
      "Edited in this project. The source has not changed.",
      "The source skill is gone.",
      "From the shared skill library",
    ])
  })

  it("pulls an upstream change and asks before replacing local edits", async () => {
    const origin = {
      project_id: "pj_2",
      name: "a-procedure",
      digest: "abc",
      project_name: "Other",
    }
    vi.mocked(api.pullSkill).mockResolvedValue({
      name: "a-procedure",
      description: "how to do the thing",
      updated_at: "",
      body: "new steps",
      origin: { ...origin, status: "current" },
    })
    const { onRefresh } = renderPanel({
      memory: {
        ...memory,
        skills: [
          {
            name: "a-procedure",
            description: "how to do the thing",
            updated_at: "",
            origin: { ...origin, status: "update" },
          },
        ],
      },
    })
    expect(screen.getByTestId("skill-origin")).toHaveTextContent("Copied from Other")
    fireEvent.click(screen.getByRole("button", { name: "Update a-procedure from its source" }))
    await waitFor(() => expect(api.pullSkill).toHaveBeenCalledWith("pj_1", "a-procedure", false))
    expect(onRefresh).toHaveBeenCalled()

    renderPanel({
      memory: {
        ...memory,
        skills: [
          {
            name: "a-procedure",
            description: "how to do the thing",
            updated_at: "",
            origin: { ...origin, status: "diverged" },
          },
        ],
      },
    })
    fireEvent.click(screen.getAllByRole("button", { name: "Update a-procedure from its source" })[1])
    expect(screen.getByRole("heading", { name: "Replace local edits?" })).toBeInTheDocument()
    expect(api.pullSkill).toHaveBeenCalledTimes(1)
    fireEvent.click(screen.getByRole("button", { name: "Replace with source" }))
    await waitFor(() => expect(api.pullSkill).toHaveBeenCalledWith("pj_1", "a-procedure", true))
  })
})
