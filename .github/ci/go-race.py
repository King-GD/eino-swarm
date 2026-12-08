#!/usr/bin/env python3
"""One lane of the Go race test split used by .github/workflows/pr-verify.yml.

`go test -race -cover ./...` no longer fits one job or a single runner family:
cross-platform packages run much faster and without queue contention on Linux,
while macOS-specific desktop/recovery/update/lease packages and darwin-only
engine tests stay on macOS. Splitting a package or the tree is only safe when a
lost or duplicated package or test is loud, so every plan comes from `go list`
and `go test -list` and the `-json` stream of each run is checked against it.

Usage:
  go-race.py --supports-lane <lane>
  go-race.py <engine-1|engine-2|engine-3|store|rest|darwin-cli|darwin-pkg> <evidence-dir>

The working directory must be the candidate checkout. Only the standard library is
used and nothing is read from the candidate tree except through Go's own tools and
the darwin-only test files `go list` reports, so the workflow runs it from a
separate read-only checkout of the revision that owns the workflow. Its own plan
and raw run files are written 0600, which leaves the umask the Go child inherits
untouched.
"""

import json
import os
import re
import subprocess
import sys
import time
from collections import Counter

ENGINE = "./internal/engine"
CLI = "./cmd/zwai"
FRONTEND = "./frontend"
DESKTOP = "./internal/desktop"
DESKTOP_PACK = "./internal/desktop/pack"
UPDATE = "./internal/update"
LEASE = "./internal/lease"
STORE = "./internal/store"
BACKUP = "./internal/backup"
SERVER = "./internal/server"
# Tests in cross-platform packages whose assertions intentionally require macOS
# behavior (e.g. desktop update checks that return "unsupported" on Linux).
# They are skipped only on the Linux `rest` server suite and verified on `darwin`.
DARWIN_ONLY_SERVER_TESTS = ("TestUntaggedBuildDoesNotOfferAnUpdate",)

INVENTORY = "^(Test|Fuzz|Example)"
# `go test -list` also prints diagnostics ("program not built with -cover") and a
# trailing "ok <pkg>" line; a name is one token with a test prefix and no slash.
# \w keeps the Unicode letters and digits Go allows in an identifier.
NAME = re.compile(r"(Test|Fuzz|Example)\w*")
FUNC_DECL = re.compile(r"^func\s+((?:Test|Fuzz|Example)\w*)\s*\(", re.MULTILINE)
TIMEOUT = "25m"
ENGINE_LANES = ("engine-1", "engine-2", "engine-3")
DARWIN_LANES = ("darwin-cli", "darwin-pkg")
LANES = (*ENGINE_LANES, "store", "rest", *DARWIN_LANES)


def say(message):
    print("go-race: " + message, flush=True)


def capture(args, env=None):
    """Run one go command and return its stdout, or stop with its diagnostics."""
    proc = subprocess.run(["go", *args], capture_output=True, text=True, env=env)
    if proc.returncode != 0:
        raise SystemExit("go " + " ".join(args) + " failed: " + (proc.stderr.strip() or proc.stdout.strip())[-2000:])
    return proc.stdout


def resolve_anchor(packages, suffix, required=True):
    matches = [pkg for pkg in packages if pkg.endswith("/" + suffix.strip("./"))]
    if len(matches) == 1:
        return matches[0]
    if not matches and not required:
        return None
    raise SystemExit("anchor %s matched %d packages: %r" % (suffix, len(matches), matches))


def list_test_files(package, goos=None):
    env = None
    if goos is not None:
        env = dict(os.environ, GOOS=goos, CGO_ENABLED="0")
    out = capture(["list", "-f", "{{.TestGoFiles}}::{{.XTestGoFiles}}", package], env=env).strip()
    t1, t2 = out.split("::", 1)
    files = set()
    for part in (t1, t2):
        for name in part.strip("[]").split():
            if name:
                files.add(name)
    return files


def discover_darwin_engine_tests(engine_pkg):
    """Find every Test/Fuzz/Example declared in darwin-only test files of engine."""
    darwin_files = list_test_files(engine_pkg, goos=None)
    linux_files = list_test_files(engine_pkg, goos="linux")
    darwin_only_files = sorted(darwin_files - linux_files)
    if not darwin_only_files:
        return [], [], []
    engine_dir = capture(["list", "-f", "{{.Dir}}", engine_pkg]).strip()
    parsed = []
    for filename in darwin_only_files:
        path = os.path.join(engine_dir, filename)
        with open(path, encoding="utf-8") as handle:
            source = handle.read()
        for match in FUNC_DECL.finditer(source):
            name = match.group(1)
            if name != "TestMain":
                parsed.append(name)
    parsed = sorted(set(parsed))
    if not parsed:
        raise SystemExit("darwin-only test files %r in %s declared no Test/Fuzz/Example functions" % (
            darwin_only_files, engine_pkg))
    listing = capture(["test", "-race", "-cover", "-list", INVENTORY, engine_pkg])
    inventory = sorted(line.strip() for line in listing.splitlines() if NAME.fullmatch(line.strip()))
    if len(inventory) != len(set(inventory)):
        raise SystemExit("go test -list %s reported a duplicated test name" % engine_pkg)
    missing = sorted(set(parsed) - set(inventory))
    if missing:
        raise SystemExit("darwin-only tests %r in %s were not listed by go test -list" % (missing, engine_pkg))
    return darwin_only_files, parsed, inventory


def plan(lane):
    """Resolve package ownership and, for split/darwin lanes, exact test names."""
    if lane in DARWIN_LANES and sys.platform != "darwin":
        raise SystemExit("lane %s requires macOS (current platform: %s)" % (lane, sys.platform))

    packages = [line for line in capture(["list", "./..."]).splitlines() if line]
    engine = resolve_anchor(packages, ENGINE)
    cli = resolve_anchor(packages, CLI)
    frontend = resolve_anchor(packages, FRONTEND)
    desktop = resolve_anchor(packages, DESKTOP)
    desktop_pack = resolve_anchor(packages, DESKTOP_PACK, required=(lane in DARWIN_LANES))
    update = resolve_anchor(packages, UPDATE)
    lease = resolve_anchor(packages, LEASE)
    store = resolve_anchor(packages, STORE)
    backup = resolve_anchor(packages, BACKUP)
    server = resolve_anchor(packages, SERVER)

    darwin_cli_owned = [cli]
    darwin_pkg_owned = [pkg for pkg in (frontend, desktop, desktop_pack, update, lease) if pkg]
    darwin_owned = [*darwin_cli_owned, *darwin_pkg_owned]
    store_owned = [store, backup]

    info = {
        "lane": lane,
        "platform": sys.platform,
        "packages": [],
        "engine": engine,
        "server": server,
        "inventory": [],
        "tests": [],
        "filter": None,
        "engine_darwin_files": [],
        "engine_darwin_tests": [],
        "engine_darwin_filter": None,
        "server_darwin_tests": [],
        "server_darwin_filter": None,
        "server_skip_filter": None,
    }

    if lane in ENGINE_LANES:
        shard_idx = ENGINE_LANES.index(lane)
        shard_count = len(ENGINE_LANES)
        start = time.monotonic()
        listing = capture(["test", "-race", "-cover", "-list", INVENTORY, engine])
        names = [line.strip() for line in listing.splitlines() if NAME.fullmatch(line.strip())]
        inventory = sorted(names)
        if not inventory:
            raise SystemExit("go test -list %s reported no Test/Fuzz/Example names" % engine)
        if len(inventory) != len(set(inventory)):
            raise SystemExit("go test -list %s reported a duplicated test name" % engine)
        # Alternating sorted positions across 3 lanes: deterministic, disjoint
        # and complete without relying on an external timing table.
        assigned = inventory[shard_idx::shard_count]
        if not assigned:
            raise SystemExit("lane %s owns no tests of %s" % (lane, engine))
        info.update(packages=[engine], inventory=inventory, tests=assigned)
        info["filter"] = "^(" + "|".join(re.escape(name) for name in assigned) + ")$"
        say("lane=%s phase=inventory package=%s names=%d assigned=%d duration_ms=%d" % (
            lane, engine, len(inventory), len(assigned), int((time.monotonic() - start) * 1000)))
    elif lane == "store":
        info["packages"] = store_owned
    elif lane == "darwin-cli":
        info["packages"] = darwin_cli_owned
    elif lane == "darwin-pkg":
        info["packages"] = darwin_pkg_owned
        start = time.monotonic()
        darwin_files, darwin_tests, inventory = discover_darwin_engine_tests(engine)
        info["engine_darwin_files"] = darwin_files
        info["engine_darwin_tests"] = darwin_tests
        if darwin_tests:
            info["engine_darwin_filter"] = "^(" + "|".join(re.escape(name) for name in darwin_tests) + ")$"
            say("lane=%s phase=darwin-engine-inventory package=%s files=%d tests=%d inventory=%d duration_ms=%d" % (
                lane, engine, len(darwin_files), len(darwin_tests), len(inventory),
                int((time.monotonic() - start) * 1000)))
        if DARWIN_ONLY_SERVER_TESTS:
            srv_filter = "^(" + "|".join(re.escape(name) for name in DARWIN_ONLY_SERVER_TESTS) + ")$"
            srv_listing = capture(["test", "-race", "-cover", "-list", srv_filter, server])
            srv_found = sorted(line.strip() for line in srv_listing.splitlines() if NAME.fullmatch(line.strip()))
            missing_srv = sorted(set(DARWIN_ONLY_SERVER_TESTS) - set(srv_found))
            if missing_srv:
                raise SystemExit("darwin-only server tests %r were not listed in %s" % (missing_srv, server))
            info["server_darwin_tests"] = srv_found
            info["server_darwin_filter"] = srv_filter
    else:  # rest
        excluded = set(darwin_owned) | set(store_owned) | {engine, server}
        info["packages"] = [pkg for pkg in packages if pkg not in excluded]
        if not info["packages"]:
            raise SystemExit("the rest lane has no packages")
        if DARWIN_ONLY_SERVER_TESTS:
            info["server_skip_filter"] = "^(" + "|".join(re.escape(name) for name in DARWIN_ONLY_SERVER_TESTS) + ")$"
    return info


def consume(line, stats):
    try:
        event = json.loads(line)
    except json.JSONDecodeError:
        stats["unparsed"] += 1
        return
    action, package, test = event.get("Action"), event.get("Package"), event.get("Test")
    if action in ("output", "build-output"):
        if action == "build-output":
            package = event.get("ImportPath")
        if test is None or action == "build-output":
            stats["pkg_out"].setdefault(package, []).append(event.get("Output", ""))
        else:  # subtests inherit their parent's result, so the output stays with it
            stats["test_out"].setdefault((package, test.split("/")[0]), []).append(event.get("Output", ""))
    elif action == "run" and test and "/" not in test:
        stats["ran"][(package, test)] += 1
    elif action in ("pass", "fail", "skip") and test and "/" not in test:
        stats["done"][(package, test)] += 1
        stats["actions"][(package, test)] = action
    elif action in ("pass", "fail", "skip") and test is None:
        # Only a record without a Test is a package conclusion; a nested subtest
        # terminal event must never stand in for it.
        stats["pkg"].setdefault(package, (action, event.get("Elapsed") or 0.0))
        stats["pkg_events"][package] += 1


def verify_run(packages, filtered_pkg, assigned_tests, stats, status):
    """Every check assumes Go succeeded; a failing run keeps Go's own verdict."""
    if status != 0:
        return []
    planned, reported = set(packages), set(stats["pkg"])
    findings = ["package %s has no terminal pass/fail/skip record" % pkg for pkg in sorted(planned - reported)]
    findings += ["package %s reported a result but is not in this lane" % pkg for pkg in sorted(reported - planned)]
    findings += ["package %s reported %d terminal records" % (pkg, n)
                 for pkg, n in sorted(stats["pkg_events"].items()) if n > 1]
    if assigned_tests:
        assigned = set(assigned_tests)
        ran = {name: n for (pkg, name), n in stats["ran"].items() if pkg == filtered_pkg}
        done = {name: n for (pkg, name), n in stats["done"].items() if pkg == filtered_pkg}
        findings += ["planned test %s never started" % name for name in sorted(assigned - set(ran))]
        findings += ["planned test %s has no terminal record" % name for name in sorted(assigned - set(done))]
        findings += ["test %s ran but is not in this lane" % name for name in sorted(set(ran) - assigned)]
        findings += ["test %s reported a result but is not in this lane" % name for name in sorted(set(done) - assigned)]
        findings += ["test %s started %d times" % (name, n) for name, n in sorted(ran.items()) if n > 1]
        findings += ["test %s reported %d terminal records" % (name, n) for name, n in sorted(done.items()) if n > 1]
    return findings


def verify(info, stats, status):
    """Backward-compatible wrapper verifying the primary package/test run."""
    return verify_run(info["packages"], info["engine"], info["tests"], stats, status)


def private(path):
    """Create or truncate one evidence file 0600; the Go child's umask stays as it is."""
    return os.fdopen(os.open(path, os.O_WRONLY | os.O_CREAT | os.O_TRUNC, 0o600), "w")


def run_go_test(lane, tag, packages, test_filter, assigned_tests, filtered_pkg, evidence, cover_name, json_name, stderr_name, skip_filter=None):
    cover = os.path.join(evidence, cover_name)
    args = ["test", "-race", "-cover", "-count=1", "-timeout", TIMEOUT, "-coverprofile", cover]
    if test_filter:
        args += ["-run", test_filter]
    if skip_filter:
        args += ["-skip", skip_filter]
    args += ["-json", *packages]
    stats = {"pkg": {}, "pkg_events": Counter(), "ran": Counter(), "done": Counter(), "actions": {},
             "pkg_out": {}, "test_out": {}, "unparsed": 0}
    start = time.monotonic()
    stderr_path = os.path.join(evidence, stderr_name)
    with private(os.path.join(evidence, json_name)) as log, private(stderr_path) as stderr_log:
        proc = subprocess.Popen(["go", *args], stdout=subprocess.PIPE, stderr=stderr_log, text=True)
        for line in proc.stdout:
            log.write(line)
            consume(line, stats)
        status = proc.wait()
    if status < 0:  # killed by a signal: a failure, never a success
        status = 1
    elapsed = int((time.monotonic() - start) * 1000)
    if os.path.isfile(cover):
        os.chmod(cover, 0o600)  # `go test` created it; a coverage profile is evidence too
    if os.path.getsize(stderr_path):
        with open(stderr_path) as handle:
            sys.stdout.write(handle.read())

    # Package completion times, then failure output verbatim; the JSON log keeps
    # everything else.
    for package, (action, seconds) in sorted(stats["pkg"].items()):
        say("lane=%s suite=%s package=%s result=%s elapsed_s=%.1f" % (lane, tag, package, action, seconds))
        if action == "fail":
            sys.stdout.write("".join(stats["pkg_out"].get(package, [])))
    for (package, name), action in sorted(stats["actions"].items()):
        if action == "fail":
            sys.stdout.write("".join(stats["test_out"].get((package, name), [])))

    findings = verify_run(packages, filtered_pkg, assigned_tests, stats, status)
    if status == 0 and not os.path.isfile(cover):
        findings.append("coverage profile %s is missing" % cover)
    counted = "packages_reported=%d/%d" % (len(stats["pkg"]), len(packages))
    if assigned_tests:  # only a filtered suite has a planned test count to compare
        counted += " tests_reported=%d/%d" % (len(stats["done"]), len(assigned_tests))
    say("lane=%s suite=%s phase=done exit=%d duration_ms=%d %s unparsed_events=%d findings=%d" % (
        lane, tag, status, elapsed, counted, stats["unparsed"], len(findings)))
    return status, findings


def main(argv):
    if len(argv) == 2 and argv[0] == "--supports-lane":
        return 0 if argv[1] in LANES else 2
    if len(argv) != 2 or argv[0] not in LANES:
        raise SystemExit("usage: go-race.py <%s> <evidence-dir>" % "|".join(LANES))
    lane, evidence = argv
    os.makedirs(evidence, exist_ok=True)
    info = plan(lane)
    plan_path = os.path.join(evidence, "plan.json")
    with private(plan_path) as handle:
        handle.write(json.dumps(info, indent=2, sort_keys=True) + "\n")
    say("lane=%s phase=plan packages=%d inventory=%d tests=%d darwin_engine_tests=%d filter_len=%d plan=%s" % (
        lane, len(info["packages"]), len(info["inventory"]), len(info["tests"]),
        len(info["engine_darwin_tests"]), len(info["filter"] or ""), plan_path))

    status, findings = run_go_test(
        lane, "main", info["packages"], info["filter"], info["tests"], info["engine"],
        evidence, "cover-" + lane + ".out", "go-test-json.log", "go-test-stderr.log",
    )

    if info["engine_darwin_tests"]:
        eng_status, eng_findings = run_go_test(
            lane, "darwin-engine", [info["engine"]], info["engine_darwin_filter"],
            info["engine_darwin_tests"], info["engine"], evidence,
            "cover-darwin-engine.out", "go-test-engine-darwin-json.log", "go-test-engine-darwin-stderr.log",
        )
        if status == 0:
            status = eng_status
        findings.extend(eng_findings)

    if info["server_darwin_tests"]:
        srv_status, srv_findings = run_go_test(
            lane, "darwin-server", [info["server"]], info["server_darwin_filter"],
            info["server_darwin_tests"], info["server"], evidence,
            "cover-darwin-server.out", "go-test-server-darwin-json.log", "go-test-server-darwin-stderr.log",
        )
        if status == 0:
            status = srv_status
        findings.extend(srv_findings)

    if lane == "rest":
        srv_status, srv_findings = run_go_test(
            lane, "server", [info["server"]], None, [], info["server"], evidence,
            "cover-rest-server.out", "go-test-server-json.log", "go-test-server-stderr.log",
            skip_filter=info["server_skip_filter"],
        )
        if status == 0:
            status = srv_status
        findings.extend(srv_findings)

    for finding in findings[:20]:
        print("::error title=go-race %s verification::%s" % (lane, finding), flush=True)
    if len(findings) > 20:
        say("lane=%s phase=done suppressed_findings=%d" % (lane, len(findings) - 20))
    if status:  # a real Go status is the lane's status, never replaced
        return status
    return 3 if findings else 0


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
