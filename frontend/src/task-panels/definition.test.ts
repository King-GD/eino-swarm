import { expect, it } from "vitest"
import catalog from "./catalog.json"
import easmV1 from "./easm-v1.json"
import easmV2 from "./easm-v2.json"
import easmV3 from "./easm-v3.json"
import { panelDefinitionCompatible } from "./definition"
import type { TaskPanel } from "./types"

it("requires the pinned plugin identity and schema without depending on object key order", () => {
  const definition = catalog[0], panel: TaskPanel = { id: "p", thread_id: "t", plugin_id: definition.id, plugin_version: definition.version, revision: 1, state: definition.initial_state, definition }
  expect(panelDefinitionCompatible(panel)).toBe(true)
  expect(panelDefinitionCompatible({ ...panel, plugin_id: "unregistered" })).toBe(false)
  expect(panelDefinitionCompatible({ ...panel, plugin_version: "old" })).toBe(false)
  expect(panelDefinitionCompatible({ ...panel, definition: { ...definition, schema: {} } })).toBe(false)
  expect(panelDefinitionCompatible({ ...panel, definition: { ...definition, entry: "task-panels/wrong.html" } })).toBe(false)
  const schema = Object.fromEntries(Object.entries(definition.schema).reverse())
  expect(panelDefinitionCompatible({ ...panel, definition: { ...definition, schema } })).toBe(true)
})

it("opens each published EASM schema and distinguishes it from the current wire version", () => {
  const current = catalog.find((definition) => definition.id === easmV1.id)!
  const panel: TaskPanel = { id: "p", thread_id: "t", plugin_id: easmV1.id, plugin_version: "1", revision: 1, state: easmV1.initial_state, definition: easmV1 }
  expect(current.version).toBe("4")
  expect(panelDefinitionCompatible(panel)).toBe(true)
  expect(panelDefinitionCompatible({ ...panel, plugin_version: "2", definition: easmV2 })).toBe(true)
  expect(panelDefinitionCompatible({ ...panel, plugin_version: "3", definition: easmV3 })).toBe(true)
  expect(panelDefinitionCompatible({ ...panel, plugin_version: "4", definition: current })).toBe(true)
  expect(panelDefinitionCompatible({ ...panel, plugin_version: "4", definition: easmV3 })).toBe(false)
  expect(panelDefinitionCompatible({ ...panel, definition: { ...easmV1, schema: current.schema } })).toBe(false)
  expect(panelDefinitionCompatible({ ...panel, plugin_version: "3", definition: easmV2 })).toBe(false)
  expect(panelDefinitionCompatible({ ...panel, plugin_version: "2" })).toBe(false)
})
