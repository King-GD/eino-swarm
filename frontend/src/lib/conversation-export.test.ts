import { afterEach, describe, expect, it, vi } from "vitest"

import { conversationFilename, saveConversationFile } from "./conversation-export"

const host = window as Window & { _wails?: { invoke: (message: string) => void } }
const options = { filename: "示例.md", title: "保存对话", buttonText: "保存" }

afterEach(() => {
  delete host._wails
  vi.restoreAllMocks()
  vi.useRealTimers()
})

describe("conversation downloads", () => {
  it("makes a bounded portable suggestion independent of a hidden title", () => {
    expect(conversationFilename("报告 / 记录", "pdf")).toBe("报告 - 记录.pdf")
    expect(conversationFilename("   ...  ", "markdown")).toBe("conversation.md")
    expect(conversationFilename("CON", "markdown")).toBe("conversation.md")
    expect(conversationFilename("a:" + "🍎".repeat(128), "pdf")).toMatch(/^a-🍎+\.pdf$/u)
    expect(new TextEncoder().encode(conversationFilename("🍎".repeat(128), "pdf")).length).toBeLessThan(256)
  })

  it("sends only the selected document bytes to the native picker and waits for its own receipt", async () => {
    const blob = new Blob(["# 对话\n"], { type: "text/markdown" })
    let next: "ok" | "cancel" | "error" = "ok"
    host._wails = { invoke: (message) => {
      if (message === "wails:runtime:ready") return
      const wire = JSON.parse(message)
      expect(wire).toMatchObject({ ...options, type: "zwai:conversation-file" })
      expect(wire).not.toHaveProperty("path")
      expect(new TextDecoder().decode(Uint8Array.from(atob(wire.data), c => c.charCodeAt(0)))).toBe("# 对话\n")
      const reply = (detail: object) => window.dispatchEvent(new CustomEvent("zwai:conversation-file-result", { detail }))
      reply({ requestId: "other", failed: true })
      reply({ requestId: wire.requestId, failed: next === "error", saved: next === "ok" })
    } }
    await expect(saveConversationFile(blob, options)).resolves.toBe("saved")
    next = "cancel"
    await expect(saveConversationFile(blob, options)).resolves.toBe("cancelled")
    next = "error"
    await expect(saveConversationFile(blob, options)).rejects.toThrow()
    host._wails.invoke = () => { throw new Error("bridge unavailable") }
    await expect(saveConversationFile(blob, options)).rejects.toThrow()
  })

  it("starts exactly one browser download and releases its URL", async () => {
    vi.useFakeTimers()
    const createObjectURL = vi.fn(() => "blob:private-document")
    const revokeObjectURL = vi.fn()
    vi.stubGlobal("URL", { createObjectURL, revokeObjectURL })
    const clicked = vi.spyOn(HTMLAnchorElement.prototype, "click").mockImplementation(function (this: HTMLAnchorElement) {
      expect(this.download).toBe(options.filename)
      expect(this.href).toBe("blob:private-document")
    })
    try {
      const blob = new Blob(["# 本地"])
      await expect(saveConversationFile(blob, options)).resolves.toBe("download")
      expect(createObjectURL).toHaveBeenCalledWith(blob)
      expect(clicked).toHaveBeenCalledOnce()
      vi.runAllTimers()
      expect(revokeObjectURL).toHaveBeenCalledWith("blob:private-document")
    } finally {
      vi.unstubAllGlobals()
    }
  })
})
