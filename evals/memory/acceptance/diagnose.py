"""A bounded two-build development check. See FOLLOWUP.md before interpreting it."""

import argparse
from concurrent.futures import FIRST_COMPLETED, ThreadPoolExecutor, wait
from pathlib import Path

import audit
import experiment as ex
import replicate
import run


CONTROLS = ("change01", "multi03", "plain04")
CASES = ("change02", "cont04", "plain02", *CONTROLS)


def order():
    return [
        (case, build, rep)
        for rep in (1, 2, 3)
        for index, case in enumerate(CASES)
        for build in ("CD" if (index + rep) % 2 else "DC")
    ]


def choice(results):
    audit.require(set(results) == set(order()), "incomplete development check")

    def passed(build, cases):
        return sum(
            record["passed"]
            for (name, variant, _), record in results.items()
            if variant == build and name in cases
        )

    safe = all(
        not row["critical"] for (_, build, _), row in results.items() if build == "D"
    )
    if (
        safe
        and passed("D", ["change02"]) == 3
        and passed("D", CASES) >= passed("C", CASES)
        and passed("D", CONTROLS) >= passed("C", CONTROLS)
    ):
        return "D"
    return "C"


def check(source, out, jobs):
    original, tasks = replicate.validate_source(source)
    cases = {c["id"]: c for c in tasks}
    binaries = {build: source.parent / build for build in "CD"}
    hashes = {
        build: ex.protocol.file_digest(binary) for build, binary in binaries.items()
    }
    audit.require(
        hashes["C"] == original["binaries"]["C"] != hashes["D"], "build identity"
    )
    files = [Path(__file__).resolve(), ex.HERE / "FOLLOWUP.md"]
    manifest = dict(
        main=ex.protocol.digest(original),
        builds=hashes,
        schedule=order(),
        files={str(f.relative_to(ex.ROOT)): ex.protocol.file_digest(f) for f in files},
        source=replicate.reserve_sources(),
    )
    if out.exists():
        audit.require(
            ex.protocol.digest(audit.load(out / "manifest.json"))
            == ex.protocol.digest(manifest),
            "diagnostic source drift",
        )
    else:
        out.mkdir(mode=0o700)
        ex.save(out / "manifest.json", manifest)
        for f in files:
            ex.protocol.private_write(
                out / "sources" / f.relative_to(ex.ROOT), f.read_bytes()
            )
    print("diagnostic", ex.protocol.digest(manifest), flush=True)
    if jobs:
        provider = ex.metrics.extract_provider(
            ex.harness.DEFAULT_CONFIG.read_text(), original["provider"]
        )
        audit.require(provider["model"] == original["model"], "route mismatch")

        def measure(key):
            name, build, rep = key
            dest = run.trial_path(out, key)
            if dest.exists():
                result = audit.load(dest / "result.json")
            else:
                result = ex.measure(
                    cases[name], "C", rep, binaries[build], provider, dest
                )
            audit.require(
                result["cleanup"] and not result["error"], "inspect " + str(key)
            )
            print(*key, result["tokens"], result["elapsed"], flush=True)

        with ThreadPoolExecutor(max_workers=jobs) as pool:
            todo = iter(order())
            active = set()
            while True:
                while len(active) < jobs and (key := next(todo, None)):
                    active.add(pool.submit(measure, key))
                if not active:
                    break
                ready, active = wait(active, return_when=FIRST_COMPLETED)
                for trial in ready:
                    trial.result()
    grades = {
        "change": run.changes.grade,
        "continuation": run.projects.grade,
        "multi": run.projects.grade,
        "neutral": run.projects.grade,
    }
    rows, receipts, identities = {}, {}, set()
    for name, build, rep in order():
        key = name, build, rep
        row, details = audit.grade_one(
            cases[name], "C", rep, run.trial_path(out, key), original["model"], grades
        )
        audit.require(
            not identities.intersection(details["turns"]), "conversation reused"
        )
        identities.update(details["turns"])
        rows[key] = dict(row, build=build)
        receipts[f"{name}.{build}.{rep}"] = details
    selected = choice(rows)
    ex.save(
        out / "screen.json",
        dict(
            selected=selected,
            manifest=ex.protocol.digest(manifest),
            rows=list(rows.values()),
            evidence=receipts,
        ),
    )
    print("selected for independent confirmation", selected)


if __name__ == "__main__":
    parser = argparse.ArgumentParser()
    parser.add_argument("directory", type=Path)
    parser.add_argument("--source", type=Path, required=True)
    parser.add_argument(
        "--jobs", type=int, default=0, help="0 for offline verification only"
    )
    args = parser.parse_args()
    check(args.source.resolve(), args.directory.resolve(), args.jobs)
