"""Exercise the packaged fence across a real simulator-wide appearance change."""
import argparse
import hashlib
import json
import os
from pathlib import Path
import subprocess
import sys
import tempfile
import threading


CASE = "testNativeCppFenceRetainsSourceAndCopyAcrossThemes"
MARKER = "Added attachment named 'cpp-fence-light-copied-accessibility'"
SOURCE = b'const char* title = "<tag>"; // note\nreturn 0;'


def sim(*args, timeout=30):
    return subprocess.check_output(["xcrun", "simctl", *args], timeout=timeout)


def hashes(folder):
    return {str(item.relative_to(folder)): hashlib.sha256(item.read_bytes()).hexdigest()
            for item in sorted(folder.rglob("*")) if item.is_file()}


def passed_cases(nodes):
    for node in nodes:
        if node["nodeType"] == "Test Case" and node.get("result") == "Passed":
            yield node["name"].removesuffix("()")
        yield from passed_cases(node.get("children", []))


def run_test(command, uid, log):
    switched = False
    print(command, file=log, flush=True)
    with subprocess.Popen(command, stdout=subprocess.PIPE, stderr=subprocess.STDOUT) as process:
        watchdog = threading.Timer(360, process.kill)
        watchdog.start()
        try:
            for line in process.stdout:
                log.buffer.write(line)
                log.flush()
                if MARKER.encode() not in line:
                    continue
                if switched or sim("ui", uid, "appearance").strip() != b"light":
                    raise RuntimeError("Expected a single transition from light")
                sim("ui", uid, "appearance", "dark")
                if sim("ui", uid, "appearance").strip() != b"dark":
                    raise RuntimeError("Simulator did not switch to dark")
                switched = True
            return process.wait(), switched
        finally:
            watchdog.cancel()
            if process.poll() is None:
                process.kill()
                process.wait()


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--device-type", required=True)
    parser.add_argument("--runtime", required=True)
    parser.add_argument("--output", type=Path, required=True)
    args = parser.parse_args()
    output = args.output.resolve()
    output.mkdir(mode=0o700, parents=True, exist_ok=False)
    mobile = Path(__file__).resolve().parents[1]
    public = mobile / "ios/App/App/public"
    expected = hashes(public)
    if "index.html" not in expected:
        raise RuntimeError("Run npm run build and npx cap copy ios in the private checkout first")
    env = {key: value for key, value in os.environ.items() if not key.startswith("IOS_LAYOUT_")}
    with tempfile.TemporaryDirectory(dir=output) as scratch:
        env.update(TMPDIR=scratch, IOS_LAYOUT_PRESERVE_PUBLIC="1", IOS_LAYOUT_PHONE_MODE="local",
                   IOS_LAYOUT_SCENARIO="ios-code-highlight.swift")
        fixture = Path(subprocess.check_output([sys.executable, mobile / "scripts/ios-layout-fixture.py"],
                                               env=env, text=True, timeout=60).strip())
        result = output / "fence.xcresult"
        with open(os.open(output / "run.log", os.O_WRONLY | os.O_CREAT | os.O_EXCL, 0o600), "w") as log:
            uid = sim("create", "zwai-fence-" + fixture.name, args.device_type, args.runtime).decode().strip()
            print(uid, args.runtime, args.device_type, expected, file=log, flush=True)
            try:
                sim("boot", uid)
                sim("bootstatus", uid, "-b", timeout=180)
                sim("ui", uid, "appearance", "light")
                command = ["xcodebuild", "-project", str(fixture / "mobile/ios/App/App.xcodeproj"),
                           "-scheme", "App", "-configuration", "Debug", "-destination", "platform=iOS Simulator,id=" + uid,
                           "-derivedDataPath", str(output / "build"), "CODE_SIGNING_ALLOWED=NO",
                           "-parallel-testing-enabled", "NO", "-resultBundlePath", str(result),
                           "-only-testing:AppUITests/BindFlowTests/" + CASE, "-only-testing:AppUITests/DarkScreenshotTests", "test"]
                code, switched = run_test(command, uid, log)
                print("exit", code, "switched", switched, file=log, flush=True)
                copied = sim("pbpaste", uid, timeout=5) == SOURCE
                print("exact clipboard", copied, file=log, flush=True)
                if code or not switched or not copied:
                    raise RuntimeError("Failed build, appearance transition or clipboard; inspect run.log and xcresult")
                app = Path(sim("get_app_container", uid, "com.lubyruffy.zwai", "app").decode().strip())
                if hashes(app / "public") != expected:
                    raise RuntimeError("Installed WebView assets differ from candidate")
                tree = json.loads(subprocess.check_output(["xcrun", "xcresulttool", "get", "test-results", "tests",
                                                           "--path", result], timeout=30))
                passed = set(passed_cases(tree["testNodes"]))
                print("passed", sorted(passed), file=log, flush=True)
                if passed != {CASE, "testDarkScreenshotRejectsLightContent", "testDarkScreenshotAcceptsDarkContent",
                              "testDarkScreenshotRejectsBlackFrame", "testDarkScreenshotRejectsTransparentFrame"}:
                    raise RuntimeError("Missing or unexpected XCTest results")
                subprocess.run(["xcrun", "xcresulttool", "export", "attachments", "--path", result,
                                "--output-path", output / "screens"], check=True, timeout=60, stdout=log)
            finally:
                try:
                    sim("shutdown", uid)
                finally:
                    sim("delete", uid)
                    if uid.encode() in sim("list", "devices"):
                        raise RuntimeError("Private simulator still present")
                    print("deleted", uid, file=log)
    print("Inspect light and dark screenshots in", output / "screens")


if __name__ == "__main__":
    main()
