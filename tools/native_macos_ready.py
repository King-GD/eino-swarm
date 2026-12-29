"""Host preparation under the existing VM lease. Never sends host keystrokes."""

import os
from pathlib import Path
import time
import uuid

import native_macos_access as access
from native_macos_case import save_json


def managed_inputs(profile, session):
    """Opt in by installing a private adapter beside the profile."""
    directory = Path(profile).parent
    adapter = directory / "release-session"
    if session and Path(session) != adapter or not os.path.lexists(adapter):
        return []
    files = [adapter, directory / "login-reference.png"]
    for path in [directory, *files]:
        info = path.lstat()
        if (
            not path.is_absolute()
            or path.is_symlink()
            or info.st_uid != os.getuid()
            or info.st_mode & 0o077
            or path != directory
            and not path.is_file()
        ):
            raise ValueError("Expected private owner-only session inputs")
    if not os.access(adapter, os.X_OK):
        raise ValueError("Session adapter not executable")
    return files


def checked(argv, evidence, timeout=30):
    result = access.run(argv, timeout)
    save_json(evidence, result)
    if result["exit_code"] != 0 or result["timed_out"] or result["stderr"].strip():
        raise RuntimeError("UTM control failed; inspect " + str(evidence))
    return result["stdout"].strip()


def status(profile, evidence):
    rows = checked(["utmctl", "list"], evidence).splitlines()[1:]
    target = str(uuid.UUID(profile["vm_id"]))
    matches = []
    for row in rows:
        identifier, state, name = row.split(None, 2)
        same = str(uuid.UUID(identifier)) == target
        if same or name == profile["vm_name"]:
            if not same or name != profile["vm_name"] or name != "ci-macOS":
                raise ValueError("Ambiguous UTM guest identity")
            matches.append(state)
    if len(matches) != 1:
        raise ValueError("Expected one pinned ci-macOS guest")
    return matches[0]


FILL = """
tell application "System Events" to tell process "UTM"
    if (count of (windows whose name is "ci-macOS")) is not 1 then error "ambiguous console"
    set frontmost to true
    perform action "AXRaise" of window "ci-macOS"
    delay 0.5
    if not frontmost or name of front window is not "ci-macOS" then error "wrong window"
    click menu item "Fill" of menu "Window" of menu bar 1
end tell
"""

DISPLAY = """/usr/bin/swift -e 'import CoreGraphics
let d = CGMainDisplayID()
print(CGDisplayPixelsWide(d),CGDisplayPixelsHigh(d))'"""


def ensure_display(pool, profile, ssh, folder):
    for attempt in range(12):
        width, height = map(int, pool.remote(ssh, DISPLAY, timeout=45).split())
        save_json(folder / f"display-{attempt}.json", dict(width=width, height=height))
        if width >= 1280 and height >= 720:
            return
        if attempt == 0:
            if status(profile, folder / "before-fill.json") != "started":
                raise RuntimeError("UTM target stopped")
            checked(["osascript", "-e", FILL], folder / "fill.json")
        time.sleep(1)
    raise RuntimeError("Guest display too small for the conversation sidebar")


def boot(profile, folder):
    """Restart the control app only if it exited, never kill another VM."""
    for attempt in range(2):
        suffix = "" if not attempt else "-retry"
        checked(["open", "-a", "UTM"], folder / f"activate{suffix}.json")
        checked(
            [
                "osascript",
                "-e",
                'tell application "System Events" to tell process "UTM" to set frontmost to true',
            ],
            folder / f"foreground{suffix}.json",
        )
        try:
            checked(
                ["utmctl", "start", profile["vm_id"]],
                folder / f"boot{suffix}.json",
                180,
            )
            return
        except RuntimeError:
            alive = checked(
                ["osascript", "-e", 'application id "com.utmapp.UTM" is running'],
                folder / f"controller{suffix}.json",
            )
            if attempt or alive != "false":
                raise
            checked(["open", "-a", "UTM"], folder / "reopen.json")
            if status(profile, folder / "after-reopen.json") != "stopped":
                raise


def prepare(pool, profile, folder):
    state = status(profile, folder / "before-boot.json")
    if state == "stopped":
        boot(profile, folder)
    elif state != "started":
        raise RuntimeError("Refusing to change UTM state " + state)
    end = time.monotonic() + 150
    attempt = 0
    while True:
        probe = folder / f"connection-{attempt}"
        probe.mkdir(mode=0o700)
        try:
            ssh = pool.connect(profile, probe)
            break
        except RuntimeError as exc:
            save_json(probe / "blocked.json", dict(error=str(exc)))
            if (
                str(exc)
                not in ("UTM guest unavailable", "pinned ci-macOS identity unavailable")
                or time.monotonic() >= end
            ):
                raise
            time.sleep(min(2 ** min(attempt, 3), 8))
            attempt += 1
    wait_console(pool, ssh, profile, folder)
    ensure_display(pool, profile, ssh, folder)
    return ssh


CONSOLE = """set -e
stat -f %u /dev/console
/usr/sbin/ioreg -a -n Root -d1 | /usr/bin/python3 -c '
import sys,plistlib
root = plistlib.loads(sys.stdin.buffer.read())
active = [s for s in root["IOConsoleUsers"] if s.get("kCGSSessionOnConsoleKey")]
if len(active) > 1:
    raise ValueError("ambiguous console")
s = active[0] if active else {}
print(s.get("kCGSSessionUserIDKey", -1), s.get("kCGSessionLoginDoneKey", False),
      s.get("CGSSessionScreenIsLocked", "unknown"))'
if /usr/bin/pgrep -x -u "$(id -u)" Dock >/dev/null; then echo yes; else echo no; fi
"""


def console(pool, ssh, profile):
    uid, active, logged, locked, dock = pool.remote(ssh, CONSOLE).decode().split()
    # During boot /dev/console and IOConsoleUsers can change at different
    # times. A mismatch is observable but never authorizes login or input.
    return dict(
        uid=int(uid),
        active=int(active),
        logged=logged,
        locked=locked,
        dock=dock,
        ready=int(uid) == int(active) == profile["uid"]
        and logged == "True"
        and dock == "yes",
    )


def wait_console(pool, ssh, profile, folder):
    end = time.monotonic() + 180
    attempt = 0
    while True:
        row = console(pool, ssh, profile)
        save_json(folder / f"console-probe-{attempt}.json", row)
        if row["ready"]:
            return
        if time.monotonic() >= end:
            raise TimeoutError("Guest login session and Dock did not become ready")
        time.sleep(3)
        attempt += 1


def admit(pool, ssh, profile, folder, wait):
    """Re-check after transfer and login, before starting any scenario timer."""
    if not pool.wait_capacity(
        ssh, folder, wait, stable=True, filename="desktop-capacity.jsonl", quiet=30
    ):
        raise TimeoutError("Desktop capacity unavailable before submission")
    row = console(pool, ssh, profile)
    width, height = map(int, pool.remote(ssh, DISPLAY).split())
    save_json(folder / "admission.json", dict(row, width=width, height=height))
    if (
        not row["ready"]
        or row["locked"] not in ("False", "unknown")
        or width < 1280
        or height < 720
    ):
        raise RuntimeError("Desktop identity, lock or size changed before submission")


def retire(pool, ssh, folder, stage, job):
    """Only a successful one-shot actor can retire its own staging tree."""
    import hashlib
    import json
    import re

    record = json.loads((folder / "stage.json").read_bytes())
    if (
        not re.fullmatch(r"/tmp/zwai-smoke\.[a-zA-Z0-9]{8}", stage)
        or record["path"] != stage
        or record["sha256"]
        != hashlib.sha256((folder / "input.tar").read_bytes()).hexdigest()
        or not re.fullmatch("[a-f0-9]{32}", job["request"])
    ):
        raise ValueError("Guest stage changed")
    done = json.loads((folder / "done.json").read_bytes())
    if done.get("passed") is not True or any(done.get(k) != v for k, v in job.items()):
        raise ValueError("Guest job incomplete")
    script = """import fcntl, hashlib, json, os, shutil
from pathlib import Path
stage, expected, job, done = json.loads(input())
p = Path(stage)
if p.is_symlink() or p.stat().st_uid != os.getuid() or p.stat().st_mode & 0o077:
    raise ValueError("unsafe stage")
with (p / 'actor.lock').open('rb') as lock:
    fcntl.flock(lock, fcntl.LOCK_EX | fcntl.LOCK_NB)
    if (hashlib.sha256((p/'input.tar').read_bytes()).hexdigest() != expected
        or json.loads((p/'service.json').read_bytes())['generation'] != job['generation']
        or sorted(q.name for q in (p/'inbox').iterdir()) != [job['request']+'.claimed']
        or json.loads((p/'results'/job['request']/'done.json').read_bytes()) != done):
        raise ValueError("different stage or live job")
    shutil.rmtree(p)
print("removed")
"""
    import shlex

    data = json.dumps([stage, record["sha256"], job, done]).encode()
    if (
        pool.remote(ssh, "/usr/bin/python3 -B -c " + shlex.quote(script), data)
        != b"removed"
    ):
        raise RuntimeError("Guest stage cleanup unconfirmed")
    save_json(
        folder / "retired.json", dict(request=job["request"], stage=stage, removed=True)
    )
