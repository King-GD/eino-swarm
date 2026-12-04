#!/usr/bin/env python3
"""Build and run both frozen Work graph binaries with identical fixture tooling."""
from __future__ import annotations

import argparse
import concurrent.futures
import json
import os
from pathlib import Path
import re
import subprocess
import tempfile
import time

import graph_quality_eval as protocol
import graph_quality_grade as grade


ROOT = Path(__file__).resolve().parent.parent
RUNNER = ROOT / "tools/work_graph_quality_runner.go"
USAGE_OVERLAY = ROOT / "tools/work_graph_quality_usage_overlay.go"
USAGE_TEST = ROOT / "tools/work_graph_quality_usage_overlay_test.go"
READ_CONSTRUCTOR = "return read.New(read.Config{DefaultBaseDir: workspaceDir})"
TRANSPORT_CALL = "resp, err := t.base.RoundTrip(req)"
READ_GUARD = """
// GraphQualityReadGuard is compiled only into the isolated evaluation runner.
const GraphQualityReadGuard = true

type graphQualityRead struct {
    *read.Tool
    workspace string
}

func (r graphQualityRead) InvokableRun(ctx context.Context, args string, opts ...tool.Option) (string, error) {
    var request struct {
        FilePath string `json:"file_path"`
        BaseDir string `json:"base_dir"`
    }
    if err := json.Unmarshal([]byte(args), &request); err != nil {
        return "", fmt.Errorf("invalid fixture read request")
    }
    base := request.BaseDir
    if !filepath.IsAbs(base) {
        base = filepath.Join(r.workspace, base)
    }
    path := request.FilePath
    if !filepath.IsAbs(path) {
        path = filepath.Join(base, path)
    }
    relative, err := filepath.Rel(r.workspace, path)
    if err != nil || relative != filepath.Base(relative) || relative != strings.TrimSpace(relative) ||
        strings.ContainsAny(relative, "/\\\\") || filepath.Ext(relative) != ".txt" {
        return "Error: only a local text fixture is available", nil
    }
    info, err := os.Lstat(filepath.Join(r.workspace, relative))
    if err != nil || !info.Mode().IsRegular() {
        return "Error: only a local text fixture is available", nil
    }
    var wire map[string]json.RawMessage
    if err := json.Unmarshal([]byte(args), &wire); err != nil {
        return "", err
    }
    delete(wire, "base_dir")
    wire["file_path"], _ = json.Marshal(relative)
    encoded, err := json.Marshal(wire)
    if err != nil {
        return "", err
    }
    return r.Tool.InvokableRun(ctx, string(encoded), opts...)
}

func newGraphQualityRead(workspace string) (tool.BaseTool, error) {
    source, err := read.New(read.Config{DefaultBaseDir: workspace})
    if err != nil {
        return nil, err
    }
    return graphQualityRead{Tool: source, workspace: workspace}, nil
}
"""

QUALITY_ONLY = (
    "Preserve attribution, dates, scope, conditions, uncertainty and negation. "
    "A proposal, receipt for starting an operation or bare acknowledgement supplies no observed outcome. "
    "Leave unfinished actions open. Keep the smallest claim and only the source events that support it."
)
PRODUCT_FAILURES = {"product_turn", "product_manual_input", "product_budget", "product_deadline"}


def ablation_overlays(checkout, temp, mode):
    """Keep each arm's wire contract and change only its extraction guidance."""
    production = (
        ("internal/engine/graph_prompt.go", "graphWriteGuidance"),
        ("internal/engine/graph_replay_semantic.go", "graphSemanticPrompt"),
    )
    mapped = {}
    for name, constant in production:
        source = checkout / name
        content = source.read_text(encoding="utf-8")
        between = re.compile(rf"(^const {constant} = `)([^`]*)(`)", re.MULTILINE)
        match = between.search(content)
        if not match or ('"citations"' in content or "Attach citations" in content) != (mode == "engineering"):
            raise ValueError("prompt ablation requires the matching baseline or candidate source")
        original = match.group(2)
        if mode == "prompt":
            guidance = original.rstrip() + "\n\n" + QUALITY_ONLY + "\n\n"
        elif constant == "graphSemanticPrompt":
            schema = "\n".join(original.splitlines()[:2])
            guidance = schema + (
                "\nExtract durable findings and useful actions from each offered source in order. "
                "Use its numeric seq and cite a short exact passage per item. "
                "Use the offered IDs and versions to change existing records. "
                "Keep other identities to a named symbol or a short snake_case noun.\n\n"
            )
        else:
            guidance = (
                "## Working graph\n\nRecord useful findings with update_graph when helpful. "
                "Cite a numeric source_ref and a short exact quote on each item. "
                "Use read_graph to find source refs and current record IDs and versions.\n\n"
            )
        patched = temp / source.name
        patched.write_text(content[:match.start(2)] + guidance + content[match.end(2):], encoding="utf-8")
        mapped[str(source)] = str(patched)
    return mapped


def usage_overlay(checkout, temp):
    transport = checkout / "internal/provider/http.go"
    http_source = transport.read_text(encoding="utf-8")
    if http_source.count(TRANSPORT_CALL) != 1:
        raise ValueError("could not bind the receipt hook to the normal model HTTP transport")
    http_source = http_source.replace(TRANSPORT_CALL, "resp, err := graphQualityRoundTrip(t.base, req)")
    patched_transport = temp / "http.go"
    patched_transport.write_text(http_source, encoding="utf-8")
    observer = temp / "graph_quality_usage.go"
    observer.write_text(USAGE_OVERLAY.read_text(encoding="utf-8").removeprefix("//go:build ignore\n\n"), encoding="utf-8")
    return {str(transport): str(patched_transport), str(transport.with_name(observer.name)): str(observer)}


def verify_transport(checkout):
    checkout = checkout.resolve()
    with tempfile.TemporaryDirectory(prefix="zwai-graph-quality-transport-") as temp:
        temp = Path(temp)
        files = usage_overlay(checkout, temp)
        source = temp / "graph_quality_usage_test.go"
        source.write_text(USAGE_TEST.read_text(encoding="utf-8").removeprefix("//go:build ignore\n\n"), encoding="utf-8")
        files[str(checkout / "internal/provider" / source.name)] = str(source)
        overlay = temp / "overlay.json"
        overlay.write_text(json.dumps({"Replace": files}), encoding="utf-8")
        subprocess.run(["go", "test", "-race", "-timeout", "2m", "-overlay", str(overlay), "./internal/provider",
                        "-run", "^TestGraphQualityTransport", "-count", "1"], cwd=checkout, check=True)


def build(checkout, output, ablation=None):
    checkout = checkout.resolve()
    source = checkout / "internal/tools/tools.go"
    content = source.read_text(encoding="utf-8")
    if content.count(READ_CONSTRUCTOR) != 1 or content.count('import (\n') != 1:
        raise ValueError("could not bind the fixture read guard to the normal tool constructor")
    content = content.replace(READ_CONSTRUCTOR, "return newGraphQualityRead(workspaceDir)")
    content = content.replace('import (\n', 'import (\n"encoding/json"\n"path/filepath"\n')
    with tempfile.TemporaryDirectory(prefix="zwai-graph-quality-overlay-") as temp:
        temp = Path(temp)
        patched = temp / "tools.go"
        patched.write_text(content + READ_GUARD, encoding="utf-8")
        overlay = temp / "overlay.json"
        runner_path = checkout / "tools/work_graph_quality_runner.go"
        replacements = {str(source): str(patched), str(runner_path): str(RUNNER), **usage_overlay(checkout, temp)}
        if ablation:
            replacements.update(ablation_overlays(checkout, temp, ablation))
        overlay.write_text(json.dumps({"Replace": replacements}),
                           encoding="utf-8")
        if output.exists():
            raise ValueError("build output already exists")
        subprocess.run(["go", "build", "-overlay", str(overlay), "-o", str(output.resolve()), "./tools/work_graph_quality_runner.go"],
                       cwd=checkout, check=True)


def product_regression(outcomes, lock):
    if not lock.get("stop_on_product_regression") or len(outcomes) != 2:
        return False
    rows = {row["arm"]: row for _, row in outcomes}
    baseline, candidate = rows["baseline"], rows["candidate"]
    if baseline["status"] != "ok" or candidate["status"] != "quality_failure" or candidate.get("failure_kind") not in PRODUCT_FAILURES:
        return False
    for row in (baseline, candidate):
        problem = protocol.observation_problem(row, lock)
        if row["attempt"] != 1 or (problem is not None and not protocol.missing_usage(problem)):
            return False
    return True


def write_stop_receipt(output, outcomes, lock):
    first = outcomes[0][1]
    protocol.private_json(output / "stop-receipt.json", {
        "protocol_sha256": lock["protocol_sha256"], "reason": "new terminal product failure",
        "case": first["case"], "route": first["route"], "repeat": first["repeat"], "attempt": first["attempt"],
        "arms": {row["arm"]: {"status": row["status"], "failure_kind": row.get("failure_kind"),
                             "file": path.name, "sha256": protocol.file_digest(path)} for path, row in outcomes},
    })


def run(args):
    lock = protocol.read_json(args.lock)
    inputs = protocol.read_json(args.inputs)
    saved = {k: v for k, v in lock.items() if k != "protocol_sha256"}
    if lock.get("version") != 2 or lock.get("policy") != protocol.POLICY or grade.digest(saved) != lock.get("protocol_sha256"):
        raise ValueError("benchmark lock changed")
    if "semantic_route_effort" in lock:
        protocol.validate_semantic_route_effort(lock["semantic_route_effort"], lock["routes"])
    if protocol.formal(lock) and args.workers != 1:
        raise ValueError("formal holdout requires --workers 1")
    cases = {case["id"]: case for case in inputs["cases"]}
    binaries = {"baseline": args.baseline, "candidate": args.candidate}
    if {arm: protocol.file_digest(path) for arm, path in binaries.items()} != lock["binary_sha256"]:
        raise ValueError("runner binaries differ from freeze")
    if len(cases) != len(inputs["cases"]) or set(cases) != set(lock["cases"]):
        raise ValueError("runner input IDs differ from freeze")
    if protocol.schedule(cases.values(), lock["routes"], lock["repeats"], lock["seed"]) != lock["schedule"]:
        raise ValueError("pair schedule differs from freeze")
    budget = lock["budget"]
    args.out.mkdir(mode=0o700)
    with tempfile.TemporaryDirectory(prefix="zwai-graph-quality-inputs-") as temp:
        profile = Path(temp) / "profile"
        profile.mkdir(mode=0o700)
        names = ["config.yaml"]
        if any(provider.startswith("gateway:") for provider in lock["routes"].values()):
            names.append("remote/host_token")
        for name in names:
            destination = profile / name
            destination.parent.mkdir(mode=0o700, exist_ok=True)
            with os.fdopen(os.open(destination, os.O_WRONLY | os.O_CREAT | os.O_EXCL, 0o600), "wb") as output:
                output.write((args.profile / name).read_bytes())
        input_files = {}
        for count, (case_id, case) in enumerate(cases.items()):
            if set(case) != {"id", "family", "lane", "source", "split", "turns"}:
                raise ValueError("runner inputs contain unexpected fields")
            if grade.digest(case) != lock["cases"][case_id]["input_sha256"]:
                raise ValueError("runner input content differs from freeze")
            path = Path(temp) / f"{count}.json"
            path.write_text(json.dumps(case, ensure_ascii=False, sort_keys=True, separators=(",", ":")), encoding="utf-8")
            input_files[case_id] = path

        def execute(pair, attempt):
            outcomes = []
            for index, job in pair:
                exact = lock["routes"][job["route"]]
                provider, model = exact.split("/", 1)
                command = [str(binaries[job["arm"]].resolve()), "--case", str(input_files[job["case"]]),
                           "--profile", str(profile), "--arm", job["arm"], "--route", job["route"],
                           "--provider", provider, "--model", model, "--repeat", str(job["repeat"]),
                           "--budget-sha256", lock["budget_sha256"], "--max-requests", str(budget["requests"]),
                           "--max-input-tokens", str(budget["input_tokens"]), "--max-output-tokens",
                           str(budget["output_tokens"]), "--timeout", f"{budget['elapsed_ms']}ms"]
                effort = protocol.planned_semantic_reasoning(lock, job["case"], job["route"])
                if effort is not None:
                    command.extend(("--semantic-reasoning", effort))
                started = time.monotonic_ns()
                try:
                    completed = subprocess.run(command, capture_output=True, text=True, check=True,
                                               timeout=budget["elapsed_ms"] / 1000 + 90)
                    row = json.loads(completed.stdout)
                    if any(row.get(key) != value for key, value in job.items()):
                        raise ValueError("observation is for a different job")
                except (OSError, subprocess.SubprocessError, ValueError) as exc:
                    row = {**job, "status": "infra_failure", "failure_kind": "runner_process", "reason": type(exc).__name__,
                           "input_sha256": lock["cases"][job["case"]]["input_sha256"], "model_version": exact,
                           "binary_sha256": lock["binary_sha256"][job["arm"]], "budget_sha256": lock["budget_sha256"]}
                row.update(attempt=attempt, started_ns=started, finished_ns=time.monotonic_ns())
                suffix = ".retry" if attempt == 2 else ""
                output = args.out / f"{index:05}{suffix}.json"
                protocol.private_json(output, row)
                outcomes.append((output, row))
                print(job["case"], job["route"], job["repeat"], job["arm"], attempt, row["status"], flush=True)
            return outcomes

        def execute_pair(pair):
            outcomes = execute(pair, 1)
            if protocol.retry_allowed([row for _, row in outcomes], lock):
                outcomes.extend(execute(pair, 2))
            return outcomes

        jobs = list(enumerate(lock["schedule"]))
        pairs = [jobs[index:index + 2] for index in range(0, len(jobs), 2)]
        if args.workers == 1:
            observations = []
            for pair in pairs:
                outcomes = execute_pair(pair)
                observations.append(outcomes)
                if product_regression(outcomes, lock):
                    write_stop_receipt(args.out, outcomes, lock)
                    break
        else:
            with concurrent.futures.ThreadPoolExecutor(max_workers=args.workers) as workers:
                observations = list(workers.map(execute_pair, pairs))
    with os.fdopen(os.open(args.out / "runs.jsonl", os.O_WRONLY | os.O_CREAT | os.O_EXCL, 0o600), "w", encoding="utf-8") as ledger:
        for pair in observations:
            for output, _ in pair:
                ledger.write(json.dumps(protocol.read_json(output), ensure_ascii=False) + "\n")


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    commands = parser.add_subparsers(dest="command", required=True)
    compile_cmd = commands.add_parser("build")
    compile_cmd.add_argument("--checkout", type=Path, required=True)
    compile_cmd.add_argument("--out", type=Path, required=True)
    compile_cmd.add_argument("--ablation", choices=("prompt", "engineering"),
                             help="development only; use the baseline for prompt and candidate for engineering")
    test = commands.add_parser("test-transport", help="verify passive usage receipts against loopback HTTP")
    test.add_argument("--checkout", type=Path, required=True)
    launch = commands.add_parser("run")
    for name in ("lock", "inputs", "profile", "baseline", "candidate", "out"):
        launch.add_argument(f"--{name}", type=Path, required=True)
    launch.add_argument("--workers", type=int, default=1, help="pair blocks in flight, with both arms in serial")
    args = parser.parse_args()
    if args.command == "build":
        build(args.checkout, args.out, args.ablation)
    elif args.command == "test-transport":
        verify_transport(args.checkout)
    else:
        if args.workers < 1:
            parser.error("--workers must be positive")
        run(args)


if __name__ == "__main__":
    main()
