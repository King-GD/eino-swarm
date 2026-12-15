# Evidence across note revisions

Baseline `07dbf7882a4fdbaa15a50f895892692d61b070d3`. Freeze cases before comparing implementations.
Use project-scoped accepted review changes through event 3046287 with
resolvable original events. Match consecutive edits by exact before/after
content. Keep rejected, ambiguous and incomplete cases separate. No private
text, locators or user data go into this repository. Preserve historical
ordering and distinguish synthetic perturbations from observed outcomes.

1. Replay committed changes in fresh temporary stores. Compare unchanged
   final Markdown, stable identity across replacements and recoverable original
   event locators by revision after reopen. Repeated citations should resolve
   once. Count any false attribution or lost condition as a failure. Measure
   sidecar cost and extra model calls.
2. Replay older evidence against later revisions of the same note. Compare
   destructive rollback refusals and false refusals on the original forward
   stream. Include removals, intact extensions and same-event corrections.
   A reverse-order proposal is an injected fault, not a historical failure.
3. Request the live sources of a note through the project tool. Measure
   current vs superseded locators and check missing, foreign and stale sources
   separately. Model conclusions and user task success require separate tests.

Use the same frozen inputs across arms. Tests with offline provider fixtures
measure what reaches the caller, without inferring model quality. Keep the
existing optional retrieval setting and skill budget. Reject a candidate that
introduces misattribution, damages an accepted forward change or makes a
foreign source readable. Measure topic and ranking changes independently.

## Frozen inputs and comparison

Private JSON (mode 0600, SHA-256) lives outside the checkout.

* Calibration: `abfcf739bfa2f8e76366940688cb5adaa9b560bd87ae1ca213e2b7fe57d56f18`
  (26 chains across 5 projects, 53 edits, 76 source links to 74 events).
* Separate project sample: `b6dc2bfffbae174d2b2087fcfed77db24727fef048ba41dba7cc4b722be3927c`
  (77 chains across another 4 projects, 110 edits, 182 source links).
  Equality-preserving placeholders test structure and timing only. We knew
  the aggregate ordering and queue inversion before running the comparison.

Of 709 operations with references, exclude 18 incomplete reviews, 45
mismatched operations, 57 missing before/after values and 80 ambiguous
assignments. Sample from the remainder. In particular, the order of a net
diff cannot be assumed to match the proposal. Do not backfill by position.
Each replay reconstructs **one** note operation from an accepted event,
with the exact old selector, projected note and cited source fragments
as quotes. Temporary handles differ from original sequences. Source clock
ranks preserve order. Row IDs are stand-ins. Start each chain with a
fresh 6000-character store. The replay exercises the review tool, validation,
draft, file publication and reopen, without recovering the original full
prompt, catalog, capacity pressure or model decisions.

| Check | Original | With lineage | With chronology |
|---|---:|---:|---:|
| Forward publication, calibration | 53/53 | 53/53 | 53/53 |
| Forward publication, other projects | 110/110 | 110/110 | 110/110 |
| Current source links recovered from note ledger | 0 | 258 | 258 |
| Earlier links checked across successive snapshots | 0 | 175 | 175 |
| Injected reverse edits refused, calibration | 0/27 | 0/27 | 27/27 |
| Injected reverse edits refused, other projects | 0/33 | 0/33 | 33/33 |
| Aggregate ledger bytes across 163 reads | 59587 | 159853 | 159841 |

Repeated prior links are counted per snapshot. Original review events still
exist on baseline. The added ability is lookup by live note identity. A
queued review in H071 finished over six minutes after the first event
for the next edit. The next edit's newest source was later than the prior
edit's newest source, so the edit was retained. No natural reversal was
identified in this sample. Strict ordering cannot detect a wrong newer
interpretation or an unrelated citation added to an old proposal.

## Relationship decisions

A frozen offline classification run used the seven human-backed steps with
an earlier note and one tool-only correction control. Only the projected
earlier note and new evidence went to the model. Greedy Qwen3.5-2B
(`fffbc0d8`, MLX LM 0.31.2, thinking off, 16 generated tokens maximum,
one pass) scored 1/7 on human-backed steps and 0/1 on the control.
All three independent requirements were misclassified. Inputs included a
shared source and potentially ambiguous boundaries between exceptions and
supplements. 2234 input and 22 generated tokens took 3.093 s of inference,
6.668 s including process overhead, 4.175 GB peak MLX memory. Do not
deploy this classifier. Protocol and output hashes:
`2093fed3d982f042c166f3061ebce7db8d0da4e8b5c1dd9de13e07b71f658940`,
`cf70d33dbff04a1c9abdc220cd994797f71c58164bd63130d2da92a99ba3c8d8`.

Next mechanism check: replay the seven human-backed steps with the frozen
reference action and the human fragment as the addition. Use add for an
independent rule (M170, M171, M226), supplement for a related addition
(M035, M172, M233) and exception for M043. Require exact retention of both
the earlier wording and new fragment, correct note count and no repeated
addition. Compare with the same requested operations on baseline. This is
a transfer under a supplied decision, not a claim of model classification
or writing quality.

The supplied actions preserved both pieces once in 3/7 cases on the original
tool (only the independent adds) and 7/7 with the two new actions. The first
check required an internal blank line that the existing single-note format
normalizes away. Both arms were measured again allowing that normalization.
The sample SHA-256 is
`d9a210f61fc645258f6f2ae7bd6f62083fce5a493ee8cd58573c8b731771ad7b`.
There is no automatic relationship classifier in the product. The reviewer
chooses the operation and writes the addition. The host preserves the earlier
text for both additive operations. This does not guarantee readable sentences
or that the reviewer chose correctly.

## Overlapping edits and final cost

Open a draft for each adjacent pair, apply the historical edit in the draft,
apply it independently in the live store, then deliberately revert the live
edit before committing the draft. The old content revision is equal again.
The original draft overwrote the revert in 27/27 and 33/33 cases. Comparing
the record identity, manual protection, updated time and evidence as well as
the Markdown rejected all 60 drafts with a conflict. A view or activation
alone must still let the draft commit. These races were injected.

The final candidate, including action labels and concurrent-edit detection,
published 53/53 and 110/110 forward edits. All 60 reverse edits retained
the current note with `stale_evidence`. Source totals remained 258 and 175.
Serialized ledgers measured 61,524 and 103,635 bytes cumulatively across
the 163 reads, compared with 59,587 bytes combined on baseline. The numbers
vary slightly with timestamp encoding. This includes repeated snapshots of
the same file. It does not measure final disk occupancy. The host adds no
inference requests for these checks. The updated schema and guidance add
prompt text. Asking for a [topic](TOPICS.md) adds tool traffic.

Chronology compares the original events' timestamps, including the original
event for a steer that was later revised. A genuinely useful older addition
can also be refused. Equal timestamps, manual edits lacking sources and
semantically wrong interpretations of new evidence remain outside this check.
History is bounded. Existing notes acquire evidence only as reviews change
them. Deleting a note does not create a tombstone against later creation.

## Repeat privately

With the corresponding private files, run once for each project partition.
The seven additions use one shared input and count once across the runs.

```sh
ZWAI_NOTE_REPLAY=/absolute/path/historical-memory-ranked.json \
ZWAI_NOTE_ADDITIONS=/absolute/path/additions.json \
go test -race -count=1 -timeout 2m -v ./internal/engine -run '^TestHistorical(Note|Topic)'
```

For the reference, copy only `internal/engine/review_history_replay_test.go`
to the baseline checkout, set `ZWAI_NOTE_REFERENCE=1` and select
`^TestHistoricalNote`. The public unit cases cover independent controls.
The [retrieval](RETRIEVAL.md) and [topic section](TOPICS.md) comparisons
use public Git history and can run without the private files.
