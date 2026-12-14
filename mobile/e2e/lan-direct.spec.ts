import { createHash } from "node:crypto"
import { writeFile } from "node:fs/promises"
import { isIP } from "node:net"
import { connect, type TLSSocket } from "node:tls"
import { expect, test, type Page } from "@playwright/test"
import { pairFixturePhone, startAccountFixture } from "./account-fixture/browser-fixture"

type BridgeRequest = {
  id: string
  host?: string
  port?: number
  pin?: string
  data?: string
}

type RecordView = Record<string, unknown>

test.use({ actionTimeout: 8_000 })

// Only the platform socket bridge is emulated. The page uses the shipped
// DeviceLink, the actual authenticated WebSocket, and a pinned real TLS socket.
async function installSocketBridge(page: Page, beforeSend?: (request: RecordView) => Promise<void>) {
  const sockets = new Map<string, TLSSocket>()
  const requests: { value: RecordView; bytes: number }[] = []
  const responses: { value: RecordView; bytes: number }[] = []
  let permitOpen = true
  let deliverFrames = true
  const emit = (event: string, payload: RecordView) => {
    void page.evaluate(({ event, payload }) => window.dispatchEvent(new CustomEvent("fixture-lan-" + event, { detail: payload })), { event, payload }).catch(() => undefined)
  }
  await page.exposeFunction("fixturePairlinkLAN", async (method: string, input: BridgeRequest) => {
    if (method === "supported") return { supported: true }
    if (method === "open") {
      if (!permitOpen) throw Error("fixture network unavailable")
      const { id, host, port, pin } = input
      if (!host || !isIP(host) || !port || !pin || sockets.has(id)) throw Error("invalid fixture socket")
      await new Promise<void>((resolve, reject) => {
        // The test trusts only the exact leaf from the sealed Pairlink offer.
        const socket = connect({ host, port, minVersion: "TLSv1.3", maxVersion: "TLSv1.3", rejectUnauthorized: false })
        sockets.set(id, socket)
        let admitted = false
        let buffer = Buffer.alloc(0)
        socket.once("secureConnect", () => {
          const leaf = socket.getPeerCertificate().raw
          if (!leaf || createHash("sha256").update(leaf).digest("hex") !== pin) {
            socket.destroy()
            reject(Error("fixture peer pin mismatch"))
            return
          }
          admitted = true
          resolve()
        })
        socket.on("error", reject)
        socket.on("close", () => {
          if (sockets.get(id) === socket) sockets.delete(id)
          if (admitted) emit("closed", { id })
          else reject(Error("fixture TLS socket closed before admission"))
        })
        socket.on("data", (chunk: Buffer) => {
          buffer = Buffer.concat([buffer, chunk])
          while (buffer.length >= 4) {
            const size = buffer.readUInt32BE()
            if (!size || size > 65512) {
              socket.destroy()
              return
            }
            if (buffer.length < 4 + size) break
            const frame = buffer.subarray(4, 4 + size)
            buffer = buffer.subarray(4 + size)
            responses.push({ value: JSON.parse(frame.toString()), bytes: size })
            if (deliverFrames) emit("frame", { id, data: frame.toString("base64") })
          }
        })
      })
      return
    }
    const socket = sockets.get(input.id)
    if (method === "close") {
      socket?.destroy()
      return
    }
    if (method !== "send" || !socket || !input.data) throw Error("fixture socket closed")
    const data = Buffer.from(input.data, "base64")
    const request: RecordView = JSON.parse(data.toString())
    requests.push({ value: request, bytes: data.length })
    if (beforeSend) await beforeSend(request)
    const header = Buffer.alloc(4)
    header.writeUInt32BE(data.length)
    await new Promise<void>((resolve, reject) => socket.write(Buffer.concat([header, data]), (error) => error ? reject(error) : resolve()))
  })
  await page.addInitScript(() => {
    const native = window as unknown as {
      CapacitorCustomPlatform: { name: string }
      Capacitor: Record<string, unknown>
      fixturePairlinkLAN(method: string, options: unknown): Promise<unknown>
    }
    native.CapacitorCustomPlatform = { name: "fixture-lan" }
    Object.assign(window, { CapacitorWebFetch: window.fetch })
    const listeners = new Map<string, EventListener>()
    let next = 0
    native.Capacitor = {
      PluginHeaders: [{
        name: "PairlinkLAN",
        methods: [
          ...["supported", "open", "send", "close"].map(name => ({ name, rtype: "promise" })),
          { name: "addListener", rtype: "callback" },
          { name: "removeListener", rtype: "callback" },
        ],
      }],
      nativePromise: (_plugin: string, method: string, input: unknown) => native.fixturePairlinkLAN(method, input),
      nativeCallback: (_plugin: string, method: string, opts: { eventName: string; callbackId?: string }, callback: (value: unknown) => void) => {
        const event = "fixture-lan-" + opts.eventName
        if (method === "removeListener") {
          const listener = listeners.get(opts.callbackId ?? "")
          if (listener) window.removeEventListener(event, listener)
          listeners.delete(opts.callbackId ?? "")
          return
        }
        const listener: EventListener = (e) => callback((e as CustomEvent).detail)
        const id = String(++next)
        listeners.set(id, listener)
        window.addEventListener(event, listener)
        return id
      },
    }
  })
  return {
    requests,
    responses,
    blackhole() { deliverFrames = false },
    restore() { deliverFrames = true; permitOpen = true },
    disconnect() {
      permitOpen = false
      for (const socket of sockets.values()) socket.destroy()
    },
  }
}

test("an initially unreachable PC upgrades from a working relay without reconnecting", async ({ page }, info) => {
  const bridge = await installSocketBridge(page)
  const fixture = await startAccountFixture(info, ["--lan-tasks"])
  let sockets = 0
  page.on("websocket", socket => { if (socket.url().includes("/pairlink/v1/ws")) sockets++ })
  try {
    bridge.disconnect()
    await pairFixturePhone(page, fixture.origin)
    await expect(page.getByLabel("path=relay")).toBeVisible()
    const task = page.getByRole("button", { name: "Open Native PC conversation", exact: true })
    await expect(task).toBeVisible()
    const connected = sockets
    expect(connected).toBeGreaterThan(0)
    await expect.poll(async () => {
      const state = await (await page.request.get(fixture.origin + "/fixture/state")).json()
      const reports: Array<{side: string; reason: string; attempt: string}> = state.data.lan_reports ?? []
      const phone = reports.find(event => event.side === "phone" && event.reason === "socket_failed")
      return !!phone?.attempt && reports.some(event => event.side === "desktop" && event.attempt === phone.attempt && event.reason === "no_connection")
    }).toBe(true)
    bridge.restore()
    await expect(page.getByLabel("path=direct")).toBeVisible({ timeout: 10_000 })
    await task.click()
    await expect(page.getByTestId("transcript").getByText("LAN transcript receipt", { exact: true })).toHaveCount(1)
    expect(bridge.requests.some(frame => frame.value.op === "watch")).toBe(true)
    expect(sockets).toBe(connected)
  } finally {
    bridge.disconnect()
    await fixture.cleanup()
  }
})

test("shows a coherent file list after page changes and searches updated nested files", async ({ page }, info) => {
  test.setTimeout(150_000)
  const fixture = await startAccountFixture(info, ["--file-pages"])
  let changedPage = false
  let changes: { removed: string; addedEarly: string; addedLate: string } | undefined
  const resultsRequest = (req: RecordView) => req.op === "files" && req.directory === "results" && !req.text
  let disconnect: (() => void) | undefined
  try {
    const bridge = await installSocketBridge(page, async (req) => {
      if (changedPage || !resultsRequest(req) || !req.cursor) return
      changedPage = true
      // The phone has consumed page one before it sends this continuation.
      const initial = bridge.requests.find(({ value }) => resultsRequest(value) && !value.cursor)
      const first = bridge.responses.find(({ value }) => value.id === initial?.value.id)
      const candidates = (first?.value.files as { name: string }[] | undefined) ?? []
      const match = candidates.map(({ name }) => /^paginated-(\d{4})-/.exec(name)).find(Boolean)
      if (!match) throw new Error("first actual file page did not have a fixture entry")
      const response = await page.request.post(fixture.origin + "/fixture/file-pages/change?phase=list&remove=" + match[1])
      expect(response.ok()).toBe(true)
      changes = (await response.json()).data
    })
    disconnect = bridge.disconnect
    await pairFixturePhone(page, fixture.origin)
    await expect(page.getByLabel("path=direct")).toBeVisible()
    await page.getByRole("button", { name: "Open Native PC conversation", exact: true }).tap()
    await page.getByRole("button", { name: "Outputs", exact: true }).tap()
    const resultPages = () => {
      const ids = new Set(bridge.requests.filter(({ value }) => resultsRequest(value)).map(({ value }) => value.id))
      return bridge.responses.filter(({ value }) => ids.has(value.id)).map(({ value }) => value)
    }
    await expect.poll(() => resultPages().at(-1)?.ok === true && !resultPages().at(-1)?.more).toBe(true)
    expect(resultPages().length).toBeGreaterThan(1)
    expect(changes).toBeDefined()
    expect(resultPages()[0].files).toEqual(expect.arrayContaining([expect.objectContaining({ name: changes!.removed })]))
    const authoritative = await page.request.get(fixture.origin + "/fixture/file-pages/state")
    expect(authoritative.ok()).toBe(true)
    const { data: currentNames } = await authoritative.json() as { data: string[] }
    const currentFiles = new Set(currentNames.filter((name) => name.startsWith("paginated-")))
    expect(currentFiles.has(changes!.addedEarly) && currentFiles.has(changes!.addedLate)).toBe(true)
    expect(currentFiles.has(changes!.removed)).toBe(false)
    const rows = page.getByRole("button", { name: /^paginated-/ }).locator("span.truncate")
    await expect.soft.poll(async () => {
      const names = await rows.allTextContents()
      const shown = new Set(names)
      return {
        missing: [...currentFiles].filter((name) => !shown.has(name)),
        unexpected: [...shown].filter((name) => !currentFiles.has(name)),
        duplicates: names.length - shown.size,
      }
    }, { message: "the visible list includes both additions, excludes the deleted row and keeps every other file" })
      .toEqual({ missing: [], unexpected: [], duplicates: 0 })

    const search = page.getByRole("textbox", { name: "Search files", exact: true })
    await search.fill("stale-inventory")
    await expect(page.getByRole("button", { name: "stale-inventory.txt", exact: true })).toBeVisible()
    const refreshed = await page.request.post(fixture.origin + "/fixture/file-pages/change?phase=search")
    expect(refreshed.status()).toBe(204)
    await search.fill("inventory")
    await expect(page.getByRole("button", { name: "current-inventory.txt", exact: true })).toBeVisible()
    await expect(page.getByRole("button", { name: "stale-inventory.txt", exact: true })).toHaveCount(0)
  } finally {
    disconnect?.()
    await fixture.cleanup()
  }
})

test("large task replies travel through the authenticated LAN socket and silent loss restores the same conversation", async ({ page }, testInfo) => {
  test.setTimeout(120_000)
  const bridge = await installSocketBridge(page)
  const fixture = await startAccountFixture(testInfo, ["--lan-tasks"])
  const started = performance.now()
  try {
    const offer = (await (await page.request.get(fixture.origin + "/fixture/anonymous-offer?origin=primary")).json()).data.uri as string
    await page.addInitScript((origin) => { localStorage.setItem("zwai.phone.gateway.origin", origin) }, fixture.origin)
    await page.goto("/")
    await page.getByRole("button", { name: "其他方式", exact: true }).click()
    await page.getByLabel("配对 URI").fill(offer)
    await page.getByRole("button", { name: "粘贴并绑定", exact: true }).click()
    const task = page.getByRole("button", { name: /Native PC conversation/ })
    await expect(page.getByLabel("path=direct")).toBeVisible()
    await expect(task).toBeVisible()
    const directOpenMs = performance.now() - started
    const transcriptStarted = performance.now()
    await task.click()
    const transcript = page.getByTestId("transcript").getByText("LAN transcript receipt", { exact: true })
    await expect(transcript).toHaveCount(1)
    const transcriptMs = performance.now() - transcriptStarted

    const list = bridge.requests.find(({ value }) => value.op === "list")
    const watch = bridge.requests.find(({ value }) => value.op === "watch")
    expect(list).toBeDefined()
    expect(watch).toBeDefined()
    const listBytes = bridge.responses.find(({ value }) => value.id === list?.value.id)?.bytes ?? 0
    const watchBytes = bridge.responses.find(({ value }) => value.id === watch?.value.id)?.bytes ?? 0
    expect(listBytes).toBeGreaterThan(16_000)
    expect(watchBytes).toBeGreaterThan(12_000)

    await page.getByRole("button", { name: "产出物", exact: true }).click()
    await page.getByRole("button", { name: "lan-measurement.txt", exact: true }).click()
    const preview = page.getByTestId("phone-file-preview")
    await expect(preview).toContainText("LAN final file line")
    const chunks = bridge.requests.filter(({ value }) => value.op === "file_chunk").map(({ value }) => {
      const reply = bridge.responses.find(({ value: response }) => response.id === value.id)?.value
      return Buffer.from((reply?.file_chunk as { data?: string } | undefined)?.data ?? "", "base64")
    })
    expect(chunks.length).toBeGreaterThan(1)
    expect(Buffer.concat(chunks).toString()).toBe("abcdefghijklmnopqrstuvwxyz0123456789\n".repeat(2100) + "LAN final file line")
    await page.getByRole("button", { name: "返回列表", exact: true }).click()
    await page.getByRole("button", { name: "返回", exact: true }).click()
    await page.getByRole("button", { name: "返回", exact: true }).click()
    await page.getByRole("button", { name: /LAN near-limit conversation/ }).click()
    await expect(page.getByTestId("transcript").getByText("LAN near-limit receipt", { exact: true })).toHaveCount(1)
    const nearLimit = bridge.responses.find(({ value }) => (value.detail as { title?: string } | undefined)?.title === "LAN near-limit conversation")
    expect(nearLimit?.bytes ?? 0).toBeGreaterThan(63_000)
    expect(nearLimit?.bytes ?? 0).toBeLessThanOrEqual(65_512)
    await page.getByRole("button", { name: "返回", exact: true }).click()
    await task.click()
    await expect(transcript).toHaveCount(1)

    const relaySizes = async (): Promise<number[]> =>
      (await (await page.request.get(fixture.origin + "/fixture/state")).json()).data.relayed_ciphertext_sizes
    const sizes = await relaySizes()
    expect(sizes.length).toBeGreaterThan(0)
    expect(sizes.some(size => size > 12_000)).toBe(false)

    const fallbackStarted = performance.now()
    bridge.blackhole()
    await expect.poll(async () => (await relaySizes()).some(size => size > 12_000), { timeout: 2_000 }).toBe(true)
    const fallbackMs = performance.now() - fallbackStarted
    await expect(transcript).toHaveCount(1)
    await page.getByRole("button", { name: "返回", exact: true }).click()
    await expect(page.getByLabel("path=relay")).toBeVisible()
    bridge.restore()
    await expect(page.getByLabel("path=direct")).toBeVisible({ timeout: 8_000 })
    const previous = bridge.requests.length
    await task.click()
    await expect(transcript).toHaveCount(1)
    await expect.poll(() => bridge.requests.slice(previous).some(frame => frame.value.op === "watch")).toBe(true)
    const evidence = testInfo.outputPath("lan-observations.json")
    await writeFile(evidence, JSON.stringify({
      listBytes, watchBytes, nearLimitBytes: nearLimit?.bytes, fileBytes: Buffer.concat(chunks).length,
      directOpenMs, transcriptMs, fallbackMs,
    }, null, 2) + "\n", { mode: 0o600 })
    await testInfo.attach("LAN round-trip observations", { path: evidence, contentType: "application/json" })
  } finally {
    bridge.disconnect()
    await fixture.cleanup()
  }
})
