import type { ModelChoice, RemoteResponse } from "./rpc"

export function mockCatalogRows(scenario: string | null, refreshed: boolean): ModelChoice[] {
  if (refreshed && scenario === "empty") return []
  const scopedLevels = scenario === "reasoning" ? refreshed ? ["low"] : ["none", "low"] : undefined
  return [{
    provider_id: "walkthrough",
    provider_label: "Walkthrough",
    model: refreshed && !scopedLevels ? "scripted-next" : "scripted",
    default: true,
    label: refreshed && scenario === "named-default" ? "New PC default" : undefined,
    reasoning_efforts: scopedLevels,
  }]
}

export function initialCatalog(): Partial<RemoteResponse> {
  return {
    model_policy: { mode: "local", configurable: true, ready: true, scope: "local" },
    memory_available: true,
    composer_predictions: new URLSearchParams(location.search).get("prediction") !== "off",
    web_execution_supported: true,
    web_execution_status: { preference: "auto", execution: "local", cloud_account: "sign_in_required" },
    models: mockCatalogRows(new URLSearchParams(location.search).get("catalog"), false),
    reasoning_levels: ["none", "low", "medium", "high"],
  }
}
