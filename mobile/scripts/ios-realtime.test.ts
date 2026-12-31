// @vitest-environment node
import { execFileSync } from "node:child_process"
import { mkdtempSync, rmSync } from "node:fs"
import { tmpdir } from "node:os"
import path from "node:path"
import { expect, it } from "vitest"

it.skipIf(process.platform !== "darwin")("checks iOS call tickets, interruption and in-memory broadcast transfer", () => {
  const root = mkdtempSync(path.join(tmpdir(), "call-swift-"))
  try {
    const exe = path.join(root, "check")
    execFileSync("swiftc", ["-swift-version", "5", "ios/App/App/RealtimeWire.swift",
      "ios/App/App/RealtimePipe.swift", "scripts/ios-realtime.swift", "-o", exe])
    expect(execFileSync(exe, { encoding: "utf8", timeout: 10000 })).toContain("passed")
  } finally { rmSync(root, { force: true, recursive: true }) }
}, 60000)
