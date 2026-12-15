# Project topic replay

Frozen before implementation on `codex/memory-evolution-1214` at `07dbf788`.
The topic change owns `internal/memory/topic*.go` and `evals/memory/TOPICS*.md`.
The harness reads six historical Git blobs from five completed tasks and their
preceding state. It copies each whole document into private project knowledge.
These are transferred **document lookup tasks**. They test a known-topic
follow-up, including caveats and nested subtopics. An exact source section is
ground truth for that lookup only. There is no generated answer or assumption
that old documentation describes current product behavior.

| Source commit and file | Literal query | Inclusive lines | Follow-up check |
|---|---|---|---|
| 890e15a6 docs/GRAPH.md | Digest | 306–314 | Original digest contents and limitations |
| 613adc28 docs/GRAPH.md | Digest | 306–320 | Same project after edit, reuse exclusions survive |
| 5d34235a docs/GRAPH.md | Reading, writing and extraction | 197–301 | Gateway receipt eligibility with exclusions |
| d0867c67 docs/TESTING.md | Task side chat | 284–340 | Lookup, streaming and cancellation, both transports |
| 21609301 docs/USAGE.md | Files and the workspace | 846–906 | File preview and narrow window behavior |
| 01ce620d docs/USAGE.md | Memory and skills | 1126–1281 | Preview deadline, retry, exceptions, nested skills |

Negative control in each snapshot uses an absent heading with some in-vocabulary
words. A matching paragraph outside the section counts as noise. Measure complete
normalized source paragraphs and unrelated paragraphs in baseline
`RelevantContext` at 2,200 characters and at the candidate's total serialized
character count. Require the tool to reproduce each entire UTF-8 section
byte-for-byte including whitespace, with exact offset and revision, zero adjacent
leaks and zero absent hits, within three pages of 8192 bytes each. Reject mixed
revision pagination. Report output size and call count, including negative
lookups. This study does not measure model tool choice, answer quality, task
completion time, production traffic, or semantic matching on unknown headings.

## Results

The six positive reads returned all 43 expected paragraphs, in order, with
byte-exact text, source revision and offset. The Digest read reused the same
tool after replacing the document. It picked up the newly documented cache
exceptions. No title match admitted text from a neighboring section. The six
absent lookups each returned an empty page of 27 characters. Both the first
implementation and the hardened pagination and evidence checks produced these
same historical results.

| Task snapshot | Expected paragraphs | Old recall at 2,200 | Old recall at tool size | Tool | Tool pages | Tool characters |
|---|---:|---:|---:|---:|---:|---:|
| Original digest | 2 | 2 | 1 | 2 | 1 | 567 |
| Updated digest | 3 | 2 | 1 | 3 | 1 | 932 |
| Receipt eligibility | 9 | 1 | 3 | 9 | 1 | 6,955 |
| Side chat | 6 | 3 | 5 | 6 | 1 | 3,735 |
| File preview | 4 | 1 | 2 | 4 | 1 | 4,465 |
| Project memory | 19 | 1 | 10 | 19 | 2 | 10,198 |
| Total | 43 | 10 | 22 | 43 | 7 | 26,852 |

At 2,200 characters the old paragraph ranker returned 12,661 characters
across the positive reads and 14 unrelated paragraphs. At the tool's per-case
character budget it returned 26,327 characters and 22 unrelated paragraphs.
All six absent queries matched some words in other sections under that ranker.
This is an expected tradeoff for exploratory search. The topic tool requires
a literal phrase, which can miss synonyms. A broader heading can also take
more space. The positive reads alone cost over twice the text of the old
default-budget recall. The tool supplements recall only on request. Its own
implementation makes zero model calls. The requesting agent still pays for
tool definitions, invocation and results. The measurements count Unicode
characters of emitted payloads, with no estimate of provider tokens.

The automated source test has no notes or skills competing with the document.
Separate offline tests cover live note replacement, bounded history lookup,
removing a skill, skill usage isolation, duplicate headings, fenced examples,
UTF-8 continuation, stale cursors and malformed input. A digest or citation
establishes source identity only. Topic lookup makes no truth or precedence
judgment.

## Reproduce

Run in a checkout with the historical blobs available. Use the following
overlay to compare against the frozen paragraph ranker even when the current
ranker has changed. Omitting the overlay compares against the current build.
The overlay and its input contain repository source only.

```sh
tmp=$(mktemp -d)
git show 07dbf788:internal/memory/recall.go > "$tmp/recall.go"
python3 - "$tmp" <<'PY'
import json, pathlib, sys
root = pathlib.Path(sys.argv[1]).resolve()
orig = pathlib.Path('internal/memory/recall.go').resolve()
(root / 'overlay.json').write_text(json.dumps({'Replace': {str(orig): str(root / 'recall.go')}}))
PY
ZWAI_TOPIC_REPLAY=1 go test -race -count=1 -timeout 2m -v \
  -overlay="$tmp/overlay.json" ./internal/memory -run '^Test(Historical)?Topic'
```

## Finding an updated note from an old snapshot

Second round, frozen before comparison. Replay all adjacent changes from the
26 calibration chains in the private ranked transfer described in
[Note evolution](EVOLUTION.md). Apply each recorded note through a new Store
draft, bind a synthetic locator by step and commit. Ask the topic tool using
only the preceding complete note as it appeared before the replacement. No
current wording is available to the query. Also ask for a deliberately altered
old version. Test only lookup by recorded identity. The expected output is
the new published note with its content digest and the same stable ID. The
test makes no claim about semantic truth or original source authorization.
Compare the first literal-only tool with a second implementation consulting
the prior digests in that note's own bounded revision ledger. Reject any wrong
attribution, altered-text historical match, missing current result or returned
retired content. Report payload size and number of calls. The signal is
conditional on an agent already knowing the complete stale note.

The first harness run refused a single-edit chain. Fifteen of the 26 records
have one edit only. They still replay, but contribute no adjacent pair. The
remaining eleven yield 27 transitions. The literal lookup returned zero
current versions in those 27 requests. Matching the complete old text against
retained digests retrieved 27/27 current records. Neither pass returned
anything for the 27 altered probes. The positive result payload increased
from 729 to 7,492 Unicode characters in total. Each negative set used 729
characters. Both arms used one tool invocation per probe, without a model
or history resolver. Source locators here are synthetic stand-ins and the
query transfer assumes perfect access to the previous wording. This measures
a narrow capability for exact stale snapshots.

To replay locally with the private calibration transfer set
`ZWAI_TOPIC_NOTES` to its absolute filename and run
`go test -race -count=1 -timeout 2m -v ./internal/memory -run '^TestHistoricalTopicRevisionLookup$'`.
The transfer is excluded from Git. The public tests independently cover
case and whitespace mismatches, reverts, deletion, other projects, an edit
during source resolution and stale cursors after an otherwise identical revert.
Run coverage separately from the frozen comparison. Here the coverage pass
with an overlay used the changed paragraph ranker's results. The figures in
the first table come from the command above without coverage instrumentation.

## Independent transfer and source checks

Using the second private transfer from four other projects, the frozen
digest lookup found the current record for 33/33 prior versions. None of
the 33 altered probes returned an item. The serialized pages used 7,656
and 891 Unicode characters respectively, without a source resolver.

A separate end-to-end component run reconstructed source events in temporary
project databases, applied each change through the review batch and called
the tool with the engine's resolver. All 27 and 33 lookups returned just
the expected current note. All 75 and 107 locators across the latest two
edits matched the temporary events, including their order. The events use
new database identities and timestamps. The experiment does not claim that
the original events are still readable in a live project. Use the engine
command in [note evolution](EVOLUTION.md) to repeat this check.

## Preventing circular evidence

The first browser comparison of the expanded result with the model's
next request found two extra fields on model input, a graph reference and
passages. A paired tool result that only restated project memory had
become eligible for graph citations. Reproduce this in the historical
transfer by mapping each call and result through the engine accumulator,
persisting both in an isolated turn, and querying `GraphEvidenceSources`.
Before the fix the graph offered a citation on 27/27 and 33/33 reads.
With the existing work record marker on both events the numbers fell to
0/27 and 0/33. The 182 original event pointers still matched. This measures
eligibility. No actual historical graph write was attributed to the new tool.

With the real manager HTTP adapter the topic has no new graph source or
passages. Two browser tests using the keyless loopback provider passed.
The second one revises a note, reloads, opens a second conversation in the
project and asks for the original wording. The expanded result's parsed
JSON equals what reached the model, including the verified current source
from the first conversation. The collapsed summary excludes the old text.
The test provider requests the tool explicitly.

Two earlier harness failures preceded the graph finding. The idle badge
still represented the previous state 10 ms before the new delivery request
began. The following run reached the receipt but timed out clicking the
transient live row as it folded away. The final test waits for accepted
delivery and the model receipt, then opens the completed turn's process.
Each run had a separate server, data directory and output directory.
