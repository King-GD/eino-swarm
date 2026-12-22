export interface OverflowTabsOptions {
  gap?: number
  moreWidth?: number
}

export function overflowTabs(
  tabs: readonly { id: string }[],
  widths: readonly number[],
  availableWidth: number,
  selectedId: string,
  options: OverflowTabsOptions = {},
): string[] {
  if (tabs.length <= 1) return []
  const gap = Math.max(0, options.gap ?? 4)
  const moreWidth = Math.max(0, options.moreWidth ?? 32)
  const hidden = new Set<string>()
  let total = widths.reduce((sum, width) => sum + width, 0) + Math.max(tabs.length - 1, 0) * gap
  if (total <= availableWidth) return []

  const budget = Math.max(0, availableWidth - moreWidth - gap)
  while (total > budget && hidden.size < tabs.length - 1) {
    let index = tabs.length - 1
    while (index >= 0 && (tabs[index].id === selectedId || hidden.has(tabs[index].id))) index -= 1
    if (index < 0) break
    hidden.add(tabs[index].id)
    total -= widths[index] + gap
  }
  return tabs.filter(({ id }) => hidden.has(id)).map(({ id }) => id)
}
