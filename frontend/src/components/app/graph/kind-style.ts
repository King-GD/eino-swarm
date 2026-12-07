import { KINDS, OTHER_KIND } from "../../../lib/graph/kinds"
import account from "../../../assets/easm/account.svg"
import address from "../../../assets/easm/address.svg"
import app from "../../../assets/easm/app.svg"
import asset from "../../../assets/easm/asset.svg"
import cert from "../../../assets/easm/cert.svg"
import company from "../../../assets/easm/company.svg"
import domain from "../../../assets/easm/domain.svg"
import file from "../../../assets/easm/file.svg"
import fofaQuery from "../../../assets/easm/fofa_query.svg"
import icp from "../../../assets/easm/icp.svg"
import ip from "../../../assets/easm/ip.svg"
import other from "../../../assets/easm/other.svg"
import person from "../../../assets/easm/person.svg"
import repo from "../../../assets/easm/repo.svg"
import table from "../../../assets/easm/table.svg"
import url from "../../../assets/easm/url.svg"
import vuln from "../../../assets/easm/vuln.svg"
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

/** White artwork drawn on the kind's colour, so a legend swatch and the subject
 *  on the canvas say the same thing without a second legend row. */
export const KIND_ICONS: Record<string, string> = {
  ip, domain, url, asset, app, cert, company, icp, person, address, vuln, repo,
  fofa_query: fofaQuery, account, table, file, other,
}

export const kindIcon = (kind: string) => KIND_ICONS[kind] ?? other

/** A subject carries its palette slot, not its kind, so the canvas loads icons
 *  by slot. Unknown kinds share the catalog's last slot, which is `other`. */
export const SLOT_ICONS: readonly string[] = KINDS.map((kind) => kindIcon(kind.id))

/** Resolves a token for canvas drawing, which cannot read CSS variables itself. */
export function tokenColor(element: Element, token: string) {
  const value = getComputedStyle(element).getPropertyValue(token).trim()
  return value ? `hsl(${value})` : "gray"
}

export function tokenAlpha(element: Element, token: string, alpha: number) {
  const value = getComputedStyle(element).getPropertyValue(token).trim()
  return value ? `hsl(${value} / ${alpha})` : "gray"
}
