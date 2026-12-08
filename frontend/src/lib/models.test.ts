import { describe, expect, it } from "vitest"

import { groupModels, modelChoiceId, parseModelChoiceId, auxiliaryModelChoices, isTitleModelAuto, titleModelChoiceId, TITLE_MODEL_AUTO, displayedModel, composerRequestModel, rememberedCatalogModel, conversationModelDisplay } from "./models"
import type { ModelInfo } from "./types"

describe("model choice ids", () => {
  it("round-trips a provider and a model name", () => {
    const id = modelChoiceId("default", "alpha")
    expect(parseModelChoiceId(id)).toEqual({ providerId: "default", model: "alpha" })
  })

  it("does not split on a slash inside the model name", () => {
    const id = modelChoiceId("p", "org/name")
    expect(parseModelChoiceId(id)).toEqual({ providerId: "p", model: "org/name" })
  })
})

function row(model: string, patch: Partial<ModelInfo> = {}): ModelInfo {
  return {
    id: model, provider_id: "gateway:a", provider_label: "Server", label: model, model, ready: true, ...patch,
  }
}

describe("displayed model", () => {
  it("keeps a missing saved name and a missing settings default on the button", () => {
    const models = [row("first"), row("removed", { ready: false, default: true, default_follows_setting: true })]
    expect(displayedModel(models, "gateway:a", "kept")?.model).toBeUndefined()
    expect(displayedModel(models, "gateway:a", "")?.model).toBe("removed")
    expect(composerRequestModel(models, "gateway:a", "kept")).toBeUndefined()
    expect(composerRequestModel(models, "gateway:a", "")).toBe("removed")
  })

  it("shows the catalog-order default only while the conversation has no name", () => {
    const models = [row("first", { default: true }), row("second")]
    expect(displayedModel(models, "gateway:a", "")?.model).toBe("first")
    expect(displayedModel(models, "gateway:a", "second")?.model).toBe("second")
    expect(composerRequestModel(models, "gateway:a", "")).toBe("first")
    expect(rememberedCatalogModel(displayedModel(models, "gateway:a", ""), "")).toEqual({ providerId: "gateway:a", model: "first" })
    expect(rememberedCatalogModel(displayedModel(models, "gateway:a", "second"), "second")).toBeUndefined()
  })

  it("does not remember a user-configured default", () => {
    const models = [row("saved", { default: true, default_follows_setting: true })]
    expect(rememberedCatalogModel(displayedModel(models, "gateway:a", ""), "")).toBeUndefined()
  })

})

describe("conversation model display", () => {
  // The composer button and Settings must not disagree: both read the same
  // stored name, the same catalog row and the same unavailable rule.
  it("uses the catalog alias for a stored name", () => {
    const models = [row("beta", { label: "Beta alias" }), row("alpha")]
    expect(conversationModelDisplay(models, "gateway:a", "beta", "Fallback")).toEqual({ label: "Beta alias", unavailable: false })
  })

  it("keeps a stored name that left the list instead of replacing it", () => {
    const models = [row("beta")]
    expect(conversationModelDisplay(models, "gateway:a", "retired", "Fallback")).toEqual({ label: "retired", unavailable: true })
  })

  it("marks a listed but disabled row unavailable", () => {
    const models = [row("beta", { ready: false })]
    expect(conversationModelDisplay(models, "gateway:a", "beta", "Fallback")).toEqual({ label: "beta", unavailable: true })
  })

  it("follows the listed default while the conversation stores no name", () => {
    const models = [row("other"), row("beta", { default: true })]
    expect(conversationModelDisplay(models, "gateway:a", "", "Fallback")).toEqual({ label: "beta", unavailable: false })
  })

  it("falls back when the stored provider is not listed at all", () => {
    const models = [row("beta")]
    expect(conversationModelDisplay(models, "gateway:gone", "beta", "Fallback")).toEqual({ label: "beta", unavailable: true })
    expect(conversationModelDisplay([], undefined, "", "Fallback")).toEqual({ label: "Fallback", unavailable: false })
  })
})

describe("groupModels", () => {
  it("keeps server order and groups by provider", () => {
    const groups = groupModels([
      { provider_id: "a", provider_label: "One", model: "x" },
      { provider_id: "b", provider_label: "Two", model: "y" },
      { provider_id: "a", provider_label: "One", model: "z" },
    ])
    expect(groups.map((g) => g.providerId)).toEqual(["a", "b"])
    expect(groups[0].models.map((m) => m.model)).toEqual(["x", "z"])
    expect(groups[1].label).toBe("Two")
  })
})

describe("auxiliary model choices", () => {
  it("skips blank names and de-duplicates catalog plus default", () => {
    const choices = auxiliaryModelChoices([
      { id: "default", label: "Main", model: "alpha", catalog: ["alpha", "beta", ""] },
      { id: "other", label: "", model: "", catalog: ["gamma"] },
    ])
    expect(choices.map((c) => `${c.providerId}:${c.model}`)).toEqual([
      "default:alpha",
      "default:beta",
      "other:gamma",
    ])
    expect(choices[0].providerLabel).toBe("Main")
    expect(choices[2].providerLabel).toBe("other")
  })

  it("treats empty provider and model as automatic", () => {
    expect(isTitleModelAuto("", "")).toBe(true)
    expect(isTitleModelAuto("default", "alpha")).toBe(false)
    expect(titleModelChoiceId("", "", [])).toBe(TITLE_MODEL_AUTO)
    expect(
      titleModelChoiceId("default", "beta", [
        { providerId: "default", model: "beta", label: "beta", providerLabel: "Main" },
      ]),
    ).toBe(modelChoiceId("default", "beta"))
  })
})
