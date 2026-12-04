import { parseCloudTool } from "./cloud-tool"
import type { FofaToolDisplay } from "./fofa-tool-display-config"
import type { Locale } from "./i18n"

function scalarText(value: unknown): string | undefined {
  if (typeof value === "string" && value.trim()) return value
  if (typeof value === "boolean" || (typeof value === "number" && Number.isSafeInteger(value))) return String(value)
}

export function gatewayToolQuery(raw: string, display: FofaToolDisplay, locale: Locale): string | undefined {
  const parameter = display.parameter
  if (!parameter) return
  const args = parseCloudTool(raw)
  const value = args[parameter]
  const values = (Array.isArray(value) ? value : [value]).map(scalarText)
  if (!values.length || values.some((item) => item === undefined)) return
  const input = values.join(", ")
  return display.detail?.[locale]?.replaceAll(`{${parameter}}`, () => input) || input
}

export function gatewayToolPublicInput(raw: string): { inline?: string; expanded?: string } {
  const entries = Object.entries(parseCloudTool(raw))
  if (entries.length === 0) return {}
  if (entries.length === 1) {
    const [key, value] = entries[0]!
    const text = scalarText(value)
    const inline = text === undefined ? "" : `${key}: ${text}`
    if (inline && inline.length <= 96 && !inline.includes("\n")) return { inline }
  }
  // Keep the original JSON so large public identifiers keep their exact digits.
  return { expanded: raw }
}
