import { execFileSync } from "node:child_process"
import path from "node:path"
import { fileURLToPath } from "node:url"
import { expect, it } from "vitest"

const collector = path.join(path.dirname(fileURLToPath(import.meta.url)), "ios-fence-appearance.py")

it.each([
  [0, "light", "dark", "0 False 0"],
  [1, "light", "dark", "0 True 1"],
  [2, "light", "dark", "Expected a single transition from light 1"],
  [1, "dark", "dark", "Expected a single transition from light 0"],
  [1, "light", "light", "Simulator did not switch to dark 1"],
] as const)("requires one light copy before switching the owned device: %i %s → %s", (count, before, after, expected) => {
  const result = execFileSync("python3", ["-B", "-c", `
import runpy, sys, tempfile
script, count, before, after = sys.argv[1:]
collector = runpy.run_path(script)
changes = []
def simulator(*args):
    assert args[:3] == ("ui", "owned", "appearance")
    if len(args) > 3:
        assert args[3:] == ("dark",)
        changes.append(args)
    return (after if changes else before).encode()
run = collector["run_test"]
run.__globals__["sim"] = simulator
marker = collector["MARKER"]
command = [sys.executable, "-c", "import sys; print((sys.argv[1]+chr(10))*int(sys.argv[2]))", marker, count]
with tempfile.TemporaryFile(mode="w+") as log:
    try:
        print(*run(command, "owned", log), len(changes))
    except RuntimeError as error:
        print(error, len(changes))
`, collector, String(count), before, after], { encoding: "utf8", timeout: 5000 })
  expect(result.trim()).toBe(expected)
})
