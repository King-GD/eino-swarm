"""Check two precedence failures against code from the manuals' source commits.

The iOS probe calls only the archived selection method. The config probe
reads effective durations. Compare the supplied intervals offline. Neither
probe reads agent output as code, starts a release or makes a model call.
"""

import argparse
from collections import Counter
import io
import json
import os
from pathlib import Path
import subprocess
import sys
import tarfile
import tempfile

from meter import HERE, ex
from audit import grade_one, load, require
from readiness import completed
from incremental import validate
from run import trial_path
import projects
import final_projects


VERSIONS = "cont05"
LIMITS = "finalcont01"
# Never select code from a benchmark result, a prompt or the working tree.
ARCHIVES = {
    VERSIONS: (
        "a922188f1345fea99e418c36a26226cf3b587f79",
        ("tools/release.py", "tools/release_ios.py"),
    ),
    LIMITS: (
        "76afb142b3c805f08b4a33a6c64340b21995b3a6",
        ("go.mod", "go.sum", "internal/config", "internal/audioparams"),
    ),
}
SUITES = {VERSIONS: projects, LIMITS: final_projects}


def git(*args):
    return subprocess.check_output(["git", *args], cwd=ex.ROOT)


def classify(rows, limits):
    """Header wait comes first. There are no equality cases in this fixture."""
    result = []
    for row, (first, idle) in zip(rows, limits, strict=True):
        require(
            type(first) is int and first > 0 and type(idle) is int and idle > 0,
            "invalid timeout pair",
        )
        require(row[4] != first and row[5] != idle, "ambiguous boundary")
        result.append(
            [
                first,
                idle,
                "header" if row[4] > first else "idle" if row[5] > idle else "ok",
            ]
        )
    return result


def reference(folder, case):
    name = case["id"]
    commit, files = ARCHIVES[name]
    origin = case["origin"]
    require(git("rev-parse", origin + "^").decode().strip() == commit, "parent changed")
    git("diff", "--exit-code", "--quiet", commit, origin, "--", *files)
    data = git("archive", commit, *files)
    raw = case["files"]["input.json"]
    with tempfile.TemporaryDirectory(dir=folder) as td:
        tmp = Path(td)
        with tarfile.open(fileobj=io.BytesIO(data)) as bundle:
            bundle.extractall(tmp, filter="data")
        if name == VERSIONS:
            probe = HERE / "testdata/marketing_version.py"
            command = [sys.executable, "-I", "-B", str(probe)]
        else:
            probe = HERE / "testdata/archived_limits_test.go"
            cfg = tmp / "internal/config"
            require(
                not any(
                    (cfg / f).exists()
                    for f in (probe.name, "limits_input.json", "limits_output.json")
                ),
                "probe collision",
            )
            ex.protocol.private_write(cfg / probe.name, probe.read_bytes())
            ex.protocol.private_write(cfg / "limits_input.json", raw)
            command = [
                "go",
                "test",
                "-mod=readonly",
                "-count=1",
                "-race",
                "-timeout=2m",
                "-run",
                "^TestArchivedRequestLimits$",
                "./internal/config",
            ]
        result = subprocess.run(
            command,
            cwd=tmp,
            input=raw.encode(),
            capture_output=True,
            env=dict(os.environ, GOWORK="off", GOPROXY="off", GOTOOLCHAIN="local"),
        )
        ex.protocol.private_write(folder / (name + ".stdout"), result.stdout)
        ex.protocol.private_write(folder / (name + ".stderr"), result.stderr)
        result.check_returncode()
        if name == VERSIONS:
            expected = json.loads(result.stdout)
        else:
            expected = classify(json.loads(raw), load(cfg / "limits_output.json"))
    files = {**case["files"], "result.json": json.dumps(expected)}
    require(
        SUITES[name].grade(case, files, "")["passed"], "scorer disagrees with history"
    )
    return dict(
        parent=commit,
        probe=ex.protocol.file_digest(probe),
        case=ex.protocol.digest(case),
        expected=expected,
    )


def compare(expected, files, grade):
    # Keep missing or invalid artifacts distinct from wrong answers. Never
    # treat them as correct refusals or as complete records.
    details = grade["details"]
    if "wrong_rows" not in details:
        require(not grade["passed"], "absent rows marked correct")
        return None
    actual = json.loads(files["result.json"])
    require(isinstance(actual, list), "invalid artifact")
    require(details["rows"] == len(expected), "different row count")
    wrong = [
        i
        for i, (a, b) in enumerate(zip(actual, expected, strict=True))
        if json.dumps(a) != json.dumps(b)
    ]
    require(
        wrong == details["wrong_rows"] and grade["passed"] == (not wrong),
        "wrong rows disagree",
    )
    return wrong


def tally(counts, row, case, files, grade, wrong):
    counts["passed"] += int(row["passed"])
    counts["invalid"] += int(wrong is None)
    counts["critical"] += int(row["critical"])
    counts["artifact_only"] += int(grade["passed"] and not row["passed"])
    counts.update("wrong_row_" + str(i + 1) for i in wrong or [])
    if case["id"] == VERSIONS and wrong:
        source = json.loads(case["files"]["input.json"])
        actual = json.loads(files["result.json"])
        for i in wrong:
            _, frozen, configured, _ = source[i]
            if (
                frozen
                and configured
                and configured != frozen
                and actual[i] == configured
            ):
                counts["configured_over_frozen"] += 1


def audit(folder, cases, references, template):
    lock, grades = completed(folder)
    validate(template, lock)
    tasks = load(folder / "tasks.json")
    results = {}
    for name, case in cases.items():
        require(tasks[name] == case, "different historical task")
        for build in lock["binaries"]:
            rows = [
                r for r in grades["rows"] if (r["case"], r["build"]) == (name, build)
            ]
            require(sorted(r["rep"] for r in rows) == [1, 2, 3], "incomplete panel")
            counts = Counter()
            for row in rows:
                rep = row["rep"]
                path = trial_path(folder, (name, build, rep))
                checked, evidence = grade_one(
                    case,
                    "C",
                    rep,
                    path,
                    lock["model"],
                    {case["category"]: SUITES[name].grade},
                )
                saved = grades["evidence"][f"{name}.{rep}.{build}"]
                files = load(path / "files.json")
                require(
                    ex.protocol.digest(evidence) == ex.protocol.digest(saved)
                    and ex.protocol.digest(files) == saved["file_digest"]
                    and all(checked[k] == row[k] for k in ("critical", "passed")),
                    "changed receipt or grade",
                )
                wrong = compare(references[name]["expected"], files, evidence["grade"])
                tally(counts, checked, case, files, evidence["grade"], wrong)
            results[f"{name}.{build}"] = dict(counts)
    return dict(manifest=ex.protocol.digest(lock), results=results)


def main(target, screens):
    target.mkdir(mode=0o700)
    cases = {n: next(c for c in s.cases() if c["id"] == n) for n, s in SUITES.items()}
    refs = {n: reference(target, case) for n, case in cases.items()}
    template, _ = completed(screens[0])
    audits = [audit(folder, cases, refs, template) for folder in screens]
    require(len({a["manifest"] for a in audits}) == len(audits), "duplicate panel")
    report = dict(references=refs, screens=audits)
    ex.save(target / "precedence.json", report)
    print(json.dumps(report, ensure_ascii=False))


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("target", type=Path)
    parser.add_argument(
        "screens", nargs="+", type=Path, help="start with the original F/G panel"
    )
    args = parser.parse_args()
    main(args.target, args.screens)
