import { readFileSync } from "node:fs"
import { render } from "@testing-library/react"
import { expect, it } from "vitest"
import { renderBlock } from "@/components/thread-blocks"
import { inboxPreview } from "./inbox-preview"
import { phoneWorkTicker, type CompactBlock } from "./transcript"

// Do not include any projected historical wording in snapshots or errors.
it.skipIf(!process.env.ZWAI_NOTE_REPLAY)("keeps superseded notes out of phone previews", () => {
  type Step = { action: string; before: string; after: string }
  const data: { cases: { steps: Step[] }[] } = JSON.parse(readFileSync(process.env.ZWAI_NOTE_REPLAY!, "utf8"))
  const exposed = { inbox: 0, ticker: 0, pending: 0, completed: 0 }
  let attempts = 0
  for (const { steps } of data.cases) {
    for (const [i, step] of steps.entries()) {
      if (!i) continue
      if (step.action !== "replace" || !step.before || step.before === step.after || step.before !== steps[i - 1].after) {
        throw new Error("nonconsecutive replacement")
      }
      attempts++
      const args = JSON.stringify({ query: step.before })
      const name = "read_project_topic"
      if (inboxPreview(name + "(" + args + ")")) exposed.inbox++
      const b: CompactBlock = { id: "r", kind: "tool", text: name, toolName: name, args, pending: true }
      if (phoneWorkTicker([b], true)?.detail !== name) exposed.ticker++
      for (const phase of ["pending", "completed"] as const) {
        const block = phase === "pending" ? b : { ...b, pending: false, text: '{"success":true,"items":[]}' }
        const row = render(<>{renderBlock(block)}</>)
        if (row.container.textContent?.trim() !== name) exposed[phase]++
        row.unmount()
      }
    }
  }
  console.info({ attempts, exposed })
  expect(attempts).toBeGreaterThan(0)
  expect(exposed).toEqual({ inbox: 0, ticker: 0, pending: 0, completed: 0 })
})
