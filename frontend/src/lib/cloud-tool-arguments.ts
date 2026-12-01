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
