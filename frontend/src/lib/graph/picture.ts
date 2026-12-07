import { explanationName } from "./names"
import type { GraphView } from "./types"

/** Older local replay used this durable relation for shared task membership. */
export const GRAPH_SCOPE_RELATION = "recorded_with"

/** Measure weak connectivity on the displayed page. Unverified replay links
 *  are visible but do not connect components for scope membership. */
export function graphPicture(view: Pick<GraphView, "subjects" | "links">) {
  const usedIDs = new Set<string>()
  const subjects = view.subjects.filter(({ id, kind, name }) => {
    // The preview appends temporary refs after the committed subjects.
    if (usedIDs.has(id)) return false
    usedIDs.add(id)
    return kind !== "other" || !explanationName(name)
  })
  const neighbors = new Map(subjects.map(({ id }) => [id, [] as string[]]))
  const links = view.links.filter(({ from, to, status, unverified_legacy_replay }) => {
    if (status === "superseded") return false
    const a = neighbors.get(from)
    const b = neighbors.get(to)
    if (!a || !b || from === to) return false
    if (!unverified_legacy_replay) {
      a.push(to)
      b.push(from)
    }
    return true
  })

  const seen = new Set<string>()
  const components: string[] = []
  for (const id of neighbors.keys()) {
    if (seen.has(id)) continue
    const pending = [id]
    seen.add(id)
    let representative = id
    for (const current of pending) {
      if (current < representative) representative = current
      for (const next of neighbors.get(current)!) {
        if (seen.has(next)) continue
        seen.add(next)
        pending.push(next)
      }
    }
    components.push(representative)
  }
  if (components.length <= 1) return { subjects, links }

  // Keep the canvas id stable across ordinary revisions and out of the set
  // of arbitrary temporary subject refs returned by a preview.
  let scopeID = "work-graph-scope"
  while (usedIDs.has(scopeID)) scopeID += "-"
  return { subjects, links, scope: { id: scopeID, representatives: components.sort() } }
}
