import { expect, test } from "@playwright/test"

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
