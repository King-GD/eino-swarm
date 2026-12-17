# Historical project context retrieval

## Frozen component evaluation

Use the history ending at `07dbf7882a4fdbaa15a50f895892692d61b070d3`.
Run the same test file in an unmodified baseline and the candidate with
`ZWAI_RECALL_PARTITION=odd go test -count=1 -timeout 4m -v ./internal/memory -run '^TestRecallHistoricalContracts$'`
and repeat with `even` in a full clone. The history test does not access app data.

From 477 non-merge contract changes exclude the oldest, then require at least
ten existing contracts and the same ordered IDs before and after, exactly
one of which changed. Use the original commit subject verbatim for the request.
Project each parent revision's contract bullets as complete knowledge paragraphs
prefixed with their own ID. Supply contract titles separately in the graph
record format using the ID as the source. No new or edited content from the
target commit is searchable. This measures routing to a pre-existing topic
identified by an actual edit. The projection is a transfer, not a capture of
user prompts, actual project data or graph source validation. Titles are often
in English and bullets in Chinese. A title hit alone need not surface the rule.

Calibrate only on odd contract IDs. Hold even IDs out until the candidate is
fixed. Count first-record and any-record hits to the edited topic and separately
count knowledge paragraph hits within the existing 2200-character budget.
Retain all gains, losses, returned rows, characters and wall-clock observations.
Adopt only if any-record hits improve without first-record or paragraph totals
falling in either split. No new model calls, budget increases, or changes to
skill order or graph admission. Report regressions even when aggregate metrics
improve. Do not infer complete task quality or provider costs from this study.

## Calibration

1. Log inverse document frequency on exact matches improved first hits to
   73/175 from 69. Any hit fell from 111 to 110 (11 gains, 12 losses), and
   paragraph hits from 101 to 94. 887 records, 374627 characters, median
   5.67 ms, p95 9.27 ms. Rejected. Both `0388deb2` and `b2f7010c` lost
   their original first hit completely.
2. Keep distinct term coverage as the primary key. When scores tie, test
   shorter complete records first to leave room for other matching topics.
   First hits 81, any hit 130 (20 gains, one loss), paragraph 117
   (20 gains, four losses). 1287 records, 367528 characters, median
   5.54 ms, p95 9.50 ms. The sole any-record loss was `acb6f9a8`
   (goal resume notice). The saved endpoint removal `424028a9` and
   waiting for worker results `9b12e45c` went from absent to first.
   Freeze this version for the held-out split. Text length is a tie-break
   only. Actual packing still counts the source, JSON encoding and framing.

## Failed holdout and next freeze

The initial even-ID run of round 2 did not compile because independent work
had added a topic test ahead of its implementation. A test overlay excluded
those two unrelated topic tests only. Round 2 on 164 even-ID tasks improved
any hit 115 → 126 (18 gains, seven losses) and paragraph 106 → 110, but
first hit fell from 73 to 66 (six gains, 13 losses). 803 → 1242 records,
352910 → 343788 characters. Median 6.04 → 6.37 ms and p95 8.98 → 9.40 ms.
Reject this candidate. These 164 tasks are now calibration data as well.

3. Preserve the first fitting record exactly. If the remaining matches
   exceed the budget, prefer smaller complete JSON records only within score
   ties. Keep the original source order on equal size. Measure on both
   original splits and a fresh held-out set with the same acceptance criteria.
   Use `ZWAI_RECALL_PARTITION=feature` on 463 non-merge feature-list tasks,
   excluding every commit in the contract history, and apply the same
   structural filters to existing F-IDs in `docs/FEATURES.md`. The new test
   recognizes both ID heading formats. Different tasks in these corpora can
   still concern the same products.

## Accepted opt-in packing change

The third round passed the frozen component criteria. The feature-list holdout
has 34 tasks. The other 339 tasks are calibration data. Across all splits the
first returned line was unchanged, checked by SHA-256 or identical absence.
The final replay added this comparison and a count of other-topic rows. It
reproduced every original task ID, first hit position, paragraph outcome, row
count and character count in both arms.

| Split | Tasks | First | Any | Gains / losses | Paragraph | Rows | Other-topic rows | Characters |
|---|---:|---:|---:|---:|---:|---:|---:|---:|
| Odd | 175 | 69 → 69 | 111 → 130 | 22 / 3 | 101 → 115 | 857 → 1253 | 641 → 968 | 376325 → 367828 |
| Even | 164 | 73 → 73 | 115 → 126 | 17 / 6 | 106 → 107 | 803 → 1199 | 557 → 934 | 352910 → 344029 |
| Feature | 34 | 12 → 12 | 25 → 27 | 3 / 1 | 20 → 24 | 186 → 296 | 133 → 237 | 73391 → 71606 |

Here are the feature holdout changes, checked against the actual retrieved text.

* `193d1ea3` began returning the previous constraint on `complete_goal`
  with a scheduled wake. This is useful adjacent evidence for a completion
  change. The new verification rule was not present at the cutoff.
* `c7a045be` gained only a title about account models.
* `ea26d41f` gained a paragraph in F-130. It concerned late acknowledgement
  order and would not explain how to render a skill patch. Topic matches
  overstate usefulness here.
* `f4bc5880` lost its previous F-130 title for a fetch recovery change.
* `61955b02` improved from a title to a paragraph about the exact local
  fallback and stale-response handling in the search palette. `8cff1cd3`
  added the paragraph about storage and search scope.

The other lost any-record hits were `5c1c2aae`, `25a3be63`, `acb6f9a8`,
`07dbf788`, `cad299e9`, `39fa19a4`, `7afa0e5f`, `3120b220` and `373ab549`.
Inspect every pair by matching the per-case logs on their SHA. The columns
after the SHA give the edited topic, its first position (zero if missing),
paragraph hit, number of returned records, characters, number outside the
edited topic and digest of the leading JSON line (a dash if absent).

The packed section contained more short records outside the target topic
on every split. The total share matching the edited topic fell from
515/1846 to 609/2748. Another topic may still be relevant. Conversely, an
on-topic record may be unhelpful. The study recommended keeping retrieval
opt-in at the time. The [later default change](reliability/RECORDS.md#默认开启项目知识召回)
was a separate product decision. This study did not
grade final model answers, test embedding similarity or estimate token costs.

Time inside `RelevantContext` on the instrumented replay, in milliseconds,
excluding Git and fixture preparation, one observation per case per arm:

| Split | Median | p95 |
|---|---:|---:|
| Odd | 5.59 → 5.88 | 9.94 → 10.07 |
| Even | 6.38 → 6.64 | 9.68 → 9.48 |
| Feature | 4.20 → 4.07 | 6.05 → 6.24 |

These are local measurements with concurrent work. No latency improvement
is established. Neither arm used any provider requests. The settings default,
skill scoring, graph admission, and character limit stay unchanged.
The unit regressions cover source escaping, Unicode, a one-character
shortfall, a higher-scoring oversized result, stable skill ties and distinct
term precedence. The baseline red case admitted a long equal-score source
and displaced two whole records that together fit the same residual budget.

To compare with the baseline using the same final evaluator, use a full
checkout at `07dbf788` and copy only the current
`internal/memory/recall_history_test.go` there. Alternatively use Go's
`-overlay` to substitute that revision's `internal/memory/recall.go` in
the current checkout. Run the historical test once for each of `odd`,
`even`, and `feature` in each arm. The normal regression command is
`go test -race -count=1 -timeout 2m ./internal/memory`.
