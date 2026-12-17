import { parseCloudTool } from "./cloud-tool"
import type { FofaToolDisplay } from "./fofa-tool-display-config"
import type { Locale } from "./i18n"

function scalarText(value: unknown): string | undefined {
  if (typeof value === "string" && value.trim()) return value
  if (typeof value === "boolean") return String(value)
  if (typeof value === "number" && Number.isFinite(value) && Math.abs(value) <= Number.MAX_SAFE_INTEGER) {
    return String(value)
  }
}

export function gatewayToolQuery(raw: string, display: FofaToolDisplay, locale: Locale): string | undefined {
  const parameter = display.parameter
  if (!parameter) return
  const args = parseCloudTool(raw)
  const value = args[parameter]
  const values = (Array.isArray(value) ? value : [value]).map(scalarText)
  if (!values.length || values.some((item) => item === undefined)) return
  const input = values.map((item) => item!.trim().replace(/\s+/gu, " ")).join(", ")
  return display.detail?.[locale]?.replaceAll(`{${parameter}}`, () => input) || input
}

export function gatewayToolPublicInput(raw: string): { inline?: string; expanded?: string } {
  const entries = Object.entries(parseCloudTool(raw))
  if (entries.length === 0) return {}
  if (entries.length === 1) {
    const [key, value] = entries[0]!
    const text = scalarText(value)
    if (text !== undefined) {
      const inline = key === "progress_message" ? text : `${key}: ${text}`
      if (inline.length <= 120 && !inline.includes("\n")) return { inline }
    }
  }
  // Keep the original JSON so large public identifiers keep their exact digits.
  return { expanded: raw }
}

// The Gateway has already filtered the public parameters. Keep the transcript
// compact by preferring text (usually the search target) over numeric options.
export function cloudToolArguments(raw: unknown): string {
  if (typeof raw !== "string") return ""
  let data: unknown
  try {
    data = JSON.parse(raw)
  } catch {
    return ""
  }
  if (!data || typeof data !== "object" || Array.isArray(data)) return ""

  const text: string[] = []
  const other: string[] = []
  for (const [key, value] of Object.entries(data)) {
    const label = compactText(key, 40)
    if (!label) continue
    if (typeof value === "string") {
      const detail = compactText(value, 96)
      if (detail) text.push(`${label}: ${detail}`)
    } else if (typeof value === "boolean" || (
      typeof value === "number" && Number.isFinite(value) && Math.abs(value) <= Number.MAX_SAFE_INTEGER
    )) {
      other.push(`${label}: ${value}`)
    }
  }
  return [...text, ...other].slice(0, 2).join(" · ")
}

function compactText(value: string, limit: number): string {
  const normalized = value.trim().replace(/\s+/gu, " ")
  const characters = Array.from(normalized)
  return characters.length > limit ? characters.slice(0, limit).join("") + "…" : normalized
}
