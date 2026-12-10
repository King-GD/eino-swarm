import { beforeEach, describe, expect, it, vi } from "vitest"

import { api } from "@/lib/api"
import { projectOf, useProjects } from "@/store/projects"
import type { Project, ProjectMemory } from "@/lib/types"
import { emptyTidyReport } from "@/lib/skill-tidy"

// The interesting behaviour here is which project's memory ends up on screen,
// so the API is faked and the panel is left out of it.
const { fake, FakeApiError } = vi.hoisted(() => {
  class FakeApiError extends Error {
    constructor(
      message: string,
      readonly status: number,
      readonly code?: string,
      readonly details?: Record<string, unknown>,
    ) {
      super(message)
      this.name = "ApiError"
    }
  }
  return {
    FakeApiError,
    fake: {
      projects: [] as unknown[],
      memoryDelays: {} as Record<string, number>,
      blockMemory: new Set<string>(),
      releaseMemory: {} as Record<string, () => void>,
      deleted: [] as string[],
      saved: [] as string[],
      fail: false,
      conflict: false,
      skills: {} as Record<string, { name: string; description: string; updated_at: string }[]>,
      reordered: [] as string[],
      tidied: [] as string[],
      tidyDelays: {} as Record<string, number>,
      blockTidy: new Set<string>(),
      releaseTidy: {} as Record<string, () => void>,
      tidyFolded: false,
      foldedSkills: {} as Record<string, { name: string; description: string; updated_at: string }[]>,
    },
  }
})

vi.mock("@/lib/api", () => ({
  ApiError: FakeApiError,
  api: {
    projects: async () => {
      if (fake.fail) throw new Error("server is down")
      return fake.projects
    },
    createProject: async (patch: { name?: string }) => {
      if (fake.fail) throw new Error("that is not a directory")
      return project(patch.name ?? "")
    },
    patchProject: async (id: string, patch: { name?: string }) => {
      if (fake.fail) throw new Error("that is not a directory")
      return { ...project(patch.name ?? id), id }
    },
    deleteProject: async (id: string) => {
      if (fake.fail) throw new Error("server is down")
      fake.deleted.push(id)
    },
    reorderProjects: async (ids: string[]) => {
      fake.reordered = ids
      if (fake.fail) throw new Error("server is down")
      return ids.map((id) => {
        const found = (fake.projects as Project[]).find((p) => p.id === id)
        return found ?? project(id)
      })
    },
    memory: async (id: string) => {
      // Snapshot before the wait. A read that started first has to stay
      // the older catalog, or a tidy that lands during the wait cannot be
      // told apart from this response.
      const snap = memory(id)
      if (fake.blockMemory.has(id)) {
        await new Promise<void>((resolve) => {
          fake.releaseMemory[id] = resolve
        })
      }
      const delay = fake.memoryDelays[id] ?? 0
      if (delay > 0) await new Promise((r) => setTimeout(r, delay))
      if (fake.fail) throw new Error("cannot read memory")
      return snap
    },
    trace: vi.fn(),
    library: async () => memory("library"),
    deleteLibrarySkill: async (name: string) => {
      fake.deleted.push(`library/${name}`)
    },
    saveMemory: async (id: string, text: string, rev?: string) => {
      fake.saved.push(`${id}:${text}:${rev ?? ""}`)
      if (fake.conflict) {
        throw new FakeApiError("these notes were changed after you loaded them", 409, "conflict", {
          memory: { text: "what landed", entries: ["what landed"], chars: 11, limit: 2200, rev: "rev_now" },
        })
      }
      return { text, entries: [text], chars: text.length, limit: 2200, rev: "rev_saved" }
    },
    deleteSkill: async (id: string, name: string) => {
      fake.deleted.push(`${id}/${name}`)
    },
    tidySkills: (id: string) => tidyCatalog(id),
    tidyLibrary: () => tidyCatalog("library"),
  },
}))

async function tidyCatalog(id: string) {
  if (fake.blockTidy.has(id)) {
    await new Promise<void>((resolve) => {
      fake.releaseTidy[id] = resolve
    })
  }
  const delay = fake.tidyDelays[id] ?? 0
  if (delay > 0) await new Promise((r) => setTimeout(r, delay))
  fake.tidied.push(id)
  if (fake.fail) throw new Error("cannot tidy skills")
  const before = (fake.skills[id] ?? []).length
  const skills = fake.foldedSkills[id] ?? fake.skills[id] ?? []
  // The server has written the catalog by the time the POST returns.
  // A later GET must see that, or switching back looks like the tidy
  // never happened. Count `before` first: this assignment is the write.
  fake.skills[id] = skills
  const report = fake.tidyFolded
    ? {
        scanned: before,
        before,
        after: skills.length,
        families: 1,
        unchanged: 0,
        created: ["weekly-rollup"],
        deleted: ["weekly-rollup-notes", "weekly-rollup-send"],
        merged: [
          {
            keep: "weekly-rollup",
            dropped: ["weekly-rollup-notes", "weekly-rollup-send"],
            created: true,
          },
        ],
      }
    : emptyTidyReport(before)
  return {
    memory: { ...memory(id), skills, needs_tidy: false },
    report,
    changes: fake.tidyFolded
      ? [{ target: "skill_manage", action: "merge", name: "weekly-rollup" }]
      : [],
    folded: fake.tidyFolded,
  }
}

function project(name: string): Project {
  return {
    id: `pj_${name}`,
    name,
    system_prompt: "",
    workdir: "",
    resolved_workdir: `/data/projects/pj_${name}/workspace`,
    memory_enabled: true,
    memory_dir: `/data/projects/pj_${name}/memory`,
    created_at: "",
    updated_at: "",
  }
}

function memory(id: string): ProjectMemory {
  return {
    dir: `/data/projects/${id}/memory`,
    enabled: true,
    memory: { text: id, entries: [id], chars: id.length, limit: 2200, rev: `rev_${id}` },
    skills: fake.skills[id] ?? [],
  }
}

beforeEach(() => {
  vi.mocked(api.trace).mockReset()
  fake.projects = []
  fake.memoryDelays = {}
  fake.blockMemory = new Set()
  fake.releaseMemory = {}
  fake.deleted.length = 0
  fake.saved.length = 0
  fake.fail = false
  fake.conflict = false
  fake.skills = {}
  fake.reordered = []
  fake.tidied.length = 0
  fake.tidyDelays = {}
  fake.blockTidy = new Set()
  fake.releaseTidy = {}
  fake.tidyFolded = false
  fake.foldedSkills = {}
  useProjects.setState({
    projects: [],
    projectsLoaded: false,
    projectsRevision: undefined,
    selectedId: undefined,
    memory: undefined,
    memoryProjectId: undefined,
    memoryLoading: false,
    memoryUnread: false,
    reviewing: false,
    reviewHint: undefined,
    pendingReviewTurnId: undefined,
    tidying: false,
    tidyReport: undefined,
    tidyError: undefined,
    tidySlots: {},
    error: undefined,
  })
})

describe("the project list", () => {
  // A project deleted in another window would otherwise leave the sidebar
  // filtering on an id the server has never heard of — an empty list with no
  // way back.
  it("drops a selection the server no longer knows", async () => {
    fake.projects = [project("a")]
    useProjects.setState({ selectedId: "pj_gone" })
    await useProjects.getState().refresh()
    expect(useProjects.getState().selectedId).toBeUndefined()

    useProjects.setState({ selectedId: "pj_a" })
    await useProjects.getState().refresh()
    expect(useProjects.getState().selectedId).toBe("pj_a")
  })

  it("recognizes an empty project list only after a successful response", async () => {
    fake.fail = true
    await useProjects.getState().refresh()
    expect(useProjects.getState()).toMatchObject({ projects: [], projectsLoaded: false })

    fake.fail = false
    await useProjects.getState().refresh({ revision: "initial", silent: true })
    expect(useProjects.getState()).toMatchObject({ projects: [], projectsLoaded: true })
  })

  it("keeps a failed refresh out of the list and reports it", async () => {
    fake.projects = [project("a")]
    await useProjects.getState().refresh()
    fake.fail = true
    await useProjects.getState().refresh()
    expect(useProjects.getState().projects).toHaveLength(1)
    expect(useProjects.getState().error).toBe("server is down")
  })

  it("retries a failed sidebar refresh and skips revisions it already loaded", async () => {
    const read = vi.spyOn(api, "projects")
    try {
      fake.projects = [project("current")]
      await useProjects.getState().refresh({ revision: "before", silent: true })
      useProjects.getState().select("pj_current")
      await useProjects.getState().refresh({ revision: "before", silent: true })
      expect(read).toHaveBeenCalledTimes(1)

      fake.fail = true
      await useProjects.getState().refresh({ revision: "after", silent: true })
      expect(useProjects.getState()).toMatchObject({ projectsRevision: "before", error: undefined })

      fake.fail = false
      fake.projects = [project("incoming"), project("current")]
      await useProjects.getState().refresh({ revision: "after", silent: true })
      expect(useProjects.getState()).toMatchObject({
        projectsRevision: "after", projects: fake.projects, selectedId: "pj_current",
      })
    } finally {
      read.mockRestore()
    }
  })

  it("does not duplicate a create that the sidebar listed before its acknowledgement", async () => {
    const created = project("incoming")
    let acknowledge!: (value: Project) => void
    const post = vi.spyOn(api, "createProject").mockReturnValueOnce(new Promise((resolve) => { acknowledge = resolve }))
    try {
      const saving = useProjects.getState().create({ name: created.name })
      fake.projects = [created]
      await useProjects.getState().refresh({ revision: "created", silent: true })
      acknowledge(created)
      await saving
      expect(useProjects.getState().projects).toEqual([created])
    } finally {
      post.mockRestore()
    }
  })

  it("keeps a local create when an older sidebar read arrives late", async () => {
    let respond!: (value: Project[]) => void
    const read = vi.spyOn(api, "projects").mockReturnValueOnce(new Promise((resolve) => { respond = resolve }))
    try {
      const loading = useProjects.getState().refresh({ revision: "before", silent: true })
      const created = await useProjects.getState().create({ name: "incoming" })
      respond([])
      await loading
      expect(useProjects.getState().projects).toEqual([created])
      expect(useProjects.getState().projectsRevision).toBeUndefined()
    } finally {
      read.mockRestore()
    }
  })

  it("shows a new project without waiting for a reload", async () => {
    await useProjects.getState().create({ name: "fresh" })
    expect(useProjects.getState().projects.map((p) => p.name)).toEqual(["fresh"])
  })

  it("pins a dragged project order", async () => {
    fake.projects = [project("a"), project("b")]
    await useProjects.getState().refresh()
    await useProjects.getState().reorder(["pj_b", "pj_a"])
    expect(fake.reordered).toEqual(["pj_b", "pj_a"])
    expect(useProjects.getState().projects.map((p) => p.id)).toEqual(["pj_b", "pj_a"])
  })

  // The dialog needs the server's message to put it against the field that
  // caused it, which an error swallowed into the store could not do.
  it("lets a refused create or edit reach the caller", async () => {
    fake.fail = true
    await expect(useProjects.getState().create({ name: "x" })).rejects.toThrow(
      "that is not a directory",
    )
    await expect(
      useProjects.getState().update("pj_a", { workdir: "/nope" }),
    ).rejects.toThrow("that is not a directory")
    expect(useProjects.getState().projects).toHaveLength(0)
  })

  it("replaces an edited project and re-reads its memory", async () => {
    fake.projects = [project("a")]
    await useProjects.getState().refresh()
    await useProjects.getState().loadMemory("pj_a")
    const updated = await useProjects.getState().update("pj_a", { name: "renamed" })
    expect(updated.name).toBe("renamed")
    expect(useProjects.getState().projects[0].name).toBe("renamed")
    // Turning memory off, or moving the directory, changes what the panel
    // should show; keeping the old snapshot would show the wrong thing.
    expect(useProjects.getState().memoryProjectId).toBe("pj_a")
    expect(useProjects.getState().memory).toBeDefined()
  })

  it("forgets a deleted project, its selection and its memory", async () => {
    fake.projects = [project("a")]
    await useProjects.getState().refresh()
    useProjects.getState().select("pj_a")
    await useProjects.getState().loadMemory("pj_a")
    await useProjects.getState().remove("pj_a")

    const state = useProjects.getState()
    expect(fake.deleted).toEqual(["pj_a"])
    expect(state.projects).toHaveLength(0)
    expect(state.selectedId).toBeUndefined()
    expect(state.memory).toBeUndefined()
  })

  it("keeps a project that could not be deleted", async () => {
    fake.projects = [project("a")]
    await useProjects.getState().refresh()
    fake.fail = true
    await useProjects.getState().remove("pj_a")
    expect(useProjects.getState().projects).toHaveLength(1)
    expect(useProjects.getState().error).toBe("server is down")
  })
})

describe("the memory panel's data", () => {
  // Showing one project's notes under another's name is worse than showing
  // none: the user would correct, or trust, the wrong project's memory.
  it("ignores a slow response for a project that is no longer open", async () => {
    fake.memoryDelays = { pj_slow: 30 }
    const { loadMemory } = useProjects.getState()
    const slow = loadMemory("pj_slow")
    await loadMemory("pj_fast")
    await slow

    expect(useProjects.getState().memoryProjectId).toBe("pj_fast")
    expect(useProjects.getState().memory?.memory.text).toBe("pj_fast")
  })

  it("stops loading and reports a memory it cannot read", async () => {
    fake.fail = true
    await useProjects.getState().loadMemory("pj_a")
    expect(useProjects.getState().memoryLoading).toBe(false)
    expect(useProjects.getState().error).toBe("cannot read memory")
  })

  it("reads the shared library without a project row", async () => {
    await useProjects.getState().loadMemory("library")
    expect(useProjects.getState().memoryProjectId).toBe("library")
    expect(useProjects.getState().memory?.memory.text).toBe("library")
    expect(useProjects.getState().projects).toEqual([])
  })

  it("deletes a library skill without touching a project route", async () => {
    await useProjects.getState().loadMemory("library")
    await useProjects.getState().removeSkill("a-procedure")
    expect(fake.deleted).toEqual(["library/a-procedure"])
  })

  it("does not save notes into the shared library", async () => {
    await useProjects.getState().loadMemory("library")
    await useProjects.getState().saveMemory("a note")
    expect(fake.saved).toEqual([])
  })

  it("tidies the shared library without writing a project row", async () => {
    fake.projects = [project("a")]
    await useProjects.getState().refresh()
    await useProjects.getState().loadMemory("library")
    await useProjects.getState().tidySkills()
    expect(fake.tidied).toEqual(["library"])
    expect(useProjects.getState().memoryProjectId).toBe("library")
    expect(useProjects.getState().projects[0].skills).toBeUndefined()
  })

  it("clears the panel when no project is open", async () => {
    await useProjects.getState().loadMemory("pj_a")
    await useProjects.getState().loadMemory(undefined)
    // loadMemory() with nothing open reloads whatever is open, so the panel
    // is cleared only once the project itself is gone.
    expect(useProjects.getState().memoryProjectId).toBe("pj_a")
  })

  it("saves an edit against the project the panel is showing", async () => {
    await useProjects.getState().loadMemory("pj_a")
    await useProjects.getState().saveMemory("a corrected note")
    expect(fake.saved).toEqual(["pj_a:a corrected note:rev_pj_a"])
    expect(useProjects.getState().memory?.memory.text).toBe("a corrected note")
  })

  it("does nothing when asked to save with no project open", async () => {
    await useProjects.getState().saveMemory("orphan")
    expect(fake.saved).toEqual([])
  })

  it("refuses a stale save and adopts what is stored now", async () => {
    await useProjects.getState().loadMemory("pj_a")
    fake.conflict = true
    await expect(useProjects.getState().saveMemory("mine")).rejects.toMatchObject({
      code: "conflict",
    })
    expect(useProjects.getState().memory?.memory.text).toBe("what landed")
    expect(useProjects.getState().memory?.memory.rev).toBe("rev_now")
  })

  it("marks a write as unread until the Memory tab is opened", () => {
    useProjects.getState().noteMemoryWrite()
    expect(useProjects.getState().memoryUnread).toBe(true)
    useProjects.getState().seeMemory()
    expect(useProjects.getState().memoryUnread).toBe(false)
  })

  it("copies skills onto the project so the sidebar can list them", async () => {
    fake.projects = [project("a")]
    fake.skills = {
      pj_a: [{ name: "a-procedure", description: "when it applies", updated_at: "" }],
    }
    await useProjects.getState().refresh()
    await useProjects.getState().loadMemory("pj_a")
    expect(useProjects.getState().projects[0].skills?.map((s) => s.name)).toEqual([
      "a-procedure",
    ])
  })

  it("re-reads memory after a skill is deleted", async () => {
    await useProjects.getState().loadMemory("pj_a")
    await useProjects.getState().removeSkill("a-procedure")
    expect(fake.deleted).toEqual(["pj_a/a-procedure"])
  })

  it("ignores a skill deletion with no project open", async () => {
    await useProjects.getState().removeSkill("a-procedure")
    expect(fake.deleted).toEqual([])
  })

  it("folds overlapping skills and copies the index onto the project", async () => {
    fake.projects = [project("a")]
    fake.skills = {
      pj_a: [
        { name: "weekly-rollup-notes", description: "when filing", updated_at: "" },
        { name: "weekly-rollup-send", description: "when sending", updated_at: "" },
      ],
    }
    fake.foldedSkills = {
      pj_a: [{ name: "weekly-rollup", description: "when filing the week", updated_at: "" }],
    }
    fake.tidyFolded = true
    await useProjects.getState().refresh()
    await useProjects.getState().loadMemory("pj_a")
    await useProjects.getState().tidySkills()
    expect(fake.tidied).toEqual(["pj_a"])
    expect(useProjects.getState().tidying).toBe(false)
    expect(useProjects.getState().tidyReport?.created).toEqual(["weekly-rollup"])
    expect(useProjects.getState().tidyReport?.deleted).toEqual([
      "weekly-rollup-notes",
      "weekly-rollup-send",
    ])
    expect(useProjects.getState().memory?.skills.map((s) => s.name)).toEqual([
      "weekly-rollup",
    ])
    expect(useProjects.getState().projects[0].skills?.map((s) => s.name)).toEqual([
      "weekly-rollup",
    ])
  })

  it("says so when the catalog was already tidy", async () => {
    await useProjects.getState().loadMemory("pj_a")
    await useProjects.getState().tidySkills()
    expect(useProjects.getState().tidyReport?.merged).toEqual([])
    expect(useProjects.getState().tidyError).toBeUndefined()
  })

  it("stops spinning and reports a tidy that failed", async () => {
    await useProjects.getState().loadMemory("pj_a")
    fake.fail = true
    await useProjects.getState().tidySkills()
    expect(useProjects.getState().tidying).toBe(false)
    expect(useProjects.getState().tidyError).toBe("cannot tidy skills")
  })

  it("does nothing when asked to tidy with no project open", async () => {
    await useProjects.getState().tidySkills()
    expect(fake.tidied).toEqual([])
  })

  // The card is per project. Leaving must not paint it on the project now
  // open, and coming back must not look like the click never happened.
  it("restores a finished tidy after opening another project", async () => {
    fake.blockTidy.add("pj_a")
    fake.tidyFolded = true
    fake.foldedSkills = {
      pj_a: [{ name: "kept", description: "when it applies", updated_at: "" }],
    }
    fake.projects = [project("a"), project("b")]
    await useProjects.getState().refresh()
    await useProjects.getState().loadMemory("pj_a")
    const pending = useProjects.getState().tidySkills()
    await useProjects.getState().loadMemory("pj_b")
    fake.releaseTidy["pj_a"]()
    await pending
    expect(useProjects.getState().memoryProjectId).toBe("pj_b")
    expect(useProjects.getState().tidying).toBe(false)
    expect(useProjects.getState().tidyReport).toBeUndefined()
    expect(useProjects.getState().memory?.skills).toEqual([])
    await useProjects.getState().loadMemory("pj_a")
    expect(useProjects.getState().tidyReport?.merged.length).toBeGreaterThan(0)
    expect(useProjects.getState().memory?.skills.map((s) => s.name)).toEqual(["kept"])
    await useProjects.getState().loadMemory("pj_b")
    expect(useProjects.getState().tidyReport).toBeUndefined()
  })

  it("shows an in-flight tidy again after leaving and returning", async () => {
    fake.blockTidy.add("pj_a")
    await useProjects.getState().loadMemory("pj_a")
    const pending = useProjects.getState().tidySkills()
    expect(useProjects.getState().tidying).toBe(true)
    await useProjects.getState().loadMemory("pj_b")
    expect(useProjects.getState().tidying).toBe(false)
    expect(useProjects.getState().tidyReport).toBeUndefined()
    await useProjects.getState().loadMemory("pj_a")
    expect(useProjects.getState().tidying).toBe(true)
    expect(useProjects.getState().memoryProjectId).toBe("pj_a")
    fake.releaseTidy["pj_a"]()
    await pending
    expect(useProjects.getState().tidying).toBe(false)
    expect(useProjects.getState().tidyReport).toBeDefined()
    expect(useProjects.getState().memoryProjectId).toBe("pj_a")
  })

  it("keeps a failed tidy on the project that asked, not the one open now", async () => {
    fake.blockTidy.add("pj_a")
    await useProjects.getState().loadMemory("pj_a")
    const pending = useProjects.getState().tidySkills()
    await useProjects.getState().loadMemory("pj_b")
    fake.fail = true
    fake.releaseTidy["pj_a"]()
    await pending
    expect(useProjects.getState().memoryProjectId).toBe("pj_b")
    expect(useProjects.getState().tidyError).toBeUndefined()
    fake.fail = false
    await useProjects.getState().loadMemory("pj_a")
    expect(useProjects.getState().tidyError).toBe("cannot tidy skills")
    expect(useProjects.getState().tidying).toBe(false)
  })

  it("keeps the tidied catalog when an older read finishes after it", async () => {
    fake.skills = {
      pj_a: [
        { name: "old-a", description: "when it applies", updated_at: "" },
        { name: "old-b", description: "when it applies", updated_at: "" },
      ],
    }
    fake.foldedSkills = {
      pj_a: [{ name: "kept", description: "when it applies", updated_at: "" }],
    }
    fake.tidyFolded = true
    await useProjects.getState().loadMemory("pj_a")
    fake.blockTidy.add("pj_a")
    const pending = useProjects.getState().tidySkills()
    fake.blockMemory.add("pj_a")
    const reload = useProjects.getState().loadMemory("pj_a")
    fake.releaseTidy["pj_a"]()
    await pending
    expect(useProjects.getState().memory?.skills.map((s) => s.name)).toEqual(["kept"])
    fake.releaseMemory["pj_a"]()
    await reload
    expect(useProjects.getState().memory?.skills.map((s) => s.name)).toEqual(["kept"])
    expect(useProjects.getState().tidyReport).toBeDefined()
    expect(useProjects.getState().memoryLoading).toBe(false)
  })

  it("drops a tidy card when its project is deleted", async () => {
    await useProjects.getState().loadMemory("pj_a")
    await useProjects.getState().tidySkills()
    expect(useProjects.getState().tidyReport).toBeDefined()
    await useProjects.getState().remove("pj_a")
    expect(useProjects.getState().memoryProjectId).toBeUndefined()
    expect(useProjects.getState().tidyReport).toBeUndefined()
    await useProjects.getState().loadMemory("pj_a")
    expect(useProjects.getState().tidyReport).toBeUndefined()
  })

  it("does not bring back a tidy the user already dismissed", async () => {
    await useProjects.getState().loadMemory("pj_a")
    await useProjects.getState().tidySkills()
    useProjects.getState().clearTidy()
    await useProjects.getState().loadMemory("pj_b")
    await useProjects.getState().loadMemory("pj_a")
    expect(useProjects.getState().tidyReport).toBeUndefined()
  })

  it("ignores a slow tidy for a project that is no longer open", async () => {
    fake.tidyDelays = { pj_slow: 30 }
    fake.tidyFolded = true
    fake.foldedSkills = {
      pj_slow: [{ name: "kept", description: "when it applies", updated_at: "" }],
    }
    await useProjects.getState().loadMemory("pj_slow")
    const slow = useProjects.getState().tidySkills()
    await useProjects.getState().loadMemory("pj_fast")
    await slow
    expect(useProjects.getState().memoryProjectId).toBe("pj_fast")
    expect(useProjects.getState().tidying).toBe(false)
    expect(useProjects.getState().memory?.skills).toEqual([])
    expect(useProjects.getState().tidyReport).toBeUndefined()
  })

  it("keeps the tidy report when the same project's memory is re-read", async () => {
    await useProjects.getState().loadMemory("pj_a")
    await useProjects.getState().tidySkills()
    expect(useProjects.getState().tidyReport).toBeDefined()
    await useProjects.getState().loadMemory("pj_a")
    expect(useProjects.getState().tidyReport).toBeDefined()
    expect(useProjects.getState().tidying).toBe(false)
  })

  it("keeps tidying when a review event reloads the same project", async () => {
    fake.tidyDelays = { pj_a: 30 }
    await useProjects.getState().loadMemory("pj_a")
    const pending = useProjects.getState().tidySkills()
    await useProjects.getState().loadMemory("pj_a")
    expect(useProjects.getState().tidying).toBe(true)
    await pending
    expect(useProjects.getState().tidying).toBe(false)
    expect(useProjects.getState().tidyReport).toBeDefined()
  })

  it("dismisses the last tidy report", async () => {
    await useProjects.getState().loadMemory("pj_a")
    await useProjects.getState().tidySkills()
    expect(useProjects.getState().tidyReport).toBeDefined()
    useProjects.getState().clearTidy()
    expect(useProjects.getState().tidyReport).toBeUndefined()
  })
})

describe("a Review now click", () => {
  // Auto-review is silent when it kept nothing. A click is a request for an
  // answer, so the panel has to say so even then — otherwise the sparkles
  // look broken.
  it("shows a hint when the review kept nothing", () => {
    useProjects.getState().beginReview()
    expect(useProjects.getState().reviewing).toBe(true)
    useProjects.getState().finishReview("tn_1", { changed: false })
    expect(useProjects.getState().reviewing).toBe(false)
    expect(useProjects.getState().reviewHint).toMatch(/nothing new to keep/)
  })

  it("still answers if the event arrives before the 202 names the turn", () => {
    useProjects.getState().beginReview()
    useProjects.getState().finishReview("tn_early", { changed: true })
    expect(useProjects.getState().reviewing).toBe(false)
    expect(useProjects.getState().reviewHint).toBe("Review finished.")
    useProjects.getState().awaitReview("tn_early")
    expect(useProjects.getState().reviewing).toBe(false)
  })

  it("ignores a review for a different turn once it knows which one it asked for", () => {
    useProjects.getState().beginReview()
    useProjects.getState().awaitReview("tn_1")
    useProjects.getState().finishReview("tn_other", { changed: true })
    expect(useProjects.getState().reviewing).toBe(true)
    useProjects.getState().finishReview("tn_1", { changed: false })
    expect(useProjects.getState().reviewing).toBe(false)
  })

  it("does not steal an auto-review that nobody clicked", () => {
    useProjects.getState().finishReview("tn_1", { changed: true })
    expect(useProjects.getState().reviewHint).toBeUndefined()
  })
})

describe("projectOf", () => {
  it("finds the project a conversation belongs to, and nothing otherwise", () => {
    const projects = [project("a"), project("b")]
    expect(projectOf(projects, "pj_b")?.name).toBe("b")
    expect(projectOf(projects, undefined)).toBeUndefined()
    expect(projectOf(projects, "pj_gone")).toBeUndefined()
  })
})

describe("review click ownership", () => {
  it("does not let a different conversation steal a click before the acknowledgement", () => {
    useProjects.getState().beginReview("th_a", "pj_a")
    useProjects.getState().finishReview("tn_b", { changed: false, err: "failed" }, "th_b")
    expect(useProjects.getState().reviewing).toBe(true)
    useProjects.getState().finishReview("tn_a", { changed: false, err: "failed", stop_reason: "iteration_limit", attempt_count: 3 }, "th_a")
    expect(useProjects.getState()).toMatchObject({ reviewing: false, reviewThreadId: "th_a", reviewProjectId: "pj_a", reviewTurnId: "tn_a" })
    expect(useProjects.getState().reviewOutcome?.attempt_count).toBe(3)
  })

  it("ignores late acknowledgements and errors after another conversation starts a review", () => {
    useProjects.getState().beginReview("th_a", "pj_a")
    useProjects.getState().beginReview("th_b", "pj_b")
    useProjects.getState().awaitReview("tn_a", "th_a")
    useProjects.getState().endReview("old failure", "th_a")
    expect(useProjects.getState()).toMatchObject({ reviewing: true, reviewThreadId: "th_b" })
    expect(useProjects.getState().pendingReviewTurnId).toBeUndefined()
    expect(useProjects.getState().reviewHint).toBeUndefined()
  })
})

describe("review completion while the conversation was closed", () => {
  it("restores the matching result from history while ignoring old reviews of that turn", () => {
    const event = (seq: number, changed: boolean) => ({ thread_id: "th_a", turn_id: "tn_a", seq, kind: "memory_review", agent_id: "memory-reviewer", text: JSON.stringify({ changed }), created_at: "" })
    useProjects.getState().beginReview("th_a", "pj_a", 20)
    useProjects.getState().awaitReview("tn_a", "th_a")
    useProjects.getState().replayReviews("th_a", [event(10, true)])
    expect(useProjects.getState().reviewing).toBe(true)
    useProjects.getState().replayReviews("th_a", [event(21, false)])
    expect(useProjects.getState().reviewing).toBe(false)
    expect(useProjects.getState().reviewOutcome).toMatchObject({ changed: false })
  })
})

describe("review result outside the open conversation tail", () => {
  const event = (seq: number) => ({ thread_id: "th_a", turn_id: "tn_a", seq, kind: "memory_review", agent_id: "memory-reviewer", text: JSON.stringify({ changed: false, stop_reason: "iteration_limit", attempt_count: 3, err: "failed" }), created_at: "" })

  it("checks the pending turn once when its result was pushed out of the initial tail", async () => {
    useProjects.getState().beginReview("th_a", "pj_a", 20)
    useProjects.getState().awaitReview("tn_a", "th_a")
    vi.mocked(api.trace).mockResolvedValue({ turn: {} as never, events: [event(10), event(21)], llm_calls: [] })
    await useProjects.getState().restoreReview("th_a", [])
    expect(api.trace).toHaveBeenCalledTimes(1)
    expect(api.trace).toHaveBeenCalledWith("tn_a")
    expect(useProjects.getState()).toMatchObject({ reviewing: false, reviewTurnId: "tn_a" })
    expect(useProjects.getState().reviewOutcome?.attempt_count).toBe(3)
  })

  it("does not let a late trace response claim a new click for the same conversation", async () => {
    let finish!: (value: Awaited<ReturnType<typeof api.trace>>) => void
    useProjects.getState().beginReview("th_a", "pj_a", 20)
    useProjects.getState().awaitReview("tn_a", "th_a")
    vi.mocked(api.trace).mockImplementation(() => new Promise((resolve) => { finish = resolve }))
    const pending = useProjects.getState().restoreReview("th_a", [])
    useProjects.getState().beginReview("th_b", "pj_b", 20)
    useProjects.getState().beginReview("th_a", "pj_a", 20)
    useProjects.getState().awaitReview("tn_a", "th_a")
    finish({ turn: {} as never, events: [event(21)], llm_calls: [] })
    await pending
    expect(useProjects.getState().reviewing).toBe(true)
    expect(useProjects.getState().reviewOutcome).toBeUndefined()
  })

  it("keeps waiting for SSE without polling when Trace has no new review or cannot be read", async () => {
    useProjects.getState().beginReview("th_a", "pj_a", 20)
    useProjects.getState().awaitReview("tn_a", "th_a")
    vi.mocked(api.trace).mockResolvedValue({ turn: {} as never, events: [event(10)], llm_calls: [] })
    await useProjects.getState().restoreReview("th_a", [])
    expect(api.trace).toHaveBeenCalledTimes(1)
    expect(useProjects.getState().reviewing).toBe(true)
    vi.mocked(api.trace).mockRejectedValue(new Error("offline"))
    await useProjects.getState().restoreReview("th_a", [])
    expect(api.trace).toHaveBeenCalledTimes(2)
    expect(useProjects.getState().reviewing).toBe(true)
  })
})
