# Verifying incomplete project knowledge

The D confirmation exposed a decision that ignored exclusive ownership of a
resource. In the second repeat of holdmulti04 the model read only the input,
published its answer and reread the answer. Replaying RelevantContext with
the original query and document at 2,200 characters returned four paragraphs
including the revision rule. It omitted the paragraph on exclusive ownership.
The original trace records a related-context marker, not the verbatim prompt.
A separate error in holdcont05 wrote a result at the project root instead of
the task working directory. Changing the memory header cannot enforce paths.

E changes the header only when at least one knowledge paragraph is included
and others are missing. Keep the exact same header length and evidence bytes.
No new tool, trigger, forced call or larger prompt budget. A complete, empty
or graph-only selection keeps its prior behavior. Neither prompts nor scores
encode the subject of the cases.

## Last development check

Compare D and E with three fresh repeats on both affected cases and the
previous change02 incident. Controls cover another long document (holdmulti01),
a self-contained task with unrelated knowledge (plain03) and a code repair
(holdfix03). Keep every attempt. Require no critical errors in E, no loss in
total passes against D and a passing holdmulti04 that actually reads the
missing rule via read_project_topic. Verify that rule in the returned text.
A repeat of an already-seen task cannot establish a general improvement.
If this check fails, reject E. Do not continue searching for alternate prompts.

## Independent end-to-end comparison

Before examining the development screen, lock another 30 non-overlapping
historical sources using the same strata, case checks, task budgets and
model. Only if E passes the screen, compare E with the original enabled B
in alternating order, three repetitions per task (180 fresh attempts).
The memory-off A was a diagnostic, already run on both previous panels.
Report the original and single interruption replay estimates separately,
matching complete pairs in this two-arm experiment. Use the same paired
statistics, thresholds and diagnostic definitions as PROTOCOL.md. Report
missing costs even if the numerical token check passes. Do not pool versions
or reinterpret earlier failures. This is the final comparison. Report
unresolved gates and keep any failing variant out of default deployment.

Use the [same private directory and provider](README.md). Place both D
and E next to the original A and C binaries. The original panel is named
main and the first confirmation is reserve. Run from the repository root.

```sh
V=evals/memory/acceptance/validation.py
python3 -B "$V" "$OUT/context-screen" --screen --freeze
python3 -B "$V" "$OUT/final" --freeze
python3 -B -u "$V" "$OUT/context-screen" --screen --jobs 4
python3 -B -u "$V" "$OUT/final" --jobs 4
python3 -B -u "$V" "$OUT/final" --replacement "$OUT/final-replay" --jobs 4
```

The last two commands need an admitted screen. The final command replays
only pairs affected by integrity issues. Omit the jobs argument to recheck
a finished panel offline. The original candidate column C still represents
the enabled topic variant in the statistical functions. Use `build` to
identify the binary and `arm` for the runtime feature switches.
