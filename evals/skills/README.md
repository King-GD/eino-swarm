# Skill quality evaluation

The pilot tests whether a recorded Skill improves a task and whether the agent discovers it under the intended conditions. It keeps task acceptance, discovery, usage cost, and catalog hygiene separate. The approach follows [Uber's Skill evaluation write-up](https://www.uber.com/us/en/blog/optimizing-ubers-agent-skills/).

## Inspect a catalog and freeze a history window

Run the audit against the data directory or an isolated copy. The SQLite connection is read-only. The time window selects retained historical receipts. The catalog section describes files as read on disk at audit time, including the configured index prefix. `usage.json` retains the historical mixed reading count. The task-read section uses the new scoped Trace evidence only when it is available.

```bash
python3 -B tools/skill_quality_audit.py \
  --data-dir "$DATA_DIR" --since 2026-11-01T00:00:00+08:00 \
  --before 2026-12-01T00:00:00+08:00 --timezone Asia/Shanghai \
  --index-limit 50
go run ./tools/skill_quality --memory-dir "$MEMORY_DIR" --index-max 50 "$SKILL_NAME"
```

The Go inspection reports `content_revision` for matching task-read evidence, `document_sha256` for the original complete Markdown bytes, current index visibility, character counts, candidate overlap, and the first prose line that matches each structural check. Line numbers are relative to the trimmed body. A short paragraph can provide all four clues. The output helps a reader locate applicability, execution, verification, and recovery language. It does not judge whether the language is correct or whether the Skill improved a task.

To study a proposed cadence, use `--sample-per-outcome` to obtain private Trace locators, choose signals from evidence available before each review, and supply adjudicated labels with `--labels`. Keep unknown signals and unlabelled operations explicit. The scenario reports labelled review slots and missed valuable operations separately for Skills and notes. It does not infer saved model calls from empty batches.

## Run paired cases

Use one task directory per case with `task.json`, `prompt.md`, an inert starting fixture, and the frozen Skill files. Add a `skill_eval` object with `target`, `scope` (`project` or `library`), and `applicable`. Supply `candidate_file` only for a specific evidence-backed edit. The task `checks` measure artifacts or independent requirements. `skill_view` calls belong in the trajectory. The existing `skill-procedure` task provides a synthetic control.

Tasks declaring `skill_eval` use the task directory reported by the engine's `/files` API in both paired runs and direct `make eval` runs. For isolated tasks, fixture contents go in `work/` so relative tool reads find the input. Check paths are relative to the task root. Use `work/...` for fixture files and in-place edits, and `results/...` for published deliverables. The saved workspace evidence uses the same root. On a legacy engine with a flat task directory, fixtures and checks both use the flat root reported by the engine.

Use the `skill-quality` paired benchmark with one `original` arm and one `removed` arm, plus an optional `candidate` arm. Set `skill_variant` accordingly and use the same planner, project settings, reasoning effort and budgets in all arms. The runner chooses project or independent-conversation mode from the task. It freezes the common case separately from each Skill variant, and keeps other visible index entries fixed when the target is removed. The model-input probe records index agreement without retaining request messages.

The protocol uses `version: 1`, `benchmark: "skill-quality"`, selected `tasks`, `runs`, and `arms`. Put the reference arm first. Give each arm `project_mode: "default"`, its `skill_variant`, and the same `planner` with `provider_id` and `model`. A candidate comparison requires every selected task to supply its frozen `candidate_file`. Use a separate protocol for a subset that has a candidate. If the study has an acceptance rubric spanning the selected tasks, pass `--acceptance FILE.json` to attach its exact bytes and hash to the manifest. Each task's independent `checks` still determine its pass status. The manifest records hashes for the runner, graders and measurement helpers. The private evaluation disables automatic memory review, automatic titles and schedule-answer classification so those operations do not determine the task grade.

```bash
go build -o "$EVIDENCE/zwai" ./cmd/zwai
python3 -B tools/agent_eval_pair.py --protocol "$PROTOCOL" \
  --task-root "$TASKS" --zwai "$EVIDENCE/zwai" --out "$EVIDENCE/dry-run" --mock --dry-run
python3 -B tools/agent_eval_pair.py --protocol "$PROTOCOL" \
  --task-root "$TASKS" --zwai "$EVIDENCE/zwai" --out "$EVIDENCE/measurement" \
  --config "$PRIVATE_PROVIDER_CONFIG"
```

The measurement command uses the explicitly chosen real model and may spend quota. Give each arm fresh private engine data and a reproducible test workspace. Use controlled inputs and tool responses for workflows with external side effects. A reconstructed task can test a transferable procedure with today's Skill revision. It cannot establish what happened in the original conversation. Keep historical locators and sensitive task fixtures in private evidence rather than tracking them in Git.

The offline `--mock` switch checks setup and scoring without an upstream request. To verify that the index actually reaches the adapter and that both arms can pass without requiring a Skill read, run the scripted HTTP case with an identified local binary. For both project and library scope, the script reads `input.txt` relative to the execution directory and writes `../results/report.txt` through the real tools. The independent grader checks the input under `work/` and the published report under `results/`. The case uses a local scripted model endpoint.

```bash
ZWAI_SKILL_EVAL_TEST_BINARY="$EVIDENCE/zwai" python3 -B tools/test_agent_eval_skill.py
```

Interpret repeated contrasts using the frozen task checks, target Skill reads, failed or repeated operations, and misses or false selections in the neighboring cases. A paired `skill_read` result can verify the actual catalog and normalized content revision even when the displayed result body was clipped. Older engines can verify a read from its complete successful result where the catalog is independently fixed by the case. If the model never discovers the original Skill, use a separate comparison with the same explicit Skill reference in both variants before making a claim about the body. Keep partial runs and unknown usage visible. A mock validates the experiment mechanics. A small real pilot can support trying the workflow in Memory when it yields repeatable task improvement or less verified rework, with no new critical failures or false selections. It cannot validate a change to system-wide review cadence or justify deletion by age.
