# Paired historical task acceptance

Lock the main comparison to 30 distinct Git origins. Exclude all ancestors
of 07dbf788 which modified docs/CONTRACTS.md or docs/FEATURES.md and the six
historical topic snapshots. Keep the calibration examples separate. Freeze
inputs and independent scorers before requesting any benchmark response.

* A uses 07dbf788 with project memory disabled.
* B uses 07dbf788 with memory, automatic review and relevant context enabled.
* C uses b4e7ecec with those same switches. B vs C is the primary comparison.
* Use the same selected provider and model, Chinese task, project instruction,
  file inputs, agent limits, graph off and disabled execution/network tools.
  The only memory available to B and C is the same pre-task fixture and what
  that arm learns. No hidden tests, answers or future repository in the task.
  Use new processes, private data, workspace and proxy observations for each
  attempt. Repeats are fresh draws, with the order of the arms rotated by
  task. Do not select a best repeat. The service may reuse prompt caches.
* In the separate longitudinal study each of three additional tasks has
  four setup conversations and a fifth unseen application in that same project.
  Only original user instructions and earlier conversations can teach the rules.
  Do not pre-seed these projects with the intended memory. Keep the native
  history tool and observe how much it compensates for absent notes.
* A pass requires the completed external artifact and a normally settled turn.
  Grade all rows or all functional probes. Missing outputs, asked questions,
  iteration caps and timeout count against the arm. Inspect adverse claims
  separately. Treat transport failures, missing usage and unsafe teardown as
  integrity problems. Preserve evidence and do not silently discard them.
  Do not run user-supplied or model-generated binaries. Code answers are
  restricted TypeScript modules evaluated with the isolated probe harness.
* Compare mean task completion with all three repeats per task. Equal weight
  per task, paired bootstrap by task, 20,000 resamples, and a two-sided
  within-task arm-swap test. A convincing pilot needs at least +5 percentage
  points, a positive lower 95% bound, no new critical errors, no neutral
  regression and total model tokens (including reviewer) within 110% of B.
  Count newly wrong critical decisions at paired repeat and task level.
  Also report any false claims of validation. Additional diagnostics are
  a 20% reduction in exact repeated investigation calls and 30% reduction
  in failed constraint decisions for change, continuation and multi cases.
  A repeat is a duplicate read, query_history, skill_view or read_project_topic
  with identical parsed arguments in one conversation. Both diagnostics
  are imperfect proxies. Report ambiguous interpretation and costs.
* No cross-arm tuning on these cases. The 30-task pilot cannot establish a
  production success rate. Reuse it for diagnosis only after unblinding.
  Confirm a general improvement on independently frozen new cases.
