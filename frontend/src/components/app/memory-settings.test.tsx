import { fireEvent, render, screen } from "@testing-library/react"
import { describe, expect, it, vi } from "vitest"

import type { Settings } from "@/lib/types"

import { MemorySettings } from "./memory-settings"

const settings: Settings = {
  server: { addr: "127.0.0.1:1", open_browser: false },
  models: { default: "default", providers: [] },
  swarm: {
    max_concurrent: 1, agent_timeout_seconds: 1, max_turns: 1,
    manager_max_iterations: 1, progress_interval_seconds: 1,
    delta_coalesce_ms: 1, auto_title: true,
  },
  tools: {
    disabled: [], enabled: [],
    proxy: { http: "", https: "", no_proxy: "" }, web_search_max_results: 8,
  },
  memory: {
    enabled: true, auto_review: true, char_limit: 6000, entry_max: 500,
    review_max_iterations: 8, skills_index_max: 50, notifications: "on",
  },
  log: { level: "info" },
}

function showAdvanced() {
  fireEvent.click(screen.getByRole("button", { name: "Advanced settings", expanded: false }))
}

describe("Memory preferences", () => {
  it("shows one memory switch by default and keeps advanced preferences across off and on", () => {
    const onChange = vi.fn()
    const memory = { ...settings.memory, auto_review: false, auto_dream: true, relevant_context: false }
    const view = (enabled: boolean) => (
      <MemorySettings settings={{ ...settings, memory: { ...memory, enabled } }} onChange={onChange} />
    )
    const { rerender } = render(view(true))
    const master = () => screen.getByRole("switch", { name: "Enable memory" })
    expect(screen.getAllByRole("switch")).toEqual([master()])
    expect(screen.queryByRole("spinbutton")).toBeNull()
    expect(screen.queryByRole("combobox")).toBeNull()
    showAdvanced()
    expect(screen.getByLabelText("Relevant project context (experimental)")).not.toBeChecked()
    expect(screen.getByLabelText("Review a conversation when it finishes")).not.toBeChecked()
    expect(onChange).not.toHaveBeenCalled()

    fireEvent.click(master())
    expect(onChange).toHaveBeenLastCalledWith({ ...settings, memory: { ...memory, enabled: false } })
    rerender(view(false))
    expect(screen.queryByRole("button", { name: "Advanced settings" })).toBeNull()
    expect(master()).not.toBeChecked()
    fireEvent.click(master())
    expect(onChange).toHaveBeenLastCalledWith({ ...settings, memory })
    rerender(view(true))
    expect(screen.getAllByRole("switch")).toEqual([master()])
    showAdvanced()
    expect(screen.getByLabelText("Relevant project context (experimental)")).not.toBeChecked()
    expect(onChange).toHaveBeenCalledTimes(2)
  })

  it("keeps the master available when searching for a preference with memory off", () => {
    const onChange = vi.fn()
    const off = { ...settings, memory: { ...settings.memory, enabled: false } }
    render(<MemorySettings settings={off} onChange={onChange} query="Review thinking" />)
    expect(screen.getByRole("switch")).toHaveAccessibleName("Enable memory")
    expect(screen.queryByRole("button", { name: "Advanced settings" })).toBeNull()
    expect(onChange).not.toHaveBeenCalled()
  })

  it("finds the archive switch when searching for an inactive threshold", () => {
    const onChange = vi.fn()
    const query = "Maximum total uses"
    const { rerender } = render(<MemorySettings settings={settings} onChange={onChange} query={query} />)
    const archive = screen.getByRole("switch", { name: "Automatically archive inactive notes" })
    expect(archive).not.toBeChecked()
    expect(screen.queryByLabelText(query)).toBeNull()
    expect(onChange).not.toHaveBeenCalled()
    fireEvent.click(archive)
    rerender(<MemorySettings settings={onChange.mock.calls[0][0]} onChange={onChange} query={query} />)
    expect(screen.getByLabelText(query)).toBeVisible()
    expect(screen.queryByLabelText("Minimum inactivity (days)")).toBeNull()
  })

  it("reveals a searched option, then returns to a single switch without saving", () => {
    const onChange = vi.fn()
    const view = (query: string) => <MemorySettings settings={settings} onChange={onChange} query={query} />
    const { rerender } = render(view("Memory"))
    expect(screen.getByRole("button", { name: "Advanced settings" })).toHaveAttribute("aria-expanded", "false")
    rerender(view("relevant project context"))
    expect(screen.getByLabelText("Relevant project context (experimental)")).toBeVisible()
    expect(screen.queryByLabelText("Review thinking")).toBeNull()
    rerender(view(""))
    expect(screen.queryByLabelText("Relevant project context (experimental)")).toBeNull()
    expect(screen.getByRole("switch")).toHaveAccessibleName("Enable memory")
    expect(onChange).not.toHaveBeenCalled()
  })
})

describe("Memory review thinking", () => {
  it.each([true, false, undefined])("respects the server's relevant context setting (%s)", (relevant_context) => {
    const onChange = vi.fn()
    const configured = { ...settings, memory: { ...settings.memory, relevant_context } }
    render(<MemorySettings settings={configured} onChange={onChange} />)
    showAdvanced()
    const toggle = screen.getByRole("switch", { name: "Relevant project context (experimental)" })
    expect(toggle).toHaveAttribute("aria-checked", String(relevant_context === true))
    expect(onChange).not.toHaveBeenCalled()
    fireEvent.click(toggle)
    expect(onChange.mock.calls[0][0].memory).toEqual({ ...settings.memory, relevant_context: !relevant_context })
  })

  it("shows the low background default for older settings without the field", () => {
    const onChange = vi.fn()
    render(<MemorySettings settings={settings} onChange={onChange} />)
    showAdvanced()
    expect(screen.getByLabelText("Review thinking")).toHaveTextContent("Default (Low)")
    expect(onChange).not.toHaveBeenCalled()
  })

  it.each(["Low", "Medium", "High"])("saves %s only for memory review", (label) => {
    const onChange = vi.fn()
    render(<MemorySettings settings={settings} onChange={onChange} />)
    showAdvanced()
    fireEvent.click(screen.getByLabelText("Review thinking"))
    fireEvent.click(screen.getByRole("option", { name: label }))
    const next = onChange.mock.calls[0][0] as Settings
    expect(next.memory).toEqual({ ...settings.memory, review_reasoning_effort: label.toLowerCase() })
    expect(next.swarm).toEqual(settings.swarm)
    expect(next.models).toEqual(settings.models)
  })

  it("saves disabled thinking explicitly for memory review", () => {
    const onChange = vi.fn()
    render(<MemorySettings settings={settings} onChange={onChange} />)
    showAdvanced()
    fireEvent.click(screen.getByLabelText("Review thinking"))
    fireEvent.click(screen.getByRole("option", { name: "None" }))
    const next = onChange.mock.calls[0][0] as Settings
    expect(next.memory).toEqual({ ...settings.memory, review_reasoning_effort: "none" })
    expect(next.swarm).toEqual(settings.swarm)
    expect(next.models).toEqual(settings.models)
  })

  it("saves inheritance explicitly and Default as blank", () => {
    const onChange = vi.fn()
    const { rerender } = render(<MemorySettings settings={settings} onChange={onChange} />)
    showAdvanced()
    fireEvent.click(screen.getByLabelText("Review thinking"))
    fireEvent.click(screen.getByRole("option", { name: "Inherit conversation" }))
    expect((onChange.mock.calls[0][0] as Settings).memory.review_reasoning_effort).toBe("inherit")
    rerender(<MemorySettings
      settings={{ ...settings, memory: { ...settings.memory, review_reasoning_effort: "high" } }}
      onChange={onChange}
    />)
    fireEvent.click(screen.getByLabelText("Review thinking"))
    fireEvent.click(screen.getByRole("option", { name: "Default (Low)" }))
    expect((onChange.mock.calls[1][0] as Settings).memory).toEqual({ ...settings.memory, review_reasoning_effort: "" })
  })
})


describe("Skill age settings", () => {
  it("shows the configured threshold and saves an edited value", () => {
    const onChange = vi.fn()
    const configured = { ...settings, memory: { ...settings.memory, skill_stale_days: 37 } }
    render(<MemorySettings settings={configured} onChange={onChange} />)
    showAdvanced()
    const threshold = screen.getByLabelText("Unviewed skill threshold (days)")
    expect(threshold).toHaveValue(37)
    fireEvent.change(threshold, { target: { value: "45" } })
    expect(onChange).toHaveBeenCalledWith({
      ...configured, memory: { ...configured.memory, skill_stale_days: 45 },
    })
    expect(screen.getByText(/candidates for review.*never deleted automatically/i)).toBeInTheDocument()
  })
})

describe("Generated note retention", () => {
  it("keeps archiving off unless enabled and saves the inactivity and usage thresholds", () => {
    const onChange = vi.fn()
    const configured = {
      ...settings, memory: { ...settings.memory, note_prune_inactive_days: 90, note_prune_max_uses: 0 },
    }
    const { rerender } = render(<MemorySettings settings={configured} onChange={onChange} />)
    showAdvanced()
    const toggle = screen.getByRole("switch", { name: "Automatically archive inactive notes" })
    expect(toggle).not.toBeChecked()
    expect(screen.queryByLabelText("Minimum inactivity (days)")).not.toBeInTheDocument()
    fireEvent.click(toggle)
    const enabled = { ...configured, memory: { ...configured.memory, auto_prune_notes: true } }
    expect(onChange).toHaveBeenLastCalledWith(enabled)
    rerender(<MemorySettings settings={enabled} onChange={onChange} />)

    const days = screen.getByLabelText("Minimum inactivity (days)")
    const uses = screen.getByLabelText("Maximum total uses")
    expect(days).toHaveValue(90)
    expect(uses).toHaveValue(0)
    fireEvent.change(days, { target: { value: "120" } })
    expect(onChange).toHaveBeenLastCalledWith({
      ...enabled, memory: { ...enabled.memory, note_prune_inactive_days: 120 },
    })
    fireEvent.change(uses, { target: { value: "3" } })
    expect(onChange).toHaveBeenLastCalledWith({
      ...enabled, memory: { ...enabled.memory, note_prune_max_uses: 3 },
    })
  })
})

describe("Project skill verification", () => {
  it.each([
    { enabled: false, auto_review: true },
    { enabled: true, auto_review: false },
  ])("hides skill verification until memory and review are both on (%j)", (prerequisites) => {
    const onChange = vi.fn()
    const { rerender } = render(<MemorySettings
      settings={{ ...settings, memory: { ...settings.memory, ...prerequisites, auto_dream: true } }}
      onChange={onChange}
    />)
    if (prerequisites.enabled) showAdvanced()
    expect(screen.queryByRole("switch", { name: "Verify and correct project skills" })).toBeNull()
    rerender(<MemorySettings
      settings={{ ...settings, memory: { ...settings.memory, auto_dream: true } }}
      onChange={onChange}
    />)
    if (!prerequisites.enabled) showAdvanced()
    const toggle = screen.getByRole("switch", { name: "Verify and correct project skills" })
    expect(toggle).toBeEnabled()
    expect(toggle).toBeChecked()
    expect(onChange).not.toHaveBeenCalled()
  })
})

describe("Memory settings that do nothing yet", () => {
  it("keeps only the master switch while memory is off", () => {
    render(<MemorySettings
      settings={{ ...settings, memory: { ...settings.memory, enabled: false, auto_review: true } }}
      onChange={vi.fn()}
    />)
    expect(screen.getByRole("switch", { name: "Enable memory" })).toBeInTheDocument()
    expect(screen.queryByRole("switch", { name: "Review a conversation when it finishes" })).toBeNull()
    expect(screen.queryByRole("heading", { name: "Budget" })).toBeNull()
    expect(screen.queryByLabelText("Per-note cap (characters)")).toBeNull()
  })

  it("hides review-only controls while automatic review is off", () => {
    render(<MemorySettings
      settings={{ ...settings, memory: { ...settings.memory, auto_review: false } }}
      onChange={vi.fn()}
    />)
    showAdvanced()
    expect(screen.getByRole("switch", { name: "Review a conversation when it finishes" })).toBeInTheDocument()
    expect(screen.queryByLabelText("Review thinking")).toBeNull()
    expect(screen.queryByLabelText("After a review")).toBeNull()
    expect(screen.queryByLabelText("Review tool rounds")).toBeNull()
    expect(screen.getByLabelText("Notes budget (characters)")).toBeInTheDocument()
    expect(screen.getByLabelText("Skills listed in the prompt")).toBeInTheDocument()
  })
})
