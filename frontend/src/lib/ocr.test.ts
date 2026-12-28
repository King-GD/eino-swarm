import { expect, it } from "vitest"
import { clearOCRRefusal, mergeOCR, ocrLabel, settleOCR, updateOCR } from "./ocr"

it("orders by attachment and ignores stale progress when history crosses live events", () => {
  const second = updateOCR([], { message_id: "2/2", seq: 4, text: " b " })
  const pages = updateOCR(second, { message_id: "1/2", seq: 7, text: " a\n" })
  expect(mergeOCR(pages)).toBe(" a\n\n\n b ")
  expect(updateOCR(pages, { message_id: "1/2", seq: 5, err: "ocr_running" })).toBe(pages)
  expect(updateOCR(pages, { message_id: "2/2", seq: 4, text: "again" })).toBe(pages)
  expect(updateOCR(pages, { message_id: "3/2", seq: 8 })).toBe(pages)
  const running = updateOCR(pages, { message_id: "2/2", seq: 9, err: "ocr_running" })
  expect(mergeOCR(running)).toBe(" a\n")
  expect(settleOCR(running, false)[1]?.error).toBe("ocr_unknown")
  expect(settleOCR(running, true)[1]?.error).toBe("ocr_stopped")
  expect(clearOCRRefusal("another error")).toBe("another error")
  expect(clearOCRRefusal(ocrLabel("zh", "ocr_unavailable"))).toBeUndefined()
  expect(ocrLabel("zh", "ocr_unavailable")).toContain("设置")
  expect(ocrLabel("en", "ocr_access")).toContain("permissions")
})
