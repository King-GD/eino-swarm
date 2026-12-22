/** Blank means the whole menu. Matching ignores case and surrounding space. */
export function toolMenuQuery(value: string): string {
  return value.trim().toLowerCase()
}

export function toolMenuMatches(query: string, fields: string[]): boolean {
  const needle = toolMenuQuery(query)
  if (needle === "") return true
  return fields.some((field) => field.toLowerCase().includes(needle))
}

/** A connection match keeps that connection's tools. Otherwise only names that contain the query stay. */
export function filterRemoteTools<T extends { name: string }>(
  tools: readonly T[],
  query: string,
  connection: string,
  connectionID: string,
): { shown: boolean; tools: T[] } {
  if (toolMenuQuery(query) === "") return { shown: true, tools: [...tools] }
  if (toolMenuMatches(query, [connection, connectionID])) return { shown: true, tools: [...tools] }
  const matched = tools.filter((tool) => tool.name.toLowerCase().includes(toolMenuQuery(query)))
  return { shown: matched.length > 0, tools: matched }
}

/** The extra line stays off the row. Hover shows the name and, when it adds anything, the summary. */
export function toolHoverText(name: string, summary: string): string {
  const detail = summary.trim()
  if (!detail || detail === name) return name
  return `${name}\n${detail}`
}

/** Position the tool panel in viewport coordinates using the collision-clamped root. */
export function composerToolPlacement(
  root: Pick<DOMRect, "left" | "right">,
  toolsRow: Pick<DOMRect, "top" | "bottom">,
  toolbar: Pick<DOMRect, "top" | "bottom">,
  viewportWidth: number,
  viewportHeight: number,
  canHover: boolean,
  controls: readonly Pick<DOMRect, "left" | "right" | "top" | "bottom">[] = [],
) {
  const inset = 12
  const gap = 6
  const width = Math.max(0, Math.min(248, viewportWidth - inset * 2))
  const maxHeight = Math.max(0, Math.min(viewportHeight <= 560 ? 280 : 340, viewportHeight - inset * 2))
  const right = root.right + gap
  const aboveEnd = Math.min(toolbar.top - gap, viewportHeight - inset)
  if (canHover && right + width <= viewportWidth - inset) {
    const coversControl = (top: number) => controls.some((control) =>
      right < control.right && right + width > control.left &&
      top < control.bottom && top + maxHeight > control.top)
    const anchorTop = Math.max(inset, Math.min(toolsRow.top - 10, viewportHeight - maxHeight - inset))
    const top = coversControl(anchorTop) ? aboveEnd - maxHeight : anchorTop
    // Keep a horizontal pointer path from the center of the tool row.
    const rowCenter = (toolsRow.top + toolsRow.bottom) / 2
    if (top >= inset && top < rowCenter && rowCenter < top + maxHeight && !coversControl(top)) {
      return { drillIn: false, width, height: maxHeight, left: right, top }
    }
  }
  const belowStart = Math.max(inset, toolbar.bottom + gap)
  const above = Math.max(0, aboveEnd - inset)
  const below = Math.max(0, viewportHeight - inset - belowStart)
  // Keep enough room for the header, a tool row and the settings action when
  // the toolbar sits near the top of the viewport.
  const useBelow = above < Math.min(150, maxHeight) && below > above
  const height = Math.min(maxHeight, useBelow ? below : above)
  return {
    drillIn: true, width, height,
    left: Math.max(inset, Math.min(root.left, viewportWidth - width - inset)),
    top: useBelow ? belowStart : Math.max(inset, aboveEnd - height),
  }
}
