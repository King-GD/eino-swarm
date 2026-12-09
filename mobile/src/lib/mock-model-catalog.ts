import type { ModelChoice } from "./rpc"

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
