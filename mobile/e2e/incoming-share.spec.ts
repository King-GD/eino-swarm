import { expect, test } from "@playwright/test"

test("cold and warm shares keep drafts separate, remember a successful choice and consume Back once", async ({ page }) => {
  await page.addInitScript(() => {
    const queue = [{ id: "a", text: "https://example.org/a?b=1&c=2" }]
    Object.assign(window, {
      queue,
      CapacitorCustomPlatform: { name: "android" },
      Capacitor: {
        PluginHeaders: [{ name: "IncomingShare", methods: ["peek", "finish"].map(name => ({ name, rtype: "promise" })) }],
        nativePromise: async (_: string, method: string, opts: { id: string }) => {
          if (method === "peek") return { item: queue[0] }
          if (method === "finish" && queue[0]?.id === opts.id) queue.shift()
        },
      },
    })
  })
  await page.goto("/?mock=1&tick=0")
  const dialog = page.getByRole("dialog")
  const message = dialog.getByRole("textbox")
  await expect(message).toHaveValue("https://example.org/a?b=1&c=2")
  await dialog.getByRole("radio", { name: "Field notes" }).click()
  await message.fill("Reviewed message")
  await page.evaluate(() => {
    const w = window as unknown as { queue: unknown[] }
    w.queue.push({ id: "b", text: "second share" })
    window.dispatchEvent(new Event("pageshow"))
  })
  await expect(message).toHaveValue("Reviewed message")
  await dialog.getByRole("button", { name: "发送", exact: true }).click()
  await expect(dialog.getByText("已发送到新对话")).toBeVisible()
  await dialog.getByRole("button", { name: "打开对话" }).click()
  await expect(message).toHaveValue("second share")
  await expect(dialog.getByRole("radio", { name: "Field notes" })).toBeChecked()
  const back = () => page.evaluate(() => (window as unknown as { __zwaiAndroidBack(): boolean }).__zwaiAndroidBack())
  expect(await back()).toBe(true)
  await expect(dialog).toHaveCount(0)
  await expect(page.getByText("Reviewed message", { exact: true }).first()).toBeVisible()
  expect(await back()).toBe(true)
  await expect(page.getByTestId("inbox-list")).toBeVisible()
  expect(await back()).toBe(false)
})

test("a warm share keeps an existing draft and restores the chosen computer even with a different active PC", async ({ page }) => {
  await page.addInitScript(() => {
    localStorage.setItem("zwai.remote.links", JSON.stringify([{
      hubURL: "https://hub.invalid", ticket: "mock", hostPub: "B".repeat(43),
      sessionID: "cd".repeat(16), fingerprint: "second-pc", label: "Second PC",
    }]))
    Object.assign(window, {
      CapacitorCustomPlatform: { name: "android" },
      Capacitor: {
        PluginHeaders: [{ name: "IncomingShare", methods: ["peek", "finish"].map(name => ({ name, rtype: "promise" })) }],
        nativePromise: async (_: string, method: string) => {
          if (method === "peek") return { item: JSON.parse(sessionStorage.getItem("share") || "null") }
          if (method === "finish") sessionStorage.removeItem("share")
        },
      },
    })
  })
  await page.goto("/?mock=1&tick=0")
  await page.getByRole("button", { name: "返回", exact: true }).click()
  await page.getByTestId("new-chat").click()
  const box = page.getByRole("textbox", { name: "新消息" })
  await box.fill("Unsent draft")
  const receive = (id: string) => page.evaluate(id => {
    sessionStorage.setItem("share", JSON.stringify({ id, text: id }))
    window.dispatchEvent(new Event("pageshow"))
  }, id)
  await receive("first")
  const dialog = page.getByRole("dialog")
  await dialog.getByRole("radio", { name: "Platform" }).click()
  await dialog.getByRole("radio", { name: "Second PC" }).click()
  await expect(dialog.getByRole("radio", { name: "默认" })).toBeChecked()
  await dialog.getByRole("radio", { name: "Field notes" }).click()
  await dialog.getByRole("button", { name: "发送" }).click()
  await expect(dialog.getByText("Second PC · Field notes")).toBeVisible()
  await dialog.getByRole("button", { name: "关闭" }).click()
  await expect(box).toHaveValue("Unsent draft")
  await expect(page.getByRole("radio", { name: "Walkthrough PC" })).toBeChecked()
  await receive("next")
  await page.reload()
  await expect(dialog.getByRole("radio", { name: "Second PC" })).toBeChecked()
  await expect(dialog.getByRole("radio", { name: "Field notes" })).toBeChecked()
})
