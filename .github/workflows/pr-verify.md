# `pr-verify.yml`

Pull-request verification for this repository. It runs on pull requests whose
target branch is `main` (opened, synchronize, reopened, ready_for_review, or
edited), on `workflow_dispatch` with or without a pull request number, and on
every push to `main`. Drafts still verify on their own `pull_request` events
and when marked ready for review, while the `push:main` dispatcher skips drafts
to avoid runner contention when `main` moves. Candidate test jobs use read-only tokens. **Sync gate** (which has no checkout and executes no PR code)
optionally receives `CI_DISPATCH_TOKEN` to trigger `sync-upstream.yml` on
`King-GD/eino-swarm-ci` when a receipt is stale.

An `edited` event runs only when the base changed; an edit that leaves the base
alone is skipped, uses its own unique concurrency group (so it cannot displace
a queued or running real run), and does not cancel one. Skipped scope and gate
jobs on metadata-only edits have distinct names to preserve the real quality
results on the same commit. PR rechecks dispatched on main include the PR
number in both check names. PR events and manual rechecks use separate
per-PR groups. Each main push and full manual run
keeps its own quality checks. Only the dispatch job supersedes an older
dispatcher when main moves again.

Candidate test jobs inherit read-only cache access (`cache-mode: read` at the
workflow level). A dispatcher run tests a pull-request merge while executing on
the default branch, where a saved cache would be shared with every `main`
build; scoped read-only cache tokens keep restores working and skip saves so a
candidate can never poison a shared cache. Only the trusted `push:main`
cache-warmer jobs (`warm-cache-linux` and `warm-cache-macos`), which check out
`main` itself and execute no PR code, override `cache-mode: write` to populate
the default-branch caches that PR runs restore.

The original PR verification jobs depend on the read-only **Sync gate**. It has no
checkout: it resolves the live pull request and the newest upstream-sync run
over the public REST API, verifies the receipt, and then fetches
`refs/pull/N/merge` into a bare scratch repository to verify the synthesized
merge commit's parents. The separate fork quality checks described below
preserve the upstream event checks even during sync outages.

## The sync gate

The fork `main` must be a verified mirror of upstream. The gate:

1. Resolves the live pull request with `GET /pulls/{number}` and requires it to
   be open and based on `main`, with a valid head and merge SHA. A missing merge
   SHA (GitHub has not computed the test merge yet) is retried for a bounded
   time.
2. Reads the newest `sync-upstream.yml` workflow run on branch `main` of the
   control repository (`King-GD/eino-swarm-ci`). Only that run and its latest
   attempt are authoritative. A queued or in-progress run is awaited for a
   bounded interval; `failure`, `cancelled` or any other non-success conclusion
   rejects, names the failing jobs when the API reports them, and links the
   run. A previous unrelated PR's status is never consulted.
3. Reads the jobs of that run's exact attempt
   (`/actions/runs/{id}/attempts/{n}/jobs`), requires exactly one `sync-main`
   job in that attempt to have succeeded, and exactly one success job named
   `sync-receipt <origin SHA> <upstream SHA>`. A missing, duplicate, malformed
   or unsuccessful job rejects.
4. Confirms the live fork `main` equals the receipt's origin SHA, and the live
   upstream `main` (`LubyRuffy/eino-swarm`) equals the receipt's upstream SHA.
   When a completed success receipt is stale and `CI_DISPATCH_TOKEN` is set, the
   gate dispatches `sync-upstream.yml` once on the control repository and awaits
   the new run inside its existing retry budget before re-verifying the live
   refs; without the token (or if the refreshed receipt still mismatches), a
   stale or moved reference rejects.
5. Fetches `refs/pull/N/merge` anonymously into a bare scratch repository,
   requires the fetched commit to be the live merge SHA, and requires its two
   parents to be `[live base main, head]` in that order. The pull request
   object's cached base SHA is not trusted; the live branch reference is.
   After the merge commit is verified, and immediately before the result is
   published, it re-reads the control workflow and requires the same run ID
   and attempt to still be the newest completed success; a superseding run or
   attempt — even a failed one — invalidates the receipt and rejects.

The gate uses the job's read-only token for this repository and falls back to
anonymous public reads for the control and upstream repositories; a scoped
token cannot read them. Freshness reads send `Cache-Control: no-cache`, so an
intermediary cannot answer for the live refs or the newest run. Transient HTTP
5xx/429 responses and rate limits are retried for a bounded interval (eight
minutes inside a 20-minute job). Every
failure prints `::error` and the sync run URL and writes the same link and
reason to the step summary. A successful gate writes the repository, pull
request number, base/head/merge SHAs, and sync run to the summary and exposes
`pr`, `base_sha`, `head_sha` and `merge_sha` as job outputs.

## Test target

Both PR verification paths test the synthesized merge commit:

- Each original verification job checks out `refs/pull/${{ needs.gate.outputs.pr }}/merge` and
  then asserts `git rev-parse HEAD` equals the gate's `merge_sha`. If the merge
  ref moved between the gate and the checkout, the job fails instead of testing
  a different SHA.
- A `workflow_dispatch` run verifies any supplied `base`/`head`/`merge` inputs
  against the live pull request; a mismatch is an obsolete candidate and
  rejects. A `pull_request` run likewise requires its event merge
  (`github.sha`) to still be the live merge. The manual path exists for
  re-checking an open pull request by number; the dispatch inputs are not a
  test target.

## Fork quality checks

The `scope`, `go`, `clients`, `models`, `tools` and `quality` jobs carry the
checks from `.github/workflows/quality.yml`. They have read-only access and no
deploy key or dispatch token. A successful **Fork quality gate** cannot certify
sync or replace **Sync gate**.

| Event | Quality target and selection |
|---|---|
| PR | Event merge SHA against its first parent, even if sync is unavailable |
| Push to main | Pushed SHA against the pre-push SHA |
| Manual with PR number | Verified merge SHA against its first parent, only after successful sync verification |
| Manual without PR number | Full quality suite on the selected revision |

The scope step verifies HEAD and passes its exact SHA to all four
test jobs. Its Python adapter treats `pr-verify.yml` and `pr-verify.md` as
workflow infrastructure and selects Go and tooling for `go-race.py`. It runs
the upstream inventory audit before selecting checks. The `tools` job and the
`Documentation and Python tools` job apply the same in-process `fork_scope`
adapter before invoking `unittest.main`. Running the upstream script or unit
tests directly without this adapter still reports the two fork files.

## Reviewed upstream Quality

```
Quality SHA-256: 79177e3bb323f7e789966e74d4e405d4a0e8b4cee285b828ba8de7accf845e29
Quality revision: b40085bccd012ac3c3e06ea7a3e78c83bbabc08b
```

Every King main push compares `quality.yml` with this reviewed digest. On
mismatch the independent `quality-drift` job proposes only these two lines on
a branch named for the old and new digests. It links any existing PR (including closed PRs) or retries
creation from the existing branch, preserving manual edits. The summary links
the comparison and manual PR form. The scope gate still fails on drift.
Changes to this document select the same checks as workflow edits.

If Actions cannot create pull requests, configure `QUALITY_PR_TOKEN` for this
repository with pull request write and contents read access. Only the trusted
main job uses it for `gh`. Branch creation uses the job's contents token.
Review the linked workflow changes, port affected jobs, and verify a PR run
and a full manual run before merging. Never merge a digest bump unreviewed.

For initial cutover, verify **Fork quality scope** and **Fork quality gate**
on the migration PR. Its standalone Quality audit will report the two fork
files once the Python edits are removed. Check branch rules first. If the old
gate is required, stage the workflow separately and migrate the required check
before restoring the Python files. Otherwise keep the standalone workflow
enabled until the replacement runs on the default branch. Disable only the
fork's standalone Quality workflow. Re-enable it before rolling back.

## Push dispatcher and cache warmers

`push:main` runs **Revalidate open main PRs** along with the trusted
**Warm main cache (Linux)** and **Warm main cache (macOS)** jobs. All three
execute trusted workflow code from the pushed `main` commit, never check out
candidate PR code, and never evaluate a template expression from a pull
request.

The two cache-warmer jobs override `cache-mode: write` to seed the
default-branch Go module/build caches (including `-race` compilation), npm
caches (`frontend` and `mobile`), Playwright Chromium binary, and the pinned
`tla2tools.jar` so read-only PR jobs start warm.

With its own `actions: write` token, the dispatcher:

1. Lists open pull requests with `base=main` and re-reads each one until its
   test merge is built on the live `main` read at start: the merge SHA must
   exist and `GET /git/commits/{merge}` must report parents exactly
   `[live_main, head]` (bounded five-second retries). The pull object's
   `base.sha` is not admission; it can lag a base push. Draft pull requests are
   skipped (they still run on `pull_request` and `ready_for_review`). A known
   conflict (`mergeable: false`) is reported and skipped, and a missing or
   noncurrent candidate is retried, then reported with a `::warning` and left
   to the next push or pull-request event.
2. Reads this workflow's queued/in-progress runs and skips a pull request whose
   exact merge candidate already has an active run (the run name is
   `PR #<number> <merge>`).
3. Dispatches `pr-verify.yml` on `main` with `pr`, `base`, `head` and `merge`
   inputs, then records queued and skipped counts in the step summary.

The dispatcher cannot write a commit status or check run; the dispatched run
records its candidate in its summary. Its own execution is serialized in the
`pr-verify-dispatch` concurrency group.

## Jobs

| job | what it runs |
|---|---|
| Sync gate | Read-only preflight for the original PR jobs and PR redispatches. |
| Fork quality gate | Requires a successful path audit and all checks selected by scope. |
| Phone bundle | `cd mobile && npm ci`, `npm run build`, `npm test`. Asserts `frontend/node_modules` is absent before and after, so the phone bundle must pass with no PC install on the runner. |
| PC/Web checks | `cd frontend && npm ci`, `npm run lint`, `make frontend`, `npm test`. The production bundle is built before the unit tests so a bundle failure reports on its own. |
| PC/Web offline E2E (1/4–4/4) | Four Linux shards running every spec under `frontend/e2e/` except `e2e/conversation.spec.ts`: `npm ci`, `make frontend`, `CGO_ENABLED=0 GOFLAGS=-tags=server go build -o "$RUNNER_TEMP/zwai" ./cmd/zwai`, `npx playwright install --with-deps chromium`, Linux sans-serif + CJK fontconfig (`DejaVu Sans` + `Noto Sans CJK SC`), `npm run e2e -- --shard=N/4 <specs>`. |
| PC/Web offline E2E (conversation) | `macos-15-intel` job running `npm run e2e -- e2e/conversation.spec.ts` (~4 min). Together with the 4 Linux shards, 100% of the default offline E2E suite runs unfiltered; no spec is skipped or narrowed. |
| Go formatting | `make fmt-check` on Linux so formatting regressions report in seconds without using a macOS slot. |
| Go race tests | Nine lanes: seven on Linux (`engine-1`–`engine-4` splitting `internal/engine`, `store` owning `internal/store` + `internal/backup`, `server` owning `internal/server`, `rest` owning every other cross-platform package) and two parallel `macos-15` lanes (`darwin-cli` running `cmd/zwai` prewarm + `cmd/zwai` race tests; `darwin-pkg` running untagged `make vet`, `go build ./...`, `frontend`, `internal/desktop`, `internal/desktop/pack`, `internal/update`, `internal/lease`, plus every automatically discovered darwin-only test in `internal/engine` and the macOS-only update HTTP test in `internal/server`). |
| Model checks (TLC 1/3–3/3) | Three `ubuntu-24.04` shards splitting `tools/model_check.py --list` deterministically with completeness verification and the pinned `tla2tools.jar` SHA-256 check. Every case runs; no case is skipped or allowed to fail. |
| Documentation and Python tools | `tools/docs_check.py` and the `tools` `unittest` suite on `macos-15` (applying the in-process `fork_scope` adapter). |

The upstream merge-tree job of the old `ci/verify` workflow is removed: the
sync gate replaces it, and the fork no longer merges upstream inside a PR.

## Runners

| image | jobs | why |
|---|---|---|
| `macos-15` | Go race tests (`darwin-cli`, `darwin-pkg`), Documentation and Python tools, Warm main cache (macOS ARM64) | Uses Apple Silicon `macos-15` for 2–3× faster Go compilation, `top` sampling stability in `cmd/zwai`, and `libc.sysctl` / linker ad-hoc codesign regressions in `make docs-check`. |
| `macos-15-intel` | PC/Web offline E2E (`conversation`), Warm main cache (macOS Intel) | Matches the baseline `macos-15-intel` runner for `e2e/conversation.spec.ts` post-turn scroll timing. Combined with the three `macos-15` jobs, each PR uses 4 macOS runners (under the 5-slot macOS cap). |
| `ubuntu-latest` | Sync gate, Revalidate open main PRs, Warm main cache (Linux), Phone bundle, PC/Web checks, PC/Web offline E2E (1/4–4/4), Go formatting, Go race tests (`engine-1`–`engine-4`, `store`, `server`, `rest`) | Cross-platform packages do not link Wails/GTK and run 2–3× faster without macOS `F_FULLFSYNC` overhead or runner queueing. E2E macOS titlebar specs (`render-probe-cover.spec.ts`, `shell.spec.ts`) explicitly mock `navigator.platform` in Chromium, so sharding offline E2E across 4 Linux runners keeps full coverage while cutting E2E wall-clock time from ~42 minutes to under 10 minutes. |
| `ubuntu-24.04` | Model checks (TLC 1/3–3/3) | Java 21 (Temurin) and Python 3 run sharded slices of `tools/model_check.py`; the tool verifies the pinned `tla2tools.jar` SHA-256 itself. |

Only the offline E2E shards (and the Linux cache warmer's server build) set
`CGO_ENABLED=0 GOFLAGS=-tags=server`, which selects the headless pure-Go server
entry without Linux GTK/WebKit CGo dependencies; Playwright's web server
inherits both variables, and each shard compiles `./cmd/zwai` before Playwright
starts so the suite's 180-second web-server start budget is not spent on a cold
build. The `darwin` Go lane deliberately runs the untagged macOS build for
`make vet`, `go build ./...`, and macOS-specific race tests.

The phone, frontend, E2E, `rest`, and `darwin` Go jobs use Node 24, matching
both lockfiles. Go jobs and `docs` read the Go toolchain version from `go.mod`.

## Go race jobs

| lane | runner | work |
|---|---|---|
| `engine-1`–`engine-4` | `ubuntu-latest` | Four-way alternating split of the sorted `internal/engine` test inventory. |
| `store` | `ubuntu-latest` | `internal/store` and `internal/backup`. |
| `server` | `ubuntu-latest` | `internal/server` (skipping only `TestUntaggedBuildDoesNotOfferAnUpdate`, which runs on `darwin-pkg`). |
| `rest` | `ubuntu-latest` | Every other cross-platform package returned by `go list ./...`. |
| `darwin-cli` | `macos-15` | `cmd/zwai` race prewarm and `cmd/zwai` race tests. |
| `darwin-pkg` | `macos-15` | Untagged `make vet`, `go build ./...`, `frontend`, `internal/desktop`, `internal/desktop/pack`, `internal/update`, `internal/lease`, every darwin-only `//go:build darwin` test discovered in `internal/engine`, and `TestUntaggedBuildDoesNotOfferAnUpdate` in `internal/server`. |

The engine inventory comes from `go test -race -cover -list '^(Test|Fuzz|Example)'`.
The exact-name filters include each assigned test, its subtests, fuzz seeds, and
examples. Each engine lane starts a separate package process. On `darwin`, the
driver compares `go list` test files between macOS and `GOOS=linux` to discover
darwin-only `internal/engine` tests automatically and verifies every one against
`go test -list` and the `-json` run stream.

Every lane keeps `-race -cover -timeout 25m` and adds `-count=1` to run the
tests even when Go has cached a result. The driver preserves Go's failure status.
For a successful Go command, the driver requires one terminal result per planned
package and, for filtered suites, one start and one terminal result per planned
top-level case. Missing, extra, or duplicate results fail the lane. Expected
skips remain visible.

The driver is read-only CI code, not candidate content. It comes from a sibling
checkout of the gate's verified base SHA (live `main`) whenever that base
driver reports `--supports-lane <lane>` for the requested lane. Only when the
base has no driver yet or lacks a newly added lane (a bootstrap or lane
migration pull request) does the secretless race job fall back to the workflow
revision and print a warning. The working directory remains the clean candidate
checkout at the verified merge SHA.

Each lane uploads its plan, raw Go JSON, stderr, and coverage profile for seven
days as `go-race-<lane>-pr-<number>-<attempt>`. Engine coverage is partial per
lane. Combine the profiles from `engine-1`, `engine-2`, `engine-3`, and `darwin`
for the same commit to compute combined engine coverage.

The `darwin` lane's warm-up runs `go build -race -trimpath` from `cmd/zwai`,
matching the nested test fixture's build flags, so the lane's own subprocess
builds start from a warm within-run GOCACHE. A warm-up failure is logged and the
test suite still runs. Cross-run caches remain restore-only on every PR job
(`cache-mode: read`), consuming caches populated exclusively by the trusted
`push:main` warmers.

## Reading a failure

The job groups are independent, so one red result does not suppress the others'
results: a failing formatting check never blocks a race lane, and the six race
lanes, four E2E shards, and three TLC shards all run with `fail-fast: false` so
a red shard/lane cannot cancel its siblings. Job logs are ordinary; each race
lane prints package completion times and failure output, and keeps the full JSON
stream in its artifact. When an offline E2E shard fails, the run also keeps
`frontend/test-results/` (traces and error context) as the
`e2e-evidence-shard-<n>-…` artifact; inspect a trace with
`cd frontend && npx playwright show-trace <file>`. A failed TLC shard keeps
every failing case's `tlc.out` and `case.cfg` as the
`model-check-evidence-shard-<n>-…` artifact; the per-case state graphs and
copied modules stay out of it.

A failed Sync gate prints the reason and, when the sync repository is involved,
the exact `actions/runs/…` URL. Common results: the newest sync run failed or
was cancelled (open its link; the message names the failing jobs when GitHub
reports them), it is still queued past the retry budget, its receipt is
missing/duplicated/malformed, a newer run superseded the receipt while it was
validated, the live base or upstream moved after the receipt, the pull request
is not open/on `main`, or the merge ref did not match the live merge/parents.
Re-run the sync workflow manually and then re-run the PR check; do not weaken
the gate.

A race lane that reports `::error title=go-race <lane> verification::…` did not
run the tests it planned, even if Go itself exited 0. Open its
`go-race-<lane>-…` artifact and compare `plan.json` with the `run`/`pass` events
in `go-test-json.log`; the annotation names the missing or extra package or
test. A lane that exhausts the 25-minute package timeout reports Go's own panic
and keeps everything it produced up to that point.

## Fork-only CI and the sync allowlist

This workflow, its Go race driver and this document are fork-only paths:

```
.github/ci/go-race.py
.github/workflows/pr-verify.md
.github/workflows/pr-verify.yml
```

The synchronization repository (`King-GD/eino-swarm-ci`) carries that exact list
in its `allowlist.txt`; a sync refuses any candidate tree that differs from
upstream in any other path. Keep fork-only CI documentation in this file rather
than editing upstream-owned `CHANGELOG.md` or `docs/TESTING.md`: a fork-only
edit outside the allowlist would block the mirror, and adding it to the
allowlist would diverge forever and eventually conflict.

PR #46 moves the fork-specific rules from #45 into the workflow. Both Python
files and the product changelog follow upstream. Sync can issue a new receipt
only after the out-of-allowlist edits have left the fork's `main`.

Deployment order matters for the first change:

1. Deploy and run the sync workflow first (its own repository documents the
   prerequisites) and confirm a `sync-receipt <origin> <upstream>` job on its
   newest run. That receipt covers the pre-CI fork `main`.
2. Land the driver, this document and the workflow together. On that bootstrap
   pull request the race job uses the workflow revision because the base has no
   driver yet; the Sync gate is inline in the workflow, so it needs no base
   file and accepts the step-1 receipt.
3. Merging advances fork `main` past the receipt origin, so gates stay red
   until the next sync run pins the new (CI-bearing) main; expect the first
   receipt for that main only after landing CI. Run the sync workflow again and
   re-run or re-dispatch open PR checks. Afterwards every later pull request
   uses the trusted base driver and the same gate.

A gated-failure canary must use a temporary control branch in the sync
repository with a real failing `sync-main`, and a temporary product pull request
that changes only `CONTROL_BRANCH` in this workflow to that branch. The
expected result is a red Sync gate with the canary run link and all ten checks
skipped. Change the constant back before merging; the production default is
`main`.

## Running the same checks locally

On a Linux machine the local Go lines need `libgtk-4-dev libwebkitgtk-6.0-dev
libx11-dev` from `apt-get`; CI runs the Go jobs on macOS, where the system
libraries are enough. The model checks run exactly the same script as the job,
with `--fetch --out "$RUNNER_TEMP/model-check"` there so a failed case keeps its
`tlc.out` and `case.cfg`.

```bash
make fmt-check vet test-go docs-check
(cd frontend && npm ci && npm run lint)
make frontend
(cd frontend && npm test)
GOFLAGS=-tags=server go build -o "$TMPDIR/zwai" ./cmd/zwai
(cd frontend && npx playwright install chromium && GOFLAGS=-tags=server npm run e2e)
(cd mobile && npm ci && npm run build && npm test)
make model-check
python3 .github/ci/go-race.py engine-1 "$TMPDIR/go-race-engine-1"
python3 .github/ci/go-race.py darwin-cli "$TMPDIR/go-race-darwin-cli"
python3 .github/ci/go-race.py darwin-pkg "$TMPDIR/go-race-darwin-pkg"
```

`actionlint` 1.7.12 predates the documented `cache-mode` key, so ignore exactly
that diagnostic and nothing else:

```bash
actionlint -ignore 'unexpected key "cache-mode" for "(workflow|job)" section' .github/workflows/pr-verify.yml
```

Not part of this workflow, because each needs a toolchain the hosted runners do
not have: `make native-smoke` (a macOS guest), the Xcode and Gradle phone suites,
and `make release-check` / `make release`. They run from their own documented
entry points.
