import { expect, it } from "vitest"

import { localizeNotice } from "./i18n"
import { goalCappedNotice, modelRetryNotice } from "./transcript-notices"

it("explains a schedule claim correction without reporting an armed wait", () => {
  const notice = modelRetryNotice('{"attempt":1,"cap":1,"reason":"schedule_claim_unverified"}')
  expect(notice).toBe("The previous answer contained an unverified schedule claim. One correction was requested.")
  expect(localizeNotice(notice, "zh")).toBe("上一份终稿的调度声明无法核对，已请求一次纠正。")
})

it("names a terminal schedule refusal without suggesting verification is still running", () => {
  const error = "schedule_claim_unverified: the claimed future check could not be verified; no unverified answer was published (no_matching_schedule)"
  expect(localizeNotice(error, "zh")).toBe("本回合的调度声明无法核对，终稿未发布（schedule_claim_unverified / no_matching_schedule）。")
  expect(localizeNotice(error, "en")).toBe("This turn's schedule claim could not be verified. No final answer was published (schedule_claim_unverified / no_matching_schedule).")
  expect(localizeNotice(`${error} extra`, "zh")).toBe(`${error} extra`)
})

it("distinguishes the consecutive schedule refusal limit from an external blocker", () => {
  const notice = goalCappedNotice('{"reason":"schedule_claim_unverified","code":"no_matching_schedule","attempt":3,"cap":3}')
  expect(notice).toBe("Stopped auto-continuing: consecutive schedule claims could not be verified. Press Start on the goal to keep going.")
  expect(localizeNotice(notice, "zh")).toBe("已停止自动续跑：连续多次调度声明无法核对。点「开始目标」继续。")
})

it("explains how to recover when the explicit decision model is unavailable", () => {
  const error = "schedule_claim_unverified: the claimed future check could not be verified; no unverified answer was published (decision_model_unavailable)"
  expect(localizeNotice(error, "en")).toContain("Choose Automatic or Follow chat model")
  expect(localizeNotice(error, "zh")).toContain("选择「自动」或「跟随聊天模型」")
})

it("explains collecting existing workers without calling it a model failure", () => {
  const notice = modelRetryNotice('{"attempt":1,"cap":1,"reason":"workers_uncollected","worker_ids":["verifier-1"]}')
  expect(notice).toBe("Collecting delegated work before completing this turn.")
  expect(localizeNotice(notice, "zh")).toBe("正在收取子任务结果，收取后才能完成本回合。")
})

it("explains confirmed scheduled preambles without treating storage refusal as a pause", () => {
  const unavailable = "scheduled_result_unavailable: The check could not read its execution records. The reply was withheld."
  expect(localizeNotice(unavailable, "zh")).toBe("无法读取本次检查的执行记录，答复未发布。")
  expect(localizeNotice(unavailable, "en")).not.toContain("paused")
  const prefix = "scheduled_preamble_only: The scheduled response only announced work and gave no result."
  const count = prefix + " Consecutive incomplete replies: 2 of 3 before automatic pause."
  const pause = prefix + " This recurring check is paused after 3 consecutive incomplete replies. Review the task or model and resume the schedule."
  const refused = prefix + " The failure count could not be saved. Check the schedule before it runs again."
  expect(localizeNotice(prefix, "zh")).toContain("未给出检查结果")
  expect(localizeNotice(count, "zh")).toContain("已连续发生 2 次，达到 3 次会自动暂停")
  expect(localizeNotice(pause, "zh")).toContain("已暂停这项计划")
  expect(localizeNotice(pause, "en")).toContain("paused after 3 consecutive replies")
  expect(localizeNotice(refused, "zh")).toContain("保存失败")
  expect(localizeNotice(refused, "en")).not.toContain("paused")
  expect(localizeNotice(prefix + " External detail.", "zh")).toBe(prefix + " External detail.")
})
