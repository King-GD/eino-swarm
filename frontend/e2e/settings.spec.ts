import { expect, test } from "@playwright/test"

import { freshConversation } from "./session"

test("a switched-off provider leaves the composer model list", async ({
  page,
  request,
}) => {
  const { settings } = await (await request.get("/api/settings")).json()
  const provider = settings.models.providers[0]
  await request.put("/api/settings", {
    data: {
      models: {
        default: settings.models.default,
        providers: [
          provider,
          {
            id: "debug",
            label: "Debug bench",
            base_url: "http://127.0.0.1:9/v1",
            model: "probe",
            catalog: ["probe"],
            timeout_seconds: 300,
            enabled: true,
          },
        ],
      },
    },
  })
  try {
    await freshConversation(page)
    const picker = page.getByLabel("Model")
    await picker.click()
    await page.getByRole("option", { name: /probe/ }).click()
    await expect(picker).toContainText("probe")

    await page.getByRole("button", { name: "Settings" }).click()
    const dialog = page.getByRole("dialog")
    await dialog.getByRole("tab", { name: "Models" }).click()
    await dialog
      .getByRole("switch", { name: "Show Debug bench in the composer" })
      .click()
    await dialog.getByRole("button", { name: "Back to app" }).click()
    await expect(dialog).toBeHidden()

    await expect(picker).toContainText("probe")
    await picker.click()
    await expect(page.getByRole("option", { name: /probe/ })).toHaveCount(0)
    await page.keyboard.press("Escape")

    await page.getByRole("button", { name: "Settings" }).click()
    const again = page.getByRole("dialog")
    await again.getByRole("tab", { name: "Models" }).click()
    await again
      .getByRole("switch", { name: "Show Debug bench in the composer" })
      .click()
    await again.getByRole("button", { name: "Back to app" }).click()
    await expect(again).toBeHidden()
    await picker.click()
    await expect(page.getByRole("option", { name: /probe/ })).toBeVisible()
  } finally {
    await request.put("/api/settings", { data: { models: settings.models } })
  }
})

test("settings omit local agent tasks and the config path", async ({ page }) => {
  await page.goto("/")
  await expect(page.getByTestId("clients-list")).toHaveCount(0)
  await page.getByRole("button", { name: "Settings" }).click()
  const dialog = page.getByRole("dialog")
  await expect(dialog.getByRole("tab", { name: "Clients" })).toHaveCount(0)
  await expect(dialog.getByLabel("Show local agent tasks")).toHaveCount(0)
  await expect(dialog.getByText(/Stored in/)).toHaveCount(0)
  await dialog.getByRole("button", { name: "Back to app" }).click()
})

test("semantic search is off until a model is pinned", async ({ page, request }) => {
  await page.goto("/")
  await page.getByRole("button", { name: "Settings" }).click()
  const dialog = page.getByRole("dialog")
  await dialog.getByRole("tab", { name: "Models" }).click()
  await expect(dialog.getByRole("switch", { name: "Semantic search", exact: true })).toHaveCount(0)
  await expect(dialog.getByLabel("Embedding model Provider", { exact: true })).toContainText("off")
  await expect(dialog.getByLabel("Embedding model Model", { exact: true })).toHaveCount(0)
  expect((await (await request.get("/api/search?q=configuration-probe")).json()).embedding).toBe(false)
})

// A config that has never been saved from the UI is the state every install
// starts in, and it used to crash the Tools tab: Go marshals an empty exception
// list as null, and the tab read it as an array. Saving anything hid the bug,
// so this checks the wire shape as well as the render.
test("the tool catalogue renders on a config that was never saved", async ({
  page,
  request,
}) => {
  const { settings } = await (await request.get("/api/settings")).json()
  expect(Array.isArray(settings.tools.disabled)).toBe(true)
  expect(Array.isArray(settings.tools.enabled)).toBe(true)

  const crashes: string[] = []
  page.on("pageerror", (e) => crashes.push(e.message))

  await page.goto("/")
  await page.getByRole("button", { name: "Settings" }).click()
  const dialog = page.getByRole("dialog")
  await dialog.getByRole("tab", { name: "Tools" }).click()

  const tools = dialog.getByRole("tabpanel")
  await expect(tools.getByText("read", { exact: true })).toBeVisible()
  // every group is reachable, including the one furthest down
  await expect(tools.getByText("web_search", { exact: true })).toBeVisible()
  await expect(dialog.getByLabel("Skip the proxy for")).toBeVisible()
  await expect(tools.getByText("EASM portrait lookups", { exact: true })).toHaveCount(0)
  await expect(tools.getByLabel("EASM MCP server", { exact: true })).toHaveCount(0)
  await dialog.getByRole("button", { name: "Back to app" }).click()

  expect(crashes).toEqual([])
})

test("settings round-trip through the config file", async ({ page }) => {
  await page.goto("/")
  await page.getByRole("button", { name: "Settings" }).click()

  const dialog = page.getByRole("dialog")
  await expect(dialog.getByText("Data directory", { exact: true })).toBeVisible()
  await expect(dialog.getByText(/Stored in/)).toHaveCount(0)

  await dialog.getByRole("tab", { name: "Swarm" }).click()
  const concurrency = dialog.getByLabel("Sub-agents at once")
  await concurrency.fill("3")
  await dialog.getByRole("button", { name: "Back to app" }).click()
  await expect(dialog).toBeHidden()

  // reopening reads it back from the server, not from React state
  await page.getByRole("button", { name: "Settings" }).click()
  await page.getByRole("dialog").getByRole("tab", { name: "Swarm" }).click()
  await expect(
    page.getByRole("dialog").getByLabel("Sub-agents at once"),
  ).toHaveValue("3")

  // and the tool catalogue is listed with a switch per tool
  await page.getByRole("dialog").getByRole("tab", { name: "Tools" }).click()
  const tools = page.getByRole("dialog").getByRole("tabpanel")
  await expect(tools.getByText("read", { exact: true })).toBeVisible()
  expect(await tools.getByRole("switch").count()).toBeGreaterThan(5)
  await page.getByRole("dialog").getByRole("button", { name: "Back to app" }).click()
})

test("an invalid sub-agent cap is never autosaved", async ({ page, request }) => {
  const { settings } = await (await request.get("/api/settings")).json()
  const previous = settings.swarm.max_concurrent as number
  const valid = previous === 2 ? 3 : 2
  const sent: number[] = []
  page.on("request", (outgoing) => {
    if (outgoing.method() !== "PUT" || !outgoing.url().endsWith("/api/settings")) return
    const value = outgoing.postDataJSON()?.swarm?.max_concurrent
    if (typeof value === "number") sent.push(value)
  })

  try {
    await page.goto("/")
    await page.getByRole("button", { name: "Settings", exact: true }).click()
    const dialog = page.getByRole("dialog")
    await dialog.getByRole("tab", { name: "Swarm" }).click()
    const cap = dialog.getByRole("spinbutton", { name: "Sub-agents at once" })
    await expect(cap).toHaveValue(String(previous))
    await cap.fill("0")
    await expect(cap).toHaveAttribute("aria-invalid", "true")
    await expect(dialog.getByRole("alert")).toHaveText("Enter a whole number of at least 1.")
    // Closing flushes any pending autosaves and reopening reads the server.
    await dialog.getByRole("button", { name: "Back to app" }).click()
    await expect(dialog).toBeHidden()
    expect(sent).toEqual([])
    await page.getByRole("button", { name: "Settings", exact: true }).click()
    await dialog.getByRole("tab", { name: "Swarm" }).click()
    await expect(cap).toHaveValue(String(previous))
    await cap.fill("0")
    await cap.fill(String(valid))
    await expect(cap).not.toHaveAttribute("aria-invalid", "true")
    await dialog.getByRole("button", { name: "Back to app" }).click()
    await expect(dialog).toBeHidden()
    expect(sent).toEqual([valid])
    const saved = await (await request.get("/api/settings")).json()
    expect(saved.settings.swarm.max_concurrent).toBe(valid)
  } finally {
    const restored = await request.put("/api/settings", { data: { swarm: settings.swarm } })
    expect(restored.ok()).toBe(true)
  }
})

test("per-note memory cap round-trips through settings", async ({
  page,
  request,
}) => {
  const { settings } = await (await request.get("/api/settings")).json()
  try {
    await page.goto("/")
    await page.getByRole("button", { name: "Settings" }).click()
    const dialog = page.getByRole("dialog")
    await dialog.getByRole("tab", { name: "Memory" }).click()
    const cap = dialog.getByLabel("Per-note cap (characters)")
    await expect(cap).toHaveValue(String(settings.memory.entry_max))
    await cap.fill("280")
    await dialog.getByRole("button", { name: "Back to app" }).click()
    await expect(dialog).toBeHidden()

    const saved = await (await request.get("/api/settings")).json()
    expect(saved.settings.memory.entry_max).toBe(280)

    await page.getByRole("button", { name: "Settings" }).click()
    await page.getByRole("dialog").getByRole("tab", { name: "Memory" }).click()
    await expect(
      page.getByRole("dialog").getByLabel("Per-note cap (characters)"),
    ).toHaveValue("280")
    await page.getByRole("dialog").getByRole("button", { name: "Back to app" }).click()
  } finally {
    await request.put("/api/settings", { data: { memory: settings.memory } })
  }
})

test("review thinking saves independently, can inherit and returns to Default", async ({ page, request }, info) => {
  const { settings } = await (await request.get("/api/settings")).json()
  try {
    await page.goto("/")
    await page.getByRole("button", { name: "Settings" }).click()
    const dialog = page.getByRole("dialog")
    await dialog.getByRole("tab", { name: "Memory" }).click()
    const thinking = dialog.getByLabel("Review thinking")
    await expect(thinking).toContainText("Default (Low)")
    await thinking.click()
    await page.getByRole("option", { name: "Medium", exact: true }).click()
    await expect(thinking).toContainText("Medium")
    await info.attach("review-thinking-medium", {
      body: await dialog.screenshot(), contentType: "image/png",
    })
    await dialog.getByRole("button", { name: "Back to app" }).click()
    await expect(dialog).toBeHidden()
    const saved = await (await request.get("/api/settings")).json()
    expect(saved.settings.memory).toEqual({ ...settings.memory, review_reasoning_effort: "medium" })
    expect(saved.settings.swarm).toEqual(settings.swarm)
    expect(saved.settings.models).toEqual(settings.models)

    await page.getByRole("button", { name: "Settings" }).click()
    await dialog.getByRole("tab", { name: "Memory" }).click()
    await expect(thinking).toContainText("Medium")
    await thinking.click()
    await page.getByRole("option", { name: "Inherit conversation", exact: true }).click()
    await dialog.getByRole("button", { name: "Back to app" }).click()
    await expect(dialog).toBeHidden()
    const inheriting = await (await request.get("/api/settings")).json()
    expect(inheriting.settings.memory).toEqual({ ...settings.memory, review_reasoning_effort: "inherit" })

    await page.getByRole("button", { name: "Settings" }).click()
    await dialog.getByRole("tab", { name: "Memory" }).click()
    await thinking.click()
    await page.getByRole("option", { name: "Default (Low)", exact: true }).click()
    await dialog.getByRole("button", { name: "Back to app" }).click()
    await expect(dialog).toBeHidden()
    const restored = await (await request.get("/api/settings")).json()
    expect(restored.settings.memory).toEqual({ ...settings.memory, review_reasoning_effort: "" })
  } finally {
    await request.put("/api/settings", { data: { memory: settings.memory } })
  }
})

test("policy check thinking and the tool result limit save through settings", async ({ page, request }) => {
  const { settings } = await (await request.get("/api/settings")).json()
  try {
    expect(settings.swarm.policy_reasoning_effort).toBe("")
    expect(settings.tools.result_max_chars).toBeGreaterThan(0)
    await page.goto("/")
    await page.getByRole("button", { name: "Settings" }).click()
    const dialog = page.getByRole("dialog")
    await dialog.getByRole("tab", { name: "Swarm" }).click()
    const policy = dialog.getByLabel("Policy check thinking")
    await expect(policy).toContainText("Default (Low)")
    await policy.click()
    await page.getByRole("option", { name: "Inherit conversation", exact: true }).click()
    await dialog.getByRole("tab", { name: "Tools" }).click()
    const limit = dialog.getByLabel("Tool result limit (characters)")
    await expect(limit).toHaveValue(String(settings.tools.result_max_chars))
    await limit.fill("12000")
    await dialog.getByRole("button", { name: "Back to app" }).click()
    await expect(dialog).toBeHidden()
    const saved = await (await request.get("/api/settings")).json()
    expect(saved.settings.swarm).toEqual({ ...settings.swarm, policy_reasoning_effort: "inherit" })
    expect(saved.settings.tools).toEqual({ ...settings.tools, result_max_chars: 12000 })
  } finally {
    await request.put("/api/settings", { data: { swarm: settings.swarm, tools: settings.tools } })
  }
})

test("answer check switch and model round-trip through settings", async ({ page, request }) => {
  const { settings } = await (await request.get("/api/settings")).json()
  try {
    await page.goto("/")
    const open = page.getByRole("button", { name: "Settings" })
    const dialog = page.getByRole("dialog")
    await open.click()
    await dialog.getByRole("tab", { name: "Swarm" }).click()
    const check = dialog.getByRole("switch", { name: "Check scheduling claims in answers" })
    const model = dialog.getByLabel("Answer check model")
    await expect(check).toBeChecked()
    await expect(model).toHaveText("Follow chat model")
    await model.click()
    await page.getByRole("option", { name: "Automatic", exact: true }).click()
    await model.click()
    await page.getByRole("option", { name: "Decision model", exact: true }).click()
    await check.click()
    await expect(model).toBeDisabled()
    await dialog.getByRole("button", { name: "Back to app" }).click()
    await expect(dialog).toBeHidden()
    const { settings: saved } = await (await request.get("/api/settings")).json()
    expect(saved.swarm).toMatchObject({ schedule_answer_check: false, schedule_answer_model: "decision" })

    await page.reload()
    await open.click()
    await dialog.getByRole("tab", { name: "Swarm" }).click()
    await expect(check).not.toBeChecked()
    await expect(model).toHaveText("Decision model")
    await check.click()
    await expect(model).toBeEnabled()
    await dialog.getByRole("button", { name: "Back to app" }).click()
    await expect(dialog).toBeHidden()
    const { settings: restored } = await (await request.get("/api/settings")).json()
    expect(restored.swarm).toMatchObject({ schedule_answer_check: true, schedule_answer_model: "decision" })
  } finally {
    await request.put("/api/settings", { data: { swarm: settings.swarm } })
  }
})

test("personality round-trips through settings", async ({ page, request }) => {
  const { settings } = await (await request.get("/api/settings")).json()
  try {
    await page.goto("/")
    await page.getByRole("button", { name: "Settings" }).click()
    const dialog = page.getByRole("dialog")
    await dialog.getByRole("tab", { name: "Personality" }).click()
    const box = dialog.getByLabel("Personal preferences")
    await expect(box).toHaveValue(settings.personality?.instructions ?? "")
    await box.fill("prefer compact replies")
    await dialog.getByRole("button", { name: "Back to app" }).click()
    await expect(dialog).toBeHidden()

    const saved = await (await request.get("/api/settings")).json()
    expect(saved.settings.personality.instructions).toBe(
      "prefer compact replies",
    )

    await page.getByRole("button", { name: "Settings" }).click()
    await page.getByRole("dialog").getByRole("tab", { name: "Personality" }).click()
    await expect(
      page.getByRole("dialog").getByLabel("Personal preferences"),
    ).toHaveValue("prefer compact replies")
    await page.getByRole("dialog").getByRole("button", { name: "Back to app" }).click()
  } finally {
    await request.put("/api/settings", {
      data: { personality: settings.personality ?? { instructions: "" } },
    })
  }
})

test("pins a suggestion model inline when more than one name is listed", async ({
  page,
  request,
}) => {
  const { settings } = await (await request.get("/api/settings")).json()
  const provider = settings.models.providers[0]
  await request.put("/api/settings", {
    data: {
      models: {
        default: settings.models.default,
        providers: [
          {
            ...provider,
            model: "alpha",
            catalog: ["alpha", "beta"],
          },
        ],
      },
      swarm: { ...settings.swarm, composer_predictions: false },
    },
  })
  try {
    await page.goto("/")
    await page.getByRole("button", { name: "Settings" }).click()
    const dialog = page.getByRole("dialog", { name: "Settings", exact: true })
    await dialog.getByRole("tab", { name: "Models" }).click()
    const feature = dialog.getByRole("group", { name: "Suggest a next step", exact: true })
    const picker = feature.getByRole("combobox", { name: "Model", exact: true })
    await expect(picker).toHaveCount(0)
    await feature.getByRole("switch", { name: "Suggest a next step", exact: true }).setChecked(true)
    await expect(picker).toContainText("Follow the conversation model")
    await picker.click()
    await page.getByRole("option", { name: "beta", exact: true }).click()
    await expect.poll(async () => {
      const saved = await (await request.get("/api/settings")).json()
      return saved.settings.models.bindings?.composer_prediction
    }).toEqual({ provider_id: provider.id, model: "beta" })
    await dialog.getByRole("button", { name: "Back to app" }).click()
    await expect(dialog).toBeHidden()

    await page.reload()
    await page.getByRole("button", { name: "Settings" }).click()
    await dialog.getByRole("tab", { name: "Models" }).click()
    await expect(feature.getByLabel("Model Model", { exact: true })).toHaveValue("beta")
  } finally {
    await request.put("/api/settings", {
      data: { models: settings.models, swarm: settings.swarm },
    })
  }
})

test("model selectors share one width and keep a long name identifiable", async ({ page, request }) => {
  const { settings } = await (await request.get("/api/settings")).json()
  const provider = settings.models.providers[0]
  const longName = "a-very-long-model-name-that-cannot-fit-the-control-width"
  await request.put("/api/settings", {
    data: {
      models: {
        default: settings.models.default,
        providers: [{ ...provider, model: longName, catalog: [longName, "alpha"] }],
        bindings: {},
      },
      swarm: { ...settings.swarm, composer_predictions: false },
    },
  })
  try {
    await page.goto("/")
    await page.getByRole("button", { name: "Settings", exact: true }).click()
    const dialog = page.getByRole("dialog", { name: "Settings", exact: true })
    await dialog.getByRole("tab", { name: "Models", exact: true }).click()
    const feature = dialog.getByRole("group", { name: "Suggest a next step", exact: true })
    await feature.getByRole("switch", { name: "Suggest a next step", exact: true }).setChecked(true)
    const picker = feature.getByRole("combobox", { name: "Model", exact: true })
    await expect(picker).toContainText("Follow the conversation model")
    await picker.focus()
    await page.keyboard.press("Enter")
    await expect(page.getByRole("listbox")).toBeVisible()
    // The full name stays selectable even though the closed control truncates.
    await expect(page.getByRole("option", { name: longName, exact: true })).toBeVisible()
    // Keyboard selection reaches it even though the closed control truncates.
    await page.keyboard.press("ArrowDown")
    await expect(page.getByRole("option", { name: longName, exact: true })).toBeFocused()
    await page.keyboard.press("Enter")
    await expect(picker).toContainText(longName)
    await expect.poll(async () => {
      const saved = await (await request.get("/api/settings")).json()
      return saved.settings.models.bindings?.composer_prediction
    }).toEqual({ provider_id: provider.id, model: longName })
    const measure = () => picker.evaluate(control => {
      const value = control.querySelector("span")
      const row = control.closest("[data-settings-row]")
      return {
        width: control.getBoundingClientRect().width,
        rowWidth: row?.getBoundingClientRect().width ?? 0,
        truncated: Boolean(value && value.scrollWidth > value.clientWidth + 1),
        text: value?.textContent ?? "",
      }
    })
    const wide = await measure()
    expect(wide.width, JSON.stringify(wide)).toBeLessThanOrEqual(320)
    expect(wide.truncated).toBe(true)
    expect(wide.text).toBe(longName)
    await page.setViewportSize({ width: 390, height: 844 })
    await picker.scrollIntoViewIfNeeded()
    const narrow = await measure()
    expect(narrow.width).toBeGreaterThanOrEqual(narrow.rowWidth * 0.9)
    await page.setViewportSize({ width: 1440, height: 900 })
  } finally {
    await request.put("/api/settings", { data: { models: settings.models, swarm: settings.swarm } })
  }
})

test("discovers models into the default dropdown", async ({ page, request }) => {
  const { settings } = await (await request.get("/api/settings")).json()
  const provider = settings.models.providers[0]
  await request.put("/api/settings", {
    data: {
      models: {
        default: settings.models.default,
        providers: [{ ...provider, base_url: "http://endpoint.invalid/v1" }],
      },
    },
  })
  try {
    await page.goto("/")
    await page.getByRole("button", { name: "Settings" }).click()
    const dialog = page.getByRole("dialog")
    await dialog.getByRole("tab", { name: "Models" }).click()
    const heading = (provider.label || provider.id).trim()
    await expect(
      dialog.getByRole("button", { name: `${heading} details` }),
    ).toBeVisible()
    await expect(dialog.getByRole("textbox", { name: "Base URL", exact: true })).toHaveCount(0)
    await dialog.getByRole("button", { name: `${heading} details` }).click()
    await expect(dialog.getByLabel("Provider", { exact: true })).toBeVisible()
    await expect(dialog.getByLabel("Base URL", { exact: true })).toHaveValue(
      "http://endpoint.invalid/v1",
    )
    const ownServices = dialog.locator("section").filter({ has: page.getByRole("heading", { name: "Your own model services", exact: true }) })
    await ownServices.getByRole("button", { name: "Discover models" }).click()
    // Opening the Radix listbox inside a Dialog marks the dialog aria-hidden,
    // so Back to app would hang. The combobox showing the name is enough: that is
    // the control the composer also reads after the sheet writes.
    await expect(
      dialog.getByRole("combobox", { name: "Default model" }),
    ).toContainText("mock")
    await dialog.getByRole("button", { name: "Back to app" }).click()
  } finally {
    await request.put("/api/settings", { data: { models: settings.models } })
  }
})

test("a failed model listing toasts over the open provider", async ({
  page,
  request,
}) => {
  await page.setViewportSize({ width: 1100, height: 700 })
  const { settings } = await (await request.get("/api/settings")).json()
  const provider = settings.models.providers[0]
  await request.put("/api/settings", {
    data: {
      models: {
        default: settings.models.default,
        providers: [{ ...provider, base_url: "http://endpoint.invalid/v1" }],
      },
    },
  })
  try {
    await page.goto("/")
    await page.getByRole("button", { name: "Settings" }).click()
    const dialog = page.getByRole("dialog")
    await dialog.getByRole("tab", { name: "Models" }).click()
    const heading = (provider.label || provider.id).trim()
    await dialog.getByRole("button", { name: `${heading} details` }).click()
    const ownServices = dialog.locator("section").filter({ has: page.getByRole("heading", { name: "Your own model services", exact: true }) })
    const discover = ownServices.getByRole("button", { name: "Discover models" })
    await expect(discover).toBeEnabled()
    await page.route("**/api/models/discover", async (route) => {
      await route.fulfill({
        status: 502,
        contentType: "application/json",
        body: JSON.stringify({
          error: "provider: list models: connect: no route to host",
        }),
      })
    })
    await discover.click()
    const toast = page.getByRole("alert")
    await expect(toast).toContainText("Couldn't list models")
    await expect(toast).toContainText("connect: no route to host")
    await expect(toast).toBeInViewport()
    await toast.getByRole("button", { name: "Dismiss" }).click()
    await expect(toast).toHaveCount(0)
  } finally {
    await request.put("/api/settings", { data: { models: settings.models } })
  }
})

test("Back to app stays on screen when Swarm is taller than the window", async ({
  page,
}) => {
  await page.setViewportSize({ width: 1100, height: 700 })
  await page.goto("/")
  await page.getByRole("button", { name: "Settings" }).click()
  const dialog = page.getByRole("dialog")
  await dialog.getByRole("tab", { name: "Swarm" }).click()

  const back = dialog.getByRole("button", { name: "Back to app" })
  await expect(back).toBeVisible()
  const box = await back.boundingBox()
  expect(box).not.toBeNull()
  expect(box!.y).toBeGreaterThanOrEqual(0)
  expect(box!.y + box!.height).toBeLessThanOrEqual(700)

  const last = dialog.getByLabel("Policy check thinking")
  await last.scrollIntoViewIfNeeded()
  const lastBox = await last.boundingBox()
  const backBox = await back.boundingBox()
  expect(lastBox).not.toBeNull()
  expect(backBox).not.toBeNull()
  expect(backBox!.y).toBeGreaterThanOrEqual(0)
  expect(backBox!.y + backBox!.height).toBeLessThanOrEqual(700)
  // Back to app lives in the left rail, not in the scrolling page.
  expect(backBox!.y + backBox!.height).toBeLessThanOrEqual(lastBox!.y + 1)
})

test("the Models tab does not clip the add-endpoint button's border", async ({
  page,
}) => {
  await page.goto("/")
  await page.getByRole("button", { name: "Settings" }).click()
  const dialog = page.getByRole("dialog")
  await dialog.getByRole("tab", { name: "Models" }).click()
  const button = dialog.getByRole("button", { name: "Add a provider" })
  await button.scrollIntoViewIfNeeded()
  const room = await button.evaluate((el) => {
    const panel = el.closest('[role="tabpanel"]')
    if (!(panel instanceof HTMLElement)) return Number.NEGATIVE_INFINITY
    return panel.getBoundingClientRect().bottom - el.getBoundingClientRect().bottom
  })
  // A 1px outline flush with the overflow clip looks like the button has
  // no bottom border. The scrollport keeps padding under the last control.
  expect(room).toBeGreaterThanOrEqual(1)
})
test("switches color palette and remembers it", async ({ page, request }, info) => {
  // Start from zwai even if an earlier crashed run left fofa behind.
  await request.put("/api/settings", { data: { ui: { palette: "zwai" } } })
  await page.emulateMedia({ colorScheme: "light" })
  await page.goto("/")
  const homeHeading = page.locator("#welcome-title")
  const homeTitle = homeHeading.locator("span")
  await expect(homeTitle).toHaveCSS("background-image", "none")
  // Control radius before the switch, for the component-form comparison below.
  const zwaiControlRadius = parseFloat(
    await page
      .getByRole("button", { name: "Settings" })
      .evaluate((el) => getComputedStyle(el).borderRadius),
  )
  try {
    await page.getByRole("button", { name: "Settings" }).click()
    const dialog = page.getByRole("dialog")
    await dialog.getByRole("tab", { name: "General" }).click()
    await expect(dialog.getByRole("radio", { name: "Light" })).toBeVisible()
    await dialog.getByRole("combobox", { name: "Color theme" }).click()
    await page.getByRole("option", { name: "FOFA" }).click()
    await dialog.getByRole("button", { name: "Back to app" }).click()
    await expect(dialog).toBeHidden()

    const root = page.locator("html")
    await expect(root).toHaveAttribute("data-palette", "fofa")
    await expect(homeTitle).toHaveCSS("background-clip", "text")
    const vipGradient = /^linear-gradient\(90deg, rgb\(5, 242, 242\)(?: 0%)?, rgb\(59, 130, 246\)(?: 100%)?\)$/
    await expect(homeTitle).toHaveCSS("background-image", vipGradient, { timeout: 3_000 })
    await homeHeading.screenshot({ path: info.outputPath("fofa-home-title-light.png") })
    await page.emulateMedia({ colorScheme: "dark" })
    await expect(root).toHaveClass(/\bdark\b/)
    await expect(homeTitle).toHaveCSS("background-image", vipGradient)
    await homeHeading.screenshot({ path: info.outputPath("fofa-home-title-dark.png") })
    await page.emulateMedia({ colorScheme: "light", forcedColors: "active" })
    await expect(homeTitle).toHaveCSS("background-image", "none")
    await page.emulateMedia({ forcedColors: "none" })
    const tokens = await root.evaluate((el) => {
      const s = getComputedStyle(el)
      return {
        primary: s.getPropertyValue("--primary").trim(),
        background: s.getPropertyValue("--background").trim(),
        foreground: s.getPropertyValue("--foreground").trim(),
        content: s.getPropertyValue("--content-foreground").trim(),
        sidebar: s.getPropertyValue("--sidebar").trim(),
        brandFrom: s.getPropertyValue("--brand-from").trim(),
      }
    })
    expect(tokens.primary.startsWith("180")).toBe(true)
    expect(tokens.brandFrom.startsWith("213")).toBe(true)
    // The FOFA console keeps the rail a step away from the canvas and answers
    // a step below headings. A shared value means the
    // palette regressed to a flat recolor.
    expect(tokens.sidebar).not.toBe(tokens.background)
    expect(tokens.content).not.toBe(tokens.foreground)

    // Stage 2 radius tier: controls sit tighter under fofa, panels wider.
    // Measured on real elements because custom properties keep their calc()
    // expression instead of a resolved length.
    const fofaControlRadius = parseFloat(
      await page
        .getByRole("button", { name: "Settings" })
        .evaluate((el) => getComputedStyle(el).borderRadius),
    )
    expect(fofaControlRadius).toBeLessThan(zwaiControlRadius)
    const panelRadius = await root.evaluate((el) =>
      getComputedStyle(el).getPropertyValue("--radius-lg").trim(),
    )
    // CSS serializes 0.5rem as ".5rem"; compare the length, not the text.
    expect(parseFloat(panelRadius)).toBe(0.5)

    const saved = await (await request.get("/api/settings")).json()
    expect(saved.settings.ui.palette).toBe("fofa")

    await page.reload()
    await expect(page.locator("html")).toHaveAttribute("data-palette", "fofa")
  } finally {
    await request.put("/api/settings", {
      data: { ui: { palette: "zwai" } },
    })
  }
})

test("switches the chrome language and restores English", async ({
  page,
  request,
}) => {
  // Locale is stored in the shared e2e config.yaml. Leave it English or
  // every later spec that looks for "Idle" / "New conversation" dies.
  await page.goto("/")
  try {
    await page.getByRole("button", { name: "App menu" }).click()
    await page.getByRole("menuitem", { name: "Switch language" }).click()
    await page.getByRole("button", { name: "应用菜单" }).click()
    await expect(page.getByRole("menuitem", { name: "切换语言" })).toBeVisible()
    await expect(page.getByTestId("dest-chats")).toHaveAttribute("aria-label", "对话")
    await expect(page.locator("html")).toHaveAttribute("lang", "zh-CN")
  } finally {
    await request.put("/api/settings", { data: { ui: { locale: "system" } } })
    // The Chinese menu is already open after the assertion. Reload applies
    // the restored setting without clicking through its dismiss overlay.
    await page.reload()
    await page.getByRole("button", { name: "App menu" }).click()
    await expect(page.getByRole("menuitem", { name: "Switch language" })).toBeVisible()
    await expect(page.locator("html")).toHaveAttribute("lang", "en")
  }
})

test("font and conversation width round-trip through settings", async ({
  page,
  request,
}) => {
  await page.goto("/")
  try {
    await page.getByRole("button", { name: "Settings" }).click()
    const dialog = page.getByRole("dialog")
    await dialog.getByRole("tab", { name: "General" }).click()
    await dialog.getByRole("combobox", { name: "UI font", exact: true }).click()
    await page.getByRole("option", { name: "Serif" }).click()
    await dialog.getByRole("combobox", { name: "Content font size" }).click()
    await page.getByRole("option", { name: "Large" }).click()
    await dialog.getByRole("combobox", { name: "Conversation width" }).click()
    await page.getByRole("option", { name: "Wide" }).click()
    await dialog.getByRole("button", { name: "Back to app" }).click()
    await expect(dialog).toBeHidden()

    const root = page.locator("html")
    await expect(root).toHaveAttribute("data-font", "serif")
    await expect(root).toHaveAttribute("data-font-size", "large")
    await expect(root).toHaveAttribute("data-content-width", "full")
    await expect(root).toHaveCSS("font-size", "16px")

    const saved = await (await request.get("/api/settings")).json()
    expect(saved.settings.ui.font).toBe("serif")
    expect(saved.settings.ui.font_size).toBe("large")
    expect(saved.settings.ui.content_width).toBe("full")

    await page.getByRole("button", { name: "Settings" }).click()
    await page.getByRole("dialog").getByRole("tab", { name: "General" }).click()
    await expect(
      page.getByRole("dialog").getByRole("combobox", { name: "UI font", exact: true }),
    ).toContainText("Serif")
    await expect(
      page.getByRole("dialog").getByRole("combobox", { name: "Conversation width" }),
    ).toContainText("Wide")
    await page.getByRole("dialog").getByRole("button", { name: "Back to app" }).click()
  } finally {
    await request.put("/api/settings", {
      data: {
        ui: {
          locale: "system",
          font: "system",
          font_size: "medium",
          content_width: "comfortable",
        },
      },
    })
  }
})

test("directory rows track UI size, not conversation size", async ({
  page,
  request,
}) => {
  await page.goto("/")
  try {
    await request.put("/api/settings", {
      data: { ui: { ui_font_size: "medium", font_size: "large" } },
    })
    await page.reload()
    const root = page.locator("html")
    await expect(root).toHaveAttribute("data-ui-font-size", "medium")
    await expect(root).toHaveAttribute("data-font-size", "large")
    const afterContent = await page.evaluate(() => ({
      chrome: getComputedStyle(document.documentElement)
        .getPropertyValue("--chrome-font-size")
        .trim(),
      content: getComputedStyle(document.documentElement)
        .getPropertyValue("--ui-font-size")
        .trim(),
      row: getComputedStyle(document.documentElement)
        .getPropertyValue("--sidebar-row-height")
        .trim(),
    }))
    expect(afterContent.chrome).toBe("13px")
    expect(afterContent.content).toBe("16px")
    expect(afterContent.row).toBe("28px")

    await request.put("/api/settings", {
      data: { ui: { ui_font_size: "large", font_size: "medium" } },
    })
    await page.reload()
    await expect(root).toHaveAttribute("data-ui-font-size", "large")
    await expect(root).toHaveAttribute("data-font-size", "medium")
    const afterUI = await page.evaluate(() => ({
      chrome: getComputedStyle(document.documentElement)
        .getPropertyValue("--chrome-font-size")
        .trim(),
      content: getComputedStyle(document.documentElement)
        .getPropertyValue("--ui-font-size")
        .trim(),
      row: getComputedStyle(document.documentElement)
        .getPropertyValue("--sidebar-row-height")
        .trim(),
    }))
    expect(afterUI.chrome).toBe("16px")
    expect(afterUI.content).toBe("13px")
    expect(afterUI.row).toBe("34px")
  } finally {
    await request.put("/api/settings", {
      data: {
        ui: {
          locale: "system",
          font: "system",
          ui_font_size: "medium",
          font_size: "ui",
          content_width: "comfortable",
        },
      },
    })
  }
})

test("settings categories stay accessible when the window narrows", async ({ page }) => {
  await page.goto("/")
  await page.getByRole("button", { name: "Settings", exact: true }).click()
  const dialog = page.getByRole("dialog", { name: "Settings", exact: true })
  const general = dialog.getByRole("tab", { name: "General", exact: true })
  await general.focus()
  await page.keyboard.press("ArrowDown")
  const personality = dialog.getByRole("tab", { name: "Personality", exact: true })
  await expect(personality).toBeFocused()
  await expect(dialog.getByRole("tabpanel", { name: "Personality" })).toBeVisible()

  await page.setViewportSize({ width: 390, height: 844 })
  const category = dialog.getByRole("combobox", { name: "Settings", exact: true })
  await expect(category).toHaveText("Personality")
  await category.click()
  await page.getByRole("option", { name: "General", exact: true }).click()
  await expect(dialog.getByRole("heading", { name: "General", exact: true })).toBeVisible()
  const panel = dialog.getByRole("tabpanel", { name: "General" })
  expect(await panel.evaluate(el => el.scrollWidth <= el.clientWidth)).toBe(true)
})

test("every settings category uses one content column and fits a narrow window", async ({ page }) => {
  await page.goto("/")
  await page.getByRole("button", { name: "Settings", exact: true }).click()
  const dialog = page.getByRole("dialog", { name: "Settings", exact: true })
  const tabs = dialog.locator("[data-settings-rail]").getByRole("tab")
  await expect(tabs.first()).toBeVisible()
  const desktop = page.viewportSize()!
  const icons = new Set<string>()
  for (const tab of await tabs.all()) {
    const name = (await tab.textContent())?.trim() ?? ""
    // A text name stays the label; the glyph is decorative.
    await expect(tab.locator("svg")).toHaveCount(1)
    await tab.click()
    const content = dialog.locator("[data-settings-page]").first()
    await expect(content).toBeVisible()
    const wide = await content.evaluate(el => el.getBoundingClientRect().width)
    expect(wide).toBeLessThanOrEqual(920)
    if (name === "General" || name === "Tools") {
      icons.add(name)
      expect(await dialog.locator("[data-settings-section] h3:has(> svg)").count()).toBeGreaterThan(0)
    }
    await page.setViewportSize({ width: 390, height: 844 })
    await expect.poll(() => content.evaluate(el => el.scrollWidth - el.clientWidth)).toBeLessThanOrEqual(1)
    await expect(dialog.getByRole("combobox", { name: "Settings", exact: true })).toBeVisible()
    await page.setViewportSize(desktop)
  }
  expect([...icons].sort()).toEqual(["General", "Tools"])

  // Backup actions take a single column instead of shrinking side by side.
  await page.setViewportSize({ width: 390, height: 844 })
  await dialog.getByRole("combobox", { name: "Settings", exact: true }).click()
  await page.getByRole("option", { name: "Backup", exact: true }).click()
  const actions = dialog.locator(".settings-backup-actions button")
  await expect(actions.first()).toBeVisible()
  const boxes = await actions.evaluateAll(nodes => nodes.map(node => {
    const rect = node.getBoundingClientRect()
    return { left: Math.round(rect.left), width: Math.round(rect.width) }
  }))
  expect(new Set(boxes.map(box => box.left)).size).toBe(1)
  expect(new Set(boxes.map(box => box.width)).size).toBe(1)
  await page.setViewportSize(desktop)
})

test("optional AI features switch inline and speech settings expand in place", async ({ page, request }) => {
  const { settings: original } = await (await request.get("/api/settings")).json()
  const swarmFeatures = [
    ["Name conversations automatically", "auto_title"],
    ["Suggest a next step", "composer_predictions"],
    ["Work graph", "graph"],
    ["Translation", "selection_translation"],
  ] as const
  const savedSwarm = async (field: string) => (await (await request.get("/api/settings")).json()).settings.swarm[field]
  const savedSpeech = async (direction: "input" | "output") =>
    (await (await request.get("/api/settings")).json()).settings.speech[direction].enabled

  try {
    await page.goto("/")
    await page.getByRole("button", { name: "Settings", exact: true }).click()
    const dialog = page.getByRole("dialog", { name: "Settings", exact: true })
    await dialog.getByRole("tab", { name: "Models", exact: true }).click()
    await expect(dialog.getByRole("heading", { name: "Optional AI features" })).toBeVisible()
    // The enabled naming feature explains which model it uses, in place.
    await expect(dialog.getByRole("group", { name: "Name conversations automatically", exact: true })
      .getByText("Uses the default conversation model from local settings.")).toBeVisible()
    for (const [label, field] of swarmFeatures) {
      // No drawer: the row owns the switch and there is nothing to configure.
      await expect(dialog.getByRole("button", { name: `Configure ${label}`, exact: true })).toHaveCount(0)
      const feature = dialog.getByRole("group", { name: label, exact: true })
      const toggle = feature.getByRole("switch", { name: label, exact: true })
      const next = !(await toggle.isChecked())
      await toggle.setChecked(next)
      await expect.poll(() => savedSwarm(field)).toBe(next)
      await expect(toggle).toHaveAttribute("aria-checked", String(next))
      await expect(page.getByText("Saved", { exact: true })).toBeVisible()
    }

    for (const [label, direction] of [["Voice input", "input"], ["Read aloud", "output"]] as const) {
      const group = dialog.getByRole("group", { name: label, exact: true })
      const toggle = group.getByRole("switch", { name: label, exact: true })
      const configure = dialog.getByRole("button", { name: `Configure ${label}`, exact: true })
      await toggle.setChecked(false)
      await toggle.setChecked(true)
      await expect.poll(() => savedSpeech(direction)).toBe(true)
      // Enabling the direction opens its panel where it sits, not in a sheet.
      await expect(configure).toHaveAttribute("aria-expanded", "true")
      await expect(page.getByRole("dialog")).toHaveCount(1)
      await expect(group.getByText("Advanced settings", { exact: true })).toBeVisible()
      await configure.click()
      await expect(configure).toHaveAttribute("aria-expanded", "false")
      await expect(group.getByText("Advanced settings", { exact: true })).toHaveCount(0)
      expect(await savedSpeech(direction)).toBe(true)
      await expect(toggle).toBeChecked()
      await configure.click()
      await expect(group.getByText("Advanced settings", { exact: true })).toBeVisible()
      await configure.click()
    }

    // Reopen the sheet from disk: every switch reads back its own saved value.
    await dialog.getByRole("button", { name: "Back to app", exact: true }).click()
    await page.reload()
    await page.getByRole("button", { name: "Settings", exact: true }).click()
    await dialog.getByRole("tab", { name: "Models", exact: true }).click()
    for (const [label, field] of swarmFeatures) {
      const saved = await savedSwarm(field)
      await expect(dialog.getByRole("group", { name: label, exact: true }).getByRole("switch", { name: label, exact: true }))
        .toHaveAttribute("aria-checked", String(saved))
    }
    for (const [label, direction] of [["Voice input", "input"], ["Read aloud", "output"]] as const) {
      const saved = await savedSpeech(direction)
      await expect(dialog.getByRole("group", { name: label, exact: true }).getByRole("switch", { name: label, exact: true }))
        .toHaveAttribute("aria-checked", String(saved))
    }
  } finally {
    await request.put("/api/settings", { data: { swarm: original.swarm, speech: original.speech } })
  }
})

test("speech model rows share the field edges at wide and narrow widths", async ({ page, request }) => {
  const { settings: { speech } } = await (await request.get("/api/settings")).json()
  await request.put("/api/settings", { data: { speech: {
    input: { ...speech.input, enabled: false },
    output: { ...speech.output, enabled: false },
  } } })
  try {
    await page.goto("/")
    await page.getByRole("button", { name: "Settings", exact: true }).click()
    const settings = page.getByRole("dialog", { name: "Settings", exact: true })
    await settings.getByRole("tab", { name: "Models", exact: true }).click()

    for (const [direction, model, field] of [
      ["Read aloud", "Spoken answers", "Default voice ID"],
      ["Voice input", "Speech recognition", "Recognition language"],
    ] as const) {
      const group = settings.getByRole("group", { name: direction, exact: true })
      await group.getByRole("switch", { name: direction, exact: true }).setChecked(true)
      const modelLabel = group.getByText(model, { exact: true })
      const fieldLabel = group.getByText(field, { exact: true })
      const modelControl = group.getByRole("combobox", { name: `${model} Provider`, exact: true })
      const fieldControl = group.getByRole("textbox", { name: field, exact: true })
      for (const width of [1440, 440]) {
        await page.setViewportSize({ width, height: 900 })
        await expect(modelControl).toBeVisible()
        await expect(fieldControl).toBeVisible()
        const [modelText, nextText, modelInput, nextInput] = await Promise.all(
          [modelLabel, fieldLabel, modelControl, fieldControl].map(locator => locator.boundingBox()),
        )
        if (!modelText || !nextText || !modelInput || !nextInput) {
          throw new Error(`Missing speech fields for ${direction} at ${width}px`)
        }
        expect(Math.abs(modelText.x - nextText.x), `${direction} labels at ${width}px`).toBeLessThan(1)
        // Stacked controls start on the left and keep their own widths.
        if (width === 440) {
          expect(Math.abs(modelInput.x - nextInput.x), `${direction} control left edges at ${width}px`).toBeLessThan(1)
        } else {
          expect(Math.abs(modelInput.x + modelInput.width - nextInput.x - nextInput.width),
            `${direction} control right edges at ${width}px`).toBeLessThan(1)
        }
      }
    }
  } finally {
    await request.put("/api/settings", { data: { speech } })
  }
})
