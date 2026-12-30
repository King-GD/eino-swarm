import { fake } from "./app-test-fixture"
import { beforeEach, describe, expect, it, vi } from "vitest"

import { api } from "@/lib/api"
import { useApp } from "./app"
import { invalidateSignedOutCatalog, refreshMetaAndModels } from "./app-models"

beforeEach(() => {
  fake.metaBody = undefined
  fake.listedModels = []
  useApp.setState(useApp.getInitialState())
})

describe("account catalog publication", () => {
  const listed = (id: string, running = false, project_id = "pj_busy") => ({
    id,
    title: id,
    title_auto: true,
    project_id,
    provider_id: "default",
    reasoning_effort: "",
    archived: false,
    created_at: new Date().toISOString(),
    last_active_at: new Date().toISOString(),
    running,
  })

  it.each(["logout", "relogin", "failed refresh"])("finishes a delayed boot across %s", async (event) => {
    const ready = { product_mode: "fofa", models_revision: 12, account_models: { state: "ready", models: 1 } }
    fake.metaBody = ready
    useApp.setState({ meta: undefined, models: [] })
    let release!: (rows: Awaited<ReturnType<typeof api.threads>>) => void
    const threads = vi.spyOn(api, "threads").mockReturnValueOnce(new Promise((resolve) => { release = resolve }))
    const models = vi.spyOn(api, "models").mockResolvedValueOnce({ models: [], models_revision: 12, default: "", mock: false })
    try {
      const boot = useApp.getState().boot()
      if (event === "failed refresh") {
        models.mockRejectedValueOnce(new Error("offline"))
        await expect(refreshMetaAndModels()).rejects.toThrow("offline")
      } else {
        await refreshMetaAndModels()
        invalidateSignedOutCatalog()
        if (event === "relogin") {
          fake.metaBody = { ...ready, models_revision: 14 }
          models.mockResolvedValueOnce({ models: [], models_revision: 14, default: "", mock: false })
          await refreshMetaAndModels()
        }
      }
      release([listed("th_delayed")])
      await boot
      const state = useApp.getState()
      expect(state.threads.map((row) => row.id)).toEqual(["th_delayed"])
      expect(state.meta?.product_mode).toBe("fofa")
      const revision = event === "failed refresh" ? 12 : event === "relogin" ? 14 : undefined
      expect(state.meta?.models_revision).toBe(revision)
      expect(state.modelsRevision).toBe(revision)
      expect(state.meta?.account_models?.state).toBe(event === "logout" ? undefined : "ready")
    } finally {
      threads.mockRestore()
      models.mockRestore()
    }
  })

  it.each([12, undefined])("keeps sidebar updates across sign-out at revision %s", async (revision) => {
    const signedOut = { state: "signed_out", models: 0 }
    fake.metaBody = { product_mode: "fofa", models_revision: revision, account_models: { state: "ready", models: 1 } }
    await useApp.getState().boot()
    let finish!: (rows: Awaited<ReturnType<typeof api.threads>>) => void
    const listing = vi.spyOn(api, "threads").mockReturnValueOnce(new Promise((resolve) => { finish = resolve }))
    try {
      const polling = useApp.getState().syncThreads()
      invalidateSignedOutCatalog()
      finish([listed("th_during_logout")])
      await polling
      expect(useApp.getState().threads.map((row) => row.id)).toEqual(["th_during_logout"])
      expect(useApp.getState().meta?.account_models).toBeUndefined()
      expect(useApp.getState().meta?.models_revision).toBeUndefined()
      fake.metaBody = { product_mode: "fofa", models_revision: revision && 13, account_models: signedOut }
      await useApp.getState().syncThreads()
      expect(useApp.getState().meta?.account_models).toEqual(signedOut)
      expect(useApp.getState().meta?.models_revision).toBe(revision && 13)
    } finally {
      listing.mockRestore()
    }
  })

  it("rejects a manual model listing when newer metadata arrived without a list", async () => {
    fake.metaBody = { product_mode: "fofa", models_revision: 13, account_models: { state: "signed_out" } }
    await useApp.getState().boot()
    let release!: (catalog: Awaited<ReturnType<typeof api.models>>) => void
    const models = vi.spyOn(api, "models")
      .mockReturnValueOnce(new Promise((resolve) => { release = resolve }))
      .mockRejectedValueOnce(new Error("offline"))
    try {
      const listing = useApp.getState().refreshCatalogs()
      await vi.waitFor(() => expect(models).toHaveBeenCalledOnce())
      fake.metaBody = { product_mode: "fofa", models_revision: 14, account_models: { state: "ready" } }
      await useApp.getState().syncThreads()
      release({ models: [], models_revision: 13, default: "", mock: false })
      await listing
      expect(useApp.getState().meta?.models_revision).toBe(14)
      expect(useApp.getState().modelsRevision).not.toBe(13)
    } finally {
      models.mockRestore()
    }
  })

  it("clears a stale rejection on accepted logout without inventing a revision", async () => {
    fake.metaBody = { product_mode: "fofa", models_revision: 13, account_models: { state: "signed_out", reason: "rejected" } }
    await useApp.getState().boot()
    invalidateSignedOutCatalog()
    expect(useApp.getState().meta?.account_models?.reason).toBeUndefined()
    expect(useApp.getState().meta?.models_revision).toBe(13)
  })

  it("drops stale account rows even when signed-out metadata arrives first", async () => {
    fake.metaBody = { product_mode: "fofa", account_models: { state: "ready" } }
    fake.listedModels = [{ source: "account" }, { source: "provider" }]
    await useApp.getState().boot()
    useApp.setState({ modelsRevision: 12 })
    const models = vi.spyOn(api, "models")
    try {
      fake.metaBody = { product_mode: "fofa", models_revision: 13, account_models: { state: "signed_out" } }
      models.mockRejectedValueOnce(new Error("offline"))
      await useApp.getState().syncThreads()
      expect(useApp.getState().modelsRevision).toBe(12)
      invalidateSignedOutCatalog()
      expect(useApp.getState().meta?.models_revision).toBe(13)
      expect(useApp.getState().models).toEqual([{ source: "provider" }])
      expect(useApp.getState().modelsRevision).toBeUndefined()
    } finally {
      models.mockRestore()
    }
  })

  it("discards a model list from before the signed-out snapshot", async () => {
    fake.metaBody = { product_mode: "fofa", models_revision: 13, account_models: { state: "signed_out" } }
    const models = vi.spyOn(api, "models").mockResolvedValueOnce({ models: [], models_revision: 12, default: "", mock: false })
    try {
      await refreshMetaAndModels()
      expect(useApp.getState().modelsRevision).not.toBe(12)
    } finally {
      models.mockRestore()
    }
  })

  it("keeps a new account when a late sign-out refresh outlives the model list read", async () => {
    fake.metaBody = { product_mode: "fofa", account_models: { state: "signed_out" }, models_revision: 13 }
    await useApp.getState().boot()
    let finish!: (value: Awaited<ReturnType<typeof api.models>>) => void
    const models = vi.spyOn(api, "models")
      .mockImplementationOnce(() => new Promise((resolve) => { finish = resolve }))
      .mockRejectedValueOnce(new Error("offline"))
    try {
      const signingOut = refreshMetaAndModels()
      fake.metaBody = { product_mode: "fofa", account_models: { state: "ready" }, models_revision: 14 }
      await useApp.getState().syncThreads()
      expect(useApp.getState().meta).toMatchObject(fake.metaBody)
      finish({ models: [], default: "", mock: false, models_revision: 13 })
      expect(await signingOut).toBeUndefined()
      expect(useApp.getState().meta).toMatchObject(fake.metaBody)
    } finally {
      models.mockRestore()
    }
  })
})
