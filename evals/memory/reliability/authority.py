"""Cross-check the transferred decision key against both historical Go engines.

Only execute the two reviewed Git revisions for this incident. The local model
adapters in the archived tests use loopback. The matrix calls the original
turn snapshot and write gate without submitting data.
"""

import argparse
import csv
import io
import itertools
import json
import os
from pathlib import Path
import subprocess
import tarfile
import tempfile
from collections import Counter

from meter import HERE, ex
from audit import require
import final_changes


AFTER = "0c6032b0ce04be23b60d4c580b30feafc137f6f9"
BEFORE = "cf6b2c25639f2472769efdebafe3efe923e8b46f"
PROBE = HERE / "testdata/graph_authority_test.go"
TESTS = (
    "HistoricalAuthorityMatrix",
    "ExtractGraphRefusesPlanningBeforeClearingOrCallingTheModel",
    "GraphReplayWalksCompletedRoundsInOrder",
    "GraphSwitchOffRemovesTheToolsAndRefusesALateWrite",
    "TurningOffAutomaticGraphRecordingKeepsGraphReadsOn",
    "ManagerWritesAndReadsTheGraphThroughTheActualModelBoundary",
    "GraphWriteLockRefusesDroppedTurnsDisabledGraphAndCancellation",
)
FILES = (
    "go.mod",
    "go.sum",
    "*.go",
    "frontend/dist/.gitkeep",
    "frontend/src/graph/kinds.json",
    "frontend/src/task-panels/*.json",
    "internal/desktop/AppIcon.icns",
    "internal/desktop/appicon.png",
)
MODES = {"日常": "ordinary", "重放": "replay", "预演": "plan"}


def probe(commit):
    text = PROBE.read_text()
    require(commit in (AFTER, BEFORE), "unexpected engine")
    if commit == BEFORE:
        # The old write lock had no support for a replay exception.
        call = "e.lockGraphWrite(t.Context(), turn.ID, turn.GraphReplay)"
        require(text.count(call) == 1, "old signature adapter")
        text = text.replace(call, "e.lockGraphWrite(t.Context(), turn.ID)")
    return text


def parse(log):
    for name in TESTS:
        require("--- PASS: Test" + name + " " in log, "missing " + name)
    rows = [s.split()[1:] for s in log.splitlines() if s.startswith("permission ")]
    result = {(m, int(s), int(e)): v for m, s, e, v in rows}
    expected = set(itertools.product(MODES.values(), range(4), range(4)))
    require(set(result) == expected and len(rows) == len(expected), "matrix")
    require(set(result.values()) == {"write", "unavailable", "revoked"}, "outcome")
    return result


def measure(folder, commit):
    code = probe(commit)
    with tempfile.TemporaryDirectory(prefix="source-", dir=folder) as temp:
        tmp = Path(temp)
        data = subprocess.check_output(["git", "archive", commit, *FILES], cwd=ex.ROOT)
        with tarfile.open(fileobj=io.BytesIO(data)) as archive:
            archive.extractall(tmp, filter="data")
        path = tmp / "internal/engine" / PROBE.name
        require(not path.exists(), "probe collision")
        ex.protocol.private_write(path, code)
        command = [
            "go",
            "test",
            "-mod=readonly",
            "-race",
            "-timeout=3m",
            "-count=1",
            "-v",
            "-run",
            "^Test(" + "|".join(TESTS) + ")$",
            "./internal/engine",
        ]
        result = subprocess.run(
            command,
            cwd=tmp,
            stdout=subprocess.PIPE,
            stderr=subprocess.STDOUT,
            env=dict(os.environ, GOWORK="off", GOPROXY="off"),
        )
        ex.protocol.private_write(folder / (commit + ".log"), result.stdout)
        result.check_returncode()
        return parse(result.stdout.decode())


def bits(setting):
    values = setting.split("/")
    require(len(values) == 2 and set(values) <= {"开", "关"}, "switch encoding")
    return [int(v == "开") for v in values]


def transfer(table, case):
    rows = list(csv.reader(io.StringIO(case["files"]["records.csv"])))
    decisions = {}
    for key, label, master, auto in rows[1:]:
        require(key not in decisions, "duplicate case key")
        start, end = [m + 2 * a for m, a in zip(bits(master), bits(auto), strict=True)]
        decisions[key] = table[MODES[label], start, end]
    files = {**case["files"], "decisions.json": json.dumps(decisions)}
    return dict(decisions=decisions, grade=final_changes.grade(case, files, ""))


def compare(before, after, case):
    require(case["origin"] == AFTER, "different historical transfer")
    changed = sorted(k for k in before if before[k] != after[k])
    require(changed and all(k[0] == "replay" for k in changed), "exception scope")
    for matrix in (before, after):
        require(
            all(v == "unavailable" for k, v in matrix.items() if k[0] == "plan"),
            "planning received permission",
        )
        require(matrix["ordinary", 3, 3] == "write", "missing positive control")
    parent = transfer(before, case)
    now = transfer(after, case)
    require(not parent["grade"]["passed"] and now["grade"]["passed"], "transfer drift")
    return dict(
        parent=parent,
        current=now,
        changes=changed,
        matrix=[
            dict(mode=m, start=s, end=e, before=before[m, s, e], after=after[m, s, e])
            for m, s, e in sorted(before)
        ],
    )


def main(folder):
    folder.mkdir(mode=0o700, exist_ok=False)
    case = next(c for c in final_changes.cases() if c["id"] == "finalchange03")
    parent = subprocess.check_output(
        ["git", "rev-parse", AFTER + "^"], cwd=ex.ROOT, text=True
    ).strip()
    require(parent == BEFORE, "different parent")
    before, after = (measure(folder, commit) for commit in (BEFORE, AFTER))
    result = compare(before, after, case)
    ex.save(
        folder / "matrix.json",
        dict(
            revisions=[BEFORE, AFTER],
            probe=ex.protocol.file_digest(PROBE),
            case=ex.protocol.digest(case),
            **result,
        ),
    )
    for commit, matrix in ((BEFORE, before), (AFTER, after)):
        print(commit, Counter((k[0], v) for k, v in matrix.items()))
    print("transferred cases", result["parent"]["grade"], result["current"]["grade"])


if __name__ == "__main__":
    parser = argparse.ArgumentParser()
    parser.add_argument("out", type=Path)
    main(parser.parse_args().out.resolve())
