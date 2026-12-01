import { KINDS, OTHER_KIND } from "../../../lib/graph/kinds"
import "../../../styles/work-graph.css"

const KIND_TOKENS = new Map([
  ["ip", "--easm-root"],
  ["domain", "--easm-domain"],
  ["url", "--easm-org"],
  ["asset", "--easm-cert"],
  ["app", "--easm-icp"],
  ["cert", "--easm-asn"],
  ["company", "--easm-ipc"],
  ["icp", "--easm-fid"],
  ["person", "--easm-icon-hash"],
  ["address", "--easm-mx"],
  ["vuln", "--graph-vuln"],
  ["repo", "--graph-repo"],
  ["fofa_query", "--graph-fofa-query"],
  ["account", "--graph-account"],
  ["table", "--graph-table"],
  ["file", "--graph-file"],
])

export const kindToken = (kind: string) => KIND_TOKENS.get(kind) ?? "--graph-other"
export const slotToken = (slot: number) => kindToken(KINDS[slot]?.id ?? OTHER_KIND)
export const kindCssColor = (kind: string) => `hsl(var(${kindToken(kind)}))`

/** Resolves a token for canvas drawing, which cannot read CSS variables itself. */
export function tokenColor(element: Element, token: string) {
  const value = getComputedStyle(element).getPropertyValue(token).trim()
  return value ? `hsl(${value})` : "gray"
}
