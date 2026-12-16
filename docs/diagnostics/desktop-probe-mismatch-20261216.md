# Desktop probe mismatch investigation — 2026-12-16

Scope: `F-115`, `C-034`. Reported by a user on FOFA One v0.2.13 (macOS 27.2.1,
Apple M1, 8 GB). Native release acceptance is **pending**. Headless regressions
and the headless WebKit experiment below do not accept this incident.

## Field evidence

The user's bundle contained two desktop journals, an engine log excerpt and
macOS unified-log anomalies for 2026-12-16 09:50–10:10 Asia/Shanghai. No crash
or hang report for FOFA One, WebKit or the GPU process was found.

| Time (UTC+8) | Journal event |
|---|---|
| 09:58:54–09:59:06 | `probe_failed` `snapshot_mismatch`, three times |
| 09:59:09 | `reloading` `renderer_unresponsive` |
| 09:59:12–09:59:24 | `snapshot_mismatch` continues after the reload |
| 09:59:25 | `replacing`, first successor |
| 09:59:32 | `recovered`, same session and turn restored |
| 09:59:44–09:59:59 | `snapshot_mismatch`, then `reloading` again |
| 10:00:15 | `replacing`, second successor |
| 10:00:45 | `replacement_failed` `context deadline exceeded`, budget exhausted |

All 16 `probe_failed` rows were `snapshot_mismatch`. Each failed probe had
received the JavaScript callback and a WebKit snapshot within 76–138 ms, with
navigation `finished`, engine HTTP 200 and a mostly idle host CPU. The logs show
no WebContent unresponsiveness, no `FailedToAcquireBufferSpan` and no GPU
process stall. A separately launched desktop session on the same machine and
engine passed its first probe. The unified log shows the second successor's
WebContent switching to a background throttle state at 10:00:17, which explains
its readiness timeout but not the first mismatch.

## Cause

Commit `86abd693` (2026-10-23, first released in v0.1.36) made the snapshot's
exact 8×8 random pattern the health decision: every one of the 64 cells had to
match within a 12-unit colour tolerance. A missing pattern was handled like a
stalled renderer. It spent the reload and both successor attempts, even though
the callback and a fresh snapshot proved that the renderer was alive.

A headless WebKit experiment ran the shipped probe script and the shipped
matcher at 1× and 2× device scale. The default page matched every probe. CSS
zoom of 110% or 125% on the root and a top-layer modal dialog over the probe
corner failed every probe, while the callback still arrived. The user's journal
does not record zoom, dialogs or display changes, so which hiding condition the
user hit remains unconfirmed. The October white screen
([investigation](desktop-white-screen-20261022.md)) blocked the WebContent main
thread itself. That stall prevents the callback and the snapshot. It does not
depend on the pattern match.

## Change

- A fresh snapshot without the current pattern is a live renderer. It counts as
  healthy, so it neither reloads nor replaces the window and a successor can
  commit. The local journal records one `probe_unverified` row per streak with
  the best matched-cell count and the page's own device pixel ratio, viewport
  scale, probe CSS width, root zoom and top-layer state. The row has no pixels
  and does not enter the Trace.
- A snapshot that still shows the last verified challenge, or one of the 16
  most recently dispatched challenges (including one whose capture failed or
  whose receipt location restore discarded), is a
  stale frame (`snapshot_stale`) and keeps the existing reload/successor path.
- A liveness-only `ready` carries the reason `pattern_unverified`. The product
  still commits the successor; native acceptance requires a `ready` without a
  reason as current-pixel evidence.
  A missing callback, a pending or failed snapshot, an empty image and a flat
  visible window are still failures.
- `models/desktop/RendererRecovery.tla` restores the v0.2.13 decision as
  `renderer-recovery-mismatch-spends`, which breaks `UnverifiedLiveStaysHealthy`.

Re-running the headless experiment with the new classifier: 1×/2× default
pages are verified. Zoomed and modal pages are unverified (live) and report
their cause: `root_zoom` 1.1/1.25 with matched cells between 17 and 52, or
`top_layer` true with zero cells. A frozen frame that repeats the first
verified pattern fails as stale.

## Not addressed

- The second successor stayed non-visible and timed out. Readiness still needs
  an active window. Diagnosing why it did not come forward needs the native
  activation records, which this bundle lacks.
- A frozen frame that shows no recognizable earlier challenge (for example a
  zoomed or covered corner, or a challenge older than the 16-probe history) is
  treated as live. Health, reload and successor deadlines all expire well
  inside that history for a frame frozen on a recent challenge.
- A page whose painted content is frozen but not flat is still not detected
  when WebKit keeps rendering the probe corner. The previous rule verified that
  corner the same way, so this gap is unchanged.
