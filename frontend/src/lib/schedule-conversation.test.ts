import { describe, expect, it, vi } from "vitest"

import type { Schedule } from "@/lib/types"
import { resolveScheduleConversation } from "./schedule-conversation"

const fake = vi.hoisted(() => ({
  threads: [] as Array<{ id: string; archived: boolean }>,
  runs: [] as Array<{ id: string; thread_id: string; status: string; unread: boolean }>,
}))

vi.mock("@/lib/api", () => {
  class ApiError extends Error {
    constructor(readonly message: string, readonly status: number) {
      super(message)
    }
  }
  return {
    ApiError,
    api: {
      schedule: async () => ({
        schedule: { ...schedule(), run_count: fake.runs.length },
        runs: fake.runs,
      }),
      threads: async () => fake.threads,
    },
  }
})

function schedule(): Schedule {
  return {
    id: "sch_1",
    kind: "standalone",
    origin_thread_id: "",
    thread_id: "",
    project_id: "",
    provider_id: "",
    model: "",
    title: "Periodic check",
    prompt: "Continue the wait.",
    delay_s: 0,
    every_s: 60,
    cron: "",
    status: "active",
    next_run_at: "2026-09-19T04:00:00.000Z",
    run_count: 0,
    max_runs: 0,
    created_by: "manager",
    created_at: "2026-09-19T00:00:00.000Z",
    updated_at: "2026-09-19T00:00:00.000Z",
  }
}

describe("resolveScheduleConversation", () => {
  it("checks quiet-only history in one batch and preserves a surviving result", async () => {
    fake.threads = [{ id: "thread_999", archived: false }]
    fake.runs = Array.from({ length: 1000 }, (_, index) => ({
      id: `run_${index}`,
      thread_id: `thread_${index}`,
      status: "quiet",
      unread: false,
    }))

    await expect(resolveScheduleConversation(schedule())).resolves.toEqual({
      id: "thread_999",
      unreadRunIds: [],
    })
  })

  it("keeps a historical result after the schedule moves to another project", async () => {
    fake.threads = [{ id: "thread_result", archived: false }]
    fake.runs = [{ id: "run_1", thread_id: "thread_result", status: "findings", unread: true }]

    await expect(resolveScheduleConversation({ ...schedule(), project_id: "current-project" })).resolves.toEqual({
      id: "thread_result",
      unreadRunIds: ["run_1"],
    })
  })
})
