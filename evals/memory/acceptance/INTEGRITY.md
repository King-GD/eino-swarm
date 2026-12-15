# Queueing and interrupted receipts

The first 12 attempts (the first repeat of seq01, change04, multi01 and
multi02 in all arms) started concurrently. Their first 16 metered responses
had a median duration of 42.7 s. At least five attempts timed out with no
usage on the interrupted call. These cells remain in the original schedule,
including failures. That run cannot establish a token gate with incomplete
billing. Intake was stopped before the thirteenth attempt so in-flight
engines could finish normally. No scorer result was used to choose this action.

For the controlled sensitivity analysis, freeze a second pass of the
**whole** initial block at reduced concurrency. Retain separate original
and second-pass results. In later blocks a failed provider transport,
interrupted metering, or review cut off at exit warrants one matched
triplet rerun (same task, same repeat, all three arms). Choose the whole
second triplet for the sensitivity analysis regardless of its score.
An ordinary wrong answer, tool refusal or confirmed complete timeout
alone never triggers a rerun. No attempt is chosen by grade. Never count
a rerun as an independent case. An incomplete second panel still blocks
an unqualified cost conclusion. Report cumulative trial spend separately.

Unseen confirmation tasks are prepared without access to any results
and their scoring keys are frozen separately. Reserve inputs use different
source tasks. Keep the original 30-task and three longitudinal estimates
separate from the confirmation results.
