import { capabilityAllows, type SourceCapabilities } from "../../../frontend/src/lib/capabilities"
import type { ModelChoice } from "./rpc"
import { httpBaseURL, normalizeApiStyle, type ApiStyle } from "./openai-wire"

const KEY = "zwai.phone.providers"

/** Idle silence, matching the desktop provider default of five minutes.
 *  Zero in a saved row is this, not "wait forever". */
export const defaultTimeoutSeconds = 300

export type DirectProvider = {
  id: string
  /** Gateway sources are ephemeral and cannot enter personal settings. */
  capabilities?: SourceCapabilities
  sourceKind?: "gateway" | "phone"
  gatewayScope?: "gateway"
  catalogURL?: string
  modelLabels?: Record<string, string>
  modelReasoningEfforts?: ReadonlyMap<string, string[]>
  label: string
  baseURL: string
  apiKey: string
  api: ApiStyle
  model: string
  ocrModel?: string
  catalog: string[]
  timeoutSeconds: number
  /** False hides this endpoint from the composer. Missing on an old row means on. */
  enabled?: boolean
  /** Official profile name. When set, the catalog is not expanded by model id. */
  displayLabel?: string
  /** The composer shows displayLabel and does not open the model menu. */
  locked?: boolean
}

export function mintID(prefix: string): string {
  const bytes = new Uint8Array(8)
  crypto.getRandomValues(bytes)
  const hex = [...bytes].map((b) => b.toString(16).padStart(2, "0")).join("")
  return prefix + "-" + hex
}

export function blankProvider(): DirectProvider {
  return {
    id: mintID("p"),
    label: "",
    baseURL: "",
    apiKey: "",
    api: "chat",
    model: "",
    catalog: [],
    timeoutSeconds: defaultTimeoutSeconds,
    enabled: true,
  }
}

export function loadProviders(): DirectProvider[] {
  const raw = read(KEY)
  if (!raw) return []
  try {
    const parsed: unknown = JSON.parse(raw)
    if (!Array.isArray(parsed)) return []
    return parsed.map(asProvider).filter((row): row is DirectProvider => Boolean(row))
  } catch {
    return []
  }
}

export function saveProviders(rows: DirectProvider[]): DirectProvider[] {
  const clean = rows.filter(isPersonalProvider).map(normalizeProvider).filter((row) => row.baseURL)
  if (clean.length === 0) {
    remove(KEY)
    return []
  }
  write(KEY, JSON.stringify(clean))
  return clean
}

export function providerChoices(rows: DirectProvider[]): ModelChoice[] {
  const out: ModelChoice[] = []
  for (const row of rows) {
    if (row.enabled === false || row.sourceKind === "gateway" && !capabilityAllows(row.capabilities, "conversation")) continue
    const label = row.label.trim() || row.id
    if (row.displayLabel) {
      out.push({
        capabilities: row.capabilities,
        locked: row.locked,
        provider_id: row.id,
        provider_label: label,
        label: row.displayLabel,
        model: row.model.trim(),
        reasoning_efforts: row.modelReasoningEfforts?.get(row.model.trim()),
        default: true,
        default_follows_setting: true,
        ready: true,
      })
      continue
    }
    const names = unique([row.model, ...row.catalog])
    for (const name of names) {
      out.push({
        capabilities: row.capabilities,
        locked: row.locked,
        provider_id: row.id,
        provider_label: label,
        model: name,
        ...(row.modelLabels?.[name] ? { label: row.modelLabels[name] } : {}),
        reasoning_efforts: row.modelReasoningEfforts?.get(name),
        default: name === row.model.trim(),
      })
    }
  }
  return out
}

export function findProvider(rows: DirectProvider[], id: string): DirectProvider | undefined {
  return rows.find((row) => row.id === id)
}

function asProvider(value: unknown): DirectProvider | null {
  if (!value || typeof value !== "object") return null
  const row = value as Partial<DirectProvider>
  if (row.sourceKind === "gateway" || typeof row.id === "string" && row.id.startsWith("gateway:")) return null
  const baseURL = httpBaseURL(typeof row.baseURL === "string" ? row.baseURL : "")
  if (!baseURL || typeof row.id !== "string" || !row.id.trim()) return null
  return normalizeProvider({
    id: row.id.trim(),
    label: typeof row.label === "string" ? row.label : "",
    baseURL,
    apiKey: typeof row.apiKey === "string" ? row.apiKey : "",
    api: normalizeApiStyle(typeof row.api === "string" ? row.api : ""),
    ocrModel: typeof row.ocrModel === "string" ? row.ocrModel.trim() || undefined : undefined,
    model: typeof row.model === "string" ? row.model : "",
    catalog: Array.isArray(row.catalog) ? row.catalog.filter((name) => typeof name === "string") : [],
    timeoutSeconds: typeof row.timeoutSeconds === "number" ? row.timeoutSeconds : defaultTimeoutSeconds,
    enabled: row.enabled !== false,
  })
}

function normalizeProvider(row: DirectProvider): DirectProvider {
  const baseURL = httpBaseURL(row.baseURL) ?? ""
  const timeout = Math.floor(row.timeoutSeconds)
  return {
    ...row,
    id: row.id.trim(),
    label: row.label.trim(),
    baseURL,
    apiKey: row.apiKey,
    api: normalizeApiStyle(row.api),
    model: row.model.trim(),
    ocrModel: row.ocrModel?.trim() || undefined,
    catalog: unique(row.catalog),
    timeoutSeconds: timeout >= 10 ? timeout : defaultTimeoutSeconds,
    enabled: row.enabled !== false,
  }
}

function unique(names: string[]): string[] {
  const out: string[] = []
  const seen = new Set<string>()
  for (const name of names) {
    const trimmed = name.trim()
    if (!trimmed || seen.has(trimmed)) continue
    seen.add(trimmed)
    out.push(trimmed)
  }
  return out
}

function read(key: string): string | null {
  try {
    return localStorage.getItem(key)
  } catch {
    return null
  }
}

function write(key: string, value: string) {
  try {
    localStorage.setItem(key, value)
  } catch {
    // A full store must not crash the sheet. The in-memory row still sends.
  }
}

function remove(key: string) {
  try {
    localStorage.removeItem(key)
  } catch {
    // same as write
  }
}

export function isPersonalProvider(row: DirectProvider): boolean {
  return row.sourceKind !== "gateway" && !row.id.startsWith("gateway:")
}
