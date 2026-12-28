import { activateComposer } from "./composer-controls"
import { expect, test } from "@playwright/test"

/** A phone with no PC can still talk to an OpenAI-compatible endpoint.
 *  The route stands in for that endpoint: no key, no network. */
test("connecting a model waits for local opt-in before direct chat", async ({ page }) => {
  let wire = ""
  await page.route("http://127.0.0.1:9/**", async (route) => {
    const url = route.request().url()
    if (url.endsWith("/models")) {
      await route.fulfill({
        status: 200,
        contentType: "application/json",
        body: JSON.stringify({ data: [{ id: "unit-model" }] }),
      })
      return
    }
    if (url.endsWith("/responses")) {
      wire = "responses"
      const sent = route.request().postDataJSON() as { reasoning?: { effort?: string; summary?: string } }
      expect(sent.reasoning).toEqual({ effort: "high", summary: "auto" })
      await route.fulfill({
        status: 200,
        contentType: "text/event-stream",
        body:
          'data: {"type":"response.reasoning_summary_text.delta","delta":"step"}\n\n' +
          'data: {"type":"response.output_text.delta","delta":"pong"}\n\n',
      })
      return
    }
    await route.fulfill({
      status: 200,
      contentType: "text/event-stream",
      body: 'data: {"choices":[{"delta":{"content":"pong"}}]}\n\ndata: [DONE]\n\n',
    })
  })

  await page.goto("/")
  await page.getByRole("button", { name: "其他方式", exact: true }).click()
  await page.getByRole("button", { name: "连接模型" }).click()
  await page.getByLabel("接口地址").fill("http://127.0.0.1:9/v1")
  await page.getByLabel("接口类型").selectOption("responses")
  await page.getByRole("button", { name: "拉取模型" }).click()
  await expect(page.getByLabel("默认模型")).toHaveValue("unit-model")
  await page.getByRole("button", { name: "保存" }).click()

  await expect(page.getByRole("tab", { name: "对话" })).toHaveCount(0)
  await page.getByRole("button", { name: "本机设置" }).click()
  await page.getByRole("switch", { name: "显示「对话」标签" }).click()
  await page.getByRole("button", { name: "关闭" }).click()
  await expect(page.getByRole("tab", { name: "对话" })).toHaveAttribute("aria-selected", "true")
  await activateComposer(page)
  await expect(page.getByRole("button", { name: "模型", exact: true })).toBeVisible()
  await page.getByRole("button", { name: "思考强度", exact: true }).tap()
  await page.getByRole("dialog", { name: "思考强度" }).getByRole("radio", { name: "高思考" }).tap()
  await page.getByLabel("消息").fill("ping")
  await page.getByRole("button", { name: "发送" }).click()
  await expect(page.getByText("pong")).toBeVisible()
  await expect(page.getByTestId("work-fold")).toHaveCount(0)
  await expect(page.getByTestId("phone-thought-toggle")).toHaveAttribute("aria-expanded", "false")
  await expect(page.getByTestId("phone-thought")).not.toBeVisible()
  await page.getByTestId("phone-thought-toggle").click()
  await expect(page.getByTestId("phone-thought")).toHaveText("step")
  expect(wire).toBe("responses")
})
