# Unified release (F-430 / C-010)

Closing an Issue and publishing a platform are separate. A fix closes its
Issue after behavior acceptance, tests, documentation and review pass and the
complete change is integrated and pushed to main. The closing comment records
published and pending platforms. Closed does not mean every platform has
shipped. Pending deliveries stay in the release ledger, including closed
Issues. The reconciliation command counts pending deliveries on every required
platform and separates already allocated batches from fixes awaiting their
first version. More than three main commits since the previous published
source SHA, or an oldest accepted pending change waiting over 24 hours,
triggers one new release batch. A current explicit urgent request can use
`tools/release.py --urgent-reason <reason>` for aggregation and the local
TestFlight daily policy, and it still keeps the acceptance gates. The trigger
persists across runs and dates. Before it fires, fixes stay integrated without
a new version. Only affected desktop and mobile platforms are published.
Remaining platforms of an allocated batch resume that same version and source
SHA without reuploading completed platforms. The contributor rules are in
[AGENTS.md](../AGENTS.md). `C-010` is in [CONTRACTS](CONTRACTS.md). The
reconciliation command is in [TESTING](TESTING.md).

先读[发布执行最短路径与已知阻塞](RELEASE_FAST_PATH.md)：明确开发验证与发布的交接、
有效回执复用、阶段计时，以及 v0.1.81 暴露的测试工具与恢复问题。

The device page uses permanent per-platform latest links
`/client/downloads/darwin-arm64.zip` and `/client/downloads/android.apk` on
the gateway. Keep versioned GitHub filenames. After upload and before recording
delivery, the release driver checks the first matching uploaded stable asset
in the 20 most recent public releases against the accepted name and SHA-256.
A missing or stale result fails that platform. Retry the same version after
GitHub propagation, reusing the verified upload. The gateway caches results
for up to five minutes. This check verifies public metadata, not a deployed
gateway or a device installation.

On first publication, `make release` and `make mobile-ios-release` run the
complete TLC registry through the same runner as `make model-check`, using the
release source checkout. Java is required. A failed run or a changed source
blocks the batch before any platform upload, including urgent delivery. The
runner prints its evidence directory and preserves each case's TLC output. The
read-only `make release-check` and recovery of an already public GitHub or
TestFlight version skip this first-publication check. A bare tag or draft
release still requires it.

The full run overlaps up to two independent TLC cases on hosts with four
or more logical CPUs. Each parallel JVM sees two processors. The acceptance
rules, per-case deadline, isolated evidence and registry order are unchanged.
A single named case retains the original JVM settings. For serial diagnosis,
use `python3 tools/model_check.py --fetch --jobs 1`. A partial run never
satisfies the publication check.

## Local verification before publication

Use [原生测试最短路径](NATIVE_TESTING_FAST_PATH.md) for input/admission checks,
headless preparation, exact-candidate guest scenarios and failure/cleanup handling.
It does not remove any publication gate or make verification an automatic
prerequisite of the ordinary release command.

`make release-plan VERSION=x.y.z` prints the fixed verification stages without
running them. `make release-verify VERSION=x.y.z EVIDENCE=/absolute/private/run`
uses `tools/release.py --verify --platform macos`: offline input preflight,
frontend build, the complete default Go race/frontend/mobile/tools/docs/E2E
checks, then the existing desktop packer. It never commits, pushes, creates a
tag, uploads, drives a VM or changes the delivery ledger. Use a clean standalone
Git checkout of the exact candidate; a linked worktree is refused before build
because automatic VCS discovery previously omitted its revision. Source proof
is saved before the first build and rechecked after taking the checkout lock.

Both make check and release verification limit Go race testing to two concurrent
packages to reduce CPU and disk contention. Each package retains the 25-minute
timeout, race instrumentation and coverage. The superagent evaluation test
uses a numeric loopback server name so reverse DNS cannot delay its private
engine lease. It still launches a child process and uses real HTTP.

Preflight does not install or repair dependencies. It rejects missing development
tools, dependency self-links or links outside the checkout, wrong installed
versions, core module loading failures and failed local Playwright collection.
This entry uses the default toolchain: custom `CC`, `CXX`, `GOROOT` or non-local
`GOTOOLCHAIN` overrides are refused until their selected tools can be bound.
Prepare dependencies independently from the committed lockfiles and npm cache
using `npm ci --include=dev`; do not copy an unchecked `node_modules`, edit a
lockfile to pass an environment check, or accept a failing collection by retrying.
The read-only probe is also available as:

```bash
python3 tools/release_preflight.py --checkout /absolute/frozen-copy --source-sha FULL_SHA --project frontend --project mobile --check-only
```

Verification has at most two independent stages running (`VERIFY_JOBS=1` or `2`).
Before preflight, this entry holds a host-level verification lease across the
entire attempt and owned-process cleanup. Independent checkouts of the same
canonical Go module share a stable `/tmp` lock inode keyed by effective UID and
module hash; the inode is never unlinked. The current owner and queue evidence
use mode `0600`, retain PID/birth and timing, and never contain full argv or
environment values. A released historical owner row does not prove an idle host.
After taking the mutex, a fresh read-only OS inventory checks existing same-user
Go tests, Vitest/Playwright, full unittest discovery and make test/check. A Python
`release.py --verify` or `make release-verify` controller alone is not heavy work: it may be waiting on
this same mutex. Its actual test workers are observed independently. The guard
binds actual process identity twice, current/effective
working directory and module; known `-C`, `--prefix`, test-root/config switches
are interpreted in memory. Active or unreadable/unknown state waits within the
original bounded admission budget, then returns `blocked` before heavy work.
No observed process is signalled. Each attempt retains `host-lease-*.json`.
Only cooperating `release.py --verify` invocations are mutually serialized by
this protocol. The manual-process inventory is an admission guard, not a mutex:
it cannot prevent a new bare `go test`, `make test/check` or other bypass command
from starting after admission. Those entries are not wrapped here, avoiding
nested-lock acquisition by verification subprocesses. The existing checkout,
evidence and native-guest locks retain their separate ownership boundaries.

E2E keeps one worker and zero automatic retries, with a private data/output
directory and one isolated port (`E2E_PORT` can select it explicitly). The
evidence path must use letters, digits, dot, slash, underscore or hyphen; the entry
rejects spaces and shell metacharacters before writes because the existing E2E
server command interpolates its data path. The checkout is locked across different
evidence directories, so no concurrent verification build can replace
the served `dist` during E2E. Signals cancel and reap this pipeline's command
groups before the lock is released.
E2E additionally uses the existing private process inventory to track and reap
its detached engine. Unknown inventory or surviving owned processes leave an
unclean latch that refuses further stages/runs; evidence and data remain for
identity-checked recovery. The guest retains its separate existing
native-case lock and cleanup latch; this entry never acquires or bypasses it.
The pre-launch durable pending receipt describes normal in-progress ownership;
it does not mark a parallel stage as a previous cleanup failure. Only failed or
unconfirmed setup/cleanup sets the sticky refusal state. Admission rechecks that
state after input/cache reads and immediately before Popen, with a short lock
that is not held while commands run. Interrupted pending publication retains the
original cancellation and refusal; confirmed cleanup is published before its
refusal state can be cleared. Already-started commands keep their actual timing,
exit, stream and cleanup evidence when another stage later fails.
Periodic E2E inventory waits two seconds between scans; first, terminal and
cleanup inventories remain complete. Each call retains its original command,
timeout, clocks and full raw streams before parsing, with unavailable streams
marked explicitly. Cleanup keeps the existing two-second TERM/KILL grace per
phase. Reduced sampling does not establish the cause of an earlier timeout.

Rerun with the same evidence directory to resume. A headless stage is reusable
only when candidate/version, lockfiles, dependency checks, toolchain, fixed
configuration, stage input/output bytes and original log receipts still match.
Failed attempts remain separate; failures are not retried automatically. Changed
assets invalidate E2E/package results. The Python verifier returns **3**
with `headless_passed_native_pending`, not publication success. The Make wrapper
may report `Error 3` and return 2 itself; read `verification.json` and the stage
receipts, or use the direct Python entry in the
[fast path](NATIVE_TESTING_FAST_PATH.md) for the verifier status. Perform the
required fresh guest behavior acceptance of that exact final ZIP using the
existing native case runner, record the existing batch acceptance receipt, and
then use the normal authorized `make release VERSION=x.y.z` entry. No native
receipt is inferred from headless results or reused automatically by this runner.

`source-inputs.json`, per-attempt `result.json`/stdout/stderr, queue receipts and
`verification.json` retain private evidence with mode `0600` without changing the
subprocess umask. Timings include wall/monotonic stamps, queue time, attempt reason
and execution intervals. `execution_union_seconds` counts overlapping commands
once; it does not measure model deliberation, external agents or guest time.
The package receipt hashes bytes after the packer's signing boundary. Any later
signing, notarization or stapling that changes bytes requires a new package hash
and matching native acceptance; previous-version evidence never transfers.
The 25–35 minute healthy-environment target remains unmeasured for this entry.

`make release VERSION=x.y.z` publishes only the allocated batch's outstanding
required platforms in macOS → Android → Windows → Linux → iOS order. Windows is required only when the workset lists
it; older ledger rows without a windows field do not gain one. The Windows
build cross-compiles both architectures with CGO disabled and does not run a
Windows desktop session. First installs use the Windows ZIP. Compatible
installed builds can also update from a paired phone. Keep the exact tag,
archive name, architecture and GitHub SHA-256 digest available to that client.
The machine that runs `zwai.exe` needs the WebView2 runtime for the desktop
window.

| Platform | Build/sign | Destination | Completion |
|---|---|---|---|
| macOS | `make desktop-release` | GitHub `vX.Y.Z`, host architecture zip | ZIP 有 Finder 图标资源与 plist 引用，远端 SHA-256 匹配 |
| Windows | `make windows-release` | same GitHub Release, amd64 and arm64 zips | 两份 zip 都只有根上的 `zwai.exe`，PE 机器类型与文件名一致，远端 SHA-256 匹配 |
| Linux amd64/arm64 | `make linux-release` | same GitHub Release, both architecture tar.gz archives | each contains only executable `zwai` (0755), ELF64 little-endian matching its named architecture; per-archive runtime receipt and remote SHA-256 match |
| Android | APK-only `make mobile-android-release` | same GitHub Release | remote SHA-256 matches |
| iOS | Capacitor sync, `xcodebuild archive/exportArchive`, distribution signature/profile, `xcrun altool` | existing App Store Connect app | all configured groups attached, VALID, internal READY_FOR_BETA_TESTING and external IN_BETA_TESTING; any review submission must be APPROVED |

Installer upload does not replace the native installation/window/device acceptance
required for each candidate. Run project checks and native acceptance before release.
For batches with a finalized workset, prepare the required macOS, Android and
Windows installers with the build commands above, then record native acceptance
for those exact files. `make release` requires matching evidence for each new
asset before uploading and uses the retained files in `bin/`. An asset already
public is recovered by verifying its remote digest. Historical batches without a
finalized workset retain their existing build path and receipt checks.
The uploader passes the verified digests to the Go publisher, which copies the
selected files to private temporary storage and verifies the copied bytes before
starting GitHub commands. Only those copies are sent to GitHub.

For Mac, inspect the extracted `zwai.app` in the guest's Finder: the visible mark comes
from `Contents/Resources/AppIcon.icns` selected by `CFBundleIconFile` in
`Info.plist`. The Dock icon supplied to Wails is a separate runtime path.
`tools/release.py` rejects a new ZIP without those installer resources before upload.
Record the macOS native-window receipt in `release_native_validation` with
`status: "passed"`, version, full source SHA, asset name and SHA-256. A malformed
receipt, a missing or changed ZIP, or a `ready_for_publication` batch without a
valid receipt stops macOS publication.
For Android, record the exact device-accepted APK in the allocated batch's
`release_android_validation` object: `status: "passed"`, `version`, full
`source_sha`, `asset_name` and `asset_sha256`. Keep that file at
`bin/zwai-x.y.z-android.apk`. Publication verifies all five fields and the batch source SHA, then reuses
those bytes without running Make. A public tag does not hide a conflicting
same-version batch receipt. A present malformed/conflicting receipt, a
missing/changed file, or batch `android: "ready_for_publication"` without a
matching receipt refuses Android upload. The receipt records prior installation,
upgrade/signature and behavior acceptance; the hash check does not perform or
replace those checks. Existing public APKs retain their remote-digest retry rule.

For Windows, `release_windows_validation` uses top-level `status: "passed"`,
`version`, `source_sha`, and `assets` keyed by `amd64` and `arm64`. Each entry
binds `status: "passed"`, `arch`, `asset_name` and `asset_sha256`. Keep both
accepted ZIPs in `bin/`: publication verifies their bytes and PE architectures
without rebuilding. A ready batch without receipts or a conflicting receipt
refuses upload. Partial-publication recovery verifies existing remote digests
and requires matching native evidence for each new archive. The legacy build
path applies only to batches without a finalized workset or receipt, before any
Windows asset is public and subject to native admission.

Platform errors are printed immediately; independent platforms continue. The command
exits non-zero if a required platform fails or is waiting. No version is incremented
inside publication. Allocate/commit one version after more than three main
commits since the last published source SHA **or** after the oldest unallocated,
accepted and integrated change has waited more than 24 hours. Then validate and
push the complete main and record its version/SHA in the delivery ledger.
Only mobile batches require `mobile/package.json` to match the new version.
Desktop-only releases leave the mobile version/build number unchanged.

Select the next version before freezing a candidate:

```bash
python3 tools/next_release_version.py
python3 tools/next_release_version.py --plain
```

This read-only selector compares fresh `origin` numeric tags, every GitHub Release
(including drafts), and assigned versions in the existing delivery ledger. It
suggests the next patch numerically, carrying patch/minor at the existing
two-decimal `versionCode` boundary. It does not reserve a version, write the
ledger, modify source, build or publish. Freeze the selected version in the
reviewed candidate/batch, then rerun publication preflight; a concurrent
allocation or remote release can invalidate the suggestion. `--state` (or
`DELIVERY_STATE`) selects the ledger; `--source-dir` selects the checkout.
`tools/test_next_release_version.py` covers numeric ordering, draft and allocated
versions, rollover, invalid evidence and the actual read-only command adapter
without network access.

An explicit human request for an immediate release can override only the batch
aggregation wait and TestFlight's local Beijing daily limit. Pass the current
authorization as a nonempty reason on every invocation:

```bash
python3 tools/release.py --version x.y.z --urgent-reason 'Human-requested urgent fix' --check
python3 tools/release.py --version x.y.z --urgent-reason 'Human-requested urgent fix'
```

The release receipt retains that reason. A saved reason does not authorize a
later invocation. Source, finalized workset, native acceptance, signing,
immutable artifacts and Apple availability checks still apply. Normal runs
retain the aggregation and daily limits.

### Recover native Mac acceptance in a locked session

Run native desktop cases only inside UTM **ci-macOS**, using the
[isolated native case lifecycle](TESTING.md#native-desktop-isolation-f-430--c-031).
Never fall back to launching/focusing a test app or UTM console on the user's
host desktop. Guest control unavailable means native acceptance remains pending.
Cases are serial: retain window/behavior evidence, close the case-owned app and
engine, wait for exit, then remove private home/cache and data before the next case. A window
receipt does not prove cleanup; retain the runner's `cleanup.json` separately.

When native acceptance is pending, inspect the existing UTM guest session.
After a user unlock, session change or VM/control-channel change, begin the
resumed observation with `guest.state=unknown` and recheck the actual guest.
Keep earlier transport/login failures as history, then replace the active
state and login result with this recovery's observations. Do not reuse an old
UTM-unreachable claim when the host locks again.
A host lock says nothing about that guest's readiness. If the guest is locked,
use its existing authorized account from the UTM skill/private materials through
background guest control, then inspect the retained package in the isolated
case. Do not focus the host's UTM console, change login/security settings or print credentials.
Record a real failed login before calling guest unlock blocked; a locked screen,
SSH connection or started process alone does not prove failure or acceptance.

Audit a credential-free private observation before choosing the next action:

```bash
python3 tools/audit_macos_acceptance.py --observation /absolute/private/observation.json
```

| Observation field | Meaning |
|---|---|
| `candidate` | Object with `version` (numeric `x.y.z`), full lowercase `source_sha`, ZIP basename `asset_name` and lowercase SHA-256 `asset_sha256` from the frozen candidate |
| `guest.target`, `guest.state` | Existing guest identity; current state is `locked`, `ready` or `unknown`. `unknown` requires fresh guest observation before using any login result |
| `guest.existing_credentials_available` | Boolean availability of an already authorized account; never the account or secret itself |
| `guest.unlock` (optional) | Object with that guest's `target`, `result` (`not_attempted`, `succeeded`, `failed`) and `evidence` list of private observation references |
| `native_window` (optional) | Object with `guest_target`, the same four-field `candidate`, boolean `observed` and `behavior_verified`, and an `evidence` list of current native-control or real window/behavior receipt references |
| `native_window.ssh_helper_permission_denied`, `native_window.trusted_guest_terminal_available` (optional) | Booleans supported by this recovery's native-control evidence: the SSH-launched helper was denied, and an existing authorized guest Terminal responsibility chain is usable. Administrator membership alone proves neither |
| `host_locked` (optional) | Boolean observation only; may be omitted and does not affect the decision |
| `guest.ssh_ok`, `guest.process_started` (optional) | Boolean transport/process observations only; never native acceptance |

The tool only reads JSON and reports `status`, `next_action`, `reason`, the
candidate/guest identity and evidence references. It does not operate UI, SSH,
credentials or releases, and does not independently inspect referenced evidence.
Unknown fields and invalid input are rejected without echoing input values.
Exit 0 means a valid decision, including `pending`/`blocked`; exit 2 means invalid
or unreadable input. Read the status, not the exit code, to decide acceptance.

Except for already verified exact-package window evidence, `unknown` always
yields `observe_guest_session`; older successful or failed unlock observations
cannot override it. `locked` with an available authorized account and no attempt yields
`unlock_guest`; successful evidenced unlock or a ready guest yields
`inspect_native_window`. Missing attempt evidence requires observation, and only
an evidenced unlock failure for the target guest yields `blocked`. `passed`
requires observed and verified native behavior, nonempty real evidence references,
the same guest, and all four candidate identity fields exactly matching. A later
lock does not invalidate an already accepted exact package. Continue publication
using the same accepted ZIP and existing batch/version under the rules above.
This development audit tool does not itself change app behavior or require a new
installer release.

For a ready guest, both optional native-control flags being true with nonempty
evidence and the same guest/four-field candidate yields pending /
`inspect_native_window_via_guest_terminal`. Execute that existing authorized
isolated path under the shared native-case lock and retain the actual helper
result before asking the user to change settings. Missing/false flags, missing
evidence or mismatched identity keep the ordinary window-inspection action;
older observations without these flags remain valid. Unknown guest state still
requires re-observation, and completed exact-package acceptance still wins.
The action grants no privacy permission and does not itself accept a window.

### Finalize one processing batch before publication

At the start of a run, identify the Issues and worktrees this automation will
process. Integrate and push each actionable accepted fix in order, then audit
the final complete main. Defer an Issue only for a recorded real blocker or
requirements ambiguity; other-owned and unrelated open Issues do not hold a
qualified batch indefinitely. The desktop and phone changes processed in this
batch share one source version, tag and SHA even if their fixes came from
different worktrees. Evaluate the existing `>3` first-parent commits or `>24h`
acceptance wait rule only after this workset is settled.

Before the first new-platform upload, record
`pending_new_batch.finalized_workset` in the private delivery ledger with
`source_sha`, `issues` and `platforms_to_release` from the fresh
`tools/audit_pending_batch.py` report. `tools/release.py` refuses new
publication while `active_issue` is set or if that receipt differs from the
live audit. A platform-specific failure after version allocation leaves the
other verified platforms runnable against the same frozen source. An already
public tag/SHA stays immutable; a later-integrated fix belongs to the next
qualified batch, never to the old tag.

### TestFlight version and build number

The batch/tag/package version identifies the complete source release. TestFlight's
`MARKETING_VERSION` is independent: a new candidate defaults to the marketing version
of this app's highest-numbered successfully published build in the private ledger.
Legacy ledger rows use their `version` field. With no published history, the first
candidate uses the batch version. Routine updates therefore stay on the same
TestFlight version and change only `CURRENT_PROJECT_VERSION`, still derived from
the mobile package version by `tools/release.py:version_code`. All remote builds and
uploads must have lower build numbers before a new upload is attempted.

Set optional `marketing_version` to a numeric `x.y.z` in `IOS_RELEASE_CONFIG` only
when deliberately starting a new TestFlight version. It applies to new candidates;
existing release state, signed IPA and source receipts retain their original version.
Candidate state and upload/publication receipts store `marketing_version` and
`build_number` separately from the batch `version` and `source_sha`. Removing the
override after successful publication continues that version from its ledger receipt.
Local `npm run version:sync-ios` still derives development Xcode settings from the
package; the release archive overrides the marketing version without rewriting source.

For example, after `0.1.23 (123)` has been delivered, batch `0.1.24` uploads
`0.1.23 (124)` unless that candidate already has a frozen receipt or an explicit
new-version override. The GitHub tag and Android version remain `0.1.24`.

Apple requires review of the first external build of a version; later builds
may not need a full review, so reusing a version does **not** guarantee no review.
See [Apple's TestFlight App Review definition](https://developer.apple.com/help/glossary/testflight-app-review/).
After group attachment the adapter reads Apple's external build state and only calls
`submit_review` for `READY_FOR_BETA_SUBMISSION`. An `IN_BETA_TESTING` build needs no
new submission; a missing review resource is accepted only with that actual testing
state and all required groups. A review that exists must still be `APPROVED`.

`python3 tools/audit_pending_batch.py` reconciles open and closed Issues against
all accepted ledger rows, including macOS-only deliveries without iOS pending rows.
`issues` lists the complete pending set; `allocated_pending_issues` retains frozen
batch recovery. `unallocated_issues`, `pending_commit_count`,
`oldest_pending_at`, `pending_age_hours`, and `platforms_to_release` explain
`allocate_new_version`. Once a version is assigned but no platform has been
published, the audit reports `resume_allocated_version` instead of allocating
another number; the candidate must still contain the complete unallocated set.
The ledger records `last_published_source_sha` and each
accepted change's `integrated_at` or `accepted_at` in an offset-aware ISO 8601
form. The audit counts first-parent main commits after that SHA (so a merge
operation is one mainline submission) and checks the oldest pending
timestamp against 24 elapsed hours; it does not reset at midnight or per run.
The first verified public platform updates `last_published_source_sha` automatically.
An already allocated, public batch is excluded from the next trigger even if
one of its platforms is still pending. The platform list is the union of
unallocated Issues' actual required delivery statuses and verified extra
behavior changes on the complete main. Record such a change in
`next_unallocated_batch.additional_platforms` with a required platform,
`source_shas` after the previous public SHA and contained in current main, and
its native acceptance/release status. The audit uses the timezone-aware Git
committer time of each verified, still-pending platform source for the same
24-hour trigger, including batches with an empty Issue list. Preserve each
unrelated Issue row's `not_required_by_behavior_change` status. Desktop selects
macOS, mobile selects Android and iOS. Server deployment is tracked separately.
Before assigning a newer batch, move a still-pending public batch into
`completed_batches[version].batch` with its frozen source and platform statuses.
The release entry can resume that old version from its frozen checkout; its
completion updates the old Issue rows and never rewinds the newest public SHA.

TestFlight may become public before a GitHub tag exists. In that case the
release entry recognizes a frozen current or historical batch by its exact
version/source and finalized workset, rather than treating it as unallocated.
It cross-checks the private release state's `first_publication` evidence and
successful TestFlight ledger row for the same source, build, marketing version,
build ID and IPA hash. This immutable proof includes the observed time and
strict processing, testing, review and bidirectional group state. A later iOS
expiry, group change or unavailable Apple client does not revoke this source
proof or block Mac/Android. The iOS publisher saves it on successful delivery.
Legacy state without this proof needs one current read-only Apple verification;
`--check` never saves it, while actual recovery saves it under the release lock
before attempting an installer upload. Missing/conflicting evidence stops
recovery; a conflicting GitHub tag is always refused. None of these proof
checks archives, uploads or submits review. Actual iOS delivery still checks
current installability. The frozen source may precede today's main. Each
remaining platform still passes its own acceptance gate, and unpublished new
batches still need the live qualification audit and complete finalized workset.

## Private iOS setup

Run `make release-check VERSION=x.y.z` before expensive test runs. The four
GitHub installer platforms share one version and gh executable probe per
invocation. A failure applies to all of them, and iOS still reports its own
result. For new iOS archives the check and the archive validate the same three
distinct profile entries in the configured export options. A retained IPA
or a matching upload can be inspected without provisioning a new archive.
Profile names alone cannot establish Apple-side validity or group membership.

Register the share extension `com.lubyruffy.zwai.share` and the ReplayKit
upload extension `com.lubyruffy.zwai.broadcast` alongside `com.lubyruffy.zwai`.
Enable the `group.com.lubyruffy.zwai.share` App Group for all three identifiers.
Use distinct App Store distribution profiles with that entitlement. Include
each bundle ID in the private export options' `provisioningProfiles` dictionary.
Archive supplies `ZWAI_APP_PROFILE`, `ZWAI_SHARE_PROFILE` and
`ZWAI_BROADCAST_PROFILE` to the corresponding Xcode targets. Check the
embedded ShareExtension.appex and BroadcastExtension.appex, their matching
build and version strings, and all three signed group entitlements before
distribution.

Use the documented existing signing and App Manager CLI; browser login is unnecessary.
Set `IOS_RELEASE_CONFIG` or create `~/.zwai-swarm/ios-signing/release-config.json`
(0600). The configuration references private files; it contains no key contents:

```json
{
  "signing_dir": "/absolute/private/signing-directory",
  "testflight_cli": "/absolute/private/signing-directory/testflight-cli.py",
  "group_ids": ["internal-alpha-id", "internal-beta-id", "external-alpha-id", "external-beta-id"],
  "keychain": "/absolute/private/zwai.keychain-db",
  "keychain_password_file": "/absolute/private/keychain.pass"
}
```

Read the signing directory's README first. Group IDs must be explicitly taken from
this app's API and cover its intended internal and external groups. The adapter uses
that private CLI's `APP_ID` and existing authenticated `Client`, `set_compliance`,
`add_group`, `submit_review`. It does not create apps, keys or groups. Default export
options are `signing_dir/exportOptions.plist` (override `export_options`); default
upload credentials are `AppStoreConnectAPI.credentials` (override `upload_credentials`
with a filename in the same directory). API private keys are used from that directory,
not copied into Git or a VM. Keychain fields are optional if the correct distribution
identity is already usable. Command argv/output never appears in publishing errors.

The authorized application declaration is retained as the boolean
`ITSAppUsesNonExemptEncryption` in `mobile/ios/App/App/Info.plist`. The user
confirmed the existing `false` classification for unchanged encryption usage
on 2026-10-08 (Issue #62). Preflight and the pre-archive gate read this source
field, and the signed IPA must retain the same boolean. Routine version/build
increments do not require another question. Review relevant encryption use,
implementation and dependency changes before retaining or changing the field;
the script does not infer a classification from an old Apple build.
[Apple documents the Info.plist declaration](https://developer.apple.com/help/app-store-connect/test-a-beta-version/provide-export-compliance-information-for-beta-builds)
as the way to avoid repeated submission questions when documentation is not required.

For frozen sources without that field, record the authorized **current build** classification:

```json
{
  "compliance": {
    "source_sha": "the-full-frozen-batch-sha",
    "build_number": "the-mapped-mobile-build-number",
    "confirmed_by": "the-authorized-classification-record",
    "uses_non_exempt": false
  }
}
```

The value shown is schema illustration. Never copy an old per-build answer to
another source/build. An existing signed IPA's boolean
`ITSAppUsesNonExemptEncryption` can supply the statement; otherwise source/build
must match the authorized record when the source field is absent. A confirmation can also be retained in
`~/.zwai-swarm/ios-signing/testflight-releases.json` under
`compliance_confirmations` with `version`, `source_sha`, `build_number`,
`confirmed_by`, and boolean `uses_non_exempt`. The release adapter reads that
exact source/build record even if the active signing config later targets a
different build; conflicts between source, IPA or exact records stop the release. Record a confirmed
answer once and reuse its receipt on recovery, without asking the user again.
If non-exempt encryption needs additional Apple
documents, prepare them before completing TestFlight. See
[Apple export compliance](https://developer.apple.com/help/app-store-connect/test-a-beta-version/provide-export-compliance-information-for-beta-builds)
and [beta review API](https://developer.apple.com/documentation/appstoreconnectapi/post-v1-betaappreviewsubmissions).

## Preflight and recovery

```bash
make release-check VERSION=x.y.z       # no archive, upload or Apple mutations
make mobile-ios-release VERSION=x.y.z  # only iOS, same candidate
```

`VERSION` is a release triple, not a dirty `git describe`; pass it explicitly.
`ZWAI_HOME` defaults to `~/.zwai-swarm`. `DELIVERY_STATE` optionally selects the
existing `issue-automation/delivery-state.json`. Source must be clean and in freshly
fetched `origin/main`; GitHub repository must match `go.mod`. The default entry
reads required, still-unpublished platforms from the allocated batch; a
single-platform recovery can use `--platform macos|android|ios`. A tag already published
must resolve to exactly this SHA. An already qualified and allocated, still-unpublished
batch can also resume when its frozen source remains an ancestor of freshly fetched
main. Recovery requires a valid allocation timestamp, an unchanged finalized
Issue/platform workset, explicit empty active-Issue fields, accepted Issue source
identities, and a nonempty frozen `required_scope_source_shas` list covering every
additional platform's direct and inherited sources. The frozen list must also
contain exactly the accepted Issue source and additional-source union, with no
orphaned identities. The complete Issue/additional platform union, including
already delivered platforms, must match the declared workset. All sources must
be in the candidate. Later main changes stay outside the allocation. Missing or changed
scope evidence refuses recovery rather than reconstructing it from newer main.
The optional scope list in `finalized_workset`, when present, must match as well.
This path neither allocates a version nor waives native/package/signing, State,
remote tag or version-ordering checks. New allocations retain latest-main/live-audit
requirements; no tag or tracking ref is manufactured to admit recovery.

To resume the frozen source using current official orchestration code, keep its
accepted installer in the frozen checkout's `bin/`. Any existing public tag must
point at the frozen source SHA; an unpublished allocation does not require a tag:

```bash
python3 tools/release.py --version x.y.z --platform macos --source-dir /absolute/isolated/frozen-checkout
python3 tools/release.py --version x.y.z --platform ios --source-dir /absolute/isolated/frozen-checkout
```

This does not change current main or mix its new content into the historical batch.
Retained IPA path/hash from matching `testflight-releases.json` pending rows is reused.
Fresh candidates archive under `ZWAI_HOME/ios-signing`; exported IPA version, bundle,
distribution identity/team, profile and signature are verified before upload.
An existing archive without a verified receipt is not overwritten.

`ZWAI_HOME/releases/x.y.z.json` stores source, IPA hash and each platform's state;
a host file lock prevents overlapping runs. GitHub assets are checked before builds:
existing assets with equal digests are skipped; mismatched or missing digests require
investigation. No `--clobber`, tag replacement or new version on retry. The Release body retains
its existing description and appends a managed block with each platform status. Remote tags
and numeric versions are checked before first publication.
For a mixed-platform batch, a successful platform updates only the Issue rows that
require that platform. Other rows keep their `not_required_by_behavior_change`
status; each row becomes delivery-complete when all of its required platforms
are published. The first verified public platform locks the version and source
SHA onto all batch rows, so a partial delivery cannot qualify another version.
The batch-level platform state still records the shared Release.
An extra platform with `pending_native_*` status blocks only that platform
until native acceptance is recorded. Its success is tracked at batch level;
the batch is not fully delivered while it remains pending.

iOS first checks app `builds`, app `buildUploads`, group `builds` and the existing
`ios-signing/testflight-releases.json`. Configured groups are validated against
`apps/{app}/betaGroups`. Strict publication evidence cross-checks all pages of
`betaGroups/{group}/builds` with the public
`betaGroups?filter[builds]={build}&limit=200` collection
([Apple's beta-group list](https://developer.apple.com/documentation/appstoreconnectapi/get-v1-betagroups)). Only one relationship
filter is allowed: do not combine `filter[app]` with `filter[builds]`.
Neither `GET builds/{id}/betaGroups` nor its relationship GET is supported or used.
This retains the existing schema-1 first-public proof and its two actual query
directions; old frozen proof is validated locally without rewriting it. Read-only
checks do not persist that proof or delivery success; actual recording still
requires strict availability and both group directions before writing success.
An accepted build/upload is resumed, not uploaded again. Uncertain upload attempts
stay `waiting_upload_confirmation` for investigation instead of blind retry. A
failed Apple processing result stops this platform. Processing is polled every
30 seconds, up to 600 seconds (`processing_timeout_seconds` in private config).
The iOS-only entry can resume compliance, associations and review, but it is a
publication command and can mutate Apple; it is not a read-only status poll. Apple
review waits remain `waiting_beta_review`. Observe the current build with GET-only
queries first; an existing upload or review submission must not be repeated to
resolve a query timeout. See the [recovery procedure](RELEASE_FAST_PATH.md#apple-处理与审核恢复)
for supported queries, completion criteria and the implemented recovery paths.

For a GET-only current-build observation, use:

```bash
python3 -B tools/release.py --version x.y.z --platform ios --ios-status --source-dir /absolute/frozen-checkout
```

It requires matching retained version/source, checks current marketing version,
processing, expiry, review and both group directions, and returns JSON. Exit0
means `available`; other observed states return1; invalid flag combinations return2.
It does not call Xcode, scan historical quota/reviews, mutate Apple, write ledgers
or take/create a publication lock. It always queries live state even if a retained
first-public proof exists. Actual publication/recording remains a separate locked action.
Historical builds already confirmed published in this app's ledger are excluded
from per-build quota/detail/review reconciliation; unknown/pending builds still
receive the existing checks. No historical availability date is changed.

The Beijing natural day permits one **newly available** build, counted by first
verified group availability, not upload/VALID date. Ready builds are reconciled
before any availability mutation; another accepted pending candidate must be
resolved first. On actual completion the original pending Issue rows and delivery
aliases are updated, retaining the existing ledger and unrelated history. Closed
Issues are never reopened merely for publication waits. `--check` does not write
platform/daily success records or mutate Apple; it can fetch Git and create a lock.

### Linux amd64/arm64 Web/CLI packages

`make linux-release VERSION=x.y.z` builds the current frontend and cross-compiles
both `amd64` and `arm64` with `GOOS=linux CGO_ENABLED=0` and the Wails `server`
build tag. Set `LINUX_ARCHES=amd64` or `LINUX_ARCHES=arm64` to build one target.
The script also accepts `--arch amd64 arm64` (its standalone default remains
arm64). Names are `zwai-<version>-linux-<arch>.tar.gz`; ELF machine 62 belongs
only to amd64 and 183 only to arm64. Class 64, little-endian, executable mode,
regular-file-only contents and exact single-entry validation apply to both.
This package provides `web`, `engine`, `tui` and the other CLI commands; it
defaults to Web mode and refuses native desktop commands. It has no GTK/WebKit
requirement and includes the frontend in the executable. Extract the archive
and run `./zwai web --no-open`; follow the printed local URL. Authentication
and same-origin/loopback defaults are unchanged. Remote access requires the
existing authenticated server configuration.

A directly requested platform addition can allocate a batch with an empty Issue
list and nonempty `additional_platforms`. Its source ancestry, finalized workset,
version, audit and publication checks still apply; no synthetic Issue is needed.
Previous frozen batches retain their original source and pending deliveries.

A batch that explicitly lists `linux` publishes through
`python3 tools/release.py --version x.y.z --platform linux`. Old issue rows
without `linux` gain no delivery obligation. Cross-compilation and ELF validation prove packaging;
record execution and offline Web behavior separately for each architecture,
identifying native execution versus emulation. Failed
builds leave an existing archive untouched; publication never overwrites
different bytes under an existing asset name.

### Unattended Linux host updates

Put the extracted executable at a permanent path owned by the user who runs
ZWAI, with mode 0755 or tighter permissions such as 0700. Start it from a
terminal as that user. On an eligible systemd host, `zwai web` offers to enable
paired phone updates. Approve once
for sudo authorization. A noninteractive startup prints the equivalent
`zwai host-install` command. Use the existing data directory and, if the old
launcher sets an address, pass the same fixed address with `--addr`. This keeps
the pairing and the service endpoint. Add `--yes` to explicitly confirm setup
when sudo is already authorized and no terminal is attached.

The installer enables the generated systemd unit before contacting a running
engine for a checkpoint. After that engine exits, it claims the data directory
and starts the service as the data owner. A failed checkpoint leaves the
running engine in place. An enabled unit remains registered if startup needs
to be retried. Keep the supervisor executable at the same path across ordinary
phone updates. The data directory and its parent must be privately owned by
the service user. Use a local ext4 or Btrfs volume, an ordinary directory on
that volume and space for an independent data snapshot. The installer checks guarded data access
before confirmation or data initialization. Linux hosts with `openat2` use
it for data access. Older kernels can use single-component descriptor
lookups with readable procfs mount IDs. Keep the data directory and its
snapshot in the same filesystem and subvolume. The supervisor uses
`RENAME_EXCHANGE` where supported. Otherwise it can finish or undo a
journaled series of `RENAME_NOREPLACE` moves after interruption.
The snapshot copies visible extended attributes. A Synology Btrfs sizing
query can include filesystem-internal attributes that the subsequent list
read filters out, so an empty list from that read is valid.

An automatic initial handoff of a running standalone engine needs pidfd
support. If the installer asks you to stop the current engine, stop it
gracefully through its current launcher, including any watchdog that would
restart it, then rerun `zwai host-install` as the data owner. Switch off the
old launcher's boot entry when migrating to the systemd service.

For systemd 219, use the generated service from `host-install`. This
service runs as `Type=simple` and sets `StartLimitInterval=0` in its
service section. ZWAI verifies the loaded root-owned service and checks
that the running supervisor is systemd's main process in the matching
control group.

To configure a custom unit directly, first stop the old installation and back
up its data. For example, enable a system unit named `zwai-host.service` after
adjusting the executable, service user, data directory and listen address.

```ini
[Unit]
Description=ZWAI Linux host
After=network.target
StartLimitIntervalSec=0

[Service]
Type=exec
User=zwai
ExecStart=/opt/zwai/zwai host-supervise --unit zwai-host.service --data-dir /var/lib/zwai/data --addr 127.0.0.1:8787
Restart=always
RestartSec=2s
KillMode=control-group

[Install]
WantedBy=multi-user.target
```

Run these commands after placing the unit under `/etc/systemd/system/`.

```sh
sudo systemctl daemon-reload
sudo systemctl enable --now zwai-host.service
systemctl is-enabled zwai-host.service
systemctl is-active zwai-host.service
```

Confirm the existing phone connects before relying on unattended operation.
A plain `zwai web` launch cannot accept remote installation. Install a phone
build that can answer the paired trial challenge. The host rolls back a trial
if that round trip fails or the system restarts before promotion. After durable
promotion, a restart runs the accepted version and its current data. The prior
copy remains available for controlled recovery. The supervisor records who
owns the private snapshot before copying starts. If copying is interrupted,
the previous engine can serve first and the supervisor removes only the
recorded, verified snapshot. A cleanup it cannot verify or finish pauses new
attempts while the previous engine remains available. Phone access depends on a
working network and Hub. The boot service cannot repair a failed disk, an
unavailable OS or a port already occupied at boot.

Before publishing a new Linux batch, build and runtime-test both archives.
`release_linux_validation` binds top-level `status: passed`, `version` and
`source_sha`, with an `assets` object keyed by `amd64` and `arm64`. Each entry
requires `status: passed`, matching `arch`, `asset_name` and `asset_sha256`.
Its `host_recovery` object must record `passed` for `preparation_power_loss`, `trial_power_loss`,
`committed_power_loss`, `supervisor_failure`, `pairing_refusal` and
`listener_ownership`. Record these scenarios against the exact archive on
a booting Linux VM or equivalent target machine for that architecture.
Publication requires this receipt for each new upload and never rebuilds the
accepted archives. Missing/mismatched receipts, files or ELF identity fail before
upload. An already public asset is instead verified against its remote digest;
a partial upload retry preserves/downloads those exact public bytes and checks
the other architecture independently. A fully public retry needs both remote
digests. An old single-archive receipt cannot accept a newly added architecture.
Already public versions remain frozen; resume their original platforms through
their exact frozen source/tooling, rather than adding new-source bytes to them.

This distribution path provides downloadable archives for both NAS/VPS CPU
families. It does not introduce a maintained container image or Dockerfile.

## UTM desktop gate

Use one private absolute plan path throughout the batch. Prepare the exact
versioned archives under the candidate checkout's `bin`. The desktop gate
runs against those files and refuses a digest change. An example plan with
placeholders follows. Replace the sample identities with the measured values.
Include each desktop platform selected for publication.

```json
{
  "version": "1.2.3",
  "source_sha": "<full clean Git revision>",
  "evidence": "/private/new-batch",
  "macos": {
    "vm_id": "<ci-macOS UUID>",
    "profile": "/private/access.json",
    "ax": "/private/native-macos-ax",
    "writer": "/private/recovery-identity-writer.test",
    "binding": "/private/writer-binding.json",
    "phases": ["baseline", "renderer"],
    "rounds": 1,
    "assets": {"zwai-1.2.3-darwin-arm64.zip": "<sha256>"}
  },
  "windows": {
    "vm_id": "<isolated clone UUID>",
    "computer": "CI-WINDOWS",
    "user": "CI-WINDOWS\\ci",
    "mac": "<uppercase hyphenated guest MAC>",
    "host_ip": "<private bridge IPv4>",
    "guest_ip": "<guest agent IPv4>",
    "bridge": "/private/observe",
    "bridge_sha256": "<sha256>",
    "rounds": 1,
    "assets": {
      "zwai-1.2.3-windows-arm64.zip": "<sha256>",
      "zwai-1.2.3-windows-amd64.zip": "<sha256>"
    }
  }
}
```

Use the [Mac access profile and AX preparation](NATIVE_TESTING_FAST_PATH.md)
and [recovery identity writer](TESTING.md) built from that revision. The
[managed Mac session](NATIVE_TESTING_FAST_PATH.md#managed-mac-session) is
selected by the private profile directory. Omit `macos.session` for this
path. A different explicit adapter keeps its existing behavior. Without
either adapter an already running, unlocked guest is required. Enroll the
host before freezing the plan. The adapter and reference image hashes are
bound to the native receipt, alongside the package, profile, helper and
writer. Keep them unchanged until publication. Keep the exported plan for
`make release`; the publisher verifies the frozen bytes and replays the
native evidence. A release without a plan does not trigger these VM steps.
Choose one or more of `baseline renderer gpu exhaustion`. Each phase keeps
its own scenario and cleanup budgets. Run sleep/wake, long soak, installer
Finder icon, upgrade and other affected cases separately. Selection success
never accepts the entire six-stage campaign.

For Windows prepare an unlocked disposable UTM ARM64 CI clone with a
working guest agent, its own private bridge route and a limited interactive
account. Run the following from the repository root to build the observer
against the installed UTM dictionary. Keep all helper paths outside Git.

```sh
mkdir -m 700 "$PRIVATE"
(cd "$PRIVATE" && sdp -fh --basename UTMScripting /Applications/UTM.app/Contents/Resources/UTM.sdef)
clang -O2 -fobjc-arc -framework Foundation -framework AppKit -framework ScriptingBridge \
  -I"$PRIVATE" tools/native_windows_bridge.m -o "$PRIVATE/observe"
shasum -a 256 "$PRIVATE/observe"
```

The host's temporary HTTP endpoint accepts only the pinned guest IP and a
single random batch path. Use an isolated network. Each executable runs
in a fresh directory and kill-on-close Job. The gate checks actual
foreground UI, keyboard readback, Send, completed offline trace, PNGs,
process exit and data removal. AMD64 runs under Windows emulation on ARM64.
Retire the owned disposable clone after collecting the receipts.

```sh
export NATIVE_PLAN="$PLAN"
make release-native VERSION="$VERSION" PLATFORM=macos
make release-native VERSION="$VERSION" PLATFORM=windows
```

The validation commands cannot publish. For a historical comparison only,
pass `SOURCE_DIR` pointing to the exact old checkout with its archives.
Set `rounds` to 30 for a stability run. Inspect the per-platform JSON,
raw case files and total time. For an unresolved request, preserve the
UUID's pending file and follow the [queue recovery procedure](NATIVE_TESTING_FAST_PATH.md)
before starting another batch. Use a fresh evidence path for changed inputs.

When authorized to publish, keep the same exported plan for
`make release VERSION="$VERSION"`. Each selected desktop platform runs
its gate or revalidates a matching completed receipt. Missing or changed
evidence blocks upload. The Go publisher receives the exact digests.
Existing pending issue gates, Mac installer acceptance, conflicting ledger
receipts and full release checks remain in force. Without a plan the
existing ledger workflow is unchanged.
