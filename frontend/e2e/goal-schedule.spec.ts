import { expect, test } from "@playwright/test"
import { writeFile } from "node:fs/promises"
import { composer, freshConversation, reloadOpenConversation } from "./session"
import { startGoalScheduleFixture } from "./goal-schedule-fixture"

type Event = { kind: string; text: string; tool_call_id?: string }
type Trace = { turn: { id: string; status: string }; events: Event[] }

function toolReceipt(trace: Trace, name: string) {
  const calls = trace.events.filter((event) => event.kind === "tool_call" && event.text.startsWith(`${name}(`))
  expect(calls).toHaveLength(1)
  expect(calls[0].tool_call_id).toBeTruthy()
  const results = trace.events.filter((event) => event.kind === "tool_result" && event.tool_call_id === calls[0].tool_call_id)
  expect(results).toHaveLength(1)
  return JSON.parse(results[0].text) as { ok: boolean; code?: string }
}

for (const automatic of [false, true]) {
  test(`${automatic ? "automatic" : "Run now"} check keeps the objective open until the final check`, async ({ page, request }, info) => {
    test.skip(process.env.ZWAI_E2E_GOAL_SCHEDULE !== "1", "requires the keyless lifecycle fixture")
    const fixture = await startGoalScheduleFixture(automatic)
    let scheduleID = ""
    try {
      const { settings } = await (await request.get("/api/settings")).json()
      expect((await request.put("/api/settings", { data: {
        models: { default: "fixture-provider", providers: [{ id: "fixture-provider", label: "Offline lifecycle regression", base_url: fixture.url, model: "fixture-model", api_key: "", context_window: 128000 }] },
        swarm: { ...settings.swarm, auto_title: false, schedule_min_interval_seconds: 1 },
        memory: { ...settings.memory, auto_review: false },
      } })).ok()).toBe(true)
      await freshConversation(page)
      const threadID = await page.locator('[data-testid="thread-row"][aria-current="true"]').getAttribute("data-id")
      expect(threadID).toBeTruthy()
      expect((await request.patch(`/api/threads/${threadID}`, { data: { goal: "Verify the complete objective." } })).ok()).toBe(true)
      await composer(page).fill("Inspect the required state.")
      await composer(page).press("Enter")
      await expect.poll(async () => {
        const body = await (await request.get(`/api/threads/${threadID}/turns`)).json()
        return body.turns.some((turn: { status: string }) => turn.status === "done")
      }).toBe(true)
      await expect.poll(async () => {
        const body = await (await request.get("/api/schedules")).json()
        scheduleID = body.schedules.find((row: { thread_id: string }) => row.thread_id === threadID)?.id ?? ""
        return scheduleID
      }).not.toBe("")
      if (!automatic) expect((await request.post(`/api/schedules/${scheduleID}/run`)).ok()).toBe(true)
      let checked: Trace | undefined
      await expect.poll(async () => {
        const body = await (await request.get(`/api/schedules/${scheduleID}`)).json()
        const run = body.runs.find((row: { status: string }) => row.status === "findings")
        if (!run) return false
        checked = await (await request.get(`/api/trace/${run.turn_id}`)).json()
        return checked?.turn.status === "done"
      }).toBe(true)
      expect(checked!.events.some((event) => event.kind === "goal_complete")).toBe(false)
      expect(toolReceipt(checked!, "report_schedule").ok).toBe(true)
      expect(toolReceipt(checked!, "record_goal_progress")).toMatchObject({ ok: true, ready: false })
      const progress = page.getByTestId("goal-progress").last()
      await expect(progress).toContainText("Inspect the remaining outputs.")
      await progress.locator("summary").click()
      await expect(progress).toContainText("2 / 4")
      expect(toolReceipt(checked!, "complete_goal")).toMatchObject({ ok: false, code: "goal_schedule_conflict" })
      const { thread: openGoal } = await (await request.get(`/api/threads/${threadID}`)).json()
      expect(openGoal).toMatchObject({ goal: "Verify the complete objective.", goal_complete: false, goal_blocked: false, goal_capped: false, goal_idle: false })
      await reloadOpenConversation(page)
      await expect(page.getByTestId("goal-banner")).toContainText("Pursuing")
      await expect(page.getByTestId("goal-progress").last()).toContainText("Inspect the remaining outputs.")
      await expect(page.getByTestId("status-badge")).toContainText("Waiting")
      await expect(page.getByTestId("schedule-banner")).toContainText("Inspect the remaining outputs.")
      await page.getByRole("tab", { name: "Trace", exact: true }).click()
      await expect(page.getByRole("tabpanel").getByText(checked!.turn.id, { exact: true })).toBeVisible()
      await page.getByTestId("trace-log-toggle").click()
      await expect(page.getByTestId("trace-log")).toContainText("complete_goal")
      // Settings persist between browser contexts; the second case may
      // already be in developer view. Close its menu through the overlay.
      await page.getByRole("button", { name: "App menu" }).click()
      const developerView = page.getByRole("menuitem", { name: "Switch to developer view", exact: true })
      if (await developerView.isVisible()) await developerView.click()
      else await page.getByRole("button", { name: "Close menu", exact: true }).click()
      const refusal = page.getByTestId("transcript").getByRole("button", { name: /^complete_goal/ }).last()
      await refusal.click()
      await expect(page.getByTestId("transcript")).toContainText("goal_schedule_conflict")
      await page.screenshot({ path: info.outputPath("open-goal-waiting.png"), animations: "disabled" })
      fixture.finish()
      const final = await request.post(`/api/schedules/${scheduleID}/run`)
      expect(final.ok()).toBe(true)
      const { turn } = await final.json()
      let finished: Trace | undefined
      await expect.poll(async () => {
        finished = await (await request.get(`/api/trace/${turn.id}`)).json()
        return finished?.turn.status
      }).toBe("done")
      expect(finished!.events.filter((event) => event.kind === "goal_complete")).toHaveLength(1)
      expect(toolReceipt(finished!, "report_schedule").ok).toBe(true)
      expect(toolReceipt(finished!, "record_goal_progress")).toMatchObject({ ok: true, ready: true })
      expect(toolReceipt(finished!, "complete_goal").ok).toBe(true)
      const { thread: doneGoal } = await (await request.get(`/api/threads/${threadID}`)).json()
      expect(doneGoal).toMatchObject({ goal: "Verify the complete objective.", goal_complete: true, goal_blocked: false, goal_capped: false })
      await reloadOpenConversation(page)
      await expect(page.getByTestId("goal-banner")).toHaveCount(0)
      await expect(page.getByTestId("transcript")).toContainText("Standing objective completed.")
      await expect(page.getByTestId("status-badge")).toContainText("Idle")
      await expect(page.getByTestId("schedule-banner")).toHaveCount(0)
      expect(fixture.errors).toEqual([])
      await page.screenshot({ path: info.outputPath("completed-goal-idle.png"), animations: "disabled" })
      await writeFile(info.outputPath("goal-schedule-evidence.json"), JSON.stringify({ checked, finished, errors: fixture.errors }, null, 2), { mode: 0o600 })
    } finally {
      try { if (scheduleID) await request.delete(`/api/schedules/${scheduleID}`, { timeout: 5000 }) }
      catch (error) { info.annotations.push({ type: "cleanup", description: String(error) }) }
      finally { await fixture.close() }
    }
  })
}

test("a verified goal stays open until the declared command returns success", async ({ page, request }) => {
  test.skip(process.env.ZWAI_E2E_GOAL_SCHEDULE !== "1", "requires the keyless lifecycle fixture")
  test.skip(process.platform === "win32", "fixture uses a POSIX shell check")
  const output = "goal verification fixture"
  const marker = ".verification-fixture-ready"
  const command = `test -f ${marker} || exit 3; printf '%s\\n' '${output}'`
  const fixture = await startGoalScheduleFixture(false, { command, prepare: `touch ${marker}` })
  try {
    const { settings } = await (await request.get("/api/settings")).json()
    expect((await request.put("/api/settings", { data: {
      models: { default: "fixture-provider", providers: [{ id: "fixture-provider", label: "Offline goal verification", base_url: fixture.url, model: "fixture-model", api_key: "", context_window: 128000 }] },
      swarm: { ...settings.swarm, auto_title: false, graph: false },
      memory: { ...settings.memory, auto_review: false },
    } })).ok()).toBe(true)
    await freshConversation(page)
    const threadID = await page.locator('[data-testid="thread-row"][aria-current="true"]').getAttribute("data-id")
    expect(threadID).toBeTruthy()
    await composer(page).fill(`/goal --verify ${JSON.stringify(command)} Verify the chosen check.`)
    await composer(page).press("Enter")
    let turnID = ""
    await expect.poll(async () => {
      const { turns } = await (await request.get(`/api/threads/${threadID}/turns`)).json()
      turnID = turns[0]?.id ?? ""
      if (!turnID) return false
      const checked: Trace = await (await request.get(`/api/trace/${turnID}`)).json()
      return checked.events.some((event) => event.kind === "tool_result" && event.text.includes('"code":"goal_verification_required"'))
    }).toBe(true)
    const { thread: open, status } = await (await request.get(`/api/threads/${threadID}`)).json()
    expect(open.goal_complete).toBe(false)
    expect(status.goal_verification).toEqual({ state: "pending" })
    await expect(page.getByTestId("goal-banner")).toContainText("Pursuing")
    const progress = page.getByTestId("goal-verification-status")
    await expect(progress).toHaveText("Waiting for verification")
    const checkProgress = async (state: string, text: string, exitCode?: number) => {
      await expect(progress).toHaveText(text)
      const { thread, status } = await (await request.get(`/api/threads/${threadID}`)).json()
      expect(thread.goal_complete).toBe(false)
      expect(status.goal_verification).toEqual(exitCode === undefined ? { state } : { state, exit_code: exitCode })
    }
    fixture.firstCheck()
    await checkProgress("failed", "Verification failed · exit code 3", 3)
    await reloadOpenConversation(page)
    await checkProgress("failed", "Verification failed · exit code 3", 3)
    fixture.retry()
    await checkProgress("passed", "Verification passed · waiting for completion")
    fixture.laterWork()
    await checkProgress("stale", "Verification needs to be rerun")
    fixture.recheck()
    await checkProgress("passed", "Verification passed · waiting for completion")
    fixture.finish()
    await expect.poll(async () => {
      const trace: Trace = await (await request.get(`/api/trace/${turnID}`)).json()
      return trace.turn.status
    }).toBe("done")
    const trace: Trace = await (await request.get(`/api/trace/${turnID}`)).json()
    const completion = trace.events.filter((event) => event.kind === "goal_complete")
    expect(completion).toHaveLength(1)
    expect(JSON.parse(completion[0].text)).toMatchObject({
      verification_call_id: "goal-fixture-verification",
      verification_seq: expect.any(Number),
    })
    const { thread: done, status: doneStatus } = await (await request.get(`/api/threads/${threadID}`)).json()
    expect(done.goal_complete).toBe(true)
    expect(doneStatus.goal_verification).toBeNull()
    await expect(progress).toHaveCount(0)
    const proof = JSON.parse(completion[0].text) as { verification_seq: number }
    for (let replay = 0; replay < 2; replay++) {
      const transcript = page.getByTestId("transcript")
      const details = transcript.getByTestId("goal-verification-details")
      await expect(transcript.getByText("Standing objective completed.", { exact: true })).toHaveCount(1)
      await expect(details).toHaveCount(1)
      await expect(details.getByText(/exit code 0/)).toBeHidden()
      await details.getByText("Verification evidence", { exact: true }).click()
      await expect(details.getByText(`Verification command passed · exit code 0 · tool result #${proof.verification_seq}`, { exact: true })).toBeVisible()
      await expect(details.getByTestId("shell-command")).toContainText(command)
      await expect(details.getByTestId("tool-output")).toHaveText(output, { useInnerText: true })
      if (replay === 0) await reloadOpenConversation(page)
    }
    expect(fixture.verificationRequests()).toBe(8)
    expect(fixture.errors).toEqual([])
  } finally {
    await fixture.close()
  }
})
