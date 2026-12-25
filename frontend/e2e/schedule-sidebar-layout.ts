import type { Locator } from "@playwright/test"

export function scheduleSidebarLayout(section: Locator, threadIds: string[]) {
  return section.evaluate((node, fixtureIds) => {
    const scroll = node.parentElement!
    const box = (element: Element) => {
      const { x, y, width, height } = element.getBoundingClientRect()
      return { x, y, width, height }
    }
    const rows = Array.from(node.querySelectorAll<HTMLElement>('[data-testid="thread-row"]'))
    return {
      xOverflow: scroll.scrollWidth - scroll.clientWidth,
      yOverflow: scroll.scrollHeight - scroll.clientHeight,
      scrollTop: scroll.scrollTop,
      header: box(node.firstElementChild!),
      add: box(node.querySelector('[data-testid="recents-new"]')!),
      rows: rows.filter((item) => fixtureIds.includes(item.dataset.id!)).map((item) => {
        const label = item.querySelector<HTMLElement>('[data-testid="row-label"]')!
        const action = item.querySelector('button[data-no-drag]')!
        return {
          id: item.dataset.id,
          bounds: box(item),
          label: box(label),
          action: box(action),
          truncated: label.scrollWidth > label.clientWidth && getComputedStyle(label).textOverflow === "ellipsis",
        }
      }),
    }
  }, threadIds)
}
