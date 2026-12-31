import { isDatabasePath } from "./documents/kind"
import { previewMedia } from "./audio-preview"

/** A fragment, not a custom protocol: the markdown renderer drops unknown
 * schemes before the link component can see them. */
const FILE_HREF = "#zwai-file:"
// Keep separators, colons and embedded control characters in the candidate.
// Validating fragments separately could link unrelated files in the workspace.
const TOKEN = /[\p{L}\p{N}._+\-~\\/:\x00-\x08\x0b-\x0c\x0e-\x1f\x7f]+/gu
const PREVIEW_NAME = /\.(md|markdown|mdx|txt|log|csv|tsv|json|jsonl|ndjson|ya?ml|toml|ini|conf|cfg|xml|svg|go|mod|sum|py|rb|rs|[ch]|cc|cpp|hpp|java|kt|swift|mm?|sh|bash|zsh|fish|ps1|bat|sql|tsx?|jsx?|css|scss|sass|less|html?|vue|svelte|png|jpe?g|gif|webp|docx|xlsx|pptx|epub)$/i

type MdNode = {
  type: string
  value?: string
  url?: string
  children?: MdNode[]
}

export function workspaceFileHref(path: string): string {
  return FILE_HREF + encodeURIComponent(path)
}

export function workspaceFileFromHref(href: string | null | undefined): string | null {
  if (!href?.startsWith(FILE_HREF)) return null
  try {
    return workspaceFilePath(decodeURIComponent(href.slice(FILE_HREF.length)))
  } catch {
    return null
  }
}

function previewableFileName(name: string): boolean {
  return isDatabasePath(name) || PREVIEW_NAME.test(name) || Boolean(previewMedia(name))
}

/** A single relative workspace file, or null when the text is not one. */
export function workspaceFilePath(raw: string): string | null {
  // Listings and download URLs use slashes even when the agent runs on Windows.
  let token = raw.trim().replaceAll("\\", "/")
  if (!token || token.length > 512 || /[\s:\x00-\x1f\x7f]/.test(token) || token.includes("//")) return null
  while (token.startsWith("./")) token = token.slice(2)
  if (!token || token.startsWith("/") || token.endsWith("/")) return null
  const parts = token.split("/")
  if (parts.length > 32) return null
  for (let i = 0; i < parts.length; i++) {
    const part = parts[i] ?? ""
    if (!part || part === "." || part === ".." || part.length > 255) return null
    if (i < parts.length - 1 && part.includes(".")) return null
  }
  if (!previewableFileName(parts[parts.length - 1] ?? "")) return null
  return token
}

type ListedPath = { path: string; dir?: boolean }

/** One real workspace path, or every path that shares the requested name. */
export type WorkspaceFileMatch =
  | { status: "one"; path: string }
  | { status: "many"; paths: string[] }

/** Prefer the path as written. A tool-relative name is the file under `work/`
 * when that is the only match. Several files with the same name stay a choice,
 * including one under `work/`. */
export function chooseWorkspaceFile(requested: string, hits: readonly ListedPath[]): WorkspaceFileMatch {
  const files = hits.filter((hit) => hit.path && !hit.dir)
  if (files.some((hit) => hit.path === requested)) return { status: "one", path: requested }
  const suffix = `/${requested}`
  const paths = [...new Set(files.filter((hit) => hit.path.endsWith(suffix)).map((hit) => hit.path))]
  paths.sort()
  if (paths.length === 1) return { status: "one", path: paths[0]! }
  if (paths.length > 1) return { status: "many", paths }
  return { status: "one", path: requested }
}

export function splitWorkspaceFileText(value: string): MdNode[] {
  const out: MdNode[] = []
  let last = 0
  for (const match of value.matchAll(TOKEN)) {
    // A sentence can end in a period or introduce details with a colon.
    let end = match[0].length
    while (end && (match[0][end - 1] === "." || match[0][end - 1] === ":")) end--
    const token = match[0].slice(0, end)
    const index = match.index ?? 0
    const path = workspaceFilePath(token)
    if (!path) continue
    if (index > last) out.push({ type: "text", value: value.slice(last, index) })
    out.push({
      type: "link",
      url: workspaceFileHref(path),
      children: [{ type: "text", value: token }],
    })
    last = index + token.length
  }
  if (out.length === 0) return [{ type: "text", value }]
  if (last < value.length) out.push({ type: "text", value: value.slice(last) })
  return out
}

const SKIP = new Set(["link", "linkReference", "definition", "image", "imageReference"])

function rewrite(node: MdNode) {
  const children = node.children
  if (!children || SKIP.has(node.type)) return
  for (let i = 0; i < children.length; i++) {
    const child = children[i]
    if (!child) continue
    if (child.type === "text" && typeof child.value === "string") {
      const next = splitWorkspaceFileText(child.value)
      if (next.length === 1 && next[0]?.type === "text") continue
      children.splice(i, 1, ...next)
      i += next.length - 1
      continue
    }
    if (child.type === "inlineCode" && typeof child.value === "string") {
      const path = workspaceFilePath(child.value)
      if (path) {
        children[i] = { type: "link", url: workspaceFileHref(path), children: [child] }
        continue
      }
    }
    rewrite(child)
  }
}

/** Turn workspace file paths in prose and inline code into preview links.
 * Fenced code and existing links stay as written. */
export function remarkWorkspaceFiles() {
  return (tree: MdNode) => {
    rewrite(tree)
  }
}
