import { explanationName } from "./names"
import type { GraphView } from "./types"

/** Older local replay used this durable relation for shared task membership. */
export const GRAPH_SCOPE_RELATION = "recorded_with"

export function graphPicture(view: Pick<GraphView, "subjects" | "links">) {
  const usedIDs = new Set<string>()
  const subjects = view.subjects.filter(({ id, kind, name }) => {
    // The preview appends temporary refs after the committed subjects.
    if (usedIDs.has(id)) return false
    usedIDs.add(id)
    return kind !== "other" || !explanationName(name)
  })
  const visibleIDs = new Set(subjects.map(({ id }) => id))
  const links = view.links.filter(({ from, to, status }) =>
    status !== "superseded" && from !== to && visibleIDs.has(from) && visibleIDs.has(to))
  return { subjects, links }
}
