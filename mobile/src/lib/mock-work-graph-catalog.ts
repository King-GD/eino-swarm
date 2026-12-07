import type { GraphLink, GraphSubject, GraphView } from "../../../frontend/src/lib/graph/types"

const updated_at = "2026-01-01T00:00:00Z"

/** The same synthetic, multi-level record for desktop and paired-phone acceptance. */
export function catalogGraph(ownerId: string, revision = 1): GraphView {
  // The smallest id in each connected component receives the scope link.
  const rows: [id: string, kind: string, name: string, status?: GraphSubject["status"]][] = [
    ["a-00-company", "company", "Example Research Cooperative"],
    ["a-ip-primary", "ip", "203.0.113.7"],
    ["a-ip-retired", "ip", "192.0.2.51", "retracted"],
    ["a-domain-primary", "domain", "portal.example.test"],
    ["a-domain-secondary", "domain", "identity.example.test"],
    ["a-url", "url", "https://portal.example.test/workspace/research/catalog"],
    ["a-app", "app", "Research workspace"],
    ["a-table", "table", "workspace_catalog.entries"],
    ["a-file-schema", "file", "/examples/quarterly-research-workspace-catalog-schema.sql"],
    ["a-cert", "cert", "Example Research TLS certificate"],
    ["a-asset", "asset", "Archive service"],
    ["a-vuln", "vuln", "Example archive configuration finding", "lead"],
    ["a-icp", "icp", "Example filing 100042"],
    ["a-person", "person", "Alex Example"],
    ["a-account", "account", "archive-editor@example.test"],
    ["a-address", "address", "12 Example Square"],
    ["a-file-report", "file", "/examples/asset-inventory-summary.md"],
    ["a-account-secondary", "account", "catalog-review@example.test", "lead"],
    ["b-00-repo", "repo", "https://code.example.test/example/catalog"],
    ["b-file", "file", "/examples/catalog-documentation.md"],
    ["b-other", "other", "CatalogCoverage"],
    ["b-query", "fofa_query", "domain=\"example.test\""],
    ["b-table", "table", "catalog_snapshot.assets"],
    ["b-app", "app", "Catalog documentation viewer"],
  ]
  const subjects: GraphSubject[] = rows.map(([id, kind, name, status = "confirmed"]) =>
    ({ id, kind, name, status, attrs: {}, updated_at, version: 1 }))
  const relations: [from: string, to: string, rel: string, evidence?: Pick<GraphLink, "unverified_legacy_replay">][] = [
    ["a-00-company", "a-ip-primary", "operates"],
    ["a-00-company", "a-ip-retired", "formerly_operated"],
    ["a-ip-primary", "a-domain-primary", "serves"],
    ["a-ip-primary", "a-domain-primary", "hosts"],
    ["a-ip-primary", "a-domain-secondary", "serves"],
    ["a-domain-primary", "a-url", "contains"],
    ["a-url", "a-app", "serves"],
    ["a-app", "a-table", "reads"],
    ["a-table", "a-file-schema", "defined_in"],
    ["a-domain-secondary", "a-cert", "uses"],
    ["a-ip-primary", "a-asset", "hosts"],
    ["a-asset", "a-vuln", "has_finding"],
    ["a-vuln", "a-cert", "references"],
    ["a-00-company", "a-icp", "holds"],
    ["a-00-company", "a-person", "has_member"],
    ["a-person", "a-account", "uses"],
    ["a-person", "a-account-secondary", "uses"],
    ["a-00-company", "a-address", "located_at"],
    ["a-00-company", "a-file-report", "publishes"],
    ["b-00-repo", "b-file", "contains"],
    ["b-file", "b-other", "documents"],
    ["b-other", "b-query", "records"],
    ["b-00-repo", "b-app", "builds"],
    ["b-app", "b-table", "displays"],
    ["a-00-company", "b-file", "mentions", { unverified_legacy_replay: true }],
  ]
  const links = relations.map(([from, to, rel, evidence], index) =>
    ({ id: `catalog-link-${index + 1}`, from, to, rel, ...evidence }))
  return {
    owner_id: ownerId, revision, total: subjects.length, more: false, subjects, links,
    todos: [
      { id: "t-portal", title: "Review the portal domain", about: "a-domain-primary", status: "done", position: 1, version: 1 },
      { id: "t-catalog", title: "Check the catalog schema", about: "b-table", status: "open", position: 2, version: 1 },
      { id: "t-archive", title: "Verify the archive finding", about: "a-vuln", status: "failed", position: 3, version: 1, result: "Evidence unavailable" },
    ],
  }
}
