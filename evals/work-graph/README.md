# Work graph quality evaluation

The existing graph task eval measures task success, size and topology. This
benchmark measures the graph claims produced by two different engine builds.
Use the same benign, frozen conversational history, recorded tool results and
route for each pair. Use isolated SQLite and a fixture-only tool runtime. Never
execute operations described in a recorded conversation.

## Freeze and run

`synthetic-development.json` and `synthetic-holdout.json` contain separate
scenario families. `synthetic-freeze.sha256` records their pre-run bytes. The
synthetic holdout has 12 dialogues and exercises both ordinary graph writes
and explicit semantic enrichment. Keep the real dialogue oracle in a private
file and select previously unused conversation families. Preserve verbatim
source passages for paired input. Use only routes already authorized for the
chosen history.

The scorer's oracle format is `{ "version": 1, "cases": [...] }`. Each case
identifies a family, lane, split and source, plus chronological turns, gold
claims and forbidden assertions. A gold claim names its assertion kind, entity
identities, state, material qualifiers and exact supporting passage in a
designated source event. Make a separate judgement for the scope of the
claim, the source of its evidence and when it ceased to be current. Include
critical cases where a result failed or is still pending. Freeze these labels
before opening model output.

The freeze prepares a schedule and canonical runner input files without
making model requests. Run the schedule in the order prescribed, interleaving
baseline and candidate within each pair. Repeat the following development
comparison separately for the prompt and engineering ablations, each with the
same baseline, budget, routes and canonical inputs.

```sh
python3 tools/graph_quality_eval.py freeze \
  --split development --oracle evals/work-graph/synthetic-development.json \
  --route primary=PROVIDER/MODEL --route independent=PROVIDER2/MODEL2 \
  --baseline-binary BASELINE_RUNNER --candidate-binary CANDIDATE_RUNNER \
  --budget PRIVATE_BUDGET.json --out PRIVATE_NEW_FREEZE
```

Add `--semantic-route-effort primary=none` to set an explicit conversation
thinking level for semantic cases on one frozen route in both arms. Use
`none` to disable thinking, or choose `low`, `medium` or `high`. Repeat the
option for additional routes. The setting is part of `protocol_sha256`. The
scorer verifies both the conversation setting in `semantic_reasoning` and the
native `reasoning_effort` receipt of every measured request on that route and
lane. A missing or different wire effort also blocks a transport retry.
Ordinary cases and routes with no explicit setting use each build's default
behavior. Existing locks without this setting continue to work.

To compare graph quality at a fixed thinking level, verify both builds send
that level in their actual provider request. An older engine can save the
conversation setting while its graph action still uses a fixed auxiliary
level. Disclose the exact baseline source and any change needed to make it
honor the explicit setting before freezing a same-effort comparison.

Build the runner against each source snapshot, then execute the locked schedule.
Both builds use the same read-only fixture overlay without including it in the
product. The runner snapshots the authorized profile for the whole schedule and
disables configured task panels, MCP servers and provider tools during each
case. The version-2 protocol runs formal holdout pairs serially with
`--workers 1` and records each arm's start and finish. Development pair blocks
can run concurrently.

```sh
python3 tools/run_work_graph_quality.py build --checkout FROZEN_BASELINE --out BASELINE_RUNNER
python3 tools/run_work_graph_quality.py build --checkout FROZEN_CANDIDATE --out CANDIDATE_RUNNER
python3 tools/run_work_graph_quality.py run \
  --lock PRIVATE_NEW_FREEZE/lock.json --inputs PRIVATE_NEW_FREEZE/inputs.json \
  --profile AUTHORIZED_LOCAL_PROFILE --baseline BASELINE_RUNNER --candidate CANDIDATE_RUNNER \
  --out PRIVATE_NEW_OBSERVATIONS --workers 1
```

The optional loopback test checks the provider's actual Responses request
with a built runner and a local fixture instead of a live model.

```sh
ZWAI_GRAPH_QUALITY_LOOPBACK_RUNNER=CANDIDATE_RUNNER \
  python3 -m unittest tools.test_graph_quality_eval.GraphQualityReasoningLoopbackTest
```

For development ablations, build the frozen baseline with `--ablation prompt`
and the frozen candidate with `--ablation engineering`. The first variant adds
quality instructions to the original graph protocol. The second retains
the candidate's validation and chronology and uses concise contract
instructions. Pair each variant with the same baseline and keep the
ablation scores at development scope.

The budget JSON has positive `requests`, `input_tokens`, `output_tokens` and
`elapsed_ms` ceilings. The two executables use the same importer and capture the
full graph through the normal HTTP routes after the turn finishes. Supply only
`cases/CASE_ID.json` to the runner, using the exact file bytes. Do not add
answers to the model request or to files available to an ordinary evaluation
agent. `lock.json` contains exact model identities, executable and input
hashes, and the ordered run schedule. The default holdout requires 24
independent conversations including at least 12 real ones, both write paths,
two routes and three repetitions. `--diagnostic` permits an incomplete corpus
and always reports `not_proven`.

The runner writes a private `runs.jsonl` ledger. Each row has `case`,
`route`, `repeat`, `arm`, `status`, `input_sha256`, `binary_sha256`,
`budget_sha256`, `model_version`, `graph`, `usage`, `first_fact_ms` and
`elapsed_ms`. The overlay observes the model identifier and known reasoning
effort sent on each model HTTP request, along with its response status or
typed transport error. It reads `reasoning.effort` for Responses and
`reasoning_effort` for Chat Completions. Those receipts
contain no payloads, URLs or credentials. The model identifier pins the
selection on the recorded route. The observer passively reads numeric usage
from delivered JSON and SSE bytes, including Responses terminal usage. It
preserves explicit zero and leaves unread bytes for the existing consumer.
The evaluation overlay opts streaming Chat Completions into standard usage
frames through `stream_options.include_usage` for both arms and records the
option in the receipt. Responses and nonstreaming requests use their original
wire bodies.
Complete wire counts take precedence per token component. Durable counts
can fill a missing component when durable call receipts and successful HTTP
receipts account for the same requests. Other gaps stay unknown. `graph` is the complete
Work records API snapshot. `event_sequences`,
`event_texts` and `event_identities` map original fixture event handles to their
observed sequence, exact text and task/turn identifiers. An ordinary writing
turn must map the actual tool-result sequence. A timeout or parser failure
caused by the product is a `quality_failure` with the observed graph when
available. The runner allows one extra pair when an initial arm ends with only
verified HTTP 429 or a typed connection failure before the response, and the
other initial arm is successful or has equivalent transport evidence. It runs
both arms again in the frozen order, writes numbered `attempt` values and
preserves all four receipts. An unresolved transport or accounting failure
blocks certification. The report includes usage across all observed attempts.

To stop a formal holdout when its zero-new-product-failure gate has already
failed, pass `--stop-on-product-regression` to `freeze`. The runner stops after
the first complete initial pair with a successful baseline and a terminal
candidate product failure. It writes the partial ledger and a private
`stop-receipt.json` with hashes of the pair's two observations. An optional
stop applies only to this gate. Transport-only failures use the retry rule.

## Score and check

```sh
python3 tools/graph_quality_eval.py evaluate \
  --oracle evals/work-graph/synthetic-holdout.json --oracle PRIVATE_REAL_ORACLE.json \
  --lock PRIVATE_NEW_FREEZE/lock.json --runs PRIVATE_LEDGER.jsonl \
  --review-map PRIVATE_REVIEW/private-map.json --review REVIEWER_1.json --review REVIEWER_2.json \
  --out PRIVATE_NEW_REPORT.json
```

Use `review-packet` with the same oracle, lock and ledger to generate a private
mapping and a separate `reviewer-packet.json` without version or model labels.
Each independent reviewer returns a version-1 JSON file with
`protocol_sha256`, a distinct `reviewer` identity and an `observations` array.
Each observation has `blind_id` and `matches` entries of the form
`{"gold":"GOLD_ID","assertion":0}`. Review equivalence, direction, state,
qualifiers and whether the exact passage supports the assertion. Freeze
permitted inverse predicates in `inverse_relations` only when swapping the
graph endpoints preserves the same proposition. Submit an
empty list for an observation with no supported assertion. The scorer requires
agreement for real holdout observations and independently verifies identity,
state and the precise evidence against the pinned corpus. An unreviewed
literal score remains useful for diagnostics.

Precision and recall give one credit per gold assertion and one per observed
matching assertion. Extra or duplicate active assertions count as false
positives. Omitted gold assertions count as false negatives. Scope markers and
synthetic membership edges do not count as facts. An exact legacy event
reference may receive the same credit as a span when the event supports the
assertion. Token usage and latency are observed separately. `first_fact_ms`
is the runner's first visible citation-bearing finding, which still needs
source review before it can be called semantically correct.

Use `python3 -m unittest tools/test_graph_quality_eval.py` for offline checks.
Use `python3 tools/run_work_graph_quality.py test-transport --checkout .`
to verify the shared observer against canned loopback JSON and SSE transports.
The strict gate requires a five-point increase in macro grounded F1 on each
route, a dialogue-cluster paired 95% interval with positive lower bound,
recall within three points, and no new critical errors or terminal product
failures. It also guards against either lane falling behind overall.
Record diagnostics and incomplete experiments even when the gate does not
pass. Neither frozen mock outputs nor an improvement on the synthetic subset
alone qualifies as evidence for production adoption.
