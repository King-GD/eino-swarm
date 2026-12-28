import { parseSlashSubmit } from "../../../frontend/src/lib/slash-core"
import { mockFileChunk, mockOutputFiles } from "./mock-files"
import type { Step } from "./mock-turn"

const name = "generated-image.png"
const id = "img_2040"
const path = "outputs/landscape.png"

function imageMode() {
  return new URLSearchParams(location.search).get("images")
}

const batch = Array.from({ length: 4 }, (_, i) => id + "_" + i)

export function mockGeneratedImageTurn(text: string): Step[] | undefined {
  const turnID = crypto.randomUUID()
  if (parseSlashSubmit(text)?.id === "ocr") {
    return [
      { kind: "user_message", turnID, text },
      { kind: "ocr_page", turnID, messageID: "1/1", err: "ocr_running" },
      { kind: "ocr_page", turnID, messageID: "1/1", text: "Paired transcription" },
      { kind: "done", turnID },
    ]
  }
  if (imageMode() === "batch") {
    return [
      { kind: "user_message", turnID, text },
      ...batch.map(callID => ({ kind: "image_generation", turnID, callID, text: "running" })),
      ...batch.slice().reverse().map(callID => ({
        kind: "image_generation", turnID, callID, text: "completed",
        generatedImage: { id: callID, name, mime: "image/png", width: 1200, height: 800 },
      })),
      { kind: "done", turnID },
    ]
  }
  if (imageMode() !== "1" || parseSlashSubmit(text)?.id !== "image") return
  const callID = turnID
  return [
    { kind: "user_message", turnID, text },
    { kind: "image_generation", turnID, callID, text: "running" },
    { kind: "image_generation", turnID, callID, text: "completed", generatedImage: { id, name, mime: "image/png", width: 1200, height: 800 } },
    { kind: "done", turnID },
  ]
}

export async function mockGeneratedImageChunk(imageId: string | undefined, before: number) {
  if (!imageId || !(imageMode() === "batch" ? batch.includes(imageId) : imageMode() === "1" && imageId === id)) return
  const chunk = await mockFileChunk(mockOutputFiles(), path, before)
  if (chunk) return { ...chunk, path: imageId, name }
}
