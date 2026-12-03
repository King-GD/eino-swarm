export function cloudToolArguments(raw: unknown): string {
  if (typeof raw !== "string") return ""
  let data: unknown
  try {
    data = JSON.parse(raw)
  } catch {
    return ""
  }
  if (!data || typeof data !== "object" || Array.isArray(data)) return ""

  // Hosted tool names can be aliases. Select the subject by its public
  // parameter, independent of the order in which the gateway sent fields.
  const fields = data as Record<string, unknown>
  for (const key of ["query", "target", "ip", "domain", "url", "organization", "company", "org_id", "asset_id", "file_path", "path", "pattern", "keyword", "value", "text"]) {
    const value = fields[key]
    if (typeof value === "string" && value.trim()) return compactText(value, 96)
    if (typeof value === "number" && Number.isSafeInteger(value)) return String(value)
  }
  return ""
}

function compactText(value: string, limit: number): string {
  const normalized = value.trim().replace(/\s+/gu, " ")
  const characters = Array.from(normalized)
  return characters.length > limit ? characters.slice(0, limit).join("") + "…" : normalized
}
