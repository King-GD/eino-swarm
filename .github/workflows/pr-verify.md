# `pr-verify.yml`

Pull-request verification for this repository. It runs on pull requests whose
target branch is `main` (opened, synchronize, reopened, or edited), on an
explicit `workflow_dispatch` with a pull request number, and on every push to
`main`. Drafts are eligible. The token is read-only (`contents: read`) and no
job receives a secret.

An `edited` event runs only when the base changed; an edit that leaves the base
alone is skipped, uses its own unique concurrency group (so it cannot displace
a queued or running real run), and does not cancel one. Real runs are grouped
per pull request, and a newer candidate supersedes an older one. A push to
`main` uses a separate serialized group so the dispatcher below cannot cancel
itself.

Job caches are read-only (`cache-mode: read`). A dispatcher run tests a
pull-request merge while executing on the default branch, where a saved cache
would be shared with every main build; scoped read-only cache tokens keep
restores working and skip saves.

Every job is gated by the single read-only **Sync gate** job. It has no
checkout: it resolves the live pull request and the newest upstream-sync run
over the public REST API, verifies the receipt, and then fetches
`refs/pull/N/merge` into a bare scratch repository to verify the synthesized
merge commit's parents. The ten checks below use `needs: gate` and test that
merge commit.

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
   A stale or moved reference rejects.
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

Both trigger paths test the synthesized merge commit, never a bare head or the
dispatch's `github.sha`:

- Each test job checks out `refs/pull/${{ needs.gate.outputs.pr }}/merge` and
  then asserts `git rev-parse HEAD` equals the gate's `merge_sha`. If the merge
  ref moved between the gate and the checkout, the job fails instead of testing
  a different SHA.
- A `workflow_dispatch` run verifies any supplied `base`/`head`/`merge` inputs
  against the live pull request; a mismatch is an obsolete candidate and
  rejects. A `pull_request` run likewise requires its event merge
  (`github.sha`) to still be the live merge. The manual path exists for
  re-checking an open pull request by number; the dispatch inputs are not a
  test target.

## Push dispatcher

`push:main` runs only the **Revalidate open main PRs** job. It executes trusted
workflow code from the pushed `main` commit, never checks out candidate code,
and never runs a template expression from a pull request. With its own
`actions: write` token it:

1. Lists open pull requests with `base=main` and re-reads each one until its
   test merge is built on the live `main` read at start: the merge SHA must
   exist and `GET /git/commits/{merge}` must report parents exactly
   `[live_main, head]` (bounded five-second retries). The pull object's
   `base.sha` is not admission; it can lag a base push. A known conflict
   (`mergeable: false`) is reported and skipped, and a missing or noncurrent
   candidate is retried, then reported with a `::warning` and left to the next
   push or pull-request event.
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
| Sync gate | The read-only preflight above. Every other job depends on it. |
| Phone bundle | `cd mobile && npm ci`, `npm run build`, `npm test`. Asserts `frontend/node_modules` is absent before and after, so the phone bundle must pass with no PC install on the runner. |
| PC/Web checks | `cd frontend && npm ci`, `npm run lint`, `make frontend`, `npm test`. The production bundle is built before the unit tests so a bundle failure reports on its own. |
| PC/Web offline E2E | A separate checkout: `npm ci`, `make frontend`, `go build -o "$RUNNER_TEMP/zwai" ./cmd/zwai`, `npx playwright install chromium`, `npm run e2e`. The complete default suite runs unfiltered; no spec is skipped or narrowed. |
| Go static and build checks | `make fmt-check`, `make vet`, `go build ./...`. |
| Go race tests | Four lanes on one image. `engine-a`/`engine-b` split `internal/engine` by its own test inventory; `cli` owns `cmd/zwai`; `rest` owns every other package. Each lane records Go's JSON output and its coverage profile. The `cli` lane prewarms the test fixture's race build. |
| Model checks (TLC) | `python3 -u tools/model_check.py --fetch --out "$RUNNER_TEMP/model-check"`: every case the tool lists, with its pinned `tla2tools.jar` SHA-256 check. No case filter, skip or allowed failure. |
| Documentation and Python tools | `make docs-check`. |

The upstream merge-tree job of the old `ci/verify` workflow is removed: the
sync gate replaces it, and the fork no longer merges upstream inside a PR.

## Runners

| image | jobs | why |
|---|---|---|
| `macos-15-intel` | Go static and build checks, Go race tests | The suite asserts the project's own desktop command set, macOS update/error behavior and lockfile timing, so it runs the untagged macOS build on the image that supplies the native libraries. Node 24 is installed for the frontend entry's toolchain, and every race lane keeps the existing 25-minute package timeout and 60-minute job timeout. |
| `macos-15-intel` | PC/Web offline E2E | The suite asserts a macOS settings titlebar (`render-probe-cover.spec.ts`) that the baseline asserts under the same platform condition, so Linux Chromium cannot satisfy it. The macOS image supplies the native libraries and installs only Chromium. The Intel image also has capacity while macOS ARM is short, and the full E2E suite runs there unchanged. |
| `macos-15` | Documentation and Python tools | `make docs-check` has two tool regressions that read macOS process-identity symbols (`libc.sysctl`, and `/proc/1/exe` being refused). On this ARM64 image the linker ad-hoc signs the test's own freshly built fixtures, which the real-code-signature assertion checks. The job also installs `go` on PATH for the real-writer compile test, and runs the full tool suite unchanged. |
| `ubuntu-latest` | Sync gate, Revalidate open main PRs, Phone bundle, PC/Web checks | These jobs link no native shell package. The gate needs only Python 3 and git. |
| `ubuntu-24.04` | Model checks (TLC) | Java 21 (Temurin) and Python 3 run `tools/model_check.py`; the tool fetches and SHA-256-checks the pinned `tla2tools.jar` itself, so no other action downloads it. |

Only the offline E2E job sets `GOFLAGS=-tags=server`, which selects the
headless server entry; Playwright's web server inherits it, and the job compiles
`./cmd/zwai` before Playwright starts so the suite's 180-second web-server start
budget is not spent on a cold build. The Go jobs deliberately run the untagged
build: the desktop command dispatch, the macOS update error and the lockfile
timing regressions describe the project's own desktop build, not the server
variant. macOS supplies the native libraries, so neither job installs Linux
packages; the E2E job installs only Chromium.

The phone, frontend and Go jobs use Node 24, the version checked against both
lockfiles; the Go jobs cache against `frontend/package-lock.json` for the
frontend entry's toolchain. The Go jobs and the docs job read the version from
`go.mod`; the docs job also needs Python 3 from the image and `go` on PATH for
the real-writer compile test.

## Go race jobs

| lane | work |
|---|---|
| `engine-a`, `engine-b` | Split the sorted `internal/engine` inventory by alternating positions. |
| `cli` | All tests in `cmd/zwai`. |
| `rest` | All other packages returned by `go list ./...`. |

The engine inventory comes from `go test -race -cover -list '^(Test|Fuzz|Example)'`.
The exact-name filters include each assigned test, its subtests, fuzz seeds, and
examples. The first split balances test counts because the old job did not record
individual durations. Each engine lane starts a separate package process.

Every lane keeps `-race -cover -timeout 25m` and adds `-count=1` to run the
tests even when Go has cached a result. The driver preserves Go's failure status.
For a successful Go command, the driver requires one terminal result per planned
package and, for engine, one start and one terminal result per planned top-level
case. Missing, extra, or duplicate results fail the lane. Expected skips remain
visible.

The driver is read-only CI code, not candidate content. It comes from a sibling
checkout of the gate's verified base SHA (live `main`) for every event type.
Only when that revision has no driver yet — the single bootstrap pull request
that first adds this workflow — does the secretless race job fall back to the
workflow revision and print a warning. The working directory remains the clean
candidate checkout at the verified merge SHA.

Each lane uploads its plan, raw Go JSON, stderr, and coverage profile for seven
days as `go-race-<lane>-pr-<number>-<attempt>`. Engine coverage is partial per
lane. Use the blocks from both profiles for the same commit to compute combined
coverage.

The CLI warm-up runs `go build -race -trimpath` from `cmd/zwai`, matching the
nested test fixture's build flags, so the lane's own subprocess builds start
from a warm within-run GOCACHE. A warm-up failure is logged and the test suite
still runs. Cross-run caches are restore-only: `cache-mode: read` lets
`setup-go` restore a matching cache but skips every save, so a dispatched
candidate can never write a default-branch cache that main later reuses.

## Reading a failure

The job groups are independent, so one red result does not suppress the others'
results: a failing static check never blocks a race lane, and the four race
lanes run with `fail-fast: false` so a red lane cannot cancel its siblings. Job
logs are ordinary; each race lane prints package completion times and failure
output, and keeps the full JSON stream in its artifact. When the offline E2E
suite fails, the run also keeps `frontend/test-results/` (traces and error
context) as the `e2e-evidence-…` artifact; inspect a trace with
`cd frontend && npx playwright show-trace <file>`. A failed TLC run keeps every
failing case's `tlc.out` and `case.cfg` as the `model-check-evidence-…`
artifact; the per-case state graphs and copied modules stay out of it.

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
python3 .github/ci/go-race.py engine-a "$TMPDIR/go-race-engine-a"
```

`actionlint` 1.7.12 predates the documented workflow-level `cache-mode` key, so
ignore exactly that diagnostic and nothing else:

```bash
actionlint -ignore 'unexpected key "cache-mode" for "workflow" section' .github/workflows/pr-verify.yml
```

Not part of this workflow, because each needs a toolchain the hosted runners do
not have: `make native-smoke` (a macOS guest), the Xcode and Gradle phone suites,
and `make release-check` / `make release`. They run from their own documented
entry points.
