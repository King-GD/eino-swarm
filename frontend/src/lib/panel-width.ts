import { WIDE_WORKSPACE_MIN, WIDE_WORKSPACE_QUERY } from "@/lib/breakpoints"
import type { FileLocation } from "@/lib/types"

/** Right-panel width persistence, dynamic viewport limits, and workbench
 *  responsive helpers. Mirrors the lightweight storage model of sidebar-width.ts. */

export const PANEL_WIDTH_DEFAULT = 352
export const PANEL_WIDTH_MIN = 280
export const PANEL_WIDTH_MAX_CAP = 960
export const PANEL_WIDTH_MAX_RATIO = 0.65
export const PANEL_PREVIEW_AUTO_MIN = 540
export const PANEL_PREVIEW_AUTO_TARGET = 620
const DOCKED_CONVERSATION_MIN_WIDTH = 360

/** Align the inline right-panel file workbench with the shell's docked
 *  side-panel breakpoint (1120px). Below this width the side panel overlays the
 *  transcript, so file previews use the full-screen dialog fallback instead. */
export const WORKBENCH_VIEWPORT_MIN = WIDE_WORKSPACE_MIN
export const WORKBENCH_VIEWPORT_QUERY = WIDE_WORKSPACE_QUERY

/** Minimum panel width required to show the 196px split file tree beside a
 *  readable preview pane. Below this width the split tree stays hidden as a
 *  pure layout derivation rather than mutating stored user preference. */
export const SPLIT_TREE_MIN_WIDTH = 520

const PANEL_WIDTH_KEY = "zwai.panel.width"
const PANEL_WORKBENCH_WIDTH_KEY = "zwai.panel.workbenchWidth"

export function isWorkbenchViewport(viewportWidth: number): boolean {
  return Number.isFinite(viewportWidth) && viewportWidth >= WORKBENCH_VIEWPORT_MIN
}

export function canFitSplitTree(panelWidth: number): boolean {
  return Number.isFinite(panelWidth) && panelWidth >= SPLIT_TREE_MIN_WIDTH
}

export function resolveSplitTreeVisible(panelWidth: number, treeOpen: boolean): boolean {
  return canFitSplitTree(panelWidth) && treeOpen
}

export function panelMaxWidth(viewportWidth: number, sidebarWidth = 0): number {
  if (!Number.isFinite(viewportWidth) || viewportWidth <= 0) return PANEL_WIDTH_MAX_CAP
  const scaled = Math.floor(viewportWidth * PANEL_WIDTH_MAX_RATIO)
  const available = viewportWidth >= WIDE_WORKSPACE_MIN
    ? Math.floor(viewportWidth - sidebarWidth - DOCKED_CONVERSATION_MIN_WIDTH)
    : scaled
  return Math.max(PANEL_WIDTH_MIN, Math.min(PANEL_WIDTH_MAX_CAP, scaled, available))
}

export function clampPanelWidth(px: number, viewportWidth?: number, sidebarWidth?: number): number {
  const max = viewportWidth == null ? PANEL_WIDTH_MAX_CAP : panelMaxWidth(viewportWidth, sidebarWidth)
  return Math.min(max, Math.max(PANEL_WIDTH_MIN, Math.round(px)))
}

export function readPanelWidth(viewportWidth?: number): number {
  try {
    const raw = localStorage.getItem(PANEL_WIDTH_KEY)
    if (raw == null) return clampPanelWidth(PANEL_WIDTH_DEFAULT, viewportWidth)
    const n = Number(raw)
    if (!Number.isFinite(n) || n <= 0) return clampPanelWidth(PANEL_WIDTH_DEFAULT, viewportWidth)
    return clampPanelWidth(n, viewportWidth)
  } catch {
    return clampPanelWidth(PANEL_WIDTH_DEFAULT, viewportWidth)
  }
}

export function writePanelWidth(px: number, viewportWidth?: number): number {
  const width = clampPanelWidth(px, viewportWidth)
  try {
    localStorage.setItem(PANEL_WIDTH_KEY, String(width))
  } catch {
    // Storage failures must not block panel interaction.
  }
  return width
}

export function readWorkbenchPanelWidth(viewportWidth?: number): number | undefined {
  try {
    const raw = localStorage.getItem(PANEL_WORKBENCH_WIDTH_KEY)
    if (raw == null) return undefined
    const n = Number(raw)
    if (!Number.isFinite(n) || n <= 0) return undefined
    return clampPanelWidth(n, viewportWidth)
  } catch {
    return undefined
  }
}

export function writeWorkbenchPanelWidth(px: number, viewportWidth?: number): number {
  const width = clampPanelWidth(px, viewportWidth)
  try {
    localStorage.setItem(PANEL_WORKBENCH_WIDTH_KEY, String(width))
  } catch {
    // Storage failures must not block panel interaction.
  }
  return width
}

/** Resolve the effective panel width for compact vs file-workbench state. */
export function resolvePanelWidth(options: {
  inFileWorkbench: boolean
  compactWidth: number
  workbenchWidth?: number
  viewportWidth: number
  sidebarWidth?: number
}): number {
  const { inFileWorkbench, compactWidth, workbenchWidth, viewportWidth, sidebarWidth } = options
  if (!inFileWorkbench) return clampPanelWidth(compactWidth, viewportWidth, sidebarWidth)
  const target = compactWidth < PANEL_PREVIEW_AUTO_MIN
    ? PANEL_PREVIEW_AUTO_TARGET
    : compactWidth
  return clampPanelWidth(workbenchWidth ?? target, viewportWidth, sidebarWidth)
}

function joinRootPath(root: string, relPath: string): string {
  const sep = root.includes("\\") && !root.includes("/") ? "\\" : "/"
  return `${root}${root.endsWith(sep) ? "" : sep}${relPath}`
}

/** Format a workspace path for insertion into the main composer without
 *  stripping significant leading or trailing filename whitespace. */
export function formatFileReference(
  path: string,
  location?: FileLocation,
  citeRoot?: string,
): string {
  if (path.length === 0) return ""
  let qualified = path
  if (location?.scope === "project") {
    if (!citeRoot) return ""
    qualified = joinRootPath(citeRoot, path)
  }
  const needsQuote = /\s|"/.test(qualified)
  return needsQuote
    ? `@"${qualified.replaceAll("\\", "\\\\").replaceAll('"', '\\"')}"`
    : `@${qualified}`
}

/** Append an @path reference to existing draft text with clean spacing. */
export function appendFileReference(
  draftText: string,
  path: string,
  location?: FileLocation,
  citeRoot?: string,
): string {
  const ref = formatFileReference(path, location, citeRoot)
  if (!ref) return draftText
  if (!draftText) return `${ref} `
  const separator = /\s$/.test(draftText) ? "" : " "
  return `${draftText}${separator}${ref} `
}
