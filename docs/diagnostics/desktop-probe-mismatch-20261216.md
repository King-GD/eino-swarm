# macOS renderer recovery on 2026-12-16

The v0.2.13 diagnostic journal recorded `snapshot_mismatch` 16 times.
Four entries repeated a reason at a recovery boundary, leaving 12 distinct
failed probes. The observed probes returned in 76–138 ms. The JS bridge
responded and WebKit supplied an image, but the sampled corner did not match
the expected 8×8 pattern. A reload and two successor launches followed.
The second launch reached its handoff deadline.

In a separate WebKit reproduction, CSS zoom at 110% or 125% and a top-layer
dialog could each prevent the old matcher from recognizing the pattern on a
responsive page. The report does not identify which condition occurred on
the user's machine. A separate downward-drag report showed the corner marker
outside its native cover.

The macOS shell now checks the current double-frame response, a nonempty
WebKit image and, when available, contrast in the presented window body.
It creates no marker or cover. The controller receives the snapshot status
without copying WebKit pixels. A nonblank stale image can still pass while
callbacks and captures succeed. The change does not address independent
activation failures or change the successor deadline.
