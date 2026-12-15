# Conditional use of retrieved project rules

After the main run, the original topic tool made one critical decision that
its paired baseline had avoided. In `change02`, repeat 3, the manager read the
complete eligibility rule, then treated an unused opportunity as permission
even though the qualifying trigger was absent. The parent scenario was
transferred from 06350b83. Its original test also excludes a returning user.
The prompt and key remain unchanged. Two other diagnosed problems were
unnecessary further searching after receiving the relevant passage and
searching for irrelevant evidence on a self-contained job.

Compare two fresh builds on six **previously seen** cases. C uses b4e7ecec.
D changes only the topic tool description, advising independent checks of
scope and conditions, and ending the search when evidence is sufficient.
The two programs use identical inputs, feature flags, model, limits and
graders. Both are admitted as the topic-enabled arm. Use three fresh repeats,
alternating order. Run the three diagnostic cases (change02, cont04, plain02)
and three successful controls (change01, multi03, plain04). Count all
attempts. Do not retry by score or amend the primary or rematched results.

Use D for independent confirmation only if it passes all three change02
attempts with no critical errors anywhere, no overall completion loss and no
aggregate loss on the control cases relative to the fresh C. Otherwise,
retain C. This diagnostic screens for regressions. It does not demonstrate
an improvement in the population. Estimate generalization on the previously
locked 30-task reserve, using the same thresholds and separate transport
sensitivity analysis. Report the identity selected for confirmation. Do not
combine estimates across versions or let a successful fresh run erase a
primary failure.

Keep a private D binary alongside A and C. Run the screen from the repository
root with the same OUT as the [task experiment](README.md).

```sh
python3 -B -u evals/memory/acceptance/diagnose.py "$OUT/screen" --source "$OUT/main" --jobs 4
```

Omit `--jobs` to audit a completed screen offline. Both new and original
topic builds use the C runtime flags. The `build` column identifies which
binary produced the sample. The selection output is saved to `screen.json`.

The development comparison completed all 36 attempts. C passed 14/18 and
D passed 16/18. Controls passed 8/9 and 9/9 respectively. Both builds got
all three change02 repeats right and made no critical decision errors.
The original error did not recur on either build. This result qualifies D
for the independent comparison but cannot establish that D fixed that error.
Each build had a metering interruption on one cont04 attempt.
