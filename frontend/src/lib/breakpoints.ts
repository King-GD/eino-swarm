/** Workspace widths shared by App.tsx and workbench.css. A media query cannot
 *  read these constants, so breakpoints.test.ts checks the stylesheet. */

/** At this width and wider, the side panel docks beside the transcript. */
export const WIDE_WORKSPACE_MIN = 1120
export const WIDE_WORKSPACE_QUERY = `(min-width: ${WIDE_WORKSPACE_MIN}px)`

/** At this width and narrower, the conversation list overlays the transcript
 *  and starts closed on first launch. */
export const NARROW_SIDEBAR_MAX = 660

/** Below this width the conversation list folds to its rail: at 1040px the
 *  transcript, the docked panel and a full list no longer share a readable
 *  column. The panel folds first (WIDE_WORKSPACE_MIN), so shrinking reads as
 *  panel, then list, then the phone overlay. */
export const COMPACT_WORKSPACE_MAX = 1039
export const COMPACT_WORKSPACE_QUERY = `(max-width: ${COMPACT_WORKSPACE_MAX}px)`
