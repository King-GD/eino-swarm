# Project task acceptance

See the [observations and limitations](RESULTS.md) for measured task completion.

These measurements compare independently checked deliverables from real
engine processes. The [protocol](PROTOCOL.md) defines the arms, primary
endpoint and thresholds. [Interruption handling](INTEGRITY.md) specifies
which matched blocks to replay. The 30 tasks transfer issues from Git
history into bounded jobs. Three separate five-conversation tasks check
what an engine can carry across threads. The reserve contains 30 different
single-conversation tasks.

See the [topic guidance comparison](FOLLOWUP.md), [rejected reminder](EXCERPTS.md)
and [named-section check](SECTION.md) for the later candidates. Together
the three cohorts have 90 single-conversation tasks from distinct historical
commits, plus three independent five-conversation tasks. The last cohort is
compared only against the enabled baseline.

A repair starts with the parent of the historical fix. Hidden probes check
TypeScript exports and behavior in a restricted Node process. A probe pass
does not guarantee type correctness, UI integration or general correctness.
Other tasks use versioned project excerpts, paraphrased policies and new
inputs. Graders check the original inputs and the exact output decisions.
Use an incorrect workspace, change an input, add a file or miss a required
decision and the submission fails. Generated code must stay inside the
restricted probe runner. Answer text alone never proves success.

## Local checks

Use a full Git checkout with the referenced objects, macOS with
`/usr/bin/sandbox-exec`, Python 3.10+ and a Node version supporting type
stripping and the permission model. The measured environment used Python
3.15.2, Node 25.8.1 and Go 1.26.1 on Apple Silicon. The offline tests check
the original buggy modules, historical repairs, altered artifacts, missing
measurements, grading keys and statistical methods.

```sh
python3 -B -m unittest discover -s evals/memory/acceptance -p 'test_*.py'
```

## Real model study

This is opt-in, consumes real tokens and sends the selected repo excerpts,
tasks and interactions to the configured provider. Keep all runs, traces,
model outputs and project notes in a private directory outside the checkout.
The engine gets a temporary data directory, a loopback proxy, and a temporary
credential. Execution and web tools are disabled. No dashboard or desktop
app is used. The macOS test wrapper denies access to /Users and sibling
temporary directories. These restrictions apply to this study only.

Build the two revisions in independent checkouts with matching embedded
frontend bundles. In each one run `make frontend` followed by
`go build -buildvcs=false -o "$OUT/A" ./cmd/zwai` for 07dbf788 or use
`"$OUT/C"` for b4e7ecec. Set OUT to the same absolute, private, pre-created
directory. B uses A's binary. Record the revisions and verify SHA-256 hashes
before and after the trial. A version changed for confirmation must be
identified separately.

Run the following from the root of the checkout containing these scripts.
Use the configured provider ID in EVAL_PROVIDER. Freeze the reserve before
examining outcomes. Keep the route fixed. Check capacity before launching.
The main schedule consists of 297 attempts, up to 405 conversations.
The independent reserve adds 270 attempts. Matched replays cost extra.

```sh
DIR=evals/memory/acceptance
python3 -B "$DIR/replicate.py" freeze "$OUT/reserve"
python3 -B -u "$DIR/run.py" "$OUT/main" --provider "$EVAL_PROVIDER" --jobs 4
python3 -B "$DIR/audit.py" "$OUT/main"
python3 -B "$DIR/evidence.py" "$OUT/main"
python3 -B -u "$DIR/replicate.py" sensitivity "$OUT/rematch" --source "$OUT/main" --jobs 4
python3 -B "$DIR/audit.py" "$OUT/main" --replacement "$OUT/rematch"
python3 -B "$DIR/evidence.py" "$OUT/main" --replacement "$OUT/rematch"
```

`audit.py --partial` checks available receipts without writing a verdict.
To resume a cleanly drained primary run, use the same command with
`--resume`. Confirm cleanup of all started attempts first. The hard-coded
first twelve replay slots reproduce the interruption analysis of the
original study even if a new run starts at four jobs.

For an independent confirmation, use the locked set, state the candidate
and freeze its binary before starting. Keep primary and confirmation
estimates separate. If any confirmation attempts have interrupted receipts,
use the same sensitivity commands with the reserve as source, a fresh
replacement directory and the same candidate.

```sh
python3 -B -u "$DIR/replicate.py" reserve "$OUT/reserve" --source "$OUT/main" --jobs 4 --candidate "$OUT/C"
python3 -B "$DIR/audit.py" "$OUT/reserve"
python3 -B "$DIR/evidence.py" "$OUT/reserve"
```

## Interpreting the files

* `manifest.json` records the ordered attempts, model, task digest, harness
  and executable hashes. `tasks.json` contains the model-visible fixtures.
  Reference answers remain with the external evaluator. The reserve
  `lock.json` also pins the reporting prerequisites, including the original
  statistical analysis and audit scripts.
* `grading.json` contains the frozen scoring results and the integrity
  flags. `evidence.py` independently recalculates the panel from retained
  traces and compares its digest with the saved grades. The accounting
  supplement does not alter the pass rates, thresholds or replay schedule.
  A missing or divergent usage receipt prevents a conclusive cost verdict.
  Keep missing observations explicit. If a whole attempt lacks observed
  usage the audit stops and requires inspection.
* `accounting.json` and `measurements.csv` include known usage, timings,
  task-level flags, manager tool counts and review event counts. Costs
  include post-turn model calls. Task seconds end at the foreground
  outcome and exclude any background wait after that. A review event
  does not imply a note change or reliance on that note in a later turn.
  Check final validation claims separately against traces and tool receipts.
* `original_errors` preserves the frozen secondary decision counter.
  Five reserve fixtures have different counts of input and expected
  output keys. The supplemental `decision_errors` uses the count from
  the answer key for its cap and for missing artifacts. Each unexpected
  key also counts as an error up to that cap. `unshared_critical_rows`
  compares serious decision IDs with the paired arm even if both attempts
  failed. Whole-artifact hazards remain in the original critical flag.
