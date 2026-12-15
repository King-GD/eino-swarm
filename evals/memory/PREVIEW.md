# Paired phone topic previews

## Frozen cases and acceptance

Use the calibration transfer described in [note evolution](EVOLUTION.md),
SHA-256 `abfcf739bfa2f8e76366940688cb5adaa9b560bd87ae1ca213e2b7fe57d56f18`.
From its 26 chains take the 27 non-initial replacements whose previous
version equals the prior step's published text. Inject that previous version
as the query of `read_project_topic` on baseline `07dbf788` and candidate.
The call is simulated. This checks the display of historical material, without
asserting that the new tool existed when the original task ran.

Require no previous query in the PC's running action, the phone inbox fallback,
pending ticker, or pending and completed cards. PC preview should retrieve
the previous progress message. Keep ordinary searches visible. Do not remove
the request from the actual tool invocation. No model calls or live store.
Use aggregate reporting only. Keep private inputs outside the checkout.

## Paired transfer

Both arms used the same private ordered cases and calls. The baseline
preview sources were still identical to the reference revision when the
tests ran. The positive reproduction failed the new exclusion assertions.
With the candidate, each of the following probes passed.

| Observation | Original | Candidate |
|---|---:|---:|
| PC collapsed tool summary with extra argument text | 27/27 | 0/27 |
| PC running row with a lookup only, nonempty preview | 27/27 | 0/27 |
| PC running row with preceding human-readable progress, progress retained | 0/27 | 27/27 |
| Raw call shown by the phone inbox fallback | 27/27 | 0/27 |
| Ticker with extra argument text | 27/27 | 0/27 |
| Pending card with extra argument text | 27/27 | 0/27 |
| Completed card with extra argument text | 27/27 | 0/27 |

For the first row, the private Vitest transfer calls `summariseToolCall`
with the tool name and the old text as its JSON query for each transition.
The checked-in unit test uses synthetic wording.

The paired PC discards topic lookups while selecting the action, so a
previous progress line can still appear. Independently, the phone skips
a recognized tool envelope in its inbox. It keeps the tool name in the
live activity and collapsed card. The expanded card can still show the
returned result. This cannot identify arbitrary prose already sent without
an envelope. It does not alter the actual tool arguments or transcript.

To repeat the count, set `ZWAI_NOTE_REPLAY` to the absolute path of the
private transfer and run `go test -race -count=1 -timeout 2m -v ./internal/remote -run '^TestHistoricalTopicPreviews$'`
and, in `mobile`, `npm test -- inbox-preview-history --reporter=verbose`.
Both tests skip without the variable. To reproduce the exposure on the
reference tree copy only the two transfer tests there before running.

## Independent controls

The focused Go race run passed 13 preview and phone-list cases, covering
every statement in `internal/remote/preview.go`. The phone type check and
111 tests in eight relevant Vitest files passed with the transfer enabled.
Additional controls cover clipped arguments, cursor-only calls, ordinary
searches, list RPC, paging, and opening a current result.

The first headless run of `mobile/e2e/active-unread.spec.ts` passed both
existing cases and failed the new locator in both browsers. Each DOM had
three buttons with the tool name, the expanded activity and two collapsed
cards. The locator now selects collapsed cards and still requires exactly
two of them, a readable current result, and no retired query in the log
or running inbox. A fresh isolated run passed all four Chromium and WebKit
cases. Browser fixtures used synthetic text. No native app was launched.
