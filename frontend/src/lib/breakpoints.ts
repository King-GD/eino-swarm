/** Workspace widths shared by App.tsx and workbench.css. A media query cannot
 *  read these constants, so breakpoints.test.ts checks the stylesheet. */

/** At this width and wider, the side panel docks beside the transcript. */
export const WIDE_WORKSPACE_MIN = 1120
export const WIDE_WORKSPACE_QUERY = `(min-width: ${WIDE_WORKSPACE_MIN}px)`

/** At this width and narrower, the conversation list overlays the transcript
 *  and starts closed on first launch. */
export const NARROW_SIDEBAR_MAX = 660
